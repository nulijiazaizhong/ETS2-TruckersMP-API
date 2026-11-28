package repositories

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	"github.com/jackc/pgx/v5"
)

func (r *Repository) OnlinePlayers(ctx context.Context, filter models.MapPlayerFilter) ([]models.OnlinePlayer, error) {
	query := `SELECT COALESCE(tmp_id,0),COALESCE(tmp_name,''),COALESCE(server_player_id,0),COALESCE(server_id,0),
		COALESCE(axis_x,0),COALESCE(axis_y,0),COALESCE(heading,0),COALESCE(update_time,now()) FROM game_online_player`
	var where []string
	var args []any
	add := func(condition string, value any) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(condition, len(args)))
	}
	if filter.ServerID != nil {
		add("server_id=$%d", *filter.ServerID)
	}
	if filter.TmpID != nil {
		add("tmp_id=$%d", *filter.TmpID)
	}
	if len(filter.TmpIDs) > 0 {
		add("tmp_id=ANY($%d)", filter.TmpIDs)
	}
	if filter.TmpName != "" {
		add("tmp_name ILIKE $%d", "%"+filter.TmpName+"%")
	}
	if filter.AAxisX != nil {
		add("axis_x>=$%d", *filter.AAxisX)
	}
	if filter.AAxisY != nil {
		add("axis_y<=$%d", *filter.AAxisY)
	}
	if filter.BAxisX != nil {
		add("axis_x<=$%d", *filter.BAxisX)
	}
	if filter.BAxisY != nil {
		add("axis_y>=$%d", *filter.BAxisY)
	}
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	rows, err := r.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]models.OnlinePlayer, 0)
	for rows.Next() {
		var item models.OnlinePlayer
		if err := rows.Scan(&item.TmpID, &item.TmpName, &item.ServerPlayerID, &item.ServerID, &item.AxisX, &item.AxisY, &item.Heading, &item.UpdateTime); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *Repository) MapMarkers(ctx context.Context, filter models.MapMarkerFilter) ([]models.MapMarker, error) {
	query := "SELECT id,parent_id,COALESCE(name,''),map_type,type,axis_x,axis_y,COALESCE(icon_url,'') FROM map_marker WHERE map_type=$1"
	args := []any{filter.MapType}
	add := func(condition string, value any) {
		args = append(args, value)
		query += fmt.Sprintf(condition, len(args))
	}
	if filter.Type != nil {
		add(" AND type=$%d", *filter.Type)
	}
	if filter.ParentID != nil {
		add(" AND parent_id=$%d", *filter.ParentID)
	}
	if filter.Name != "" {
		add(" AND name ILIKE $%d", "%"+filter.Name+"%")
	}
	if filter.AAxisX != nil {
		add(" AND axis_x>=$%d", *filter.AAxisX)
	}
	if filter.AAxisY != nil {
		add(" AND axis_y>=$%d", *filter.AAxisY)
	}
	if filter.BAxisX != nil {
		add(" AND axis_x<=$%d", *filter.BAxisX)
	}
	if filter.BAxisY != nil {
		add(" AND axis_y<=$%d", *filter.BAxisY)
	}
	query += " ORDER BY id"
	rows, err := r.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]models.MapMarker, 0)
	for rows.Next() {
		var item models.MapMarker
		if err := rows.Scan(&item.ID, &item.ParentID, &item.Name, &item.MapType, &item.Type, &item.AxisX, &item.AxisY, &item.IconURL); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *Repository) PlayerHistory(ctx context.Context, tmpID, serverID int, start, end time.Time) ([]models.PlayerHistoryPoint, error) {
	rows, err := r.Pool.Query(ctx, `SELECT COALESCE(tmp_id,0),COALESCE(server_id,0),COALESCE(axis_x,0),COALESCE(axis_y,0),
		COALESCE(heading,0),COALESCE(distance,0),update_time FROM game_online_player_history
		WHERE tmp_id=$1 AND server_id=$2 AND update_time>=$3 AND update_time<=$4 ORDER BY update_time LIMIT 100000`, tmpID, serverID, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]models.PlayerHistoryPoint, 0)
	for rows.Next() {
		var item models.PlayerHistoryPoint
		if err := rows.Scan(&item.TmpID, &item.ServerID, &item.AxisX, &item.AxisY, &item.Heading, &item.Distance, &item.UpdateTime); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *Repository) SaveMapSnapshot(ctx context.Context, players []models.OnlinePlayer, mileages []models.PlayerMileage, history []models.PlayerHistoryPoint) error {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "DELETE FROM game_online_player"); err != nil {
		return err
	}
	if len(players) > 0 {
		_, err = tx.CopyFrom(ctx, pgx.Identifier{"game_online_player"}, []string{"tmp_id", "tmp_name", "server_player_id", "server_id", "axis_x", "axis_y", "heading", "update_time"}, pgx.CopyFromSlice(len(players), func(i int) ([]any, error) {
			p := players[i]
			return []any{p.TmpID, p.TmpName, p.ServerPlayerID, p.ServerID, p.AxisX, p.AxisY, p.Heading, p.UpdateTime}, nil
		}))
		if err != nil {
			return fmt.Errorf("save online players: %w", err)
		}
	}
	batch := &pgx.Batch{}
	for _, item := range mileages {
		batch.Queue(`INSERT INTO game_player_mileage (tmp_id,tmp_name,server_id,axis_x,axis_y,heading,distance,today_distance,update_time)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (tmp_id) DO UPDATE SET tmp_name=EXCLUDED.tmp_name,
			server_id=EXCLUDED.server_id,axis_x=EXCLUDED.axis_x,axis_y=EXCLUDED.axis_y,heading=EXCLUDED.heading,
			distance=EXCLUDED.distance,today_distance=EXCLUDED.today_distance,update_time=EXCLUDED.update_time`,
			item.TmpID, item.TmpName, item.ServerID, item.AxisX, item.AxisY, item.Heading, item.Distance, item.TodayDistance, item.LastOnlineTime)
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("save mileage: %w", err)
	}
	if len(history) > 0 {
		_, err = tx.CopyFrom(ctx, pgx.Identifier{"game_online_player_history"}, []string{"tmp_id", "server_id", "axis_x", "axis_y", "heading", "distance", "update_time"}, pgx.CopyFromSlice(len(history), func(i int) ([]any, error) {
			p := history[i]
			return []any{p.TmpID, p.ServerID, p.AxisX, p.AxisY, p.Heading, p.Distance, p.UpdateTime}, nil
		}))
		if err != nil {
			return fmt.Errorf("save player history: %w", err)
		}
	}
	return tx.Commit(ctx)
}
