// Package liteapp 中的 wechat.go：探测微信安装版本与运行状态（平台相关）。
package liteapp

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// WeChatRunning 报告微信（含 XWeb 内核 WeChatAppEx）是否有进程在运行。
// 清理缓存必须在微信完全退出后进行，否则缓存文件可能被占用或随后被回写。
func WeChatRunning(ctx context.Context) (bool, error) {
	check_ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		// tasklist 输出包含进程名列表，匹配 WeChat 与 WeChatAppEx。
		cmd = exec.CommandContext(check_ctx, "cmd", "/c", "tasklist | findstr /I \"WeChat\"")
	} else {
		// macOS：pgrep 支持 -x 精确匹配；WeChatAppEx Helper 的可执行名不同，
		// 这里用宽松匹配覆盖主进程与内核进程。
		cmd = exec.CommandContext(check_ctx, "pgrep", "-i", "wechat")
	}
	err := cmd.Run()
	if check_ctx.Err() != nil {
		return false, check_ctx.Err()
	}
	if err == nil {
		return true, nil
	}
	var exit_err *exec.ExitError
	if errors.As(err, &exit_err) && exit_err.ExitCode() == 1 {
		return false, nil
	}
	return false, fmt.Errorf("检查微信进程失败：%w", err)
}

// WeChatVersion 返回本机安装的微信版本号（用于缓存清理的版本标记）。
// 探测失败时返回空字符串，调用方可以退回用下载器自身版本。
func WeChatVersion(ctx context.Context) string {
	if runtime.GOOS != "darwin" {
		// Windows 的版本探测后续按需补充；返回空串走调用方兜底。
		return ""
	}
	for _, bundle := range []string{"/Applications/WeChat.app", "/Applications/微信.app"} {
		plist := filepath.Join(bundle, "Contents", "Info.plist")
		read_ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		output, err := exec.CommandContext(read_ctx, "/usr/bin/plutil", "-extract", "CFBundleShortVersionString", "raw", "-o", "-", plist).Output()
		cancel()
		if err == nil {
			if version := strings.TrimSpace(string(output)); version != "" {
				return version
			}
		}
	}
	return ""
}
