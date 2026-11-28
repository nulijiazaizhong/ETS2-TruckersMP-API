package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/services"
	"github.com/gin-gonic/gin"
)

func optionalInt64(c *gin.Context, name string) (*int64, bool) {
	raw := c.Query(name)
	if raw == "" {
		return nil, true
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		CreatedError(c, http.StatusBadRequest, 400, name+" 必须是整数")
		return nil, false
	}
	return &value, true
}

type TranslationHandler struct{ service *services.TranslationService }

func NewTranslationHandler(service *services.TranslationService) *TranslationHandler {
	return &TranslationHandler{service: service}
}
func (h *TranslationHandler) Translate(c *gin.Context) {
	text := strings.TrimSpace(c.Query("text"))
	if text == "" {
		CreatedError(c, http.StatusBadRequest, 400, "text 不能为空")
		return
	}
	if len(text) > 5000 {
		CreatedError(c, http.StatusBadRequest, 400, "text 不能超过 5000 字节")
		return
	}
	translated, err := h.service.Translate(c.Request.Context(), text)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, translated)
}
