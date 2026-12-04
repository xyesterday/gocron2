package service

import (
	"strings"
	"sync"
	"time"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/utils"
)

// 实时日志写入数据库的间隔
const liveLogInterval = time.Second

// updateLiveResult 把当前输出写入任务日志(默认实现, 测试中可替换)
var updateLiveResult = func(logId int64, text string) error {
	_, err := new(models.TaskLog).Update(logId, models.CommonMap{"result": text})
	return err
}

// liveLog 汇总多个节点正在产生的输出, 并定期写入任务日志的 result 字段。
type liveLog struct {
	logId  int64
	hosts  []models.TaskHostDetail
	update func(logId int64, text string) error

	mu    sync.Mutex
	outs  []strings.Builder
	dirty bool
}

func newLiveLog(logId int64, hosts []models.TaskHostDetail, update func(int64, string) error) *liveLog {
	return &liveLog{logId: logId, hosts: hosts, update: update, outs: make([]strings.Builder, len(hosts))}
}

// append 追加第 idx 台主机的新输出
func (l *liveLog) append(idx int, chunk string) {
	if idx < 0 || idx >= len(l.outs) || chunk == "" {
		return
	}
	l.mu.Lock()
	// 单台主机最多保留 MaxOutputBytes, 超出的实时内容丢弃(最终结果仍以节点返回的为准)
	if remain := utils.MaxOutputBytes - l.outs[idx].Len(); remain > 0 {
		l.outs[idx].WriteString(utils.TruncateOutputTo(chunk, remain))
		l.dirty = true
	}
	l.mu.Unlock()
}

// render 生成与最终结果相同格式的文本
func (l *liveLog) render() string {
	var b strings.Builder
	for i, th := range l.hosts {
		b.WriteString(formatHostResult(th, "", l.outs[i].String()))
	}
	return utils.TruncateOutput(b.String())
}

// flush 如果有新输出就写入一次
func (l *liveLog) flush() {
	if l.logId <= 0 {
		return
	}
	l.mu.Lock()
	if !l.dirty {
		l.mu.Unlock()
		return
	}
	text := l.render()
	l.dirty = false
	l.mu.Unlock()
	if err := l.update(l.logId, text); err != nil {
		logger.Warnf("写入实时日志失败#日志ID-%d#%s", l.logId, err)
	}
}

// start 启动定时写入, 返回的函数用于停止并等待写入协程退出
func (l *liveLog) start() (stop func()) {
	quit := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(liveLogInterval)
		defer t.Stop()
		for {
			select {
			case <-quit:
				return
			case <-t.C:
				l.flush()
			}
		}
	}()
	return func() {
		close(quit)
		<-done
	}
}
