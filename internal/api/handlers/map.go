package handlers

import (
	"net/http"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/services"
	"github.com/gin-gonic/gin"
)

type MapHandler struct{ service *services.QueryService }

func NewMapHandler(service *services.QueryService) *MapHandler { return &MapHandler{service: service} }

func (h *MapHandler) Online(c *gin.Context) {
	playerID, ok := requiredInt(c, "playerID")
	if !ok {
		return
	}
	item, err := h.service.OnlinePlayerStatus(c.Request.Context(), playerID)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, item)
}

func (h *MapHandler) Players(c *gin.Context) {
	var filter models.MapPlayerFilter
	var ok bool
	if filter.ServerID, ok = optionalInt(c, "serverId"); !ok {
		return
	}
	if filter.TmpID, ok = optionalInt(c, "tmpId"); !ok {
		return
	}
	if filter.AAxisX, ok = optionalInt(c, "aAxisX"); !ok {
		return
	}
	if filter.AAxisY, ok = optionalInt(c, "aAxisY"); !ok {
		return
	}
	if filter.BAxisX, ok = optionalInt(c, "bAxisX"); !ok {
		return
	}
	if filter.BAxisY, ok = optionalInt(c, "bAxisY"); !ok {
		return
	}
	filter.TmpName = c.Query("tmpName")
	filter.TmpIDs, ok = idList(c.Query("tmpIdList"))
	if !ok {
		CreatedError(c, http.StatusBadRequest, 400, "tmpIdList 格式无效或超过 1000 项")
		return
	}
	items, err := h.service.OnlinePlayers(c.Request.Context(), filter)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, items)
}

func (h *MapHandler) Markers(c *gin.Context) {
	mapType, ok := requiredInt(c, "mapType")
	if !ok {
		return
	}
	if mapType < 1 || mapType > 2 {
		CreatedError(c, http.StatusBadRequest, 400, "mapType 仅支持 1 或 2")
		return
	}
	filter := models.MapMarkerFilter{MapType: mapType, Name: c.Query("name")}
	if filter.Type, ok = optionalInt(c, "type"); !ok {
		return
	}
	if filter.Type != nil && ((*filter.Type < 1 || *filter.Type > 15) && *filter.Type != 99) {
		CreatedError(c, http.StatusBadRequest, 400, "标点 type 无效")
		return
	}
	if filter.ParentID, ok = optionalInt64(c, "parentId"); !ok {
		return
	}
	if filter.AAxisX, ok = optionalFloat(c, "aAxisX"); !ok {
		return
	}
	if filter.AAxisY, ok = optionalFloat(c, "aAxisY"); !ok {
		return
	}
	if filter.BAxisX, ok = optionalFloat(c, "bAxisX"); !ok {
		return
	}
	if filter.BAxisY, ok = optionalFloat(c, "bAxisY"); !ok {
		return
	}
	items, err := h.service.MapMarkers(c.Request.Context(), filter)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, items)
}

func (h *MapHandler) History(c *gin.Context) {
	tmpID, ok := requiredInt(c, "tmpId")
	if !ok {
		return
	}
	serverID, ok := requiredInt(c, "serverId")
	if !ok {
		return
	}
	start, err := parseTime(c.Query("startTime"))
	if err != nil {
		CreatedError(c, http.StatusBadRequest, 400, "startTime 格式应为 yyyy-MM-dd HH:mm:ss 或 RFC3339")
		return
	}
	end, err := parseTime(c.Query("endTime"))
	if err != nil {
		CreatedError(c, http.StatusBadRequest, 400, "endTime 格式应为 yyyy-MM-dd HH:mm:ss 或 RFC3339")
		return
	}
	if end.Before(start) {
		CreatedError(c, http.StatusBadRequest, 400, "endTime 不能早于 startTime")
		return
	}
	items, err := h.service.PlayerHistory(c.Request.Context(), tmpID, serverID, start, end)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, items)
}
