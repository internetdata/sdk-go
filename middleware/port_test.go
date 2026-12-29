// A visitor's address as a proxy writes it, with its port or in brackets, held
// to the shared corpus's forwardedPort section.

package middleware_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/internetdata/sdk-go/v3/middleware"
)

type forwardedPort struct {
	Why   string `json:"why"`
	Cases []struct {
		Name    string `json:"name"`
		Address string `json:"address"`
		Asked   string `json:"asked"`
	} `json:"cases"`
	Expect struct {
		Blocked  bool `json:"blocked"`
		Requests int  `json:"requests"`
	} `json:"expect"`
	Private struct {
		Address  string `json:"address"`
		Names    string `json:"names"`
		Requests int    `json:"requests"`
		Warnings int    `json:"warnings"`
	} `json:"private"`
}

func corpusForwardedPort(t *testing.T) forwardedPort {
	t.Helper()
	var data struct {
		Middleware struct {
			ForwardedPort forwardedPort `json:"forwardedPort"`
		} `json:"middleware"`
	}
	if err := json.Unmarshal(readCorpus(t), &data); err != nil {
		t.Fatalf("parsing the corpus: %v", err)
	}
	c := data.Middleware.ForwardedPort
	if len(c.Cases) == 0 || c.Private.Address == "" {
		t.Fatalf("the corpus carries %+v, want its cases and a private address", c)
	}
	return c
}

// An origin answering every address as a VPN, keeping the paths it was asked.
type vpnOrigin struct {
	mu     sync.Mutex
	paths  []string
	server *httptest.Server
}

func newVPNOrigin(t *testing.T) *vpnOrigin {
	t.Helper()
	body := freeAnswer(t)
	body["is_vpn"] = true
	answering := serving(t, body, nil)
	origin := &vpnOrigin{}
	origin.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin.mu.Lock()
		origin.paths = append(origin.paths, strings.TrimPrefix(r.URL.Path, "/"))
		origin.mu.Unlock()
		answering.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(origin.server.Close)
	return origin
}

func (o *vpnOrigin) asked() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.paths)
}

var headerSelectors = middleware.BindSelectors(func(header http.Header) middleware.RequestView {
	return middleware.RequestView{
		Header:      header.Get,
		FrameworkIP: func() string { return header.Get("X-Peer") },
	}
})

func TestCorpusAnAddressIsReadWithoutItsPort(t *testing.T) {
	c := corpusForwardedPort(t)
	selectors := []struct {
		name, header string
		selector     middleware.IPSelector[http.Header]
	}{
		{"default", "X-Peer", headerSelectors.Default},
		{"xff", "X-Forwarded-For", headerSelectors.XFF(1)},
		{"header", "X-Client-IP", headerSelectors.Header("X-Client-IP")},
		{"own", "X-Own", func(header http.Header) string { return " " + header.Get("X-Own") + "\t" }},
	}
	for _, s := range selectors {
		for _, sent := range c.Cases {
			t.Run(s.name+"/"+sent.Name, func(t *testing.T) {
				origin := newVPNOrigin(t)
				core, err := middleware.New(middleware.Options[http.Header]{
					APIKey:         "key",
					BaseURL:        origin.server.URL,
					BlockCondition: middleware.Conditions{{"is_vpn": true}},
				}, s.selector)
				if err != nil {
					t.Fatalf("New: %v", err)
				}
				header := http.Header{}
				header.Set(s.header, sent.Address)
				lookup, err := core.Evaluate(t.Context(), header)
				if err != nil || lookup.Err != nil {
					t.Fatalf("%q: Evaluate = %+v, %v (%s)", sent.Address, lookup, err, c.Why)
				}
				if lookup.Blocked != c.Expect.Blocked {
					t.Errorf("%q: Blocked = %v, want %v", sent.Address, lookup.Blocked, c.Expect.Blocked)
				}
				if asked := origin.asked(); len(asked) != c.Expect.Requests || asked[0] != sent.Asked {
					t.Errorf("%q: asked for %q, want %q once", sent.Address, asked, sent.Asked)
				}
				if lookup.IP != sent.Asked {
					t.Errorf("%q: handed the app %q, want %q", sent.Address, lookup.IP, sent.Asked)
				}
			})
		}
	}
}

func TestCorpusAPrivateAddressWithItsPortIsNotPublic(t *testing.T) {
	c := corpusForwardedPort(t).Private
	origin := newVPNOrigin(t)
	logs := &journal{}
	core, err := middleware.New(middleware.Options[http.Header]{
		APIKey:         "key",
		BaseURL:        origin.server.URL,
		BlockCondition: middleware.Conditions{{"is_vpn": true}},
		Logger:         slog.New(logs),
	}, headerSelectors.XFF(1))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	header := http.Header{}
	header.Set("X-Forwarded-For", c.Address)
	lookup, err := core.Evaluate(t.Context(), header)
	if err != nil || lookup.Err != nil || lookup.IP != c.Names {
		t.Fatalf("%q: Evaluate = %+v, %v, want it read as %s", c.Address, lookup, err, c.Names)
	}
	if asked := origin.asked(); len(asked) != c.Requests {
		t.Errorf("asked for %q, want %d requests", asked, c.Requests)
	}
	seen := logs.seen()
	if len(seen) != c.Warnings || !strings.Contains(seen[0].msg, "as "+c.Names+", which is not a public address") {
		t.Errorf("warned %q, want %d warning naming %s", seen, c.Warnings, c.Names)
	}
}

// A proxy writes a new port for each connection, so the crawler agents an
// address may be looked up with are counted on the address alone.
func TestEveryPortOfAnAddressSharesItsCrawlerAgents(t *testing.T) {
	origin := newVPNOrigin(t)
	core, err := middleware.New(middleware.Options[http.Header]{
		APIKey:    "key",
		BaseURL:   origin.server.URL,
		AllowBots: true,
		Logger:    slog.New(&journal{}),
	}, headerSelectors.XFF(1))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var withheld []bool
	for n := range middleware.MaxAgentsPerAddress + 1 {
		header := http.Header{}
		header.Set("X-Forwarded-For", fmt.Sprintf("45.83.91.1:%d", 50000+n))
		lookup, err := core.EvaluateAgent(t.Context(), header, fmt.Sprintf("Googlebot/%d.1", n))
		if err != nil {
			t.Fatalf("EvaluateAgent: %v", err)
		}
		withheld = append(withheld, lookup.AgentWithheld)
	}
	want := make([]bool, middleware.MaxAgentsPerAddress+1)
	want[middleware.MaxAgentsPerAddress] = true
	if !slices.Equal(withheld, want) {
		t.Errorf("withheld %v, want %v", withheld, want)
	}
}
