package services

import (
	"context"
	"log/slog"
	"time"
)

type Scheduler struct {
	sync *SyncService
	repo interface {
		ResetTodayMileage(context.Context) error
		CleanupHistory(context.Context, time.Duration) error
	}
	serverInterval  time.Duration
	mapInterval     time.Duration
	versionInterval time.Duration
	dlcInterval     time.Duration
}

func NewScheduler(sync *SyncService, repo interface {
	ResetTodayMileage(context.Context) error
	CleanupHistory(context.Context, time.Duration) error
}, serverInterval, mapInterval, versionInterval, dlcInterval time.Duration) *Scheduler {
	return &Scheduler{sync: sync, repo: repo, serverInterval: serverInterval, mapInterval: mapInterval, versionInterval: versionInterval, dlcInterval: dlcInterval}
}

func (s *Scheduler) Start(ctx context.Context) {
	go s.run(ctx, "servers", s.serverInterval, s.sync.Servers)
	go s.run(ctx, "map", s.mapInterval, s.sync.Map)
	go s.run(ctx, "version", s.versionInterval, s.sync.Version)
	go s.run(ctx, "dlc", s.dlcInterval, s.sync.DLC)
	go s.daily(ctx)
}

func (s *Scheduler) run(ctx context.Context, name string, interval time.Duration, job func(context.Context) error) {
	if interval <= 0 {
		return
	}
	s.execute(ctx, name, job)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.execute(ctx, name, job)
		}
	}
}

func (s *Scheduler) execute(ctx context.Context, name string, job func(context.Context) error) {
	started := time.Now()
	if err := job(ctx); err != nil && ctx.Err() == nil {
		slog.ErrorContext(ctx, "scheduled synchronization failed", "job", name, "error", err)
	}
	slog.DebugContext(ctx, "scheduled synchronization finished", "job", name, "duration", time.Since(started))
}

func (s *Scheduler) daily(ctx context.Context) {
	for {
		now := time.Now()
		next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			if err := s.repo.ResetTodayMileage(ctx); err != nil {
				slog.ErrorContext(ctx, "reset daily mileage failed", "error", err)
			}
			if err := s.repo.CleanupHistory(ctx, 30*24*time.Hour); err != nil {
				slog.ErrorContext(ctx, "cleanup history failed", "error", err)
			}
		}
	}
}
