// Pins that one IPv6 address written several ways (the corpus's ipv6Spellings)
// is looked up, sent and cached as its RFC 5952 text: one cache entry, one
// request in flight and one address in a batch, whichever spelling arrives.

package internetdata

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Answers every spelling as the API does: with the address in its canonical
// text, so a request for any spelling that does arrive can be told from one for
// the canonical text by what it asked for, never by an error.
func spellingRoutes(carries string, spellings []string) map[string]stubRoute {
	routes := make(map[string]stubRoute, len(spellings)+1)
	for _, ip := range append([]string{carries}, spellings...) {
		routes[ip] = stubRoute{body: answerAbout(carries, nil)}
	}
	return routes
}

// The address each single lookup the stub saw asked for, decoded.
func askedFor(t *testing.T, stub *stubTransport) []string {
	t.Helper()
	calls := stub.seen()
	asked := make([]string, len(calls))
	for i, call := range calls {
		parsed, err := url.Parse(call.url)
		if err != nil {
			t.Fatalf("the stub saw the URL %q: %v", call.url, err)
		}
		asked[i] = strings.TrimPrefix(parsed.Path, "/")
	}
	return asked
}

func TestEverySpellingOfAnIPv6AddressIsOneCacheEntry(t *testing.T) {
	groups := corpus(t).IPv6Spellings
	if len(groups) == 0 {
		t.Fatal("no ipv6Spellings in the corpus")
	}
	for _, c := range groups {
		t.Run(c.Carries, func(t *testing.T) {
			stub := newStub(spellingRoutes(c.Carries, c.IPs))
			client := newTestClient(t, stub)
			for _, ip := range c.IPs {
				result, err := client.Lookup(t.Context(), ip)
				if err != nil {
					t.Fatalf("Lookup(%q): %v", ip, err)
				}
				if result.IP != c.Carries {
					t.Errorf("Lookup(%q) answered %s, want %s", ip, result.IP, c.Carries)
				}
			}
			if asked := askedFor(t, stub); !slices.Equal(asked, []string{c.Carries}) {
				t.Errorf("%d spellings sent %d request(s) for %q, want one for %s (%s)",
					len(c.IPs), len(asked), asked, c.Carries, c.Why)
			}
		})
	}
}

func TestSpellingsOfOneIPv6AddressInFlightTogetherShareOneRequest(t *testing.T) {
	for _, c := range corpus(t).IPv6Spellings {
		t.Run(c.Carries, func(t *testing.T) {
			stub := newStub(spellingRoutes(c.Carries, c.IPs))
			stub.delay = 200 * time.Millisecond
			client := newTestClient(t, stub)

			var wg sync.WaitGroup
			for _, ip := range c.IPs {
				wg.Go(func() {
					if _, err := client.Lookup(t.Context(), ip); err != nil {
						t.Errorf("Lookup(%q): %v", ip, err)
					}
				})
			}
			wg.Wait()
			if asked := askedFor(t, stub); !slices.Equal(asked, []string{c.Carries}) {
				t.Errorf("%d spellings in flight together sent %d request(s) for %q, want one for %s",
					len(c.IPs), len(asked), asked, c.Carries)
			}
		})
	}
}

func TestABatchOfSpellingsSendsTheAddressOnceAndAnswersEachAsPassed(t *testing.T) {
	for _, c := range corpus(t).IPv6Spellings {
		for name, opts := range map[string][]Option{"cached": nil, "uncached": {WithoutCache()}} {
			t.Run(c.Carries+" "+name, func(t *testing.T) {
				stub := newStub(spellingRoutes(c.Carries, c.IPs))
				client := newTestClient(t, stub, opts...)
				results, err := client.LookupBatch(t.Context(), c.IPs)
				if err != nil {
					t.Fatalf("LookupBatch: %v", err)
				}
				if len(results) != len(c.IPs) {
					t.Errorf("the batch answered %d address(es), want %d, one per spelling as passed",
						len(results), len(c.IPs))
				}
				for _, ip := range c.IPs {
					if got := results[ip]; got.Err != nil || got.Result == nil || got.Result.IP != c.Carries {
						t.Errorf("the batch answered %q with %+v, want %s", ip, got, c.Carries)
					}
				}
				var sent []string
				for _, addrs := range stub.batched {
					sent = append(sent, addrs...)
				}
				if !slices.Equal(sent, []string{c.Carries}) {
					t.Errorf("%d spellings sent %q, want %s once (%s)", len(c.IPs), sent, c.Carries, c.Why)
				}
			})
		}
	}
}

func TestABatchSendsUserAgentsKeyedByTheTextItSendsTheAddressAs(t *testing.T) {
	for _, c := range corpus(t).IPv6Spellings {
		for _, ip := range c.IPs {
			t.Run(ip, func(t *testing.T) {
				origin := &agentOrigin{}
				client := agentClient(t, origin, WithoutCache())
				agents := UserAgents(map[string]string{ip: googlebot})
				if _, err := client.LookupBatch(t.Context(), []string{ip}, agents); err != nil {
					t.Fatalf("LookupBatch: %v", err)
				}
				if len(origin.bodies) != 1 {
					t.Fatalf("the origin saw %d batches, want one", len(origin.bodies))
				}
				var sent []string
				var keyed map[string]string
				if err := json.Unmarshal(origin.bodies[0]["ips"], &sent); err != nil {
					t.Fatalf("ips %s: %v", origin.bodies[0]["ips"], err)
				}
				if err := json.Unmarshal(origin.bodies[0]["user_agents"], &keyed); err != nil {
					t.Fatalf("user_agents %s: %v", origin.bodies[0]["user_agents"], err)
				}
				if !slices.Equal(sent, []string{c.Carries}) || len(keyed) != 1 || keyed[c.Carries] != googlebot {
					t.Errorf("a batch of %q sent ips %q and user_agents %v, want %s in both", ip, sent, keyed, c.Carries)
				}
			})
		}
	}
}

// A bogon is answered as it is written: its spelling is the caller's, and no
// request is made for any of them.
func TestABogonSpellingIsAnsweredAsPassedWithNoRequest(t *testing.T) {
	const bogon = "FD00:0:0:0:0:0:0:1"
	if !IsBogon(bogon) {
		t.Fatalf("%s is no bogon", bogon)
	}
	stub := newStub(nil)
	client := newTestClient(t, stub)
	single, err := client.Lookup(t.Context(), bogon)
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if !single.IsBogon || single.IP != bogon {
		t.Errorf("Lookup answered %q, bogon %v, want %s as written", single.IP, single.IsBogon, bogon)
	}
	batch, err := client.LookupBatch(t.Context(), []string{bogon})
	if err != nil {
		t.Fatalf("LookupBatch: %v", err)
	}
	if got := batch[bogon]; got.Result == nil || !got.Result.IsBogon || got.Result.IP != bogon {
		t.Errorf("the batch answered %+v, want a bogon naming %s as written", got, bogon)
	}
	if stub.count() != 0 {
		t.Errorf("a bogon sent %d request(s), want none", stub.count())
	}
}
