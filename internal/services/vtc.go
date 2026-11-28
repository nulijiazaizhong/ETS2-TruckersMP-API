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
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/repositories"
	"golang.org/x/sync/singleflight"
)

type VTCService struct {
	repo      *repositories.Repository
	cache     *cache.Cache
	tmp       *truckersmp.Client
	ttl       time.Duration
	memberTTL time.Duration
	group     singleflight.Group
}

func NewVTCService(repo *repositories.Repository, cacheStore *cache.Cache, tmp *truckersmp.Client, ttl, memberTTL time.Duration) *VTCService {
	return &VTCService{repo: repo, cache: cacheStore, tmp: tmp, ttl: ttl, memberTTL: memberTTL}
}

func (s *VTCService) Info(ctx context.Context, id int) (*models.VTC, error) {
	key := fmt.Sprintf("vtc:%d", id)
	var cached models.VTC
	if hit, err := s.cache.GetJSON(ctx, key, &cached); err == nil && hit {
		return &cached, nil
	}
	value, err, _ := s.group.Do(key, func() (any, error) {
		if hit, err := s.cache.GetJSON(ctx, key, &cached); err == nil && hit {
			return &cached, nil
		}
		item, err := s.repo.VTC(ctx, id)
		if err != nil {
			return nil, err
		}
		if item == nil || time.Since(item.UpdateTime) >= 24*time.Hour {
			fresh, syncErr := s.sync(ctx, id)
			if syncErr != nil {
				if item == nil {
					return nil, syncErr
				}
				slog.WarnContext(ctx, "using stale VTC after upstream failure", "vtc_id", id, "error", syncErr)
			} else {
				item = fresh
			}
		}
		if err := s.cache.SetJSON(ctx, key, item, s.ttl); err != nil {
			slog.WarnContext(ctx, "cache VTC failed", "error", err)
		}
		return item, nil
	})
	if err != nil {
		return nil, err
	}
	return value.(*models.VTC), nil
}

func (s *VTCService) sync(ctx context.Context, id int) (*models.VTC, error) {
	source, err := s.tmp.VTC(ctx, id)
	if errors.Is(err, truckersmp.ErrVTCNotFound) {
		return nil, NewError(http.StatusOK, 10002, "VTC 不存在", err)
	}
	if err != nil {
		return nil, NewError(http.StatusOK, 500, "查询 VTC 信息失败", err)
	}
	level := 1
	if source.Verified {
		level = 3
	} else if source.Validated {
		level = 2
	}
	item := &models.VTC{VTCID: id, Name: source.Name, Level: level, OwnerTmpID: source.OwnerID, LogoURL: source.Logo,
		CoverURL: source.Cover, MemberCount: source.MembersCount, UpdateTime: time.Now()}
	if source.Created != nil {
		item.CreateTime = source.Created.Time
	}
	if err := s.repo.SaveVTC(ctx, item); err != nil {
		return nil, err
	}
	return item, nil
}

func (s *VTCService) Members(ctx context.Context, id int) ([]models.VTCMember, error) {
	key := fmt.Sprintf("vtc:%d:members", id)
	var cached []models.VTCMember
	if hit, err := s.cache.GetJSON(ctx, key, &cached); err == nil && hit {
		return cached, nil
	}
	value, err, _ := s.group.Do(key, func() (any, error) {
		if hit, err := s.cache.GetJSON(ctx, key, &cached); err == nil && hit {
			return cached, nil
		}
		vtc, err := s.Info(ctx, id)
		if err != nil {
			return nil, err
		}
		source, err := s.tmp.VTCMembers(ctx, id)
		if err != nil {
			return nil, NewError(http.StatusOK, 500, "查询 VTC 成员失败", err)
		}
		result := make([]models.VTCMember, 0, len(source.Members))
		for _, member := range source.Members {
			result = append(result, models.VTCMember{TmpID: member.UserID, MemberID: member.MemberID, Name: member.Username,
				Role: member.Role, IsOwner: member.IsOwner || member.UserID == vtc.OwnerTmpID, JoinDate: timestamp(member.JoinDate)})
		}
		if err := s.cache.SetJSON(ctx, key, result, s.memberTTL); err != nil {
			slog.WarnContext(ctx, "cache VTC members failed", "error", err)
		}
		return result, nil
	})
	if err != nil {
		return nil, err
	}
	return value.([]models.VTCMember), nil
}
