package service

import (
	"sync"
	"time"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/app"
	"github.com/up9cloud/gocron2/internal/modules/logger"
)

const logCleanInterval = 6 * time.Hour

var logCleanerOnce sync.Once

// startLogCleaner 按配置 log.retention_days 定期清理旧的任务日志。默认(0)不清理。
// 任务日志会随运行次数无限增长(每分钟一次的任务一年约 52 万行), 生产环境建议设置一个保留天数。
func startLogCleaner() {
	if app.Setting == nil || app.Setting.LogRetentionDays <= 0 {
		return
	}
	logCleanerOnce.Do(func() {
		days := app.Setting.LogRetentionDays
		logger.Infof("已启用任务日志自动清理: 保留最近 %d 天", days)
		go func() {
			// 启动 1 分钟后先清理一次, 之后每 6 小时一次
			t := time.NewTimer(time.Minute)
			for {
				<-t.C
				cleanOldLogs(days)
				t.Reset(logCleanInterval)
			}
		}()
	})
}

func cleanOldLogs(days int) {
	n, err := new(models.TaskLog).RemoveDay(days)
	if err != nil {
		logger.Errorf("自动清理任务日志失败: %s", err)
		return
	}
	if n > 0 {
		logger.Infof("自动清理任务日志: 删除了 %d 条 %d 天前的日志", n, days)
	}
}
