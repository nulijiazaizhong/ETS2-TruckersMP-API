package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/cache"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/external"
	"golang.org/x/sync/singleflight"
)

type TranslationService struct {
	cache *cache.Cache
	ai    *external.AIClient
	baidu *external.BaiduClient
	ttl   time.Duration
	group singleflight.Group
}

func NewTranslationService(cacheStore *cache.Cache, ai *external.AIClient, baidu *external.BaiduClient, ttl time.Duration) *TranslationService {
	return &TranslationService{cache: cacheStore, ai: ai, baidu: baidu, ttl: ttl}
}

func (s *TranslationService) Translate(ctx context.Context, text string) (string, error) {
	digest := sha256.Sum256([]byte(text))
	key := "translation:" + hex.EncodeToString(digest[:])
	var cached string
	if hit, err := s.cache.GetJSON(ctx, key, &cached); err == nil && hit {
		return cached, nil
	}
	value, err, _ := s.group.Do(key, func() (any, error) {
		if hit, err := s.cache.GetJSON(ctx, key, &cached); err == nil && hit {
			return cached, nil
		}
		var errs []error
		if s.ai.Enabled() {
			translated, err := s.ai.Translate(ctx, text)
			if err == nil {
				s.store(ctx, key, translated)
				return translated, nil
			}
			errs = append(errs, err)
		}
		if s.baidu.Enabled() {
			translated, err := s.baidu.Translate(ctx, text)
			if err == nil {
				s.store(ctx, key, translated)
				return translated, nil
			}
			errs = append(errs, err)
		}
		return "", NewError(http.StatusOK, 10003, "翻译服务异常，请稍后重试", errors.Join(errs...))
	})
	if err != nil {
		return "", err
	}
	return value.(string), nil
}

func (s *TranslationService) store(ctx context.Context, key, value string) {
	if err := s.cache.SetJSON(ctx, key, value, s.ttl); err != nil {
		slog.WarnContext(ctx, "cache translation failed", "error", err)
	}
}
