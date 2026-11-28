package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	"github.com/jackc/pgx/v5"
)

const serverSelect = `SELECT server_id,COALESCE(server_ip,''),COALESCE(server_port,0),COALESCE(server_name,''),
	COALESCE(short_name,''),COALESCE(is_online,false),player_count,queue_count,max_player,speed_limiter_enable,
	collisions_enable,police_car_enable,afk_enable,COALESCE(update_time,now()) FROM game_server`

func scanServer(row pgx.Row) (*models.Server, error) {
	var item models.Server
	err := row.Scan(&item.ServerID, &item.ServerIP, &item.ServerPort, &item.ServerName, &item.ShortName,
		&item.IsOnline, &item.PlayerCount, &item.QueueCount, &item.MaxPlayer, &item.SpeedLimiterEnable,
		&item.CollisionsEnable, &item.PoliceCarEnable, &item.AFKEnable, &item.UpdateTime)
	return &item, err
}

func (r *Repository) Server(ctx context.Context, id int) (*models.Server, error) {
	item, err := scanServer(r.Pool.QueryRow(ctx, serverSelect+" WHERE server_id=$1", id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (r *Repository) Servers(ctx context.Context, online *bool, includeHistory bool) ([]models.Server, error) {
	query := serverSelect
	args := []any{}
	if online != nil {
		query += " WHERE is_online=$1"
		args = append(args, *online)
	}
	query += " ORDER BY server_id"
	rows, err := r.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]models.Server, 0)
	ids := make([]int, 0)
	for rows.Next() {
		item, err := scanServer(rows)
		if err != nil {
			return nil, err
		}
		item.PlayerHistory = make([]models.PlayerHistory, 0)
		result = append(result, *item)
		ids = append(ids, item.ServerID)
	}
	if err := rows.Err(); err != nil || !includeHistory || len(ids) == 0 {
		return result, err
	}

	history, err := r.Pool.Query(ctx, `SELECT server_id,player_count,update_time FROM game_server_history
		WHERE server_id=ANY($1) AND update_time>=$2 ORDER BY update_time`, ids, time.Now().Add(-24*time.Hour))
	if err != nil {
		return nil, err
	}
	defer history.Close()
	byID := make(map[int]int, len(result))
	for i := range result {
		byID[result[i].ServerID] = i
	}
	for history.Next() {
		var id int
		var point models.PlayerHistory
		if err := history.Scan(&id, &point.PlayerCount, &point.UpdateTime); err != nil {
			return nil, err
		}
		if index, ok := byID[id]; ok {
			result[index].PlayerHistory = append(result[index].PlayerHistory, point)
		}
	}
	return result, history.Err()
}

func (r *Repository) SaveServers(ctx context.Context, servers []models.Server) error {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	ids := make([]int, 0, len(servers))
	batch := &pgx.Batch{}
	for _, item := range servers {
		ids = append(ids, item.ServerID)
		batch.Queue(`INSERT INTO game_server (server_id,server_ip,server_port,server_name,short_name,is_online,player_count,
			queue_count,max_player,speed_limiter_enable,collisions_enable,police_car_enable,afk_enable,update_time)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) ON CONFLICT (server_id) DO UPDATE SET
			server_ip=EXCLUDED.server_ip,server_port=EXCLUDED.server_port,server_name=EXCLUDED.server_name,
			short_name=EXCLUDED.short_name,is_online=EXCLUDED.is_online,player_count=EXCLUDED.player_count,
			queue_count=EXCLUDED.queue_count,max_player=EXCLUDED.max_player,speed_limiter_enable=EXCLUDED.speed_limiter_enable,
			collisions_enable=EXCLUDED.collisions_enable,police_car_enable=EXCLUDED.police_car_enable,
			afk_enable=EXCLUDED.afk_enable,update_time=EXCLUDED.update_time`, item.ServerID, item.ServerIP,
			item.ServerPort, item.ServerName, item.ShortName, item.IsOnline, item.PlayerCount, item.QueueCount,
			item.MaxPlayer, item.SpeedLimiterEnable, item.CollisionsEnable, item.PoliceCarEnable, item.AFKEnable, item.UpdateTime)
		batch.Queue(`INSERT INTO game_server_history (server_id,player_count,update_time)
			SELECT $1,$2,$3 WHERE NOT EXISTS (SELECT 1 FROM game_server_history WHERE server_id=$1 AND update_time>$4)`,
			item.ServerID, item.PlayerCount, item.UpdateTime, item.UpdateTime.Add(-5*time.Minute))
	}
	results := tx.SendBatch(ctx, batch)
	if err := results.Close(); err != nil {
		return fmt.Errorf("save servers: %w", err)
	}
	if len(ids) > 0 {
		if _, err := tx.Exec(ctx, "DELETE FROM game_server WHERE NOT (server_id=ANY($1))", ids); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
