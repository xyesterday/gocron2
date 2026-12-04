package utils

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// 子进程被杀死后, 等待其输出管道关闭的最长时间
const killWaitDelay = 3 * time.Second

// ErrTimeoutKilled 命令超时(或被取消)而被强制结束
var ErrTimeoutKilled = errors.New("timeout killed")

// limitedBuffer 并发安全, 且最多保存 MaxOutputBytes 字节的输出
type limitedBuffer struct {
	mu        sync.Mutex
	buf       []byte
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if remain := MaxOutputBytes - len(b.buf); remain > 0 {
		if len(p) > remain {
			b.buf = append(b.buf, p[:remain]...)
			b.truncated = true
		} else {
			b.buf = append(b.buf, p...)
		}
	} else if len(p) > 0 {
		b.truncated = true
	}

	// 始终报告全部写入, 否则子进程会因管道写失败而提前退出
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := string(b.buf)
	if b.truncated {
		s += truncatedNotice
	}

	return s
}

// runCommand 启动 cmd 并等待结束, ctx 结束时调用 kill 杀死整个进程树。
// 相比先 goroutine 再读 cmd.Process 的写法, 这里先 Start 再等待, 避免了 nil 指针与 goroutine 泄漏。
func runCommand(ctx context.Context, cmd *exec.Cmd, kill func(*os.Process), tee io.Writer) (string, error) {
	var out limitedBuffer
	var w io.Writer = &out
	if tee != nil {
		w = io.MultiWriter(&out, tee)
	}
	cmd.Stdout = w
	cmd.Stderr = w
	cmd.WaitDelay = killWaitDelay
	if err := cmd.Start(); err != nil {
		return "", err
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		return out.String(), err
	case <-ctx.Done():
		kill(cmd.Process)
		<-done // 进程被杀后 Wait 会很快返回(受 WaitDelay 约束)
		return out.String(), ErrTimeoutKilled
	}
}

// ExecShell 执行shell命令, 可通过 ctx 设置执行超时时间。返回完整输出(最多 MaxOutputBytes)。
func ExecShell(ctx context.Context, command string) (string, error) {
	cmd, kill := shellCommand(command)
	out, err := runCommand(ctx, cmd, kill, nil)
	return normalizeOutput(out), err
}

// ExecShellStream 与 ExecShell 相同, 但命令一产生输出就通过 emit 回调推送(约每 300ms 一批, 按行/字符边界切分),
// 用于把任务日志实时报告给调度器。emit 只会在单个 goroutine 中被依次调用。命令结束时返回错误(成功为 nil)。
func ExecShellStream(ctx context.Context, command string, emit func(chunk string)) error {
	cmd, kill := shellCommand(command)
	c := newChunker(emit)
	stop := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		c.run(stop)
	}()
	_, err := runCommand(ctx, cmd, kill, c)
	close(stop)
	<-finished
	c.flush(true)
	return err
}
