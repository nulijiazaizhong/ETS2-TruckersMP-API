package services

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/external"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/truckersmp"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/repositories"
)

type SyncService struct {
	repo         *repositories.Repository
	tmp          *truckersmp.Client
	mapClient    *external.MapClient
	steam        *external.SteamClient
	gameVersions *GameVersionReader
}

func NewSyncService(repo *repositories.Repository, tmp *truckersmp.Client, mapClient *external.MapClient, steam *external.SteamClient, gameVersions *GameVersionReader) *SyncService {
	return &SyncService{repo: repo, tmp: tmp, mapClient: mapClient, steam: steam, gameVersions: gameVersions}
}

func (s *SyncService) Servers(ctx context.Context) error {
	source, err := s.tmp.Servers(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	result := make([]models.Server, 0, len(source))
	for _, item := range source {
		id := item.MapID
		if id == 0 {
			id = item.ID
		}
		result = append(result, models.Server{ServerID: id, ServerIP: item.IP, ServerPort: item.Port, ServerName: item.Name,
			ShortName: item.ShortName, IsOnline: item.Online, PlayerCount: item.Players, QueueCount: item.Queue,
			MaxPlayer: item.MaxPlayers, SpeedLimiterEnable: item.SpeedLimiter == 1, CollisionsEnable: item.Collisions,
			PoliceCarEnable: item.PoliceCarsForPlayers, AFKEnable: item.AFKEnabled, UpdateTime: now})
	}
	if err := s.repo.SaveServers(ctx, result); err != nil {
		return err
	}
	slog.InfoContext(ctx, "servers synchronized", "count", len(result))
	return nil
}

func (s *SyncService) Map(ctx context.Context) error {
	source, err := s.mapClient.FullMap(ctx)
	if err != nil {
		return err
	}
	players := make([]models.OnlinePlayer, 0, len(source))
	ids := make([]int, 0, len(source))
	seen := make(map[int]struct{}, len(source))
	for _, item := range source {
		if item.MpID <= 0 {
			continue
		}
		if _, ok := seen[item.MpID]; ok {
			continue
		}
		seen[item.MpID] = struct{}{}
		updated := time.Now()
		if item.Time > 0 {
			updated = time.Unix(item.Time, 0)
		}
		players = append(players, models.OnlinePlayer{TmpID: item.MpID, TmpName: item.Name, ServerPlayerID: item.PlayerID,
			ServerID: item.ServerID, AxisX: item.X, AxisY: item.Y, Heading: item.Heading, UpdateTime: updated})
		ids = append(ids, item.MpID)
	}
	previous, err := s.repo.Mileages(ctx, ids)
	if err != nil {
		return err
	}
	previousByID := make(map[int]models.PlayerMileage, len(previous))
	for _, item := range previous {
		previousByID[item.TmpID] = item
	}
	servers, err := s.repo.Servers(ctx, nil, false)
	if err != nil {
		return err
	}
	validServers := make(map[int]struct{}, len(servers))
	for _, item := range servers {
		validServers[item.ServerID] = struct{}{}
	}

	mileages := make([]models.PlayerMileage, 0, len(players))
	history := make([]models.PlayerHistoryPoint, 0, len(players))
	for _, player := range players {
		mileage, exists := previousByID[player.TmpID]
		distance := 0
		if exists {
			interval := player.UpdateTime.Sub(mileage.LastOnlineTime)
			distance = int(math.Hypot(float64(player.AxisX-mileage.AxisX), float64(player.AxisY-mileage.AxisY)) * 19)
			_, validServer := validServers[player.ServerID]
			if interval < 0 || interval > time.Minute || player.ServerID != mileage.ServerID || distance > 50000 || !validServer {
				distance = 0
			}
		}
		mileage.TmpID = player.TmpID
		mileage.TmpName = player.TmpName
		mileage.ServerID = player.ServerID
		mileage.AxisX = player.AxisX
		mileage.AxisY = player.AxisY
		mileage.Heading = player.Heading
		mileage.Distance += int64(distance)
		mileage.TodayDistance += int64(distance)
		mileage.LastOnlineTime = player.UpdateTime
		mileages = append(mileages, mileage)
		history = append(history, models.PlayerHistoryPoint{TmpID: player.TmpID, ServerID: player.ServerID, AxisX: player.AxisX,
			AxisY: player.AxisY, Heading: player.Heading, Distance: distance, UpdateTime: player.UpdateTime})
	}
	if err := s.repo.SaveMapSnapshot(ctx, players, mileages, history); err != nil {
		return err
	}
	slog.InfoContext(ctx, "online map synchronized", "players", len(players), "history", len(history))
	return nil
}

func (s *SyncService) Version(ctx context.Context) error {
	source, err := s.tmp.Version(ctx)
	if err != nil {
		return err
	}
	existing, err := s.repo.Version(ctx)
	if err != nil {
		return err
	}
	item := &models.TMPVersion{
		TMPVersion: source.Name, SupportETS2GameVersion: source.SupportedGameVersion,
		SupportATSGameVersion: source.SupportedATSGameVersion,
	}
	if existing != nil {
		item.OfficialETS2GameVersion = existing.OfficialETS2GameVersion
		item.OfficialATSGameVersion = existing.OfficialATSGameVersion
	}
	versions, err := s.gameVersions.Read(ctx)
	if err != nil {
		return err
	}
	if version, ok := versions["ets2"]; ok {
		item.OfficialETS2GameVersion = version
	}
	if version, ok := versions["ats"]; ok {
		item.OfficialATSGameVersion = version
	}
	return s.repo.SaveVersion(ctx, item)
}

func (s *SyncService) DLC(ctx context.Context) error {
	root, err := s.steam.AppDetails(ctx, 227300)
	if err != nil {
		return err
	}
	updated, err := s.repo.DLCUpdatedAt(ctx)
	if err != nil {
		return err
	}
	for _, appID := range root.DLC {
		if updatedAt, ok := updated[appID]; ok && time.Since(updatedAt) < 24*time.Hour {
			continue
		}
		app, err := s.steam.AppDetails(ctx, appID)
		if err != nil {
			slog.WarnContext(ctx, "synchronize Steam DLC failed", "app_id", appID, "error", err)
			continue
		}
		if app.Type != "dlc" {
			continue
		}
		item := &models.DLC{AppID: app.SteamAppID, Name: strings.TrimPrefix(app.Name, "Euro Truck Simulator 2 - "), Description: app.ShortDescription,
			HeaderImageURL: app.HeaderImage, BackgroundImageURL: app.Background, UpdateTime: time.Now()}
		if app.IsFree {
			item.Type = 6
		}
		if !app.IsFree && app.PriceOverview != nil {
			item.OriginalPrice = app.PriceOverview.Initial
			item.FinalPrice = app.PriceOverview.Final
			item.Discount = app.PriceOverview.DiscountPercent
		}
		if err := s.repo.SaveDLC(ctx, item); err != nil {
			return fmt.Errorf("save DLC %d: %w", appID, err)
		}
	}
	slog.InfoContext(ctx, "Steam DLC synchronization completed", "count", len(root.DLC))
	return nil
}
