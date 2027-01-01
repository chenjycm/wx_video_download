//go:build !windows

package system

import "os/exec"

// Command 创建外部命令。
func Command(name string, args ...string) *exec.Cmd {
	return exec.Command(name, args...)
}
