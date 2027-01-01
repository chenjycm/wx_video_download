//go:build windows

package system

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

// Command 创建外部命令，并避免 GUI 程序拉起 reg、PowerShell 等控制台程序时闪出终端。
func Command(name string, args ...string) *exec.Cmd {
	command := exec.Command(name, args...)
	command.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	return command
}
