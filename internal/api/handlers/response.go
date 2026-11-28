package handlers

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/services"
	"github.com/gin-gonic/gin"
)

type Response struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data any    `json:"data"`
}

func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Response{Code: 200, Msg: "操作成功", Data: data})
}
func CreatedError(c *gin.Context, status, code int, message string) {
	c.AbortWithStatusJSON(status, Response{Code: code, Msg: message, Data: nil})
}
func Fail(c *gin.Context, err error) {
	serviceErr := services.AsError(err)
	slog.ErrorContext(c.Request.Context(), "request failed", "error", err, "request_id", c.GetString("requestID"))
	c.JSON(serviceErr.Status, Response{Code: serviceErr.Code, Msg: serviceErr.Message, Data: nil})
}

func pathID(c *gin.Context, name string) (int, bool) {
	value, err := strconv.Atoi(c.Param(name))
	if err != nil || value < 1 {
		CreatedError(c, http.StatusBadRequest, 400, name+" 必须是大于 0 的整数")
		return 0, false
	}
	return value, true
}

func requiredInt(c *gin.Context, name string) (int, bool) {
	value, ok := optionalInt(c, name)
	if !ok {
		return 0, false
	}
	if value == nil || *value < 1 {
		CreatedError(c, http.StatusBadRequest, 400, name+" 必须是大于 0 的整数")
		return 0, false
	}
	return *value, true
}

func optionalInt(c *gin.Context, name string) (*int, bool) {
	raw := c.Query(name)
	if raw == "" {
		return nil, true
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		CreatedError(c, http.StatusBadRequest, 400, name+" 必须是整数")
		return nil, false
	}
	return &value, true
}

func optionalFloat(c *gin.Context, name string) (*float64, bool) {
	raw := c.Query(name)
	if raw == "" {
		return nil, true
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		CreatedError(c, http.StatusBadRequest, 400, name+" 必须是数字")
		return nil, false
	}
	return &value, true
}

func idList(raw string) ([]int, bool) {
	if strings.TrimSpace(raw) == "" {
		return []int{}, true
	}
	parts := strings.Split(raw, ",")
	if len(parts) > 1000 {
		return nil, false
	}
	result := make([]int, 0, len(parts))
	seen := make(map[int]struct{}, len(parts))
	for _, part := range parts {
		id, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || id < 1 {
			return nil, false
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result, true
}

func parseTime(raw string) (time.Time, error) {
	if value, err := time.Parse(time.RFC3339, raw); err == nil {
		return value, nil
	}
	return time.ParseInLocation("2006-01-02 15:04:05", raw, time.Local)
}
