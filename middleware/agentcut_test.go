// How much of a long User-Agent a middleware sends.

package middleware_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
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

// An answer to a lookup sent without the agent carries no verdict, as on a plan
// that serves none, so the lookup says which it was.
func TestAnAgentPastTheBoundIsSaidToBeWithheld(t *testing.T) {
	core := peerCore(t, &verdictOrigin{anyVerdict: "verified"}, nil, &warnings{})
	for i, want := range []bool{false, false, false, false, true, false} {
		n := i + 1
		if n == 6 {
			n = 1
		}
		if got := evaluate(t, core, crawlerPeer, crawlerAgent(n)).AgentWithheld; got != want {
			t.Errorf("request %d: AgentWithheld = %v, want %v", i+1, got, want)
		}
	}
}

func TestANameCutOffTheAgentIsSaidToBeWithheld(t *testing.T) {
	origin := &verdictOrigin{anyVerdict: "verified"}
	core := peerCore(t, origin, nil, &warnings{})
	long := strings.Repeat("a", 1100)
	for _, c := range []struct {
		why, peer, agent string
		want             bool
	}{
		{"the name after the cut", crawlerPeer, long + " Googlebot/2.1", true},
		// Past 16 KB the header is not read for a name, so one padded there counts.
		{"the name past what is read", crawlerPeer, strings.Repeat("a", 20_000) + " Googlebot/2.1", true},
		{"too long to read", crawlerPeer, strings.Repeat("a", 20_000), true},
		{"the name across the cut", crawlerPeer, long[:1020] + " Googlebot/2.1", true},
		{"the name before the cut", crawlerPeer, "Googlebot/2.1 " + long, false},
		{"a long browser agent", crawlerPeer, chrome + long, false},
		{"no agent", crawlerPeer, "", false},
		{"a private address", "10.0.0.7", long + " Googlebot/2.1", false},
	} {
		if got := evaluate(t, core, c.peer, c.agent).AgentWithheld; got != c.want {
			t.Errorf("%s: AgentWithheld = %v, want %v", c.why, got, c.want)
		}
	}
	if want := []bool{false, false, false, false, true, false, false}; !slices.Equal(origin.sent, want) {
		t.Errorf("sent an agent on %v, want %v", origin.sent, want)
	}
}

func TestAFailedLookupStillSaysItsAgentWasWithheld(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(origin.Close)
	core, err := middleware.New(middleware.Options[string]{
		APIKey: "key", BaseURL: origin.URL, AllowBots: true, Logger: slog.New(&journal{}),
	}, selectorOf(publicIP))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	lookup, err := core.EvaluateAgent(t.Context(), "request", strings.Repeat("a", 1100)+" Googlebot/2.1")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if lookup.Err == nil || !lookup.AgentWithheld {
		t.Errorf("Err = %v and AgentWithheld = %v, want an error and true", lookup.Err, lookup.AgentWithheld)
	}
}
