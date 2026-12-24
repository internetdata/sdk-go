// How much of a long User-Agent a middleware sends.

package middleware_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/internetdata/sdk-go/v3/middleware"
)

func TestCorpusALongAgentIsCutAndStillBlocked(t *testing.T) {
	data := failures(t).Middleware.LongAgent
	for _, c := range data.Agents {
		t.Run(c.Repeat, func(t *testing.T) {
			agent := c.Prefix + strings.Repeat(c.Repeat, c.Times)
			answer := freeAnswer(t)
			answer["ip"], answer["is_vpn"] = data.IP, true
			var mu sync.Mutex
			var sent []string
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				sent = append(sent, r.URL.Query().Get("user_agent"))
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(answer)
			}))
			t.Cleanup(origin.Close)
			core, err := middleware.New(middleware.Options[string]{
				APIKey:         "key",
				BaseURL:        origin.URL,
				BlockCondition: toConditions(t, data.Condition),
				AllowBots:      true,
				Logger:         slog.New(&journal{}),
			}, selectorOf(data.IP))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			lookup, err := core.EvaluateAgent(t.Context(), "request", agent)
			if err != nil {
				t.Fatalf("Evaluate: %v", err)
			}
			if lookup.Blocked != data.Expect.Blocked {
				t.Errorf("blocked = %v, want %v", lookup.Blocked, data.Expect.Blocked)
			}
			if len(sent) != data.Expect.Requests {
				t.Fatalf("sent %d requests, want %d", len(sent), data.Expect.Requests)
			}
			if sent[0] != agent[:c.SentBytes] {
				t.Errorf("sent an agent of %d bytes, want the first %d", len(sent[0]), c.SentBytes)
			}
		})
	}
}

// Bytes that are no UTF-8 are cut too, within a character's width of the bound.
func TestAnAgentThatIsNoUTF8IsCutNearTheBound(t *testing.T) {
	var sent string
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = r.URL.Query().Get("user_agent")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(origin.Close)
	core, err := middleware.New(middleware.Options[string]{
		APIKey: "key", BaseURL: origin.URL, AllowBots: true, Logger: slog.New(&journal{}),
	}, selectorOf(publicIP))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := core.EvaluateAgent(t.Context(), "request", "bot "+strings.Repeat("\x80", 3000)); err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if len(sent) < 1020 || len(sent) > 1024 {
		t.Errorf("sent %d bytes, want the first 1020 to 1024", len(sent))
	}
}
