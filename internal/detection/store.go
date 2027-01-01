package detection

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

var ErrDownloadRunning = errors.New("仍有视频正在下载")

// MediaSpec 只保留界面展示与创建下载任务需要的画质字段。
type MediaSpec struct {
	FileFormat string `json:"file_format"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
}

type Contact struct {
	ID       string `json:"id,omitempty"`
	Nickname string `json:"nickname,omitempty"`
	Avatar   string `json:"avatar_url,omitempty"`
}

// Item 是从微信页面采集到的一条内容。URL 和解密 Key 只保存在本地进程内，
// 不通过列表接口暴露给前端。
type Item struct {
	ID            string      `json:"id"`
	ObjectID      string      `json:"object_id,omitempty"`
	NonceID       string      `json:"nonce_id,omitempty"`
	Type          string      `json:"type"`
	Title         string      `json:"title"`
	Contact       Contact     `json:"contact"`
	CoverURL      string      `json:"cover_url,omitempty"`
	SourceURL     string      `json:"source_url,omitempty"`
	Spec          []MediaSpec `json:"spec,omitempty"`
	Size          int64       `json:"size,omitempty"`
	SizeConfirmed bool        `json:"size_confirmed,omitempty"`
	Duration      int         `json:"duration,omitempty"`
	PublishedAt   int64       `json:"published_at,omitempty"`
	FirstSeenAt   time.Time   `json:"first_seen_at"`
	LastSeenAt    time.Time   `json:"last_seen_at"`

	URL                string  `json:"-"`
	Key                string  `json:"-"`
	DownloadTargetRoot string  `json:"-"`
	DownloadTargetPath string  `json:"-"`
	DownloadStatus     string  `json:"download_status,omitempty"`
	DownloadProgress   float64 `json:"download_progress,omitempty"`
	DownloadMessage    string  `json:"download_message,omitempty"`
	DownloadFilepath   string  `json:"download_filepath,omitempty"`
}

type Store struct {
	mu          sync.RWMutex
	items       map[string]*Item
	order       []string
	objectIndex map[string]string
}

// DefaultStore 供代理采集端与本地 API 在同一个进程内共享识别结果。
var DefaultStore = NewStore()

func NewStore() *Store {
	return &Store{
		items:       make(map[string]*Item),
		objectIndex: make(map[string]string),
	}
}

// Add 按对象 ID 去重。临时媒体地址可能会在刷新或事件重放时变化，
// 不能参与身份计算，否则同一个视频会在界面里出现多张卡片。
func (s *Store) Add(item Item) Item {
	now := time.Now()
	identity := objectIdentity(item)
	itemID := stableID(identity)
	item.FirstSeenAt = now
	item.LastSeenAt = now

	s.mu.Lock()
	defer s.mu.Unlock()

	if indexedID, ok := s.objectIndex[identity]; ok {
		itemID = indexedID
	}
	item.ID = itemID

	if existing, ok := s.items[item.ID]; ok {
		existing.Title = item.Title
		existing.Contact = item.Contact
		existing.CoverURL = item.CoverURL
		existing.SourceURL = item.SourceURL
		existing.Spec = item.Spec
		existing.Size = item.Size
		existing.SizeConfirmed = false
		existing.Duration = item.Duration
		existing.PublishedAt = item.PublishedAt
		existing.URL = item.URL
		existing.Key = item.Key
		existing.LastSeenAt = now
		return *existing
	}

	if len(s.order) >= 100 {
		oldest := s.order[0]
		if oldestItem, ok := s.items[oldest]; ok {
			delete(s.objectIndex, objectIdentity(*oldestItem))
		}
		s.order = s.order[1:]
		delete(s.items, oldest)
	}

	s.items[itemID] = &item
	s.objectIndex[identity] = itemID
	s.order = append(s.order, itemID)
	return item
}

func objectIdentity(item Item) string {
	if item.ObjectID != "" {
		return "object|" + item.ObjectID
	}
	return "url|" + item.URL
}

func (s *Store) List() []Item {
	s.mu.RLock()
	defer s.mu.RUnlock()

	items := make([]Item, 0, len(s.order))
	// 反向输出，让最近打开的内容排在最前面。
	for i := len(s.order) - 1; i >= 0; i-- {
		if item, ok := s.items[s.order[i]]; ok {
			items = append(items, *item)
		}
	}
	return items
}

func (s *Store) Get(id string) (Item, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	item, ok := s.items[id]
	if !ok {
		return Item{}, false
	}
	return *item, true
}

// Clear 清空识别列表。下载中的记录需要保留进度与目标路径，避免任务失去状态。
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, item := range s.items {
		if item.DownloadStatus == "running" {
			return ErrDownloadRunning
		}
	}
	clear(s.items)
	clear(s.objectIndex)
	s.order = nil
	return nil
}

// StartDownload 使用 CAS 语义防止同一个识别项被并发下载。
func (s *Store) StartDownload(id string, targetRootPath string, targetPath string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	item, ok := s.items[id]
	if !ok || item.DownloadStatus == "running" {
		return false
	}
	item.DownloadStatus = "running"
	item.DownloadProgress = 0
	item.DownloadMessage = "等待微信页面响应"
	item.DownloadFilepath = ""
	item.DownloadTargetRoot = targetRootPath
	item.DownloadTargetPath = targetPath
	return true
}

// UpdateDownloadProgress 只允许运行中的任务更新进度，避免乱序响应覆盖最终状态。
func (s *Store) UpdateDownloadProgress(id string, progress float64, message string, totalSize int64) bool {
	if progress < 0 {
		progress = 0
	}
	if progress > 100 {
		progress = 100
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	item, ok := s.items[id]
	if !ok || item.DownloadStatus != "running" {
		return false
	}
	item.DownloadProgress = progress
	item.DownloadMessage = message
	if totalSize > 0 {
		item.Size = totalSize
		item.SizeConfirmed = true
	}
	return true
}

// FinishDownload 保存最终文件路径。若文件接收接口已先完成，则保持原状态。
func (s *Store) FinishDownload(id string, filepath string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	item, ok := s.items[id]
	if !ok || item.DownloadStatus != "running" {
		return false
	}
	item.DownloadStatus = "done"
	item.DownloadProgress = 100
	item.DownloadMessage = "下载完成"
	item.DownloadFilepath = filepath
	return true
}

// FailDownload 保留具体失败原因，供管理页面直接展示。
func (s *Store) FailDownload(id string, message string) bool {
	if message == "" {
		message = "下载失败"
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	item, ok := s.items[id]
	if !ok || item.DownloadStatus != "running" {
		return false
	}
	item.DownloadStatus = "error"
	item.DownloadMessage = message
	return true
}

// FailRunningDownloads 用于服务停止时把仍在执行的中继任务标记为失败。
func (s *Store) FailRunningDownloads(message string) {
	if message == "" {
		message = "下载失败"
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, item := range s.items {
		if item.DownloadStatus == "running" {
			item.DownloadStatus = "error"
			item.DownloadMessage = message
		}
	}
}

func stableID(source string) string {
	sum := sha256.Sum256([]byte(source))
	return hex.EncodeToString(sum[:16])
}
