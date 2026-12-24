// Package middleware holds the framework-agnostic half of a web middleware:
// resolve a client address, classify it, and decide whether to block.
//
// A framework adapter - sdk-go-nethttp, sdk-go-gin - keeps only the parts that
// are genuinely framework-shaped and shares everything here, so the shared
// conformance corpus is asserted once for Go rather than once per framework.
package middleware

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"

	internetdata "github.com/internetdata/sdk-go/v3"
)

// BlockCondition is what makes a request worth blocking, written in the shape
// of a Result and keyed by the wire's own names.
//
// Only the members you name are considered, and they must all hold. A member
// set to false or nil is ignored entirely - a condition states the positive
// signals you act on, so it cannot read as blocking everybody. A false inside
// an any-of is a value like any other, and matches a false flag.
//
//	middleware.BlockCondition{"location": middleware.BlockCondition{"country": middleware.AnyOf("CU", "IR", "KP")}}
//	middleware.BlockCondition{"asn": middleware.BlockCondition{"type": "hosting"}}
//	middleware.BlockCondition{"is_vpn": true, "vpn": middleware.BlockCondition{"provider": "nordvpn"}}
//	middleware.BlockCondition{"dcproxy": middleware.BlockCondition{"hits": middleware.Gte(5)}}
//
// A rule on residential proxies or on hosting also refuses people on iCloud
// Private Relay, Apple's service for iPhone and Mac users, since its addresses
// are often seen as both. A condition cannot make that exception, a false in
// one being ignored, so write such a rule in your handler and check IsRelay
// first.
//
// A value may be a scalar (equality, strings without regard to case; a defined
// type such as internetdata.VerdictSpoofed counts as its kind), an AnyOf or any
// slice of such values (any-of), a Bound, or a nested BlockCondition. Validate
// refuses any other value, which no answer could match. Against a member the
// answer holds as a list, a value matches when any one element does:
//
//	middleware.BlockCondition{"pubproxy": middleware.BlockCondition{"protocols": "socks5"}}
//	middleware.BlockCondition{"web": middleware.BlockCondition{"port": 443, "server": "nginx"}}
type BlockCondition map[string]any

// Conditions is a list of conditions, any one of which blocking is enough.
type Conditions []BlockCondition

// Bound compares a numeric member. Every field set must hold, so two of them
// are a range: Gte(5).Lt(100).
type Bound struct {
	GteV *float64
	GtV  *float64
	LteV *float64
	LtV  *float64
}

// Gte bounds a member at or above v.
func Gte(v float64) Bound { return Bound{GteV: &v} }

// Gt bounds a member strictly above v.
func Gt(v float64) Bound { return Bound{GtV: &v} }

// Lte bounds a member at or below v.
func Lte(v float64) Bound { return Bound{LteV: &v} }

// Lt bounds a member strictly below v.
func Lt(v float64) Bound { return Bound{LtV: &v} }

// Gte narrows an existing bound, so Gte(5).Lt(100) is a range.
func (b Bound) Gte(v float64) Bound { b.GteV = &v; return b }

// Gt narrows an existing bound.
func (b Bound) Gt(v float64) Bound { b.GtV = &v; return b }

// Lte narrows an existing bound.
func (b Bound) Lte(v float64) Bound { b.LteV = &v; return b }

// Lt narrows an existing bound.
func (b Bound) Lt(v float64) Bound { b.LtV = &v; return b }

// AnyOf matches a member equal to any one of these, for an enum-like field. A
// slice, []string{"hosting", "education"}, says the same.
func AnyOf(values ...any) anyOf { return anyOf(values) }

type anyOf []any

// Matches reports whether an answer satisfies the condition and should
// therefore be blocked.
func Matches(conditions Conditions, result *internetdata.Result) bool {
	value := reflect.ValueOf(result).Elem()
	for _, one := range conditions {
		if matchesStruct(one, value, "") {
			return true
		}
	}
	return false
}

// MissingMembers names the members a condition asks about that this answer did
// not carry: a top-level member, or a paid one inside an object every plan gets,
// by its path (location.city).
//
// A field your plan does not include is absent rather than false, so a
// condition naming one can never match and the block would silently never fire.
// An empty object is a real answer, meaning the flag above it is false, so
// nothing inside one is reported: vpn present but {} is not a plan gap. A
// populated object carries every member the plan includes, so a member missing
// there is one.
//
// A term inside company or abuse over an answer without that object reports the
// object's name (company), never matches and never panics.
//
// A number, a string or a flag holds no members, so a nested condition inside
// one can never match, and each of its terms is reported by its path too.
//
// A bogon's answer reports nothing missing: it is synthesized in the widest
// shape, so every member is present but a user agent's verdict, which the API
// answers for a bogon and the client does not, and which no plan gap explains.
func MissingMembers(conditions Conditions, result *internetdata.Result) []string {
	if result.IsBogon {
		return nil
	}
	value := reflect.ValueOf(result).Elem()
	seen := map[string]bool{}
	var missing []string
	for _, one := range conditions {
		collectMissing(one, value, "", seen, &missing)
	}
	return missing
}

// Validate refuses a condition that constrains nothing, and a term no answer
// could match or every number would.
//
// Ignoring false means BlockCondition{"is_vpn": false} and an empty one have no
// terms left to satisfy, so they would match every answer and block all
// traffic. Nobody writes that on purpose, and failing when the middleware is
// built beats discovering it in production. A NaN limit is the same mistake in
// a member: every comparison with NaN is false, so the Bound holds for every
// number. A term of a type that cannot be compared (a pointer, a struct, a
// plain map) or a plain NaN is the opposite one: it blocks nobody and says
// nothing. A bound written as a map, {"gte": 5}, is such a term: write
// Gte(5).
func Validate(conditions Conditions) error {
	if len(conditions) == 0 {
		return nil
	}
	for _, one := range conditions {
		if ConstraintCount(one) == 0 {
			return fmt.Errorf(
				"internetdata: block condition constrains nothing, which would block every "+
					"request; a member set to false or nil is ignored, so state the positive "+
					"signals you act on (got %v)", map[string]any(one))
		}
		if err := checkMembers(one, ""); err != nil {
			return err
		}
	}
	return nil
}

func checkMembers(condition BlockCondition, prefix string) error {
	for _, member := range slices.Sorted(maps.Keys(condition)) {
		if err := checkTerm(condition[member], prefix+member, false); err != nil {
			return err
		}
	}
	return nil
}

// checkTerm refuses what matchesValue would read wrongly, naming the member. A
// nil member is ignored, but inside a list it is a term that never matches. A
// Bound with no limit and a condition constraining nothing are ignored alone
// (ConstraintCount), but inside a list they are terms that hold for every
// number and every object.
func checkTerm(want any, path string, inList bool) error {
	if isPlainBound(want) {
		return fmt.Errorf("internetdata: block condition term %s is a bound written as a plain map, %v, "+
			"which no answer matches; build it with Bound, as in middleware.Gte(5)", path, want)
	}
	switch w := want.(type) {
	case nil:
		if !inList {
			return nil
		}
	case BlockCondition:
		if inList && ConstraintCount(w) == 0 {
			return fmt.Errorf("internetdata: block condition term %s is a condition constraining nothing, "+
				"which would match every object; state the signals you act on", path)
		}
		return checkMembers(w, path+".")
	case Bound:
		limits := []*float64{w.GteV, w.GtV, w.LteV, w.LtV}
		if slices.ContainsFunc(limits, func(limit *float64) bool { return limit != nil && math.IsNaN(*limit) }) {
			return fmt.Errorf("internetdata: block condition term %s is a Bound with a NaN limit, which would "+
				"match every number; give it a number with Gte, Gt, Lte or Lt", path)
		}
		if inList && w == (Bound{}) {
			return fmt.Errorf("internetdata: block condition term %s is a Bound with no limit, which would "+
				"match every number; give it a limit with Gte, Gt, Lte or Lt", path)
		}
		return nil
	default:
		if terms, ok := termsOf(want); ok {
			for _, term := range terms {
				if err := checkTerm(term, path, true); err != nil {
					return err
				}
			}
			return nil
		}
		value := reflect.ValueOf(want)
		number, isNumber := asFloat(value)
		if isNumber && math.IsNaN(number) {
			return fmt.Errorf("internetdata: block condition term %s is NaN, which no answer equals; "+
				"give it a number", path)
		}
		if isNumber || value.Kind() == reflect.String || value.Kind() == reflect.Bool {
			return nil
		}
	}
	return fmt.Errorf("internetdata: block condition term %s is a %T, which no answer matches; use a "+
		"string, a number, a bool, a slice or AnyOf of those, a Bound, or a nested BlockCondition", path, want)
}

// A map of nothing but a bound's operators, which names no member any answer
// holds.
func isPlainBound(want any) bool {
	value := reflect.ValueOf(want)
	if value.Kind() != reflect.Map || value.Type().Key().Kind() != reflect.String || value.Len() == 0 {
		return false
	}
	for _, key := range value.MapKeys() {
		if !slices.Contains([]string{"gte", "gt", "lte", "lt"}, key.String()) {
			return false
		}
	}
	return true
}

// ConstraintCount reports how many leaf constraints a condition carries.
func ConstraintCount(condition any) int {
	switch v := condition.(type) {
	case nil:
		return 0
	case BlockCondition:
		n := 0
		for _, entry := range v {
			n += ConstraintCount(entry)
		}
		return n
	case Conditions:
		n := 0
		for _, entry := range v {
			n += ConstraintCount(entry)
		}
		return n
	case Bound:
		if v == (Bound{}) {
			return 0
		}
		return 1
	}
	if terms, ok := termsOf(condition); ok {
		return len(terms)
	}
	if value := reflect.ValueOf(condition); value.Kind() == reflect.Bool && !value.Bool() {
		return 0
	}
	return 1
}

// The terms of an any-of: AnyOf's, or those of any slice or array.
func termsOf(want any) ([]any, bool) {
	if terms, ok := want.(anyOf); ok {
		return terms, true
	}
	value := reflect.ValueOf(want)
	if value.Kind() != reflect.Slice && value.Kind() != reflect.Array {
		return nil, false
	}
	terms := make([]any, value.Len())
	for i := range terms {
		terms[i] = value.Index(i).Interface()
	}
	return terms, true
}

func collectMissing(condition BlockCondition, value reflect.Value, prefix string, seen map[string]bool,
	missing *[]string) {
	for member, want := range condition {
		if ConstraintCount(want) == 0 {
			continue
		}
		path := prefix + member
		field, ok := fieldFor(value, member)
		if !ok || isAbsent(field) {
			if !seen[path] {
				seen[path] = true
				*missing = append(*missing, path)
			}
			continue
		}
		nested, isObject := want.(BlockCondition)
		got := deref(field)
		// A list is never missing, and an object served empty is a real answer.
		// A number, a string or a flag holds no members, so every term inside
		// one is missing.
		if isObject && got.Kind() != reflect.Slice && (got.Kind() != reflect.Struct || !isEmptyObject(got)) {
			collectMissing(nested, got, path+".", seen, missing)
		}
	}
}

func matchesStruct(condition BlockCondition, value reflect.Value, prefix string) bool {
	for member, want := range condition {
		if ConstraintCount(want) == 0 {
			continue
		}
		field, ok := fieldFor(value, member)
		if !ok || !matchesValue(want, deref(field), prefix+member+".") {
			return false
		}
	}
	return true
}

// An ABSENT member arrives here as an invalid reflect.Value, because deref of a
// nil pointer yields one. Every branch below must therefore reject a value
// whose Kind does not match, which is what makes "not in your plan" fail a
// match rather than pass it. A new branch that skips that check would silently
// let an absent member block a request.
//
// A member the answer holds as a list (web's rows, pubproxy.protocols) matches
// when any one element does, so an object term must hold within one element.
// Through v2.16.2 the term was compared with the list itself and never matched.
func matchesValue(want any, got reflect.Value, prefix string) bool {
	if got.Kind() == reflect.Slice {
		for i := range got.Len() {
			if matchesValue(want, deref(got.Index(i)), prefix) {
				return true
			}
		}
		return false
	}
	if terms, ok := termsOf(want); ok {
		for _, term := range terms {
			if matchesValue(term, got, prefix) {
				return true
			}
		}
		return false
	}
	switch w := want.(type) {
	case Bound:
		return matchesBound(w, got)
	case BlockCondition:
		if got.Kind() != reflect.Struct {
			return false
		}
		return matchesStruct(w, got, prefix)
	}
	return matchesScalar(reflect.ValueOf(want), got)
}

// Compared by kind, so a defined type (internetdata.VerdictSpoofed, a named
// int) is its underlying value.
func matchesScalar(want, got reflect.Value) bool {
	switch want.Kind() {
	case reflect.String:
		// Providers are lowercase slugs and countries uppercase codes on the
		// wire, and a caller should not have to know which, so a string
		// compares without case.
		return got.Kind() == reflect.String && strings.EqualFold(want.String(), got.String())
	case reflect.Bool:
		return got.Kind() == reflect.Bool && got.Bool() == want.Bool()
	}
	n, ok := asFloat(want)
	if !ok {
		return false
	}
	m, ok := asFloat(got)
	return ok && n == m
}

func matchesBound(bound Bound, got reflect.Value) bool {
	n, ok := asFloat(got)
	if !ok {
		return false
	}
	if bound.GteV != nil && n < *bound.GteV {
		return false
	}
	if bound.GtV != nil && n <= *bound.GtV {
		return false
	}
	if bound.LteV != nil && n > *bound.LteV {
		return false
	}
	if bound.LtV != nil && n >= *bound.LtV {
		return false
	}
	return true
}

// Looked up by JSON TAG rather than by field name, so a condition is written in
// the wire's vocabulary - the same one the shared corpus and the API docs use -
// and a Go field rename cannot silently change what a caller may write.
func fieldFor(value reflect.Value, member string) (reflect.Value, bool) {
	if value.Kind() != reflect.Struct {
		return reflect.Value{}, false
	}
	t := value.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous {
			if found, ok := fieldFor(value.Field(i), member); ok {
				return found, true
			}
			continue
		}
		if tagName(f.Tag.Get("json")) == member {
			return value.Field(i), true
		}
	}
	return reflect.Value{}, false
}

func tagName(tag string) string {
	name, _, _ := strings.Cut(tag, ",")
	return name
}

func isAbsent(v reflect.Value) bool {
	return v.Kind() == reflect.Pointer && v.IsNil()
}

// An object with no member present, which on the wire is {}. A member that is
// not a pointer is one the spec requires, present in every decoded answer.
func isEmptyObject(v reflect.Value) bool {
	for i := 0; i < v.NumField(); i++ {
		if !isAbsent(v.Field(i)) {
			return false
		}
	}
	return true
}

func deref(v reflect.Value) reflect.Value {
	if v.Kind() == reflect.Pointer {
		return v.Elem()
	}
	return v
}

func asFloat(v reflect.Value) (float64, bool) {
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(v.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(v.Uint()), true
	case reflect.Float32, reflect.Float64:
		return v.Float(), true
	default:
		return 0, false
	}
}
