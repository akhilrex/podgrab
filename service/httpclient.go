package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync/atomic"
	"time"

	"github.com/akhilrex/podgrab/db"
)

// Before this file existed every outgoing request used http.DefaultClient or a
// bare http.Client{}, neither of which has any timeout. One feed or CDN that
// accepted the connection and then stalled would park a goroutine (and whatever
// it had in memory) forever.

const (
	feedTimeout     = 2 * time.Minute
	headTimeout     = 20 * time.Second
	imageTimeout    = 2 * time.Minute
	downloadMaxTime = 6 * time.Hour
	// A download is cancelled if no bytes arrive for this long.
	downloadStallTimeout = 2 * time.Minute
	// Feeds bigger than this are refused rather than read into memory.
	maxFeedSize = 64 << 20
)

var sharedTransport = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = (&net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
	}).DialContext
	t.TLSHandshakeTimeout = 15 * time.Second
	t.ResponseHeaderTimeout = 60 * time.Second
	t.ExpectContinueTimeout = 1 * time.Second
	t.IdleConnTimeout = 90 * time.Second
	t.MaxIdleConns = 50
	t.MaxIdleConnsPerHost = 4
	return t
}()

// feedClient is used for RSS feeds, search APIs and other small requests.
var feedClient = &http.Client{Transport: sharedTransport, Timeout: feedTimeout}

// headClient is used to look up file sizes.
var headClient = &http.Client{Transport: sharedTransport, Timeout: headTimeout}

// imageClient is used for cover art and episode images.
var imageClient = &http.Client{Transport: sharedTransport, Timeout: imageTimeout}

// downloadClient has no overall timeout because episodes can be large; instead
// each download is cancelled if it stalls (see downloadToFile).
var downloadClient = &http.Client{Transport: sharedTransport}

func newRequest(ctx context.Context, method, url string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, err
	}
	setting := db.GetOrCreateSetting()
	if len(setting.UserAgent) > 0 {
		req.Header.Set("User-Agent", setting.UserAgent)
	}
	return req, nil
}

// statusError is returned when a server answers with a non-2xx status.
type statusError struct {
	code   int
	status string
	url    string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("unexpected status %s for %s", e.status, e.url)
}

func checkStatus(resp *http.Response, url string) error {
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &statusError{code: resp.StatusCode, status: resp.Status, url: url}
	}
	return nil
}

// describeDownloadError turns a download error into a short message for the UI.
func describeDownloadError(err error) string {
	var se *statusError
	if errors.As(err, &se) {
		msg := "Server returned " + se.status
		switch se.code {
		case http.StatusUnauthorized, http.StatusForbidden:
			msg += " (the host refused the request; some hosts block unknown user agents)"
		case http.StatusNotFound, http.StatusGone:
			msg += " (the episode file is no longer at this address)"
		case http.StatusTooManyRequests:
			msg += " (rate limited; it will be retried later)"
		}
		return msg
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return "Could not save the file: " + pe.Err.Error() + " (" + pe.Path + ")"
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return "Could not save the file: " + le.Err.Error() + " (" + le.New + ")"
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return "Timed out connecting to the server"
		}
		err = ue.Err
	}
	msg := err.Error()
	if len(msg) > 300 {
		msg = msg[:300] + "…"
	}
	return msg
}

// stallReader cancels the request if no data is read for `idle`.
type stallReader struct {
	r     io.Reader
	timer *time.Timer
	idle  time.Duration
}

func (s *stallReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if n > 0 {
		s.timer.Reset(s.idle)
	}
	return n, err
}

// downloadToFile downloads link to finalPath. The data is written to a
// temporary ".part" file that is renamed into place only once the whole body
// has arrived, so an interrupted download never leaves a truncated file that
// later looks like a finished one.
func downloadToFile(client *http.Client, link, finalPath string, stallTimeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), downloadMaxTime)
	defer cancel()

	req, err := newRequest(ctx, "GET", link)
	if err != nil {
		return err
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if err := checkStatus(resp, link); err != nil {
		return err
	}

	// Unique name, so a manual download and the background job fetching the
	// same episode at the same moment don't write into the same file.
	// O_EXCL with mode 0666 keeps the same permissions (after umask) that
	// os.Create gave downloaded files before.
	tmpPath := fmt.Sprintf("%s.%d.part", finalPath, time.Now().UnixNano())
	file, err := os.OpenFile(tmpPath, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0666)
	if err != nil {
		return err
	}

	var stalled atomic.Bool
	var body io.Reader = resp.Body
	if stallTimeout > 0 {
		timer := time.AfterFunc(stallTimeout, func() {
			stalled.Store(true)
			cancel()
		})
		defer timer.Stop()
		body = &stallReader{r: resp.Body, timer: timer, idle: stallTimeout}
	}

	_, copyErr := io.Copy(file, body)
	closeErr := file.Close()
	if copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		os.Remove(tmpPath)
		if stalled.Load() {
			return fmt.Errorf("download stalled: no data received for %s", stallTimeout)
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("download did not finish within %s", downloadMaxTime)
		}
		return copyErr
	}

	if err := os.Rename(tmpPath, finalPath); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return nil
}
