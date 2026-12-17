package domain

import (
	"errors"
	"testing"
	"time"
)

func TestIdleRequiresContinuousCompleteObservations(t *testing.T) {
	start := time.Date(2026, 10, 13, 5, 10, 0, 0, time.UTC)
	e := Environment{Generation: 5, Phase: "Ready", BuildState: "ready", DesiredState: "Running", SleepAfterSeconds: 600, ExpiresAt: start.Add(time.Hour)}
	observe := func(offset time.Duration, a Activity) bool {
		t.Helper()
		a.Generation = e.Generation
		a.ObservedAt = start.Add(offset)
		since, due, err := e.ObserveActivity(a, a.ObservedAt.Add(3*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		e.IdleSince, e.ActivityObservedAt = since, &a.ObservedAt
		return due
	}
	for i := 0; i < 10; i++ {
		if observe(time.Duration(i)*time.Minute, Activity{}) {
			t.Fatal("slept early")
		}
	}
	if !observe(10*time.Minute, Activity{}) {
		t.Fatal("did not sleep at the threshold")
	}
	for i, a := range []Activity{{Requests: 1}, {InFlight: 1}, {ActiveJobs: 1}, {QueueDepth: 1}} {
		offset := time.Duration(11+i) * time.Minute
		if observe(offset, a) || e.IdleSince != nil || observe(offset, Activity{}) || e.IdleSince != nil {
			t.Fatalf("work did not clear the timer: %+v", a)
		}
		if observe(offset+time.Second, Activity{}) || e.IdleSince == nil {
			t.Fatal("first quiet observation must start a new window")
		}
	}
	if observe(26*time.Minute, Activity{}) || !e.IdleSince.Equal(start.Add(26*time.Minute)) {
		t.Fatal("an outage counted toward idleness")
	}
	now := start.Add(28 * time.Minute)
	for _, bad := range []Activity{{Generation: 5, ObservedAt: now.Add(time.Second)}, {Generation: 5, ObservedAt: now.Add(-61 * time.Second)}, {Generation: 5, ObservedAt: now, QueueDepth: -1}} {
		if _, _, err := e.ObserveActivity(bad, now); !errors.Is(err, ErrActivity) {
			t.Fatalf("bad input accepted: %v", err)
		}
	}
	if _, _, err := e.ObserveActivity(Activity{Generation: 4, ObservedAt: now}, now); !errors.Is(err, ErrStaleGeneration) {
		t.Fatal(err)
	}
	for _, phase := range []string{"Degraded", "Resetting", "Failed", "Waking", "Destroyed", "Sleeping"} {
		e.Phase = phase
		if _, _, err := e.ObserveActivity(Activity{Generation: 5, ObservedAt: now}, now); !errors.Is(err, ErrInvalidTransition) {
			t.Fatalf("accepted %s: %v", phase, err)
		}
	}
	e.Phase = "Ready"
	e.SleepAfterSeconds = 0
	if _, _, err := e.ObserveActivity(Activity{Generation: 5, ObservedAt: now}, now); !errors.Is(err, ErrInvalidTransition) {
		t.Fatal(err)
	}
}
