package middleware

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net/http"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/api/handlers"
	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader("X-Request-Id")
		if !requestIDPattern.MatchString(id) {
			id = newRequestID()
		}
		c.Set("requestID", id)
		c.Header("X-Request-Id", id)
		ctx := context.WithValue(c.Request.Context(), requestIDKey{}, id)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

type requestIDKey struct{}

func newRequestID() string {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format(time.RFC3339Nano)))
	}
	return hex.EncodeToString(value[:])
}

func Logger() gin.HandlerFunc {
	return func(c *gin.Context) {
		started := time.Now()
		c.Next()
		slog.InfoContext(c.Request.Context(), "http request", "request_id", c.GetString("requestID"), "method", c.Request.Method,
			"path", c.Request.URL.Path, "status", c.Writer.Status(), "duration_ms", time.Since(started).Milliseconds(),
			"client_ip", c.ClientIP())
	}
}

func Recovery() gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, recovered any) {
		slog.ErrorContext(c.Request.Context(), "panic recovered", "panic", recovered, "stack", string(debug.Stack()), "request_id", c.GetString("requestID"))
		handlers.CreatedError(c, http.StatusInternalServerError, 500, "服务内部错误")
	})
}

func Auth(apiKey string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if apiKey == "" {
			c.Next()
			return
		}
		provided := c.GetHeader("X-API-Key")
		authorization := c.GetHeader("Authorization")
		if provided == "" && strings.HasPrefix(authorization, "Bearer ") {
			provided = strings.TrimPrefix(authorization, "Bearer ")
		}
		if subtle.ConstantTimeCompare([]byte(provided), []byte(apiKey)) != 1 {
			handlers.CreatedError(c, http.StatusUnauthorized, 401, "未授权")
			return
		}
		c.Next()
	}
}

func CORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key, X-Request-Id")
		c.Header("Access-Control-Allow-Methods", "GET, OPTIONS")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

type IPRateLimiter struct {
	mu       sync.Mutex
	visitors map[string]*visitor
	rate     rate.Limit
	burst    int
}
type visitor struct {
	limiter *rate.Limiter
	seen    time.Time
}

func RateLimit(enabled bool, requestsPerMinute, burst int) gin.HandlerFunc {
	limiter := &IPRateLimiter{visitors: make(map[string]*visitor), rate: rate.Limit(float64(requestsPerMinute) / 60), burst: burst}
	return func(c *gin.Context) {
		if !enabled || requestsPerMinute <= 0 || burst <= 0 {
			c.Next()
			return
		}
		ip := c.ClientIP()
		limiter.mu.Lock()
		entry, ok := limiter.visitors[ip]
		if !ok {
			entry = &visitor{limiter: rate.NewLimiter(limiter.rate, burst)}
			limiter.visitors[ip] = entry
		}
		entry.seen = time.Now()
		if len(limiter.visitors) > 10000 {
			for key, value := range limiter.visitors {
				if time.Since(value.seen) > 10*time.Minute {
					delete(limiter.visitors, key)
				}
			}
		}
		allowed := entry.limiter.Allow()
		limiter.mu.Unlock()
		if !allowed {
			handlers.CreatedError(c, http.StatusTooManyRequests, 429, "请求过于频繁")
			return
		}
		c.Next()
	}
}
