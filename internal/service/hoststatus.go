package service

import (
	"sort"
	"sync"
	"time"

	"github.com/up9cloud/gocron2/internal/models"
	"github.com/up9cloud/gocron2/internal/modules/rpc/client"
	"github.com/up9cloud/gocron2/internal/modules/rpc/grpcpool"
)

const (
	// 单个节点的检测超时
	hostProbeTimeout = 2 * time.Second
	// 检测结果的缓存时间: 多个浏览器页面同时轮询时, 只会真正检测一次
	hostStatusTTL = 8 * time.Second
	// 同时检测的节点数上限
	hostProbeConcurrency = 32
)

// HostStatus 节点在线状态
type HostStatus struct {
	Id        int16  `json:"id"`
	Name      string `json:"name"`
	Alias     string `json:"alias"`
	Port      int    `json:"port"`
	Online    bool   `json:"online"`
	Error     string `json:"error"`
	LatencyMs int64  `json:"latency_ms"`
}

var hostStatusCache struct {
	mu   sync.Mutex
	at   time.Time
	list []HostStatus
}

// CheckHosts 检测所有节点是否在线(并发检测, 结果缓存 hostStatusTTL)。force 为 true 时忽略缓存。
func CheckHosts(force bool) ([]HostStatus, error) {
	c := &hostStatusCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if !force && c.list != nil && time.Since(c.at) < hostStatusTTL {
		return c.list, nil
	}

	hosts, err := new(models.Host).List(models.CommonMap{})
	if err != nil {
		return nil, err
	}
	list := make([]HostStatus, len(hosts))
	sem := make(chan struct{}, hostProbeConcurrency)
	var wg sync.WaitGroup
	for i, h := range hosts {
		list[i] = HostStatus{Id: h.Id, Name: h.Name, Alias: h.Alias, Port: h.Port}
		wg.Add(1)
		go func(i int, h models.Host) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			start := time.Now()
			if err := grpcpool.Pool.Probe(client.Addr(h.Name, h.Port), hostProbeTimeout); err != nil {
				list[i].Error = err.Error()
				return
			}
			list[i].Online = true
			list[i].LatencyMs = time.Since(start).Milliseconds()
		}(i, h)
	}
	wg.Wait()
	sort.Slice(list, func(a, b int) bool { return list[a].Id < list[b].Id })
	c.list, c.at = list, time.Now()

	return list, nil
}

// InvalidateHostStatus 丢弃节点状态缓存。增删改节点后调用, 让页面顶部的指示灯马上反映变化。
func InvalidateHostStatus() {
	hostStatusCache.mu.Lock()
	hostStatusCache.list = nil
	hostStatusCache.mu.Unlock()
}
