package services

import (
	"cmp"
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
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
)

type VTCService struct {
	repo      *repositories.Repository
	cache     *cache.Cache
	tmp       *truckersmp.Client
	ttl       time.Duration
	memberTTL time.Duration
	eventTTL  time.Duration
	group     singleflight.Group
}

func NewVTCService(repo *repositories.Repository, cacheStore *cache.Cache, tmp *truckersmp.Client, ttl, memberTTL, eventTTL time.Duration) *VTCService {
	return &VTCService{repo: repo, cache: cacheStore, tmp: tmp, ttl: ttl, memberTTL: memberTTL, eventTTL: eventTTL}
}

func (s *VTCService) Index(ctx context.Context) (models.VTCCollection, error) {
	return cachedResult(ctx, s.cache, &s.group, s.memberTTL, "vtc:index", func() (models.VTCCollection, error) {
		source, err := s.tmp.VTCs(ctx)
		if err != nil {
			return models.VTCCollection{}, vtcError("车队列表", err)
		}
		return models.VTCCollection{Recent: convertList(source.Recent, convertVTC), Featured: convertList(source.Featured, convertVTC),
			FeaturedCover: convertList(source.FeaturedCover, convertVTC)}, nil
	})
}

func (s *VTCService) Info(ctx context.Context, id int) (*models.VTC, error) {
	key := fmt.Sprintf("vtc:%d:profile", id)
	return cachedResult(ctx, s.cache, &s.group, s.ttl, key, func() (*models.VTC, error) {
		item, err := s.repo.VTC(ctx, id)
		if err != nil {
			return nil, err
		}
		if item != nil && item.VTCProfile != nil && time.Since(item.UpdateTime) < 24*time.Hour {
			return item, nil
		}
		source, err := s.tmp.VTC(ctx, id)
		if err != nil {
			if errors.Is(err, truckersmp.ErrVTCNotFound) {
				return nil, NewError(http.StatusOK, 10002, "VTC 不存在", err)
			}
			if item == nil {
				return nil, vtcError("信息", err)
			}
			slog.WarnContext(ctx, "using stale VTC after upstream failure", "vtc_id", id, "error", err)
			return item, nil
		}
		fresh := convertVTC(source)
		fresh.UpdateTime = time.Now()
		if err := s.repo.SaveVTC(ctx, &fresh); err != nil {
			return nil, err
		}
		return &fresh, nil
	})
}

func (s *VTCService) Details(ctx context.Context, id int, q models.VTCQuery) (*models.VTCDetails, error) {
	vtc, err := s.Info(ctx, id)
	if err != nil {
		return nil, err
	}
	result := &models.VTCDetails{VTC: vtc}
	var group errgroup.Group
	group.SetLimit(4)
	if q.News {
		loadVTCPart(&group, &result.News, func() ([]models.VTCNews, error) { return s.News(ctx, id) })
	}
	if q.Roles {
		loadVTCPart(&group, &result.Roles, func() ([]models.VTCRole, error) { return s.Roles(ctx, id) })
	}
	if q.Members {
		loadVTCPart(&group, &result.Members, func() ([]models.VTCMember, error) { return s.members(ctx, id, vtc.OwnerTmpID) })
	}
	if q.Events {
		loadVTCPart(&group, &result.Events, func() ([]models.Event, error) { return s.Events(ctx, id) })
	}
	if q.Attending {
		loadVTCPart(&group, &result.Attending, func() ([]models.Event, error) { return s.AttendingEvents(ctx, id) })
	}
	if q.Partners {
		result.VTCPartners = &models.VTCPartners{}
		loadVTCPart(&group, result.VTCPartners, func() (models.VTCPartners, error) { return s.Partners(ctx, id) })
	}
	if q.NewsID > 0 {
		loadVTCPart(&group, &result.Article, func() (models.VTCNews, error) { return s.Article(ctx, id, q.NewsID) })
	}
	if q.RoleID > 0 {
		loadVTCPart(&group, &result.Role, func() (models.VTCRole, error) { return s.Role(ctx, id, q.RoleID) })
	}
	if q.MemberID > 0 {
		loadVTCPart(&group, &result.Member, func() (models.VTCMember, error) { return s.Member(ctx, id, q.MemberID) })
	}
	if q.EventID > 0 {
		loadVTCPart(&group, &result.Event, func() (models.Event, error) { return s.Event(ctx, id, q.EventID) })
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	if result.Member.TmpID > 0 && result.Member.TmpID == vtc.OwnerTmpID {
		result.Member.IsOwner = true
	}
	return result, nil
}

func loadVTCPart[T any](group *errgroup.Group, dest *T, fetch func() (T, error)) {
	group.Go(func() error {
		value, err := fetch()
		if err == nil {
			*dest = value
		}
		return err
	})
}

func (s *VTCService) News(ctx context.Context, id int) ([]models.VTCNews, error) {
	key := fmt.Sprintf("vtc:%d:news", id)
	return cachedResult(ctx, s.cache, &s.group, s.memberTTL, key, func() ([]models.VTCNews, error) {
		news, err := s.tmp.VTCNews(ctx, id)
		if err != nil {
			return nil, vtcError("新闻列表", err)
		}
		return convertList(news, convertVTCNews), nil
	})
}

func (s *VTCService) Article(ctx context.Context, id, newsID int) (models.VTCNews, error) {
	key := fmt.Sprintf("vtc:%d:news:%d", id, newsID)
	return cachedResult(ctx, s.cache, &s.group, s.memberTTL, key, func() (models.VTCNews, error) {
		news, err := s.tmp.VTCArticle(ctx, id, newsID)
		if err != nil {
			return models.VTCNews{}, vtcError("新闻详情", err)
		}
		return convertVTCNews(news), nil
	})
}

func (s *VTCService) Roles(ctx context.Context, id int) ([]models.VTCRole, error) {
	key := fmt.Sprintf("vtc:%d:roles", id)
	return cachedResult(ctx, s.cache, &s.group, s.memberTTL, key, func() ([]models.VTCRole, error) {
		roles, err := s.tmp.VTCRoles(ctx, id)
		if err != nil {
			return nil, vtcError("角色列表", err)
		}
		return convertList(roles, convertVTCRole), nil
	})
}

func (s *VTCService) Role(ctx context.Context, id, roleID int) (models.VTCRole, error) {
	key := fmt.Sprintf("vtc:%d:role:%d", id, roleID)
	return cachedResult(ctx, s.cache, &s.group, s.memberTTL, key, func() (models.VTCRole, error) {
		role, err := s.tmp.VTCRole(ctx, id, roleID)
		if err != nil {
			return models.VTCRole{}, vtcError("角色详情", err)
		}
		return convertVTCRole(role), nil
	})
}

func (s *VTCService) members(ctx context.Context, id, ownerID int) ([]models.VTCMember, error) {
	key := fmt.Sprintf("vtc:%d:members:v2", id)
	return cachedResult(ctx, s.cache, &s.group, s.memberTTL, key, func() ([]models.VTCMember, error) {
		source, err := s.tmp.VTCMembers(ctx, id)
		if err != nil {
			return nil, vtcError("成员", err)
		}
		return convertList(source.Members, func(member truckersmp.VTCMember) models.VTCMember {
			member.IsOwner = member.IsOwner || member.UserID == ownerID
			return convertVTCMember(member)
		}), nil
	})
}

func (s *VTCService) Member(ctx context.Context, id, memberID int) (models.VTCMember, error) {
	key := fmt.Sprintf("vtc:%d:member:%d", id, memberID)
	return cachedResult(ctx, s.cache, &s.group, s.memberTTL, key, func() (models.VTCMember, error) {
		member, err := s.tmp.VTCMember(ctx, id, memberID)
		if err != nil {
			return models.VTCMember{}, vtcError("成员详情", err)
		}
		return convertVTCMember(member), nil
	})
}

func (s *VTCService) Events(ctx context.Context, id int) ([]models.Event, error) {
	key := fmt.Sprintf("vtc:%d:events", id)
	return cachedResult(ctx, s.cache, &s.group, s.eventTTL, key, func() ([]models.Event, error) {
		events, err := s.tmp.VTCEvents(ctx, id)
		if err != nil {
			return nil, vtcError("活动列表", err)
		}
		return convertEvents(events), nil
	})
}

func (s *VTCService) Event(ctx context.Context, id, eventID int) (models.Event, error) {
	key := fmt.Sprintf("vtc:%d:events:%d", id, eventID)
	return cachedResult(ctx, s.cache, &s.group, s.eventTTL, key, func() (models.Event, error) {
		event, err := s.tmp.VTCEvent(ctx, id, eventID)
		if err != nil {
			return models.Event{}, vtcError("活动详情", err)
		}
		return convertEvent(event), nil
	})
}

func (s *VTCService) AttendingEvents(ctx context.Context, id int) ([]models.Event, error) {
	key := fmt.Sprintf("vtc:%d:events:attending", id)
	return cachedResult(ctx, s.cache, &s.group, s.eventTTL, key, func() ([]models.Event, error) {
		events, err := s.tmp.VTCAttendingEvents(ctx, id)
		if err != nil {
			return nil, vtcError("参加的活动", err)
		}
		return convertEvents(events), nil
	})
}

func (s *VTCService) Partners(ctx context.Context, id int) (models.VTCPartners, error) {
	key := fmt.Sprintf("vtc:%d:partners", id)
	return cachedResult(ctx, s.cache, &s.group, s.memberTTL, key, func() (models.VTCPartners, error) {
		source, err := s.tmp.VTCPartners(ctx, id)
		if err != nil {
			return models.VTCPartners{}, vtcError("合作伙伴", err)
		}
		partners := convertList(source.Partners, func(p truckersmp.VTCPartnership) models.VTCPartnership {
			return models.VTCPartnership{ID: p.ID, Status: p.Status, CreatedAt: timestamp(p.CreatedAt), UpdatedAt: timestamp(p.UpdatedAt),
				Sender: convertVTC(p.Sender), Receiver: convertVTC(p.Receiver)}
		})
		return models.VTCPartners{Partners: partners, PendingRequestsCount: source.PendingRequestsCount}, nil
	})
}

func vtcError(resource string, err error) error {
	if errors.Is(err, truckersmp.ErrVTCNotFound) {
		return NewError(http.StatusOK, 10002, "VTC 或指定资源不存在", err)
	}
	return NewError(http.StatusOK, 500, "查询 VTC "+resource+"失败", err)
}

func convertList[S, T any](source []S, convert func(S) T) []T {
	items := make([]T, len(source))
	for i, item := range source {
		items[i] = convert(item)
	}
	return items
}

func convertVTC(source truckersmp.VTC) models.VTC {
	level := 1
	if source.Verified {
		level = 3
	} else if source.Validated {
		level = 2
	}
	item := models.VTC{VTCID: source.ID, Name: source.Name, Level: level, OwnerTmpID: source.OwnerID, LogoURL: source.Logo,
		CoverURL: source.Cover, MemberCount: source.MembersCount, VTCProfile: &models.VTCProfile{
			OwnerUsername: source.OwnerUsername, Slogan: source.Slogan, Tag: source.Tag, Information: source.Information,
			Rules: source.Rules, Requirements: source.Requirements, Website: source.Website, Socials: source.Socials,
			Games: source.Games, DLCs: source.DLCs, Recruitment: source.Recruitment, Language: source.Language,
			Languages: source.Languages, Verified: source.Verified, Validated: source.Validated,
		}}
	if source.Created != nil {
		item.CreateTime = source.Created.UTC()
	}
	return item
}

func convertVTCNews(n truckersmp.VTCNews) models.VTCNews {
	return models.VTCNews{ID: n.ID, Title: n.Title, ContentSummary: n.ContentSummary, Content: n.Content,
		AuthorID: n.AuthorID, Author: n.Author, Pinned: n.Pinned, UpdatedAt: timestamp(n.UpdatedAt), PublishedAt: timestamp(n.PublishedAt)}
}

func convertVTCRole(r truckersmp.VTCRole) models.VTCRole {
	return models.VTCRole{ID: r.ID, Name: r.Name, Order: r.Order, Color: r.Color, Owner: r.Owner,
		CreatedAt: timestamp(r.CreatedAt), UpdatedAt: timestamp(r.UpdatedAt)}
}

func convertVTCMember(m truckersmp.VTCMember) models.VTCMember {
	return models.VTCMember{TmpID: m.UserID, MemberID: m.MemberID, Name: m.Username, AvatarURL: m.Avatar,
		SteamID: cmp.Or(m.SteamID, m.SteamID64, m.SteamLegacyID).String(), Roles: convertList(m.Roles, convertVTCRole),
		RoleID: m.RoleID, Role: m.Role, IsOwner: m.IsOwner, JoinDate: timestamp(m.JoinDate)}
}
