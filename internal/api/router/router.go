package router

import (
	"github.com/gin-gonic/gin"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/api/handlers"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/api/middleware"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/services"
)

type Dependencies struct {
	Player           *services.PlayerService
	VTC              *services.VTCService
	Query            *services.QueryService
	Events           *services.EventService
	Translation      *services.TranslationService
	News             *services.NewsService
	Health           *handlers.HealthHandler
	Stats            *handlers.StatsHandler
	StatsMiddleware  gin.HandlerFunc
	APIKey           string
	RateLimitEnabled bool
	RateLimitRPM     int
	RateLimitBurst   int
}

func New(deps Dependencies) *gin.Engine {
	router := gin.New()
	router.Use(middleware.RequestID(), middleware.Logger(), middleware.Recovery(), middleware.CORS())
	if deps.StatsMiddleware != nil {
		router.Use(deps.StatsMiddleware)
	}
	router.GET("/health", deps.Health.Health)
	router.GET("/ready", deps.Health.Ready)
	router.StaticFile("/docs", "docs/index.html")
	router.StaticFile("/docs/openapi.yaml", "docs/openapi.yaml")
	router.GET("/", deps.Stats.Page)
	router.GET("/stats/summary", deps.Stats.Summary)
	router.GET("/stats/trend", deps.Stats.Trend)
	router.GET("/stats/recent", deps.Stats.Recent)

	player := handlers.NewPlayerHandler(deps.Player)
	vtc := handlers.NewVTCHandler(deps.VTC)
	query := handlers.NewQueryHandler(deps.Query)
	events := handlers.NewEventHandler(deps.Events)
	mapHandler := handlers.NewMapHandler(deps.Query)
	translation := handlers.NewTranslationHandler(deps.Translation)
	news := handlers.NewNewsHandler(deps.News)
	v1 := router.Group("/api/v1")
	v1.Use(middleware.RateLimit(deps.RateLimitEnabled, deps.RateLimitRPM, deps.RateLimitBurst), middleware.Auth(deps.APIKey))
	{
		v1.GET("/player/info", player.Info)
		v1.GET("/player/banList", player.Bans)
		v1.GET("/player/mileage", player.Mileage)
		v1.GET("/statistics/mileageRankingList", player.Rankings)
		v1.GET("/server/list", query.Servers)
		v1.GET("/server/info", query.Server)
		v1.GET("/server/time", query.ServerTime)
		v1.GET("/traffic", query.Traffic)
		v1.GET("/vtc/list", vtc.Index)
		v1.GET("/vtc/info", vtc.Info)
		v1.GET("/vtc/memberAll", vtc.Members)
		v1.GET("/events", events.Events)
		v1.GET("/events/user/:id", events.UserEvents)
		v1.GET("/events/:id", events.Info)
		v1.GET("/events/:id/slots", events.Slots)
		v1.GET("/map/playerList", mapHandler.Players)
		v1.GET("/map/online", mapHandler.Online)
		v1.GET("/map/marker", mapHandler.Markers)
		v1.GET("/map/playerHistory", mapHandler.History)
		v1.GET("/dlc/list", query.DLC)
		v1.GET("/other/tmpVersion", query.Version)
		v1.GET("/other/translation", translation.Translate)
		v1.GET("/news/list", news.List)
	}
	return router
}
