package services

import (
	"context"
	"net/http"
	"time"

	"github.com/Srlily/TMP-API/go/internal/models"
	"github.com/Srlily/TMP-API/go/internal/repositories"
)

type QueryService struct{ repo *repositories.Repository }

func NewQueryService(repo *repositories.Repository) *QueryService { return &QueryService{repo: repo} }

func (s *QueryService) Servers(ctx context.Context, online *bool) ([]models.Server, error) {
	return s.repo.Servers(ctx, online, true)
}
func (s *QueryService) Server(ctx context.Context, id int) (*models.Server, error) {
	item, err := s.repo.Server(ctx, id)
	if err == nil && item == nil {
		return nil, NewError(http.StatusNotFound, 404, "服务器不存在", nil)
	}
	return item, err
}
func (s *QueryService) OnlinePlayers(ctx context.Context, filter models.MapPlayerFilter) ([]models.OnlinePlayer, error) {
	return s.repo.OnlinePlayers(ctx, filter)
}
func (s *QueryService) MapMarkers(ctx context.Context, filter models.MapMarkerFilter) ([]models.MapMarker, error) {
	return s.repo.MapMarkers(ctx, filter)
}
func (s *QueryService) PlayerHistory(ctx context.Context, tmpID, serverID int, start, end time.Time) ([]models.PlayerHistoryPoint, error) {
	return s.repo.PlayerHistory(ctx, tmpID, serverID, start, end)
}
func (s *QueryService) DLCList(ctx context.Context, dlcType *int) ([]models.DLC, error) {
	return s.repo.DLCList(ctx, dlcType)
}
func (s *QueryService) Version(ctx context.Context) (*models.TMPVersion, error) {
	item, err := s.repo.Version(ctx)
	if err == nil && item == nil {
		return nil, NewError(http.StatusNotFound, 404, "TMP 版本信息尚未同步", nil)
	}
	return item, err
}
