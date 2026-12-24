package middleware

import (
	"testing"
	"time"
)

func TestAWindowLetsOneCallThroughPerMinute(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	gate := &window{every: failureLogEvery, now: func() time.Time { return now }}
	steps := []struct {
		after time.Duration
		open  bool
	}{
		{0, true},
		{0, false},
		{59 * time.Second, false},
		{time.Second, true},
		{30 * time.Second, false},
		{30 * time.Second, true},
	}
	for _, step := range steps {
		now = now.Add(step.after)
		if got := gate.open(); got != step.open {
			t.Fatalf("%s after the last step: open = %v, want %v", step.after, got, step.open)
		}
	}
}
