// Pins the client New builds when the caller passes none, which is how every
// framework README sets the middleware up.

package middleware_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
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

// Outside every bogon block, RFC 5737's documentation ranges included, so the
// lookup cannot be answered locally and has to reach the origin.
const publicIP = "9.9.9.9"

func selectorOf(ip string) middleware.IPSelector[string] {
	return func(string) string { return ip }
}

func TestNewStartsWithOnlyAnAPIKey(t *testing.T) {
	if _, err := middleware.New(middleware.Options[string]{APIKey: "key"}, selectorOf(publicIP)); err != nil {
		t.Fatalf("New with only an APIKey: %v", err)
	}
}

func TestNewStartsWithNoOptions(t *testing.T) {
	if _, err := middleware.New(middleware.Options[string]{}, selectorOf(publicIP)); err != nil {
		t.Fatalf("New with no options: %v", err)
	}
}

// Refused where it is set: every lookup would refuse it, and the middleware
// fail open on every request.
func TestNewRefusesANegativeRetryCount(t *testing.T) {
	retries := -1
	if _, err := middleware.New(middleware.Options[string]{Retries: &retries}, selectorOf(publicIP)); err == nil {
		t.Fatal("New took Retries of -1")
	}
	retries = 0
	if _, err := middleware.New(middleware.Options[string]{Retries: &retries}, selectorOf(publicIP)); err != nil {
		t.Fatalf("New with Retries of 0: %v", err)
	}
}

// A Bound with no bound set is no constraint, as a false and an empty AnyOf are
// none: held, it matched every answer carrying the member and blocked them all.
func TestNewRefusesAConditionWhoseOnlyTermIsAnEmptyBound(t *testing.T) {
	empty := middleware.Conditions{{"asn": middleware.BlockCondition{"asn": middleware.Bound{}}}}
	if _, err := middleware.New(middleware.Options[string]{BlockCondition: empty}, selectorOf(publicIP)); err == nil {
		t.Error("New took a condition whose only term is an empty Bound")
	}
	set := middleware.Conditions{{"asn": middleware.BlockCondition{"asn": middleware.Gt(0)}}}
	if _, err := middleware.New(middleware.Options[string]{BlockCondition: set}, selectorOf(publicIP)); err != nil {
		t.Errorf("New refused a condition holding a bound: %v", err)
	}
}

func TestNewSendsToTheBaseURL(t *testing.T) {
	var requests atomic.Int32
	origin := serving(t, freeAnswer(t), &requests)
	core, err := middleware.New(middleware.Options[string]{APIKey: "key", BaseURL: origin.URL}, selectorOf(publicIP))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	lookup, err := core.Evaluate(t.Context(), "request")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if lookup.Err != nil {
		t.Fatalf("lookup failed: %v", lookup.Err)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("the origin got %d requests, want 1", got)
	}
}

func TestNewRefusesABaseURLWithNoScheme(t *testing.T) {
	if _, err := middleware.New(middleware.Options[string]{BaseURL: "api.internetdata.io"}, selectorOf(publicIP)); err == nil {
		t.Error("New accepted a base URL with no scheme")
	}
}

// A bare mount attaches the record, and a country condition refuses on the
// basics, which every keyless lookup gets.
func TestACountryConditionBlocksOnTheBasicsAndAnotherCountryPasses(t *testing.T) {
	origin := serving(t, freeAnswer(t), nil)
	for country, blocked := range map[string]bool{"AT": true, "DE": false} {
		core, err := middleware.New(middleware.Options[string]{
			BaseURL:        origin.URL,
			BlockCondition: middleware.Conditions{{"location": middleware.BlockCondition{"country": country}}},
		}, selectorOf(publicIP))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		lookup, err := core.Evaluate(t.Context(), "request")
		if err != nil || lookup.Err != nil {
			t.Fatalf("Evaluate: %v, %v", err, lookup.Err)
		}
		if lookup.Result.Location.Country != "AT" || lookup.Result.Asn.Asn != 9009 {
			t.Errorf("attached %+v, want the basics about AS9009 in Austria", lookup.Result.Location)
		}
		if lookup.Blocked != blocked {
			t.Errorf("country %s: Blocked = %v, want %v", country, lookup.Blocked, blocked)
		}
	}
}

// location is on every plan and its city is not, so a city condition on
// the basics can never fire: it is reported by its path, not passed over because
// location itself was served.
func TestAPaidMemberInsideAnObjectEveryPlanGetsIsWarnedAboutByItsPath(t *testing.T) {
	origin := serving(t, freeAnswer(t), nil)
	var warnings strings.Builder
	core, err := middleware.New(middleware.Options[string]{
		BaseURL:        origin.URL,
		BlockCondition: middleware.Conditions{{"location": middleware.BlockCondition{"city": "Vienna"}}},
		Logger:         slog.New(slog.NewTextHandler(&warnings, nil)),
	}, selectorOf(publicIP))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	lookup, err := core.Evaluate(t.Context(), "request")
	if err != nil || lookup.Err != nil {
		t.Fatalf("Evaluate: %v, %v", err, lookup.Err)
	}
	if lookup.Blocked {
		t.Error("a member the answer does not carry blocked the request")
	}
	got := warnings.String()
	if strings.Count(got, "does not include") != 1 || !strings.Contains(got, "location.city") {
		t.Errorf("warned %q, want one warning naming location.city", got)
	}
}

// is_bot is a paid plan's: a bot condition blocks a bot's address on one, and
// in the basics, which carry no is_bot, it is reported once and blocks
// nothing, the attached IsBot being nil there.
func TestAnIsBotConditionBlocksABotsAddressAndIsReportedInTheBasics(t *testing.T) {
	for name, blocked := range map[string]bool{"paid-bot": true, "free-answer": false} {
		origin := serving(t, lookupBody(t, name), nil)
		var warnings strings.Builder
		core, err := middleware.New(middleware.Options[string]{
			BaseURL:        origin.URL,
			BlockCondition: middleware.Conditions{{"is_bot": true}},
			Logger:         slog.New(slog.NewTextHandler(&warnings, nil)),
		}, selectorOf(publicIP))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		lookup, err := core.Evaluate(t.Context(), "request")
		if err != nil || lookup.Err != nil {
			t.Fatalf("%s: Evaluate: %v, %v", name, err, lookup.Err)
		}
		if (lookup.Result.IsBot != nil) != blocked || internetdata.BoolValue(lookup.Result.IsBot) != blocked {
			t.Errorf("%s: attached IsBot = %v, want %v where the answer carries it and nil where it does not",
				name, lookup.Result.IsBot, blocked)
		}
		if lookup.Blocked != blocked {
			t.Errorf("%s: Blocked = %v, want %v", name, lookup.Blocked, blocked)
		}
		if warned := strings.Contains(warnings.String(), "is_bot"); warned == blocked {
			t.Errorf("%s: warned = %v (%q), want a warning naming is_bot in the basics alone", name, warned, warnings.String())
		}
	}
}

// is_ispproxy is a paid plan's, as is_dcproxy: a condition on it blocks an ISP
// proxy's address, one on its detail's confidence decides on the served string,
// and in the basics, which carry neither, each is reported once and blocks nothing.
func TestAnIsIspproxyConditionBlocksAnISPProxyAndIsReportedInTheBasics(t *testing.T) {
	for _, condition := range []middleware.BlockCondition{
		{"is_ispproxy": true},
		{"ispproxy": middleware.BlockCondition{"confidence": "medium"}},
	} {
		for name, blocked := range map[string]bool{"paid-every-detail": true, "free-answer": false} {
			origin := serving(t, lookupBody(t, name), nil)
			var warnings strings.Builder
			core, err := middleware.New(middleware.Options[string]{
				BaseURL:        origin.URL,
				BlockCondition: middleware.Conditions{condition},
				Logger:         slog.New(slog.NewTextHandler(&warnings, nil)),
			}, selectorOf(publicIP))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			lookup, err := core.Evaluate(t.Context(), "request")
			if err != nil || lookup.Err != nil {
				t.Fatalf("%s: Evaluate: %v, %v", name, err, lookup.Err)
			}
			if lookup.Blocked != blocked {
				t.Errorf("%v over %s: Blocked = %v, want %v", condition, name, lookup.Blocked, blocked)
			}
			if (lookup.Result.IsIspproxy != nil) != blocked || internetdata.BoolValue(lookup.Result.IsIspproxy) != blocked {
				t.Errorf("%s: attached IsIspproxy = %v, want %v where the answer carries it and nil where it does not",
					name, lookup.Result.IsIspproxy, blocked)
			}
			if warned := strings.Contains(warnings.String(), "ispproxy"); warned == blocked {
				t.Errorf("%v over %s: warned = %v (%q), want a warning naming the member in the basics alone",
					condition, name, warned, warnings.String())
			}
		}
	}
}

// is_place and place are a paid plan's: a condition on either blocks an address
// whose range serves a place, one on its category decides on the served string,
// and in the basics, which carry neither, each is reported once and blocks nothing.
func TestAnIsPlaceConditionBlocksAPlaceAndIsReportedInTheBasics(t *testing.T) {
	for _, condition := range []middleware.BlockCondition{
		{"is_place": true},
		{"place": middleware.BlockCondition{"category": "airport"}},
	} {
		for name, blocked := range map[string]bool{"paid-every-detail": true, "free-answer": false} {
			origin := serving(t, lookupBody(t, name), nil)
			var warnings strings.Builder
			core, err := middleware.New(middleware.Options[string]{
				BaseURL:        origin.URL,
				BlockCondition: middleware.Conditions{condition},
				Logger:         slog.New(slog.NewTextHandler(&warnings, nil)),
			}, selectorOf(publicIP))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			lookup, err := core.Evaluate(t.Context(), "request")
			if err != nil || lookup.Err != nil {
				t.Fatalf("%s: Evaluate: %v, %v", name, err, lookup.Err)
			}
			if lookup.Blocked != blocked {
				t.Errorf("%v over %s: Blocked = %v, want %v", condition, name, lookup.Blocked, blocked)
			}
			if (lookup.Result.IsPlace != nil) != blocked || internetdata.BoolValue(lookup.Result.IsPlace) != blocked {
				t.Errorf("%s: attached IsPlace = %v, want %v where the answer carries it and nil where it does not",
					name, lookup.Result.IsPlace, blocked)
			}
			if warned := strings.Contains(warnings.String(), "place"); warned == blocked {
				t.Errorf("%v over %s: warned = %v (%q), want a warning naming the member in the basics alone",
					condition, name, warned, warnings.String())
			}
		}
	}
}

// A Result built by hand was served in full, so each of the eight reads as the
// value it holds, and a bot condition decides on it.
func TestAResultBuiltByHandHasEveryMemberServed(t *testing.T) {
	bot := true
	result := &internetdata.Result{LookupResponse: internetdata.LookupResponse{IsBot: &bot}}
	conditions := middleware.Conditions{{"is_bot": true}}
	if !middleware.Matches(conditions, result) {
		t.Error("a hand-built bot did not match an is_bot condition")
	}
	if missing := middleware.MissingMembers(conditions, result); len(missing) != 0 {
		t.Errorf("MissingMembers = %v, want none", missing)
	}
}

// The AS's type is a paid plan's too, and is reported by its path.
func TestAnAsnTypeTheAnswerDoesNotCarryIsReportedByItsPath(t *testing.T) {
	body := lookupBody(t, "free-answer")
	asn := map[string]any{}
	for key, value := range body["asn"].(map[string]any) {
		if key != "type" {
			asn[key] = value
		}
	}
	body["asn"] = asn
	origin := serving(t, body, nil)
	core, err := middleware.New(middleware.Options[string]{
		BaseURL:        origin.URL,
		BlockCondition: middleware.Conditions{{"asn": middleware.BlockCondition{"type": middleware.AnyOf("hosting", "")}}},
		OnMissingField: middleware.MissingFieldError,
	}, selectorOf(publicIP))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := core.Evaluate(t.Context(), "request"); err == nil || !strings.Contains(err.Error(), "asn.type") {
		t.Errorf("Evaluate = %v, want an error naming asn.type", err)
	}
	client, err := internetdata.New(internetdata.WithBaseURL(origin.URL))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	result, err := client.Lookup(t.Context(), publicIP)
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if middleware.Matches(middleware.Conditions{{"asn": middleware.BlockCondition{"type": middleware.AnyOf("hosting", "")}}}, result) {
		t.Error("an AS type the answer does not carry matched its empty value")
	}
}

// The company and the abuse contact are a free key's full answers' or a paid
// plan's, so the basics carry neither, and a term inside either is reported by
// the object's name, never matches, and never panics, the attached Company and
// Abuse being nil. A term on the empty value ("" or the empty any-of) is the one
// that would match a member read as its zero value.
func TestACompanyOrAbuseTermOverAnAnswerWithoutTheObjectReportsTheObject(t *testing.T) {
	origin := serving(t, freeAnswer(t), nil)
	client, err := internetdata.New(internetdata.WithBaseURL(origin.URL))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	result, err := client.Lookup(t.Context(), publicIP)
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if result.Company != nil || result.Abuse != nil {
		t.Fatalf("Company %+v and Abuse %+v, want both nil", result.Company, result.Abuse)
	}
	for member, condition := range map[string]middleware.Conditions{
		"company": {{"company": middleware.BlockCondition{"type": "hosting"}}},
		"abuse":   {{"abuse": middleware.BlockCondition{"phone": middleware.Gte(0)}}},
	} {
		if missing := middleware.MissingMembers(condition, result); len(missing) != 1 || missing[0] != member {
			t.Errorf("%v: MissingMembers = %v, want [%s]", condition, missing, member)
		}
	}
	for _, condition := range []middleware.Conditions{
		{{"company": middleware.BlockCondition{"name": ""}}},
		{{"company": middleware.BlockCondition{"name": middleware.AnyOf("", "M247 LTD")}}},
		{{"company": middleware.BlockCondition{"domain": "", "type": "hosting"}}},
		{{"abuse": middleware.BlockCondition{"email": ""}}},
		{{"abuse": middleware.BlockCondition{"validated": true}}},
	} {
		if middleware.Matches(condition, result) {
			t.Errorf("%v matched an answer that carries no such object", condition)
		}
		var warnings strings.Builder
		core, err := middleware.New(middleware.Options[string]{
			BaseURL:        origin.URL,
			BlockCondition: condition,
			Logger:         slog.New(slog.NewTextHandler(&warnings, nil)),
		}, selectorOf(publicIP))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		lookup, err := core.Evaluate(t.Context(), "request")
		if err != nil || lookup.Err != nil || lookup.Blocked {
			t.Errorf("%v: Evaluate = %+v, %v; want the answer attached and not blocked", condition, lookup, err)
		}
		if !strings.Contains(warnings.String(), "company") && !strings.Contains(warnings.String(), "abuse") {
			t.Errorf("%v: warned %q, want the object named", condition, warnings.String())
		}
	}
}

// With the objects present a term inside them decides, and the terms the
// answer lacks inside them are reported by their path: company.type is a paid
// member of a company the answer holds, which no object-level report explains.
func TestACompanyTermOverAnAnswerThatCarriesTheObjectDecidesOnIt(t *testing.T) {
	body := freeAnswer(t)
	body["company"] = map[string]any{"name": "M247 LTD Vienna Infrastructure", "domain": "m247.ro"}
	body["abuse"] = map[string]any{"email": "abuse@m247.ro"}
	origin := serving(t, body, nil)
	client, err := internetdata.New(internetdata.WithBaseURL(origin.URL))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	result, err := client.Lookup(t.Context(), publicIP)
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	cases := []struct {
		condition middleware.Conditions
		blocked   bool
		missing   []string
	}{
		{middleware.Conditions{{"company": middleware.BlockCondition{"domain": "m247.ro"}}}, true, nil},
		{middleware.Conditions{{"company": middleware.BlockCondition{"name": "Other"}}}, false, nil},
		{middleware.Conditions{{"abuse": middleware.BlockCondition{"email": "abuse@m247.ro"}}}, true, nil},
		{middleware.Conditions{{"company": middleware.BlockCondition{"type": "hosting"}}}, false, []string{"company.type"}},
		{middleware.Conditions{{"abuse": middleware.BlockCondition{"phone": "1"}}}, false, []string{"abuse.phone"}},
	}
	for _, c := range cases {
		if got := middleware.Matches(c.condition, result); got != c.blocked {
			t.Errorf("%v: Matches = %v, want %v", c.condition, got, c.blocked)
		}
		if missing := middleware.MissingMembers(c.condition, result); !slices.Equal(missing, c.missing) {
			t.Errorf("%v: MissingMembers = %v, want %v", c.condition, missing, c.missing)
		}
	}
}

// The client refuses what is not an address before sending it, so a header that
// carried something else is a failed lookup like any other: let through.
func TestASelectorAnsweringSomethingThatIsNotAnAddressFailsOpen(t *testing.T) {
	var requests atomic.Int32
	origin := serving(t, freeAnswer(t), &requests)
	core, err := middleware.New(middleware.Options[string]{
		BaseURL:        origin.URL,
		BlockCondition: middleware.Conditions{{"is_vpn": true}},
	}, selectorOf("example.com"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	lookup, err := core.Evaluate(t.Context(), "request")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if lookup.Blocked || lookup.Err == nil {
		t.Errorf("Blocked = %v, Err = %v; want a failed lookup let through", lookup.Blocked, lookup.Err)
	}
	if got := requests.Load(); got != 0 {
		t.Errorf("the origin got %d requests, want none", got)
	}
}

// An origin answering every lookup with body about the address it was asked,
// counting the requests when given somewhere to.
func serving(t *testing.T, body map[string]any, requests *atomic.Int32) *httptest.Server {
	t.Helper()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests != nil {
			requests.Add(1)
		}
		answer := map[string]any{}
		for key, value := range body {
			answer[key] = value
		}
		answer["ip"] = strings.TrimPrefix(r.URL.Path, "/")
		w.Header().Set("Content-Type", "application/json")
		raw, _ := json.Marshal(answer)
		_, _ = io.WriteString(w, string(raw))
	}))
	t.Cleanup(origin.Close)
	return origin
}

// The corpus's answer in the basics, the free plan's: a served answer needs every
// member the spec requires, so {"ip": ...} alone is no answer here.
func freeAnswer(t *testing.T) map[string]any {
	t.Helper()
	return lookupBody(t, "free-answer")
}

// The body of the corpus's lookup case of that name.
func lookupBody(t *testing.T, name string) map[string]any {
	t.Helper()
	var data struct {
		Lookup []struct {
			Name string         `json:"name"`
			Body map[string]any `json:"body"`
		} `json:"lookup"`
	}
	if err := json.Unmarshal(readCorpus(t), &data); err != nil {
		t.Fatalf("parsing the corpus: %v", err)
	}
	for _, c := range data.Lookup {
		if c.Name == name {
			return c.Body
		}
	}
	t.Fatalf("no %s in the corpus's lookup cases", name)
	return nil
}

// Answers differ in which members they lack, and each is named once however
// they combine and however many requests lack them.
func TestEachMissingMemberIsNamedOnce(t *testing.T) {
	body := lookupBody(t, "paid-full-shape")
	// An empty vpn is a false flag's, with nothing to lack inside it.
	served := map[string]any{"vpn": map[string]any{}}
	var mu sync.Mutex
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := maps.Clone(body)
		answer["ip"] = strings.TrimPrefix(r.URL.Path, "/")
		if answer["ip"] == publicIP {
			mu.Lock()
			maps.Copy(answer, served)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(answer)
	}))
	t.Cleanup(origin.Close)
	var logged []string
	core, err := middleware.New(middleware.Options[string]{
		APIKey:  "key",
		BaseURL: origin.URL,
		BlockCondition: middleware.Conditions{
			{"location": middleware.BlockCondition{"first": 1, "second": 2}},
			{"vpn": middleware.BlockCondition{"third": 3}},
		},
		Logger: slog.New(recording{&logged}),
	}, func(address string) string { return address })
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for n, peer := range []string{publicIP, "9.9.9.10"} {
		for range 50 {
			if _, err := core.Evaluate(t.Context(), peer); err != nil {
				t.Fatalf("Evaluate: %v", err)
			}
		}
		if len(logged) != n+1 {
			t.Fatalf("after %s: warned %d times, want %d: %q", peer, len(logged), n+1, logged)
		}
	}
	if !strings.Contains(logged[0], "names location.first, location.second,") {
		t.Errorf("warned %q, want the two members the first answer lacks, sorted", logged[0])
	}
	if !strings.Contains(logged[1], "names vpn.third,") {
		t.Errorf("warned %q, want only the member not named before", logged[1])
	}
}

// The messages logged, kept as written.
type recording struct{ messages *[]string }

func (r recording) Enabled(context.Context, slog.Level) bool { return true }
func (r recording) WithAttrs([]slog.Attr) slog.Handler       { return r }
func (r recording) WithGroup(string) slog.Handler            { return r }
func (r recording) Handle(_ context.Context, record slog.Record) error {
	*r.messages = append(*r.messages, record.Message)
	return nil
}
