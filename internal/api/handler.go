package api

import (
	"archive/zip"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/GopeedLab/gopeed/pkg/base"
	downloadpkg "github.com/GopeedLab/gopeed/pkg/download"
	gopeedhttp "github.com/GopeedLab/gopeed/pkg/protocol/http"
	gopeedstream "github.com/GopeedLab/gopeed/pkg/protocol/stream"
	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"

	"wx_channel/internal/channels"
	"wx_channel/internal/detection"
	result "wx_channel/internal/util"
	"wx_channel/pkg/system"
	"wx_channel/pkg/util"
)

func (c *APIClient) handleSearchChannelsContact(ctx *gin.Context) {
	keyword := ctx.Query("keyword")
	resp, err := c.channels.SearchChannelsContact(keyword)
	if err != nil {
		result.Err(ctx, 400, err.Error())
		return
	}
	result.Ok(ctx, resp)
}
func (c *APIClient) handleFetchFeedListOfContact(ctx *gin.Context) {
	username := ctx.Query("username")
	next_marker := ctx.Query("next_marker")
	resp, err := c.channels.FetchChannelsFeedListOfContact(username, next_marker)
	if err != nil {
		result.Err(ctx, 400, err.Error())
		return
	}
	result.Ok(ctx, resp)
}

func (c *APIClient) handleFetchLiveReplayList(ctx *gin.Context) {
	username := ctx.Query("username")
	next_marker := ctx.Query("next_marker")
	resp, err := c.channels.FetchChannelsLiveReplayList(username, next_marker)
	if err != nil {
		result.Err(ctx, 400, err.Error())
		return
	}
	result.Ok(ctx, resp)
}

func (c *APIClient) handleFetchInteractionedFeedList(ctx *gin.Context) {
	flag := ctx.Query("flag")
	next_marker := ctx.Query("next_marker")
	resp, err := c.channels.FetchChannelsInteractionedFeedList(flag, next_marker)
	if err != nil {
		result.Err(ctx, 400, err.Error())
		return
	}
	result.Ok(ctx, resp)
}

type AtomAuthor struct {
	Name string `xml:"name"`
}

type AtomLink struct {
	Rel  string `xml:"rel,attr"`
	Href string `xml:"href,attr"`
}

type AtomContent struct {
	Type string `xml:"type,attr"`
	Body string `xml:",chardata"`
}

type AtomEntry struct {
	Title     string      `xml:"title"`
	ID        string      `xml:"id"`
	Updated   string      `xml:"updated"`
	Published string      `xml:"published"`
	Link      []AtomLink  `xml:"link"`
	Content   AtomContent `xml:"content"`
	Author    AtomAuthor  `xml:"author"`
}

type AtomFeed struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	Title   string      `xml:"title"`
	ID      string      `xml:"id"`
	Updated string      `xml:"updated"`
	Link    []AtomLink  `xml:"link"`
	Author  AtomAuthor  `xml:"author"`
	Entry   []AtomEntry `xml:"entry"`
}

func (c *APIClient) handleFetchFeedListOfContactRSS(ctx *gin.Context) {
	username := ctx.Query("username")
	next_marker := ctx.Query("next_marker")
	resp, err := c.channels.FetchChannelsFeedListOfContact(username, next_marker)
	if err != nil {
		result.Err(ctx, 400, err.Error())
		return
	}
	entries := make([]AtomEntry, 0, len(resp.Data.Object))
	for _, obj := range resp.Data.Object {
		var mediaURL, coverURL string
		if len(obj.ObjectDesc.Media) > 0 {
			m := obj.ObjectDesc.Media[0]
			video_url := m.URL + m.URLToken
			addr := c.cfg.Protocol + "://" + c.cfg.Hostname
			if c.cfg.Port != 80 {
				addr += ":" + strconv.Itoa(c.cfg.Port)
			}
			mediaURL = addr + "/play?url=" + url.QueryEscape(video_url) + "&key=" + m.DecodeKey
			coverURL = m.CoverUrl
		}

		desc := obj.ObjectDesc.Description
		if coverURL != "" && mediaURL != "" {
			desc = fmt.Sprintf(`<img src="%s" style="display: none;" /><video controls poster="%s"><source src="%s" type="video/mp4"></video><br/>%s`, coverURL, coverURL, mediaURL, desc)
		} else if coverURL != "" {
			desc = fmt.Sprintf(`<img src="%s" /><br/>%s`, coverURL, desc)
		}

		pubDate := time.Unix(int64(obj.CreateTime), 0).Format(time.RFC3339)

		entries = append(entries, AtomEntry{
			Title:     obj.ObjectDesc.Description,
			ID:        obj.ID,
			Updated:   pubDate,
			Published: pubDate,
			Link: []AtomLink{
				{Rel: "alternate", Href: mediaURL},
			},
			Content: AtomContent{
				Type: "html",
				Body: desc,
			},
			Author: AtomAuthor{
				Name: obj.Contact.Nickname,
			},
		})
	}

	// feedLink := "https://channels.weixin.qq.com"
	if len(resp.Data.Object) > 0 {
		// Use the first object's contact info for the feed (assuming all are from same contact if username was provided)
		// Or just use the response contact info
	}

	links := []AtomLink{
		{Rel: "self", Href: "http://" + ctx.Request.Host + ctx.Request.RequestURI},
		{Rel: "alternate", Href: "https://channels.weixin.qq.com"},
	}

	if resp.Data.ContinueFlag != 0 && resp.Data.LastBuffer != "" {
		u := ctx.Request.URL
		q := u.Query()
		q.Set("next_marker", resp.Data.LastBuffer)
		u.RawQuery = q.Encode()
		nextLink := "http://" + ctx.Request.Host + u.String()
		links = append(links, AtomLink{Rel: "next", Href: nextLink})
	}

	atom := AtomFeed{
		Title:   resp.Data.Contact.Nickname,
		ID:      resp.Data.Contact.Username, // Using username as ID
		Updated: time.Now().Format(time.RFC3339),
		Link:    links,
		Author: AtomAuthor{
			Name: resp.Data.Contact.Nickname,
		},
		Entry: entries,
	}

	ctx.Header("Content-Type", "application/atom+xml; charset=utf-8")
	ctx.XML(http.StatusOK, atom)
}

func (c *APIClient) handleFetchFeedProfile(ctx *gin.Context) {
	oid := ctx.Query("oid")
	uid := ctx.Query("nid")
	url := ctx.Query("url")
	eid := ctx.Query("eid")
	resp, err := c.channels.FetchChannelsFeedProfile(oid, uid, url, eid)
	if err != nil {
		result.Err(ctx, 400, err.Error())
		return
	}
	result.Ok(ctx, resp)
}

type FeedDownloadTaskBody struct {
	Id       string `json:"id"`
	NonceId  string `json:"nonce_id"`
	URL      string `json:"url"`
	Title    string `json:"title"`
	Filename string `json:"filename"`
	Key      int    `json:"key"`
	Spec     string `json:"spec"`
	Suffix   string `json:"suffix"`
}

var (
	errDownloadTaskDuplicate = errors.New("已存在该下载内容")
	errDownloadTaskFilename  = errors.New("不合法的文件名")
	errFFmpegUnavailable     = errors.New("下载 mp3 需要支持 ffmpeg 命令")
)

func (c *APIClient) createFeedDownloadTask(body *FeedDownloadTaskBody) (string, error) {
	if c.downloader == nil {
		return "", errors.New("请先初始化 downloader")
	}
	if body.Suffix == ".mp3" && !system.ExistingCommand("ffmpeg") {
		return "", errFFmpegUnavailable
	}
	if tasks := c.downloader.GetTasks(); tasks != nil && c.check_existing_feed(tasks, body) {
		return "", errDownloadTaskDuplicate
	}
	filename, dir, err := c.formatter.ProcessFilename(body.Filename)
	if err != nil {
		return "", fmt.Errorf("%w: %v", errDownloadTaskFilename, err)
	}
	connections := c.resolve_connections(body.URL)
	id, err := c.downloader.CreateDirect(
		&base.Request{
			URL: body.URL,
			Labels: map[string]string{
				"id":       body.Id,
				"nonce_id": body.NonceId,
				"title":    body.Title,
				"key":      strconv.Itoa(body.Key),
				"spec":     body.Spec,
				"suffix":   body.Suffix,
			},
		},
		&base.Options{
			Name: filename + body.Suffix,
			Path: filepath.Join(c.cfg.DownloadDir, dir),
			Extra: &gopeedhttp.OptsExtra{
				Connections: connections,
			},
		},
	)
	if err != nil {
		c.logger.Error().Interface("body", body).Err(err).Msg("创建任务失败")
		return "", fmt.Errorf("创建任务失败：%w", err)
	}
	task := c.downloader.GetTask(id)
	if task != nil {
		c.channels.Broadcast(APIClientWSMessage{
			Type: "event",
			Data: map[string]interface{}{"task": task},
		})
	}
	return id, nil
}

func (c *APIClient) handleCreateFeedDownloadTask(ctx *gin.Context) {
	var body FeedDownloadTaskBody
	if err := ctx.ShouldBindJSON(&body); err != nil {
		result.Err(ctx, 400, "不合法的参数")
		return
	}
	if body.Id == "" {
		result.Err(ctx, 400, "缺少 feed id 参数")
		return
	}
	id, err := c.createFeedDownloadTask(&body)
	if err != nil {
		code := 500
		if errors.Is(err, errFFmpegUnavailable) {
			code = 3001
		} else if errors.Is(err, errDownloadTaskDuplicate) {
			code = 409
		} else if errors.Is(err, errDownloadTaskFilename) {
			code = 409
		}
		result.Err(ctx, code, err.Error())
		return
	}
	result.Ok(ctx, gin.H{"id": id})
}

type DownloadTaskPayload struct {
	URL      string
	Filename string
	Dir      string
	Extra    map[string]string
}

func (c *APIClient) handleDetectionList(ctx *gin.Context) {
	result.Ok(ctx, gin.H{"list": c.detections.List()})
}

func (c *APIClient) handleClearDetections(ctx *gin.Context) {
	if err := c.detections.Clear(); err != nil {
		result.Err(ctx, 409, err.Error())
		return
	}
	result.Ok(ctx, nil)
}

type DetectionRelayPayload struct {
	ID   string `json:"id"`
	URL  string `json:"url"`
	Key  string `json:"key"`
	Spec string `json:"spec"`
}

type DetectionProgressBody struct {
	Stage     string  `json:"stage"`
	Progress  float64 `json:"progress"`
	Message   string  `json:"message"`
	TotalSize int64   `json:"total_size"`
}

type DetectionFrontendResponse struct {
	ErrCode  int    `json:"errCode"`
	ErrMsg   string `json:"errMsg"`
	Filepath string `json:"filepath"`
}

func (c *APIClient) handleCreateDetectionDownloadTask(ctx *gin.Context) {
	item, ok := c.detections.Get(ctx.Param("id"))
	if !ok {
		result.Err(ctx, 404, "没有找到该视频，请重新在微信中打开")
		return
	}
	if item.Type != "media" {
		result.Err(ctx, 400, "当前仅支持普通视频下载")
		return
	}

	// 桌面识别下载固定使用原始视频，避免规格选择与实际下载结果不一致。
	spec := "original"

	target, err := c.prepareDetectionTarget(c.buildDetectionFilename(item, spec), ".mp4")
	if err != nil {
		result.Err(ctx, 500, "生成保存路径失败："+err.Error())
		return
	}
	if !c.detections.StartDownload(item.ID, c.cfg.DownloadDir, target) {
		result.Err(ctx, 409, "该视频正在通过微信页面下载")
		return
	}

	payload := DetectionRelayPayload{
		ID:   item.ID,
		URL:  appendSpec(item.URL, spec),
		Key:  item.Key,
		Spec: spec,
	}
	go c.runDetectionRelayDownload(payload, target)
	result.Ok(ctx, gin.H{"id": item.ID})
}

func (c *APIClient) prepareDetectionTarget(filename string, suffix string) (string, error) {
	c.formatterMu.Lock()
	defer c.formatterMu.Unlock()

	candidate := filename
	for counter := 2; ; counter++ {
		name, dir, err := c.formatter.ProcessFilename(candidate)
		if err != nil {
			return "", fmt.Errorf("%w: %v", errDownloadTaskFilename, err)
		}
		// 后缀在清理后再拼接，避免极端长标题触发文件名截断时丢失 .mp4。
		if suffix != "" && !strings.HasSuffix(name, suffix) {
			name += suffix
		}
		target := filepath.Join(c.cfg.DownloadDir, dir, name)
		if _, err := os.Stat(target); os.IsNotExist(err) {
			return target, nil
		} else if err != nil {
			return "", fmt.Errorf("检查保存路径失败：%w", err)
		}

		// 重启后内存去重表可能为空，这里再按磁盘文件兜底，避免覆盖旧视频。
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		candidate = filepath.Join(dir, fmt.Sprintf("%s_%d", stem, counter))
	}
}

func (c *APIClient) runDetectionRelayDownload(payload DetectionRelayPayload, target string) {
	resp, err := c.channels.RequestFrontend(
		"key:channels:download_media",
		payload,
		30*time.Minute,
	)
	if err != nil {
		c.detections.FailDownload(payload.ID, "微信页面下载失败："+err.Error())
		return
	}

	var frontend_resp DetectionFrontendResponse
	if err := json.Unmarshal(resp.Data, &frontend_resp); err != nil {
		c.detections.FailDownload(payload.ID, "微信页面返回结果异常："+err.Error())
		return
	}
	if frontend_resp.ErrCode != 0 {
		message := frontend_resp.ErrMsg
		if message == "" {
			message = "未知错误"
		}
		c.detections.FailDownload(payload.ID, "微信页面下载失败："+message)
		return
	}

	filepath := frontend_resp.Filepath
	if filepath == "" {
		filepath = target
	}
	c.detections.FinishDownload(payload.ID, filepath)
}

func (c *APIClient) handleUpdateDetectionProgress(ctx *gin.Context) {
	var body DetectionProgressBody
	if err := ctx.ShouldBindJSON(&body); err != nil {
		result.Err(ctx, 400, "不合法的进度参数")
		return
	}
	message := body.Message
	if message == "" {
		message = map[string]string{
			"download": "微信页面下载中",
			"decrypt":  "正在解密视频",
			"upload":   "正在保存到本机",
		}[body.Stage]
	}
	if message == "" {
		message = "正在处理视频"
	}
	if !c.detections.UpdateDownloadProgress(ctx.Param("id"), body.Progress, message, body.TotalSize) {
		result.Err(ctx, 409, "当前视频没有正在执行的下载任务")
		return
	}
	result.Ok(ctx, gin.H{"id": ctx.Param("id")})
}

func (c *APIClient) handleReceiveDetectionFile(ctx *gin.Context) {
	id := ctx.Param("id")
	item, ok := c.detections.Get(id)
	if !ok || item.DownloadStatus != "running" || item.DownloadTargetPath == "" {
		result.Err(ctx, 409, "当前视频没有正在执行的下载任务")
		return
	}

	target := item.DownloadTargetPath
	if !filepath.IsAbs(target) {
		result.Err(ctx, 500, "保存路径异常，请重新发起下载")
		return
	}
	// 下载发起时已经固定目标目录；中途修改设置不应让已开始的下载失效。
	relative_target, err := filepath.Rel(item.DownloadTargetRoot, target)
	if err != nil || strings.HasPrefix(relative_target, "..") {
		result.Err(ctx, 500, "保存路径超出下载目录，请重新发起下载")
		return
	}

	target_dir := filepath.Dir(target)
	if err := os.MkdirAll(target_dir, 0755); err != nil {
		c.detections.FailDownload(id, "创建下载目录失败："+err.Error())
		result.Err(ctx, 500, "创建下载目录失败："+err.Error())
		return
	}

	var source io.Reader = ctx.Request.Body
	if item.Key != "" {
		key, err := strconv.ParseUint(item.Key, 10, 64)
		if err != nil {
			c.detections.FailDownload(id, "视频解密参数异常，请重新在微信中打开")
			result.Err(ctx, 400, "视频解密参数异常，请重新在微信中打开")
			return
		}
		// 视频号只加密文件开头 128KB，后端解密可避免依赖微信页面的 WASM 初始化状态。
		source = channels.NewDecryptReader(ctx.Request.Body, key, 0, 131072)
	}

	temp_file, err := os.CreateTemp(target_dir, ".wx-channels-relay-*.tmp")
	if err != nil {
		c.detections.FailDownload(id, "创建临时文件失败："+err.Error())
		result.Err(ctx, 500, "创建临时文件失败："+err.Error())
		return
	}
	temp_path := temp_file.Name()
	defer func() {
		temp_file.Close()
		_ = os.Remove(temp_path)
	}()

	written, err := io.Copy(temp_file, source)
	if err != nil {
		c.detections.FailDownload(id, "接收视频数据失败："+err.Error())
		result.Err(ctx, 500, "接收视频数据失败："+err.Error())
		return
	}
	if written == 0 {
		c.detections.FailDownload(id, "微信页面返回的视频数据为空")
		result.Err(ctx, 400, "微信页面返回的视频数据为空")
		return
	}
	if err := temp_file.Sync(); err != nil {
		c.detections.FailDownload(id, "写入磁盘失败："+err.Error())
		result.Err(ctx, 500, "写入磁盘失败："+err.Error())
		return
	}
	if err := temp_file.Close(); err != nil {
		c.detections.FailDownload(id, "关闭临时文件失败："+err.Error())
		result.Err(ctx, 500, "关闭临时文件失败："+err.Error())
		return
	}
	if err := os.Chmod(temp_path, 0644); err != nil {
		c.detections.FailDownload(id, "设置文件权限失败："+err.Error())
		result.Err(ctx, 500, "设置文件权限失败："+err.Error())
		return
	}
	if err := os.Rename(temp_path, target); err != nil {
		c.detections.FailDownload(id, "保存视频失败："+err.Error())
		result.Err(ctx, 500, "保存视频失败："+err.Error())
		return
	}

	c.detections.FinishDownload(id, target)
	result.Ok(ctx, gin.H{"id": id, "filepath": target})
}

func appendSpec(target_url, spec string) string {
	if target_url == "" || spec == "" {
		return target_url
	}
	separator := "&"
	if !strings.Contains(target_url, "?") {
		separator = "?"
	}
	return target_url + separator + "X-snsvideoflag=" + spec
}

func (c *APIClient) buildDetectionFilename(item detection.Item, spec string) string {
	short_title := truncateRunes(item.Title, 8)
	default_name := short_title
	if default_name == "" {
		default_name = item.ObjectID
	}
	if default_name == "" {
		default_name = strconv.FormatInt(time.Now().Unix(), 10)
	}

	_ = spec
	// 桌面识别下载固定使用短标题，避免把 xWT111 这类内部规格代号写进文件名。
	return default_name
}

func truncateRunes(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "..."
}

type SettingsPayload struct {
	DownloadDir string `json:"downloadDir"`
}

func (c *APIClient) handleFetchSettings(ctx *gin.Context) {
	result.Ok(ctx, SettingsPayload{
		DownloadDir: c.cfg.DownloadDir,
	})
}

func (c *APIClient) handleUpdateSettings(ctx *gin.Context) {
	var body SettingsPayload
	if err := ctx.ShouldBindJSON(&body); err != nil {
		result.Err(ctx, 400, "不合法的参数")
		return
	}
	if strings.TrimSpace(body.DownloadDir) == "" {
		result.Err(ctx, 400, "下载目录不能为空")
		return
	}
	download_dir, err := filepath.Abs(body.DownloadDir)
	if err != nil {
		result.Err(ctx, 400, "下载目录路径不合法")
		return
	}
	if err := os.MkdirAll(download_dir, 0755); err != nil {
		result.Err(ctx, 400, "创建下载目录失败："+err.Error())
		return
	}

	viper.Set("download.dir", download_dir)
	if err := c.cfg.Original.Save(); err != nil {
		result.Err(ctx, 500, "保存配置失败："+err.Error())
		return
	}
	c.cfg.DownloadDir = download_dir
	c.formatter = util.NewFilenameProcessor(download_dir, make(map[string]int))
	if downloader_cfg, err := c.downloader.GetConfig(); err == nil {
		downloader_cfg.DownloadDir = download_dir
		_ = c.downloader.PutConfig(downloader_cfg)
	}
	result.Ok(ctx, SettingsPayload{
		DownloadDir: download_dir,
	})
}

func (c *APIClient) handleCreateDownloadTask(ctx *gin.Context) {
	var body DownloadTaskPayload
	if err := ctx.ShouldBindJSON(&body); err != nil {
		result.Err(ctx, 400, "不合法的参数")
		return
	}
	id, err := c.downloader.CreateDirect(
		&base.Request{
			URL:    body.URL,
			Labels: body.Extra,
		},
		&base.Options{
			Name: body.Filename,
			Path: filepath.Join(c.cfg.DownloadDir, body.Dir),
			Extra: &gopeedhttp.OptsExtra{
				Connections: 1,
			},
		},
	)
	if err != nil {
		result.Err(ctx, 500, "创建任务失败："+err.Error())
		return
	}
	result.Ok(ctx, gin.H{"id": id})
}

func (c *APIClient) handleFetchTaskList(ctx *gin.Context) {
	status := ctx.Query("status")
	page_str := ctx.Query("page")
	page_size_str := ctx.Query("page_size")

	filter := &downloadpkg.TaskFilter{}
	if status != "" && status != "all" {
		filter.Statuses = []base.Status{base.Status(status)}
	}
	list := c.downloader.GetTasksByFilter(filter)
	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	total := len(list)
	page_num, err := strconv.Atoi(page_str)
	if err != nil {
		page_num = 1
	}
	page_size_num, err := strconv.Atoi(page_size_str)
	if err != nil {
		page_size_num = 20
	}
	start := (page_num - 1) * page_size_num
	if start > total {
		start = total
	}
	end := start + page_size_num
	if end > total {
		end = total
	}
	result.Ok(ctx, gin.H{
		"list":      list[start:end],
		"total":     total,
		"page":      page_num,
		"page_size": page_size_num,
	})
}

type LiveDownloadTaskBody struct {
	Url       string            `json:"url"`
	Name      string            `json:"name"`
	UserAgent string            `json:"userAgent"`
	Headers   map[string]string `json:"headers"`
}

func (c *APIClient) handleCreateLiveTask(ctx *gin.Context) {
	var body LiveDownloadTaskBody
	if err := ctx.ShouldBindJSON(&body); err != nil {
		result.Err(ctx, 400, "不合法的参数")
		return
	}
	if body.Url == "" {
		result.Err(ctx, 400, "缺少 url 参数")
		return
	}

	name := body.Name
	if name == "" {
		// Try to parse from URL or use timestamp
		u, _ := url.Parse(body.Url)
		if u != nil {
			name = filepath.Base(u.Path)
		}
		if name == "" || name == "." || name == "/" {
			name = fmt.Sprintf("live_%d.mp4", time.Now().Unix())
		}
	}
	if !strings.HasSuffix(name, ".mp4") && !strings.HasSuffix(name, ".ts") && !strings.HasSuffix(name, ".flv") && !strings.HasSuffix(name, ".mkv") {
		name += ".mp4"
	}

	reqExtra := &gopeedstream.ReqExtra{
		Header: make(map[string]string),
	}
	if body.UserAgent != "" {
		reqExtra.Header["User-Agent"] = body.UserAgent
	}
	for k, v := range body.Headers {
		reqExtra.Header[k] = v
	}

	id, err := c.downloader.CreateDirect(
		&base.Request{
			URL:   body.Url,
			Extra: reqExtra,
			Labels: map[string]string{
				"type": "live",
			},
		},
		&base.Options{
			Name: name,
			Path: c.cfg.DownloadDir,
		},
	)
	if err != nil {
		result.Err(ctx, 500, "创建任务失败: "+err.Error())
		return
	}
	task := c.downloader.GetTask(id)
	if task != nil {
		c.channels.Broadcast(APIClientWSMessage{
			Type: "event",
			Data: map[string]interface{}{
				"task": task,
			},
		})
	}
	result.Ok(ctx, gin.H{"id": id})
}

// 批量创建下载任务
func (c *APIClient) handleBatchCreateTask(ctx *gin.Context) {
	var body struct {
		Feeds []FeedDownloadTaskBody `json:"feeds"`
	}
	if err := ctx.ShouldBindJSON(&body); err != nil {
		result.Err(ctx, 400, "不合法的参数")
		return
	}
	tasks := c.downloader.GetTasks()
	existing_task_map := make(map[string]int)
	for _, t := range tasks {
		if t == nil || t.Meta == nil || t.Meta.Req == nil || t.Meta.Req.Labels == nil {
			continue
		}
		key := fmt.Sprintf("%s|%s|%s", t.Meta.Req.Labels["id"], t.Meta.Req.Labels["spec"], t.Meta.Req.Labels["suffix"])
		existing_task_map[key] = 1
	}
	task, err := buildBatchCreateTask(c, existing_task_map, body.Feeds, c.cfg.DownloadDir)
	if err != nil {
		result.Err(ctx, 500, "文件名处理失败: "+err.Error())
		return
	}
	if len(task.Reqs) == 0 {
		result.Ok(ctx, gin.H{"ids": []string{}})
		return
	}
	// start := time.Now()
	ids, err := c.downloader.CreateDirectBatch(task)
	if err != nil {
		c.logger.Error().Interface("body", body).Err(err).Msg("创建任务失败")
		result.Err(ctx, 500, "创建任务失败: "+err.Error())
		return
	}
	var batchTasks []interface{}
	for _, id := range ids {
		task := c.downloader.GetTask(id)
		if task != nil {
			batchTasks = append(batchTasks, task)
		}
	}
	if len(batchTasks) > 0 {
		c.channels.Broadcast(APIClientWSMessage{
			Type: "batch_tasks",
			Data: batchTasks,
		})
	}
	result.Ok(ctx, gin.H{"ids": ids})
}

func buildBatchCreateTask(c *APIClient, existing_task_map map[string]int, feeds []FeedDownloadTaskBody, download_dir string) (*base.CreateTaskBatch, error) {
	var items []map[string]string
	for _, req := range feeds {
		key := fmt.Sprintf("%s|%s|%s", req.Id, req.Spec, req.Suffix)
		_, exists := existing_task_map[key]
		if exists {
			continue
		}
		items = append(items, map[string]string{
			"id":       req.Id,
			"nonce_id": req.NonceId,
			"title":    req.Title,
			"key":      strconv.Itoa(req.Key),
			"spec":     req.Spec,
			"suffix":   req.Suffix,
			"url":      req.URL,
			"name":     req.Filename,
		})
	}
	if len(items) == 0 {
		return &base.CreateTaskBatch{}, nil
	}
	task := base.CreateTaskBatch{}
	for _, item := range items {
		filename, dir, err := c.formatter.ProcessFilename(item["name"] + item["suffix"])
		if err != nil {
			continue
		}
		url := item["url"]
		task.Reqs = append(task.Reqs, &base.CreateTaskBatchItem{
			Req: &base.Request{
				URL: url,
				Labels: map[string]string{
					"id":       item["id"],
					"nonce_id": item["nonce_id"],
					"title":    item["title"],
					"key":      item["key"],
					"spec":     item["spec"],
					"suffix":   item["suffix"],
				},
			},
			Opts: &base.Options{
				Name: filename,
				Path: filepath.Join(download_dir, dir),
			},
		})
	}
	return &task, nil
}

func (c *APIClient) handleCreateChannelsTask(ctx *gin.Context) {
	var body struct {
		Oid   string `json:"oid"`
		Nid   string `json:"nid"`
		Eid   string `json:"eid"`
		URL   string `json:"url"`
		MP3   bool   `json:"mp3"`   // 是否下载为 mp3
		Cover bool   `json:"cover"` // 是否下载封面
	}
	if err := ctx.ShouldBindJSON(&body); err != nil {
		result.Err(ctx, 400, "不合法的参数")
		return
	}
	if body.Oid == "" && body.Nid == "" && body.URL == "" && body.Eid == "" {
		result.Err(ctx, 400, "缺少参数")
		return
	}

	payload, err := c.createFeedTaskBody(body.Oid, body.Nid, body.URL, body.Eid, body.MP3, body.Cover)
	if err != nil {
		result.Err(ctx, 500, err.Error())
		return
	}

	if payload.Id == "" {
		result.Err(ctx, 400, "缺少 feed id 参数")
		return
	}
	if payload.Suffix == ".mp3" {
		has_ffmpeg := system.ExistingCommand("ffmpeg")
		if !has_ffmpeg {
			result.Err(ctx, 3001, "下载 mp3 需要支持 ffmpeg 命令")
			return
		}
	}
	tasks := c.downloader.GetTasks()
	existing := c.check_existing_feed(tasks, payload)
	if existing {
		result.Err(ctx, 409, "已存在该下载内容")
		// ctx.JSON(http.StatusOK, Response{Code: 409, Msg: , Data: body})
		return
	}
	filename, dir, err := c.formatter.ProcessFilename(payload.Filename)
	if err != nil {
		result.Err(ctx, 409, "不合法的文件名，"+err.Error())
		return
	}
	connections := c.resolve_connections(payload.URL)
	id, err := c.downloader.CreateDirect(
		&base.Request{
			URL: payload.URL,
			Labels: map[string]string{
				"id":     payload.Id,
				"title":  payload.Title,
				"key":    strconv.Itoa(payload.Key),
				"spec":   payload.Spec,
				"suffix": payload.Suffix,
			},
		},
		&base.Options{
			Name: filename + payload.Suffix,
			Path: filepath.Join(c.cfg.DownloadDir, dir),
			Extra: &gopeedhttp.OptsExtra{
				Connections: connections,
			},
		},
	)
	if err != nil {
		result.Err(ctx, 500, "下载失败")
		return
	}
	task := c.downloader.GetTask(id)
	if task != nil {
		c.channels.Broadcast(APIClientWSMessage{
			Type: "event",
			Data: map[string]interface{}{
				"task": task,
			},
		})
	}
	result.Ok(ctx, gin.H{"id": id})
}

func (c *APIClient) handleStartTask(ctx *gin.Context) {
	var body struct {
		Id string `json:"id"`
	}
	if err := ctx.ShouldBindJSON(&body); err != nil {
		result.Err(ctx, 400, "不合法的参数")
		return
	}
	if body.Id == "" {
		result.Err(ctx, 400, "缺少 feed id 参数")
		return
	}
	c.downloader.Continue(&downloadpkg.TaskFilter{
		IDs: []string{body.Id},
	})
	result.Ok(ctx, gin.H{"id": body.Id})
}

func (c *APIClient) handlePauseTask(ctx *gin.Context) {
	var body struct {
		Id string `json:"id"`
	}
	if err := ctx.ShouldBindJSON(&body); err != nil {
		result.Err(ctx, 400, "不合法的参数")
		return
	}
	if body.Id == "" {
		result.Err(ctx, 400, "缺少 feed id 参数")
		return
	}
	c.downloader.Pause(&downloadpkg.TaskFilter{
		IDs: []string{body.Id},
	})
	result.Ok(ctx, gin.H{"id": body.Id})
}

func (c *APIClient) handleResumeTask(ctx *gin.Context) {
	var body struct {
		Id string `json:"id"`
	}
	if err := ctx.ShouldBindJSON(&body); err != nil {
		result.Err(ctx, 400, "不合法的参数")
		return
	}
	if body.Id == "" {
		result.Err(ctx, 400, "缺少 feed id 参数")
		return
	}
	c.downloader.Continue(&downloadpkg.TaskFilter{
		IDs: []string{body.Id},
	})
	result.Ok(ctx, gin.H{"id": body.Id})
}

func (c *APIClient) handleDeleteTask(ctx *gin.Context) {
	var body struct {
		Id string `json:"id"`
	}
	if err := ctx.ShouldBindJSON(&body); err != nil {
		result.Err(ctx, 400, "不合法的参数")
		return
	}
	if body.Id == "" {
		result.Err(ctx, 400, "缺少 feed id 参数")
		return
	}
	c.downloader.Delete(&downloadpkg.TaskFilter{
		IDs: []string{body.Id},
	}, true)
	result.Ok(ctx, gin.H{"id": body.Id})
}

func (c *APIClient) handleClearTasks(ctx *gin.Context) {
	c.downloader.Delete(nil, true)
	c.channels.Broadcast(APIClientWSMessage{
		Type: "clear",
		Data: c.downloader.GetTasks(),
	})
	result.Ok(ctx, nil)
}

func (c *APIClient) handleIndex(ctx *gin.Context) {
	ctx.Header("Content-Type", "text/html; charset=utf-8")
	ctx.Data(http.StatusOK, "text/html; charset=utf-8", files.HTMLHome)
}

func (c *APIClient) handlePlay(ctx *gin.Context) {
	target_url := ctx.Query("url")
	if target_url == "" {
		result.Err(ctx, 400, "missing targetURL")
		return
	}
	if !strings.HasPrefix(target_url, "http") {
		target_url = "https://" + target_url
	}
	if _, err := url.Parse(target_url); err != nil {
		result.Err(ctx, 400, "Invalid URL")
		return
	}
	decrypt_key_str := ctx.Query("key")
	decryptor := channels.NewChannelsVideoDecryptor()
	if decrypt_key_str != "" {
		decryptKey, err := strconv.ParseUint(decrypt_key_str, 0, 64)
		if err != nil {
			result.Err(ctx, 400, "invalid decryptKey")
			return
		}
		decryptor.DecryptOnlyInline(ctx.Writer, ctx.Request, target_url, decryptKey, 131072)
		return
	}
	decryptor.SimpleProxy(target_url, ctx.Writer, ctx.Request)
}

func (c *APIClient) handleOpenDownloadDir(ctx *gin.Context) {
	dir := c.cfg.DownloadDir
	if err := system.Open(dir); err != nil {
		result.Err(ctx, 500, err.Error())
		return
	}
	result.Ok(ctx, nil)
}

type OpenFolderAndHighlightFileBody struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// 在打开文件夹并选中指定文件
func (c *APIClient) handleHighlightFileInFolder(ctx *gin.Context) {
	var body OpenFolderAndHighlightFileBody
	if err := ctx.ShouldBindJSON(&body); err != nil {
		result.Err(ctx, 400, err.Error())
		return
	}
	if body.Path == "" || body.Name == "" {
		result.Err(ctx, 400, "Missing the `path` or `name`")
		return
	}
	full_filepath := filepath.Join(body.Path, body.Name)
	_, err := os.Stat(full_filepath)
	if err != nil {
		result.Err(ctx, 500, "找不到文件")
		return
	}
	if err := system.ShowInExplorer(full_filepath); err != nil {
		result.Err(ctx, 500, err.Error())
		return
	}
	result.Ok(ctx, nil)
}

// 根据任务ID流式返回视频
func (c *APIClient) handleStreamVideo(ctx *gin.Context) {
	path := ctx.Query("path")
	if path == "" {
		task_id := ctx.Query("id")
		if task_id != "" {
			task := c.downloader.GetTask(task_id)
			if task != nil && task.Meta != nil && task.Meta.Opts != nil {
				path = filepath.Join(task.Meta.Opts.Path, task.Meta.Opts.Name)
			}
		}
	}

	if path == "" {
		result.Err(ctx, 400, "missing path or id")
		return
	}

	_, err := os.Stat(path)
	if err != nil {
		result.Err(ctx, 404, "file not found")
		return
	}
	ctx.File(path)
}

func (c *APIClient) handleStreamImage(ctx *gin.Context) {
	c.handleStreamVideo(ctx)
}

func (c *APIClient) handlePreviewFile(ctx *gin.Context) {
	content := files.HTMLPreview
	ctx.Header("Content-Type", "text/html; charset=utf-8")
	ctx.String(200, string(content))
}

func (c *APIClient) handleFetchTaskProfile(ctx *gin.Context) {
	id := ctx.Query("id")
	if id == "" {
		result.Err(ctx, 400, "missing task id")
		return
	}
	task := c.downloader.GetTask(id)
	if task == nil {
		result.Err(ctx, 404, "task not found")
		return
	}
	if task.Meta == nil || task.Meta.Req == nil {
		result.Err(ctx, 400, "invalid task meta")
		return
	}
	result.Ok(ctx, gin.H{
		"path": task.Meta.Opts.Path,
		"name": task.Meta.Opts.Name,
	})
}

func (c *APIClient) handleFetchFile(ctx *gin.Context) {
	path := ctx.Query("path")
	if path == "" {
		result.Err(ctx, 400, "missing path")
		return
	}
	// Check if file exists
	fi, err := os.Stat(path)
	if err != nil {
		result.Err(ctx, 404, "file not found")
		return
	}
	if fi.IsDir() {
		result.Err(ctx, 400, "path is a directory")
		return
	}

	ext := strings.ToLower(filepath.Ext(path))
	if c.isImage(ext) {
		result.Ok(ctx, gin.H{
			"type": "image",
			"url":  "/file?path=" + url.QueryEscape(path),
		})
		return
	}

	if ext == ".mp3" || (c.isVideoOrImage(ext) && !c.isImage(ext)) {
		result.Ok(ctx, gin.H{
			"type": "video",
			"url":  "/file?path=" + url.QueryEscape(path),
		})
		return
	}

	if ext == ".zip" {
		r, err := zip.OpenReader(path)
		if err != nil {
			result.Err(ctx, 500, fmt.Sprintf("failed to open zip: %v", err))
			return
		}
		defer r.Close()

		var images []map[string]string
		for _, f := range r.File {
			fExt := strings.ToLower(filepath.Ext(f.Name))
			if c.isImage(fExt) {
				rc, err := f.Open()
				if err != nil {
					continue
				}
				if f.FileInfo().Size() > 10*1024*1024 { // 10MB limit
					rc.Close()
					continue
				}
				data, err := io.ReadAll(rc)
				rc.Close()
				if err != nil {
					continue
				}

				base64Str := base64.StdEncoding.EncodeToString(data)
				mimeType := c.getMimeType(fExt)
				imgSrc := fmt.Sprintf("data:%s;base64,%s", mimeType, base64Str)
				images = append(images, map[string]string{
					"name": f.Name,
					"url":  imgSrc,
				})
			}
		}
		result.Ok(ctx, gin.H{
			"type":   "zip",
			"images": images,
		})
		return
	}

	result.Err(ctx, 400, "unsupported file type")
}

func (c *APIClient) isVideoOrImage(ext string) bool {
	if c.isImage(ext) {
		return true
	}
	switch ext {
	case ".mp4", ".mkv", ".avi", ".mov", ".webm":
		return true
	}
	return false
}

func (c *APIClient) isImage(ext string) bool {
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp":
		return true
	}
	return false
}

func (c *APIClient) getMimeType(ext string) string {
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	}
	return "image/jpeg"
}

func (c *APIClient) handleGetFileURL(ctx *gin.Context) {
	id := ctx.Query("id")
	if id == "" {
		result.Err(ctx, 400, "missing id")
		return
	}
	url := c.cfg.Protocol + "://" + c.cfg.Hostname
	if c.cfg.Port != 80 {
		url += ":" + strconv.Itoa(c.cfg.Port)
	}
	url += "/video?id=" + id
	result.Ok(ctx, gin.H{
		"url": url,
	})
}

func (c *APIClient) handleTest(ctx *gin.Context) {
	dir := c.cfg.DownloadDir
	if err := system.Open(dir); err != nil {
		result.Err(ctx, 500, err.Error())
		return
	}
	result.Ok(ctx, nil)
}
