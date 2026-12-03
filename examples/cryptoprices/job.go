package main

import (
	"context"
	"log/slog"
	"time"
)

// persistenceJob refreshes the saved price data file on its own schedule,
// independently of the dashboard's live cache.
type persistenceJob struct {
	src      *priceSource
	ids      []string
	path     string
	interval time.Duration
	log      *slog.Logger
}

func newPersistenceJob(cfg config, src *priceSource, log *slog.Logger) *persistenceJob {
	return &persistenceJob{
		src:      src,
		ids:      cfg.coinIDs,
		path:     cfg.dataFile,
		interval: cfg.jobInterval,
		log:      log,
	}
}

// Run writes one snapshot immediately, then one per interval until ctx is done.
func (j *persistenceJob) Run(ctx context.Context) {
	j.update(ctx)

	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			j.update(ctx)
		}
	}
}

func (j *persistenceJob) update(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	coins, err := j.src.Fetch(ctx, j.ids)
	if err != nil {
		j.log.Warn("scheduled price fetch failed", "error", err)
		return
	}

	if err := writePriceFile(j.path, coins, time.Now()); err != nil {
		j.log.Warn("could not write price data file", "path", j.path, "error", err)
		return
	}

	j.log.Info("saved price snapshot", "path", j.path, "coins", len(coins))
}
