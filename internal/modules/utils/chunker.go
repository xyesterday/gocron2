package utils

import (
	"sync"
	"time"
	"unicode/utf8"
)

const (
	chunkInterval = 300 * time.Millisecond
	// 一行很长或没有换行(比如进度条)时, 最多等这么久就把已有内容推送出去
	chunkPartialAfter = 1500 * time.Millisecond
	chunkPartialBytes = 4096
)

// chunker 收集命令输出, 并按"整行 / 完整字符"为单位定时推送, 避免把一个多字节字符切成两半。
// 推送总量受 MaxOutputBytes 限制, 超出后只会提示一次"已截断"。
type chunker struct {
	mu      sync.Mutex
	pending []byte
	since   time.Time // pending 变为非空的时间
	emit    func(string)

	sent      int
	truncated bool
}

func newChunker(emit func(string)) *chunker {
	return &chunker{emit: emit}
}

// Write 实现 io.Writer: 只追加到缓冲, 不阻塞命令的输出
func (c *chunker) Write(p []byte) (int, error) {
	c.mu.Lock()
	if len(c.pending) == 0 && len(p) > 0 {
		c.since = time.Now()
	}
	c.pending = append(c.pending, p...)
	c.mu.Unlock()
	return len(p), nil
}

// run 定时推送, 直到 stop 被关闭
func (c *chunker) run(stop <-chan struct{}) {
	t := time.NewTicker(chunkInterval)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			c.flush(false)
		}
	}
}

// cut 计算本次可以推送的字节数
func (c *chunker) cut(final bool) int {
	n := len(c.pending)
	if n == 0 {
		return 0
	}
	if final {
		return n
	}
	// 优先推送到最后一个换行
	for i := n - 1; i >= 0; i-- {
		if c.pending[i] == '\n' {
			return i + 1
		}
	}
	// 没有换行: 内容太多或等得太久, 就推送到最后一个完整的 UTF-8 字符为止
	if n < chunkPartialBytes && time.Since(c.since) < chunkPartialAfter {
		return 0
	}
	end := n
	for i := 1; i <= utf8.UTFMax && i <= n; i++ {
		if utf8.RuneStart(c.pending[n-i]) {
			if !utf8.FullRune(c.pending[n-i:]) {
				end = n - i
			}
			break
		}
	}
	// 不是合法 UTF-8(例如 Windows 的 GBK 输出)时不能在字符中间切, 继续等换行或命令结束
	if end == 0 || !utf8.Valid(c.pending[:end]) {
		return 0
	}
	return end
}

// flush 推送缓冲中可以推送的部分。final 为 true 时推送全部剩余内容。
func (c *chunker) flush(final bool) {
	c.mu.Lock()
	n := c.cut(final)
	if n == 0 {
		c.mu.Unlock()
		return
	}
	data := string(c.pending[:n])
	c.pending = append(c.pending[:0], c.pending[n:]...)
	if len(c.pending) > 0 {
		c.since = time.Now()
	}
	c.mu.Unlock()

	if c.truncated {
		return
	}
	data = normalizeOutput(data)
	if remain := MaxOutputBytes - c.sent; len(data) > remain {
		data = TruncateOutputTo(data, remain) + truncatedNotice
		c.truncated = true
	}
	c.sent += len(data)
	if data != "" {
		c.emit(data)
	}
}
