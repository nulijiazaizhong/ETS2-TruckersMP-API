package services

import (
	"context"
	"log/slog"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/cache"
	"golang.org/x/sync/singleflight"
)

func cachedResult[T any](ctx context.Context, store *cache.Cache, group *singleflight.Group, ttl time.Duration, key string, fetch func() (T, error)) (T, error) {
	var cached T
	if hit, err := store.GetJSON(ctx, key, &cached); err == nil && hit {
		return cached, nil
	}
	value, err, _ := group.Do(key, func() (any, error) {
		if hit, err := store.GetJSON(ctx, key, &cached); err == nil && hit {
			return cached, nil
		}
		result, err := fetch()
		if err != nil {
			return nil, err
		}
		if err := store.SetJSON(ctx, key, result, ttl); err != nil {
			slog.WarnContext(ctx, "cache write failed", "key", key, "error", err)
		}
		return result, nil
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return value.(T), nil
}
