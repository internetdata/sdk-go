// The published module looking addresses, an AS and a domain up: keyless
// against prod and staging, and with the staging key.
//
// Nothing here pins a field COUNT. What a served answer must satisfy on every
// plan: a member the wire carried reached the result, and one it left out is
// absent from it rather than false or zero, inside a shared object too.

package integration

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	internetdata "github.com/internetdata/sdk-go/v3"
)

const (
	// A stable hosting address, and the one the corpus and the README use.
	probe = "146.70.116.130"
	// The second public address a refused batch needs: a batch of one is
	// answered as its lookup, keyless or on the free plan.
	other      = "8.8.8.8"
	probeAS    = 9009
	probeName  = "example.com"
	apiStaging = "https://api-staging.internetdata.io"
)

// Both deployments, keyless: prod through the client's default base URL.
var keylessAPIs = []struct{ name, base string }{
	{"prod", ""},
	{"staging", apiStaging},
}

func TestALookupWithoutAKeyAnswersTheBasics(t *testing.T) {
	for _, api := range keylessAPIs {
		t.Run(api.name, func(t *testing.T) {
			client, rec := lookupClient(t, api.base, "")

			r, err := client.Lookup(t.Context(), probe)
			skipIfKeylessLookupsAreSpent(t, err)
			if err != nil {
				t.Fatalf("Lookup(%s): %v", probe, err)
			}

			if r.IP != probe || r.IsBogon {
				t.Errorf("answered about %s, bogon %v; want %s, served", r.IP, r.IsBogon, probe)
			}
			if r.Location.Country == "" || r.Asn.Asn == 0 {
				t.Errorf("the country %q or the AS %d is empty, and both are on every plan",
					r.Location.Country, r.Asn.Asn)
			}
			// The basics: none of a paid plan's members, and no cap_reached, which an
			// answer to a key carries.
			if r.IsVpn != nil || r.Vpn != nil || r.Location.City != nil || r.CapReached != nil {
				t.Errorf("a keyless answer carries a paid member: is_vpn %v, vpn %v, city %v, cap_reached %v",
					r.IsVpn, r.Vpn, r.Location.City, r.CapReached)
			}
			assertServedAsSent(t, r.LookupResponse, rec.jsonBody(t, "/"+probe))
		})
	}
}

func TestAnASAndADomainWithoutAKeyAnswerTheBasics(t *testing.T) {
	for _, api := range keylessAPIs {
		t.Run(api.name, func(t *testing.T) {
			client, rec := lookupClient(t, api.base, "")

			asn, err := client.LookupASN(t.Context(), probeAS)
			skipIfKeylessLookupsAreSpent(t, err)
			if err != nil {
				t.Fatalf("LookupASN(%d): %v", probeAS, err)
			}
			if asn.Asn != probeAS || asn.Name == "" {
				t.Errorf("AS%d answered as AS%d named %q", probeAS, asn.Asn, asn.Name)
			}
			if asn.Prefixes != nil || asn.Whois != nil {
				t.Error("a keyless AS answer carries its prefixes or its whois, which are a paid plan's")
			}
			assertServedAsSent(t, *asn, rec.jsonBody(t, "/asn/9009"))

			domain, err := client.LookupDomain(t.Context(), probeName)
			skipIfKeylessLookupsAreSpent(t, err)
			if err != nil {
				t.Fatalf("LookupDomain(%s): %v", probeName, err)
			}
			if domain.Domain != probeName || !domain.IsRegistered {
				t.Errorf("%s answered as %q, registered %v", probeName, domain.Domain, domain.IsRegistered)
			}
			if domain.DNS != nil || domain.IPRanges != nil || domain.IsDisposable != nil {
				t.Error("a keyless domain answer carries its records, ranges or is_disposable, which are a paid plan's")
			}
			assertServedAsSent(t, *domain, rec.jsonBody(t, "/domain/"+probeName))
		})
	}
}

func TestMyIPWithoutAKeyNamesTheCallersAddress(t *testing.T) {
	for _, api := range keylessAPIs {
		t.Run(api.name, func(t *testing.T) {
			client, _ := lookupClient(t, api.base, "")

			r, err := client.MyIP(t.Context())
			skipIfKeylessLookupsAreSpent(t, err)
			if err != nil {
				t.Fatalf("MyIP: %v", err)
			}
			if _, err := netip.ParseAddr(r.IP); err != nil || r.IsBogon {
				t.Errorf("MyIP answered %q, bogon %v; want the public address this run calls from", r.IP, r.IsBogon)
			}
		})
	}
}

func TestABatchWithoutAKeyIsRefusedOnceAndItsBogonStillAnswered(t *testing.T) {
	for _, api := range keylessAPIs {
		t.Run(api.name, func(t *testing.T) {
			client, rec := lookupClient(t, api.base, "")

			got, err := client.LookupBatch(t.Context(), []string{probe, other, "10.0.0.1"})
			if err != nil {
				t.Fatalf("LookupBatch: %v", err)
			}

			if bogon := got["10.0.0.1"]; bogon.Err != nil || !bogon.Result.IsBogon {
				t.Errorf("10.0.0.1 was not answered locally: %+v", bogon)
			}
			for _, ip := range []string{probe, other} {
				var refused *internetdata.Error
				if !errors.As(got[ip].Err, &refused) {
					t.Fatalf("%s: a keyless batch answered %+v, want an unauthorized error", ip, got[ip])
				}
				if refused.Kind != internetdata.KindUnauthorized || refused.StatusCode != http.StatusUnauthorized ||
					refused.Retryable() {
					t.Errorf("%s: refused as %s %d, want unauthorized 401, not retried", ip, refused.Kind, refused.StatusCode)
				}
			}
			assertAskedOnce(t, rec, "/batch")
		})
	}
}

func TestABogonIsAnsweredWithoutTouchingTheNetwork(t *testing.T) {
	client, err := internetdata.New(internetdata.WithHTTPClient(&http.Client{Transport: refusing{}}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	r, err := client.Lookup(t.Context(), "10.0.0.1")
	if err != nil {
		t.Fatalf("Lookup(10.0.0.1): %v", err)
	}

	if !r.IsBogon || !internetdata.IsBogon("10.0.0.1") {
		t.Error("a private address must be answered locally, and the standalone function must agree")
	}
	// Computed rather than served, so it carries every flag whatever the plan.
	answer := reflect.ValueOf(r.LookupResponse)
	for i := range answer.NumField() {
		name, _, _ := strings.Cut(answer.Type().Field(i).Tag.Get("json"), ",")
		if !strings.HasPrefix(name, "is_") || name == "is_bogon" {
			continue
		}
		flag := reflect.Indirect(answer.Field(i))
		if !flag.IsValid() || flag.Bool() {
			t.Errorf("%s must be present and false on a bogon", name)
		}
	}
}

// The staging key is on the free plan: its organization's first lookups each
// UTC day answer every member, company and abuse contact included, with
// cap_reached false, and past them the call raises quota_exceeded whose result
// is the basics with cap_reached true. The org's day is usually spent already,
// so which one this run gets is not fixed: the two are asserted by their
// relation, never by a count or a set of fields.
func TestAFreePlanKeysLookupIsAFullAnswerOrQuotaExceededWithTheBasics(t *testing.T) {
	client, rec := keyedClient(t)

	r, err := client.Lookup(t.Context(), probe)
	assertCarriedKey(t, rec)

	raw := rec.jsonBody(t, "/"+probe)
	wire, ok := raw["cap_reached"].(bool)
	if !ok {
		t.Fatalf("cap_reached is %v on the wire, want a boolean on every answer to a key", raw["cap_reached"])
	}
	answer := r
	if err != nil {
		var capped *internetdata.CappedError[internetdata.Result]
		var refused *internetdata.Error
		if !errors.As(err, &capped) || !errors.As(err, &refused) {
			t.Fatalf("Lookup(%s): %v, want an answer or quota_exceeded carrying one", probe, err)
		}
		if refused.Kind != internetdata.KindQuotaExceeded || refused.StatusCode != http.StatusOK || refused.Retryable() {
			t.Errorf("raised %s %d retryable %v, want quota_exceeded 200, not retried",
				refused.Kind, refused.StatusCode, refused.Retryable())
		}
		answer = capped.Result
	}
	if (err != nil) != wire || answer.CapReached == nil || *answer.CapReached != wire {
		t.Fatalf("cap_reached is %v on the wire, %v on the result, and the call's error is %v: want all three to agree",
			wire, answer.CapReached, err)
	}
	if hosting := answer.IsHosting != nil; hosting == wire {
		t.Errorf("is_hosting served: %v, cap_reached: %v; one must be the other's opposite", hosting, wire)
	}
	if _, company := raw["company"]; company == wire {
		t.Errorf("company served: %v, cap_reached: %v; one must be the other's opposite", company, wire)
	}
	assertServedAsSent(t, answer.LookupResponse, raw)
}

func TestAFreePlanKeysBatchOfTwoIsRefusedAsABadRequestOnce(t *testing.T) {
	client, rec := keyedClient(t)

	got, err := client.LookupBatch(t.Context(), []string{probe, other})
	if err != nil {
		t.Fatalf("LookupBatch: %v", err)
	}
	assertCarriedKey(t, rec)

	for _, ip := range []string{probe, other} {
		var refused *internetdata.Error
		if !errors.As(got[ip].Err, &refused) {
			t.Fatalf("%s: a free-plan key's batch of two answered %+v, want a refusal", ip, got[ip])
		}
		if refused.Kind != internetdata.KindBadRequest || refused.StatusCode != http.StatusPaymentRequired {
			t.Errorf("%s: refused as %s %d, want bad_request 402", ip, refused.Kind, refused.StatusCode)
		}
	}
	assertAskedOnce(t, rec, "/batch")
}

func TestAFreePlanKeysBatchOfOneIsAnswered(t *testing.T) {
	client, rec := keyedClient(t)

	got, err := client.LookupBatch(t.Context(), []string{probe})
	if err != nil {
		t.Fatalf("LookupBatch: %v", err)
	}
	assertCarriedKey(t, rec)

	// The answer, or the capped one's quota_exceeded: the org's day decides.
	answer := got[probe]
	if answer.Err != nil {
		var capped *internetdata.CappedError[internetdata.Result]
		if !errors.As(answer.Err, &capped) || answer.Result != nil || !internetdata.BoolValue(capped.Result.CapReached) {
			t.Fatalf("a free-plan key's batch of one failed: %v", answer.Err)
		}
		return
	}
	if answer.Result.CapReached == nil || *answer.Result.CapReached {
		t.Errorf("a free-plan key's answer carries cap_reached %v, want false", answer.Result.CapReached)
	}
}

func TestMyEntitlementNamesTheKeysPlanAndItsUsage(t *testing.T) {
	client, rec := keyedClient(t)

	acct, err := client.MyEntitlement(t.Context())
	if err != nil {
		t.Fatalf("MyEntitlement: %v", err)
	}
	assertCarriedKey(t, rec)

	if acct.Plan.Key == "" || acct.Usage.Quota <= 0 || !acct.Usage.WindowEnd.After(acct.Usage.WindowStart) {
		t.Errorf("plan %q, quota %d, window %s to %s: want a plan, an allowance and a window",
			acct.Plan.Key, acct.Usage.Quota, acct.Usage.WindowStart, acct.Usage.WindowEnd)
	}
	// The free plan counts the UTC day.
	if acct.Plan.Key == "free" {
		start, end := acct.Usage.WindowStart.UTC(), acct.Usage.WindowEnd.UTC()
		if start != start.Truncate(24*time.Hour) || end.Sub(start) != 24*time.Hour {
			t.Errorf("the free plan's window is %s to %s, want a UTC day", start, end)
		}
	}
}

// A lookup with no key is answered the basics until its source address has used
// the day's allowance, then refused a 429 with no Retry-After, which no retry
// helps: the run says so rather than failing on an address it shares.
func skipIfKeylessLookupsAreSpent(t *testing.T, err error) {
	t.Helper()
	var refused *internetdata.Error
	if errors.As(err, &refused) && refused.Kind == internetdata.KindQuotaExceeded &&
		refused.StatusCode == http.StatusTooManyRequests {
		t.Skip("this run's address has used its lookups without a key for the UTC day: " + refused.Message)
	}
}

// A client on the lookup host with a recorder of its own, keyless when key is
// empty and on prod when base is.
func lookupClient(t *testing.T, base, key string) (*internetdata.Client, *recorder) {
	t.Helper()
	rec := &recorder{key: key, bodies: map[string]json.RawMessage{}}
	opts := []internetdata.Option{internetdata.WithHTTPClient(&http.Client{Transport: rec})}
	if base != "" {
		opts = append(opts, internetdata.WithBaseURL(base))
	}
	if key != "" {
		opts = append(opts, internetdata.WithAPIKey(key))
	}
	client, err := internetdata.New(opts...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return client, rec
}

// The staging key's client, on the host the lookups answer at rather than
// the apex the database suite uses, and skipped without the key.
func keyedClient(t *testing.T) (*internetdata.Client, *recorder) {
	t.Helper()
	if reason := skipReason(); reason != "" {
		t.Skip(reason)
	}
	return lookupClient(t, apiStaging, stagingKey())
}

// Asserted before anything keyed is trusted: an unsent key answers the keyless
// shape, and an empty fact list would satisfy any check over it.
func assertCarriedKey(t *testing.T, rec *recorder) {
	t.Helper()
	facts := rec.seen()
	if len(facts) == 0 {
		t.Fatal("no request was recorded, so nothing shows the key was sent")
	}
	for _, f := range facts {
		if !f.carriedKey {
			t.Fatalf("a request to %s went without the staging key", f.path)
		}
	}
}

func assertAskedOnce(t *testing.T, rec *recorder, path string) {
	t.Helper()
	var paths []string
	for _, f := range rec.seen() {
		paths = append(paths, f.path)
	}
	if !slices.Equal(paths, []string{path}) {
		t.Errorf("asked for %v, want one %s, never retried", paths, path)
	}
}

// A member the wire carried reached the result, and one it did not is absent
// from it, never false or zero: at the top level, and inside each object
// served with members.
func assertServedAsSent(t *testing.T, answer any, raw map[string]any) {
	t.Helper()
	value := reflect.ValueOf(answer)
	for i := range value.NumField() {
		name, _, _ := strings.Cut(value.Type().Field(i).Tag.Get("json"), ",")
		member := value.Field(i)
		served, onTheWire := raw[name]
		if member.Kind() == reflect.Pointer && member.IsNil() {
			if onTheWire {
				t.Errorf("%s was served and the client dropped it", name)
			}
			continue
		}
		if !onTheWire {
			t.Errorf("%s was not served, so the result must not read as %v", name, reflect.Indirect(member))
			continue
		}
		// `{}` is a detail object present and empty, under a false flag.
		inner, ok := served.(map[string]any)
		if ok && len(inner) > 0 && reflect.Indirect(member).Kind() == reflect.Struct {
			assertServedAsSent(t, reflect.Indirect(member).Interface(), inner)
		}
	}
}

func (rec *recorder) jsonBody(t *testing.T, path string) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.rawBody(t, path), &body); err != nil {
		t.Fatalf("the answer for %s is not a JSON object: %v", path, err)
	}
	return body
}

type refusing struct{}

func (refusing) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("the bogon path reached the network")
}
