// An answer with cap_reached true can change as soon as the organization's day
// of full answers, its plan or its cap does, so it is cached for a minute at
// most rather than for the client's TTL, and each hit raises quota_exceeded
// again.

package internetdata

import (
	"errors"
	"testing"
	"time"
)

var cacheLifeFlags = map[string]map[string]any{
	"45.83.91.1": nil,
	"45.83.91.2": {"cap_reached": false},
	"45.83.91.4": {"cap_reached": true},
}

func cacheLifeStub() *stubTransport {
	routes := make(map[string]stubRoute, len(cacheLifeFlags))
	for ip, flags := range cacheLifeFlags {
		routes[ip] = stubRoute{body: answerAbout(ip, flags)}
	}
	return newStub(routes)
}

func TestEachAnswerIsCachedAsLongAsItsFlagsAllow(t *testing.T) {
	cases := []struct {
		ip        string
		ttl, want time.Duration
	}{
		{"45.83.91.1", time.Hour, time.Hour},
		{"45.83.91.2", time.Hour, time.Hour},
		{"45.83.91.4", time.Hour, time.Minute},
		{"45.83.91.4", 5 * time.Second, 5 * time.Second},
		{"45.83.91.1", 5 * time.Second, 5 * time.Second},
	}
	for _, how := range []string{"Lookup", "LookupBatch"} {
		for _, tc := range cases {
			client := newTestClient(t, cacheLifeStub(), WithCache(100, tc.ttl))

			before := time.Now()
			var err error
			if how == "Lookup" {
				_, err = client.Lookup(t.Context(), tc.ip)
			} else {
				_, err = client.LookupBatch(t.Context(), []string{tc.ip, "45.83.91.1"})
			}
			after := time.Now()
			capped := tc.ip == "45.83.91.4"
			var raised *CappedError[Result]
			if how == "Lookup" && (capped != errors.As(err, &raised) || !capped && err != nil) ||
				how == "LookupBatch" && err != nil {
				t.Fatalf("%s(%s): %v", how, tc.ip, err)
			}

			expires, ok := client.cache.expiry(answerKey{ip: tc.ip})
			if !ok {
				t.Fatalf("%s: %s under a %s TTL was not cached", how, tc.ip, tc.ttl)
			}
			if expires.Before(before.Add(tc.want)) || expires.After(after.Add(tc.want)) {
				t.Errorf("%s: %s under a %s TTL expires %s after the call, want %s",
					how, tc.ip, tc.ttl, expires.Sub(before), tc.want)
			}
		}
	}
}

func TestACappedAnswerIsStillCachedSoARepeatSendsNothingAndRaisesAgain(t *testing.T) {
	stub := cacheLifeStub()
	client := newTestClient(t, stub)

	for range 3 {
		_, err := client.Lookup(t.Context(), "45.83.91.4")
		var raised *CappedError[Result]
		if !errors.As(err, &raised) || !BoolValue(raised.Result.CapReached) {
			t.Fatalf("Lookup = %v, want quota_exceeded carrying the capped answer", err)
		}
	}
	if stub.count() != 1 {
		t.Errorf("issued %d request(s), want 1", stub.count())
	}
}

func TestACappedAnswerPastItsLifeIsAskedForAgain(t *testing.T) {
	stub := cacheLifeStub()
	client := newTestClient(t, stub)

	if _, err := client.Lookup(t.Context(), "45.83.91.4"); err == nil {
		t.Fatal("Lookup answered a capped address")
	}
	held, _ := client.cache.lru.Peek(answerKey{ip: "45.83.91.4"})
	held.expires = time.Now().Add(-time.Millisecond)
	client.cache.lru.Add(answerKey{ip: "45.83.91.4"}, held)
	if _, err := client.Lookup(t.Context(), "45.83.91.4"); err == nil {
		t.Fatal("Lookup answered a capped address")
	}
	if stub.count() != 2 {
		t.Errorf("issued %d request(s), want 2 - a stale answer was served", stub.count())
	}
}
