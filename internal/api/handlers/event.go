package handlers

import (
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/services"
	"github.com/gin-gonic/gin"
)

type EventHandler struct{ service *services.EventService }

func NewEventHandler(service *services.EventService) *EventHandler {
	return &EventHandler{service: service}
}

func (h *EventHandler) Events(c *gin.Context) {
	items, err := h.service.Events(c.Request.Context())
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, items)
}

func (h *EventHandler) Info(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	item, err := h.service.Event(c.Request.Context(), id)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, item)
}

func (h *EventHandler) Slots(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	items, err := h.service.Slots(c.Request.Context(), id)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, items)
}

func (h *EventHandler) UserEvents(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	items, err := h.service.UserEvents(c.Request.Context(), id)
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, items)
}
