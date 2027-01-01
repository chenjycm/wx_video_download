package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"testing"
	"time"

	"wx_channel/internal/config"
)

func TestAppServiceLifecycle(t *testing.T) {
	cfg := config.New("test", "release")
	if err := cfg.LoadConfig(); err != nil {
		t.Fatalf("加载配置失败：%v", err)
	}
	app := NewApp(cfg, config.LoadCertFiles())

	if err := app.StartServices(); err != nil {
		t.Fatalf("启动服务失败：%v", err)
	}
	info := app.GetServiceInfo()
	if !info.Running || info.APIBase == "" {
		t.Fatalf("启动后的服务信息不正确：%+v", info)
	}

	resp, err := http.Get(info.APIBase + "/api/status")
	if err != nil {
		t.Fatalf("请求 API 状态失败：%v", err)
	}
	defer resp.Body.Close()
	var payload struct {
		Code int `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("解析 API 状态失败：%v", err)
	}
	if resp.StatusCode != http.StatusOK || payload.Code == 0 {
		t.Fatalf("API 状态响应异常：status=%d code=%d", resp.StatusCode, payload.Code)
	}

	if err := app.StopServices(); err != nil {
		t.Fatalf("停止服务失败：%v", err)
	}
	if app.GetServiceInfo().Running {
		t.Fatal("停止后服务不应处于运行状态")
	}

	parsed, err := url.Parse(info.APIBase)
	if err != nil {
		t.Fatalf("解析 API 地址失败：%v", err)
	}
	conn, err := net.DialTimeout("tcp", parsed.Host, 100*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		t.Fatal("停止服务后 API 端口仍可连接")
	}
}
