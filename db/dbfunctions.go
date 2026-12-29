package db

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/akhilrex/podgrab/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func GetPodcastByURL(url string, podcast *Podcast) error {
	result := DB.Preload(clause.Associations).Where(&Podcast{URL: url}).First(&podcast)
	return result.Error
}

func GetPodcastsByURLList(urls []string, podcasts *[]Podcast) error {
	result := DB.Preload(clause.Associations).Where("url in ?", urls).First(&podcasts)
	return result.Error
}
func GetAllPodcasts(podcasts *[]Podcast, sorting string) error {
	if sorting == "" {
		sorting = "created_at"
	}
	result := DB.Preload("Tags").Order(sorting).Find(&podcasts)
	return result.Error
}
func GetAllPodcastItems(podcasts *[]PodcastItem) error {
	// Used by the /rss feed of every episode. Only the columns the feed needs are
	// loaded, and the parent podcast isn't preloaded because the feed doesn't use it.
	result := DB.Select(rssColumns).Order("pub_date desc").Find(&podcasts)
	return result.Error
}

// Columns used to build RSS feeds.
var rssColumns = []string{"id", "podcast_id", "title", "summary", "episode_type", "duration", "pub_date", "file_size"}

func GetAllPodcastItemsWithoutSize() (*[]PodcastItem, error) {
	var podcasts []PodcastItem
	result := DB.Select([]string{"id", "podcast_id", "download_status", "download_path", "file_url"}).
		Where("file_size<=?", 0).Order("pub_date desc").Find(&podcasts)
	return &podcasts, result.Error
}

func getSortOrder(sorting model.EpisodeSort) string {
	switch sorting {
	case model.RELEASE_ASC:
		return "pub_date asc"
	case model.RELEASE_DESC:
		return "pub_date desc"
	case model.DURATION_ASC:
		return "duration asc"
	case model.DURATION_DESC:
		return "duration desc"
	default:
		return "pub_date desc"
	}
}

func applyEpisodeFilters(query *gorm.DB, queryModel model.EpisodesFilter) *gorm.DB {
	if queryModel.IsDownloaded != nil {
		isDownloaded, err := strconv.ParseBool(*queryModel.IsDownloaded)
		if err == nil {
			if isDownloaded {
				query = query.Where("download_status=?", Downloaded)
			} else {
				query = query.Where("download_status!=?", Downloaded)
			}
		}
	}
	if queryModel.IsPlayed != nil {
		isPlayed, err := strconv.ParseBool(*queryModel.IsPlayed)
		if err == nil {
			if isPlayed {
				query = query.Where("is_played=?", 1)
			} else {
				query = query.Where("is_played=?", 0)
			}
		}
	}

	if queryModel.Q != "" {
		query = query.Where("UPPER(title) like ?", "%"+strings.TrimSpace(strings.ToUpper(queryModel.Q))+"%")
	}

	if len(queryModel.TagIds) > 0 {
		query = query.Where("podcast_id in (select podcast_id from podcast_tags where tag_id in ?)", queryModel.TagIds)
	}

	if len(queryModel.PodcastIds) > 0 {
		query = query.Where("podcast_id in ?", queryModel.PodcastIds)
	}
	return query
}

func GetPaginatedPodcastItemsNew(queryModel model.EpisodesFilter) (*[]PodcastItem, int64, error) {
	var podcasts []PodcastItem
	var total int64

	// The old version loaded every matching episode (with its podcast) into
	// memory just to count them, then ran the page query on the same mutated
	// statement. Count in SQL and only load the requested page instead.
	if err := applyEpisodeFilters(DB.Model(&PodcastItem{}), queryModel).Count(&total).Error; err != nil {
		return &podcasts, 0, err
	}

	page, count := queryModel.Page, queryModel.Count
	if page < 1 {
		page = 1
	}
	if count < 1 {
		count = 20
	}
	order := getSortOrder(queryModel.Sorting)
	if order != "pub_date desc" {
		order = order + ", pub_date desc"
	}

	result := applyEpisodeFilters(DB.Preload("Podcast"), queryModel).
		Order(order).
		Limit(count).
		Offset((page - 1) * count).
		Find(&podcasts)
	return &podcasts, total, result.Error
}

func GetPaginatedPodcastItems(page int, count int, downloadedOnly *bool, playedOnly *bool, fromDate time.Time, podcasts *[]PodcastItem, total *int64) error {
	filter := func(query *gorm.DB) *gorm.DB {
		if downloadedOnly != nil {
			if *downloadedOnly {
				query = query.Where("download_status=?", Downloaded)
			} else {
				query = query.Where("download_status!=?", Downloaded)
			}
		}
		if playedOnly != nil {
			if *playedOnly {
				query = query.Where("is_played=?", 1)
			} else {
				query = query.Where("is_played=?", 0)
			}
		}
		if (fromDate != time.Time{}) {
			query = query.Where("pub_date>=?", fromDate)
		}
		return query
	}

	if err := filter(DB.Model(&PodcastItem{})).Count(total).Error; err != nil {
		return err
	}
	if page < 1 {
		page = 1
	}
	result := filter(DB.Preload("Podcast")).Order("pub_date desc").Limit(count).Offset((page - 1) * count).Find(podcasts)
	return result.Error
}

func GetPaginatedTags(page int, count int, tags *[]Tag, total *int64) error {
	if err := DB.Model(&Tag{}).Count(total).Error; err != nil {
		return err
	}
	if page < 1 {
		page = 1
	}
	result := DB.Preload("Podcasts").Limit(count).Offset((page - 1) * count).Order("created_at desc").Find(tags)
	return result.Error
}

func GetPodcastById(id string, podcast *Podcast) error {

	result := DB.Preload("PodcastItems", func(db *gorm.DB) *gorm.DB {
		return db.Order("podcast_items.pub_date DESC")
	}).First(&podcast, "id=?", id)
	return result.Error
}

// GetPodcastMetaById loads a podcast without its episodes. Most callers only
// need the title, URL or image; loading every episode (with its full summary)
// for things like the cover image endpoint was one of the heaviest parts of
// rendering the home page.
func GetPodcastMetaById(id string, podcast *Podcast) error {
	result := DB.First(podcast, "id=?", id)
	return result.Error
}

// GetPodcastItemsPage returns one page of a podcast's episodes, newest first.
func GetPodcastItemsPage(podcastId string, page, count int, items *[]PodcastItem, total *int64) error {
	if err := DB.Model(&PodcastItem{}).Where("podcast_id = ?", podcastId).Count(total).Error; err != nil {
		return err
	}
	if page < 1 {
		page = 1
	}
	result := DB.Where("podcast_id = ?", podcastId).
		Order("pub_date desc").
		Limit(count).
		Offset((page - 1) * count).
		Find(items)
	return result.Error
}

func GetPodcastItemById(id string, podcastItem *PodcastItem) error {

	result := DB.Preload(clause.Associations).First(&podcastItem, "id=?", id)
	return result.Error
}
func DeletePodcastItemById(id string) error {

	result := DB.Where("id=?", id).Delete(&PodcastItem{})
	return result.Error
}
func DeletePodcastById(id string) error {

	result := DB.Where("id=?", id).Delete(&Podcast{})
	return result.Error
}

func DeleteTagById(id string) error {

	result := DB.Where("id=?", id).Delete(&Tag{})
	return result.Error
}

func GetAllPodcastItemsByPodcastId(podcastId string, podcastItems *[]PodcastItem) error {

	result := DB.Preload(clause.Associations).Where(&PodcastItem{PodcastID: podcastId}).Find(&podcastItems)
	return result.Error
}
func GetAllPodcastItemsByPodcastIds(podcastIds []string, podcastItems *[]PodcastItem) error {

	result := DB.Preload(clause.Associations).Where("podcast_id in ?", podcastIds).Order("pub_date desc").Find(&podcastItems)
	return result.Error
}
func GetAllPodcastItemsByIds(podcastItemIds []string) (*[]PodcastItem, error) {
	var podcastItems []PodcastItem

	// The ids come from the request. They used to be pasted straight into an
	// ORDER BY ... CASE expression, which allowed SQL injection; keep the
	// requested order by sorting in Go instead.
	result := DB.Preload(clause.Associations).Where("id in ?", podcastItemIds).Find(&podcastItems)
	if result.Error != nil {
		return &podcastItems, result.Error
	}

	position := make(map[string]int, len(podcastItemIds))
	for i, id := range podcastItemIds {
		if _, ok := position[id]; !ok {
			position[id] = i
		}
	}
	sort.SliceStable(podcastItems, func(i, j int) bool {
		return position[podcastItems[i].ID] < position[podcastItems[j].ID]
	})
	return &podcastItems, nil
}

// GetRssItemsByPodcastIds loads the episodes of the given podcasts with only the
// columns that RSS feeds need.
func GetRssItemsByPodcastIds(podcastIds []string) (*[]PodcastItem, error) {
	var podcastItems []PodcastItem
	if len(podcastIds) == 0 {
		return &podcastItems, nil
	}
	result := DB.Select(rssColumns).Where("podcast_id in ?", podcastIds).Order("pub_date desc").Find(&podcastItems)
	return &podcastItems, result.Error
}

func SetAllEpisodesToDownload(podcastId string) error {
	result := DB.Model(PodcastItem{}).Where(&PodcastItem{PodcastID: podcastId, DownloadStatus: Deleted}).Update("download_status", NotDownloaded)
	return result.Error
}
func UpdateLastEpisodeDateForPodcast(podcastId string, lastEpisode time.Time) error {
	result := DB.Model(Podcast{}).Where("id=?", podcastId).Update("last_episode", lastEpisode)
	return result.Error
}

func UpdatePodcastItemFileSize(podcastItemId string, size int64) error {
	result := DB.Model(PodcastItem{}).Where("id=?", podcastItemId).Update("file_size", size)
	return result.Error
}

func GetAllPodcastItemsWithoutImage() (*[]PodcastItem, error) {
	var podcastItems []PodcastItem
	result := DB.Preload(clause.Associations).Where("local_image is ?", nil).Where("image != ?", "").Where("download_status=?", Downloaded).Order("created_at desc").Find(&podcastItems)
	//fmt.Println("To be downloaded : " + string(len(podcastItems)))
	return &podcastItems, result.Error
}

func GetAllPodcastItemsToBeDownloaded() (*[]PodcastItem, error) {
	var podcastItems []PodcastItem
	result := DB.Preload(clause.Associations).Where("download_status=?", NotDownloaded).Find(&podcastItems)
	//fmt.Println("To be downloaded : " + string(len(podcastItems)))
	return &podcastItems, result.Error
}
func GetAllPodcastItemsAlreadyDownloaded() (*[]PodcastItem, error) {
	var podcastItems []PodcastItem
	result := DB.Select([]string{"id", "podcast_id", "download_path", "download_status"}).
		Where("download_status=?", Downloaded).Find(&podcastItems)
	return &podcastItems, result.Error
}

func GetPodcastEpisodeStats() (*[]PodcastItemStatsModel, error) {
	var stats []PodcastItemStatsModel
	result := DB.Model(&PodcastItem{}).Select("download_status,podcast_id, count(1) as count,sum(file_size) as size").Group("podcast_id,download_status").Find(&stats)
	return &stats, result.Error
}

// PodcastFailedStat is the number of queued episodes of a podcast whose last
// download attempt failed, with the most recent error.
type PodcastFailedStat struct {
	PodcastID     string
	Count         int
	DownloadError string
}

func GetPodcastFailedStats() ([]PodcastFailedStat, error) {
	var stats []PodcastFailedStat
	// With a single max() aggregate, SQLite takes the other bare columns
	// (download_error) from the row holding the maximum, i.e. the latest attempt.
	result := DB.Raw(`SELECT podcast_id, count(1) AS count, download_error, max(download_attempted_at) AS last_attempt
		FROM podcast_items
		WHERE download_status = ? AND download_error <> ''
		GROUP BY podcast_id`, NotDownloaded).Scan(&stats)
	return stats, result.Error
}

// DownloadFailure describes one queued episode whose last download failed.
type DownloadFailure struct {
	ID                  string     `json:"id"`
	Title               string     `json:"title"`
	PodcastID           string     `json:"podcastId"`
	PodcastTitle        string     `json:"podcastTitle"`
	DownloadError       string     `json:"error"`
	DownloadAttemptedAt *time.Time `json:"attemptedAt"`
}

func GetRecentDownloadFailures(limit int) ([]DownloadFailure, error) {
	var failures []DownloadFailure
	result := DB.Table("podcast_items").
		Select("podcast_items.id, podcast_items.title, podcast_items.podcast_id, podcasts.title AS podcast_title, podcast_items.download_error, podcast_items.download_attempted_at").
		Joins("LEFT JOIN podcasts ON podcasts.id = podcast_items.podcast_id").
		Where("podcast_items.download_status = ? AND podcast_items.download_error <> ''", NotDownloaded).
		Order("podcast_items.download_attempted_at DESC").
		Limit(limit).
		Scan(&failures)
	return failures, result.Error
}

// GetDownloadQueueCounts returns how many episodes are queued to download and
// how many of those failed on their last attempt.
func GetDownloadQueueCounts() (queued int64, failed int64, err error) {
	if err = DB.Model(&PodcastItem{}).Where("download_status = ?", NotDownloaded).Count(&queued).Error; err != nil {
		return
	}
	err = DB.Model(&PodcastItem{}).Where("download_status = ? AND download_error <> ''", NotDownloaded).Count(&failed).Error
	return
}

// SetPodcastItemDownloadError records a failed download attempt without
// touching any other column of the episode.
func SetPodcastItemDownloadError(id string, message string) error {
	now := time.Now()
	return DB.Model(&PodcastItem{}).Where("id = ?", id).
		Updates(map[string]interface{}{"download_error": message, "download_attempted_at": now}).Error
}

func GetPodcastEpisodeDiskStats() (PodcastItemConsolidateDiskStatsModel, error) {
	var stats []PodcastItemDiskStatsModel
	result := DB.Model(&PodcastItem{}).Select("download_status,count(1) as count,sum(file_size) as size").Group("download_status").Find(&stats)
	dict := make(map[DownloadStatus]int64)
	for _, stat := range stats {
		dict[stat.DownloadStatus] = stat.Size
	}

	toReturn := PodcastItemConsolidateDiskStatsModel{
		Downloaded:      dict[Downloaded],
		Downloading:     dict[Downloading],
		Deleted:         dict[Deleted],
		NotDownloaded:   dict[NotDownloaded],
		PendingDownload: dict[NotDownloaded] + dict[Downloading],
	}

	return toReturn, result.Error
}

func GetEpisodeNumber(podcastItemId, podcastId string) (int, error) {
	var id string
	var sequence int
	row := DB.Raw(`;With cte as(
		SELECT 
			id, 
			RANK() OVER (ORDER BY pub_date) as sequence 
		FROM 
			podcast_items
		WHERE
			podcast_id=?
	)
	select * 
	from cte 
	where id = ?
	`, podcastId, podcastItemId).Row()
	error := row.Scan(&id, &sequence)
	return sequence, error
}

func ForceSetLastEpisodeDate(podcastId string) {
	DB.Exec("update podcasts set last_episode = (select max(pi.pub_date) from podcast_items pi where pi.podcast_id = @id) where id = @id", sql.Named("id", podcastId))
}

func TogglePodcastPauseStatus(podcastId string, isPaused bool) error {

	tx := DB.Exec("update podcasts set is_paused = @isPaused where id = @id", sql.Named("id", podcastId), sql.Named("isPaused", isPaused))
	return tx.Error
}

func GetPodcastItemsByPodcastIdAndGUIDs(podcastId string, guids []string) (*[]PodcastItem, error) {
	var podcastItems []PodcastItem
	result := DB.Preload(clause.Associations).Where(&PodcastItem{PodcastID: podcastId}).Where("guid IN ?", guids).Find(&podcastItems)
	return &podcastItems, result.Error
}

// GetPodcastItemGUIDsByPodcastId returns the GUIDs of every stored episode of a podcast.
func GetPodcastItemGUIDsByPodcastId(podcastId string) ([]string, error) {
	var guids []string
	result := DB.Model(&PodcastItem{}).Where("podcast_id = ?", podcastId).Pluck("guid", &guids)
	return guids, result.Error
}

func GetPodcastItemByPodcastIdAndGUID(podcastId string, guid string, podcastItem *PodcastItem) error {

	result := DB.Preload(clause.Associations).Where(&PodcastItem{PodcastID: podcastId, GUID: guid}).First(&podcastItem)
	return result.Error
}
func GetPodcastByTitleAndAuthor(title string, author string, podcast *Podcast) error {

	result := DB.Preload(clause.Associations).Where(&Podcast{Title: title, Author: author}).First(&podcast)
	return result.Error
}

func CreatePodcast(podcast *Podcast) error {
	tx := DB.Create(&podcast)
	return tx.Error
}

func CreatePodcastItem(podcastItem *PodcastItem) error {
	tx := DB.Omit("Podcast").Create(&podcastItem)
	return tx.Error
}

// CreatePodcastItems inserts new episodes in a single transaction. SQLite syncs
// to disk on every commit, so inserting a big back catalogue one row per
// transaction took minutes and held the database busy the whole time.
func CreatePodcastItems(items []PodcastItem) error {
	var firstErr error
	err := DB.Transaction(func(tx *gorm.DB) error {
		for i := range items {
			if err := tx.Omit("Podcast").Create(&items[i]).Error; err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return firstErr
}

func UpdatePodcast(podcast *Podcast) error {
	tx := DB.Save(&podcast)
	return tx.Error
}
func UpdatePodcastItem(podcastItem *PodcastItem) error {
	tx := DB.Omit("Podcast").Save(&podcastItem)
	return tx.Error
}
func UpdateSettings(setting *Setting) error {
	tx := DB.Save(&setting)
	if tx.Error == nil {
		cacheSetting(setting)
	} else {
		invalidateSettingCache()
	}
	return tx.Error
}

// The settings row used to be read from the database on every single HTTP
// request (including every static file and every audio range request) and
// again inside most background tasks. It's now cached in memory and refreshed
// whenever it is saved.
var (
	settingCacheMu sync.RWMutex
	settingCache   *Setting
)

func cacheSetting(setting *Setting) {
	c := *setting
	settingCacheMu.Lock()
	settingCache = &c
	settingCacheMu.Unlock()
}

func invalidateSettingCache() {
	settingCacheMu.Lock()
	settingCache = nil
	settingCacheMu.Unlock()
}

// GetOrCreateSetting returns a copy of the settings, so callers may modify it freely.
func GetOrCreateSetting() *Setting {
	settingCacheMu.RLock()
	cached := settingCache
	settingCacheMu.RUnlock()
	if cached != nil {
		c := *cached
		return &c
	}

	var setting Setting
	result := DB.First(&setting)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		DB.Save(&Setting{})
		result = DB.First(&setting)
	}
	if result.Error == nil {
		cacheSetting(&setting)
	}
	return &setting
}

// SnapshotTo writes a consistent copy of the database to path.
func SnapshotTo(path string) error {
	return DB.Exec("VACUUM INTO ?", path).Error
}

func GetLock(name string) *JobLock {
	var jobLock JobLock
	result := DB.Where("name = ?", name).First(&jobLock)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return &JobLock{
			Name: name,
		}
	}
	return &jobLock
}
func Lock(name string, duration int) {
	jobLock := GetLock(name)
	if jobLock == nil {
		jobLock = &JobLock{
			Name: name,
		}
	}
	jobLock.Duration = duration
	jobLock.Date = time.Now()
	if jobLock.ID == "" {
		DB.Create(&jobLock)
	} else {
		DB.Save(&jobLock)
	}
}
func Unlock(name string) {
	jobLock := GetLock(name)
	if jobLock == nil {
		return
	}
	jobLock.Duration = 0
	jobLock.Date = time.Time{}
	DB.Save(&jobLock)
}

func UnlockMissedJobs() {
	var jobLocks []JobLock

	result := DB.Find(&jobLocks)
	if result.Error != nil {
		return
	}
	for _, job := range jobLocks {
		if (job.Date == time.Time{}) {
			continue
		}
		var duration time.Duration
		duration = time.Duration(job.Duration)
		d := job.Date.Add(time.Minute * duration)
		if d.Before(time.Now()) {
			fmt.Println(job.Name + " is unlocked")
			Unlock(job.Name)
		}
	}
}

func GetAllTags(sorting string) (*[]Tag, error) {
	var tags []Tag
	if sorting == "" {
		sorting = "created_at"
	}
	result := DB.Preload(clause.Associations).Order(sorting).Find(&tags)
	return &tags, result.Error
}

func GetTagById(id string) (*Tag, error) {
	var tag Tag
	result := DB.Preload(clause.Associations).
		First(&tag, "id=?", id)

	return &tag, result.Error
}
func GetTagsByIds(ids []string) (*[]Tag, error) {
	var tag []Tag
	result := DB.Preload(clause.Associations).Where("id in ?", ids).Find(&tag)

	return &tag, result.Error
}
func GetTagByLabel(label string) (*Tag, error) {
	var tag Tag
	result := DB.Preload(clause.Associations).
		First(&tag, "label=?", label)

	return &tag, result.Error
}

func CreateTag(tag *Tag) error {
	tx := DB.Omit("Podcasts").Create(&tag)
	return tx.Error
}
func UpdateTag(tag *Tag) error {
	tx := DB.Omit("Podcast").Save(&tag)
	return tx.Error
}
func AddTagToPodcast(id, tagId string) error {
	tx := DB.Exec("INSERT INTO `podcast_tags` (`podcast_id`,`tag_id`) VALUES (?,?) ON CONFLICT DO NOTHING", id, tagId)
	return tx.Error
}
func RemoveTagFromPodcast(id, tagId string) error {
	tx := DB.Exec("DELETE FROM `podcast_tags` WHERE `podcast_id`=? AND `tag_id`=?", id, tagId)
	return tx.Error
}

func UntagAllByTagId(tagId string) error {
	tx := DB.Exec("DELETE FROM `podcast_tags` WHERE `tag_id`=?", tagId)
	return tx.Error
}
