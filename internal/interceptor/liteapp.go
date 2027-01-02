package interceptor

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"wx_channel/internal/detection"
	"wx_channel/internal/interceptor/proxy"
)

// LiteApp 相关的正则与端点。
//
// 微信 4.x 开启视频号 LiteApp 灰度（engineConfig handleFinder=true）时，
// 页面由本地包渲染、主文档不经过系统代理，常规 MITM 注入失效；但页面
// 外壳仍会从 res.wx.qq.com 加载 libpag SDK。代理把 liteapp_runtime.js
// 追加到该 SDK 响应尾部即可进入页面上下文：runtime 捕获页面自身的
// webpack require 与 API 模块，包装并主动调用页面 API 获取视频详情
// （含解密 key），再通过 /__assets/wxchannels/liteapp/* 端点拉取 web 版
// 注入栈（bootstrap）在页面内复活，识别事件照常上报到
// /__wx_channels_api/profile。
var (
	// 注入载体：LiteApp 页面外壳从 res.wx.qq.com 加载的公共 JS 资源。
	// libpag 是上游的注入点（动画 SDK）；decrypt-video-core 的
	// worker_release.js 在播放视频时必然加载。二者都命中，先到达的
	// 完成注入（runtime 有 __wxchannels_liteapp_rewrite__ 幂等保护）。
	liteapp_sdk_reg     = regexp.MustCompile(`^/t/wx_fed/cdn_libs/res/(?:libpag/[^/]+/libpag(?:\.min)?\.js|decrypt-video-core/[^/]+/[^/]*\.js)$`)
	liteapp_asset_path  = "/__assets/wxchannels/liteapp/"
	liteapp_page_origin = "https://liteapp.weixin.qq.com"
)

// LiteAppStatus 由 runtime 上报的注入阶段，用于诊断与日志。
type LiteAppStatus struct {
	Stage        string `json:"stage"`
	Revision     string `json:"revision"`
	Methods      int    `json:"methods"`
	InitEvents   int    `json:"init_events"`
	DetailEvents int    `json:"detail_events"`
	AppPreserved bool   `json:"app_preserved"`
	Error        string `json:"error,omitempty"`
}

// GetLiteAppRuntimeStatus 返回最近一次 runtime 上报的状态（零值表示尚无页面注入）。
func GetLiteAppRuntimeStatus() LiteAppStatus {
	liteapp_state.mu.Lock()
	defer liteapp_state.mu.Unlock()
	return liteapp_state.status
}

var liteapp_state = &liteappState{}

type liteappState struct {
	mu     sync.Mutex
	status LiteAppStatus
}

// handleChannelsAPIPath 处理 /__wx_channels_api/* 上报端点。
// web 模式下请求来自 channels.weixin.qq.com 页面，LiteApp 模式下来自
// liteapp.weixin.qq.com 页面（相对路径 fetch），两个插件共用此逻辑，
// 避免 LiteApp 页面的上报落到真实服务器。
func handleChannelsAPIPath(ctx proxy.Context) bool {
	pathname := ctx.Req().URL.Path
	if pathname == "/__wx_channels_api/profile" {
		var data ChannelMediaProfile
		if err := json.NewDecoder(ctx.Req().Body).Decode(&data); err != nil {
			fmt.Println("[ECHO]handler", err.Error())
		}
		if data.URL != "" {
			specs := make([]detection.MediaSpec, 0, len(data.Spec))
			for _, spec := range data.Spec {
				specs = append(specs, detection.MediaSpec{
					FileFormat: spec.FileFormat,
					Width:      spec.Width,
					Height:     spec.Height,
				})
			}
			detection.DefaultStore.Add(detection.Item{
				ObjectID:    data.Id.String(),
				NonceID:     data.NonceId,
				Type:        data.Type,
				Title:       data.Title,
				URL:         data.URL,
				Key:         data.Key.String(),
				CoverURL:    data.CoverURL,
				SourceURL:   data.SourceURL,
				Spec:        specs,
				Size:        data.Size,
				Duration:    data.Duration,
				PublishedAt:  data.CreatedAt,
				Contact: detection.Contact{
					ID:       data.Contact.Id,
					Nickname: data.Contact.Nickname,
					Avatar:   data.Contact.AvatarURL,
				},
			})
			fmt.Printf("\n打开了视频\n%s\n", data.Title)
		}
		ctx.Mock(200, map[string]string{
			"Content-Type": "application/json",
		}, "{}")
		return true
	}
	if pathname == "/__wx_channels_api/tip" {
		var data FrontendTip
		if err := json.NewDecoder(ctx.Req().Body).Decode(&data); err != nil {
			fmt.Println("[ECHO]handler", err.Error())
		}
		prefix_text := "[FRONTEND]"
		prefix := data.Prefix
		if prefix == nil {
			prefix = &prefix_text
		}
		if data.End == 1 {
			fmt.Println()
		} else if data.Replace == 1 {
			fmt.Printf("\r\033[K%v%s", *prefix, data.Msg)
		} else if data.IgnorePrefix == 1 {
			fmt.Printf("%s\n", data.Msg)
		} else {
			fmt.Printf("%v%s\n", *prefix, data.Msg)
		}
		ctx.Mock(200, map[string]string{
			"Content-Type": "application/json",
		}, "{}")
		return true
	}
	if pathname == "/__wx_channels_api/error" {
		var data FrontendErrorTip
		if err := json.NewDecoder(ctx.Req().Body).Decode(&data); err != nil {
			fmt.Println("[ECHO]handler", err.Error())
		}
		prefix_text := "[FRONTEND ERROR]"
		fmt.Printf("%v%s\n", prefix_text, data.Msg)
		ctx.Mock(200, map[string]string{
			"Content-Type": "application/json",
		}, "{}")
		return true
	}
	return false
}

// inject_liteapp_sdk 在 libpag SDK 响应尾部追加 LiteApp 运行时。
// 返回 true 表示该响应已处理（无论是否注入成功）。
func inject_liteapp_sdk(ctx proxy.Context, files *ChannelInjectedFiles) bool {
	if ctx.Req().URL.Hostname() != "res.wx.qq.com" || !liteapp_sdk_reg.MatchString(ctx.Req().URL.Path) {
		return false
	}
	if ctx.Res() == nil || ctx.Res().StatusCode != http.StatusOK {
		return true
	}
	if !strings.Contains(strings.ToLower(ctx.GetResponseHeader("Content-Type")), "javascript") {
		return true
	}
	// 禁用缓存，保证每次页面加载都拿到带 runtime 的 SDK。
	ctx.SetResponseHeader("Cache-Control", "no-store")
	if ctx.Req().Method != http.MethodGet {
		return true
	}
	sdk_source, err := ctx.GetResponseBody()
	if err != nil {
		return true
	}
	ctx.SetResponseBody(string(sdk_source) + "\n;" + string(files.JSLiteappRuntime))
	return true
}

// handle_liteapp_assets 处理 /__assets/wxchannels/liteapp/* 端点。
// page_plugin 传入 web 页面注入插件，用于复用其逻辑生成 bootstrap。
// 返回 true 表示请求已被 mock。
func handle_liteapp_assets(ctx proxy.Context, page_plugin *proxy.Plugin, files *ChannelInjectedFiles) bool {
	pathname := ctx.Req().URL.Path
	if !strings.HasPrefix(pathname, liteapp_asset_path) {
		return false
	}
	headers := map[string]string{
		"Access-Control-Allow-Origin":  liteapp_page_origin,
		"Access-Control-Allow-Methods": "GET, HEAD, POST, OPTIONS",
		"Access-Control-Allow-Headers": "Content-Type",
		"Cache-Control":                "no-store",
		"Content-Type":                 "application/json; charset=utf-8",
		"X-Content-Type-Options":       "nosniff",
	}
	if origin := ctx.Req().Header.Get("Origin"); origin != "" && origin != liteapp_page_origin {
		ctx.Mock(http.StatusForbidden, headers, `{"error":"unexpected origin"}`)
		return true
	}
	if ctx.Req().Method == http.MethodOptions {
		ctx.Mock(http.StatusNoContent, headers, "")
		return true
	}
	if pathname == liteapp_asset_path+"status" {
		if ctx.Req().Method == http.MethodPost {
			var status LiteAppStatus
			body, err := io.ReadAll(io.LimitReader(ctx.Req().Body, 4097))
			if err != nil || len(body) > 4096 || json.Unmarshal(body, &status) != nil {
				ctx.Mock(http.StatusBadRequest, headers, `{"error":"invalid status"}`)
				return true
			}
			liteapp_state.mu.Lock()
			liteapp_state.status = status
			liteapp_state.mu.Unlock()
			fmt.Printf("[LiteApp] 注入状态 %s（methods=%d init=%d detail=%d err=%s）\n",
				status.Stage, status.Methods, status.InitEvents, status.DetailEvents, status.Error)
		}
		liteapp_state.mu.Lock()
		body, _ := json.Marshal(liteapp_state.status)
		liteapp_state.mu.Unlock()
		ctx.Mock(http.StatusOK, headers, string(body))
		return true
	}
	if pathname == liteapp_asset_path+"bootstrap" {
		req, _ := http.NewRequest(http.MethodGet, "https://channels.weixin.qq.com/web/pages/feed", nil)
		page_ctx := &liteappPageContext{
			req: req,
			res: &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"text/html; charset=utf-8"}},
				Body:       io.NopCloser(strings.NewReader("<html><head></head><body></body></html>")),
			},
		}
		page_plugin.OnResponse(page_ctx)
		bootstrap := page_ctx.body
		if bootstrap == "" {
			ctx.Mock(http.StatusInternalServerError, headers, `{"error":"failed to build injection assets"}`)
			return true
		}
		// runtime 侧 load_script 只允许 res.wx.qq.com/__assets/ 前缀的
		// 外链脚本；web 注入的脚本全部内联，无需改写。
		response, _ := json.Marshal(map[string]string{"bootstrap": bootstrap})
		ctx.Mock(http.StatusOK, headers, string(response))
		return true
	}
	ctx.Mock(http.StatusNotFound, headers, `{"error":"unknown LiteApp asset"}`)
	return true
}

// liteappPageContext 适配 proxy.Context 接口，让 web 页面注入插件的
// OnResponse 逻辑作用在内存中的假响应上，用于生成 bootstrap 片段。
type liteappPageContext struct {
	req  *http.Request
	res  *http.Response
	body string
}

func (c *liteappPageContext) Req() *proxy.ContextReq {
	return &proxy.ContextReq{
		URL: &proxy.ContextURL{
			Path:     c.req.URL.Path,
			Hostname: func() string { return c.req.URL.Hostname() },
			RawQuery: c.req.URL.RawQuery,
		},
		Body:   c.req.Body,
		Header: c.req.Header,
	}
}

func (c *liteappPageContext) Res() *proxy.ContextRes {
	return &proxy.ContextRes{
		Body:       c.res.Body,
		Header:     c.res.Header,
		StatusCode: c.res.StatusCode,
	}
}

func (c *liteappPageContext) Mock(status int, headers map[string]string, body string) {
	c.body = body
}

func (c *liteappPageContext) GetResponseHeader(key string) string {
	return c.res.Header.Get(key)
}

func (c *liteappPageContext) SetResponseHeader(key, val string) {
	c.res.Header.Set(key, val)
}

func (c *liteappPageContext) SetResponseBody(body string) {
	c.body = body
}

func (c *liteappPageContext) GetResponseBody() ([]byte, error) {
	if c.body != "" {
		return []byte(c.body), nil
	}
	return io.ReadAll(c.res.Body)
}

func (c *liteappPageContext) SetStatusCode(code int) {
	c.res.StatusCode = code
}
