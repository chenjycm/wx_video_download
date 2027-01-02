// Package liteapp 中的 cacheclean.go：清理微信 XWeb 的 libpag SDK 缓存。
//
// LiteApp 注入依赖页面外壳从网络重新加载 libpag SDK；如果 SDK 已被
// XWeb 的 HTTP 缓存命中，页面不会发出请求，注入无从发生。因此在服务
// 启动时按微信版本移走缓存条目（原子 rename，保留备份目录），让下一次
// 页面加载重新走代理获取带 runtime 的 SDK。
package liteapp

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// liteapp_sdk_reg 与 interceptor 注入点保持一致：libpag SDK 与
// decrypt-video-core 的 JS 资源（播放视频时必然加载）。
var liteapp_sdk_reg = regexp.MustCompile(`^/t/wx_fed/cdn_libs/res/(?:libpag/[^/]+/libpag(?:\.min)?\.js|decrypt-video-core/[^/]+/[^/]*\.js)$`)

const (
	// XWeb Simple Cache v5 的条目文件名形如 <16位hex>_0。
	liteapp_cache_file_reg_str = `^[0-9a-f]{16}_0$`
	// 版本标记：记录上次清理对应的微信版本，版本不变则跳过。
	liteapp_cache_version_filename = ".wxchannels-liteapp-sdk-version"
)

var liteapp_cache_file_reg = regexp.MustCompile(liteapp_cache_file_reg_str)

// CacheCleanResult 描述一次缓存清理的结果。
type CacheCleanResult struct {
	Matched    int      `json:"matched"`              // 命中的缓存条目/目录数
	Deferred   bool     `json:"deferred"`             // 微信运行中，需退出后再试
	BackupDirs []string `json:"backup_dirs"`          // 备份目录
}

// ProfilesRoot 返回 XWeb profiles 根目录（跨平台）。
func ProfilesRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Containers", "com.tencent.xinWeChat", "Data", "Documents", "app_data", "radium", "web", "profiles"), nil
	}
	if runtime.GOOS == "windows" {
		if roaming, err := os.UserConfigDir(); err == nil {
			return filepath.Join(roaming, "Tencent", "xwechat", "radium", "web", "profiles"), nil
		}
	}
	return "", fmt.Errorf("当前平台（%s）暂不支持自动清理 LiteApp 缓存", runtime.GOOS)
}

// CleanSDKCache 按微信版本清理 libpag SDK 缓存。
// version 为空字符串时跳过版本标记，总是执行清理。
// 微信运行中时不做移动，返回 Deferred=true 由调用方提示用户。
func CleanSDKCache(ctx context.Context, version string, wechatRunning func() (bool, error)) (CacheCleanResult, error) {
	profiles_root, err := ProfilesRoot()
	if err != nil {
		return CacheCleanResult{}, err
	}
	result, err := prepareCacheForVersion(profiles_root, version, wechatRunning)
	return result, err
}

func prepareCacheForVersion(profiles_root, version string, wechatRunning func() (bool, error)) (CacheCleanResult, error) {
	return prepareCacheForVersionWithRoot(profiles_root, version, wechatRunning)
}

// prepareCacheForVersionWithRoot 允许显式传入 profiles 根目录（测试与
// 调用方自定义布局共用）。
func prepareCacheForVersionWithRoot(profiles_root, version string, wechatRunning func() (bool, error)) (CacheCleanResult, error) {
	version = strings.TrimSpace(version)
	if version == "" {
		return CacheCleanResult{}, fmt.Errorf("缺少微信版本号，无法标记 LiteApp 缓存清理")
	}
	version_path := filepath.Join(profiles_root, liteapp_cache_version_filename)
	if data, err := os.ReadFile(version_path); err == nil {
		if strings.TrimSpace(string(data)) == version {
			return CacheCleanResult{}, nil // 该版本已清理过
		}
	} else if !os.IsNotExist(err) {
		return CacheCleanResult{}, err
	}
	result, err := scanAndMoveCache(profiles_root, wechatRunning)
	if err != nil || result.Deferred {
		return result, err
	}
	// 只有完整清理成功才写版本标记，失败与等待微信退出都保持可重试。
	if err := writeCacheVersion(version_path, version); err != nil {
		return result, err
	}
	return result, nil
}

func writeCacheVersion(path, version string) error {
	file, err := os.CreateTemp(filepath.Dir(path), liteapp_cache_version_filename+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := io.WriteString(file, version+"\n"); err != nil {
		file.Close()
		return err
	}
	sync_err := file.Sync()
	close_err := file.Close()
	if err := errors.Join(sync_err, close_err); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func scanAndMoveCache(profiles_root string, wechatRunning func() (bool, error)) (CacheCleanResult, error) {
	result := CacheCleanResult{}
	profiles, err := os.ReadDir(profiles_root)
	if os.IsNotExist(err) {
		return result, nil // 尚无 profiles（未开过视频号），无事可做
	}
	if err != nil {
		return result, err
	}
	type candidate struct {
		path string
	}
	var candidates []candidate
	for _, profile := range profiles {
		if !profile.IsDir() {
			continue
		}
		cache_dir := filepath.Join(profiles_root, profile.Name(), "Cache", "Cache_Data")
		files, err := os.ReadDir(cache_dir)
		if err != nil {
			continue
		}
		for _, file := range files {
			if !liteapp_cache_file_reg.MatchString(file.Name()) || !file.Type().IsRegular() {
				continue
			}
			cache_path := filepath.Join(cache_dir, file.Name())
			matches, err := sdkCacheMatches(cache_path)
			if err != nil {
				continue
			} else if matches {
				candidates = append(candidates, candidate{path: cache_path})
			}
		}
	}
	result.Matched = len(candidates)
	for _, cand := range candidates {
		running, err := wechatRunning()
		if err != nil {
			return result, err
		}
		if running {
			result.Deferred = true
			break
		}
		backup_dir, err := moveCacheEntry(cand.path)
		if err != nil {
			return result, err
		}
		if backup_dir != "" {
			result.BackupDirs = append(result.BackupDirs, backup_dir)
		}
	}
	return result, nil
}

// sdkCacheMatches 读取 Chromium Simple Cache v5 条目，判断其 key 是否
// 指向 libpag SDK。
func sdkCacheMatches(path string) (bool, error) {
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer file.Close()
	var header [24]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return false, nil
		}
		return false, err
	}
	// Simple Cache v5：magic、版本、key 长度、key hash、padding。
	if binary.LittleEndian.Uint64(header[:8]) != 0xfcfb6d1ba7725c30 || binary.LittleEndian.Uint32(header[8:12]) != 5 {
		return false, nil
	}
	key_length := binary.LittleEndian.Uint32(header[12:16])
	if key_length == 0 || key_length > 16*1024 {
		return false, nil
	}
	key := make([]byte, key_length)
	if _, err := io.ReadFull(file, key); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return false, nil
		}
		return false, err
	}
	return sdkCacheKeyMatches(key), nil
}

func sdkCacheKeyMatches(key []byte) bool {
	// 缓存 key 可能带 "1/0/" 之类分区前缀。
	url_start := strings.Index(string(key), "https://")
	if url_start < 0 {
		return false
	}
	sdk_url, err := url.Parse(string(key[url_start:]))
	return err == nil && sdk_url.Host == "res.wx.qq.com" && sdk_url.User == nil && liteapp_sdk_reg.MatchString(sdk_url.Path)
}

// moveCacheEntry 把单个缓存条目（_0/_1/_s 三件套）移到备份目录。
func moveCacheEntry(cache_path string) (string, error) {
	matches, err := sdkCacheMatches(cache_path)
	if err != nil || !matches {
		return "", err
	}
	var source_paths []string
	entry_prefix := strings.TrimSuffix(cache_path, "_0")
	for _, suffix := range []string{"_0", "_1", "_s"} {
		path := entry_prefix + suffix
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("拒绝移动非常规缓存文件：%s", path)
		}
		source_paths = append(source_paths, path)
	}
	if len(source_paths) == 0 || source_paths[0] != cache_path {
		return "", nil
	}
	// profile 目录：Cache_Data 的上上级。
	profile_dir := filepath.Dir(filepath.Dir(filepath.Dir(cache_path)))
	backup_root := filepath.Join(profile_dir, "wxchannels-liteapp-sdk-backup")
	if err := os.MkdirAll(backup_root, 0700); err != nil {
		return "", err
	}
	backup_dir, err := os.MkdirTemp(backup_root, time.Now().Format("20060102-150405")+"-*")
	if err != nil {
		return "", err
	}
	for index, path := range source_paths {
		if err := os.Rename(path, filepath.Join(backup_dir, filepath.Base(path))); err != nil {
			move_errors := []error{fmt.Errorf("移动 %s 失败：%w", path, err)}
			for _, previous_path := range source_paths[:index] {
				if _, stat_err := os.Lstat(previous_path); !os.IsNotExist(stat_err) {
					move_errors = append(move_errors, fmt.Errorf("缓存文件重新出现；备份保留在 %s", backup_dir))
					continue
				}
				move_errors = append(move_errors, os.Rename(filepath.Join(backup_dir, filepath.Base(previous_path)), previous_path))
			}
			return "", errors.Join(move_errors...)
		}
	}
	return backup_dir, nil
}
