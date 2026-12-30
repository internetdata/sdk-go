package internetdata

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Answers every request with one fixed response, its body bytes exactly as
// given, and counts the requests: what a proxy in front of the API, or an API
// having a bad day, sends back.
type fixedTransport struct {
	status      int
	contentType string
	body        string
	mu          sync.Mutex
	requests    int
}

func (f *fixedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.requests++
	f.mu.Unlock()
	header := http.Header{}
	if f.contentType != "" {
		header.Set("Content-Type", f.contentType)
	}
	return &http.Response{
		StatusCode: f.status,
		Status:     http.StatusText(f.status),
		Header:     header,
		Body:       io.NopCloser(bytes.NewReader([]byte(f.body))),
		Request:    req,
	}, nil
}

func (f *fixedTransport) sent() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests
}

// Every call that reads a JSON answer, each reduced to its error. A batch's is
// the error its first address carries.
var answeringCalls = map[string]func(ctx context.Context, c *Client) error{
	"Lookup": func(ctx context.Context, c *Client) error {
		_, err := c.Lookup(ctx, "45.83.91.1")
		return err
	},
	"LookupASN": func(ctx context.Context, c *Client) error {
		_, err := c.LookupASN(ctx, 9009)
		return err
	},
	"LookupDomain": func(ctx context.Context, c *Client) error {
		_, err := c.LookupDomain(ctx, "example.com")
		return err
	},
	"MyIP": func(ctx context.Context, c *Client) error {
		_, err := c.MyIP(ctx)
		return err
	},
	"MyEntitlement": func(ctx context.Context, c *Client) error {
		_, err := c.MyEntitlement(ctx)
		return err
	},
	"LookupBatch": func(ctx context.Context, c *Client) error {
		answers, err := c.LookupBatch(ctx, []string{"45.83.91.1", "45.83.91.2"})
		if err != nil {
			return err
		}
		return answers["45.83.91.1"].Err
	},
	"Database.List": func(ctx context.Context, c *Client) error {
		_, err := c.Database.List(ctx)
		return err
	},
	"Database.Metadata": func(ctx context.Context, c *Client) error {
		_, err := c.Database.Metadata(ctx, "bogon_ip_v1")
		return err
	},
	"Database.Checksums": func(ctx context.Context, c *Client) error {
		_, err := c.Database.Checksums(ctx, "bogon_ip_v1", FormatCSVGZ)
		return err
	},
	"Database.Downloads": func(ctx context.Context, c *Client) error {
		_, err := c.Database.Downloads(ctx, 5)
		return err
	},
	"Oauth.Metadata": func(ctx context.Context, c *Client) error {
		_, err := c.Oauth.Metadata(ctx)
		return err
	},
	"Oauth.DeviceAuthorization": func(ctx context.Context, c *Client) error {
		_, err := c.Oauth.DeviceAuthorization(ctx, "cid", DeviceAuthorizationOptions{})
		return err
	},
}

func fixedClient(t *testing.T, transport *fixedTransport, opts ...Option) *Client {
	t.Helper()
	client, err := New(append([]Option{
		WithHTTPClient(&http.Client{Transport: transport}), WithoutCache(), WithRetries(1),
	}, opts...)...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return client
}

func assertKind(t *testing.T, err error, kind ErrorKind, status int) {
	t.Helper()
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v (%T), want an *Error", err, err)
	}
	if apiErr.Kind != kind || apiErr.StatusCode != status {
		t.Errorf("err = %s with status %d, want %s with status %d", apiErr.Kind, apiErr.StatusCode, kind, status)
	}
}

// A 2xx a call cannot read as its answer is the server failing, so it is the
// SDK's own server_error, carrying the status, and retried like a 5xx.
func TestAnUnreadable2xxIsARetriedServerErrorCarryingItsStatus(t *testing.T) {
	bodies := map[string]struct{ contentType, body string }{
		"an HTML page":                 {"text/html", "<html>proxy</html>"},
		"an HTML page labeled as JSON": {"application/json", "<html>proxy</html>"},
		"an empty body":                {"application/json", ""},
		"null":                         {"application/json", "null"},
		"an array":                     {"application/json", "[]"},
		"an empty object":              {"application/json", "{}"},
		"a string":                     {"application/json", `"ok"`},
	}
	for name, call := range answeringCalls {
		for what, body := range bodies {
			t.Run(name+" given "+what, func(t *testing.T) {
				t.Parallel()
				transport := &fixedTransport{status: http.StatusOK, contentType: body.contentType, body: body.body}
				assertKind(t, call(t.Context(), fixedClient(t, transport)), KindServerError, http.StatusOK)
				if got := transport.sent(); got != 2 {
					t.Errorf("sent %d requests, want 2: the answer is retried", got)
				}
			})
		}
	}
}

// A member the spec requires, sent as null, missing or of the wrong type, makes
// the answer unreadable, and so does an object served short of one, a whois
// record, an AS prefix or a company's domain. json.Unmarshal would read each as
// a zero value. The company and the abuse contact are no longer required whole:
// an answer without either is read, and one with either is held to its members.
func TestAnAnswerMissingARequiredMemberIsUnreadable(t *testing.T) {
	basics := func(members map[string]any) string {
		answer := answerAbout("45.83.91.1", nil)
		for name, value := range members {
			if value == nil {
				delete(answer, name)
				continue
			}
			answer[name] = value
		}
		encoded, _ := json.Marshal(answer)
		return string(encoded)
	}
	asn := func(members map[string]any) string {
		answer := corpusBody("asn-paid-answer")
		maps.Copy(answer, members)
		encoded, _ := json.Marshal(answer)
		return string(encoded)
	}
	domain := func(members map[string]any) string {
		answer := corpusBody("domain-paid-answer")
		maps.Copy(answer, members)
		encoded, _ := json.Marshal(answer)
		return string(encoded)
	}
	ipRanges := func(members map[string]any) string {
		held := map[string]any{"domain": "example.com", "redirects_to": "", "total": 1, "ipv4": 256,
			"ranges": []any{map[string]any{"range": "192.0.2.0/24", "name": "EXAMPLE-NET", "country": "US"}}}
		maps.Copy(held, members)
		return domain(map[string]any{"ip_ranges": held})
	}
	oneRange := func(members map[string]any) []any {
		held := map[string]any{"range": "192.0.2.0/24", "name": "EXAMPLE-NET", "country": "US"}
		maps.Copy(held, members)
		return []any{held}
	}
	oneDomain := func(members map[string]any) []any {
		held := map[string]any{"domain": "example.com", "total": 1, "ipv4": 256}
		for name, value := range members {
			if value == nil {
				delete(held, name)
				continue
			}
			held[name] = value
		}
		return []any{held}
	}
	cases := []struct {
		call, name, body string
	}{
		{"Lookup", "ip null", basics(map[string]any{"ip": json.RawMessage("null")})},
		{"Lookup", "is_tor missing", basics(map[string]any{"is_tor": nil})},
		{"Lookup", "is_tor a string", basics(map[string]any{"is_tor": "yes"})},
		{"Lookup", "tor missing", basics(map[string]any{"tor": nil})},
		{"Lookup", "whois short of a key", basics(map[string]any{"whois": map[string]any{"id": "x"}})},
		{"Lookup", "location empty", basics(map[string]any{"location": map[string]any{}})},
		{"Lookup", "company null", basics(map[string]any{"company": json.RawMessage("null")})},
		{"MyIP", "abuse null", basics(map[string]any{"abuse": json.RawMessage("null")})},
		{"Lookup", "company short of its domain", basics(map[string]any{"company": map[string]any{"name": "M247 LTD"}})},
		{"MyIP", "abuse short of its email", basics(map[string]any{"abuse": map[string]any{}})},
		{"LookupASN", "registry missing", `{"asn":9009,"name":"M247 Europe SRL","country":"RO",` +
			`"allocated":"2005-06-06","domain":"m247global.com"}`},
		{"LookupASN", "a prefix short of a key",
			asn(map[string]any{"prefixes": []any{map[string]any{"prefix": "x"}}})},
		{"LookupASN", "hosted_domains short of total",
			asn(map[string]any{"hosted_domains": map[string]any{"domains": []any{}}})},
		{"LookupASN", "reverse_asn short of total",
			asn(map[string]any{"reverse_asn": map[string]any{"domains": []any{}}})},
		{"LookupASN", "reverse_asn total a string",
			asn(map[string]any{"reverse_asn": map[string]any{"total": "2", "domains": []any{}}})},
		{"Lookup", "reverse_ip short of total",
			basics(map[string]any{"reverse_ip": map[string]any{"domains": []any{}}})},
		{"MyIP", "reverse_ip domains holding a number",
			basics(map[string]any{"reverse_ip": map[string]any{"total": 1, "domains": []any{7}}})},
		{"LookupASN", "upstreams holding a string", asn(map[string]any{"upstreams": []any{"174"}})},
		{"LookupDomain", "has_mx missing", `{"domain":"example.com","is_registered":true,"has_a":true,` +
			`"has_aaaa":true,"has_ns":true,"has_cname":false}`},
		{"LookupDomain", "a hosting entry short of its asn",
			domain(map[string]any{"hosting": []any{map[string]any{"ip": "192.0.2.10"}}})},
		{"LookupDomain", "a hosting entry's asn short of a key", domain(map[string]any{"hosting": []any{
			map[string]any{"ip": "192.0.2.10", "asn": map[string]any{"asn": 64496}}}})},
		{"LookupDomain", "cohosted_domains total a string", domain(map[string]any{"cohosted_domains": map[string]any{
			"ip": "192.0.2.10", "total": "3", "domains": []any{}}})},
		{"LookupDomain", "reverse_ip total a string", domain(map[string]any{"reverse_ip": map[string]any{
			"ip": "192.0.2.10", "total": "3", "domains": []any{}}})},
		{"LookupDomain", "reverse_ip short of its ip", domain(map[string]any{"reverse_ip": map[string]any{
			"total": 3, "domains": []any{}}})},
		{"LookupDomain", "reverse_ns short of total", domain(map[string]any{"reverse_ns": map[string]any{
			"domains": []any{}}})},
		{"LookupDomain", "reverse_mx domains null", domain(map[string]any{"reverse_mx": map[string]any{
			"total": 0, "domains": nil}})},
		{"LookupDomain", "company short of its country", domain(map[string]any{"company": map[string]any{
			"name": "Example Corp", "domain": "example.com", "type": "business"}})},
		{"LookupDomain", "company a string", domain(map[string]any{"company": "Example Corp"})},
		{"LookupDomain", "web short of its links", domain(map[string]any{"web": map[string]any{
			"url": "https://example.com/", "title": "", "description": "", "last_seen": "2026-11-18"}})},
		{"LookupDomain", "web links hosts null", domain(map[string]any{"web": map[string]any{
			"url": "https://example.com/", "title": "", "description": "", "last_seen": "2026-11-18",
			"links": map[string]any{"total": 0, "hosts": nil}}})},
		{"LookupDomain", "redirects short of domains", domain(map[string]any{"redirects": map[string]any{"total": 2}})},
		{"LookupDomain", "backlinks holding a number", domain(map[string]any{"backlinks": map[string]any{
			"total": 1, "domains": []any{7}}})},
		{"LookupDomain", "an ip_ranges range null", ipRanges(map[string]any{"ranges": []any{nil}})},
		{"LookupDomain", "an ip_ranges range short of its name", ipRanges(map[string]any{"ranges": []any{
			map[string]any{"range": "192.0.2.0/24", "country": "US"}}})},
		{"LookupDomain", "an ip_ranges range's country a number", ipRanges(map[string]any{
			"ranges": oneRange(map[string]any{"country": 5})})},
		{"LookupDomain", "an ip_ranges range's domain a number", ipRanges(map[string]any{
			"ranges": oneRange(map[string]any{"domain": 5})})},
		{"LookupDomain", "ip_ranges domains a string", ipRanges(map[string]any{"domains": "example.com"})},
		{"LookupDomain", "ip_ranges domains an object", ipRanges(map[string]any{"domains": map[string]any{}})},
		{"LookupDomain", "an ip_ranges domains entry null", ipRanges(map[string]any{"domains": []any{nil}})},
		{"LookupDomain", "an ip_ranges domains entry short of its domain", ipRanges(map[string]any{
			"domains": oneDomain(map[string]any{"domain": nil})})},
		{"LookupDomain", "an ip_ranges domains entry short of its total", ipRanges(map[string]any{
			"domains": oneDomain(map[string]any{"total": nil})})},
		{"LookupDomain", "an ip_ranges domains entry short of its ipv4", ipRanges(map[string]any{
			"domains": oneDomain(map[string]any{"ipv4": nil})})},
		{"LookupDomain", "an ip_ranges domains entry's domain a number", ipRanges(map[string]any{
			"domains": oneDomain(map[string]any{"domain": 5})})},
		{"LookupDomain", "an ip_ranges domains entry's total a string", ipRanges(map[string]any{
			"domains": oneDomain(map[string]any{"total": "x"})})},
		{"LookupDomain", "an ip_ranges domains entry's ipv4 a fraction", ipRanges(map[string]any{
			"domains": oneDomain(map[string]any{"ipv4": 1.5})})},
		{"MyEntitlement", "usage missing", `{"org_id":"85bb51e4-2eb6-4a31-8e4d-02ba8b98fe61",` +
			`"apikey":{"id":"0ab424cc-7619-4dad-b027-afacdc2cedb0","expires":null,"allowed_cidrs":[]},` +
			`"plan":{"key":"max","name":"Max","tier":"max"}}`},
		{"MyEntitlement", "plan name missing", `{"org_id":"85bb51e4-2eb6-4a31-8e4d-02ba8b98fe61",` +
			`"apikey":{"id":"0ab424cc-7619-4dad-b027-afacdc2cedb0","expires":null,"allowed_cidrs":[]},` +
			`"plan":{"key":"max","tier":"max"},"usage":{"requests":1,"quota":5,"hard_limit":null,` +
			`"window_start":"2026-11-01T00:00:00Z","window_end":"2026-12-01T00:00:00Z"}}`},
	}
	for _, c := range cases {
		t.Run(c.call+" "+c.name, func(t *testing.T) {
			t.Parallel()
			transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: c.body}
			err := answeringCalls[c.call](t.Context(), fixedClient(t, transport))
			assertKind(t, err, KindServerError, http.StatusOK)
			if got := transport.sent(); got != 2 {
				t.Errorf("sent %d requests, want 2", got)
			}
		})
	}
}

// The AS's country and RPKI status are on every answer the API serves, so one
// without either, or with either null, is unreadable, though overlay.yaml keeps
// both pointers in the public Asn. The members are read off overlay.yaml, so a
// member it holds that way that the decoder does not refuse fails here.
// Through v2.16.0 each such answer was read, the member nil.
func TestAnAnswerWithoutTheASsCountryOrRPKIStatusIsUnreadable(t *testing.T) {
	overlay, err := os.ReadFile("overlay.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var held []string
	for _, m := range regexp.MustCompile(`schemas\.Asn\.required\[\?\(@ == '(\w+)'\)\]`).FindAllStringSubmatch(string(overlay), -1) {
		held = append(held, m[1])
	}
	if !slices.Equal(held, []string{"country", "rpki_status"}) {
		t.Fatalf("overlay.yaml holds Asn's %v as optional, want country and rpki_status", held)
	}
	withAS := func(asn map[string]any) map[string]any {
		return answerAbout("45.83.91.1", map[string]any{"asn": asn})
	}
	whole := func() map[string]any {
		return map[string]any{"asn": 9009, "name": "M247 Europe SRL", "domain": "m247global.com",
			"type": "hosting", "prefix": "45.83.91.0/24", "country": "RO", "rpki_status": "valid"}
	}
	encode := func(v any) string {
		encoded, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	domainWith := func(asn map[string]any) string {
		answer := corpusBody("domain-paid-answer")
		answer["hosting"] = []any{map[string]any{"ip": "192.0.2.10", "asn": asn}}
		return encode(answer)
	}
	for _, call := range []string{"Lookup", "MyIP"} {
		transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: encode(withAS(whole()))}
		if err := answeringCalls[call](t.Context(), fixedClient(t, transport)); err != nil {
			t.Fatalf("%s of a whole AS: %v", call, err)
		}
	}
	transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: domainWith(whole())}
	if err := answeringCalls["LookupDomain"](t.Context(), fixedClient(t, transport)); err != nil {
		t.Fatalf("LookupDomain of a whole AS: %v", err)
	}
	for _, member := range held {
		for _, value := range []any{"absent", nil} {
			asn := whole()
			if value == "absent" {
				delete(asn, member)
			} else {
				asn[member] = value
			}
			t.Run(fmt.Sprintf("%s %v", member, value), func(t *testing.T) {
				bodies := map[string]string{"Lookup": encode(withAS(asn)), "MyIP": encode(withAS(asn)),
					"LookupDomain": domainWith(asn)}
				for call, body := range bodies {
					transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: body}
					assertKind(t, answeringCalls[call](t.Context(), fixedClient(t, transport)), KindServerError, http.StatusOK)
					if got := transport.sent(); got != 2 {
						t.Errorf("%s sent %d requests, want 2", call, got)
					}
				}
				good := answerAbout("45.83.91.2", map[string]any{"asn": whole()})
				transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: `{"results":{` +
					`"45.83.91.1":` + encode(withAS(asn)) + `,"45.83.91.2":` + encode(good) + `},"errors":{}}`}
				answers, err := fixedClient(t, transport).LookupBatch(t.Context(), []string{"45.83.91.1", "45.83.91.2"})
				if err != nil {
					t.Fatalf("LookupBatch: %v", err)
				}
				assertKind(t, answers["45.83.91.1"].Err, KindServerError, http.StatusOK)
				if got := answers["45.83.91.2"]; got.Err != nil || *got.Result.Asn.Country != "RO" {
					t.Errorf("45.83.91.2 = %+v, want its answer", got)
				}
			})
		}
	}
}

// A batch entry the client cannot read is that address's error alone, and the
// chunk's other answers stand.
func TestABatchEntryItCannotReadIsThatAddressesErrorAlone(t *testing.T) {
	good, _ := json.Marshal(answerAbout("45.83.91.1", map[string]any{"is_vpn": true}))
	for _, entry := range []string{`"x"`, `{"is_vpn":false}`, `null`} {
		t.Run(entry, func(t *testing.T) {
			transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: `{"results":{` +
				`"45.83.91.1":` + string(good) + `,"45.83.91.2":` + entry + `},"errors":{}}`}
			answers, err := fixedClient(t, transport).LookupBatch(t.Context(), []string{"45.83.91.1", "45.83.91.2"})
			if err != nil {
				t.Fatalf("LookupBatch: %v", err)
			}
			if got := answers["45.83.91.1"]; got.Err != nil || got.Result == nil || !BoolValue(got.Result.IsVpn) {
				t.Errorf("45.83.91.1 = %+v, want its answer", got)
			}
			assertKind(t, answers["45.83.91.2"].Err, KindServerError, http.StatusOK)
			if got := transport.sent(); got != 1 {
				t.Errorf("sent %d requests, want 1: an entry is never retried on its own", got)
			}
		})
	}
}

// A 4xx is classified by its status before anything decodes its body, so a
// proxy's page labeled as JSON is the refusal it is, sent once.
func TestA4xxWhoseBodyIsNotTheAPIsIsClassifiedByItsStatus(t *testing.T) {
	cases := []struct {
		status int
		body   string
		kind   ErrorKind
	}{
		{http.StatusUnauthorized, "<html>401</html>", KindUnauthorized},
		{http.StatusForbidden, "", KindForbidden},
		{http.StatusNotFound, "<html>404</html>", KindBadRequest},
		{http.StatusTooManyRequests, "<html>429</html>", KindQuotaExceeded},
	}
	calls := map[string]func(ctx context.Context, c *Client) error{
		"Database.DownloadURL": func(ctx context.Context, c *Client) error {
			_, err := c.Database.DownloadURL(ctx, "bogon_ip_v1", FormatCSVGZ)
			return err
		},
	}
	maps.Copy(calls, answeringCalls)
	for name, call := range calls {
		for _, c := range cases {
			t.Run(name+" "+http.StatusText(c.status), func(t *testing.T) {
				t.Parallel()
				transport := &fixedTransport{status: c.status, contentType: "application/json", body: c.body}
				assertKind(t, call(t.Context(), fixedClient(t, transport)), c.kind, c.status)
				if got := transport.sent(); got != 1 {
					t.Errorf("sent %d requests, want 1", got)
				}
			})
		}
	}
}

// A paid domain answer's network on each address, reverse IP, nameserver and mail
// server domains, company, home page, redirects and backlinks are read as served,
// and each is nil on the free plan, never an empty value standing for one the
// plan leaves out. The deprecated cohosted_domains still reads as it did.
func TestAPaidDomainAnswersHostingPageAndLinksAreRead(t *testing.T) {
	paid, _ := json.Marshal(corpusBody("domain-paid-answer"))
	transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: string(paid)}
	answer, err := fixedClient(t, transport).LookupDomain(t.Context(), "example.com")
	if err != nil {
		t.Fatalf("LookupDomain: %v", err)
	}
	if answer.Hosting == nil || len(*answer.Hosting) != 2 || (*answer.Hosting)[1].IP != "2001:db8::10" ||
		(*answer.Hosting)[1].Asn.Prefix != "2001:db8::/32" || (*answer.Hosting)[0].Asn.Asn != 64496 {
		t.Errorf("Hosting = %+v, want both addresses with their network", answer.Hosting)
	}
	if c := answer.ReverseIP; c == nil || c.IP != "192.0.2.10" || c.Total != 3 || len(c.Domains) != 3 {
		t.Errorf("ReverseIP = %+v", c)
	}
	if c := answer.CohostedDomains; c == nil || c.IP != "192.0.2.10" || c.Total != 3 || len(c.Domains) != 3 {
		t.Errorf("CohostedDomains = %+v", c)
	}
	if n := answer.ReverseNs; n == nil || n.Total != 0 || n.Domains == nil || len(n.Domains) != 0 {
		t.Errorf("ReverseNs = %+v, want none, an empty list", n)
	}
	if m := answer.ReverseMx; m == nil || m.Total != 1 || len(m.Domains) != 1 || m.Domains[0] != "example.net" {
		t.Errorf("ReverseMx = %+v", m)
	}
	if c := answer.Company; c == nil || c.Name != "Example Corp" || c.Domain != "example.com" ||
		c.Type != "business" || c.Country != "US" {
		t.Errorf("Company = %+v", c)
	}
	if w := answer.Web; w == nil || w.URL != "https://example.com/" || w.Title != "Example Domain" ||
		w.LastSeen != "2026-11-18" || w.Links.Total != 1 || len(w.Links.Hosts) != 1 || w.Links.Hosts[0] != "www.iana.org" {
		t.Errorf("Web = %+v", w)
	}
	if r := answer.Redirects; r == nil || r.Total != 2 || len(r.Domains) != 2 {
		t.Errorf("Redirects = %+v", r)
	}
	if b := answer.Backlinks; b == nil || b.Total != 3 || len(b.Domains) != 3 || b.Domains[2] != "wiki.example" {
		t.Errorf("Backlinks = %+v", b)
	}

	free, _ := json.Marshal(corpusBody("domain-free-answer"))
	transport = &fixedTransport{status: http.StatusOK, contentType: "application/json", body: string(free)}
	answer, err = fixedClient(t, transport).LookupDomain(t.Context(), "example.com")
	if err != nil {
		t.Fatalf("LookupDomain: %v", err)
	}
	if answer.Hosting != nil || answer.ReverseIP != nil || answer.CohostedDomains != nil || answer.ReverseNs != nil ||
		answer.ReverseMx != nil || answer.Company != nil || answer.Web != nil || answer.Redirects != nil ||
		answer.Backlinks != nil {
		t.Errorf("free answer = %+v, want the paid members nil", answer)
	}
}

// A paid domain answer's ip_ranges lists each domain its ranges are listed
// under, with that domain's counts, and a range names its own domain, each
// read as served; an answer that serves neither reads both nil, never an empty
// list or "" standing for one the answer does not carry.
func TestAPaidDomainAnswersIPRangesReadTheirDomains(t *testing.T) {
	grouped := corpusBody("domain-paid-answer")
	grouped["ip_ranges"] = map[string]any{
		"domain": "zoom.us", "redirects_to": "", "total": 3, "ipv4": 768,
		"domains": []any{
			map[string]any{"domain": "zoom.us", "total": 2, "ipv4": 512},
			map[string]any{"domain": "zoom.com", "total": 1, "ipv4": 256},
		},
		"ranges": []any{
			map[string]any{"range": "192.0.2.0/24", "name": "EXAMPLE-NET", "country": "US", "domain": "zoom.us"},
			map[string]any{"range": "198.51.100.0/24", "name": "EXAMPLE-TWO", "country": "US", "domain": "zoom.com"},
			map[string]any{"range": "203.0.113.0/24", "name": "EXAMPLE-THREE", "country": "US"},
		},
	}
	body, _ := json.Marshal(grouped)
	transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: string(body)}
	answer, err := fixedClient(t, transport).LookupDomain(t.Context(), "zoom.us")
	if err != nil {
		t.Fatalf("LookupDomain: %v", err)
	}
	r := answer.IPRanges
	if r == nil || r.Domain != "zoom.us" || r.Total != 3 || r.Ipv4 != 768 || len(r.Ranges) != 3 {
		t.Fatalf("IPRanges = %+v", r)
	}
	if r.Domains == nil || !slices.Equal(*r.Domains, []DomainIPRangesDomain{
		{Domain: "zoom.us", Total: 2, Ipv4: 512}, {Domain: "zoom.com", Total: 1, Ipv4: 256},
	}) {
		t.Errorf("Domains = %+v, want zoom.us and zoom.com with their counts", r.Domains)
	}
	if got := r.Ranges[0].Domain; got == nil || *got != "zoom.us" {
		t.Errorf("Ranges[0].Domain = %v, want zoom.us", got)
	}
	if got := r.Ranges[1].Domain; got == nil || *got != "zoom.com" {
		t.Errorf("Ranges[1].Domain = %v, want zoom.com", got)
	}
	if got := r.Ranges[2].Domain; got != nil {
		t.Errorf("Ranges[2].Domain = %q, want nil: the answer names none", *got)
	}

	// The corpus's answer serves both members, so the plain one is a copy with them deleted.
	ungrouped := corpusBody("domain-paid-answer")
	served := maps.Clone(ungrouped["ip_ranges"].(map[string]any))
	delete(served, "domains")
	ranges := slices.Clone(served["ranges"].([]any))
	for i, one := range ranges {
		bare := maps.Clone(one.(map[string]any))
		delete(bare, "domain")
		ranges[i] = bare
	}
	served["ranges"] = ranges
	ungrouped["ip_ranges"] = served
	plain, _ := json.Marshal(ungrouped)
	transport = &fixedTransport{status: http.StatusOK, contentType: "application/json", body: string(plain)}
	answer, err = fixedClient(t, transport).LookupDomain(t.Context(), "example.com")
	if err != nil {
		t.Fatalf("LookupDomain: %v", err)
	}
	if r := answer.IPRanges; r == nil || len(r.Ranges) != 2 || r.Domains != nil || r.Ranges[0].Domain != nil || r.Ranges[1].Domain != nil {
		t.Errorf("IPRanges = %+v, want both ranges and no domains served", r)
	}
}

// A paid address answer and an AS's carry reverse_ip and reverse_asn as served,
// the deprecated hosted_domains beside each, equal; a bogon's carries both empty.
func TestAPaidAnswerReadsTheReverseMembersBesideTheirDeprecatedTwins(t *testing.T) {
	address, _ := json.Marshal(corpusBody("paid-services"))
	transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: string(address)}
	result, err := fixedClient(t, transport).Lookup(t.Context(), "1.1.1.1")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	r, h := result.ReverseIP, result.HostedDomains
	if r == nil || r.Total != 23427 || r.Domains == nil || len(*r.Domains) != 10 || (*r.Domains)[1] != "vetusware.com" {
		t.Errorf("ReverseIP = %+v", r)
	}
	if h == nil || h.Total != r.Total || !slices.Equal(*h.Domains, *r.Domains) {
		t.Errorf("HostedDomains = %+v, want what ReverseIP is", h)
	}

	as, _ := json.Marshal(corpusBody("asn-paid-answer"))
	transport = &fixedTransport{status: http.StatusOK, contentType: "application/json", body: string(as)}
	answer, err := fixedClient(t, transport).LookupASN(t.Context(), 9009)
	if err != nil {
		t.Fatalf("LookupASN: %v", err)
	}
	a, h2 := answer.ReverseAsn, answer.HostedDomains
	if a == nil || a.Total != 51759 || a.Domains == nil || !slices.Equal(*a.Domains, []string{"fotopedia.com", "kissfm.ro"}) {
		t.Errorf("ReverseAsn = %+v", a)
	}
	if h2 == nil || h2.Total != a.Total || !slices.Equal(*h2.Domains, *a.Domains) {
		t.Errorf("HostedDomains = %+v, want what ReverseAsn is", h2)
	}

	bogon, err := newTestClient(t, newStub(nil)).Lookup(t.Context(), "10.0.0.1")
	if err != nil {
		t.Fatalf("Lookup of a bogon: %v", err)
	}
	if b := bogon.ReverseIP; b == nil || b.Total != 0 || b.Domains == nil || len(*b.Domains) != 0 {
		t.Errorf("a bogon's ReverseIP = %+v, want none, an empty list", b)
	}
}

// Every first_seen and last_seen that overlay.yaml keeps a string, where the
// spec gives it format: date, is held to RFC 3339's full-date on a real day, as
// the types.Date it would otherwise be is. The members are read off
// overlay.yaml, so one it keeps a string that heldDates does not hold fails
// here. Through v2.16.2 any string was read.
func TestASeenDayKeptAStringIsHeldToAFullDate(t *testing.T) {
	overlay, err := os.ReadFile("overlay.yaml")
	if err != nil {
		t.Fatal(err)
	}
	matches := regexp.MustCompile(`schemas\.(\w+)\.properties\.(\w+_seen)\.format`).FindAllStringSubmatch(string(overlay), -1)
	if len(matches) != 25 {
		t.Fatalf("overlay.yaml keeps %d seen days a string, want 25", len(matches))
	}
	held := 0
	for _, names := range heldDates {
		held += len(names)
	}
	if held != len(matches) {
		t.Errorf("heldDates holds %d members, overlay.yaml keeps %d a string", held, len(matches))
	}
	bad := []any{"x", "tomorrow", "", "2026-02-30", "2026-13-01", "2026-11-5", " 2026-11-23", "2026-11-23\n",
		"2026-11-23T00:00:00Z", "20261123", "2026-W48-1", "2026-11-٢٣", float64(20261123), true}
	for _, m := range matches {
		schema, member := m[1], m[2]
		var typ reflect.Type
		for candidate, names := range heldDates {
			if strings.EqualFold(candidate.Name(), schema) && slices.Contains(names, member) {
				typ = candidate
			}
		}
		if typ == nil {
			t.Errorf("heldDates does not hold %s.%s", schema, member)
			continue
		}
		with := func(value any) any {
			zero, err := json.Marshal(reflect.New(typ).Elem().Interface())
			if err != nil {
				t.Fatal(err)
			}
			var raw map[string]any
			if err := json.Unmarshal(zero, &raw); err != nil {
				t.Fatal(err)
			}
			for i := range typ.NumField() {
				name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
				if raw[name] == nil && typ.Field(i).Type.Kind() == reflect.Slice {
					raw[name] = []any{}
				}
			}
			for _, name := range heldDates[typ] {
				raw[name] = "2026-11-23"
			}
			raw[member] = value
			return raw
		}
		if _, ok := complete(typ, with("2026-11-23"), false, false); !ok {
			t.Errorf("%s.%s 2026-11-23 refused", schema, member)
		}
		for _, value := range bad {
			if _, ok := complete(typ, with(value), false, false); ok {
				t.Errorf("%s.%s %q read", schema, member, value)
			}
		}
	}
}

// A seen day that is no date fails the call that served it as a retried
// server_error, on each lookup, and is that address's error alone in a batch.
func TestASeenDayThatIsNoDateFailsTheCall(t *testing.T) {
	encode := func(v any) string {
		encoded, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	bot := corpusBody("paid-bot")
	botDetail := maps.Clone(bot["bot"].(map[string]any))
	botDetail["first_seen"] = "2026-02-30"
	bot["bot"] = botDetail
	asn := corpusBody("asn-paid-answer")
	prefix := maps.Clone(asn["prefixes"].([]any)[0].(map[string]any))
	prefix["first_seen"] = "2026-10-2"
	asn["prefixes"] = []any{prefix}
	domain := corpusBody("domain-paid-answer")
	dns := maps.Clone(domain["dns"].(map[string]any))
	dns["mx"] = []any{map[string]any{"priority": 10, "host": "mail.example.com", "last_seen": "tomorrow"}}
	domain["dns"] = dns
	for call, body := range map[string]string{"Lookup": encode(bot), "MyIP": encode(bot),
		"LookupASN": encode(asn), "LookupDomain": encode(domain)} {
		t.Run(call, func(t *testing.T) {
			transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: body}
			assertKind(t, answeringCalls[call](t.Context(), fixedClient(t, transport)), KindServerError, http.StatusOK)
			if got := transport.sent(); got != 2 {
				t.Errorf("sent %d requests, want 2", got)
			}
		})
	}
	good := corpusBody("paid-bot")
	good["ip"] = "45.83.91.2"
	bot["ip"] = "45.83.91.1"
	transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: `{"results":{` +
		`"45.83.91.1":` + encode(bot) + `,"45.83.91.2":` + encode(good) + `},"errors":{}}`}
	answers, err := fixedClient(t, transport).LookupBatch(t.Context(), []string{"45.83.91.1", "45.83.91.2"})
	if err != nil {
		t.Fatalf("LookupBatch: %v", err)
	}
	assertKind(t, answers["45.83.91.1"].Err, KindServerError, http.StatusOK)
	if got := answers["45.83.91.2"]; got.Err != nil || got.Result.Bot == nil || *got.Result.Bot.FirstSeen != "2026-11-21" {
		t.Errorf("45.83.91.2 = %+v, want its answer", got)
	}
}

// An ISP proxy's detail is read as served, its confidence a string whatever it
// holds as BotDetail's is, and its two days are held to a full-date on a real day
// as every other detail's are. A free answer carries neither member and a bogon's
// both, empty.
func TestAnIspproxyIsReadWithItsDaysHeldAndItsConfidenceAsServed(t *testing.T) {
	ispproxyWith := func(change map[string]any) string {
		body := corpusBody("paid-every-detail")
		detail := maps.Clone(body["ispproxy"].(map[string]any))
		maps.Copy(detail, change)
		body["ispproxy"] = detail
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	lookup := func(body string) (*Result, error) {
		transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: body}
		return fixedClient(t, transport).Lookup(t.Context(), "1.1.1.1")
	}

	result, err := lookup(ispproxyWith(nil))
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	isp := result.Ispproxy
	if !BoolValue(result.IsIspproxy) || isp == nil || *isp.Provider != "proxyco" || *isp.ProviderName != "ProxyCo" ||
		*isp.FirstSeen != "2026-09-05" || *isp.LastSeen != "2026-11-20" || *isp.Confidence != "medium" {
		t.Errorf("IsIspproxy = %v, Ispproxy = %+v, want the paid-every-detail answer's", result.IsIspproxy, isp)
	}

	result, err = lookup(ispproxyWith(map[string]any{"confidence": "certain"}))
	if err != nil {
		t.Fatalf("Lookup with a confidence this release was not built with: %v", err)
	}
	if result.Ispproxy == nil || *result.Ispproxy.Confidence != "certain" {
		t.Errorf("Ispproxy = %+v, want the confidence as served", result.Ispproxy)
	}

	for _, change := range []map[string]any{
		{"first_seen": "2026-02-30"}, {"last_seen": "2026-11-5"}, {"first_seen": "tomorrow"}, {"last_seen": 20261120},
		{"confidence": 7},
	} {
		_, err := lookup(ispproxyWith(change))
		assertKind(t, err, KindServerError, http.StatusOK)
	}

	free, err := lookup(func() string {
		encoded, _ := json.Marshal(corpusBody("free-answer"))
		return string(encoded)
	}())
	if err != nil {
		t.Fatalf("Lookup of a free answer: %v", err)
	}
	if free.IsIspproxy != nil || free.Ispproxy != nil {
		t.Errorf("a free answer reads IsIspproxy = %v, Ispproxy = %+v, want both absent", free.IsIspproxy, free.Ispproxy)
	}

	bogon, err := newTestClient(t, newStub(nil)).Lookup(t.Context(), "10.0.0.1")
	if err != nil {
		t.Fatalf("Lookup of a bogon: %v", err)
	}
	if bogon.IsIspproxy == nil || *bogon.IsIspproxy || bogon.Ispproxy == nil || *bogon.Ispproxy != (IspproxyDetail{}) {
		t.Errorf("a bogon reads IsIspproxy = %v, Ispproxy = %+v, want false and empty", bogon.IsIspproxy, bogon.Ispproxy)
	}
}

// How a residential or mobile proxy matched is read as served, a value this
// release was not built with included, and a wrong type or null is refused. An
// answer without it reads nil, as a datacenter proxy's always does.
func TestAProxysMatchIsReadAsServed(t *testing.T) {
	lookup := func(member string, change func(map[string]any)) (*Result, error) {
		body := corpusBody("paid-every-detail")
		detail := maps.Clone(body[member].(map[string]any))
		change(detail)
		body[member] = detail
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: string(encoded)}
		return fixedClient(t, transport, WithRetries(0)).Lookup(t.Context(), "1.1.1.1")
	}

	for member, detail := range map[string]func(*Result) *ProxyDetail{
		"resproxy": func(r *Result) *ProxyDetail { return r.Resproxy },
		"mobproxy": func(r *Result) *ProxyDetail { return r.Mobproxy },
	} {
		for _, match := range []string{"address", "block", "range"} {
			result, err := lookup(member, func(d map[string]any) { d["match"] = match })
			if err != nil {
				t.Fatalf("%s.match %q: %v", member, match, err)
			}
			if got := detail(result).Match; got == nil || *got != match {
				t.Errorf("%s.match = %v, want %q", member, got, match)
			}
			if result.Dcproxy.Match != nil {
				t.Errorf("dcproxy.match = %q, want none", *result.Dcproxy.Match)
			}
		}
		result, err := lookup(member, func(d map[string]any) { delete(d, "match") })
		if err != nil || detail(result).Match != nil {
			t.Errorf("%s without match: %v, want it read with none", member, err)
		}
		for _, wrong := range []any{7, true, nil, []string{"address"}} {
			_, err := lookup(member, func(d map[string]any) { d["match"] = wrong })
			assertKind(t, err, KindServerError, http.StatusOK)
		}
	}
}

// IP Place's detail is read as served. Its point is null for a place that
// moves, which reads nil and never 0 (the equator is a real latitude), a
// number reads as a float, and a wrong type fails the call as it does anywhere
// else. A free answer carries neither member and a bogon's both, empty.
func TestAPlaceIsReadWithItsPointNullOrANumber(t *testing.T) {
	placeWith := func(change map[string]any) string {
		body := corpusBody("paid-every-detail")
		detail := maps.Clone(body["place"].(map[string]any))
		maps.Copy(detail, change)
		body["place"] = detail
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	lookup := func(body string) (*Result, error) {
		transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: body}
		return fixedClient(t, transport).Lookup(t.Context(), "1.1.1.1")
	}

	result, err := lookup(placeWith(nil))
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	place := result.Place
	if !BoolValue(result.IsPlace) || place == nil || *place.Category != "airport" || *place.Name != "London Heathrow Airport" ||
		*place.Brand != "Heathrow Airport Holdings" || *place.City != "London" ||
		*place.Region != "England" || *place.CoordPrecision != "place" || *place.Country != "GB" ||
		*place.Iata != "LHR" || *place.Confidence != "medium" ||
		place.Latitude == nil || *place.Latitude != 51.472 || place.Longitude == nil || *place.Longitude != -0.46145 {
		t.Errorf("IsPlace = %v, Place = %+v, want the paid-every-detail answer's", result.IsPlace, place)
	}

	result, err = lookup(placeWith(map[string]any{"latitude": nil, "longitude": nil}))
	if err != nil {
		t.Fatalf("Lookup with a null point: %v", err)
	}
	if place = result.Place; place == nil || place.Latitude != nil || place.Longitude != nil || *place.Category != "airport" {
		t.Errorf("Place = %+v, want its point nil and the rest as served", place)
	}

	result, err = lookup(placeWith(map[string]any{"latitude": 0, "longitude": 0, "confidence": "certain"}))
	if err != nil {
		t.Fatalf("Lookup with a point at 0: %v", err)
	}
	if place = result.Place; place == nil || place.Latitude == nil || *place.Latitude != 0 || place.Longitude == nil ||
		*place.Longitude != 0 || *place.Confidence != "certain" {
		t.Errorf("Place = %+v, want a point at 0, which is not null, and a confidence as served", place)
	}

	for _, change := range []map[string]any{
		{"latitude": "51.4775"}, {"longitude": "x"}, {"latitude": true}, {"longitude": []any{}},
		{"category": 7}, {"iata": 1},
	} {
		_, err := lookup(placeWith(change))
		assertKind(t, err, KindServerError, http.StatusOK)
	}

	free, err := lookup(func() string {
		encoded, _ := json.Marshal(corpusBody("free-answer"))
		return string(encoded)
	}())
	if err != nil {
		t.Fatalf("Lookup of a free answer: %v", err)
	}
	if free.IsPlace != nil || free.Place != nil {
		t.Errorf("a free answer reads IsPlace = %v, Place = %+v, want both absent", free.IsPlace, free.Place)
	}

	bogon, err := newTestClient(t, newStub(nil)).Lookup(t.Context(), "10.0.0.1")
	if err != nil {
		t.Fatalf("Lookup of a bogon: %v", err)
	}
	if bogon.IsPlace == nil || *bogon.IsPlace || bogon.Place == nil || *bogon.Place != (PlaceDetail{}) {
		t.Errorf("a bogon reads IsPlace = %v, Place = %+v, want false and empty", bogon.IsPlace, bogon.Place)
	}

	entry := func(ip string, change map[string]any) string {
		var body map[string]any
		if err := json.Unmarshal([]byte(placeWith(change)), &body); err != nil {
			t.Fatal(err)
		}
		body["ip"] = ip
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return `"` + ip + `":` + string(encoded)
	}
	transport := &fixedTransport{status: http.StatusOK, contentType: "application/json", body: `{"results":{` +
		entry("45.83.91.1", map[string]any{"latitude": nil, "longitude": nil}) + `,` +
		entry("45.83.91.2", nil) + `,` +
		entry("45.83.91.3", map[string]any{"latitude": "x"}) + `},"errors":{}}`}
	answers, err := fixedClient(t, transport).LookupBatch(t.Context(),
		[]string{"45.83.91.1", "45.83.91.2", "45.83.91.3"})
	if err != nil {
		t.Fatalf("LookupBatch: %v", err)
	}
	if got := answers["45.83.91.1"]; got.Err != nil || got.Result.Place == nil || got.Result.Place.Latitude != nil ||
		got.Result.Place.Longitude != nil {
		t.Errorf("45.83.91.1 = %+v, want its place with a nil point", got)
	}
	if got := answers["45.83.91.2"]; got.Err != nil || got.Result.Place == nil || *got.Result.Place.Latitude != 51.472 {
		t.Errorf("45.83.91.2 = %+v, want its place with a point", got)
	}
	assertKind(t, answers["45.83.91.3"].Err, KindServerError, http.StatusOK)
}
