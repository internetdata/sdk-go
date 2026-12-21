// A number term that cannot work as written is refused where the condition is
// built, naming the member.

package middleware_test

import (
	"math"
	"strings"
	"testing"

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
