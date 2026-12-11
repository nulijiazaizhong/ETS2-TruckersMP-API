package repositories

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// StatRecord 是统计中间件批量上报的一条聚合记录。
type StatRecord struct {
	Hour        time.Time
	Path        string
	StatusClass int
	Requests    int64
	TotalMS     int64
}

// UpsertRequestStats 按 小时+路径+状态类别 累加写入聚合统计。
func (r *Repository) UpsertRequestStats(ctx context.Context, records []StatRecord) error {
	if len(records) == 0 {
		return nil
	}
	// 先按 小时+路径+状态类别 合并批次内的重复项：
	// PostgreSQL 的 INSERT ... ON CONFLICT 不允许同一语句影响同一行两次。
	type aggKey struct {
		hour time.Time
		path string
		class int
	}
	agg := make(map[aggKey]*StatRecord, len(records))
	order := make([]aggKey, 0, len(records))
	for _, item := range records {
		key := aggKey{hour: item.Hour.UTC(), path: item.Path, class: item.StatusClass}
		if existing, ok := agg[key]; ok {
			existing.Requests += item.Requests
			existing.TotalMS += item.TotalMS
			continue
		}
		copyItem := item
		copyItem.Hour = key.hour
		agg[key] = &copyItem
		order = append(order, key)
	}
	merged := make([]StatRecord, 0, len(order))
	for _, key := range order {
		merged = append(merged, *agg[key])
	}
	records = merged

	var values strings.Builder
	args := make([]any, 0, len(records)*5)
	for i, item := range records {
		if i > 0 {
			values.WriteByte(',')
		}
		base := i*5 + 1
		values.WriteByte('(')
		for n := 0; n < 5; n++ {
			if n > 0 {
				values.WriteByte(',')
			}
			values.WriteByte('$')
			values.WriteString(strconv.Itoa(base + n))
		}
		values.WriteByte(')')
		args = append(args, item.Hour.UTC(), item.Path, item.StatusClass, item.Requests, item.TotalMS)
	}
	query := `INSERT INTO request_stat (hour,path,status_class,requests,total_ms) VALUES ` +
		values.String() + `
		ON CONFLICT (hour,path,status_class) DO UPDATE SET
			requests = request_stat.requests + EXCLUDED.requests,
			total_ms = request_stat.total_ms + EXCLUDED.total_ms`
	_, err := r.Pool.Exec(ctx, query, args...)
	return err
}

// RecentRequest 是一条最近请求明细。
type RecentRequest struct {
	RequestTime time.Time `json:"requestTime"`
	Method      string    `json:"method"`
	Path        string    `json:"path"`
	Status      int       `json:"status"`
	DurationMS  int       `json:"durationMs"`
	ClientIP    string    `json:"clientIp"`
	RequestID   string    `json:"requestId"`
}

// recentRequestKeep 是明细表保留的最大行数，超出后删除最旧记录。
const recentRequestKeep = 200

// InsertRecentRequest 写入一条明细并裁剪超出保留数量的旧记录。
func (r *Repository) InsertRecentRequest(ctx context.Context, item RecentRequest) error {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `
		INSERT INTO recent_request (request_time,method,path,status,duration_ms,client_ip,request_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		item.RequestTime, item.Method, item.Path, item.Status, item.DurationMS, item.ClientIP, item.RequestID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		DELETE FROM recent_request WHERE id <= (
			SELECT COALESCE(MAX(id),0) - $1 FROM recent_request)`, recentRequestKeep); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RecentRequests 返回最近请求明细（新到旧）。
func (r *Repository) RecentRequests(ctx context.Context, limit int) ([]RecentRequest, error) {
	if limit <= 0 || limit > recentRequestKeep {
		limit = 50
	}
	rows, err := r.Pool.Query(ctx, `
		SELECT request_time,method,path,status,duration_ms,client_ip,request_id
		FROM recent_request ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]RecentRequest, 0, limit)
	for rows.Next() {
		var item RecentRequest
		if err := rows.Scan(&item.RequestTime, &item.Method, &item.Path, &item.Status,
			&item.DurationMS, &item.ClientIP, &item.RequestID); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// StatEndpointCount 是单个接口的请求数、错误数与平均耗时（毫秒）。
type StatEndpointCount struct {
	Path     string  `json:"path"`
	Requests int64   `json:"requests"`
	Errors   int64   `json:"errors"`
	AvgMS    float64 `json:"avgMs"`
}

func (r *Repository) StatEndpointCounts(ctx context.Context, since time.Time) ([]StatEndpointCount, error) {
	rows, err := r.Pool.Query(ctx, `
		SELECT path,
			SUM(requests),
			SUM(CASE WHEN status_class>=4 THEN requests ELSE 0 END),
			ROUND(SUM(total_ms)::numeric / NULLIF(SUM(requests),0), 1)
		FROM request_stat WHERE hour>=$1 GROUP BY path ORDER BY SUM(requests) DESC`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]StatEndpointCount, 0)
	for rows.Next() {
		var item StatEndpointCount
		var avg *float64
		if err := rows.Scan(&item.Path, &item.Requests, &item.Errors, &avg); err != nil {
			return nil, err
		}
		if avg != nil {
			item.AvgMS = *avg
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// StatStatusCounts 返回状态类别（2/3/4/5）分布。
func (r *Repository) StatStatusCounts(ctx context.Context, since time.Time) (map[int]int64, error) {
	rows, err := r.Pool.Query(ctx, `
		SELECT status_class, SUM(requests) FROM request_stat WHERE hour>=$1 GROUP BY status_class`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[int]int64)
	for rows.Next() {
		var class int
		var count int64
		if err := rows.Scan(&class, &count); err != nil {
			return nil, err
		}
		result[class] = count
	}
	return result, rows.Err()
}

// StatHourlyPoint 是一个小时的请求量与错误量。
type StatHourlyPoint struct {
	Hour     time.Time `json:"hour"`
	Requests int64     `json:"requests"`
	Errors   int64     `json:"errors"`
}

func (r *Repository) StatHourlyTrend(ctx context.Context, since time.Time) ([]StatHourlyPoint, error) {
	rows, err := r.Pool.Query(ctx, `
		SELECT hour, SUM(requests),
			SUM(CASE WHEN status_class>=4 THEN requests ELSE 0 END)
		FROM request_stat WHERE hour>=$1 GROUP BY hour ORDER BY hour`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]StatHourlyPoint, 0)
	for rows.Next() {
		var point StatHourlyPoint
		if err := rows.Scan(&point.Hour, &point.Requests, &point.Errors); err != nil {
			return nil, err
		}
		result = append(result, point)
	}
	return result, rows.Err()
}
