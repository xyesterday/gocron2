package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/rpc/grpcpool"
	pb "github.com/up9cloud/gocron2/internal/modules/rpc/proto"
	"github.com/up9cloud/gocron2/internal/modules/utils"
)

var (
	taskMap sync.Map
)

var (
	errUnavailable = errors.New("无法连接远程服务器")
)

// Addr 拼接 host:port, 能正确处理 IPv6 地址
func Addr(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func generateTaskUniqueKey(ip string, port int, id int64) string {
	return fmt.Sprintf("%s:%d", Addr(ip, port), id)
}

func Stop(ip string, port int, id int64) {
	key := generateTaskUniqueKey(ip, port, id)
	cancel, ok := taskMap.Load(key)
	if !ok {
		return
	}
	cancel.(context.CancelFunc)()
}

func Exec(ip string, port int, taskReq *pb.TaskRequest) (output string, err error) {
	defer func() {
		// panic 必须作为错误返回, 否则调用方会把它当成任务执行成功
		if r := recover(); r != nil {
			logger.Error("panic#rpc/client.go:Exec#", r)
			err = fmt.Errorf("rpc 调用 panic: %v", r)
		}
	}()
	addr := Addr(ip, port)
	c, err := grpcpool.Pool.Get(addr)
	if err != nil {
		return "", err
	}
	// 注意: 这里不要直接修改调用方传入的 taskReq(多个主机的 goroutine 共享同一个请求对象, 会产生数据竞争)
	// protobuf 的 string 字段必须是合法 UTF-8, 否则整个调用会以 "error while marshaling" 失败
	req := &pb.TaskRequest{Command: strings.ToValidUTF8(taskReq.Command, "�"), Timeout: taskReq.Timeout, Id: taskReq.Id}
	if req.Timeout <= 0 || req.Timeout > 86400 {
		req.Timeout = 86400
	}
	timeout := time.Duration(req.Timeout) * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	taskUniqueKey := generateTaskUniqueKey(ip, port, req.Id)
	taskMap.Store(taskUniqueKey, cancel)
	defer taskMap.Delete(taskUniqueKey)

	resp, err := c.Run(ctx, req)
	if err != nil {
		return parseGRPCError(err)
	}

	if resp.Error == "" {
		return resp.Output, nil
	}

	return resp.Output, errors.New(resp.Error)
}

func parseGRPCError(err error) (string, error) {
	switch status.Code(err) {
	case codes.Unavailable:
		return "", errUnavailable
	case codes.DeadlineExceeded:
		return "", errors.New("执行超时, 强制结束")
	case codes.Canceled:
		return "", errors.New("手动停止")
	}
	return "", err
}

// ExecStream 与 Exec 类似, 但会在节点产生输出时通过 onOutput 实时回调(用于把任务日志实时显示在调度器里)。
// 返回的 output 是完整输出(最多 utils.MaxOutputBytes)。
func ExecStream(ip string, port int, taskReq *pb.TaskRequest, onOutput func(chunk string)) (output string, err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Error("panic#rpc/client.go:ExecStream#", r)
			err = fmt.Errorf("rpc 调用 panic: %v", r)
		}
	}()
	c, err := grpcpool.Pool.Get(Addr(ip, port))
	if err != nil {
		return "", err
	}
	req := &pb.TaskRequest{Command: strings.ToValidUTF8(taskReq.Command, "�"), Timeout: taskReq.Timeout, Id: taskReq.Id}
	if req.Timeout <= 0 || req.Timeout > 86400 {
		req.Timeout = 86400
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(req.Timeout)*time.Second)
	defer cancel()

	taskUniqueKey := generateTaskUniqueKey(ip, port, req.Id)
	taskMap.Store(taskUniqueKey, cancel)
	defer taskMap.Delete(taskUniqueKey)

	var buf strings.Builder
	var execErr error
	// 传输层错误(超时、手动停止、连接断开)优先于命令自身的错误; 已收到的输出始终保留
	finish := func(err error) (string, error) {
		if err != nil {
			_, err = parseGRPCError(err)
			return buf.String(), err
		}
		return buf.String(), execErr
	}

	stream, err := c.RunStream(ctx, req)
	if err != nil {
		return finish(err)
	}
	for {
		msg, err := stream.Recv()
		if err == io.EOF {
			return finish(nil)
		}
		if err != nil {
			return finish(err)
		}
		if msg.Output != "" {
			if remain := utils.MaxOutputBytes - buf.Len(); remain > 0 {
				buf.WriteString(utils.TruncateOutputTo(msg.Output, remain))
			}
			if onOutput != nil {
				onOutput(msg.Output)
			}
		}
		if msg.Error != "" {
			execErr = errors.New(msg.Error)
		}
		if msg.Done {
			return finish(nil)
		}
	}
}
