package service

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// 保存任务时使用的严格解析器: 必须正好 6 段(秒 分 时 日 月 周), 不支持 @every / @daily 等简写。
//
// 之所以强制 6 段: 标准 crontab 是 5 段("分 时 日 月 周"), 而本系统第一段是秒。
// 如果允许省略, 5 段的 "0 9 * * *" 会被当成 "秒=0 分=9 时=每小时", 即每小时第 9 分钟执行,
// 与"每天 9 点"的本意完全不同, 而且不会报任何错误。
var strictParser = cron.NewParser(
	cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow,
)

// SpecFieldNames 6 段的名称
var specFieldNames = [6]string{"秒", "分", "时", "日", "月", "周"}

// ValidateNewSpec 保存任务时使用的校验: 先规范化, 再要求正好 6 段并且每段合法。
func ValidateNewSpec(spec string) error {
	_, err := parseStrict(NormalizeSpec(spec))
	return err
}

func parseStrict(normalized string) (cron.Schedule, error) {
	fields := strings.Fields(normalized)
	if len(fields) != 6 {
		return nil, fmt.Errorf("必须是 6 段: 秒 分 时 日 月 周(当前是 %d 段)。例如每天 9 点整: 0 0 9 * * *; 标准 5 段写法请在最前面补一个 0 作为秒; 不支持 @every 等简写", len(fields))
	}
	sched, err := strictParser.Parse(normalized)
	if err != nil {
		return nil, translateParseError(err, fields)
	}
	return sched, nil
}

// 把 robfig/cron 的英文报错尽量翻译成能定位到具体哪一段的中文提示
func translateParseError(err error, fields []string) error {
	// 逐段单独解析, 找出第一个有问题的段
	for i, f := range fields {
		probe := make([]string, 6)
		for j := range probe {
			probe[j] = "*"
		}
		probe[i] = f
		if _, e := strictParser.Parse(strings.Join(probe, " ")); e != nil {
			return fmt.Errorf("第 %d 段「%s」有误: %q 不合法(%s)", i+1, specFieldNames[i], f, fieldRangeHint(i))
		}
	}
	return errors.New(err.Error())
}

func fieldRangeHint(i int) string {
	switch i {
	case 0, 1:
		return "取值 0-59"
	case 2:
		return "取值 0-23"
	case 3:
		return "取值 1-31"
	case 4:
		return "取值 1-12 或 JAN-DEC"
	default:
		return "取值 0-6(0 和 7 都是周日)或 SUN-SAT"
	}
}

// SpecField 一段的含义说明
type SpecField struct {
	Name  string `json:"name"`  // 秒 分 时 日 月 周
	Value string `json:"value"` // 该段的原始内容
	Desc  string `json:"desc"`  // 中文解释
}

// SpecPreview 表达式预览结果, 供前端"Cron 助手"使用
type SpecPreview struct {
	Valid      bool        `json:"valid"`
	Error      string      `json:"error"`
	Normalized string      `json:"normalized"` // 规范化后的表达式(去除不可见字符、全角转半角、合并空白)
	Fields     []SpecField `json:"fields"`
	Next       []string    `json:"next"` // 接下来的若干次执行时间(服务器本地时间)
}

// PreviewSpec 校验表达式并返回各段含义与接下来 count 次的执行时间。
// 执行时间使用的就是调度器所用的同一套解析与计算逻辑, 所以预览结果等同于实际调度结果。
func PreviewSpec(spec string, count int) SpecPreview {
	res := SpecPreview{Normalized: NormalizeSpec(spec), Fields: []SpecField{}, Next: []string{}}
	fields := strings.Fields(res.Normalized)
	if len(fields) == 6 {
		for i, f := range fields {
			res.Fields = append(res.Fields, SpecField{Name: specFieldNames[i], Value: f, Desc: describeField(i, f)})
		}
	}
	sched, err := parseStrict(res.Normalized)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.Valid = true
	t := time.Now()
	for i := 0; i < count; i++ {
		t = sched.Next(t)
		if t.IsZero() {
			break
		}
		res.Next = append(res.Next, t.Format("2006-01-02 15:04:05")+" "+weekdayName(t.Weekday()))
	}
	if len(res.Next) == 0 {
		res.Error = "该表达式在可预见的时间内不会触发(例如 2 月 30 日)"
		res.Valid = false
	}
	return res
}

var weekdayNames = [7]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

func weekdayName(w time.Weekday) string { return weekdayNames[w] }

// 各段的单位词: 用于 "每N{unit}"
var fieldUnits = [6]string{"秒", "分钟", "小时", "天", "个月", "天"}

// 单个取值的中文: 3 -> "3秒" / "3分" / "3点" / "3号" / "3月" / "周三"
func fmtValue(i int, v string) string {
	u := strings.ToUpper(v)
	switch i {
	case 0:
		return v + "秒"
	case 1:
		return v + "分"
	case 2:
		return v + "点"
	case 3:
		return v + "号"
	case 4:
		months := map[string]string{"JAN": "1", "FEB": "2", "MAR": "3", "APR": "4", "MAY": "5", "JUN": "6",
			"JUL": "7", "AUG": "8", "SEP": "9", "OCT": "10", "NOV": "11", "DEC": "12"}
		if m, ok := months[u]; ok {
			v = m
		}
		return v + "月"
	default:
		days := map[string]int{"SUN": 0, "MON": 1, "TUE": 2, "WED": 3, "THU": 4, "FRI": 5, "SAT": 6}
		if d, ok := days[u]; ok {
			return weekdayNames[d]
		}
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 7 {
			return weekdayNames[n%7]
		}
		return v
	}
}

// describeField 把一段表达式翻译成中文
func describeField(i int, expr string) string {
	if expr == "*" || expr == "?" {
		if i == 3 || i == 5 {
			return "不限制"
		}
		return "每" + strings.TrimSuffix(fieldUnits[i], "钟")
	}
	parts := strings.Split(expr, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, describeToken(i, p))
	}
	return strings.Join(out, "、")
}

func describeToken(i int, tok string) string {
	rangePart, step, hasStep := strings.Cut(tok, "/")
	var base string
	switch {
	case rangePart == "*" || rangePart == "?":
		base = ""
	case strings.Contains(rangePart, "-"):
		a, b, _ := strings.Cut(rangePart, "-")
		base = fmtValue(i, a) + "到" + fmtValue(i, b)
	default:
		base = fmtValue(i, rangePart)
	}
	if !hasStep {
		return base
	}
	every := "每" + step + fieldUnits[i]
	if i == 5 {
		every = "每" + step + "天(按周几)"
	}
	if base == "" {
		return every
	}
	if !strings.Contains(rangePart, "-") { // 如 5/15: 从 5 开始, 每 15
		return "从" + base + "开始," + every
	}
	return base + "之间," + every
}
