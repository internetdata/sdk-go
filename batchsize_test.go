// No batch request passes the body the API reads, so an over-long line costs
// no other address its answer.

package internetdata

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
)

const apiBodyLimit = 524_288

// limitedOrigin answers POST /batch as the API does: a body past the limit is
// refused whole.
func limitedOrigin(t *testing.T) (string, func() []int) {
	var mu sync.Mutex
	var sizes []int
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		sizes = append(sizes, len(body))
		mu.Unlock()
		if len(body) > apiBodyLimit {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			_, _ = io.WriteString(w, `{"error":"request entity too large"}`)
			return
		}
		var asked struct{ Ips []string }
		if err := json.Unmarshal(body, &asked); err != nil {
			t.Errorf("an unreadable batch: %v", err)
		}
		results, failed := map[string]any{}, map[string]any{}
		for _, ip := range asked.Ips {
			if _, err := netip.ParseAddr(ip); err != nil {
				failed[ip] = map[string]any{"status": 400, "error": "not an IP address"}
				continue
			}
			answer := maps.Clone(corpusBody("free-answer"))
			answer["ip"] = ip
			results[ip] = answer
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results, "errors": failed})
	}))
	t.Cleanup(origin.Close)
	return origin.URL, func() []int {
		mu.Lock()
		defer mu.Unlock()
		return sizes
	}
}

func TestABatchRequestNeverPassesTheBodyLimit(t *testing.T) {
	address := func(i int) string { return fmt.Sprintf("1.%d.%d.1", 1+i/250, i%250) }
	for name, c := range map[string]struct {
		good, junk int
		line       string
		agent      string
		requests   int
	}{
		"over-long lines": {good: 940, junk: 60, line: strings.Repeat("x", 9000), requests: 2},
		// Each of these three is six bytes in a body.
		"lines that are escaped": {good: 940, junk: 60, line: strings.Repeat("<>&", 500), requests: 2},
		"long user agents":       {good: 1000, agent: strings.Repeat("\"", 600), requests: 3},
	} {
		for how, options := range map[string][]Option{"cached": nil, "uncached": {WithoutCache()}} {
			t.Run(name+", "+how, func(t *testing.T) {
				base, sizes := limitedOrigin(t)
				client, err := New(append(options, WithBaseURL(base))...)
				if err != nil {
					t.Fatalf("New: %v", err)
				}
				var ips []string
				agents := map[string]string{}
				for i := range c.good {
					ips = append(ips, address(i))
					agents[address(i)] = c.agent
				}
				for i := range c.junk {
					line := fmt.Sprintf("%s%d", c.line, i)
					// Spread through the batch, as a log's junk is.
					ips = append(ips[:i*15], append([]string{line}, ips[i*15:]...)...)
				}

				answers, err := client.LookupBatch(t.Context(), ips, UserAgents(agents))
				if err != nil {
					t.Fatalf("LookupBatch: %v", err)
				}
				answered := 0
				for i := range c.good {
					if got := answers[address(i)]; got.Err == nil && got.Result != nil && got.Result.IP == address(i) {
						answered++
					}
				}
				if answered != c.good {
					t.Errorf("%d of %d good addresses answered", answered, c.good)
				}
				for _, size := range sizes() {
					if size > apiBodyLimit {
						t.Errorf("sent a body of %d bytes", size)
					}
				}
				if got := len(sizes()); got != c.requests {
					t.Errorf("sent %d request(s), want %d", got, c.requests)
				}
			})
		}
	}
}

// An entry too long for any request goes alone, and the refusal is its own.
func TestAnEntryTooLongForABatchFailsAlone(t *testing.T) {
	long := strings.Repeat("x", 600_000)
	for how, options := range map[string][]Option{"cached": nil, "uncached": {WithoutCache()}} {
		t.Run(how, func(t *testing.T) {
			base, sizes := limitedOrigin(t)
			client, err := New(append(options, WithBaseURL(base))...)
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			answers, err := client.LookupBatch(t.Context(), []string{"1.1.1.1", long, "8.8.8.8"})
			if err != nil {
				t.Fatalf("LookupBatch: %v", err)
			}
			for _, ip := range []string{"1.1.1.1", "8.8.8.8"} {
				if got := answers[ip]; got.Err != nil || got.Result == nil {
					t.Errorf("%s: %v, want an answer", ip, got.Err)
				}
			}
			var refused *Error
			if !errors.As(answers[long].Err, &refused) || refused.StatusCode != http.StatusRequestEntityTooLarge ||
				refused.Kind != KindBadRequest {
				t.Errorf("the long entry: %v, want the API's 413", answers[long].Err)
			}
			if got := len(sizes()); got != 3 {
				t.Errorf("sent %d request(s), want 3", got)
			}
		})
	}
}
