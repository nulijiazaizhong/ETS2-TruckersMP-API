package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	"github.com/jackc/pgx/v5"
)

const playerSelect = `SELECT tmp_id, COALESCE(name,''), COALESCE(avatar_url,''), COALESCE(small_avatar_url,''),
	register_time, COALESCE(steam_id,''), COALESCE(group_name,''), COALESCE(group_color,''),
	COALESCE(is_join_vtc,false), COALESCE(vtc_member_id,0), COALESCE(vtc_id,0), COALESCE(vtc_name,''),
	COALESCE(vtc_role,''), vtc_join_time, COALESCE(is_ban,false), ban_until, COALESCE(ban_count,0),
	COALESCE(ban_reason,''), COALESCE(ban_reason_zh,''), COALESCE(ban_hide,false), COALESCE(is_sponsor,false),
	COALESCE(sponsor_amount,0), COALESCE(sponsor_cumulative_amount,0), COALESCE(sponsor_level_color,''),
	COALESCE(sponsor_hide,false), update_time FROM game_player`

func (r *Repository) Player(ctx context.Context, tmpID int) (*models.Player, error) {
	var p models.Player
	err := r.Pool.QueryRow(ctx, playerSelect+" WHERE tmp_id=$1", tmpID).Scan(
		&p.TmpID, &p.Name, &p.AvatarURL, &p.SmallAvatarURL, &p.RegisterTime, &p.SteamID, &p.GroupName,
		&p.GroupColor, &p.IsJoinVTC, &p.VTCMemberID, &p.VTCID, &p.VTCName, &p.VTCRole, &p.VTCJoinTime,
		&p.IsBan, &p.BanUntil, &p.BanCount, &p.BanReason, &p.BanReasonZH, &p.BanHide, &p.IsSponsor,
		&p.SponsorAmount, &p.SponsorCumulativeAmount, &p.SponsorLevelColor, &p.SponsorHide, &p.UpdateTime,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query player: %w", err)
	}
	return &p, nil
}

func (r *Repository) SavePlayer(ctx context.Context, p *models.Player) error {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO game_player (tmp_id,name,avatar_url,small_avatar_url,register_time,steam_id,
		group_name,group_color,is_join_vtc,vtc_member_id,vtc_id,vtc_name,vtc_role,vtc_join_time,is_ban,ban_until,
		ban_count,ban_reason,ban_reason_zh,ban_hide,is_sponsor,sponsor_amount,sponsor_cumulative_amount,
		sponsor_level_color,sponsor_hide,update_time) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,
		$17,$18,$19,$20,$21,$22,$23,$24,$25,$26) ON CONFLICT (tmp_id) DO UPDATE SET name=EXCLUDED.name,
		avatar_url=EXCLUDED.avatar_url, small_avatar_url=EXCLUDED.small_avatar_url, register_time=EXCLUDED.register_time,
		steam_id=EXCLUDED.steam_id, group_name=EXCLUDED.group_name, group_color=EXCLUDED.group_color,
		is_join_vtc=EXCLUDED.is_join_vtc, vtc_member_id=EXCLUDED.vtc_member_id, vtc_id=EXCLUDED.vtc_id,
		vtc_name=EXCLUDED.vtc_name, vtc_role=EXCLUDED.vtc_role, vtc_join_time=EXCLUDED.vtc_join_time,
		is_ban=EXCLUDED.is_ban, ban_until=EXCLUDED.ban_until, ban_count=EXCLUDED.ban_count,
		ban_reason=EXCLUDED.ban_reason, ban_reason_zh=EXCLUDED.ban_reason_zh, ban_hide=EXCLUDED.ban_hide,
		is_sponsor=EXCLUDED.is_sponsor, sponsor_amount=EXCLUDED.sponsor_amount,
		sponsor_cumulative_amount=EXCLUDED.sponsor_cumulative_amount, sponsor_level_color=EXCLUDED.sponsor_level_color,
		sponsor_hide=EXCLUDED.sponsor_hide, update_time=EXCLUDED.update_time`,
		p.TmpID, p.Name, p.AvatarURL, p.SmallAvatarURL, p.RegisterTime, p.SteamID, p.GroupName, p.GroupColor,
		p.IsJoinVTC, p.VTCMemberID, p.VTCID, p.VTCName, p.VTCRole, p.VTCJoinTime, p.IsBan, p.BanUntil,
		p.BanCount, p.BanReason, p.BanReasonZH, p.BanHide, p.IsSponsor, p.SponsorAmount,
		p.SponsorCumulativeAmount, p.SponsorLevelColor, p.SponsorHide, p.UpdateTime)
	if err != nil {
		return fmt.Errorf("upsert player: %w", err)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM game_player_vtc_history WHERE tmp_id=$1", p.TmpID); err != nil {
		return err
	}
	for _, history := range p.VTCHistory {
		if _, err := tx.Exec(ctx, `INSERT INTO game_player_vtc_history (tmp_id,vtc_id,vtc_name,join_date,quit_date)
			VALUES ($1,$2,$3,$4,$5)`, p.TmpID, history.VTCID, history.VTCName, history.JoinDate, history.QuitDate); err != nil {
			return fmt.Errorf("insert VTC history: %w", err)
		}
	}
	return tx.Commit(ctx)
}

func (r *Repository) VTCHistory(ctx context.Context, tmpID int) ([]models.VTCHistory, error) {
	rows, err := r.Pool.Query(ctx, `SELECT vtc_id,COALESCE(vtc_name,''),join_date,quit_date
		FROM game_player_vtc_history WHERE tmp_id=$1 ORDER BY join_date DESC NULLS LAST`, tmpID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]models.VTCHistory, 0)
	for rows.Next() {
		var item models.VTCHistory
		if err := rows.Scan(&item.VTCID, &item.VTCName, &item.JoinDate, &item.QuitDate); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *Repository) Mileage(ctx context.Context, tmpID int) (*models.PlayerMileage, error) {
	items, err := r.Mileages(ctx, []int{tmpID})
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

func (r *Repository) Mileages(ctx context.Context, tmpIDs []int) ([]models.PlayerMileage, error) {
	if len(tmpIDs) == 0 {
		return []models.PlayerMileage{}, nil
	}
	rows, err := r.Pool.Query(ctx, `SELECT tmp_id,tmp_name,COALESCE(server_id,0),COALESCE(axis_x,0),COALESCE(axis_y,0),
		COALESCE(heading,0),distance,today_distance,update_time FROM game_player_mileage WHERE tmp_id=ANY($1)`, tmpIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]models.PlayerMileage, 0)
	for rows.Next() {
		var item models.PlayerMileage
		if err := rows.Scan(&item.TmpID, &item.TmpName, &item.ServerID, &item.AxisX, &item.AxisY,
			&item.Heading, &item.Distance, &item.TodayDistance, &item.LastOnlineTime); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *Repository) Rankings(ctx context.Context, rankingType, limit, tmpID int) ([]models.MileageRanking, error) {
	column := "distance"
	if rankingType == 2 {
		column = "today_distance"
	}
	query := fmt.Sprintf(`SELECT tmp_id,tmp_name,%[1]s AS distance,ranking FROM (
		SELECT tmp_id,tmp_name,%[1]s,ROW_NUMBER() OVER (ORDER BY %[1]s DESC,tmp_id ASC) AS ranking
		FROM game_player_mileage WHERE %[1]s>0) ranked`, column)
	args := []any{}
	if tmpID > 0 {
		query += " WHERE tmp_id=$1"
		args = append(args, tmpID)
	} else {
		query += " ORDER BY distance DESC,tmp_id ASC LIMIT $1"
		args = append(args, limit)
	}
	rows, err := r.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]models.MileageRanking, 0)
	for rows.Next() {
		var item models.MileageRanking
		if err := rows.Scan(&item.TmpID, &item.TmpName, &item.Distance, &item.Ranking); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *Repository) ResetTodayMileage(ctx context.Context) error {
	_, err := r.Pool.Exec(ctx, "UPDATE game_player_mileage SET today_distance=0 WHERE today_distance<>0")
	return err
}

func (r *Repository) CleanupHistory(ctx context.Context, retention time.Duration) error {
	cutoff := time.Now().Add(-retention)
	if _, err := r.Pool.Exec(ctx, "DELETE FROM game_online_player_history WHERE update_time<$1", cutoff); err != nil {
		return err
	}
	_, err := r.Pool.Exec(ctx, "DELETE FROM game_server_history WHERE update_time<$1", cutoff)
	return err
}
