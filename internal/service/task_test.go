package service

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/up9cloud/gocron2/internal/models"
)

func TestParseSpec(t *testing.T) {
	valid := []string{
		"0 * * * * *",
		"0 */5 * * * *",
		"0 0 0 * * 1",
		"0 0 0 1 * *",
		"*/5 * * * * ?",
		"@every 8h",
		"@daily",
		"0 0 12 * *", // 周可省略(与旧版 cron 库行为一致)
	}
	for _, spec := range valid {
		if err := ParseSpec(spec); err != nil {
			t.Errorf("%q 应当合法: %v", spec, err)
		}
	}
	invalid := []string{"", "abc", "* * *", "61 * * * * *", "0 0 25 * * *", "@every"}
	for _, spec := range invalid {
		if err := ParseSpec(spec); err == nil {
			t.Errorf("%q 应当非法", spec)
		}
	}
}

func TestInstanceTryAddIsAtomic(t *testing.T) {
	var inst Instance
	var winners int32
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if inst.tryAdd(1) {
				atomic.AddInt32(&winners, 1)
			}
		}()
	}
	wg.Wait()
	if winners != 1 {
		t.Fatalf("并发 tryAdd 只应有一个成功, 实际 %d", winners)
	}
	inst.done(1)
	if !inst.tryAdd(1) {
		t.Fatal("done 之后应当可以再次占位")
	}
}

type panicHandler struct{}

func (panicHandler) Run(models.Task, int64) (string, error) { panic("boom") }

func TestExecJobPanicIsFailure(t *testing.T) {
	res := execJob(panicHandler{}, models.Task{}, 1)
	if res.Err == nil {
		t.Fatal("handler panic 必须被记录为失败, 而不是成功")
	}
}

type countingHandler struct{ calls int }

func (h *countingHandler) Run(models.Task, int64) (string, error) {
	h.calls++
	return "", &testErr{}
}

type testErr struct{}

func (*testErr) Error() string { return "fail" }

func TestExecJobRetries(t *testing.T) {
	h := &countingHandler{}
	res := execJob(h, models.Task{RetryTimes: 2, RetryInterval: 1}, 1)
	if h.calls != 3 || res.Err == nil || res.RetryTimes != 2 {
		t.Fatalf("应当共执行 3 次(1 次 + 2 次重试)并返回失败: calls=%d res=%+v", h.calls, res)
	}
}

func TestLimitRunes(t *testing.T) {
	if got := limitRunes("你好世界", 2); got != "你好" {
		t.Fatalf("按字符截断失败: %q", got)
	}
	if got := limitRunes("abc", 10); got != "abc" {
		t.Fatalf("短字符串不应被修改: %q", got)
	}
}

func TestNormalizeSpecAndValidateNewSpec(t *testing.T) {
	r := func(c rune) string { return string(c) }
	// 都应当被规范化成 "0 0 9 * * *" 并通过校验
	good := map[string]string{
		"双空格":   "0 0  9 * * *",
		"制表符":   "0 0\t9 * * *",
		"首尾空白":  "  0 0 9 * * *\r\n",
		"不换行空格": "0 0" + r(0xA0) + "9 * * *",
		"全角空格":  "0 0" + r(0x3000) + "9 * * *",
		"零宽空格":  "0 0 " + r(0x200B) + "9 * * *",
		"BOM":   r(0xFEFF) + "0 0 9 * * *",
		"全角星号":  "0 0 9 " + r(0xFF0A) + " * *",
	}
	for name, spec := range good {
		if got := NormalizeSpec(spec); got != "0 0 9 * * *" {
			t.Errorf("%s: 规范化结果 %q", name, got)
		}
		if err := ValidateNewSpec(spec); err != nil {
			t.Errorf("%s: 应当通过校验: %v", name, err)
		}
	}
	if got := NormalizeSpec("0 0 9 * * 1" + r(0xFF0C) + "3"); got != "0 0 9 * * 1,3" {
		t.Errorf("全角逗号: %q", got)
	}
	// 5 段写法含义与标准 crontab 不同, 保存时要求写成 6 段
	if err := ValidateNewSpec("0 9 * * *"); err == nil {
		t.Error("5 段写法应被拒绝并提示")
	}
	for _, ok := range []string{"*/5 * * * * ?", "0 0 9 * * 1-5", "0 30 8,20 * * *", "0 0 0 1 JAN MON"} {
		if err := ValidateNewSpec(ok); err != nil {
			t.Errorf("%q 应通过: %v", ok, err)
		}
	}
	// 保存时一律要求 6 段, 不接受 @ 简写(已有任务里的 @every 仍可被调度器加载)
	for _, bad := range []string{"@every 8h", "@daily", "0 9 * * *", "0 0 9 * * * 2026", "", "* * *"} {
		if err := ValidateNewSpec(bad); err == nil {
			t.Errorf("%q 应被拒绝", bad)
		}
	}
	if err := ParseSpec("@every 8h"); err != nil {
		t.Errorf("调度器加载旧任务时仍应接受 @every: %v", err)
	}
	if err := ValidateNewSpec("0 0 9 * * * 2026"); err == nil {
		t.Error("7 段应被拒绝")
	}
}

func TestLiveLogFlushesOnlyWhenChanged(t *testing.T) {
	var mu sync.Mutex
	var writes []string
	hosts := []models.TaskHostDetail{
		{Name: "10.0.0.1", Port: 5921, Alias: "a"},
		{Name: "10.0.0.2", Port: 5921, Alias: "b"},
	}
	l := newLiveLog(7, hosts, func(id int64, text string) error {
		mu.Lock()
		defer mu.Unlock()
		if id != 7 {
			t.Errorf("日志 ID 错误: %d", id)
		}
		writes = append(writes, text)
		return nil
	})
	l.flush() // 没有新输出: 不写
	if len(writes) != 0 {
		t.Fatal("没有输出时不应写数据库")
	}
	l.append(0, "hello\n")
	l.append(1, "world\n")
	l.append(0, "again\n")
	l.append(5, "越界的主机下标应被忽略")
	l.flush()
	l.flush() // 没有变化: 不重复写
	if len(writes) != 1 {
		t.Fatalf("应只写一次: %d", len(writes))
	}
	want := "主机: [a-10.0.0.1:5921]\n\nhello\nagain\n\n\n主机: [b-10.0.0.2:5921]\n\nworld\n\n\n"
	if writes[0] != want {
		t.Fatalf("实时日志格式应与最终结果一致:\n got: %q\nwant: %q", writes[0], want)
	}
}

func TestLiveLogStopWaitsForWriter(t *testing.T) {
	var n int32
	l := newLiveLog(1, []models.TaskHostDetail{{Name: "h", Port: 1, Alias: "a"}}, func(int64, string) error {
		atomic.AddInt32(&n, 1)
		return nil
	})
	stop := l.start()
	l.append(0, "x")
	time.Sleep(liveLogInterval + 400*time.Millisecond)
	stop()
	after := atomic.LoadInt32(&n)
	if after == 0 {
		t.Fatal("定时器应写入过实时日志")
	}
	l.append(0, "y")
	time.Sleep(liveLogInterval + 300*time.Millisecond)
	if atomic.LoadInt32(&n) != after {
		t.Fatal("stop 之后不应再写入")
	}
}
