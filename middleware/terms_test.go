// A block condition's term types: what reads as a term, and what New refuses,
// naming the member, because it could not work as written: no answer would
// match it, or every number would.

package middleware_test

import (
	"encoding/json"
	"log/slog"
	"math"
	"strings"
	"testing"

	internetdata "github.com/internetdata/sdk-go/v3"
	"github.com/internetdata/sdk-go/v3/middleware"
)

// Every comparison with NaN is false and matchesBound rejects on a true one, so
// a NaN limit held for every answer carrying the member and blocked them all.
// A NaN equals nothing, so a plain one blocked nobody and said nothing.
func TestNewRefusesANumberTermThatCannotWorkAndNamesTheMember(t *testing.T) {
	nan := math.NaN()
	cases := map[string]any{
		"Gte with a NaN limit":           middleware.Gte(nan),
		"Gt with a NaN limit":            middleware.Gt(nan),
		"Lte with a NaN limit":           middleware.Lte(nan),
		"Lt with a NaN limit":            middleware.Lt(nan),
		"a range with a NaN floor":       middleware.Gte(nan).Lt(100000),
		"a range with a NaN ceil":        middleware.Gte(5).Lt(nan),
		"a NaN limit in AnyOf":           middleware.AnyOf(3, middleware.Gte(nan)),
		"a NaN limit in a nest":          middleware.AnyOf(3, middleware.AnyOf(middleware.Lt(nan))),
		"a NaN float64":                  nan,
		"a NaN float32":                  float32(nan),
		"a NaN float64 in AnyOf":         middleware.AnyOf(3, nan),
		"a Bound with no limit in AnyOf": middleware.AnyOf(middleware.Bound{}, 3),
	}
	for name, term := range cases {
		t.Run(name, func(t *testing.T) {
			conditions := map[string]middleware.Conditions{
				"alone":         {{"asn": middleware.BlockCondition{"asn": term}}},
				"beside a term": {{"is_vpn": true, "asn": middleware.BlockCondition{"asn": term}}},
				"second":        {{"is_vpn": true}, {"asn": middleware.BlockCondition{"asn": term}}},
			}
			for where, one := range conditions {
				err := middleware.Validate(one)
				if err == nil {
					t.Fatalf("%s: Validate took %T", where, term)
				}
				if !strings.Contains(err.Error(), "asn.asn") {
					t.Errorf("%s: the refusal %q does not name the member", where, err)
				}
				options := middleware.Options[string]{BlockCondition: one}
				if _, err := middleware.New(options, selectorOf(publicIP)); err == nil {
					t.Errorf("%s: New took %T", where, term)
				}
			}
		})
	}
}

func TestEveryNumberTermTheCoreReadsStillBuilds(t *testing.T) {
	for name, term := range map[string]any{
		"Gte":           middleware.Gte(5),
		"a range":       middleware.Gte(5).Lt(100000),
		"a number":      7,
		"a float":       float32(7),
		"AnyOf of both": middleware.AnyOf(middleware.Gte(5), 3),
	} {
		t.Run(name, func(t *testing.T) {
			conditions := middleware.Conditions{{"is_vpn": true, "asn": middleware.BlockCondition{"asn": term}}}
			options := middleware.Options[string]{BlockCondition: conditions}
			if _, err := middleware.New(options, selectorOf(publicIP)); err != nil {
				t.Errorf("New refused %T: %v", term, err)
			}
		})
	}
}

type confidenceLevel string

type asNumber int

type enabled bool

// The corpus's paid answer, read by the client, with a verdict on its agent.
func paidResult(t *testing.T) *internetdata.Result {
	t.Helper()
	answer := lookupBody(t, "paid-full-shape")
	answer["user_agent"] = map[string]any{"agent": "Googlebot", "kind": "bot", "verdict": "spoofed"}
	body, err := json.Marshal(answer)
	if err != nil {
		t.Fatalf("marshalling the answer: %v", err)
	}
	return resultFor(t, "", body)
}

func TestAListOfTermsIsAnyOfLikeAnyOf(t *testing.T) {
	result := paidResult(t)
	cases := []struct {
		name string
		term any
		want bool
	}{
		{"strings holding it", []string{"high", "medium"}, true},
		{"strings without it", []string{"low", "medium"}, false},
		{"strings in another case", []string{"LOW", "High"}, true},
		{"any holding it", []any{"low", "high"}, true},
		{"any without it", []any{"low"}, false},
		{"an array holding it", [2]string{"medium", "high"}, true},
		{"a named string slice", []confidenceLevel{"high"}, true},
		{"a named string", confidenceLevel("HIGH"), true},
		{"a named string not held", confidenceLevel("low"), false},
		{"AnyOf", middleware.AnyOf("high", "medium"), true},
		{"a slice in a slice", []any{[]string{"low"}, []string{"high"}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conditions := middleware.Conditions{{"vpn": middleware.BlockCondition{"confidence": tc.term}}}
			if err := middleware.Validate(conditions); err != nil {
				t.Fatalf("Validate refused %T: %v", tc.term, err)
			}
			if got := middleware.Matches(conditions, result); got != tc.want {
				t.Errorf("Matches = %v, want %v", got, tc.want)
			}
			if missing := middleware.MissingMembers(conditions, result); len(missing) != 0 {
				t.Errorf("MissingMembers = %v, want none", missing)
			}
		})
	}
}

func TestANumberTermIsComparedWhateverItsType(t *testing.T) {
	result := paidResult(t)
	for name, term := range map[string]any{
		"an int":          9009,
		"a float":         9009.0,
		"a named int":     asNumber(9009),
		"a list of ints":  []int{5, 9009},
		"a list of mixed": []any{5.5, 9009},
	} {
		t.Run(name, func(t *testing.T) {
			conditions := middleware.Conditions{{"asn": middleware.BlockCondition{"asn": term}}}
			if err := middleware.Validate(conditions); err != nil {
				t.Fatalf("Validate refused %T: %v", term, err)
			}
			if !middleware.Matches(conditions, result) {
				t.Errorf("AS 9009 did not match %v", term)
			}
		})
	}
}

// The SDK's own constant is a defined string type, so a condition written with
// it is the first thing a caller reaches for.
func TestTheSDKsVerdictConstantIsATerm(t *testing.T) {
	result := paidResult(t)
	conditions := middleware.Conditions{
		{"user_agent": middleware.BlockCondition{"verdict": internetdata.VerdictSpoofed}},
	}
	if err := middleware.Validate(conditions); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !middleware.Matches(conditions, result) {
		t.Error("a spoofed verdict did not match VerdictSpoofed")
	}
	other := middleware.Conditions{
		{"user_agent": middleware.BlockCondition{"verdict": internetdata.VerdictVerified}},
	}
	if middleware.Matches(other, result) {
		t.Error("a spoofed verdict matched VerdictVerified")
	}
}

func TestATermNoAnswerCouldMatchIsRefusedWhereTheConditionIsBuilt(t *testing.T) {
	high := "high"
	cases := map[string]any{
		"a pointer":                   &high,
		"a nil pointer":               (*string)(nil),
		"a pointer to a Bound":        &middleware.Bound{},
		"a plain map":                 map[string]any{"provider": "nordvpn"},
		"a struct":                    struct{ Confidence string }{"high"},
		"a function":                  func() {},
		"a channel":                   make(chan int),
		"a complex number":            complex(1, 2),
		"a zero Bound in AnyOf":       middleware.AnyOf("high", middleware.Bound{}),
		"a zero Bound in a slice":     []any{middleware.Bound{}},
		"a nil in AnyOf":              middleware.AnyOf("high", nil),
		"a nil in a slice":            []any{"high", nil},
		"a pointer in a slice":        []*string{&high},
		"a plain map in AnyOf":        middleware.AnyOf(map[string]any{"provider": "nordvpn"}),
		"a pointer in a nested slice": []any{[]any{&high}},
	}
	for name, term := range cases {
		t.Run(name, func(t *testing.T) {
			conditions := middleware.Conditions{{"vpn": middleware.BlockCondition{"confidence": term}}}
			err := middleware.Validate(conditions)
			if err == nil {
				t.Fatalf("Validate took %T, which no answer matches", term)
			}
			if !strings.Contains(err.Error(), "vpn.confidence") {
				t.Errorf("the refusal %q does not name the member", err)
			}
			options := middleware.Options[string]{BlockCondition: conditions}
			if _, err := middleware.New(options, selectorOf(publicIP)); err == nil {
				t.Errorf("New took %T", term)
			}
		})
	}
}

// A bound written as a map read as a nested condition on a member named gte,
// which no answer holds: it built, never blocked and warned of nothing.
func TestABoundWrittenAsAPlainMapIsRefusedAndPointsAtBound(t *testing.T) {
	cases := map[string]any{
		"gte":                    middleware.BlockCondition{"gte": 5},
		"gt":                     middleware.BlockCondition{"gt": 5},
		"lte":                    middleware.BlockCondition{"lte": 5},
		"lt":                     middleware.BlockCondition{"lt": 5},
		"a range":                middleware.BlockCondition{"gte": 1, "lt": 100},
		"a map[string]any":       map[string]any{"gte": 5},
		"a map of ints":          map[string]int{"gte": 5},
		"one alternative":        middleware.AnyOf(80, middleware.BlockCondition{"gte": 8000}),
		"one element of a slice": []any{map[string]any{"lt": 100}},
	}
	for name, term := range cases {
		t.Run(name, func(t *testing.T) {
			for where, conditions := range map[string]middleware.Conditions{
				"alone":  {{"asn": middleware.BlockCondition{"asn": term}}},
				"second": {{"is_vpn": true}, {"asn": middleware.BlockCondition{"asn": term}}},
			} {
				options := middleware.Options[string]{BlockCondition: conditions}
				_, err := middleware.New(options, selectorOf(publicIP))
				if err == nil {
					t.Fatalf("%s: New took %v", where, term)
				}
				for _, part := range []string{"asn.asn", "Bound", "Gte("} {
					if !strings.Contains(err.Error(), part) {
						t.Errorf("%s: the refusal %q does not say %s", where, err, part)
					}
				}
			}
		})
	}
	// The Bound the message points at matches what the map never did.
	core, err := middleware.New(middleware.Options[string]{
		BaseURL:        serving(t, lookupBody(t, "paid-full-shape"), nil).URL,
		BlockCondition: middleware.Conditions{{"asn": middleware.BlockCondition{"asn": middleware.Gte(5)}}},
	}, selectorOf(publicIP))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if lookup, err := core.Evaluate(t.Context(), "request"); err != nil || !lookup.Blocked {
		t.Errorf("Evaluate = %+v, %v, want the Bound to block AS9009", lookup, err)
	}
}

// A number, a string or a flag holds no members, so a nested condition inside
// one can never match: its terms are reported by their paths, as a member the
// plan does not serve is.
func TestANestedConditionInsideAScalarMemberIsReportedByItsPath(t *testing.T) {
	origin := serving(t, lookupBody(t, "paid-full-shape"), nil)
	cases := map[string]middleware.BlockCondition{
		"asn.asn.foo":     {"asn": middleware.BlockCondition{"asn": middleware.BlockCondition{"foo": 5}}},
		"ip.foo":          {"ip": middleware.BlockCondition{"foo": "x"}},
		"is_vpn.provider": {"is_vpn": middleware.BlockCondition{"provider": "nordvpn"}},
		"vpn.provider.id": {"vpn": middleware.BlockCondition{"provider": middleware.BlockCondition{"id": 1}}},
	}
	for path, condition := range cases {
		t.Run(path, func(t *testing.T) {
			var logged strings.Builder
			options := middleware.Options[string]{
				BaseURL:        origin.URL,
				BlockCondition: middleware.Conditions{condition},
				Logger:         slog.New(slog.NewTextHandler(&logged, nil)),
			}
			core, err := middleware.New(options, selectorOf(publicIP))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			lookup, err := core.Evaluate(t.Context(), "request")
			if err != nil || lookup.Err != nil || lookup.Blocked {
				t.Fatalf("Evaluate = %+v, %v, want an answer that passes", lookup, err)
			}
			if !strings.Contains(logged.String(), "names "+path+",") {
				t.Errorf("logged %q, want a warning naming %s", logged.String(), path)
			}
			options.OnMissingField = middleware.MissingFieldError
			core, err = middleware.New(options, selectorOf(publicIP))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			if _, err := core.Evaluate(t.Context(), "request"); err == nil || !strings.Contains(err.Error(), path) {
				t.Errorf("Evaluate = %v, want an error naming %s", err, path)
			}
		})
	}
}

// A list is never a plan gap, and no more is an object served empty.
func TestANestedConditionOverAListOrAnEmptyObjectIsNoPlanGap(t *testing.T) {
	result := paidResult(t)
	for _, conditions := range []middleware.Conditions{
		{{"bot": middleware.BlockCondition{"agents": middleware.BlockCondition{"name": "Googlebot"}}}},
		{{"web": middleware.BlockCondition{"port": 443}}},
		{{"resproxy": middleware.BlockCondition{"hits": middleware.Gte(5)}}},
	} {
		if missing := middleware.MissingMembers(conditions, result); len(missing) != 0 {
			t.Errorf("%v: MissingMembers = %v, want none", conditions, missing)
		}
	}
}

// A Bound with no limit is no term, as false is none, so beside a real one it is
// ignored.
func TestABoundWithNoLimitBesideATermIsIgnored(t *testing.T) {
	conditions := middleware.Conditions{{
		"is_vpn": true,
		"asn":    middleware.BlockCondition{"asn": middleware.Bound{}},
	}}
	if err := middleware.Validate(conditions); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !middleware.Matches(conditions, paidResult(t)) {
		t.Error("a Bound with no limit beside is_vpn: true stopped it matching")
	}
}

func TestAnEmptyListOfTermsConstrainsNothing(t *testing.T) {
	for name, term := range map[string]any{
		"AnyOf()":       middleware.AnyOf(),
		"an empty list": []string{},
		"a nil list":    []string(nil),
	} {
		t.Run(name, func(t *testing.T) {
			alone := middleware.Conditions{{"vpn": middleware.BlockCondition{"confidence": term}}}
			if err := middleware.Validate(alone); err == nil {
				t.Errorf("Validate took %s as the only term", name)
			}
			beside := middleware.Conditions{{"is_vpn": true, "vpn": middleware.BlockCondition{"confidence": term}}}
			if err := middleware.Validate(beside); err != nil {
				t.Errorf("Validate refused %s beside a term: %v", name, err)
			}
			if !middleware.Matches(beside, paidResult(t)) {
				t.Errorf("%s beside is_vpn: true stopped it matching", name)
			}
		})
	}
}

// A defined bool is compared as a bool, and its false is ignored as false is.
func TestADefinedBoolIsABoolTerm(t *testing.T) {
	if err := middleware.Validate(middleware.Conditions{{"is_vpn": enabled(false)}}); err == nil {
		t.Error("Validate took a defined false as the only term")
	}
	conditions := middleware.Conditions{{"is_vpn": enabled(true), "is_tor": enabled(false)}}
	if err := middleware.Validate(conditions); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !middleware.Matches(conditions, paidResult(t)) {
		t.Error("is_vpn: true did not match beside an ignored false")
	}
}

func TestEveryTermTypeTheContractNamesIsAccepted(t *testing.T) {
	ok := middleware.Conditions{
		{"is_vpn": true},
		{"vpn": middleware.BlockCondition{"provider": "nordvpn", "confidence": []string{"high"}}},
		{"resproxy": middleware.BlockCondition{"hits": middleware.Gte(5).Lt(100)}},
		{"resproxy": middleware.BlockCondition{"hits": middleware.AnyOf(middleware.Gte(5), 3)}},
		{"resproxy": middleware.BlockCondition{"hits": float32(7)}},
		{"web": []middleware.BlockCondition{{"port": 443}, {"port": 8443}}},
		{"is_tor": false, "is_vpn": nil, "is_relay": true},
	}
	if err := middleware.Validate(ok); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

// Inside a list, a condition with no term left holds for every object, so a
// value left unset in it would block every request.
func TestAListHoldingAConditionThatConstrainsNothingIsRefused(t *testing.T) {
	cases := map[string]any{
		"a slice":          []middleware.BlockCondition{{"country": nil}},
		"AnyOf":            middleware.AnyOf(middleware.BlockCondition{}),
		"beside a term":    []any{middleware.BlockCondition{"country": "AT"}, middleware.BlockCondition{"country": false}},
		"an empty list in": []middleware.BlockCondition{{"country": []string{}}},
		"a list in a list": []any{[]middleware.BlockCondition{{}}},
	}
	for name, term := range cases {
		t.Run(name, func(t *testing.T) {
			conditions := middleware.Conditions{{"location": term}}
			err := middleware.Validate(conditions)
			if err == nil || !strings.Contains(err.Error(), "location") {
				t.Errorf("Validate = %v, want a refusal naming location", err)
			}
		})
	}
}
