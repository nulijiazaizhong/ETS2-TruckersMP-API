package router

import (
	"net/http"

	"github.com/Srlily/TMP-API/go/internal/api/handlers"
	"github.com/Srlily/TMP-API/go/internal/api/middleware"
	"github.com/Srlily/TMP-API/go/internal/services"
	"github.com/gin-gonic/gin"
)

type Dependencies struct {
	Player           *services.PlayerService
	VTC              *services.VTCService
	Query            *services.QueryService
	Translation      *services.TranslationService
	Health           *handlers.HealthHandler
	APIKey           string
	RateLimitEnabled bool
	RateLimitRPM     int
	RateLimitBurst   int
}

func New(deps Dependencies) *gin.Engine {
	router := gin.New()
	router.Use(middleware.RequestID(), middleware.Logger(), middleware.Recovery(), middleware.CORS())
	router.GET("/health", deps.Health.Health)
	router.GET("/ready", deps.Health.Ready)
	router.StaticFile("/docs/openapi.yaml", "docs/openapi.yaml")
	router.GET("/docs", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(`<!doctype html><html><head><title>TMP API Docs</title></head><body><redoc spec-url="/docs/openapi.yaml"></redoc><script src="https://cdn.redoc.ly/redoc/latest/bundles/redoc.standalone.js"></script></body></html>`))
	})

	player := handlers.NewPlayerHandler(deps.Player)
	vtc := handlers.NewVTCHandler(deps.VTC)
	query := handlers.NewQueryHandler(deps.Query)
	mapHandler := handlers.NewMapHandler(deps.Query)
	translation := handlers.NewTranslationHandler(deps.Translation)
	v1 := router.Group("/api/v1")
	v1.Use(middleware.RateLimit(deps.RateLimitEnabled, deps.RateLimitRPM, deps.RateLimitBurst), middleware.Auth(deps.APIKey))
	{
		v1.GET("/player/info", player.Info)
		v1.GET("/player/mileage", player.Mileage)
		v1.GET("/statistics/mileageRankingList", player.Rankings)
		v1.GET("/server/list", query.Servers)
		v1.GET("/server/info", query.Server)
		v1.GET("/vtc/info", vtc.Info)
		v1.GET("/vtc/memberAll", vtc.Members)
		v1.GET("/map/playerList", mapHandler.Players)
		v1.GET("/map/marker", mapHandler.Markers)
		v1.GET("/map/playerHistory", mapHandler.History)
		v1.GET("/dlc/list", query.DLC)
		v1.GET("/other/tmpVersion", query.Version)
		v1.GET("/other/translation", translation.Translate)
	}
	return router
}
