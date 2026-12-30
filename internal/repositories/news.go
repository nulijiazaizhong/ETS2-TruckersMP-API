package repositories

import (
	"context"
	"encoding/json"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
)

// NewsList 按发布时间倒序返回资讯；source 为空时返回全部，limit<=0 不限制。
func (r *Repository) NewsList(ctx context.Context, source string, limit int) ([]models.NewsItem, error) {
	base := `SELECT id,slug,source,source_name,title,description,content,image,link,article_url,share_url,published_at,author,categories
		FROM news_article`
	var query string
	var args []any
	if source != "" && limit > 0 {
		query = base + ` WHERE source=$1 ORDER BY published_at DESC LIMIT $2::int`
		args = []any{source, limit}
	} else if source != "" {
		query = base + ` WHERE source=$1 ORDER BY published_at DESC`
		args = []any{source}
	} else if limit > 0 {
		query = base + ` ORDER BY published_at DESC LIMIT $1::int`
		args = []any{limit}
	} else {
		query = base + ` ORDER BY published_at DESC`
	}
	rows, err := r.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]models.NewsItem, 0)
	for rows.Next() {
		var (
			item       models.NewsItem
			categories []byte
		)
		if err := rows.Scan(&item.ID, &item.Slug, &item.Source, &item.SourceName, &item.Title, &item.Description,
			&item.Content, &item.Image, &item.Link, &item.ArticleURL, &item.ShareURL, &item.PublishedAt, &item.Author, &categories); err != nil {
			return nil, err
		}
		item.Categories = decodeNewsCategories(categories)
		result = append(result, item)
	}
	return result, rows.Err()
}

// NewsIDs 返回已入库的文章 ID，用于同步任务判断新旧。
func (r *Repository) NewsIDs(ctx context.Context) (map[string]bool, error) {
	rows, err := r.Pool.Query(ctx, `SELECT id FROM news_article`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		result[id] = true
	}
	return result, rows.Err()
}

// SaveNewsArticle 写入或更新一条资讯（幂等 UPSERT）。
func (r *Repository) SaveNewsArticle(ctx context.Context, item models.NewsItem) error {
	categories, err := json.Marshal(item.Categories)
	if err != nil {
		categories = []byte(`[]`)
	}
	if len(categories) == 0 {
		categories = []byte(`[]`)
	}
	_, err = r.Pool.Exec(ctx, `INSERT INTO news_article
		(id,slug,source,source_name,title,description,content,image,link,article_url,share_url,published_at,author,categories,updated_at,cover_selected)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,now(),true)
		ON CONFLICT (id) DO UPDATE SET
		slug=EXCLUDED.slug,source_name=EXCLUDED.source_name,title=EXCLUDED.title,description=EXCLUDED.description,
		content=EXCLUDED.content,image=EXCLUDED.image,link=EXCLUDED.link,article_url=EXCLUDED.article_url,
		share_url=EXCLUDED.share_url,published_at=EXCLUDED.published_at,author=EXCLUDED.author,
		categories=EXCLUDED.categories,updated_at=now(),cover_selected=true`,
		item.ID, item.Slug, item.Source, item.SourceName, item.Title, item.Description, item.Content,
		item.Image, item.Link, item.ArticleURL, item.ShareURL, item.PublishedAt, item.Author, categories)
	return err
}

func (r *Repository) PendingSCSCovers(ctx context.Context) ([]models.NewsItem, error) {
	rows, err := r.Pool.Query(ctx, `SELECT id, image, content FROM news_article
		WHERE source='scs' AND NOT cover_selected ORDER BY published_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []models.NewsItem
	for rows.Next() {
		var item models.NewsItem
		if err := rows.Scan(&item.ID, &item.Image, &item.Content); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) UpdateSCSCover(ctx context.Context, id, image string) error {
	_, err := r.Pool.Exec(ctx, `UPDATE news_article SET image=$2, cover_selected=true, updated_at=now()
		WHERE id=$1 AND source='scs' AND NOT cover_selected`, id, image)
	return err
}

// NewsImageUpdate 描述一次图片地址回填。
type NewsImageUpdate struct {
	ID      string
	Image   string
	Content string
}

// UpdateNewsArticleImages 回填文章封面与正文中的镜像后图片地址。
func (r *Repository) UpdateNewsArticleImages(ctx context.Context, update NewsImageUpdate) error {
	_, err := r.Pool.Exec(ctx, `UPDATE news_article SET image=$2, content=$3, updated_at=now() WHERE id=$1`,
		update.ID, update.Image, update.Content)
	return err
}

func decodeNewsCategories(data []byte) []string {
	if len(data) == 0 {
		return []string{}
	}
	var result []string
	if err := json.Unmarshal(data, &result); err != nil || result == nil {
		return []string{}
	}
	return result
}
