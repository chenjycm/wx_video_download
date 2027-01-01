package interceptor

import "encoding/json"

type ChannelMediaSpec struct {
	FileFormat       string  `json:"fileFormat"`
	FirstLoadBytes   int     `json:"first_load_bytes"`
	BitRate          int     `json:"bit_rate"`
	CodingFormat     string  `json:"coding_format"`
	DynamicRangeType int     `json:"dynamic_range_type"`
	Vfps             int     `json:"vfps"`
	Width            int     `json:"width"`
	Height           int     `json:"height"`
	DurationMs       int     `json:"duration_ms"`
	QualityScore     float64 `json:"quality_score"`
	VideoBitrate     int     `json:"video_bitrate"`
	AudioBitrate     int     `json:"audio_bitrate"`
	LevelOrder       int     `json:"level_order"`
	Bypass           string  `json:"bypass"`
	Is3az            int     `json:"is3az"`
}
type ChannelPicture struct {
	URL string `json:"url"`
}
type ChannelContact struct {
	Id        string `json:"id"`
	Nickname  string `json:"nickname"`
	AvatarURL string `json:"avatar_url"`
}
type ChannelMediaProfile struct {
	Type      string             `json:"type"` // media | picture | live
	Id        json.Number        `json:"id"`
	NonceId   string             `json:"nonce_id"`
	Title     string             `json:"title"`
	URL       string             `json:"url"`
	Key       json.Number        `json:"key"`
	CoverURL  string             `json:"cover_url"`
	Contact   ChannelContact     `json:"contact"`
	Spec      []ChannelMediaSpec `json:"spec"`
	Files     []ChannelPicture   `json:"files"`
	Size      int64              `json:"size"`
	Duration  int                `json:"duration"`
	CreatedAt int64              `json:"createtime"`
	SourceURL string             `json:"source_url"`
}
type FrontendTip struct {
	End          int     `json:"end"`
	Replace      int     `json:"replace"`
	IgnorePrefix int     `json:"ignore_prefix"`
	Prefix       *string `json:"prefix"`
	Msg          string  `json:"msg"`
}
type FrontendErrorTip struct {
	Alert int    `json:"alert"`
	Msg   string `json:"msg"`
}
