package repositories

import (
	"maps"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMergeRequestStats(t *testing.T) {
	hour := time.Date(2026, 12, 26, 1, 0, 0, 0, time.UTC)
	local := hour.In(time.FixedZone("UTC+8", 8*3600))
	batch := []StatRecord{
		{hour.Add(time.Hour), "/a", 2, 1, 15},
		{local.Add(59 * time.Minute), "/a", 2, 2, 10},
		{hour, "/b", 2, 1, 20},
		{hour, "/a", 4, 3, 25},
		{hour.Add(time.Nanosecond), "/a", 2, 1, 30},
		{hour, "/a", 2, 1, 40},
	}
	want := []StatRecord{
		{hour, "/a", 2, 4, 80},
		{hour, "/a", 4, 3, 25},
		{hour, "/b", 2, 1, 20},
		{hour.Add(time.Hour), "/a", 2, 1, 15},
	}
	original := slices.Clone(batch)
	if got := mergeRequestStats(batch); !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if !slices.Equal(batch, original) {
		t.Fatal("input batch changed")
	}
	slices.Reverse(batch)
	if got := mergeRequestStats(batch); !slices.Equal(got, want) {
		t.Fatalf("reversed batch: %+v", got)
	}
}

func newStatsTestRepository(t *testing.T) *Repository {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run the PostgreSQL test")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	cfg.ConnConfig.RuntimeParams["search_path"] = "pg_temp"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	repo := &Repository{Pool: pool}
	_, err = repo.Pool.Exec(ctx, `CREATE TEMP TABLE request_stat (LIKE public.request_stat INCLUDING ALL)`)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestStatSummary(t *testing.T) {
	repo := newStatsTestRepository(t)
	ctx := t.Context()
	since := time.Date(2026, 12, 26, 1, 0, 0, 0, time.UTC)
	endpoints, counts, err := repo.StatSummary(ctx, since)
	if err != nil {
		t.Fatal(err)
	}
	if endpoints == nil || counts == nil || len(endpoints) != 0 || len(counts) != 0 {
		t.Fatalf("expected empty array and map, got %#v %#v", endpoints, counts)
	}
	if err := repo.UpsertRequestStats(ctx, []StatRecord{
		{since.Add(-time.Hour), "/excluded", 5, 100, 900},
		{since, "/a", 2, 5, 41},
		{since, "/a", 4, 1, 9},
		{since, "/b", 3, 1, 5},
		{since.Add(time.Hour), "/b", 2, 2, 12},
		{since.Add(time.Hour), "/b", 5, 1, 11},
	}); err != nil {
		t.Fatal(err)
	}
	endpoints, counts, err = repo.StatSummary(ctx, since)
	if err != nil {
		t.Fatal(err)
	}
	want := []StatEndpointCount{{"/a", 6, 1, 8.3}, {"/b", 4, 1, 7}}
	if !slices.Equal(endpoints, want) || !maps.Equal(counts, map[int]int64{2: 7, 3: 1, 4: 1, 5: 1}) {
		t.Fatalf("endpoints=%+v statusCounts=%v", endpoints, counts)
	}
}

func TestUpsertRequestStats(t *testing.T) {
	repo := newStatsTestRepository(t)
	ctx := t.Context()
	hour := time.Date(2026, 12, 26, 1, 0, 0, 0, time.UTC)
	const path = "/api/v1/vtc/info"
	batch := []StatRecord{
		{hour, path, 2, 1, 10},
		{hour, path, 4, 1, 20},
		{hour, path, 2, 2, 30},
	}
	if err := repo.UpsertRequestStats(ctx, batch); err != nil {
		t.Fatalf("duplicate keys: %v", err)
	}
	batch[2].Hour = hour.Add(time.Nanosecond)
	if err := repo.UpsertRequestStats(ctx, batch); err != nil {
		t.Fatalf("sub-microsecond difference: %v", err)
	}
	var count, requests, totalMS int64
	err := repo.Pool.QueryRow(ctx, `SELECT count(*), sum(requests), sum(total_ms) FROM pg_temp.request_stat
		WHERE hour=$1 AND path=$2 AND status_class=2`, hour, path).Scan(&count, &requests, &totalMS)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || requests != 6 || totalMS != 80 {
		t.Fatalf("rows=%d requests=%d total_ms=%d", count, requests, totalMS)
	}
}
