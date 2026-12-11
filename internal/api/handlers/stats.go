package handlers

import (
	"context"
	"crypto/subtle"
	"embed"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/repositories"
)

//go:embed stats.html
var statsFiles embed.FS

type StatsReader interface {
	StatEndpointCounts(ctx context.Context, since time.Time) ([]repositories.StatEndpointCount, error)
	StatStatusCounts(ctx context.Context, since time.Time) (map[int]int64, error)
	StatHourlyTrend(ctx context.Context, since time.Time) ([]repositories.StatHourlyPoint, error)
	RecentRequests(ctx context.Context, limit int) ([]repositories.RecentRequest, error)
}

type StatsHandler struct {
	repo   StatsReader
	apiKey string
}

func NewStatsHandler(repo StatsReader, apiKey string) *StatsHandler {
	return &StatsHandler{repo: repo, apiKey: apiKey}
}

// Page 返回统计页面（根路径，公开访问）。
func (h *StatsHandler) Page(c *gin.Context) {
	data, err := statsFiles.ReadFile("stats.html")
	if err != nil {
		CreatedError(c, http.StatusInternalServerError, 500, "统计页面不可用")
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", data)
}

// sinceHours 解析 hours 查询参数（1-720，默认 24）。
func sinceHours(c *gin.Context) time.Time {
	hours := 24
	if raw := c.Query("hours"); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value >= 1 && value <= 720 {
			hours = value
		}
	}
	return time.Now().Add(-time.Duration(hours) * time.Hour)
}

// Summary 返回接口维度统计与状态码分布。
func (h *StatsHandler) Summary(c *gin.Context) {
	since := sinceHours(c)
	endpoints, err := h.repo.StatEndpointCounts(c.Request.Context(), since)
	if err != nil {
		Fail(c, err)
		return
	}
	counts, err := h.repo.StatStatusCounts(c.Request.Context(), since)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, gin.H{"endpoints": endpoints, "statusCounts": counts, "since": since})
}

// Trend 返回按小时聚合的请求趋势。
func (h *StatsHandler) Trend(c *gin.Context) {
	since := sinceHours(c)
	points, err := h.repo.StatHourlyTrend(c.Request.Context(), since)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, gin.H{"points": points, "since": since})
}

// Recent 返回最近请求明细。未提供有效 API Key 时隐藏客户端 IP（返回空字符串
// 并附 masked 标记），提供后返回完整信息。
func (h *StatsHandler) Recent(c *gin.Context) {
	limit := 50
	if raw := c.Query("limit"); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value >= 1 && value <= 200 {
			limit = value
		}
	}
	items, err := h.repo.RecentRequests(c.Request.Context(), limit)
	if err != nil {
		Fail(c, err)
		return
	}
	masked := !h.authorized(c)
	if masked {
		for i := range items {
			items[i].ClientIP = ""
		}
	}
	OK(c, gin.H{"masked": masked, "items": items})
}

// authorized 校验请求携带的 API Key 是否与服务端配置一致。
// 未配置 API Key 时视为公开，不做掩码。
func (h *StatsHandler) authorized(c *gin.Context) bool {
	if h.apiKey == "" {
		return true
	}
	provided := c.GetHeader("X-API-Key")
	if provided == "" {
		if authorization := c.GetHeader("Authorization"); strings.HasPrefix(authorization, "Bearer ") {
			provided = strings.TrimPrefix(authorization, "Bearer ")
		}
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(h.apiKey)) == 1
}
