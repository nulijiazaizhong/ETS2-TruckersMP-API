package repositories

import (
	"context"
	"errors"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	"github.com/jackc/pgx/v5"
)

func (r *Repository) DLCList(ctx context.Context) ([]models.DLC, error) {
	rows, err := r.Pool.Query(ctx, `SELECT app_id,name,COALESCE(type,0),COALESCE(description,''),COALESCE(header_image_url,''),
		COALESCE(background_image_url,''),original_price,final_price,discount,update_time FROM game_steam_dlc ORDER BY app_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]models.DLC, 0)
	for rows.Next() {
		var item models.DLC
		if err := rows.Scan(&item.AppID, &item.Name, &item.Type, &item.Description, &item.HeaderImageURL, &item.BackgroundImageURL, &item.OriginalPrice, &item.FinalPrice, &item.Discount, &item.UpdateTime); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *Repository) DLCUpdatedAt(ctx context.Context) (map[int]time.Time, error) {
	rows, err := r.Pool.Query(ctx, "SELECT app_id,update_time FROM game_steam_dlc")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[int]time.Time)
	for rows.Next() {
		var id int
		var updated time.Time
		if err := rows.Scan(&id, &updated); err != nil {
			return nil, err
		}
		result[id] = updated
	}
	return result, rows.Err()
}

func (r *Repository) SaveDLC(ctx context.Context, item *models.DLC) error {
	_, err := r.Pool.Exec(ctx, `INSERT INTO game_steam_dlc (app_id,name,type,description,header_image_url,background_image_url,
		original_price,final_price,discount,update_time) VALUES ($1,$2,COALESCE((SELECT type FROM game_dlc_category WHERE app_id=$1),NULLIF($3,0)),$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (app_id) DO UPDATE SET name=EXCLUDED.name,description=EXCLUDED.description,
		type=COALESCE((SELECT type FROM game_dlc_category WHERE app_id=EXCLUDED.app_id),game_steam_dlc.type,EXCLUDED.type),
		header_image_url=EXCLUDED.header_image_url,background_image_url=EXCLUDED.background_image_url,
		original_price=EXCLUDED.original_price,final_price=EXCLUDED.final_price,discount=EXCLUDED.discount,update_time=EXCLUDED.update_time`,
		item.AppID, item.Name, item.Type, item.Description, item.HeaderImageURL, item.BackgroundImageURL, item.OriginalPrice, item.FinalPrice, item.Discount, item.UpdateTime)
	return err
}

func (r *Repository) Version(ctx context.Context) (*models.TMPVersion, error) {
	var item models.TMPVersion
	err := r.Pool.QueryRow(ctx, `SELECT tmp_version,support_game_version,support_ats_game_version,
		official_game_version,official_ats_game_version FROM game_tmp_version LIMIT 1`).
		Scan(&item.TMPVersion, &item.SupportETS2GameVersion, &item.SupportATSGameVersion,
			&item.OfficialETS2GameVersion, &item.OfficialATSGameVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &item, err
}

func (r *Repository) SaveVersion(ctx context.Context, item *models.TMPVersion) error {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "DELETE FROM game_tmp_version"); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO game_tmp_version (tmp_version,support_game_version,support_ats_game_version,
		official_game_version,official_ats_game_version) VALUES ($1,$2,$3,$4,$5)`,
		item.TMPVersion, item.SupportETS2GameVersion, item.SupportATSGameVersion,
		item.OfficialETS2GameVersion, item.OfficialATSGameVersion)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
