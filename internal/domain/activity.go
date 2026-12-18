package domain

import (
	"errors"
	"time"
)

// Each signal covers all of the preceding minute. The observed timestamp,
// never HTTP receipt time, advances the quiet interval.
const ActivityWindow = time.Minute

var ErrActivity = errors.New("invalid or stale activity observation")

type Activity struct {
	Generation                                 int64
	ObservedAt                                 time.Time
	Requests, InFlight, ActiveJobs, QueueDepth int64
}

func (a Activity) Valid() bool {
	return a.Generation > 0 && !a.ObservedAt.IsZero() && min(a.Requests, a.InFlight, a.ActiveJobs, a.QueueDepth) >= 0
}

// ObserveActivity returns the start of continuous confirmed inactivity and
// whether the last complete window crossed the configured sleep threshold.
// The first report after a gap starts a fresh interval with no backdating.
func (e Environment) ObserveActivity(a Activity, now time.Time) (*time.Time, bool, error) {
	if a.Generation != e.Generation {
		return nil, false, ErrStaleGeneration
	}
	if e.BuildState != "ready" || e.DesiredState != "Running" || e.Phase != "Ready" || e.SleepAfterSeconds <= 0 || !e.ExpiresAt.After(now) {
		return nil, false, ErrInvalidTransition
	}
	if !a.Valid() || a.ObservedAt.After(now) || now.Sub(a.ObservedAt) > ActivityWindow ||
		e.ActivityObservedAt != nil && a.ObservedAt.Before(*e.ActivityObservedAt) {
		return nil, false, ErrActivity
	}
	if max(a.Requests, a.InFlight, a.ActiveJobs, a.QueueDepth) > 0 {
		return nil, false, nil
	}
	if e.ActivityObservedAt != nil && a.ObservedAt.Equal(*e.ActivityObservedAt) {
		// A repeated quiet sample cannot overwrite evidence of work or advance time.
		return e.IdleSince, false, nil
	}
	start := a.ObservedAt.UTC()
	if e.IdleSince != nil && e.ActivityObservedAt != nil && a.ObservedAt.Sub(*e.ActivityObservedAt) <= ActivityWindow {
		start = *e.IdleSince
	}
	return &start, a.ObservedAt.Sub(start) >= time.Duration(e.SleepAfterSeconds)*time.Second, nil
}
