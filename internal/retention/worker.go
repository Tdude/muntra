// Package retention ages out bot_events.
//
// Two stages, because the address and the row expire for different reasons.
//
//	scrub   after IPDays, bot_events.ip is set to NULL. The row stays, so the
//	        counts, the reverse-DNS name and the verification verdict are all
//	        preserved; only the raw address goes. This is the privacy stage:
//	        bot_events is a deliberate exception to Muntra's no-raw-IP rule
//	        (see schema/0006_bot_origins.sql) and an exception is easier to
//	        justify when it is also temporary.
//
//	delete  after RowDays, the row goes entirely. This is the growth stage:
//	        a crawled site accumulates bot rows forever otherwise, and
//	        "forever" is how a small table quietly becomes the biggest one.
//
// Keeping them separate means addresses can expire in weeks while the history
// of who crawled what survives for months.
//
// Either stage is disabled by setting its day count to 0.
//
// THIS PACKAGE MUST NEVER TOUCH bots_daily. That table is the permanent record
// (schema/0007_bots_daily.sql): daily per-family counts, with no addresses and
// no user agents, rolled up before these rows expire. Deleting bot_events is
// only acceptable because bots_daily already holds the numbers, which is what
// makes year-over-year comparison survive the deletion. Pruning it would turn
// a retention policy into data loss.
package retention

import (
	"context"
	"log/slog"
	"time"

	"github.com/Tdude/muntra/internal/store"
)

type Worker struct {
	pg       *store.Postgres
	interval time.Duration
	ipDays   int
	rowDays  int
}

func New(pg *store.Postgres, interval time.Duration, ipDays, rowDays int) *Worker {
	return &Worker{pg: pg, interval: interval, ipDays: ipDays, rowDays: rowDays}
}

// batchSize bounds how many rows one statement touches. Deleting a large
// backlog in a single statement would hold locks for as long as it takes;
// looping in batches keeps each statement short and lets other work interleave.
const batchSize = 5000

func (w *Worker) Run(ctx context.Context) {
	if w.ipDays <= 0 && w.rowDays <= 0 {
		slog.Info("retention: disabled")
		return
	}
	slog.Info("retention: enabled",
		"scrub_ip_after_days", w.ipDays,
		"delete_rows_after_days", w.rowDays,
		"interval", w.interval.String())

	// Run once shortly after boot so a misconfiguration shows up now rather
	// than at the first tick, but not instantly: startup is busy enough.
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			w.runOnce(ctx)
			timer.Reset(w.interval)
		}
	}
}

func (w *Worker) runOnce(ctx context.Context) {
	if w.ipDays > 0 {
		if n, err := w.scrubIPs(ctx); err != nil {
			slog.Error("retention: scrub failed", "err", err)
		} else if n > 0 {
			slog.Info("retention: scrubbed bot ip addresses", "rows", n, "older_than_days", w.ipDays)
		}
	}
	if w.rowDays > 0 {
		if n, err := w.deleteRows(ctx); err != nil {
			slog.Error("retention: delete failed", "err", err)
		} else if n > 0 {
			slog.Info("retention: deleted bot events", "rows", n, "older_than_days", w.rowDays)
		}
	}
}

// scrubIPs nulls the address on rows older than ipDays, leaving everything
// else intact.
func (w *Worker) scrubIPs(ctx context.Context) (int64, error) {
	cutoff := time.Now().UTC().AddDate(0, 0, -w.ipDays)
	const q = `
		UPDATE bot_events
		SET ip = NULL
		WHERE ctid IN (
			SELECT ctid FROM bot_events
			WHERE ip IS NOT NULL AND created_at < $1
			LIMIT $2
		)
	`
	return w.loop(ctx, q, cutoff)
}

// deleteRows removes rows older than rowDays.
func (w *Worker) deleteRows(ctx context.Context) (int64, error) {
	cutoff := time.Now().UTC().AddDate(0, 0, -w.rowDays)
	const q = `
		DELETE FROM bot_events
		WHERE ctid IN (
			SELECT ctid FROM bot_events
			WHERE created_at < $1
			LIMIT $2
		)
	`
	return w.loop(ctx, q, cutoff)
}

// loop runs a batched statement until it stops matching rows, so a large
// backlog drains over several statements instead of one long one.
func (w *Worker) loop(ctx context.Context, q string, cutoff time.Time) (int64, error) {
	var total int64
	for {
		tag, err := w.pg.Pool().Exec(ctx, q, cutoff, batchSize)
		if err != nil {
			return total, err
		}
		n := tag.RowsAffected()
		total += n
		if n < batchSize {
			return total, nil
		}
		// Yield between batches so a long drain cannot monopolise the pool.
		select {
		case <-ctx.Done():
			return total, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
