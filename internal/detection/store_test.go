package detection

import "testing"

func TestStoreAddDeduplicatesAndUpdates(t *testing.T) {
	store := NewStore()
	first := store.Add(Item{
		ObjectID: "1000",
		Title:    "第一个标题",
		URL:      "https://example.com/video",
		Key:      "123",
		Spec:     []MediaSpec{{FileFormat: "xWT111"}},
	})

	second := store.Add(Item{
		ObjectID: "1000",
		Title:    "更新后的标题",
		URL:      "https://example.com/video?token=refreshed",
		Key:      "456",
	})

	if first.ID != second.ID {
		t.Fatalf("同一条视频应该生成相同 ID：first=%s, second=%s", first.ID, second.ID)
	}

	list := store.List()
	if len(list) != 1 {
		t.Fatalf("期望列表去重后只有 1 条，实际 %d 条", len(list))
	}
	if list[0].Title != second.Title || list[0].Key != second.Key {
		t.Fatalf("重复识别应更新标题和解密参数，实际 title=%q key=%q", list[0].Title, list[0].Key)
	}
}

func TestStoreGetMissing(t *testing.T) {
	store := NewStore()
	if _, ok := store.Get("不存在"); ok {
		t.Fatal("不存在的 ID 不应该被读取到")
	}
}

func TestStoreClear(t *testing.T) {
	store := NewStore()
	item := store.Add(Item{
		ObjectID: "1000",
		Title:    "清理测试",
		URL:      "https://example.com/video",
	})

	if err := store.Clear(); err != nil {
		t.Fatalf("清理空闲列表失败：%v", err)
	}
	if len(store.List()) != 0 {
		t.Fatal("清理后列表应该为空")
	}
	if _, ok := store.Get(item.ID); ok {
		t.Fatal("清理后不应该再读取到旧记录")
	}

	running := store.Add(Item{ObjectID: "1001", URL: "https://example.com/running"})
	if !store.StartDownload(running.ID, "/tmp", "/tmp/target.mp4") {
		t.Fatal("下载任务应该能进入运行状态")
	}
	if err := store.Clear(); err == nil {
		t.Fatal("有下载任务时不应允许清空列表")
	}
}

func TestStoreDownloadStateTransitions(t *testing.T) {
	store := NewStore()
	item := store.Add(Item{
		ObjectID: "1000",
		Title:    "下载状态测试",
		URL:      "https://example.com/video",
	})

	if !store.StartDownload(item.ID, "/tmp", "/tmp/target.mp4") {
		t.Fatal("第一次下载应该能进入运行状态")
	}
	if store.StartDownload(item.ID, "/tmp", "/tmp/other.mp4") {
		t.Fatal("运行中的下载不应该被重复启动")
	}
	if !store.UpdateDownloadProgress(item.ID, 55, "微信页面下载中 55%", 0) {
		t.Fatal("运行中的下载应该允许更新进度")
	}

	running := store.List()[0]
	if running.DownloadStatus != "running" || running.DownloadProgress != 55 {
		t.Fatalf("下载状态或进度不正确：status=%q progress=%v", running.DownloadStatus, running.DownloadProgress)
	}
	if !store.UpdateDownloadProgress(item.ID, 60, "微信页面下载中 60%", 123456) {
		t.Fatal("运行中的下载应该允许更新实际文件大小")
	}
	if got := store.List()[0].Size; got != 123456 {
		t.Fatalf("实际文件大小应更新，得到 %d", got)
	}
	if !store.List()[0].SizeConfirmed {
		t.Fatal("通过 Content-Length 获取到的大小应标记为已确认")
	}
	if !store.FinishDownload(item.ID, "/tmp/target.mp4") {
		t.Fatal("运行中的下载应该能进入完成状态")
	}

	finished := store.List()[0]
	if finished.DownloadStatus != "done" || finished.DownloadFilepath != "/tmp/target.mp4" {
		t.Fatalf("下载完成状态不正确：item=%+v", finished)
	}
	if store.FailDownload(item.ID, "不应该覆盖完成状态") {
		t.Fatal("完成后的任务不应该再进入失败状态")
	}
}
