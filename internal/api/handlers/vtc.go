package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/services"
)

type VTCHandler struct{ service *services.VTCService }

func NewVTCHandler(service *services.VTCService) *VTCHandler { return &VTCHandler{service: service} }

func (h *VTCHandler) Index(c *gin.Context) {
	items, err := h.service.Index(c.Request.Context())
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, items)
}

func (h *VTCHandler) Info(c *gin.Context) {
	id, ok := requiredInt(c, "vtcId")
	if !ok {
		return
	}
	var query models.VTCQuery
	if raw := c.Query("include"); raw != "" {
		for part := range strings.SplitSeq(raw, ",") {
			switch strings.TrimSpace(part) {
			case "all":
				query.News, query.Roles, query.Members = true, true, true
				query.Events, query.Attending, query.Partners = true, true, true
			case "news":
				query.News = true
			case "roles":
				query.Roles = true
			case "members":
				query.Members = true
			case "events":
				query.Events = true
			case "attending":
				query.Attending = true
			case "partners":
				query.Partners = true
			default:
				CreatedError(c, http.StatusBadRequest, 400, "include 仅支持 all、news、roles、members、events、attending、partners，多个值用逗号分隔")
				return
			}
		}
	}
	for name, dest := range map[string]*int{"newsId": &query.NewsID, "roleId": &query.RoleID, "memberId": &query.MemberID, "eventId": &query.EventID} {
		if _, present := c.GetQuery(name); present {
			*dest, ok = requiredInt(c, name)
			if !ok {
				return
			}
		}
	}
	item, err := h.service.Details(c.Request.Context(), id, query)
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
	item, err := h.service.Details(c.Request.Context(), id, models.VTCQuery{Members: true})
	if err != nil {
		Fail(c, err)
		return
	}
	OK(c, item.Members)
}
