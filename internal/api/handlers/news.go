package handlers

import (
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/services"
)

type NewsHandler struct{ service *services.NewsService }

func NewNewsHandler(service *services.NewsService) *NewsHandler {
	return &NewsHandler{service: service}
}

func (h *NewsHandler) List(c *gin.Context) {
	source := strings.ToLower(strings.TrimSpace(c.Query("source")))
	if source != "" && !slices.Contains(h.service.Sources(), source) {
		CreatedError(c, http.StatusBadRequest, 400, "source 仅支持 scs、truckersmp")
		return
	}
	limit := 100
	if c.Query("limit") != "" {
		value, ok := optionalInt(c, "limit")
		if !ok {
			return
		}
		if value == nil || *value < 1 || *value > 100 {
			CreatedError(c, http.StatusBadRequest, 400, "limit 必须在 1..100")
			return
		}
		limit = *value
	}
	items, err := h.service.List(c.Request.Context(), source, limit)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, items)
}
