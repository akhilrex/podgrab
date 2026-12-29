package service

import (
	"sort"
	"sync"
	"time"

	"github.com/akhilrex/podgrab/db"
)

// Tracks what the background jobs are doing, so the UI can show it.

type activityState struct {
	mu sync.Mutex

	checkingFeeds bool
	checkingFiles bool
	downloadRun   bool

	runTotal  int
	runDone   int
	runFailed int

	current map[string]string // episode id -> title, for downloads in progress

	// Set when work has been asked for but hasn't started yet (a scan was
	// just clicked, or downloads are about to start after a feed check), so
	// the UI doesn't flicker back to idle between stages.
	pendingSince time.Time

	lastFeedCheck time.Time
}

func (a *activityState) markPending() {
	a.mu.Lock()
	a.pendingSince = time.Now()
	a.mu.Unlock()
}

var activity = &activityState{current: make(map[string]string)}

func (a *activityState) setCheckingFeeds(on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.checkingFeeds = on
	if on {
		a.pendingSince = time.Time{}
	} else {
		a.lastFeedCheck = time.Now()
	}
}

func (a *activityState) setCheckingFiles(on bool) {
	a.mu.Lock()
	a.checkingFiles = on
	if on {
		a.pendingSince = time.Time{}
	}
	a.mu.Unlock()
}

func (a *activityState) startDownloadRun(total int) {
	a.mu.Lock()
	a.downloadRun = true
	a.pendingSince = time.Time{}
	a.runTotal = total
	a.runDone = 0
	a.runFailed = 0
	a.mu.Unlock()
}

func (a *activityState) endDownloadRun() {
	a.mu.Lock()
	a.downloadRun = false
	a.mu.Unlock()
}

func (a *activityState) startEpisode(id, title string) {
	a.mu.Lock()
	a.current[id] = title
	a.mu.Unlock()
}

// finishEpisode records the end of a download. inRun is false for a single
// episode downloaded from its own button, which isn't part of a run's totals.
func (a *activityState) finishEpisode(id string, ok bool, inRun bool) {
	a.mu.Lock()
	delete(a.current, id)
	if inRun {
		if ok {
			a.runDone++
		} else {
			a.runFailed++
		}
	}
	a.mu.Unlock()
}

// ScanStatus is what GET /status returns.
type ScanStatus struct {
	Active        bool `json:"active"`
	CheckingFeeds bool `json:"checkingFeeds"`
	CheckingFiles bool `json:"checkingFiles"`
	Downloading   bool `json:"downloading"`

	// Progress of the current (or last) download run.
	RunTotal  int `json:"runTotal"`
	RunDone   int `json:"runDone"`
	RunFailed int `json:"runFailed"`

	// Titles of the episodes downloading right now.
	Current []string `json:"current"`

	// Whole queue, from the database.
	Queued int64 `json:"queued"`
	Failed int64 `json:"failed"`

	RecentFailures []db.DownloadFailure `json:"recentFailures"`

	// When the feeds were last checked since the app started (nil if not yet).
	LastFeedCheck *time.Time `json:"lastFeedCheck"`
	// How often the feeds are checked automatically, in minutes.
	CheckFrequency int `json:"checkFrequency"`
}

func GetScanStatus(checkFrequency int) ScanStatus {
	activity.mu.Lock()
	status := ScanStatus{
		CheckingFeeds:  activity.checkingFeeds,
		CheckingFiles:  activity.checkingFiles,
		Downloading:    activity.downloadRun || len(activity.current) > 0,
		RunTotal:       activity.runTotal,
		RunDone:        activity.runDone,
		RunFailed:      activity.runFailed,
		CheckFrequency: checkFrequency,
	}
	for _, title := range activity.current {
		status.Current = append(status.Current, title)
	}
	if !activity.lastFeedCheck.IsZero() {
		t := activity.lastFeedCheck
		status.LastFeedCheck = &t
	}
	pending := !activity.pendingSince.IsZero() && time.Since(activity.pendingSince) < 15*time.Second
	activity.mu.Unlock()

	sort.Strings(status.Current)
	status.Active = status.CheckingFeeds || status.CheckingFiles || status.Downloading || pending

	status.Queued, status.Failed, _ = db.GetDownloadQueueCounts()
	if status.Failed > 0 {
		status.RecentFailures, _ = db.GetRecentDownloadFailures(10)
	}
	if status.RecentFailures == nil {
		status.RecentFailures = []db.DownloadFailure{}
	}
	if status.Current == nil {
		status.Current = []string{}
	}
	return status
}

// ScanNow checks that downloaded files are still on disk, checks every feed
// for new episodes, then downloads everything queued (including episodes
// that failed before). It returns at once; the work runs in the background.
func ScanNow() {
	activity.markPending()

	GoSafe("ScanNow", func() {
		RunGuarded("CheckMissingFiles", func() {
			if err := CheckMissingFiles(); err != nil {
				Logger.Errorw("CheckMissingFiles failed", "error", err.Error())
			}
		})
		if err := RefreshEpisodes(); err != nil {
			Logger.Errorw("RefreshEpisodes failed", "error", err.Error())
		}
		// RefreshEpisodes starts the downloads when it finishes. If a refresh
		// was already running it only queued another pass, so make sure the
		// queue is worked on now as well.
		DownloadMissingEpisodesAsync()
	})
}
