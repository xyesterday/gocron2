package utils

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRandString(t *testing.T) {
	str := RandString(32)
	if len(str) != 32 {
		t.Fatalf("长度不匹配,目标长度32, 实际%d-%s", len(str), str)
	}
	if RandString(32) == str {
		t.Fatal("两次生成的随机串不应相同")
	}
}

func TestMd5(t *testing.T) {
	if got := Md5("123456"); got != "e10adc3949ba59abbe56e057f20f883e" {
		t.Fatalf("md5 结果错误: %s", got)
	}
}

func TestRandNumber(t *testing.T) {
	for i := 0; i < 1000; i++ {
		if num := RandNumber(10); num < 0 || num >= 10 {
			t.Fatalf("随机数不在有效范围内-%d", num)
		}
	}
}

func TestTruncateOutput(t *testing.T) {
	short := "abc"
	if TruncateOutput(short) != short {
		t.Fatal("短字符串不应被修改")
	}
	long := strings.Repeat("中", MaxOutputBytes) // 3MB
	out := TruncateOutput(long)
	if !strings.HasSuffix(out, truncatedNotice) {
		t.Fatal("缺少截断提示")
	}
	if len(out) > MaxOutputBytes+len(truncatedNotice) {
		t.Fatalf("截断后仍然过长: %d", len(out))
	}
	if strings.ContainsRune(out, '�') {
		t.Fatal("截断不应切断 UTF-8 字符")
	}
}

func TestToUTF8(t *testing.T) {
	// "你好" 的 GBK 编码
	gbk := string([]byte{0xC4, 0xE3, 0xBA, 0xC3})
	if got := ToUTF8(gbk); got != "你好" {
		t.Fatalf("GBK 转换失败: %q", got)
	}
	if got := ToUTF8("已经是utf8"); got != "已经是utf8" {
		t.Fatalf("UTF-8 不应被修改: %q", got)
	}
}

func TestExecShell(t *testing.T) {
	out, err := ExecShell(context.Background(), "echo hello")
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if !strings.Contains(out, "hello") {
		t.Fatalf("输出不符合预期: %q", out)
	}

	_, err = ExecShell(context.Background(), "exit 3")
	if err == nil {
		t.Fatal("非零退出码应返回错误")
	}
}

func TestExecShellTimeout(t *testing.T) {
	cmd := "sleep 30"
	if runtime.GOOS == "windows" {
		cmd = "ping -n 30 127.0.0.1"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := ExecShell(ctx, cmd)
	if err != ErrTimeoutKilled {
		t.Fatalf("期望超时错误, 实际: %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("超时后进程没有被及时杀掉: %v", time.Since(start))
	}
}

func TestExecShellQuotes(t *testing.T) {
	out, err := ExecShell(context.Background(), `echo "a b"  "c"`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "a b") {
		t.Fatalf("带引号的命令输出异常: %q", out)
	}
}

func TestExecShellStreamEmitsWhileRunning(t *testing.T) {
	cmd := "echo first; sleep 2; echo second"
	if runtime.GOOS == "windows" {
		cmd = "echo first & ping -n 3 127.0.0.1 >nul & echo second"
	}
	type got struct {
		at   time.Time
		text string
	}
	var mu sync.Mutex
	var chunks []got
	start := time.Now()
	err := ExecShellStream(context.Background(), cmd, func(c string) {
		mu.Lock()
		chunks = append(chunks, got{time.Now(), c})
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	var all strings.Builder
	for _, c := range chunks {
		all.WriteString(c.text)
	}
	if !strings.Contains(all.String(), "first") || !strings.Contains(all.String(), "second") {
		t.Fatalf("输出不完整: %q", all.String())
	}
	if len(chunks) < 2 {
		t.Fatalf("输出应分多次推送(而不是结束后一次性给出): %+v", chunks)
	}
	// 第一批输出必须在命令还在运行(sleep 期间)时就到达
	if d := chunks[0].at.Sub(start); d > 1500*time.Millisecond {
		t.Fatalf("第一批输出到达太晚: %v", d)
	}
	if !strings.Contains(chunks[0].text, "first") {
		t.Fatalf("第一批应包含 first: %q", chunks[0].text)
	}
}

func TestExecShellStreamError(t *testing.T) {
	var out strings.Builder
	err := ExecShellStream(context.Background(), "echo partial && exit 3", func(c string) { out.WriteString(c) })
	if err == nil || !strings.Contains(out.String(), "partial") {
		t.Fatalf("应保留输出并返回错误: out=%q err=%v", out.String(), err)
	}
}

func TestExecShellStreamTimeout(t *testing.T) {
	cmd := "echo begin; sleep 30"
	if runtime.GOOS == "windows" {
		cmd = "echo begin & ping -n 30 127.0.0.1 >nul"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	var out strings.Builder
	err := ExecShellStream(ctx, cmd, func(c string) { out.WriteString(c) })
	if err != ErrTimeoutKilled || !strings.Contains(out.String(), "begin") {
		t.Fatalf("超时应返回 ErrTimeoutKilled 并保留已有输出: out=%q err=%v", out.String(), err)
	}
}

func TestChunkerDoesNotSplitRunesAndCapsOutput(t *testing.T) {
	var got []string
	c := newChunker(func(s string) { got = append(got, s) })
	// "你好" 的 UTF-8 编码被拆成两次写入, 中间不含换行
	b := []byte("你好")
	c.Write(b[:2])
	c.since = time.Now().Add(-time.Hour) // 视为已等待很久, 触发"部分推送"
	c.flush(false)
	if len(got) != 0 {
		t.Fatalf("不完整的字符不应被推送: %q", got)
	}
	c.Write(b[2:])
	c.flush(false)
	if len(got) != 1 || got[0] != "你好" {
		t.Fatalf("补全后应完整推送: %q", got)
	}
	// 整行优先: 没有结尾换行的部分留到下次
	c.Write([]byte("line1\npart"))
	c.flush(false)
	if got[len(got)-1] != "line1\n" {
		t.Fatalf("应只推送整行: %q", got)
	}
	c.flush(true)
	if got[len(got)-1] != "part" {
		t.Fatalf("结束时应推送剩余内容: %q", got)
	}
	// 总量上限
	var total int
	c2 := newChunker(func(s string) { total += len(s) })
	big := strings.Repeat("x", MaxOutputBytes) + "\n"
	c2.Write([]byte(big))
	c2.Write([]byte(big))
	c2.flush(true)
	c2.Write([]byte("more\n"))
	c2.flush(true)
	if total > MaxOutputBytes+len(truncatedNotice) {
		t.Fatalf("推送总量应受上限约束: %d", total)
	}
}
