// Package logger 是对标准库 log/slog 的薄封装。
//
// 日志同时输出到控制台与 <LogDir>/cron.log(自动轮转)。
// 在 Init 被调用之前使用默认的 stderr 输出, 因此单元测试中可以直接使用。
package logger

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"gopkg.in/natefinch/lumberjack.v2"
)

const logFileName = "cron.log"

var (
	mu    sync.RWMutex
	file  *lumberjack.Logger
	level slog.LevelVar
	l     = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: &level}))
)

// Init 初始化日志。logDir 为空时只输出到控制台。debug 为 true 时输出 DEBUG 级别并附带源码位置。
func Init(logDir string, debug bool) {
	Close() // 重复初始化时先释放上一次打开的日志文件
	var w io.Writer = os.Stdout
	var f *lumberjack.Logger
	if logDir != "" {
		f = &lumberjack.Logger{
			Filename:   filepath.Join(logDir, logFileName),
			MaxSize:    50, // MB
			MaxBackups: 10,
			MaxAge:     30, // days
			Compress:   true,
		}
		w = io.MultiWriter(os.Stdout, f)
	}
	level.Set(slog.LevelInfo)
	if debug {
		level.Set(slog.LevelDebug)
	}
	h := slog.NewTextHandler(w, &slog.HandlerOptions{Level: &level, AddSource: debug})
	mu.Lock()
	l = slog.New(h)
	file = f
	mu.Unlock()
}

// Close 关闭日志文件并切回控制台输出(主要用于测试, 否则 Windows 下无法删除临时目录)
func Close() {
	mu.Lock()
	defer mu.Unlock()
	if file != nil {
		_ = file.Close()
		file = nil
	}
	l = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: &level}))
}

// SetDebug 动态开关 DEBUG 日志
func SetDebug(debug bool) {
	if debug {
		level.Set(slog.LevelDebug)
	} else {
		level.Set(slog.LevelInfo)
	}
}

func emit(lv slog.Level, msg string) {
	mu.RLock()
	lg := l
	mu.RUnlock()
	ctx := context.Background()
	if !lg.Enabled(ctx, lv) {
		return
	}
	var pcs [1]uintptr
	runtime.Callers(3, pcs[:]) // 跳过 Callers、emit、公开函数
	r := slog.NewRecord(time.Now(), lv, msg, pcs[0])
	_ = lg.Handler().Handle(ctx, r)
}

func join(v []interface{}) string {
	return strings.TrimSuffix(fmt.Sprintln(v...), "\n")
}

func Debug(v ...interface{})                 { emit(slog.LevelDebug, join(v)) }
func Debugf(format string, v ...interface{}) { emit(slog.LevelDebug, fmt.Sprintf(format, v...)) }
func Info(v ...interface{})                  { emit(slog.LevelInfo, join(v)) }
func Infof(format string, v ...interface{})  { emit(slog.LevelInfo, fmt.Sprintf(format, v...)) }
func Warn(v ...interface{})                  { emit(slog.LevelWarn, join(v)) }
func Warnf(format string, v ...interface{})  { emit(slog.LevelWarn, fmt.Sprintf(format, v...)) }
func Error(v ...interface{})                 { emit(slog.LevelError, join(v)) }
func Errorf(format string, v ...interface{}) { emit(slog.LevelError, fmt.Sprintf(format, v...)) }

// IsDebug 当前是否启用了 DEBUG 级别
func IsDebug() bool {
	return level.Level() <= slog.LevelDebug
}

// Fatal 记录错误并以状态码 1 退出进程
func Fatal(v ...interface{}) {
	emit(slog.LevelError, "FATAL "+join(v))
	os.Exit(1)
}

// Fatalf 记录错误并以状态码 1 退出进程
func Fatalf(format string, v ...interface{}) {
	emit(slog.LevelError, "FATAL "+fmt.Sprintf(format, v...))
	os.Exit(1)
}
