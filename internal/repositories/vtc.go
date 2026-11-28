package repositories

import (
	"context"
	"errors"
	"fmt"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	"github.com/jackc/pgx/v5"
)

func (r *Repository) VTC(ctx context.Context, id int) (*models.VTC, error) {
	var item models.VTC
	err := r.Pool.QueryRow(ctx, `SELECT vtc_id,name,level,COALESCE(owner_tmp_id,0),COALESCE(logo_url,''),
		COALESCE(cover_url,''),member_count,create_time,update_time FROM game_vtc WHERE vtc_id=$1`, id).Scan(
		&item.VTCID, &item.Name, &item.Level, &item.OwnerTmpID, &item.LogoURL, &item.CoverURL,
		&item.MemberCount, &item.CreateTime, &item.UpdateTime)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query VTC: %w", err)
	}
	return &item, nil
}

func (r *Repository) SaveVTC(ctx context.Context, item *models.VTC) error {
	_, err := r.Pool.Exec(ctx, `INSERT INTO game_vtc (vtc_id,name,level,owner_tmp_id,logo_url,cover_url,member_count,create_time,update_time)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (vtc_id) DO UPDATE SET name=EXCLUDED.name,
		level=EXCLUDED.level,owner_tmp_id=EXCLUDED.owner_tmp_id,logo_url=EXCLUDED.logo_url,cover_url=EXCLUDED.cover_url,
		member_count=EXCLUDED.member_count,create_time=EXCLUDED.create_time,update_time=EXCLUDED.update_time`,
		item.VTCID, item.Name, item.Level, item.OwnerTmpID, item.LogoURL, item.CoverURL, item.MemberCount, item.CreateTime, item.UpdateTime)
	return err
}
