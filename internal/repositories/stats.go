package repositories

import (
	"cmp"
	"context"
	"slices"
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

func mergeRequestStats(records []StatRecord) []StatRecord {
	type statKey struct {
		hour  time.Time
		path  string
		class int
	}
	index := make(map[statKey]int, len(records))
	merged := make([]StatRecord, 0, len(records))
	for _, item := range records {
		item.Hour = item.Hour.UTC().Truncate(time.Hour)
		key := statKey{item.Hour, item.Path, item.StatusClass}
		if i, ok := index[key]; ok {
			merged[i].Requests += item.Requests
			merged[i].TotalMS += item.TotalMS
			continue
		}
		index[key] = len(merged)
		merged = append(merged, item)
	}
	// 并发批次按相同的主键顺序获取行锁，降低死锁风险。
	slices.SortFunc(merged, func(a, b StatRecord) int {
		return cmp.Or(a.Hour.Compare(b.Hour), strings.Compare(a.Path, b.Path), cmp.Compare(a.StatusClass, b.StatusClass))
	})
	return merged
}

// UpsertRequestStats 按 UTC 小时、路径和状态类别累加请求数与总耗时。
func (r *Repository) UpsertRequestStats(ctx context.Context, records []StatRecord) error {
	if len(records) == 0 {
		return nil
	}
	records = mergeRequestStats(records)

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
		args = append(args, item.Hour, item.Path, item.StatusClass, item.Requests, item.TotalMS)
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

// StatSummary 在同一条 SQL 的快照中计算接口统计和状态分布。
func (r *Repository) StatSummary(ctx context.Context, since time.Time) ([]StatEndpointCount, map[int]int64, error) {
	rows, err := r.Pool.Query(ctx, `
		SELECT COALESCE(path, ''), status_class, SUM(requests),
			SUM(CASE WHEN status_class>=4 THEN requests ELSE 0 END),
			COALESCE(ROUND(SUM(total_ms)::numeric / NULLIF(SUM(requests),0), 1), 0)
		FROM request_stat WHERE hour>=$1
		GROUP BY GROUPING SETS ((path), (status_class))
		ORDER BY SUM(requests) DESC`, since)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	endpoints := make([]StatEndpointCount, 0)
	counts := make(map[int]int64)
	for rows.Next() {
		var item StatEndpointCount
		var class *int
		if err := rows.Scan(&item.Path, &class, &item.Requests, &item.Errors, &item.AvgMS); err != nil {
			return nil, nil, err
		}
		if class != nil {
			counts[*class] = item.Requests
		} else {
			endpoints = append(endpoints, item)
		}
	}
	return endpoints, counts, rows.Err()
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
