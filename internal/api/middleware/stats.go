package middleware

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/repositories"
)

const (
	statsQueueSize = 4096
	statsFlush     = time.Minute
)

// StatsCollector 将请求统计聚合后异步写入数据库，写库失败不影响请求本身。
type StatsCollector struct {
	repo    *repositories.Repository
	pending chan repositories.StatRecord
	recent  chan repositories.RecentRequest
	stop    chan struct{}
	once    sync.Once
}

func NewStatsCollector(repo *repositories.Repository) *StatsCollector {
	collector := &StatsCollector{
		repo:    repo,
		pending: make(chan repositories.StatRecord, statsQueueSize),
		recent:  make(chan repositories.RecentRequest, 256),
		stop:    make(chan struct{}),
	}
	go collector.loop()
	return collector
}

// Record 由中间件在请求完成后调用；队列满时直接丢弃，保证不阻塞请求。
func (c *StatsCollector) Record(record repositories.StatRecord, recent repositories.RecentRequest) {
	select {
	case c.pending <- record:
	default:
		slog.Warn("stats queue full, dropping record", "path", record.Path)
	}
	select {
	case c.recent <- recent:
	default:
	}
}

// Stop 停止后台写入协程，并把队列中剩余记录尽力刷入数据库。
func (c *StatsCollector) Stop() {
	c.once.Do(func() { close(c.stop) })
}

func (c *StatsCollector) loop() {
	ticker := time.NewTicker(statsFlush)
	defer ticker.Stop()
	batch := make([]repositories.StatRecord, 0, 256)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := c.repo.UpsertRequestStats(ctx, batch); err != nil {
			slog.Error("persist request stats failed", "error", err, "records", len(batch))
		}
		cancel()
		batch = batch[:0]
	}
	flushRecent := func() {
		for {
			select {
			case item := <-c.recent:
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				if err := c.repo.InsertRecentRequest(ctx, item); err != nil {
					slog.Error("persist recent request failed", "error", err)
				}
				cancel()
			default:
				return
			}
		}
	}
	drain := func() {
		for {
			select {
			case record := <-c.pending:
				if len(batch) == 256 {
					flush()
				}
				batch = append(batch, record)
			default:
				return
			}
		}
	}
	for {
		select {
		case record := <-c.pending:
			if len(batch) == 256 {
				flush()
			}
			batch = append(batch, record)
			drain()
			flushRecent()
		case <-ticker.C:
			drain()
			flush()
			flushRecent()
		case <-c.stop:
			drain()
			flush()
			flushRecent()
			return
		}
	}
}

// Stats 返回记录中间件：只统计 /api/v1 业务接口，按 小时+路径+状态类别 聚合。
func Stats(collector *StatsCollector) gin.HandlerFunc {
	return func(c *gin.Context) {
		started := time.Now()
		c.Next()
		path := c.Request.URL.Path
		if !strings.HasPrefix(path, "/api/v1") {
			return
		}
		collector.Record(
			repositories.StatRecord{
				Hour:        started.Truncate(time.Hour),
				Path:        path,
				StatusClass: c.Writer.Status() / 100,
				Requests:    1,
				TotalMS:     time.Since(started).Milliseconds(),
			},
			repositories.RecentRequest{
				RequestTime: started,
				Method:      c.Request.Method,
				Path:        path,
				Status:      c.Writer.Status(),
				DurationMS:  int(time.Since(started).Milliseconds()),
				ClientIP:    c.ClientIP(),
				RequestID:   c.GetString("requestID"),
			},
		)
	}
}
