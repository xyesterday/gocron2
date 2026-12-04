//go:build !windows

package utils

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// 优先使用 bash, 精简镜像(如 alpine)中没有 bash 时退回 sh
func shellPath() string {
	if p, err := exec.LookPath("bash"); err == nil {
		return p
	}

	return "/bin/sh"
}

// shellCommand 构造执行 shell 命令的 Cmd, 以及超时时杀掉整个进程树的函数
func shellCommand(command string) (*exec.Cmd, func(*os.Process)) {
	cmd := exec.Command(shellPath(), "-c", command)
	// 独立进程组, 超时时可以整组杀掉(包括命令派生的子进程)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	return cmd, func(p *os.Process) {
		if p != nil && p.Pid > 0 {
			_ = syscall.Kill(-p.Pid, syscall.SIGKILL)
		}
	}
}

// normalizeOutput protobuf 的 string 字段要求合法 UTF-8, 二进制输出需要替换非法字节
func normalizeOutput(s string) string {
	return strings.ToValidUTF8(s, "�")
}
