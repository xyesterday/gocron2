package server_test

import (
	"net"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	"github.com/up9cloud/gocron2/internal/modules/app"
	"github.com/up9cloud/gocron2/internal/modules/rpc/client"
	"github.com/up9cloud/gocron2/internal/modules/rpc/grpcpool"
	pb "github.com/up9cloud/gocron2/internal/modules/rpc/proto"
	"github.com/up9cloud/gocron2/internal/modules/rpc/server"
	"github.com/up9cloud/gocron2/internal/modules/setting"
)

func startServer(t *testing.T) (host string, port int) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := grpc.NewServer()
	pb.RegisterTaskServer(s, server.Server{})
	go s.Serve(l)
	t.Cleanup(s.Stop)
	app.Setting = &setting.Setting{}
	addr := l.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port
}

func sleepCmd() string {
	if runtime.GOOS == "windows" {
		return "ping -n 30 127.0.0.1"
	}
	return "sleep 30"
}

func TestExec(t *testing.T) {
	host, port := startServer(t)

	out, err := client.Exec(host, port, &pb.TaskRequest{Command: "echo hello", Timeout: 10, Id: 1})
	if err != nil || !strings.Contains(out, "hello") {
		t.Fatalf("执行失败: out=%q err=%v", out, err)
	}

	// 命令返回非零: 输出与错误都要带回
	out, err = client.Exec(host, port, &pb.TaskRequest{Command: "echo partial && exit 3", Timeout: 10, Id: 2})
	if err == nil || !strings.Contains(out, "partial") {
		t.Fatalf("非零退出码应返回错误并保留输出: out=%q err=%v", out, err)
	}
}

func TestExecTimeout(t *testing.T) {
	host, port := startServer(t)
	start := time.Now()
	_, err := client.Exec(host, port, &pb.TaskRequest{Command: sleepCmd(), Timeout: 1, Id: 3})
	if err == nil {
		t.Fatal("应当超时")
	}
	if time.Since(start) > 15*time.Second {
		t.Fatalf("超时后没有及时返回: %v", time.Since(start))
	}
}

func TestStop(t *testing.T) {
	host, port := startServer(t)
	done := make(chan error, 1)
	go func() {
		_, err := client.Exec(host, port, &pb.TaskRequest{Command: sleepCmd(), Timeout: 60, Id: 4})
		done <- err
	}()
	time.Sleep(500 * time.Millisecond)
	client.Stop(host, port, 4)
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "手动停止") {
			t.Fatalf("期望手动停止错误, 实际: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Stop 后任务没有退出")
	}
}

func TestExecInvalidUTF8(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("使用 printf 构造非法 UTF-8, 仅在类 Unix 系统运行")
	}
	host, port := startServer(t)
	// 非法 UTF-8 字节不能让 protobuf 序列化失败
	out, err := client.Exec(host, port, &pb.TaskRequest{Command: `printf 'ok\377\376'`, Timeout: 10, Id: 5})
	if err != nil || !strings.HasPrefix(out, "ok") {
		t.Fatalf("非法 UTF-8 输出处理失败: out=%q err=%v", out, err)
	}
}

func TestExecUnavailable(t *testing.T) {
	app.Setting = &setting.Setting{}
	// 一个没有服务监听的端口
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	_, err := client.Exec("127.0.0.1", port, &pb.TaskRequest{Command: "echo x", Timeout: 5, Id: 6})
	if err == nil {
		t.Fatal("连接不可用的节点应当报错")
	}
}

func TestExecStreamDeliversOutputWhileRunning(t *testing.T) {
	host, port := startServer(t)
	cmd := "echo step1; sleep 2; echo step2"
	if runtime.GOOS == "windows" {
		cmd = "echo step1 & ping -n 3 127.0.0.1 >nul & echo step2"
	}
	var mu sync.Mutex
	var firstAt time.Time
	var chunks []string
	start := time.Now()
	out, err := client.ExecStream(host, port, &pb.TaskRequest{Command: cmd, Timeout: 20, Id: 11}, func(c string) {
		mu.Lock()
		defer mu.Unlock()
		if firstAt.IsZero() {
			firstAt = time.Now()
		}
		chunks = append(chunks, c)
	})
	if err != nil || !strings.Contains(out, "step1") || !strings.Contains(out, "step2") {
		t.Fatalf("执行失败: out=%q err=%v", out, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(chunks) < 2 {
		t.Fatalf("输出应分批实时到达: %q", chunks)
	}
	if d := firstAt.Sub(start); d > 1500*time.Millisecond {
		t.Fatalf("第一批输出应在命令执行期间就到达, 实际等了 %v", d)
	}
}

func TestExecStreamErrorAndStop(t *testing.T) {
	host, port := startServer(t)
	out, err := client.ExecStream(host, port, &pb.TaskRequest{Command: "echo partial && exit 3", Timeout: 10, Id: 12}, nil)
	if err == nil || !strings.Contains(out, "partial") {
		t.Fatalf("非零退出码应返回错误并保留输出: out=%q err=%v", out, err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := client.ExecStream(host, port, &pb.TaskRequest{Command: sleepCmd(), Timeout: 60, Id: 13}, nil)
		done <- err
	}()
	time.Sleep(600 * time.Millisecond)
	client.Stop(host, port, 13)
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "手动停止") {
			t.Fatalf("期望手动停止错误: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Stop 后流式任务没有退出")
	}
}

func TestProbeOnlineOffline(t *testing.T) {
	app.Setting = &setting.Setting{}

	// 新版节点: 注册了标准健康检查
	l1, _ := net.Listen("tcp", "127.0.0.1:0")
	s1 := grpc.NewServer()
	pb.RegisterTaskServer(s1, server.Server{})
	healthpb.RegisterHealthServer(s1, health.NewServer())
	go s1.Serve(l1)
	t.Cleanup(s1.Stop)
	if err := grpcpool.Pool.Probe(l1.Addr().String(), 2*time.Second); err != nil {
		t.Fatalf("新版节点应在线: %v", err)
	}

	// 没有任何服务监听: 离线, 并且要在超时时间内返回
	l2, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := l2.Addr().String()
	l2.Close()
	start := time.Now()
	if err := grpcpool.Pool.Probe(dead, 2*time.Second); err == nil {
		t.Fatal("没有监听的地址应判定为离线")
	}
	if time.Since(start) > 4*time.Second {
		t.Fatalf("离线检测耗时过长: %v", time.Since(start))
	}

	// 节点停止后再检测: 应从在线变为离线
	s1.Stop()
	if err := grpcpool.Pool.Probe(l1.Addr().String(), 2*time.Second); err == nil {
		t.Fatal("节点停止后应判定为离线")
	}
}
