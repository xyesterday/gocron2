// Command gocron2
package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/app"
	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/setting"
	"github.com/up9cloud/gocron2/internal/routers"
	"github.com/up9cloud/gocron2/internal/service"
)

// 版本信息, 构建时通过 -ldflags "-X main.AppVersion=..." 覆盖
var (
	AppVersion           = "1.7.1"
	BuildDate, GitCommit string
)

// web服务器默认端口
const DefaultPort = 5920

func main() {
	cmd := &cli.Command{
		Name:     "gocron2",
		Usage:    "gocron2 service",
		Version:  "\n" + app.FormatVersion(AppVersion, GitCommit, BuildDate),
		Commands: getCommands(),
	}
	if err := cmd.Run(context.Background(), os.Args); err != nil {
		logger.Fatal(err)
	}
}

// getCommands
func getCommands() []*cli.Command {
	return []*cli.Command{{
		Name:   "web",
		Usage:  "run web server",
		Action: runWeb,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:  "host",
				Value: "0.0.0.0",
				Usage: "bind host",
			},
			&cli.IntFlag{
				Name:    "port",
				Aliases: []string{"p"},
				Value:   DefaultPort,
				Usage:   "bind port",
			},
			&cli.StringFlag{
				Name:    "env",
				Aliases: []string{"e"},
				Value:   "prod",
				Usage:   "runtime environment, dev|test|prod (dev 会输出更多日志)",
			},
		},
	}}
}

func runWeb(_ context.Context, cmd *cli.Command) error {
	debug := cmd.String("env") == "dev"
	// 初始化应用
	app.InitEnv(AppVersion, debug)
	// 初始化模块 DB、定时任务等
	initModule()

	engine := routers.NewEngine(debug)
	addr := net.JoinHostPort(cmd.String("host"), strconv.Itoa(parsePort(cmd.Int("port"))))
	srv := &http.Server{
		Addr:              addr,
		Handler:           engine,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	// 捕捉信号, 优雅退出
	go catchSignal(srv)

	logger.Infof("gocron2 %s 监听 http://%s", AppVersion, addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	// ListenAndServe 在 Shutdown 之后立即返回, 这里等待 catchSignal 完成清理并退出进程
	select {}
}

func initModule() {
	if !app.Installed {
		logger.Info("应用尚未安装, 请在浏览器中打开页面完成安装")
		return
	}

	config, err := setting.Read(app.AppConfig)
	if err != nil {
		logger.Fatal("读取应用配置失败", err)
	}
	app.Setting = config
	if config.AllowLocalhostBypass {
		logger.Warn("allow_localhost_bypass 已开启: 来自本机的请求无需登录即为超级管理员")
	}
	if !config.ApiSignEnable {
		logger.Warn("api.sign.enable 已关闭: /api/v1 接口不需要签名即可调用")
	}

	// 初始化DB
	models.Db = models.CreateDb()

	// 版本升级
	upgradeIfNeed()

	// 初始化定时任务
	service.ServiceTask.Initialize()
}

// 校验端口范围, 非法时使用默认端口
func parsePort(port int) int {
	if port <= 0 || port > 65535 {
		return DefaultPort
	}

	return port
}

// 捕捉信号: 第一次 SIGINT/SIGTERM 优雅退出(等待运行中的任务结束), 再收到一次则立即退出
func catchSignal(srv *http.Server) {
	c := make(chan os.Signal, 2)
	signal.Notify(c, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	shuttingDown := false
	for s := range c {
		logger.Info("收到信号 -- ", s)
		switch s {
		case syscall.SIGHUP:
			logger.Info("收到终端断开信号, 忽略")
		default:
			if shuttingDown {
				logger.Warn("再次收到退出信号, 强制退出")
				os.Exit(1)
			}
			shuttingDown = true
			go shutdown(srv)
		}
	}
}

// 应用退出
func shutdown(srv *http.Server) {
	defer func() {
		logger.Info("已退出")
		os.Exit(0)
	}()

	logger.Info("应用准备退出, 再次按 Ctrl+C 可强制退出")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Warn("关闭 HTTP 服务出错: ", err)
	}

	if !app.Installed {
		return
	}
	// 停止所有任务调度, 等待运行中的任务结束
	logger.Info("停止定时任务调度")
	service.ServiceTask.WaitAndExit()
}

// 判断应用是否需要升级, 当存在版本号文件且版本小于app.VersionId时升级
func upgradeIfNeed() {
	currentVersionId := app.GetCurrentVersionId()
	logger.Infof("当前版本号%d", currentVersionId)
	// 没有版本号文件
	if currentVersionId == 0 {
		return
	}
	if currentVersionId >= app.VersionId {
		return
	}

	migration := new(models.Migration)
	logger.Infof("版本升级开始, 当前版本号%d", currentVersionId)

	migration.Upgrade(currentVersionId)
	app.UpdateVersionFile()

	logger.Infof("已升级到最新版本%d", app.VersionId)
}
