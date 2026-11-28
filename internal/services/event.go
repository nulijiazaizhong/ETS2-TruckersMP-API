package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/cache"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/truckersmp"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	"golang.org/x/sync/singleflight"
)

type EventService struct {
	cache *cache.Cache
	tmp   *truckersmp.Client
	ttl   time.Duration
	group singleflight.Group
}

func NewEventService(cacheStore *cache.Cache, tmp *truckersmp.Client, ttl time.Duration) *EventService {
	return &EventService{cache: cacheStore, tmp: tmp, ttl: ttl}
}

func (s *EventService) Events(ctx context.Context) (models.EventCollection, error) {
	return cachedEvent(ctx, s, "events", func() (models.EventCollection, error) {
		source, err := s.tmp.Events(ctx)
		if err != nil {
			return models.EventCollection{}, eventError("查询活动列表失败", err)
		}
		return models.EventCollection{Featured: convertEvents(source.Featured), Today: convertEvents(source.Today), Now: convertEvents(source.Now), Upcoming: convertEvents(source.Upcoming)}, nil
	})
}

func (s *EventService) Event(ctx context.Context, id int) (models.Event, error) {
	return cachedEvent(ctx, s, fmt.Sprintf("event:%d", id), func() (models.Event, error) {
		source, err := s.tmp.Event(ctx, id)
		if err != nil {
			return models.Event{}, eventError("查询活动详情失败", err)
		}
		return convertEvent(source), nil
	})
}

func (s *EventService) Slots(ctx context.Context, id int) ([]models.EventSlot, error) {
	return cachedEvent(ctx, s, fmt.Sprintf("event:%d:slots", id), func() ([]models.EventSlot, error) {
		source, err := s.tmp.EventSlots(ctx, id)
		if err != nil {
			return nil, eventError("查询活动车位失败", err)
		}
		result := make([]models.EventSlot, 0, len(source))
		for _, slot := range source {
			item := models.EventSlot{Number: slot.Number, Name: slot.Name, ImageURL: slot.ImageURL, TotalSpaces: slot.TotalSpaces, Available: slot.Available, Eligibility: slot.Eligibility, Requesters: make([]models.EventSlotRequester, 0, len(slot.Requesters))}
			for _, requester := range slot.Requesters {
				item.Requesters = append(item.Requesters, models.EventSlotRequester{ID: requester.ID, Name: requester.Name, LogoURL: requester.LogoURL, ExpectedAttendees: requester.ExpectedAttendees})
			}
			result = append(result, item)
		}
		return result, nil
	})
}

func (s *EventService) UserEvents(ctx context.Context, id int) ([]models.Event, error) {
	return cachedEvent(ctx, s, fmt.Sprintf("events:user:%d", id), func() ([]models.Event, error) {
		source, err := s.tmp.UserEvents(ctx, id)
		if err != nil {
			return nil, eventError("查询用户活动失败", err)
		}
		return convertEvents(source), nil
	})
}

func cachedEvent[T any](ctx context.Context, s *EventService, key string, fetch func() (T, error)) (T, error) {
	var cached T
	if hit, err := s.cache.GetJSON(ctx, key, &cached); err == nil && hit {
		return cached, nil
	}
	value, err, _ := s.group.Do(key, func() (any, error) {
		if hit, err := s.cache.GetJSON(ctx, key, &cached); err == nil && hit {
			return cached, nil
		}
		result, err := fetch()
		if err != nil {
			return nil, err
		}
		if err := s.cache.SetJSON(ctx, key, result, s.ttl); err != nil {
			slog.WarnContext(ctx, "cache events failed", "error", err)
		}
		return result, nil
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return value.(T), nil
}

func eventError(message string, err error) error {
	if errors.Is(err, truckersmp.ErrEventNotFound) {
		return NewError(http.StatusNotFound, 404, "活动不存在", err)
	}
	return NewError(http.StatusBadGateway, 500, message, err)
}

func convertEvents(source []truckersmp.Event) []models.Event {
	result := make([]models.Event, 0, len(source))
	for _, item := range source {
		result = append(result, convertEvent(item))
	}
	return result
}

func convertEvent(source truckersmp.Event) models.Event {
	item := models.Event{ID: source.ID, Name: source.Name, Slug: source.Slug, Game: source.Game, Language: source.Language,
		MeetupAt: timestamp(source.MeetupAt), StartAt: timestamp(source.StartAt), Banner: source.Banner, Map: source.Map,
		Description: source.Description, Rule: source.Rule, VoiceLink: source.VoiceLink, ExternalLink: source.ExternalLink,
		Featured: source.Featured, DLCs: source.DLCs, URL: source.URL, CreatedAt: timestamp(source.CreatedAt), UpdatedAt: timestamp(source.UpdatedAt)}
	item.EventType = models.EventType{Key: source.EventType.Key, Name: source.EventType.Name}
	item.Server = models.EventServer{ID: source.Server.ID, Name: source.Server.Name}
	item.Departure = models.EventLocation{Location: source.Departure.Location, City: source.Departure.City}
	item.Arrive = models.EventLocation{Location: source.Arrive.Location, City: source.Arrive.City}
	item.VTC = models.EventVTC{ID: source.VTC.ID, Name: source.VTC.Name}
	item.User = models.EventCreator{ID: source.User.ID, Username: source.User.Username}
	item.Attendances = models.EventAttendances{Confirmed: source.Attendances.Confirmed, Unsure: source.Attendances.Unsure, VTCs: source.Attendances.VTCs}
	for _, user := range source.Attendances.ConfirmedUsers {
		item.Attendances.ConfirmedUsers = append(item.Attendances.ConfirmedUsers, models.EventAttendanceUser{ID: user.ID, Username: user.Username, Following: user.Following, CreatedAt: timestamp(user.CreatedAt), UpdatedAt: timestamp(user.UpdatedAt)})
	}
	for _, vtc := range source.Attendances.ConfirmedVTCs {
		item.Attendances.ConfirmedVTCs = append(item.Attendances.ConfirmedVTCs, models.EventAttendanceVTC{ID: vtc.ID, Name: vtc.Name, Following: vtc.Following, CreatedAt: timestamp(vtc.CreatedAt), UpdatedAt: timestamp(vtc.UpdatedAt)})
	}
	for _, user := range source.Attendances.UnsureUsers {
		item.Attendances.UnsureUsers = append(item.Attendances.UnsureUsers, models.EventAttendanceUser{ID: user.ID, Username: user.Username, Following: user.Following, CreatedAt: timestamp(user.CreatedAt), UpdatedAt: timestamp(user.UpdatedAt)})
	}
	return item
}
