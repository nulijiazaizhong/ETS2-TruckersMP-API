package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/services"
)

type PlayerHandler struct{ service *services.PlayerService }

func NewPlayerHandler(service *services.PlayerService) *PlayerHandler {
	return &PlayerHandler{service: service}
}

func (h *PlayerHandler) Info(c *gin.Context) {
	steamID := strings.TrimSpace(c.Query("steamId"))
	if steamID != "" {
		if c.Query("tmpId") != "" {
			CreatedError(c, http.StatusBadRequest, 400, "tmpId 和 steamId 只能填写一个")
			return
		}
		if len(steamID) != 17 || steamID[0] != '7' || strings.Trim(steamID, "0123456789") != "" {
			CreatedError(c, http.StatusBadRequest, 400, "steamId 必须是有效的 SteamID64")
			return
		}
		item, err := h.service.InfoBySteamID(c.Request.Context(), steamID)
		if err != nil {
			Fail(c, err)
			return
		}
		OK(c, item)
		return
	}
	id, ok := requiredInt(c, "tmpId")
	if !ok {
		return
	}
	item, err := h.service.Info(c.Request.Context(), id)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, item)
}

func (h *PlayerHandler) Bans(c *gin.Context) {
	id, ok := requiredInt(c, "tmpId")
	if !ok {
		return
	}
	items, err := h.service.Bans(c.Request.Context(), id)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, items)
}

func (h *PlayerHandler) Mileage(c *gin.Context) {
	ids, valid := idList(c.Query("tmpIdList"))
	if !valid {
		CreatedError(c, http.StatusBadRequest, 400, "tmpIdList 格式无效或超过 1000 项")
		return
	}
	items, err := h.service.Mileages(c.Request.Context(), ids)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, items)
}

func (h *PlayerHandler) Rankings(c *gin.Context) {
	rankingType, ok := requiredInt(c, "rankingType")
	if !ok {
		return
	}
	if rankingType < 1 || rankingType > 2 {
		CreatedError(c, http.StatusBadRequest, 400, "rankingType 仅支持 1 或 2")
		return
	}
	count, ok := optionalInt(c, "rankingCount")
	if !ok {
		return
	}
	limit := 10
	if count != nil {
		limit = *count
	}
	if limit < 1 || limit > 100 {
		CreatedError(c, http.StatusBadRequest, 400, "rankingCount 必须在 1 到 100 之间")
		return
	}
	tmpID, ok := optionalInt(c, "tmpId")
	if !ok {
		return
	}
	if tmpID != nil && *tmpID < 1 {
		CreatedError(c, http.StatusBadRequest, 400, "tmpId 必须大于 0")
		return
	}
	id := 0
	if tmpID != nil {
		id = *tmpID
	}
	items, err := h.service.Rankings(c.Request.Context(), rankingType, limit, id)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, items)
}
