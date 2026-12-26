// The corpus's Retry-After values, unreadable answers and texts that are no
// address, each served by or sent to a local origin, so net/http reads it as it
// would the API's.

package internetdata

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type corpusText struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

type servedCorpus struct {
	NotAddresses struct {
		Texts  []string `json:"texts"`
		Expect struct {
			Kind          string `json:"kind"`
			Retryable     bool   `json:"retryable"`
			Requests      int32  `json:"requests"`
			MessageStarts string `json:"messageStarts"`
		} `json:"expect"`
	} `json:"notAddresses"`
	RetryAfter struct {
		Status int             `json:"status"`
		Body   json.RawMessage `json:"body"`
		Cases  []struct {
			Value  string `json:"value"`
			Expect string `json:"expect"`
		} `json:"cases"`
	} `json:"retryAfter"`
	Unreadable struct {
		Status int `json:"status"`
		Expect struct {
			Kind      string `json:"kind"`
			Retryable bool   `json:"retryable"`
		} `json:"expect"`
		Controls []corpusText `json:"controls"`
		Cases    []corpusText `json:"cases"`
	} `json:"unreadable"`
	Lookup []struct {
		Name   string         `json:"name"`
		Call   string         `json:"call"`
		Status int            `json:"status"`
		Body   map[string]any `json:"body"`
	} `json:"lookup"`
}

func served(t *testing.T) servedCorpus {
	t.Helper()
	raw, err := os.ReadFile("testdata/testdata.json")
	if err != nil {
		t.Fatalf("reading the corpus: %v", err)
	}
	var data servedCorpus
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatalf("parsing the corpus: %v", err)
	}
	return data
}

// An origin that answers every request alike, and a count of what it was asked.
func answeringOrigin(t *testing.T, status int, header http.Header, body []byte) (string, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		maps.Copy(w.Header(), header)
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(origin.Close)
	return origin.URL, &requests
}

func TestCorpusTextThatIsNoAddressIsRefusedWithNothingSent(t *testing.T) {
	section := served(t).NotAddresses
	if len(section.Texts) == 0 {
		t.Fatal("no notAddresses in the corpus")
	}
	url, requests := answeringOrigin(t, http.StatusOK, nil, []byte(`{}`))
	client, err := New(WithBaseURL(url))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, text := range section.Texts {
		t.Run(strconv.Quote(text), func(t *testing.T) {
			_, err := client.Lookup(t.Context(), text)
			var apiErr *Error
			if !errors.As(err, &apiErr) {
				t.Fatalf("Lookup = %v, want an *Error", err)
			}
			if string(apiErr.Kind) != section.Expect.Kind || apiErr.Retryable() != section.Expect.Retryable ||
				apiErr.StatusCode != 0 {
				t.Errorf("got %v, want a %s with no status", apiErr, section.Expect.Kind)
			}
			rest, ok := strings.CutPrefix(apiErr.Message, section.Expect.MessageStarts)
			if !ok || rest != "LookupASN, and a domain with LookupDomain" {
				t.Errorf("Message = %q", apiErr.Message)
			}
			if got := requests.Load(); got != section.Expect.Requests {
				t.Errorf("sent %d request(s), want %d", got, section.Expect.Requests)
			}
		})
	}
}

func TestCorpusRetryAfterIsReadAsHTTPWritesIt(t *testing.T) {
	section := served(t).RetryAfter
	if len(section.Cases) == 0 {
		t.Fatal("no retryAfter in the corpus")
	}
	for _, c := range section.Cases {
		t.Run(c.Value, func(t *testing.T) {
			url, requests := answeringOrigin(t, section.Status, http.Header{"Retry-After": {c.Value}}, section.Body)
			client, err := New(WithBaseURL(url), WithRetries(1))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			want, sent := KindRateLimited, int32(2)
			if c.Expect == "quota" {
				want, sent = KindQuotaExceeded, 1
			}
			// A header waited out as given would hold the call for weeks.
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			_, err = client.Lookup(ctx, "1.1.1.1")

			var apiErr *Error
			if !errors.As(err, &apiErr) || apiErr.Kind != want {
				t.Errorf("%v, want %s", err, want)
			}
			if got := requests.Load(); got != sent {
				t.Errorf("sent %d request(s), want %d", got, sent)
			}
		})
	}
}

func TestCorpusAnAnswerThatCannotBeReadIsAServerError(t *testing.T) {
	section := served(t).Unreadable
	if len(section.Controls) == 0 || len(section.Cases) == 0 {
		t.Fatal("no unreadable in the corpus")
	}
	lookup := func(t *testing.T, text string) (*Result, int32, error) {
		t.Helper()
		header := http.Header{"Content-Type": {"application/json"}}
		url, requests := answeringOrigin(t, section.Status, header, []byte(text))
		client, err := New(WithBaseURL(url), WithRetries(1))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		result, err := client.Lookup(t.Context(), "146.70.116.130")
		return result, requests.Load(), err
	}
	// The controls answer, so a refusal below is the body's doing.
	for _, c := range section.Controls {
		t.Run("control "+c.Name, func(t *testing.T) {
			if result, _, err := lookup(t, c.Text); err != nil || result == nil {
				t.Errorf("%v, want it to answer", err)
			}
		})
	}
	for _, c := range section.Cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			_, sent, err := lookup(t, c.Text)
			var apiErr *Error
			if !errors.As(err, &apiErr) || string(apiErr.Kind) != section.Expect.Kind ||
				apiErr.Retryable() != section.Expect.Retryable || apiErr.StatusCode != section.Status {
				t.Fatalf("%v, want a %s of status %d", err, section.Expect.Kind, section.Status)
			}
			if sent != 2 {
				t.Errorf("sent %d request(s) with 1 retry, want 2", sent)
			}
		})
	}
}

// No member of an address's, an AS's or a domain's answer may be null, at any
// depth, but a place's point: each of the corpus's answers is served with one
// member or list entry at a time made null.
func TestANullAnywhereInALookupsAnswerIsUnreadable(t *testing.T) {
	calls := map[string]func(*Client, context.Context) error{
		"lookup": func(c *Client, ctx context.Context) error {
			_, err := c.Lookup(ctx, "146.70.116.130")
			return err
		},
		"lookupAsn": func(c *Client, ctx context.Context) error {
			_, err := c.LookupASN(ctx, 9009)
			return err
		},
		"lookupDomain": func(c *Client, ctx context.Context) error {
			_, err := c.LookupDomain(ctx, "example.com")
			return err
		},
	}
	held := map[string]int{}
	for _, c := range served(t).Lookup {
		call, ok := calls[c.Call]
		if !ok || c.Status != http.StatusOK || c.Body["cap_reached"] == true {
			continue
		}
		for path, text := range nulled(t, c.Body) {
			held[c.Call]++
			transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: text}
			err := call(fixedClient(t, transport, WithRetries(0)), t.Context())
			if path == ".place.latitude" || path == ".place.longitude" {
				if err != nil {
					t.Errorf("%s with %s null: %v, want it read", c.Name, path, err)
				}
				continue
			}
			var apiErr *Error
			if !errors.As(err, &apiErr) || apiErr.Kind != KindServerError {
				t.Errorf("%s with %s null: %v, want a server_error", c.Name, path, err)
			}
		}
	}
	for call := range calls {
		if held[call] == 0 {
			t.Errorf("no %s answer was held", call)
		}
	}
}

// Every copy of body with one member or list entry null, by its path.
func nulled(t *testing.T, body map[string]any) map[string]string {
	t.Helper()
	out := map[string]string{}
	emit := func(path string) {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		out[path] = string(encoded)
	}
	var walk func(node any, path string)
	walk = func(node any, path string) {
		switch v := node.(type) {
		case map[string]any:
			for _, key := range slices.Sorted(maps.Keys(v)) {
				child := v[key]
				if child == nil {
					continue
				}
				v[key] = nil
				emit(path + "." + key)
				v[key] = child
				walk(child, path+"."+key)
			}
		case []any:
			for i, child := range v {
				v[i] = nil
				emit(path + "[" + strconv.Itoa(i) + "]")
				v[i] = child
				walk(child, path+"["+strconv.Itoa(i)+"]")
			}
		}
	}
	walk(body, "")
	return out
}
