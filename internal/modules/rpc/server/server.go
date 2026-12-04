package server

import (
	"context"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"

	"github.com/up9cloud/gocron2/internal/modules/rpc/auth"
	pb "github.com/up9cloud/gocron2/internal/modules/rpc/proto"
	"github.com/up9cloud/gocron2/internal/modules/utils"
)

type Server struct {
	pb.UnimplementedTaskServer
}

var keepAlivePolicy = keepalive.EnforcementPolicy{
	MinTime:             10 * time.Second,
	PermitWithoutStream: true,
}

var keepAliveParams = keepalive.ServerParameters{
	MaxConnectionIdle: 30 * time.Second,
	Time:              30 * time.Second,
	Timeout:           3 * time.Second,
}

func (s Server) Run(ctx context.Context, req *pb.TaskRequest) (resp *pb.TaskResponse, err error) {
	defer func() {
		// 之前 panic 后返回 (nil, nil), 调用方会收到空响应而误判为成功
		if r := recover(); r != nil {
			slog.Error("execute cmd panic", "id", req.Id, "panic", r)
			resp = &pb.TaskResponse{Error: "节点执行任务时发生 panic"}
			err = nil
		}
	}()
	slog.Info("execute cmd start", "id", req.Id, "cmd", req.Command)
	output, execErr := utils.ExecShell(ctx, req.Command)
	resp = new(pb.TaskResponse)
	resp.Output = output
	if execErr != nil {
		resp.Error = execErr.Error()
	}
	slog.Info("execute cmd end", "id", req.Id, "cmd", req.Command, "err", resp.Error)

	return resp, nil
}

// Start 启动 gRPC 服务并阻塞, 直到收到退出信号
func Start(addr string, enableTLS bool, certificate auth.Certificate) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		slog.Error("listen failed", "err", err)
		os.Exit(1)
	}
	opts := []grpc.ServerOption{
		grpc.KeepaliveParams(keepAliveParams),
		grpc.KeepaliveEnforcementPolicy(keepAlivePolicy),
	}
	if enableTLS {
		tlsConfig, err := certificate.GetTLSConfigForServer()
		if err != nil {
			slog.Error("load tls config failed", "err", err)
			os.Exit(1)
		}
		opts = append(opts, grpc.Creds(credentials.NewTLS(tlsConfig)))
	} else if !isLoopback(addr) {
		slog.Warn("gocron2-node 未启用 TLS 且监听在非本机地址: 任何能访问该端口的人都可以在本机执行任意命令, 请确认网络已隔离或启用 -enable-tls")
	}
	server := grpc.NewServer(opts...)
	pb.RegisterTaskServer(server, Server{})
	// 标准 gRPC 健康检查: 调度器用它判断节点是否在线(不需要在节点上执行命令)
	healthpb.RegisterHealthServer(server, health.NewServer())
	slog.Info("server listen", "addr", addr)

	go func() {
		if err := server.Serve(l); err != nil {
			slog.Error("serve failed", "err", err)
			os.Exit(1)
		}
	}()

	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	for {
		s := <-c
		slog.Info("收到信号", "signal", s)
		switch s {
		case syscall.SIGHUP:
			slog.Info("收到终端断开信号, 忽略")
		case syscall.SIGINT, syscall.SIGTERM:
			slog.Info("应用准备退出")
			server.GracefulStop()
			return
		}
	}
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// RunStream 流式执行: 命令产生输出就立即推送给调度器, 最后发送一条 done=true 的消息携带错误信息。
func (s Server) RunStream(req *pb.TaskRequest, stream grpc.ServerStreamingServer[pb.TaskChunk]) (err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("execute cmd panic", "id", req.Id, "panic", r)
			err = stream.Send(&pb.TaskChunk{Done: true, Error: "节点执行任务时发生 panic"})
		}
	}()
	slog.Info("execute cmd start (stream)", "id", req.Id, "cmd", req.Command)
	var sendErr error
	execErr := utils.ExecShellStream(stream.Context(), req.Command, func(chunk string) {
		if sendErr == nil {
			sendErr = stream.Send(&pb.TaskChunk{Output: chunk})
		}
	})
	if sendErr != nil {
		// 调度器已断开(任务被停止或调度器退出), 此时命令已随 stream 的 context 被取消
		slog.Warn("execute cmd stream broken", "id", req.Id, "err", sendErr)
		return sendErr
	}
	last := &pb.TaskChunk{Done: true}
	if execErr != nil {
		last.Error = execErr.Error()
	}
	slog.Info("execute cmd end (stream)", "id", req.Id, "cmd", req.Command, "err", last.Error)

	return stream.Send(last)
}
