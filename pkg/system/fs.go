package system

import (
	"fmt"
	"os/exec"
	"runtime"
)

// Open opens the file or directory using the default application
func Open(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = Command("explorer", path)
	case "darwin":
		cmd = Command("open", path)
	case "linux":
		cmd = Command("xdg-open", path)
	default:
		return fmt.Errorf("unsupported operating system: %s", runtime.GOOS)
	}
	return cmd.Start()
}

// ShowInExplorer opens the file explorer and highlights the specified file
func ShowInExplorer(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = Command("explorer", "/select,", path)
	case "darwin":
		cmd = Command("open", "-R", path)
	case "linux":
		cmd = Command("xdg-open", path)
	default:
		return fmt.Errorf("unsupported operating system: %s", runtime.GOOS)
	}
	return cmd.Start()
}
