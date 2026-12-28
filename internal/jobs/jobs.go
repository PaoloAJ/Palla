// Package jobs runs Palla's periodic housekeeping.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"palla/internal/db"
	"palla/internal/gallery"
	"palla/internal/media"
)

const (
	abandonedAfter = 24 * time.Hour
	orphanAge      = time.Hour
	recheckBatch   = 50
	// maxAbandonedRounds bounds one run's work; the query returns 500 a round.
	maxAbandonedRounds = 20
)

// Report counts what one run did.
type Report struct {
	Abandoned int
	Sessions  int
	Orphans   int
	Restored  int
	Measured  int
}

// Runner runs the jobs once or on a timer.
type Runner struct {
	Q         *db.Queries
	Media     *media.Store
	Galleries *gallery.Service
	// Now defaults to time.Now.
	Now func() time.Time
	// Interval defaults to one hour.
	Interval time.Duration
	// FirstDelay is the wait before the first run; zero means one minute.
	FirstDelay time.Duration
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Run runs the jobs one minute after it starts and then every Interval, until
// ctx ends.
func (r *Runner) Run(ctx context.Context) {
	interval := r.Interval
	if interval <= 0 {
		interval = time.Hour
	}
	delay := r.FirstDelay
	if delay <= 0 {
		delay = time.Minute
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if ctx.Err() != nil {
			return
		}
		r.RunOnce(ctx)
		timer.Reset(interval)
	}
}

// RunOnce runs every job. A job that fails is logged and the others still
// run; the report holds what each managed to do.
func (r *Runner) RunOnce(ctx context.Context) Report {
	var rep Report
	step := func(name string, count *int, f func() (int, error)) {
		n, err := f()
		*count = n
		if err != nil {
			slog.Error("job failed", "job", name, "done", n, "err", err)
			return
		}
		slog.Info("job finished", "job", name, "count", n)
	}
	step("abandoned_uploads", &rep.Abandoned, func() (int, error) { return r.cleanAbandoned(ctx) })
	step("expired_sessions", &rep.Sessions, func() (int, error) {
		n, err := r.Q.DeleteExpiredSessions(ctx)
		return int(n), err
	})
	step("orphaned_copies", &rep.Orphans, func() (int, error) { return r.sweep(ctx) })
	step("recheck_missing", &rep.Restored, func() (int, error) {
		if r.Galleries == nil {
			return 0, nil
		}
		return r.Galleries.RecheckMissing(ctx, recheckBatch)
	})
	step("measure_copies", &rep.Measured, func() (int, error) { return r.measure(ctx) })
	return rep
}

// measure records the disk space of photos stored before Palla kept track.
func (r *Runner) measure(ctx context.Context) (int, error) {
	total := 0
	for {
		rows, err := r.Q.ListUnmeasuredPhotos(ctx)
		if err != nil {
			return total, err
		}
		for _, p := range rows {
			n, err := r.Media.PhotoBytes(p.GalleryID, p.ID)
			if err != nil {
				return total, fmt.Errorf("measure photo %s: %w", p.ID, err)
			}
			if err := r.Q.MeasurePhoto(ctx, db.MeasurePhotoParams{ID: p.ID, CopyBytes: n}); err != nil {
				return total, fmt.Errorf("measure photo %s: %w", p.ID, err)
			}
			total++
		}
		if len(rows) < 500 {
			return total, nil
		}
	}
}

// cleanAbandoned deletes photos still uploading after 24 hours, then their
// copies. The row goes first: a copy with no row is harmless, a row with no
// copy is not.
func (r *Runner) cleanAbandoned(ctx context.Context) (int, error) {
	cutoff := r.now().Add(-abandonedAfter)
	total := 0
	for range maxAbandonedRounds {
		rows, err := r.Q.ListAbandonedUploads(ctx, cutoff)
		if err != nil {
			return total, err
		}
		for _, p := range rows {
			n, err := r.Q.DeleteUploadingPhoto(ctx, p.ID)
			if err != nil {
				return total, fmt.Errorf("delete photo %s: %w", p.ID, err)
			}
			if n == 0 {
				continue // finished uploading since it was listed
			}
			total++
			if err := r.Media.RemovePhoto(p.GalleryID, p.ID); err != nil {
				slog.Error("remove abandoned copies", "photo", p.ID, "err", err)
			}
		}
		if len(rows) < 500 {
			break
		}
	}
	return total, nil
}

func (r *Runner) sweep(ctx context.Context) (int, error) {
	exists := func(kind string, id uuid.UUID) (bool, error) {
		switch kind {
		case "gallery":
			return r.Q.GalleryExists(ctx, id)
		case "photo":
			return r.Q.PhotoExists(ctx, id)
		}
		return true, errors.New("unknown kind " + kind) // unknown: never remove
	}
	return r.Media.SweepOrphans(ctx, r.now().Add(-orphanAge), exists)
}
