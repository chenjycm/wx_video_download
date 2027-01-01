package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"wx_channel/internal/detection"
	"wx_channel/pkg/decrypt"
	"wx_channel/pkg/util"
)

func TestHandleReceiveDetectionFile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	download_dir := t.TempDir()
	store := detection.NewStore()
	item := store.Add(detection.Item{
		ObjectID: "1000",
		Title:    "中继下载测试",
		URL:      "https://example.com/video.mp4",
	})
	target := filepath.Join(download_dir, "中继下载测试.mp4")
	if !store.StartDownload(item.ID, download_dir, target) {
		t.Fatal("下载任务应该能进入运行状态")
	}

	client := &APIClient{
		detections: store,
		formatter:  util.NewFilenameProcessor(download_dir, map[string]int{}),
		cfg:        &APIConfig{DownloadDir: download_dir},
	}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/detection/"+item.ID+"/file", bytes.NewBufferString("mp4-data"))
	ctx.Params = gin.Params{{Key: "id", Value: item.ID}}

	client.handleReceiveDetectionFile(ctx)
	if ctx.Writer.Status() != http.StatusOK {
		t.Fatalf("保存接口应该返回 200，实际 %d", ctx.Writer.Status())
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("读取保存后的视频失败：%v", err)
	}
	if string(data) != "mp4-data" {
		t.Fatalf("保存内容不正确：%q", string(data))
	}
	saved, _ := store.Get(item.ID)
	if saved.DownloadStatus != "done" || saved.DownloadProgress != 100 {
		t.Fatalf("保存后任务应完成，实际 status=%q progress=%v", saved.DownloadStatus, saved.DownloadProgress)
	}
}

func TestHandleReceiveDetectionFileRejectsOutsideTarget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	download_dir := t.TempDir()
	store := detection.NewStore()
	item := store.Add(detection.Item{
		ObjectID: "1001",
		Title:    "路径安全测试",
		URL:      "https://example.com/video.mp4",
	})
	if !store.StartDownload(item.ID, t.TempDir(), filepath.Join(t.TempDir(), "outside.mp4")) {
		t.Fatal("下载任务应该能进入运行状态")
	}

	client := &APIClient{
		detections: store,
		formatter:  util.NewFilenameProcessor(download_dir, map[string]int{}),
		cfg:        &APIConfig{DownloadDir: download_dir},
	}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/detection/"+item.ID+"/file", strings.NewReader("bad"))
	ctx.Params = gin.Params{{Key: "id", Value: item.ID}}

	client.handleReceiveDetectionFile(ctx)
	var response struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("解析接口响应失败：%v", err)
	}
	if response.Code == 0 {
		t.Fatal("保存路径超出下载目录时不应返回业务成功")
	}
	saved, _ := store.Get(item.ID)
	if saved.DownloadStatus != "running" {
		t.Fatalf("路径校验失败不应把任务标记为失败以外的高级状态：status=%q", saved.DownloadStatus)
	}
}

func TestHandleClearDetections(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := detection.NewStore()
	store.Add(detection.Item{ObjectID: "2000", URL: "https://example.com/video.mp4"})
	client := &APIClient{detections: store}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/detection/clear", nil)
	client.handleClearDetections(ctx)
	if recorder.Code != http.StatusOK || len(store.List()) != 0 {
		t.Fatalf("清空接口应返回 200 且列表为空，status=%d len=%d", recorder.Code, len(store.List()))
	}
}

func TestHandleReceiveDetectionFileDecryptsEncryptedPrefix(t *testing.T) {
	gin.SetMode(gin.TestMode)
	download_dir := t.TempDir()
	store := detection.NewStore()
	item := store.Add(detection.Item{
		ObjectID: "1003",
		Title:    "后端解密测试",
		URL:      "https://example.com/video.mp4",
		Key:      "123456789",
	})
	target := filepath.Join(download_dir, "decrypted.mp4")
	if !store.StartDownload(item.ID, download_dir, target) {
		t.Fatal("下载任务应该能进入运行状态")
	}

	encrypted := []byte("mp4-data")
	decrypt.DecryptData(encrypted, uint32(len(encrypted)), 123456789)
	client := &APIClient{
		detections: store,
		formatter:  util.NewFilenameProcessor(download_dir, map[string]int{}),
		cfg:        &APIConfig{DownloadDir: download_dir},
	}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/detection/"+item.ID+"/file", bytes.NewReader(encrypted))
	ctx.Params = gin.Params{{Key: "id", Value: item.ID}}

	client.handleReceiveDetectionFile(ctx)
	var response struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("解析接口响应失败：%v", err)
	}
	if response.Code != 0 {
		t.Fatalf("保存接口应该业务成功，响应：%s", recorder.Body.String())
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("读取解密后的视频失败：%v", err)
	}
	if string(data) != "mp4-data" {
		t.Fatalf("解密结果不正确：%q", string(data))
	}
}

func TestHandleUpdateDetectionProgress(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := detection.NewStore()
	item := store.Add(detection.Item{
		ObjectID: "1002",
		Title:    "进度测试",
		URL:      "https://example.com/video.mp4",
	})
	if !store.StartDownload(item.ID, t.TempDir(), filepath.Join(t.TempDir(), "video.mp4")) {
		t.Fatal("下载任务应该能进入运行状态")
	}

	client := &APIClient{detections: store}
	body, _ := json.Marshal(DetectionProgressBody{
		Stage:     "download",
		Progress:  88,
		Message:   "微信页面下载中 88%",
		TotalSize: 2048,
	})
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/detection/"+item.ID+"/progress", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "id", Value: item.ID}}

	client.handleUpdateDetectionProgress(ctx)
	if ctx.Writer.Status() != http.StatusOK {
		t.Fatalf("进度接口应该返回 200，实际 %d", ctx.Writer.Status())
	}
	saved, _ := store.Get(item.ID)
	if saved.DownloadProgress != 88 || saved.DownloadMessage != "微信页面下载中 88%" || saved.Size != 2048 {
		t.Fatalf("进度状态不正确：progress=%v message=%q size=%d", saved.DownloadProgress, saved.DownloadMessage, saved.Size)
	}
}

func TestPrepareDetectionTargetAvoidsExistingFile(t *testing.T) {
	download_dir := t.TempDir()
	client := &APIClient{
		formatter: util.NewFilenameProcessor(download_dir, map[string]int{}),
		cfg:       &APIConfig{DownloadDir: download_dir},
	}
	if err := os.WriteFile(filepath.Join(download_dir, "视频.mp4"), []byte("old"), 0644); err != nil {
		t.Fatalf("创建旧文件失败：%v", err)
	}

	target, err := client.prepareDetectionTarget("视频", ".mp4")
	if err != nil {
		t.Fatalf("生成保存路径失败：%v", err)
	}
	if target == filepath.Join(download_dir, "视频.mp4") {
		t.Fatal("保存路径不应覆盖已有视频")
	}
}

func TestBuildDetectionFilenameShortensTitle(t *testing.T) {
	client := &APIClient{}
	item := detection.Item{
		ObjectID: "1004",
		Title:    "这是一个特别特别特别长的视频标题",
	}

	if got := client.buildDetectionFilename(item, "original"); got != "这是一个特别特别..." {
		t.Fatalf("长标题应只保留前 8 个字并加省略号，实际 %q", got)
	}
	item.Title = "短标题"
	if got := client.buildDetectionFilename(item, "original"); got != "短标题" {
		t.Fatalf("短标题不应追加省略号，实际 %q", got)
	}
}

func TestPrepareDetectionTargetKeepsSuffix(t *testing.T) {
	download_dir := t.TempDir()
	client := &APIClient{
		formatter: util.NewFilenameProcessor(download_dir, map[string]int{}),
		cfg:       &APIConfig{DownloadDir: download_dir},
	}

	target, err := client.prepareDetectionTarget(strings.Repeat("长", 100), ".mp4")
	if err != nil {
		t.Fatalf("生成超长标题保存路径失败：%v", err)
	}
	if filepath.Ext(target) != ".mp4" {
		t.Fatalf("保存路径必须保留 .mp4 后缀，实际 %q", target)
	}
}
