package main

import (
	"context"
	"log/slog"
	"time"
)

const (
	// jobCheckInterval is how often the job checks whether a save is due, so a
	// schedule missed while the host was suspended is caught up promptly.
	jobCheckInterval = time.Minute
	// jobRetryGap throttles retries after a failed fetch.
	jobRetryGap = 5 * time.Minute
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

// Run saves one snapshot immediately, then again whenever the interval has
// elapsed, checked at least once a minute. Times are compared on the wall clock
// so a suspended host does not delay the next save.
func (j *persistenceJob) Run(ctx context.Context) {
	var lastSaved, failedAt time.Time

	attempt := func() {
		if j.update(ctx) {
			lastSaved = time.Now()
			failedAt = time.Time{}
		} else {
			failedAt = time.Now()
		}
	}

	attempt()

	check := jobCheckInterval
	if j.interval < check {
		check = j.interval
	}

	ticker := time.NewTicker(check)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := time.Now().Round(0)
			if !lastSaved.IsZero() && now.Sub(lastSaved.Round(0)) < j.interval {
				continue
			}
			// Only a failed attempt waits out the retry gap.
			if !failedAt.IsZero() && now.Sub(failedAt.Round(0)) < jobRetryGap {
				continue
			}
			attempt()
		}
	}
}

func (j *persistenceJob) update(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	coins, err := j.src.Fetch(ctx, j.ids)
	if err != nil {
		j.log.Warn("scheduled price fetch failed", "error", err)
		return false
	}

	if err := writePriceFile(j.path, coins, time.Now()); err != nil {
		j.log.Warn("could not write price data file", "path", j.path, "error", err)
		return false
	}

	j.log.Info("saved price snapshot", "path", j.path, "coins", len(coins))
	return true
}
