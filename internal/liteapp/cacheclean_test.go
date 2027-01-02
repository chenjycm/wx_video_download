package liteapp

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// 构造 Chromium Simple Cache v5 格式的缓存条目文件。
func writeCacheEntry(t *testing.T, path, key string) {
	t.Helper()
	key_bytes := []byte(key)
	header := make([]byte, 24)
	binary.LittleEndian.PutUint64(header[:8], 0xfcfb6d1ba7725c30) // magic
	binary.LittleEndian.PutUint32(header[8:12], 5)                 // version
	binary.LittleEndian.PutUint32(header[12:16], uint32(len(key_bytes)))
	data := append(header, key_bytes...)
	data = append(data, 0) // key hash 等 padding 由真实格式补齐，这里只保证解析可读
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatalf("写入测试缓存失败：%v", err)
	}
}

func TestSdkCacheKeyMatches(t *testing.T) {
	cases := []struct {
		key  string
		want bool
	}{
		{"1/0/https://res.wx.qq.com/t/wx_fed/cdn_libs/res/libpag/4.3.48/libpag.min.js", true},
		{"1/0/https://res.wx.qq.com/t/wx_fed/cdn_libs/res/libpag/4.3.48/libpag.js", true},
		{"https://res.wx.qq.com/t/wx_fed/cdn_libs/res/libpag/3.0/libpag.min.js", true},
		// decrypt-video-core 的 JS（含 worker_release.js）也是注入载体
		{"1/0/https://res.wx.qq.com/t/wx_fed/cdn_libs/res/decrypt-video-core/1.3.2/worker_release.js", true},
		// wasm 不是注入载体（不可追加 JS）
		{"1/0/https://res.wx.qq.com/t/wx_fed/cdn_libs/res/decrypt-video-core/1.3.2/wasm_video_decode.wasm", false},
		// 非 SDK 路径
		{"1/0/https://res.wx.qq.com/other/path.js", false},
		// 其它域名
		{"1/0/https://channels.weixin.qq.com/t/wx_fed/cdn_libs/res/libpag/4.3.48/libpag.min.js", false},
		// 无 https 前缀
		{"garbage-key", false},
	}
	for _, c := range cases {
		if got := sdkCacheKeyMatches([]byte(c.key)); got != c.want {
			t.Errorf("key %q 期望 %v 实际 %v", c.key, c.want, got)
		}
	}
}

func TestSdkCacheMatchesReadsSimpleCacheHeader(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "0123456789abcdef_0")
	writeCacheEntry(t, entry, "1/0/https://res.wx.qq.com/t/wx_fed/cdn_libs/res/libpag/4.3.48/libpag.min.js")

	matches, err := sdkCacheMatches(entry)
	if err != nil {
		t.Fatalf("解析缓存条目失败：%v", err)
	}
	if !matches {
		t.Error("libpag SDK 缓存条目应当命中")
	}

	other := filepath.Join(dir, "ffffffffffffffff_0")
	writeCacheEntry(t, other, "1/0/https://finder.video.qq.com/download")
	m2, err := sdkCacheMatches(other)
	if err != nil {
		t.Fatalf("解析缓存条目失败：%v", err)
	}
	if m2 {
		t.Error("非 SDK 条目不应命中")
	}
}

func TestCleanSDKCacheMovesEntryAndWritesVersion(t *testing.T) {
	root := t.TempDir()
	// 模拟 profiles/<user>/Cache/Cache_Data/<entry>
	cache_dir := filepath.Join(root, "user_a", "Cache", "Cache_Data")
	if err := os.MkdirAll(cache_dir, 0755); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(cache_dir, "0123456789abcdef_0")
	writeCacheEntry(t, entry, "1/0/https://res.wx.qq.com/t/wx_fed/cdn_libs/res/libpag/4.3.48/libpag.min.js")

	// 注入 ProfilesRoot 依赖：通过 wrapper 间接测试（root 为临时目录），
	// 这里直接调用内部函数链。
	running := func() (bool, error) { return false, nil }
	result, err := prepareCacheForVersionWithRoot(root, "4.2.2-test", running)
	if err != nil {
		t.Fatalf("清理失败：%v", err)
	}
	if result.Deferred {
		t.Fatal("微信未运行时不应 Deferred")
	}
	if len(result.BackupDirs) != 1 {
		t.Fatalf("应产生一个备份目录，实际 %v", result.BackupDirs)
	}
	if _, err := os.Stat(entry); !os.IsNotExist(err) {
		t.Error("缓存条目应已被移走")
	}
	version_path := filepath.Join(root, liteapp_cache_version_filename)
	data, err := os.ReadFile(version_path)
	if err != nil {
		t.Fatalf("版本标记未写入：%v", err)
	}
	if string(data) != "4.2.2-test\n" {
		t.Errorf("版本标记内容异常：%q", data)
	}

	// 第二次（同版本）应当直接跳过。
	result2, err := prepareCacheForVersionWithRoot(root, "4.2.2-test", running)
	if err != nil {
		t.Fatalf("重复清理失败：%v", err)
	}
	if len(result2.BackupDirs) != 0 {
		t.Errorf("同版本不应重复清理，实际 %v", result2.BackupDirs)
	}
}

func TestCleanSDKCacheDeferredWhenWeChatRunning(t *testing.T) {
	root := t.TempDir()
	cache_dir := filepath.Join(root, "user_a", "Cache", "Cache_Data")
	if err := os.MkdirAll(cache_dir, 0755); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(cache_dir, "0123456789abcdef_0")
	writeCacheEntry(t, entry, "1/0/https://res.wx.qq.com/t/wx_fed/cdn_libs/res/libpag/4.3.48/libpag.min.js")

	running := func() (bool, error) { return true, nil }
	result, err := prepareCacheForVersionWithRoot(root, "4.2.2-test", running)
	if err != nil {
		t.Fatalf("清理失败：%v", err)
	}
	if !result.Deferred {
		t.Error("微信运行中应返回 Deferred")
	}
	if _, err := os.Stat(entry); os.IsNotExist(err) {
		t.Error("微信运行中不应移动缓存文件")
	}
	if _, err := os.Stat(filepath.Join(root, liteapp_cache_version_filename)); !os.IsNotExist(err) {
		t.Error("Deferred 时不应写版本标记")
	}
}
