package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/cache"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/repositories"
	"github.com/gin-gonic/gin"
)

type HealthHandler struct {
	repo  *repositories.Repository
	cache *cache.Cache
}

func NewHealthHandler(repo *repositories.Repository, cacheStore *cache.Cache) *HealthHandler {
	return &HealthHandler{repo: repo, cache: cacheStore}
}
func (h *HealthHandler) Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "UP"})
}
func (h *HealthHandler) Ready(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	checks := gin.H{"database": "UP", "redis": "UP"}
	if err := h.repo.Ping(ctx); err != nil {
		checks["database"] = "DOWN"
	}
	if err := h.cache.Ping(ctx); err != nil {
		checks["redis"] = "DOWN"
	}
	if checks["database"] == "DOWN" || checks["redis"] == "DOWN" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "DOWN", "checks": checks})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "UP", "checks": checks})
}
