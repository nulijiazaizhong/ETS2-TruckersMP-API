package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/services"
)

type QueryHandler struct{ service *services.QueryService }

func NewQueryHandler(service *services.QueryService) *QueryHandler {
	return &QueryHandler{service: service}
}

func (h *QueryHandler) Servers(c *gin.Context) {
	var online *bool
	if raw := c.Query("isOnline"); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			CreatedError(c, http.StatusBadRequest, 400, "isOnline 必须是布尔值")
			return
		}
		online = &value
	}
	items, err := h.service.Servers(c.Request.Context(), online)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, items)
}

func (h *QueryHandler) Server(c *gin.Context) {
	id, ok := requiredInt(c, "serverId")
	if !ok {
		return
	}
	item, err := h.service.Server(c.Request.Context(), id)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, item)
}

func (h *QueryHandler) ServerTime(c *gin.Context) {
	item, err := h.service.ServerTime(c.Request.Context())
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, item)
}

func (h *QueryHandler) Traffic(c *gin.Context) {
	game := c.Query("game")
	if game != "ets2" && game != "ats" {
		CreatedError(c, http.StatusBadRequest, 400, "game 仅支持 ets2 或 ats")
		return
	}
	server := strings.TrimSpace(c.Query("server"))
	if server == "" {
		CreatedError(c, http.StatusBadRequest, 400, "server 不能为空")
		return
	}
	item, err := h.service.Traffic(c.Request.Context(), game, server)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, item)
}

func (h *QueryHandler) DLC(c *gin.Context) {
	dlcType, ok := optionalInt(c, "type")
	if !ok {
		return
	}
	if dlcType != nil && (*dlcType < 0 || *dlcType > 6) {
		CreatedError(c, http.StatusBadRequest, 400, "type 必须在 0 到 6 之间")
		return
	}
	items, err := h.service.DLCList(c.Request.Context(), dlcType)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, items)
}

func (h *QueryHandler) Version(c *gin.Context) {
	item, err := h.service.Version(c.Request.Context())
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, item)
}
