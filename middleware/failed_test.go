// What a middleware says of a failed lookup and of a missing key.

package middleware_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	internetdata "github.com/internetdata/sdk-go/v3"
	"github.com/internetdata/sdk-go/v3/middleware"
)

type logLine struct{ level, msg string }

// A slog handler that keeps each line's level and message.
type journal struct {
	mu    sync.Mutex
	lines []logLine
}

func (j *journal) Enabled(context.Context, slog.Level) bool { return true }

func (j *journal) Handle(_ context.Context, record slog.Record) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	msg := record.Message
	record.Attrs(func(a slog.Attr) bool { msg += " " + a.String(); return true })
	j.lines = append(j.lines, logLine{level: record.Level.String(), msg: msg})
	return nil
}

func (j *journal) WithAttrs([]slog.Attr) slog.Handler { return j }

func (j *journal) WithGroup(string) slog.Handler { return j }

func (j *journal) seen() []logLine {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Clone(j.lines)
}

type failureCase struct {
	Name    string            `json:"name"`
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    map[string]string `json:"body"`
	Log     *struct {
		Level string `json:"level"`
		Names string `json:"names"`
		Per   int    `json:"atMostPerSeconds"`
	} `json:"log"`
}

type failureCorpus struct {
	Middleware struct {
		FailedLookups struct {
			Why       string          `json:"why"`
			Condition json.RawMessage `json:"condition"`
			Cases     []failureCase   `json:"cases"`
			Expect    struct {
				FailOpen struct {
					Passes   bool `json:"passes"`
					Attached bool `json:"attached"`
				} `json:"failOpen"`
				FailClosed struct {
					Passes bool `json:"passes"`
				} `json:"failClosed"`
			} `json:"expect"`
		} `json:"failedLookups"`
		NoKey struct {
			Keys     []*string `json:"keys"`
			Warnings int       `json:"warnings"`
			Names    string    `json:"names"`
		} `json:"noKey"`
		LongAgent struct {
			IP        string          `json:"ip"`
			Condition json.RawMessage `json:"condition"`
			Agents    []struct {
				Prefix    string `json:"prefix"`
				Repeat    string `json:"repeat"`
				Times     int    `json:"times"`
				SentBytes int    `json:"sentBytes"`
			} `json:"agents"`
			Expect struct {
				Blocked  bool `json:"blocked"`
				Requests int  `json:"requests"`
			} `json:"expect"`
		} `json:"longAgent"`
	} `json:"middleware"`
}

func failures(t *testing.T) failureCorpus {
	t.Helper()
	var data failureCorpus
	if err := json.Unmarshal(readCorpus(t), &data); err != nil {
		t.Fatalf("parsing the corpus: %v", err)
	}
	if len(data.Middleware.FailedLookups.Cases) == 0 || len(data.Middleware.NoKey.Keys) == 0 ||
		len(data.Middleware.LongAgent.Agents) == 0 {
		t.Fatal("the corpus has no failedLookups, noKey or longAgent cases")
	}
	return data
}

// The lines a failed lookup logs, by the level and kind the corpus gives it.
func wantedLine(level, kind, outcome string) logLine {
	if kind == "bad_request" {
		return logLine{strings.ToUpper(level), "a lookup raised bad_request: it was answered with a 404, which " +
			"the API answers no address with, so requests are not being checked. This one was " + outcome +
			", with nothing attached. Check the base URL (logged at most once a minute)."}
	}
	if level == "error" {
		return logLine{"ERROR", "a lookup raised " + kind + ": the API refused this API key, so requests are " +
			"not being checked. This one was " + outcome + ", with nothing attached. Set a key that works " +
			"(logged at most once a minute)."}
	}
	return logLine{"WARN", "a lookup raised " + kind + ", so this request was " + outcome +
		" without being checked (logged at most once a minute)."}
}

func respond(w http.ResponseWriter, c failureCase) {
	for name, value := range c.Headers {
		w.Header().Set(name, value)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(c.Status)
	_ = json.NewEncoder(w).Encode(c.Body)
}

func TestCorpusAFailedLookupIsSaidOnceAMinute(t *testing.T) {
	data := failures(t).Middleware.FailedLookups
	for _, c := range data.Cases {
		for _, failClosed := range []bool{false, true} {
			t.Run(c.Name+map[bool]string{false: " fail open", true: " fail closed"}[failClosed], func(t *testing.T) {
				origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					respond(w, c)
				}))
				t.Cleanup(origin.Close)
				log := &journal{}
				core, err := middleware.New(middleware.Options[string]{
					APIKey:         "key",
					BaseURL:        origin.URL,
					BlockCondition: toConditions(t, data.Condition),
					FailClosed:     failClosed,
					Logger:         slog.New(log),
				}, selectorOf(publicIP))
				if err != nil {
					t.Fatalf("New: %v", err)
				}

				for range 5 {
					lookup, err := core.Evaluate(t.Context(), "request")
					if err != nil || lookup.Err == nil {
						t.Fatalf("Evaluate = %+v, %v, want a failed lookup", lookup, err)
					}
					if attached := lookup.Result != nil; attached != data.Expect.FailOpen.Attached {
						t.Errorf("attached = %v (%s)", attached, data.Why)
					}
					want := data.Expect.FailOpen.Passes
					if failClosed {
						want = data.Expect.FailClosed.Passes
					}
					if passes := !lookup.Blocked; passes != want {
						t.Errorf("passes = %v, want %v (%s)", passes, want, data.Why)
					}
				}

				var want []logLine
				if c.Log != nil {
					if c.Log.Per != 60 {
						t.Fatalf("atMostPerSeconds = %d, which this suite doesn't pin", c.Log.Per)
					}
					outcome := map[bool]string{false: "let through", true: "refused"}[failClosed]
					want = []logLine{wantedLine(c.Log.Level, c.Log.Names, outcome)}
				}
				if got := log.seen(); !slices.Equal(got, want) {
					t.Errorf("logged %q, want %q (%s)", got, want, data.Why)
				}
			})
		}
	}
}

// Each of the three clocks is its own, so one kind of failure never hides
// another, and two kinds on one clock are one line.
func TestEachSortOfFailureKeepsItsOwnClock(t *testing.T) {
	var mu sync.Mutex
	answers := []failureCase{
		{Status: 401}, {Status: 503}, {Status: 403}, {Status: 429, Headers: map[string]string{"Retry-After": "2"}},
		{Status: 429}, {Status: 401},
	}
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		respond(w, answers[0])
		answers = answers[1:]
	}))
	t.Cleanup(origin.Close)
	log := &journal{}
	core, err := middleware.New(middleware.Options[string]{
		APIKey: "key", BaseURL: origin.URL, Logger: slog.New(log),
	}, selectorOf(publicIP))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for range 6 {
		if lookup, err := core.Evaluate(t.Context(), "request"); err != nil || lookup.Err == nil {
			t.Fatalf("Evaluate = %+v, %v, want a failed lookup", lookup, err)
		}
	}
	got := log.seen()
	want := []logLine{
		wantedLine("error", "unauthorized", "let through"),
		wantedLine("warn", "server_error", "let through"),
	}
	if len(got) != 3 || !slices.Equal(got[:2], want) || got[2].level != "ERROR" ||
		!strings.Contains(got[2].msg, "quota_exceeded") {
		t.Errorf("logged %q, want the refused key, the server error and the spent quota once each", got)
	}
}

// The wrong base URL is on the refused key's clock, so the two are one line.
func TestAWrongBaseURLSharesTheRefusedKeysClock(t *testing.T) {
	var requests atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		status := http.StatusNotFound
		if requests.Add(1) > 1 {
			status = http.StatusUnauthorized
		}
		respond(w, failureCase{Status: status})
	}))
	t.Cleanup(origin.Close)
	log := &journal{}
	core, err := middleware.New(middleware.Options[string]{
		APIKey: "key", BaseURL: origin.URL, Logger: slog.New(log),
	}, selectorOf(publicIP))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for range 2 {
		if lookup, err := core.Evaluate(t.Context(), "request"); err != nil || lookup.Err == nil {
			t.Fatalf("Evaluate = %+v, %v, want a failed lookup", lookup, err)
		}
	}
	want := []logLine{wantedLine("error", "bad_request", "let through")}
	if got := log.seen(); !slices.Equal(got, want) {
		t.Errorf("logged %q, want %q", got, want)
	}
}

// A visitor behind a trusted header can write an IPv6 zone, and a gateway that
// decodes %2F may answer that path 404, so it says nothing of the base URL.
func TestA404ToAZonedAddressIsSaidNowhere(t *testing.T) {
	const address = "2606:4700:4700::1111"
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		respond(w, failureCase{Status: http.StatusNotFound})
	}))
	t.Cleanup(origin.Close)
	for _, failClosed := range []bool{false, true} {
		log := &journal{}
		core, err := middleware.New(middleware.Options[string]{
			APIKey: "key", BaseURL: origin.URL, FailClosed: failClosed, Logger: slog.New(log),
		}, func(ip string) string { return ip })
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		evaluate := func(ip string) {
			t.Helper()
			lookup, err := core.Evaluate(t.Context(), ip)
			var failed *internetdata.Error
			if err != nil || !errors.As(lookup.Err, &failed) || failed.StatusCode != http.StatusNotFound ||
				lookup.Blocked != failClosed {
				t.Fatalf("Evaluate(%q) = %+v, %v, want a 404 and blocked %v", ip, lookup, err, failClosed)
			}
		}

		evaluate(address + "%x/y")
		if got := log.seen(); len(got) != 0 {
			t.Errorf("a zoned address logged %q", got)
		}
		// Nor did it take the minute from the request that does show the fault.
		evaluate(address)
		outcome := map[bool]string{false: "let through", true: "refused"}[failClosed]
		want := []logLine{wantedLine("error", "bad_request", outcome)}
		if got := log.seen(); !slices.Equal(got, want) {
			t.Errorf("logged %q, want %q", got, want)
		}
	}
}

func TestAnUnreachableAPIIsAWarning(t *testing.T) {
	log := &journal{}
	core, err := middleware.New(middleware.Options[string]{
		APIKey: "key", BaseURL: "http://127.0.0.1:1", Logger: slog.New(log),
	}, selectorOf(publicIP))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := core.Evaluate(t.Context(), "request"); err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	want := []logLine{wantedLine("warn", "network", "let through")}
	if got := log.seen(); !slices.Equal(got, want) {
		t.Errorf("logged %q, want %q", got, want)
	}
}

// A visitor who goes away cancels their own lookup, and nothing of ours failed.
func TestAVisitorWhoLeavesIsNoFailureToSay(t *testing.T) {
	origin := serving(t, freeAnswer(t), nil)
	log := &journal{}
	core, err := middleware.New(middleware.Options[string]{
		APIKey: "key", BaseURL: origin.URL, Logger: slog.New(log),
	}, selectorOf(publicIP))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if lookup, err := core.Evaluate(gone, "request"); err != nil || lookup.Err == nil {
		t.Fatalf("Evaluate = %+v, %v, want a failed lookup", lookup, err)
	}
	if got := log.seen(); len(got) != 0 {
		t.Errorf("logged %q", got)
	}
}

func TestCorpusAMissingKeyIsSaidWhenTheMiddlewareIsBuilt(t *testing.T) {
	data := failures(t).Middleware.NoKey
	build := func(t *testing.T, options middleware.Options[string]) []logLine {
		t.Helper()
		log := &journal{}
		options.Logger = slog.New(log)
		if _, err := middleware.New(options, selectorOf(publicIP)); err != nil {
			t.Fatalf("New: %v", err)
		}
		return log.seen()
	}
	for _, key := range data.Keys {
		given := ""
		if key != nil {
			given = *key
		}
		got := build(t, middleware.Options[string]{APIKey: given})
		want := logLine{"WARN", "no API key is set, so addresses are looked up on the small quota this server's " +
			"own address has, with the basic fields alone. Pass APIKey, or a client of your own: " +
			"https://app.internetdata.io"}
		if len(got) != data.Warnings || got[0] != want || !strings.Contains(got[0].msg, data.Names) {
			t.Errorf("key %q: logged %q, want %q", given, got, want)
		}
	}
	if got := build(t, middleware.Options[string]{APIKey: "key"}); len(got) != 0 {
		t.Errorf("with a key: logged %q", got)
	}
	client, err := internetdata.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := build(t, middleware.Options[string]{Client: client}); len(got) != 0 {
		t.Errorf("with a client of the caller's: logged %q", got)
	}
}
