package handlers

import (
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/services"
	"github.com/gin-gonic/gin"
)

type VTCHandler struct{ service *services.VTCService }

func NewVTCHandler(service *services.VTCService) *VTCHandler { return &VTCHandler{service: service} }

func (h *VTCHandler) Info(c *gin.Context) {
	id, ok := requiredInt(c, "vtcId")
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

func (h *VTCHandler) Members(c *gin.Context) {
	id, ok := requiredInt(c, "vtcId")
	if !ok {
		return
	}
	items, err := h.service.Members(c.Request.Context(), id)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, items)
}
