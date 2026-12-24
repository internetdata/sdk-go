// Asserts the middleware half of the shared conformance corpus, which every
// framework middleware in every language asserts. A behavior that drifts here
// fails here rather than surfacing as two adapters quietly disagreeing about
// the same answer.

package middleware_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	internetdata "github.com/internetdata/sdk-go/v3"
	"github.com/internetdata/sdk-go/v3/middleware"
)

// A failed lookup the middleware logs as quota_exceeded, which the corpus states
// for the capped answer and for the spent quota's 429 that replaced it.
type quotaCase struct {
	Why       string            `json:"why"`
	Status    int               `json:"status"`
	Headers   map[string]string `json:"headers"`
	Body      json.RawMessage   `json:"body"`
	Condition json.RawMessage   `json:"condition"`
	Expect    struct {
		FailOpen struct {
			Passes   bool `json:"passes"`
			Attached bool `json:"attached"`
		} `json:"failOpen"`
		FailClosed struct {
			Passes bool `json:"passes"`
		} `json:"failClosed"`
		Log struct {
			Level            string `json:"level"`
			Names            string `json:"names"`
			AtMostPerSeconds int    `json:"atMostPerSeconds"`
		} `json:"log"`
	} `json:"expect"`
}

type corpusData struct {
	CrawlerAgents struct {
		Terms    []string `json:"terms"`
		Crawlers []string `json:"crawlers"`
		Others   []string `json:"others"`
	} `json:"crawlerAgents"`
	IPv6Spellings []struct {
		Carries string   `json:"carries"`
		IPs     []string `json:"ips"`
	} `json:"ipv6Spellings"`
	Middleware struct {
		Conditions []struct {
			Name      string          `json:"name"`
			Why       string          `json:"why"`
			Bogon     string          `json:"bogon"`
			Body      json.RawMessage `json:"body"`
			Condition json.RawMessage `json:"condition"`
			Expect    struct {
				Blocked bool     `json:"blocked"`
				Missing []string `json:"missing"`
			} `json:"expect"`
		} `json:"conditions"`
		InvalidConditions []struct {
			Name      string          `json:"name"`
			Why       string          `json:"why"`
			Condition json.RawMessage `json:"condition"`
		} `json:"invalidConditions"`
		QuotaSpent   quotaCase `json:"quotaSpent"`
		BogonWarning struct {
			Why      string   `json:"why"`
			IPs      []string `json:"ips"`
			Warnings int      `json:"warnings"`
			Zoned    struct {
				IP    string `json:"ip"`
				Names string `json:"names"`
			} `json:"zoned"`
		} `json:"bogonWarning"`
	} `json:"middleware"`
}

// A middleware reading a visitor's address from a header, as the corpus's
// bogonWarning is served, with its warnings and lookups counted.
func headerCore(t *testing.T, logged *strings.Builder, requests *atomic.Int32) func(ip string) {
	t.Helper()
	selectors := middleware.BindSelectors(func(header http.Header) middleware.RequestView {
		return middleware.RequestView{Header: header.Get, FrameworkIP: func() string { return "" }}
	})
	core, err := middleware.New(middleware.Options[http.Header]{
		APIKey:         "key",
		BaseURL:        serving(t, freeAnswer(t), requests).URL,
		BlockCondition: middleware.Conditions{{"is_bot": true}},
		Logger:         slog.New(slog.NewTextHandler(logged, nil)),
	}, selectors.Header("X-Client-IP"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return func(ip string) {
		t.Helper()
		header := http.Header{}
		header.Set("X-Client-IP", ip)
		lookup, err := core.Evaluate(t.Context(), header)
		if err != nil || lookup.Err != nil || lookup.IP != ip {
			t.Fatalf("%q: Evaluate = %+v, %v", ip, lookup, err)
		}
	}
}

// A visitor can write a different private address into a header on every
// request, so the warning about one is once per middleware, naming the first,
// and leaves a warning of another kind to come out.
func TestCorpusTheBogonWarningIsOnceWhateverTheAddress(t *testing.T) {
	c := corpus(t).Middleware.BogonWarning
	if len(c.IPs) < 2 || c.Warnings != 1 {
		t.Fatalf("the corpus carries %+v, want several addresses and one warning", c)
	}
	var logged strings.Builder
	var requests atomic.Int32
	evaluate := headerCore(t, &logged, &requests)
	for _, ip := range c.IPs {
		evaluate(ip)
	}
	if got := strings.Count(logged.String(), "\n"); got != c.Warnings {
		t.Errorf("warned %d times for %d addresses, want %d (%s): %s", got, len(c.IPs), c.Warnings, c.Why, logged.String())
	}
	if first := logged.String(); !strings.Contains(first, "not a public address") || !strings.Contains(first, c.IPs[0]) {
		t.Errorf("warned %q, want the first address named as not a public address", first)
	}
	if got := requests.Load(); got != 0 {
		t.Errorf("the origin got %d requests, want none for a bogon", got)
	}
	evaluate(publicIP)
	if got := logged.String(); strings.Count(got, "\n") != c.Warnings+1 || !strings.Contains(got, "is_bot") {
		t.Errorf("warned %q, want the plan gap naming is_bot after the bogon warning", got)
	}
}

// Any text may follow a zone's %, and a visitor can write the header it is in.
func TestCorpusTheBogonWarningNamesTheAddressWithoutItsZone(t *testing.T) {
	zoned := corpus(t).Middleware.BogonWarning.Zoned
	if zoned.IP == "" || zoned.Names == "" {
		t.Fatal("no zoned bogonWarning in the corpus")
	}
	var logged strings.Builder
	var requests atomic.Int32
	headerCore(t, &logged, &requests)(zoned.IP)
	got := logged.String()
	if !strings.Contains(got, "as "+zoned.Names+", which is not a public address") {
		t.Errorf("warned %q, want the address named as %s", got, zoned.Names)
	}
	for _, part := range []string{"forged", "%", `\x1b`, "\x1b", "[2J"} {
		if strings.Contains(got, part) {
			t.Errorf("warned %q, which holds %q from the zone", got, part)
		}
	}
	if requests.Load() != 0 {
		t.Errorf("the origin got %d requests, want none for a bogon", requests.Load())
	}
}

// Twenty thousand different private addresses are one warning.
func TestTwentyThousandPrivateAddressesAreOneWarning(t *testing.T) {
	var logged strings.Builder
	var requests atomic.Int32
	evaluate := headerCore(t, &logged, &requests)
	for n := range 20_000 {
		evaluate(fmt.Sprintf("10.%d.%d.%d", n>>16, n>>8&0xff, n&0xff))
	}
	if got := strings.Count(logged.String(), "\n"); got != 1 {
		t.Errorf("warned %d times for 20000 private addresses, want once", got)
	}
}

func TestCorpusConditions(t *testing.T) {
	for _, c := range corpus(t).Middleware.Conditions {
		t.Run(c.Name, func(t *testing.T) {
			result := resultFor(t, c.Bogon, c.Body)
			conditions := toConditions(t, c.Condition)

			if got := middleware.Matches(conditions, result); got != c.Expect.Blocked {
				t.Errorf("Matches = %v, want %v (%s)", got, c.Expect.Blocked, c.Why)
			}
			missing := middleware.MissingMembers(conditions, result)
			slices.Sort(missing)
			want := slices.Clone(c.Expect.Missing)
			slices.Sort(want)
			if len(missing) != len(want) || !slices.Equal(missing, want) {
				t.Errorf("MissingMembers = %v, want %v (%s)", missing, want, c.Why)
			}
		})
	}
}

func TestCorpusRefusesAConditionThatConstrainsNothing(t *testing.T) {
	for _, c := range corpus(t).Middleware.InvalidConditions {
		t.Run(c.Name, func(t *testing.T) {
			if err := middleware.Validate(toConditions(t, c.Condition)); err == nil {
				t.Errorf("Validate accepted a condition that constrains nothing (%s)", c.Why)
			}
		})
	}
}

// An upper bound is met by a zero, so only it tells an absent member from its
// zero value: the basics carry no latitude and no resproxy, and no
// is_bot, which reads false.
func TestAnUpperBoundOnAMemberTheAnswerDoesNotCarryNeverMatches(t *testing.T) {
	body, err := json.Marshal(freeAnswer(t))
	if err != nil {
		t.Fatalf("marshalling the answer: %v", err)
	}
	result := resultFor(t, "", body)
	for _, condition := range []middleware.Conditions{
		{{"location": middleware.BlockCondition{"latitude": middleware.Lt(90)}}},
		{{"resproxy": middleware.BlockCondition{"hits": middleware.Lte(7)}}},
		{{"is_hosting": middleware.AnyOf(true, false)}},
		{{"is_bot": middleware.AnyOf(true, false)}},
	} {
		if middleware.Matches(condition, result) {
			t.Errorf("%v matched a member the answer does not carry", condition)
		}
	}
}

func resultFor(t *testing.T, bogon string, body json.RawMessage) *internetdata.Result {
	t.Helper()
	if bogon != "" {
		// Answered locally, so this needs no transport and pins the
		// synthesized shape rather than a fixture's idea of it.
		client, err := internetdata.New()
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		result, err := client.Lookup(t.Context(), bogon)
		if err != nil {
			t.Fatalf("Lookup(%q): %v", bogon, err)
		}
		return result
	}
	// Served and read by the client, since what an answer left out of a member
	// whose Go type is a bool is known to the decoder alone.
	var answer map[string]any
	if err := json.Unmarshal(body, &answer); err != nil {
		t.Fatalf("parsing the fixture body: %v", err)
	}
	client, err := internetdata.New(internetdata.WithBaseURL(serving(t, answer, nil).URL))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	result, err := client.Lookup(t.Context(), publicIP)
	if err != nil {
		t.Fatalf("Lookup: %v (the fixture body must be an answer the client reads)", err)
	}
	return result
}

// The corpus is language-neutral JSON, so a bound arrives as an object with
// gte/gt/lte/lt keys and an any-of as an array. Rebuilding them into the Go
// types here is what keeps the corpus readable by twelve languages instead of
// carrying one language's spelling.
func toConditions(t *testing.T, raw json.RawMessage) middleware.Conditions {
	t.Helper()
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("parsing the condition: %v", err)
	}
	if list, ok := value.([]any); ok {
		out := make(middleware.Conditions, 0, len(list))
		for _, entry := range list {
			out = append(out, toCondition(t, entry))
		}
		return out
	}
	return middleware.Conditions{toCondition(t, value)}
}

func toCondition(t *testing.T, value any) middleware.BlockCondition {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("a condition must be an object, got %T", value)
	}
	out := middleware.BlockCondition{}
	for key, entry := range object {
		out[key] = toValue(t, entry)
	}
	return out
}

var boundKeys = []string{"gte", "gt", "lte", "lt"}

func toValue(t *testing.T, value any) any {
	t.Helper()
	switch v := value.(type) {
	case []any:
		return middleware.AnyOf(v...)
	case map[string]any:
		if isBound(v) {
			bound := middleware.Bound{}
			for key, n := range v {
				switch key {
				case "gte":
					bound = bound.Gte(n.(float64))
				case "gt":
					bound = bound.Gt(n.(float64))
				case "lte":
					bound = bound.Lte(n.(float64))
				case "lt":
					bound = bound.Lt(n.(float64))
				}
			}
			return bound
		}
		return toCondition(t, v)
	default:
		return value
	}
}

func isBound(object map[string]any) bool {
	if len(object) == 0 {
		return false
	}
	for key := range object {
		if !slices.Contains(boundKeys, key) {
			return false
		}
	}
	return true
}

func corpus(t *testing.T) corpusData {
	t.Helper()
	var data corpusData
	if err := json.Unmarshal(readCorpus(t), &data); err != nil {
		t.Fatalf("parsing the corpus: %v", err)
	}
	if len(data.Middleware.Conditions) == 0 {
		t.Fatal("no middleware corpus in testdata/")
	}
	return data
}

func readCorpus(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../testdata/testdata.json")
	if err != nil {
		t.Fatalf("reading the corpus: %v", err)
	}
	return raw
}
