package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/cache"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/truckersmp"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/repositories"
	"golang.org/x/sync/singleflight"
)

type Translator interface {
	Translate(context.Context, string) (string, error)
}

type PlayerService struct {
	repo       *repositories.Repository
	cache      *cache.Cache
	tmp        *truckersmp.Client
	translator Translator
	ttl        time.Duration
	group      singleflight.Group
}

func NewPlayerService(repo *repositories.Repository, cacheStore *cache.Cache, tmp *truckersmp.Client, translator Translator, ttl time.Duration) *PlayerService {
	return &PlayerService{repo: repo, cache: cacheStore, tmp: tmp, translator: translator, ttl: ttl}
}

func (s *PlayerService) Info(ctx context.Context, tmpID int) (*models.Player, error) {
	key := fmt.Sprintf("player:%d", tmpID)
	var cached models.Player
	if hit, err := s.cache.GetJSON(ctx, key, &cached); err == nil && hit {
		return &cached, nil
	}
	value, err, _ := s.group.Do(key, func() (any, error) {
		if hit, err := s.cache.GetJSON(ctx, key, &cached); err == nil && hit {
			return &cached, nil
		}
		player, err := s.repo.Player(ctx, tmpID)
		if err != nil {
			return nil, err
		}
		if player == nil || time.Since(player.UpdateTime) > 30*time.Minute {
			fresh, syncErr := s.sync(ctx, tmpID)
			if syncErr != nil {
				if player != nil {
					slog.WarnContext(ctx, "using stale player after upstream failure", "tmp_id", tmpID, "error", syncErr)
				} else {
					return nil, syncErr
				}
			} else {
				player = fresh
			}
		}
		player.VTCHistory, err = s.repo.VTCHistory(ctx, tmpID)
		if err != nil {
			return nil, err
		}
		mileage, err := s.repo.Mileage(ctx, tmpID)
		if err != nil {
			return nil, err
		}
		if mileage != nil {
			player.Mileage = mileage.Distance
			player.TodayMileage = mileage.TodayDistance
			player.LastOnlineTime = &mileage.LastOnlineTime
		}
		if player.VTCHistory == nil {
			player.VTCHistory = make([]models.VTCHistory, 0)
		}
		if err := s.cache.SetJSON(ctx, key, player, s.ttl); err != nil {
			slog.WarnContext(ctx, "cache player failed", "error", err)
		}
		return player, nil
	})
	if err != nil {
		return nil, err
	}
	return value.(*models.Player), nil
}

func (s *PlayerService) InfoBySteamID(ctx context.Context, steamID string) (*models.Player, error) {
	source, err := s.tmp.PlayerBySteamID(ctx, steamID)
	if errors.Is(err, truckersmp.ErrPlayerNotFound) {
		return nil, NewError(http.StatusOK, 10001, "玩家不存在", err)
	}
	if err != nil {
		return nil, NewError(http.StatusOK, 500, "查询玩家信息失败", err)
	}
	return s.Info(ctx, source.ID)
}

func (s *PlayerService) Bans(ctx context.Context, tmpID int) ([]models.PlayerBan, error) {
	source, err := s.tmp.Bans(ctx, tmpID)
	if err != nil {
		return nil, NewError(http.StatusOK, 500, "查询玩家封禁列表失败", err)
	}
	items := make([]models.PlayerBan, 0, len(source))
	for _, ban := range source {
		items = append(items, models.PlayerBan{
			Expiration: timestamp(ban.Expiration), TimeAdded: timestamp(ban.TimeAdded), Reason: ban.Reason,
			Active: ban.Active, AdminName: ban.AdminName, AdminID: ban.AdminID,
		})
	}
	return items, nil
}

func (s *PlayerService) sync(ctx context.Context, tmpID int) (*models.Player, error) {
	source, err := s.tmp.Player(ctx, tmpID)
	if errors.Is(err, truckersmp.ErrPlayerNotFound) {
		return nil, NewError(http.StatusOK, 10001, "玩家不存在", err)
	}
	if err != nil {
		return nil, NewError(http.StatusOK, 500, "查询玩家信息失败", err)
	}
	player := &models.Player{
		TmpID: tmpID, Name: source.Name, AvatarURL: source.Avatar, SmallAvatarURL: source.SmallAvatar,
		SteamID: source.SteamID, GroupName: source.GroupName, GroupColor: strings.TrimPrefix(source.GroupColor, "#"),
		IsJoinVTC: source.VTC.InVTC, VTCMemberID: source.VTC.MemberID, VTCID: source.VTC.ID, VTCName: source.VTC.Name,
		IsBan: source.Banned, BanCount: source.BansCount, BanHide: !source.DisplayBans,
		IsSponsor: source.Patreon.Active, SponsorAmount: source.Patreon.CurrentPledge,
		SponsorCumulativeAmount: source.Patreon.LifetimePledge, SponsorLevelColor: strings.TrimPrefix(source.Patreon.Color, "#"),
		SponsorHide: source.Patreon.Hidden, UpdateTime: time.Now(), VTCHistory: make([]models.VTCHistory, 0),
	}
	player.RegisterTime = timestamp(source.JoinDate)
	player.BanUntil = timestamp(source.BannedUntil)
	for _, history := range source.VTCHistory {
		player.VTCHistory = append(player.VTCHistory, models.VTCHistory{VTCID: history.ID, VTCName: history.Name, JoinDate: timestamp(history.JoinDate), QuitDate: timestamp(history.LeftDate)})
	}
	if player.IsBan {
		bans, err := s.tmp.Bans(ctx, tmpID)
		if err != nil {
			slog.WarnContext(ctx, "query player bans failed", "tmp_id", tmpID, "error", err)
		}
		if len(bans) > 0 {
			player.BanReason = bans[0].Reason
			if bans[0].Expiration != nil {
				player.BanUntil = timestamp(bans[0].Expiration)
			}
			translated, err := s.translator.Translate(ctx, player.BanReason)
			if err != nil {
				slog.WarnContext(ctx, "translate ban reason failed", "error", err)
			} else {
				player.BanReasonZH = translated
			}
		}
	}
	if player.IsJoinVTC && player.VTCMemberID > 0 {
		member, err := s.tmp.VTCMember(ctx, player.VTCID, player.VTCMemberID)
		if err != nil {
			slog.WarnContext(ctx, "query VTC member failed", "error", err)
		} else {
			player.VTCRole = member.Role
			player.VTCJoinTime = timestamp(member.JoinDate)
		}
	}
	if err := s.repo.SavePlayer(ctx, player); err != nil {
		return nil, err
	}
	return player, nil
}

func (s *PlayerService) Mileages(ctx context.Context, ids []int) ([]models.PlayerMileage, error) {
	return s.repo.Mileages(ctx, ids)
}

func (s *PlayerService) Rankings(ctx context.Context, rankingType, limit, tmpID int) ([]models.MileageRanking, error) {
	items, err := s.repo.Rankings(ctx, rankingType, limit, tmpID)
	if err == nil && tmpID > 0 && len(items) == 0 {
		return nil, NewError(http.StatusNotFound, 404, "未找到该玩家的里程数据", nil)
	}
	return items, err
}

func timestamp(value *truckersmp.Timestamp) *time.Time {
	if value == nil {
		return nil
	}
	result := value.Time
	return &result
}
