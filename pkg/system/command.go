package system

// RunCommand 运行外部命令。Windows 下会隐藏子进程的控制台窗口。
func RunCommand(cmd string, args ...string) error {
	command := Command(cmd, args...)
	return command.Run()
}
