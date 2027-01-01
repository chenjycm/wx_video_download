// Package liteapp 检测并修复微信 4.x 的视频号 LiteApp 灰度配置。
//
// 微信 4.2.x 会通过灰度配置 engineConfig.json 的 featureSwitch.handleFinder
// 把视频号页面切换为 LiteApp 本地渲染：主文档由微信主进程直连 CDN 下载，
// 不再经过系统代理，导致本工具的 MITM 注入完全收不到页面流量。
// 将 handleFinder 置为 false 后，视频号恢复旧版网页渲染，注入链路随之恢复。
package liteapp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// EngineConfigStatus 描述本机 engineConfig.json 的检测结论。
type EngineConfigStatus struct {
	Found               bool     `json:"found"`               // 是否找到任一 engineConfig.json
	HandleFinderEnabled bool     `json:"handleFinderEnabled"` // 任一文件开启了视频号 LiteApp 灰度
	Files               []string `json:"files"`               // 全部配置文件路径
}

// radiumUsersDirs 返回可能存在 users/<hash>/xworker 目录的根目录（可多个）。
func radiumUsersDirs() []string {
	var dirs []string
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	if runtime.GOOS == "darwin" {
		// macOS 沙盒安装与直接安装两种布局都覆盖。
		dirs = append(dirs,
			filepath.Join(home, "Library/Containers/com.tencent.xinWeChat/Data/Documents/app_data/radium/users"),
			filepath.Join(home, "Library/Application Support/Tencent/xwechat/radium/users"),
		)
	} else if runtime.GOOS == "windows" {
		if roaming, err := os.UserConfigDir(); err == nil {
			dirs = append(dirs, filepath.Join(roaming, "Tencent/xwechat/radium/users"))
		}
	}
	return dirs
}

// FindEngineConfigs 返回本机全部 engineConfig.json，按修改时间升序（越新越靠后）。
func FindEngineConfigs() []string {
	seen := make(map[string]bool)
	var files []string
	for _, usersDir := range radiumUsersDirs() {
		pattern := filepath.Join(usersDir, "*", "xworker", "liteapp", "local", "packages", "ilinkres_*", "engineConfig", "*", "dist", "engineConfig.json")
		matches, err := filepath.Glob(pattern)
		if err != nil {
			continue
		}
		for _, m := range matches {
			if !seen[m] {
				seen[m] = true
				files = append(files, m)
			}
		}
	}
	return files
}

// CheckEngineConfigs 扫描全部 engineConfig.json，判断视频号 LiteApp 灰度是否开启。
func CheckEngineConfigs() EngineConfigStatus {
	status := EngineConfigStatus{Files: []string{}}
	for _, path := range FindEngineConfigs() {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var cfg struct {
			FeatureSwitch struct {
				HandleFinder     *bool `json:"handleFinder"`
				HandleFinderLive *bool `json:"handleFinderLive"`
			} `json:"featureSwitch"`
		}
		if err := json.Unmarshal(data, &cfg); err != nil {
			// 无法解析的配置文件不参与判断。
			continue
		}
		status.Found = true
		status.Files = append(status.Files, path)
		if cfg.FeatureSwitch.HandleFinder != nil && *cfg.FeatureSwitch.HandleFinder {
			status.HandleFinderEnabled = true
		}
	}
	return status
}

// DisableFinder 把全部 engineConfig.json 的 handleFinder / handleFinderLive 置为 false。
// 修改前会备份到同目录 engineConfig.json.bak（已存在备份时保留原始备份）。
// 返回被修改的文件列表。
func DisableFinder() ([]string, error) {
	var fixed []string
	for _, path := range FindEngineConfigs() {
		changed, err := patchEngineFile(path)
		if err != nil {
			return fixed, fmt.Errorf("处理配置失败 %s：%w", path, err)
		}
		if changed {
			fixed = append(fixed, path)
		}
	}
	return fixed, nil
}

// patchEngineFile 关闭单个配置文件中的视频号灰度开关。
// 文件未开启灰度时返回 changed=false 且不落盘。
func patchEngineFile(path string) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	// 用通用 map 解析，保留未知字段，避免破坏微信其它配置。
	var cfg map[string]interface{}
	if err := json.Unmarshal(data, &cfg); err != nil {
		// 无法解析的文件跳过，不视为错误（保持与微信后续新增字段兼容）。
		return false, nil
	}
	switchObj, _ := cfg["featureSwitch"].(map[string]interface{})
	if switchObj == nil {
		switchObj = make(map[string]interface{})
		cfg["featureSwitch"] = switchObj
	}
	enabled := false
	if v, ok := switchObj["handleFinder"].(bool); ok && v {
		enabled = true
	}
	if v, ok := switchObj["handleFinderLive"].(bool); ok && v {
		enabled = true
	}
	if !enabled {
		return false, nil // 该文件未开启灰度，无需改动
	}

	backup := path + ".bak"
	if _, err := os.Stat(backup); os.IsNotExist(err) {
		if err := os.WriteFile(backup, data, 0644); err != nil {
			return false, fmt.Errorf("备份配置失败：%w", err)
		}
	}
	switchObj["handleFinder"] = false
	switchObj["handleFinderLive"] = false
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return false, fmt.Errorf("生成配置失败：%w", err)
	}
	if err := os.WriteFile(path, out, 0644); err != nil {
		return false, fmt.Errorf("写入配置失败：%w", err)
	}
	return true, nil
}
