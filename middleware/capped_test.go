// A capped answer is a failed lookup to a middleware: nothing attached, let
// through unless FailClosed, and one error-level log a minute naming
// quota_exceeded, however many requests fail open meanwhile.

package middleware_test

import (
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	internetdata "github.com/internetdata/sdk-go/v3"
	"github.com/internetdata/sdk-go/v3/middleware"
)

func cappedBody(t *testing.T) map[string]any {
	t.Helper()
	var data struct {
		Middleware struct {
			Capped struct {
				Body   map[string]any `json:"body"`
				Expect struct {
					Attached   bool   `json:"attached"`
					FailOpen   string `json:"failOpen"`
					FailClosed string `json:"failClosed"`
					Log        struct {
						Level            string `json:"level"`
						Names            string `json:"names"`
						AtMostPerSeconds int    `json:"atMostPerSeconds"`
					} `json:"log"`
				} `json:"expect"`
			} `json:"capped"`
		} `json:"middleware"`
	}
	if err := json.Unmarshal(readCorpus(t), &data); err != nil {
		t.Fatalf("parsing the corpus: %v", err)
	}
	capped := data.Middleware.Capped
	if capped.Body["cap_reached"] != true || capped.Expect.Attached || capped.Expect.FailOpen != "next" ||
		capped.Expect.FailClosed != "refuse" || capped.Expect.Log.Level != "error" ||
		capped.Expect.Log.Names != "quota_exceeded" || capped.Expect.Log.AtMostPerSeconds != 60 {
		t.Fatalf("the corpus's capped case is not the one this suite pins: %+v", capped)
	}
	return capped.Body
}

// A log that keeps its lines apart and is safe to write from the goroutines
// the lookups run on.
type lines struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

func (l *lines) errors() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var found []string
	for line := range strings.SplitSeq(l.text.String(), "\n") {
		if strings.Contains(line, "level=ERROR") {
			found = append(found, line)
		}
	}
	return found
}

func TestACappedLookupFailsOpenWithNothingAttachedAndLogsOncePerMinute(t *testing.T) {
	var requests atomic.Int32
	origin := serving(t, cappedBody(t), &requests)
	var log lines
	core, err := middleware.New(middleware.Options[string]{
		BaseURL:        origin.URL,
		BlockCondition: middleware.Conditions{{"location": middleware.BlockCondition{"country": "AT"}}},
		Logger:         slog.New(slog.NewTextHandler(&log, nil)),
	}, selectorOf(publicIP))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for range 5 {
		lookup, err := core.Evaluate(t.Context(), "request")
		if err != nil {
			t.Fatalf("Evaluate: %v", err)
		}
		var capped *internetdata.CappedError[internetdata.Result]
		if lookup.Result != nil || lookup.Blocked || !errors.As(lookup.Err, &capped) {
			t.Fatalf("Lookup = %+v, want nothing attached, not blocked, and the lookup's quota_exceeded", lookup)
		}
		var apiErr *internetdata.Error
		if !errors.As(lookup.Err, &apiErr) || apiErr.Kind != internetdata.KindQuotaExceeded {
			t.Errorf("Err = %v, want quota_exceeded", lookup.Err)
		}
	}
	got := log.errors()
	if len(got) != 1 || !strings.Contains(got[0], "quota_exceeded") {
		t.Errorf("logged %q, want one error-level line naming quota_exceeded", got)
	}
	if requests.Load() != 1 {
		t.Errorf("the origin got %d requests, want the one the cache then holds", requests.Load())
	}
}

func TestACappedLookupRefusesUnderFailClosed(t *testing.T) {
	origin := serving(t, cappedBody(t), nil)
	core, err := middleware.New(middleware.Options[string]{
		BaseURL:    origin.URL,
		FailClosed: true,
		Logger:     slog.New(slog.NewTextHandler(&lines{}, nil)),
	}, selectorOf(publicIP))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	lookup, err := core.Evaluate(t.Context(), "request")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if lookup.Result != nil || !lookup.Blocked || lookup.Err == nil {
		t.Errorf("Lookup = %+v, want nothing attached and blocked", lookup)
	}
}

// Another failure is not a capped answer, and says nothing at error level.
func TestAFailedLookupThatIsNotCappedLogsNothingAtErrorLevel(t *testing.T) {
	var log lines
	core, err := middleware.New(middleware.Options[string]{
		BaseURL: "http://127.0.0.1:1",
		Logger:  slog.New(slog.NewTextHandler(&log, nil)),
	}, selectorOf(publicIP))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	lookup, err := core.Evaluate(t.Context(), "request")
	if err != nil || lookup.Err == nil {
		t.Fatalf("Evaluate = %+v, %v, want a failed lookup", lookup, err)
	}
	if got := log.errors(); len(got) != 0 {
		t.Errorf("logged %q", got)
	}
}
