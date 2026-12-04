package service

import (
	"strings"
	"testing"
)

func TestValidateNewSpecErrorsPointToField(t *testing.T) {
	cases := map[string]string{
		"0 0 25 * * *": "第 3 段",
		"61 0 9 * * *": "第 1 段",
		"0 0 9 32 * *": "第 4 段",
		"0 0 9 * 13 *": "第 5 段",
		"0 0 9 * * 8":  "第 6 段",
		"0 0 9 * * x":  "第 6 段",
	}
	for spec, want := range cases {
		err := ValidateNewSpec(spec)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: 期望错误指出 %q, 实际 %v", spec, want, err)
		}
	}
	err := ValidateNewSpec("0 9 * * *")
	if err == nil || !strings.Contains(err.Error(), "必须是 6 段") || !strings.Contains(err.Error(), "5 段") {
		t.Errorf("5 段的提示应说明原因: %v", err)
	}
}

func TestPreviewSpec(t *testing.T) {
	p := PreviewSpec("0 0  9 * * 1-5", 5)
	if !p.Valid || p.Normalized != "0 0 9 * * 1-5" || len(p.Next) != 5 || len(p.Fields) != 6 {
		t.Fatalf("预览异常: %+v", p)
	}
	for _, n := range p.Next {
		if !strings.Contains(n, " 09:00:00 周") || strings.HasSuffix(n, "周六") || strings.HasSuffix(n, "周日") {
			t.Errorf("执行时间应是工作日 9 点整: %s", n)
		}
	}
	// 粘贴的脏数据: 先规范化再预览
	p = PreviewSpec("0 0 9 "+string(rune(0xFF0A))+" * *", 3)
	if !p.Valid || p.Normalized != "0 0 9 * * *" {
		t.Fatalf("全角星号应被规范化: %+v", p)
	}
	// 非法: 返回错误但仍给出规范化结果, 不返回执行时间
	p = PreviewSpec("0 0 9 * *", 5)
	if p.Valid || p.Error == "" || len(p.Next) != 0 {
		t.Fatalf("5 段应无效: %+v", p)
	}
	// 永远不会触发: 2 月 30 日
	p = PreviewSpec("0 0 0 30 2 *", 5)
	if p.Valid {
		t.Fatalf("2 月 30 日不应有效: %+v", p)
	}
}

func TestDescribeField(t *testing.T) {
	cases := []struct {
		idx  int
		expr string
		want string
	}{
		{0, "0", "0秒"},
		{1, "*/5", "每5分钟"},
		{2, "*", "每小时"},
		{2, "9-17", "9点到17点"},
		{2, "8,20", "8点、20点"},
		{3, "?", "不限制"},
		{3, "1", "1号"},
		{4, "JAN", "1月"},
		{5, "1-5", "周一到周五"},
		{5, "0", "周日"},
		{5, "7", "周日"},
		{1, "10/15", "从10分开始,每15分钟"},
		{2, "8-18/2", "8点到18点之间,每2小时"},
	}
	for _, c := range cases {
		if got := describeField(c.idx, c.expr); got != c.want {
			t.Errorf("describeField(%d, %q) = %q, 期望 %q", c.idx, c.expr, got, c.want)
		}
	}
}
