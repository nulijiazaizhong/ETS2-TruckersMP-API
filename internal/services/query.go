package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/external"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/truckersmp"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/repositories"
	"gopkg.in/yaml.v3"
)

type QueryService struct {
	repo          *repositories.Repository
	tmp           *truckersmp.Client
	trucky        *external.TruckyClient
	dlcCategories map[int]int
}

func NewQueryService(repo *repositories.Repository, tmp *truckersmp.Client, trucky *external.TruckyClient, dlcCategoriesPath string) (*QueryService, error) {
	data, err := os.ReadFile(dlcCategoriesPath)
	if err != nil {
		return nil, fmt.Errorf("read DLC categories: %w", err)
	}
	var config struct {
		DLC []struct {
			AppID int `yaml:"appId"`
			Type  int `yaml:"type"`
		} `yaml:"dlc"`
	}
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("parse DLC categories: %w", err)
	}
	categories := make(map[int]int, len(config.DLC))
	for _, item := range config.DLC {
		if item.AppID <= 0 || item.Type < 0 || item.Type > 6 {
			return nil, fmt.Errorf("invalid DLC category for app %d", item.AppID)
		}
		if _, exists := categories[item.AppID]; exists {
			return nil, fmt.Errorf("duplicate DLC category for app %d", item.AppID)
		}
		categories[item.AppID] = item.Type
	}
	return &QueryService{repo: repo, tmp: tmp, trucky: trucky, dlcCategories: categories}, nil
}

func (s *QueryService) Servers(ctx context.Context, online *bool) ([]models.Server, error) {
	return s.repo.Servers(ctx, online, true)
}
func (s *QueryService) Server(ctx context.Context, id int) (*models.Server, error) {
	item, err := s.repo.Server(ctx, id)
	if err == nil && item == nil {
		return nil, NewError(http.StatusOK, 10005, "服务器不存在", nil)
	}
	return item, err
}
func (s *QueryService) ServerTime(ctx context.Context) (*models.ServerTime, error) {
	gameTime, err := s.tmp.GameTime(ctx)
	if err != nil {
		return nil, NewError(http.StatusBadGateway, 500, "查询服务器时间失败", err)
	}
	epoch := time.Date(2015, 9, 25, 0, 0, 0, 0, time.UTC)
	return &models.ServerTime{GameTime: epoch.Add(time.Duration(gameTime) * time.Minute)}, nil
}
func (s *QueryService) OnlinePlayers(ctx context.Context, filter models.MapPlayerFilter) ([]models.OnlinePlayer, error) {
	return s.repo.OnlinePlayers(ctx, filter)
}
func (s *QueryService) OnlinePlayerStatus(ctx context.Context, playerID int) (json.RawMessage, error) {
	item, err := s.trucky.Online(ctx, playerID)
	if err != nil {
		return nil, NewError(http.StatusBadGateway, 500, "查询玩家在线状态失败", err)
	}
	return item, nil
}
func (s *QueryService) Traffic(ctx context.Context, game, server string) (json.RawMessage, error) {
	item, err := s.trucky.Traffic(ctx, game, server)
	if err != nil {
		return nil, NewError(http.StatusBadGateway, 500, "查询路况信息失败", err)
	}
	return item, nil
}
func (s *QueryService) MapMarkers(ctx context.Context, filter models.MapMarkerFilter) ([]models.MapMarker, error) {
	return s.repo.MapMarkers(ctx, filter)
}
func (s *QueryService) PlayerHistory(ctx context.Context, tmpID, serverID int, start, end time.Time) ([]models.PlayerHistoryPoint, error) {
	return s.repo.PlayerHistory(ctx, tmpID, serverID, start, end)
}
func (s *QueryService) DLCList(ctx context.Context, dlcType *int) ([]models.DLC, error) {
	items, err := s.repo.DLCList(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]models.DLC, 0, len(items))
	for _, item := range items {
		if category, ok := s.dlcCategories[item.AppID]; ok {
			item.Type = category
		}
		if dlcType == nil || item.Type == *dlcType {
			result = append(result, item)
		}
	}
	return result, nil
}
func (s *QueryService) Version(ctx context.Context) (*models.TMPVersion, error) {
	item, err := s.repo.Version(ctx)
	if err == nil && item == nil {
		return nil, NewError(http.StatusNotFound, 404, "TMP 版本信息尚未同步", nil)
	}
	return item, err
}
