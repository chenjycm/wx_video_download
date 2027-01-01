package liteapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// 写入临时 engineConfig.json 并返回路径。
func writeConfig(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "engineConfig.json")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("写入测试配置失败：%v", err)
	}
	return path
}

func TestPatchEngineFile_DisablesFinder(t *testing.T) {
	dir := t.TempDir()
	path := writeConfig(t, dir, `{
		"featureSwitch": { "handleFinder": true, "handleFinderLive": true },
		"msgAppIdWhiteList": [{ "appId": "wxtest", "unknown": 1 }]
	}`)

	changed, err := patchEngineFile(path)
	if err != nil {
		t.Fatalf("patchEngineFile 报错：%v", err)
	}
	if !changed {
		t.Fatal("应当报告文件已修改")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读回配置失败：%v", err)
	}
	var cfg struct {
		FeatureSwitch struct {
			HandleFinder     bool `json:"handleFinder"`
			HandleFinderLive bool `json:"handleFinderLive"`
		} `json:"featureSwitch"`
		MsgAppIdWhiteList []map[string]interface{} `json:"msgAppIdWhiteList"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("解析修改后的配置失败：%v（内容：%s）", err, data)
	}
	if cfg.FeatureSwitch.HandleFinder {
		t.Error("handleFinder 应为 false")
	}
	if cfg.FeatureSwitch.HandleFinderLive {
		t.Error("handleFinderLive 应为 false")
	}
	if len(cfg.MsgAppIdWhiteList) != 1 || cfg.MsgAppIdWhiteList[0]["appId"] != "wxtest" {
		t.Errorf("未知字段应保持原样，实际：%v", cfg.MsgAppIdWhiteList)
	}

	// 备份文件应当为原始内容（handleFinder=true）
	backup, err := os.ReadFile(path + ".bak")
	if err != nil {
		t.Fatalf("备份文件不存在：%v", err)
	}
	var backupCfg struct {
		FeatureSwitch struct {
			HandleFinder bool `json:"handleFinder"`
		} `json:"featureSwitch"`
	}
	_ = json.Unmarshal(backup, &backupCfg)
	if !backupCfg.FeatureSwitch.HandleFinder {
		t.Error("备份文件应保留原始的 handleFinder=true")
	}
}

func TestPatchEngineFile_AlreadyDisabled(t *testing.T) {
	dir := t.TempDir()
	path := writeConfig(t, dir, `{ "featureSwitch": { "handleFinder": false } }`)

	changed, err := patchEngineFile(path)
	if err != nil {
		t.Fatalf("patchEngineFile 报错：%v", err)
	}
	if changed {
		t.Error("未开启灰度时不应修改文件")
	}
	if _, err := os.Stat(path + ".bak"); !os.IsNotExist(err) {
		t.Error("未修改文件时不应创建备份")
	}
}

func TestPatchEngineFile_InvalidJSON(t *testing.T) {
	dir := t.TempDir()
	path := writeConfig(t, dir, "not a json")

	changed, err := patchEngineFile(path)
	if err != nil {
		t.Fatalf("无法解析的文件应跳过而不报错：%v", err)
	}
	if changed {
		t.Error("无法解析的文件不应被修改")
	}
}
