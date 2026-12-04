//go:build windows

package utils

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

// shellCommand 构造执行 shell 命令的 Cmd, 以及超时时杀掉整个进程树的函数
func shellCommand(command string) (*exec.Cmd, func(*os.Process)) {
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow: true, // 隐藏cmd窗口
		// 直接指定命令行, 避免 Go 对参数中的引号做转义导致带引号的命令失效
		CmdLine: `cmd.exe /S /C "` + command + `"`,
	}

	return cmd, func(p *os.Process) {
		if p == nil {
			return
		}
		_ = exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(p.Pid)).Run()
		_ = p.Kill()
	}
}

// normalizeOutput windows 控制台输出通常是 GBK, 需转换为 UTF-8 才能入库/传输
func normalizeOutput(s string) string {
	return ToUTF8(s)
}
