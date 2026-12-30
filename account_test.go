package internetdata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	destinationID = "3f1b2c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d"
	alertID       = "7a6b5c4d-3e2f-4a1b-9c8d-7e6f5a4b3c2d"
	deliveryPath  = "/api/v1/iam/delivery/destinations"
	usagePath     = "/api/v1/iam/usage"
	stamp         = "2026-12-29T10:11:12Z"
)

const destinationJSON = `{"id":"` + destinationID + `","kind":"webhook","name":"ci","state":"draft",
"next":"test","target":"https://example.com/hook","config":{"url":"https://example.com/hook"},
"mode":"archive","retention_days":30,"files":[{"dataset_id":"bogon_ip_v1","format":"*",
"build":"20261229.abcdef","sha256":"ab12","path":"a/b.csv.gz","delivered":"` + stamp + `"}],
"host_key_fingerprints":["SHA256:abc"],"paused_reason":"user","failing_since":"` + stamp + `",
"last_error":"HTTP_500 nope","last_success":"` + stamp + `","verified":"` + stamp + `",
"set_up_by":{"type":"apikey","id":"k1","name":"ci key"},"created":"` + stamp + `","updated":"` + stamp + `"}`

const alertJSON = `{"id":"` + alertID + `","name":"n","label":"n","threshold_pct":90,
"created":"` + stamp + `","updated":"` + stamp + `"}`

const resultJSON = `{"rc":"SUCCESS","destination":` + destinationJSON + `,
"setup":{"public_key":"ssh-ed25519 SETUPVALUE","bucket":null},"signing_secret":"whsec_SIGNING"}`

const createdKeyJSON = `{"rc":"SUCCESS","id":"k2","name":"ci","key":"SECRETKEY","key_prefix":"SECR",
"allowed_cidrs":["192.0.2.0/24"],"allowed_scopes":["ip.lookup"],"expires":"` + stamp + `"}`

// One account call, what it must send and an answer holding every member.
type accountCall struct {
	name, method, path, query, body, answer string
	// Where the decoded value sits in the answer, for a call that unwraps it.
	under string
	read  bool
	call  func(context.Context, *Client) (any, error)
}

func accountCalls() []accountCall {
	since := time.Date(2026, 12, 1, 3, 0, 0, 0, time.FixedZone("", 3*3600))
	until := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	one := deliveryPath + "/" + destinationID
	history := `{"rc":"SUCCESS","total":9,"attempts":[{"id":"a1","destination_id":"` + destinationID + `",
"destination_name":"ci","kind":"webhook","dataset_id":"bogon_ip_v1","format":"csvgz","build":"b",
"outcome":"a new outcome","trigger":"test","error_code":"E","error":"no","bytes":5000000000,
"duration_ms":12,"created":"` + stamp + `"}]}`
	usage := `{"rc":"SUCCESS","since":"` + stamp + `","until":"` + stamp + `","grain":"week","exact":true,
"total":3,"series":[{"value":"all","label":"l","total":3,"points":[{"time":"` + stamp + `","count":3}]}]}`
	ranking := `{"rc":"SUCCESS","since":"` + stamp + `","until":"` + stamp + `","by":"asn","total":9,
"through":"2026-12-28","rows":[{"value":"64500","label":"Example","count":9}]}`
	alertResult := `{"rc":"SUCCESS","alert":` + alertJSON + `}`
	return []accountCall{
		{name: "list", method: "GET", path: deliveryPath, read: true,
			answer: `{"rc":"SUCCESS","destinations":[` + destinationJSON + `],"limits":{"webhook":{"max":1,"used":1}}}`,
			call:   func(ctx context.Context, c *Client) (any, error) { return c.Delivery.List(ctx) }},
		{name: "get", method: "GET", path: one, read: true, answer: resultJSON,
			call: func(ctx context.Context, c *Client) (any, error) { return c.Delivery.Get(ctx, destinationID) }},
		{name: "create", method: "POST", path: deliveryPath, answer: resultJSON,
			body: `{"kind":"s3_compatible","name":"ci","config":{"bucket":"b"},"secret":{"accessKeyId":"A"},
"sas_url":"https://sas","mode":"archive","retention_days":7,"files":[{"dataset_id":"bogon_ip_v1","format":"mmdb"}]}`,
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.Delivery.Create(ctx, DeliveryCreateRequest{
					Kind: "s3_compatible", Name: "ci", Config: map[string]any{"bucket": "b"},
					Secret: map[string]string{"accessKeyId": "A"}, SASURL: "https://sas", Mode: "archive",
					RetentionDays: Set(7), Files: []DeliveryFileChoice{{DatasetID: "bogon_ip_v1", Format: "mmdb"}},
				})
			}},
		{name: "update", method: "PUT", path: one, answer: resultJSON,
			body: `{"retention_days":null,"files":[],"reset_host_key":true}`,
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.Delivery.Update(ctx, destinationID, DeliveryUpdateRequest{
					RetentionDays: Null[int](), Files: []DeliveryFileChoice{}, ResetHostKey: true,
				})
			}},
		{name: "delete", method: "DELETE", path: one, answer: `{"rc":"SUCCESS"}`,
			call: func(ctx context.Context, c *Client) (any, error) {
				return nil, c.Delivery.Delete(ctx, destinationID)
			}},
		{name: "test", method: "POST", path: one + "/test",
			answer: `{"rc":"SUCCESS","ok":false,"fingerprints":["f"],
"steps":[{"step":"webhook","ok":false,"warning":true,"code":"C","detail":"d"}]}`,
			call: func(ctx context.Context, c *Client) (any, error) { return c.Delivery.Test(ctx, destinationID) }},
		{name: "activate", method: "POST", path: one + "/activate", answer: resultJSON,
			call: func(ctx context.Context, c *Client) (any, error) { return c.Delivery.Activate(ctx, destinationID) }},
		{name: "pause", method: "POST", path: one + "/pause", answer: resultJSON,
			call: func(ctx context.Context, c *Client) (any, error) { return c.Delivery.Pause(ctx, destinationID) }},
		{name: "resume", method: "POST", path: one + "/resume", answer: resultJSON,
			call: func(ctx context.Context, c *Client) (any, error) { return c.Delivery.Resume(ctx, destinationID) }},
		{name: "deliver changed", method: "POST", path: one + "/deliver", body: `{}`,
			answer: `{"rc":"SUCCESS","due":2}`,
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.Delivery.DeliverNow(ctx, destinationID, DeliverNowOptions{})
			}},
		{name: "deliver all", method: "POST", path: one + "/deliver", body: `{"full":true}`,
			answer: `{"rc":"SUCCESS","due":2}`,
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.Delivery.DeliverNow(ctx, destinationID, DeliverNowOptions{Full: true})
			}},
		{name: "history", method: "GET", path: "/api/v1/iam/delivery/history", answer: history, read: true,
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.Delivery.History(ctx, DeliveryHistoryQuery{})
			}},
		{name: "one history", method: "GET", path: one + "/history", query: "page=-1&page_size=5000",
			answer: history, read: true,
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.Delivery.History(ctx, DeliveryHistoryQuery{DestinationID: destinationID, Page: -1, PageSize: 5000})
			}},
		{name: "webhook attempts", method: "GET", path: one + "/webhook-attempts", read: true,
			query: "iterator=it%2B1&limit=3",
			answer: `{"rc":"SUCCESS","next":"n","attempts":[{"id":"w1","msg_id":"msg_1","event_type":"database.test",
"dataset":"bogon_ip_v1","status_code":500,"status":2,"response":"r","created":"` + stamp + `"}]}`,
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.Delivery.WebhookAttempts(ctx, destinationID, WebhookAttemptsQuery{Limit: 3, Iterator: "it+1"})
			}},
		{name: "resend", method: "POST", path: one + "/webhook-attempts/msg_1/resend", answer: `{"rc":"SUCCESS"}`,
			call: func(ctx context.Context, c *Client) (any, error) {
				return nil, c.Delivery.ResendWebhook(ctx, destinationID, "msg_1")
			}},
		{name: "secret", method: "GET", path: one + "/secret", answer: `{"rc":"SUCCESS","secret":"whsec_a"}`,
			under: "secret", read: true,
			call: func(ctx context.Context, c *Client) (any, error) { return c.Delivery.Secret(ctx, destinationID) }},
		{name: "rotate secret", method: "POST", path: one + "/secret/rotate",
			answer: `{"rc":"SUCCESS","signing_secret":"whsec_b"}`, under: "signing_secret",
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.Delivery.RotateSecret(ctx, destinationID)
			}},
		{name: "series", method: "GET", path: usagePath, answer: usage, read: true,
			call: func(ctx context.Context, c *Client) (any, error) { return c.Usage.Series(ctx, UsageQuery{}) }},
		{name: "series by key", method: "GET", path: usagePath, answer: usage, read: true,
			query: "by=key&since=2026-12-01T03%3A00%3A00%2B03%3A00&until=2026-12-02T00%3A00%3A00Z",
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.Usage.Series(ctx, UsageQuery{Since: since, Until: until, By: "key"})
			}},
		{name: "top", method: "GET", path: usagePath + "/top", query: "by=anything", answer: ranking, read: true,
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.Usage.Top(ctx, UsageTopQuery{By: "anything"})
			}},
		{name: "list alerts", method: "GET", path: usagePath + "/alerts", read: true,
			answer: `{"rc":"SUCCESS","max":10,"alerts":[` + alertJSON + `]}`,
			call:   func(ctx context.Context, c *Client) (any, error) { return c.Usage.ListAlerts(ctx) }},
		{name: "create alert", method: "POST", path: usagePath + "/alerts", body: `{"threshold_pct":90}`,
			answer: alertResult, under: "alert",
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.Usage.CreateAlert(ctx, UsageAlertCreateRequest{ThresholdPct: 90})
			}},
		{name: "rename alert", method: "PUT", path: usagePath + "/alerts/" + alertID, body: `{"name":""}`,
			answer: alertResult, under: "alert",
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.Usage.UpdateAlert(ctx, alertID, UsageAlertUpdateRequest{Name: new("")})
			}},
		{name: "move alert", method: "PUT", path: usagePath + "/alerts/" + alertID, body: `{"threshold_pct":80}`,
			answer: alertResult, under: "alert",
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.Usage.UpdateAlert(ctx, alertID, UsageAlertUpdateRequest{ThresholdPct: 80})
			}},
		{name: "delete alert", method: "DELETE", path: usagePath + "/alerts/" + alertID, answer: `{"rc":"SUCCESS"}`,
			call: func(ctx context.Context, c *Client) (any, error) { return nil, c.Usage.DeleteAlert(ctx, alertID) }},
		{name: "create key", method: "POST", path: "/api/v1/iam/apikeys", answer: createdKeyJSON,
			body: `{"name":"ci","allowed_scopes":["ip.lookup"],"allowed_cidrs":["192.0.2.0/24"],
"expires":"2026-12-02T00:00:00Z"}`,
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.APIKeys.Create(ctx, APIKeyCreateRequest{
					Name: "ci", AllowedScopes: []string{"ip.lookup"}, AllowedCIDRs: []string{"192.0.2.0/24"},
					Expires: Set(until),
				})
			}},
		{name: "create endless key", method: "POST", path: "/api/v1/iam/apikeys", answer: createdKeyJSON,
			body: `{"name":"ci","expires":null}`,
			call: func(ctx context.Context, c *Client) (any, error) {
				return c.APIKeys.Create(ctx, APIKeyCreateRequest{Name: "ci", Expires: Null[time.Time]()})
			}},
		{name: "rotate self", method: "POST", path: "/api/v1/iam/apikeys/self/rotate", answer: createdKeyJSON,
			call: func(ctx context.Context, c *Client) (any, error) { return c.APIKeys.RotateSelf(ctx) }},
		{name: "revoke self", method: "POST", path: "/api/v1/iam/apikeys/self/revoke", answer: `{"rc":"SUCCESS"}`,
			call: func(ctx context.Context, c *Client) (any, error) { return nil, c.APIKeys.RevokeSelf(ctx) }},
		{name: "plans", method: "GET", path: "/api/v1/iam/billing/plans", read: true,
			answer: `{"rc":"SUCCESS","currency":"USD","current":{"key":"a","name":"A","interval":"month"},
"scheduled":{"key":"b","name":"B","interval":"year","effective_at":"` + stamp + `"},"blocked_by":"SOMETHING_NEW",
"plans":[{"key":"b","name":"B","tier":"t","requests_per_month":5000000000,"overage_cents_per_1000":12.345,
"prices":[{"interval":"week","amount_cents":100,"payment_url":"https://example.com/pay"}]}]}`,
			call: func(ctx context.Context, c *Client) (any, error) { return c.Billing.Plans(ctx) }},
	}
}

// A local origin that answers every request the same and keeps what it got.
type accountStub struct {
	mu      sync.Mutex
	status  int
	answer  string
	headers map[string]string
	got     []*http.Request
	bodies  []string
}

func (s *accountStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, r)
	s.bodies = append(s.bodies, string(body))
	for name, value := range s.headers {
		w.Header().Set(name, value)
	}
	if s.status != 0 {
		w.WriteHeader(s.status)
	}
	_, _ = io.WriteString(w, s.answer)
}

func (s *accountStub) client(t *testing.T, opts ...Option) *Client {
	t.Helper()
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	client, err := New(append([]Option{WithBaseURL(server.URL), WithAPIKey("k")}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// The JSON value of text, its numbers kept as written.
func jsonValue(t *testing.T, text string) any {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return value
}

func TestEveryAccountCallSendsItsRequestAndReadsEveryMember(t *testing.T) {
	for _, c := range accountCalls() {
		t.Run(c.name, func(t *testing.T) {
			stub := &accountStub{answer: c.answer}
			got, err := c.call(context.Background(), stub.client(t))
			if err != nil {
				t.Fatal(err)
			}
			if len(stub.got) != 1 {
				t.Fatalf("sent %d requests", len(stub.got))
			}
			sent := stub.got[0]
			wantQuery, _ := url.ParseQuery(c.query)
			if sent.Method != c.method || sent.URL.EscapedPath() != c.path || !reflect.DeepEqual(sent.URL.Query(), wantQuery) {
				t.Errorf("sent %s %s?%s", sent.Method, sent.URL.EscapedPath(), sent.URL.RawQuery)
			}
			if auth := sent.Header.Get("Authorization"); auth != "Bearer k" {
				t.Errorf("Authorization %q", auth)
			}
			if c.body == "" && stub.bodies[0] != "" {
				t.Errorf("sent a body: %s", stub.bodies[0])
			}
			if c.body != "" && !reflect.DeepEqual(jsonValue(t, stub.bodies[0]), jsonValue(t, c.body)) {
				t.Errorf("sent the body %s", stub.bodies[0])
			}
			if got == nil {
				return
			}
			want := jsonValue(t, c.answer)
			if c.under != "" {
				want = want.(map[string]any)[c.under]
			}
			decoded, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(jsonValue(t, string(decoded)), want) {
				t.Errorf("decoded %s", decoded)
			}
		})
	}
}

func TestOnlyTheAccountCallsThatReadAreRetried(t *testing.T) {
	for _, c := range accountCalls() {
		for _, fail := range []struct {
			status  int
			headers map[string]string
			answer  string
		}{
			{500, nil, `{"rc":"ERROR"}`},
			{429, map[string]string{"Retry-After": "0"}, `{"rc":"SLOW"}`},
			{200, nil, `<html>`},
		} {
			stub := &accountStub{status: fail.status, headers: fail.headers, answer: fail.answer}
			_, err := c.call(context.Background(), stub.client(t, WithRetries(1)))
			want := 1
			if c.read {
				want = 2
			}
			if err == nil || len(stub.got) != want {
				t.Errorf("%s on %d: sent %d times, want %d (%v)", c.name, fail.status, len(stub.got), want, err)
			}
		}
	}
}

func TestATooSoonRefusalIsARateLimitNoCallWaitsOut(t *testing.T) {
	later := time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	for _, c := range []struct {
		header, retryAfter string
		low, high          time.Duration
	}{
		{"1", later, time.Second, time.Second},
		{"0", later, 0, 0},
		{"", later, 59 * time.Minute, time.Hour},
		{"", "2001-01-01T00:00:00Z", 0, 0},
		{"", "soon", 0, 0},
		{"", "", 0, 0},
	} {
		stub := &accountStub{status: 429, answer: `{"rc":"TOO_SOON","retry_after":"` + c.retryAfter + `"}`}
		if c.header != "" {
			stub.headers = map[string]string{"Retry-After": c.header}
		}
		client := stub.client(t)
		_, err := client.Usage.Series(context.Background(), UsageQuery{})
		var refused *Error
		if !errors.As(err, &refused) || refused.Kind != KindRateLimited || refused.Message != "TOO_SOON" {
			t.Fatalf("%+v: %v", c, err)
		}
		if refused.RetryAfter < c.low || refused.RetryAfter > c.high {
			t.Errorf("%+v: wait %s", c, refused.RetryAfter)
		}
		if len(stub.got) != 1 {
			t.Errorf("%+v: a read sent %d times", c, len(stub.got))
		}
	}
	// Any other 429 reads as it always has.
	stub := &accountStub{status: 429, answer: `{"rc":"QUOTA"}`}
	_, err := stub.client(t).Billing.Plans(context.Background())
	var refused *Error
	if !errors.As(err, &refused) || refused.Kind != KindQuotaExceeded || len(stub.got) != 1 {
		t.Errorf("a 429 without Retry-After: %v, sent %d times", err, len(stub.got))
	}
}

func TestAnAccountRefusalsDetailsAreOnTheError(t *testing.T) {
	for _, c := range []struct {
		status int
		answer string
		errors []string
		limit  int
		text   string
	}{
		{400, `{"rc":"INVALID","errors":["url:BAD_URL","kind:INVALID"]}`, []string{"url:BAD_URL", "kind:INVALID"}, 0,
			"internetdata: bad_request (HTTP 400): INVALID (url:BAD_URL, kind:INVALID)"},
		{403, `{"rc":"EXCEEDS_KEY","errors":["allowed_scopes:delivery.manage"]}`,
			[]string{"allowed_scopes:delivery.manage"}, 0,
			"internetdata: forbidden (HTTP 403): EXCEEDS_KEY (allowed_scopes:delivery.manage)"},
		{409, `{"rc":"LIMIT_REACHED","limit":3}`, nil, 3, "internetdata: bad_request (HTTP 409): LIMIT_REACHED"},
		{409, `{"rc":"LIMIT_REACHED","limit":"3","errors":"url"}`, nil, 0,
			"internetdata: bad_request (HTTP 409): LIMIT_REACHED"},
		{400, `{"rc":"INVALID","errors":["a",1],"limit":1.5}`, nil, 0, "internetdata: bad_request (HTTP 400): INVALID"},
		{400, `{"rc":"INVALID","errors":[null],"limit":null}`, nil, 0, "internetdata: bad_request (HTTP 400): INVALID"},
	} {
		stub := &accountStub{status: c.status, answer: c.answer}
		_, err := stub.client(t).Delivery.Create(context.Background(), DeliveryCreateRequest{})
		var refused *Error
		if !errors.As(err, &refused) {
			t.Fatalf("%s: %v", c.answer, err)
		}
		if !reflect.DeepEqual(refused.Errors, c.errors) || refused.Limit != c.limit || err.Error() != c.text {
			t.Errorf("%s: %q, errors %q, limit %d", c.answer, err, refused.Errors, refused.Limit)
		}
	}
	// A database call's error is as it was.
	stub := &accountStub{status: 400, answer: `{"rc":"INVALID","errors":["id:BAD"],"limit":2}`}
	_, err := stub.client(t).Database.List(context.Background())
	var refused *Error
	if !errors.As(err, &refused) || refused.Errors != nil || refused.Limit != 0 {
		t.Errorf("a database call's error: %v", err)
	}
}

type deadlines struct {
	left    time.Duration
	bounded bool
}

func (d *deadlines) RoundTrip(req *http.Request) (*http.Response, error) {
	var at time.Time
	at, d.bounded = req.Context().Deadline()
	d.left = time.Until(at)
	return nil, errors.New("refused")
}

func TestATestIsBoundedByAtLeastTwoMinutes(t *testing.T) {
	for _, c := range []struct{ client, test time.Duration }{
		{50 * time.Millisecond, 120 * time.Second},
		{10 * time.Minute, 10 * time.Minute},
		{0, 0},
		{-time.Second, 0},
	} {
		seen := &deadlines{}
		client, err := New(WithHTTPClient(&http.Client{Timeout: c.client, Transport: seen}))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = client.Delivery.Test(context.Background(), destinationID)
		if seen.bounded != (c.test != 0) || seen.bounded && (seen.left > c.test || seen.left < c.test-time.Second) {
			t.Errorf("timeout %s: bounded %v with %s left", c.client, seen.bounded, seen.left)
		}
	}
}

func TestASecretNeverShowsInAnythingPrinted(t *testing.T) {
	stub := &accountStub{answer: resultJSON}
	result, err := stub.client(t).Delivery.Get(context.Background(), destinationID)
	if err != nil {
		t.Fatal(err)
	}
	stub = &accountStub{answer: createdKeyJSON}
	key, err := stub.client(t).APIKeys.RotateSelf(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	secret := map[string]string{"secretAccessKey": "SECRETVALUE"}
	created := DeliveryCreateRequest{Secret: secret, SASURL: "https://SECRETSAS"}
	updated := DeliveryUpdateRequest{Secret: secret, SASURL: "https://SECRETSAS"}
	for _, value := range []any{result, *result, key, *key, created, &created, updated, &updated,
		struct{ R DeliveryCreateRequest }{created}, []*CreatedAPIKey{key}[0]} {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
			printed := fmt.Sprintf(verb, value)
			for _, held := range []string{"SECRETKEY", "SECRETVALUE", "SECRETSAS", "SETUPVALUE", "whsec_"} {
				if strings.Contains(printed, held) {
					t.Errorf("%s of a %T shows %s: %s", verb, value, held, printed)
				}
			}
		}
	}
	if key.Key != "SECRETKEY" || *result.SigningSecret != "whsec_SIGNING" || secret["secretAccessKey"] != "SECRETVALUE" ||
		result.Setup["public_key"] != "ssh-ed25519 SETUPVALUE" {
		t.Error("printing changed a value")
	}
	// A request is sent with its secret, and nothing of it or of an answer the
	// call cannot read is in the error.
	for _, answer := range []string{`{"rc":"SUCCESS","secret":"whsec_LEAK"`, `{"rc":1,"secret":"whsec_LEAK"}`} {
		stub = &accountStub{answer: answer}
		_, err = stub.client(t, WithRetries(0)).Delivery.Secret(context.Background(), destinationID)
		if err == nil || strings.Contains(err.Error(), "LEAK") {
			t.Errorf("an unreadable answer: %v", err)
		}
	}
	stub = &accountStub{status: 500}
	_, err = stub.client(t).Delivery.Create(context.Background(), created)
	if err == nil || strings.Contains(err.Error(), "SECRET") || !strings.Contains(stub.bodies[0], "SECRETVALUE") {
		t.Errorf("a failed create: %v", err)
	}
	_, err = stub.client(t).Delivery.Create(context.Background(),
		DeliveryCreateRequest{Config: map[string]any{"SECRETVALUE": make(chan int)}})
	var refused *Error
	if !errors.As(err, &refused) || refused.Kind != KindBadRequest || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("a request that cannot be written: %v", err)
	}
}

func TestAnAccountAnswerIsReadStrictly(t *testing.T) {
	list := func(ctx context.Context, c *Client) (any, error) { return c.Delivery.List(ctx) }
	one := func(destination string) string {
		return `{"rc":"SUCCESS","limits":{},"destinations":[` + destination + `]}`
	}
	changed := func(old, new string) string {
		if !strings.Contains(destinationJSON, old) {
			t.Fatalf("no %s to change", old)
		}
		return one(strings.Replace(destinationJSON, old, new, 1))
	}
	for name, answer := range map[string]string{
		"a required member left out":  changed(`"name":"ci",`, ``),
		"a nullable member left out":  changed(`"next":"test",`, ``),
		"a null required member":      changed(`"name":"ci"`, `"name":null`),
		"a member of the wrong type":  changed(`"name":"ci"`, `"name":1`),
		"a bad date-time":             changed(`"created":"`+stamp, `"created":"2026-12-29 10:11:12Z`),
		"a bad nullable date-time":    changed(`"verified":"`+stamp, `"verified":"yesterday`),
		"a null in a list":            one(`null`),
		"a null in a list of strings": changed(`["SHA256:abc"]`, `[null]`),
		"a null limit":                `{"rc":"SUCCESS","destinations":[],"limits":{"webhook":null}}`,
		"no list":                     `{"rc":"SUCCESS","limits":{}}`,
		"a page of HTML":              `<html>`,
	} {
		stub := &accountStub{answer: answer}
		_, err := list(context.Background(), stub.client(t, WithRetries(1)))
		var refused *Error
		if !errors.As(err, &refused) || refused.Kind != KindServerError || refused.StatusCode != 200 {
			t.Errorf("%s: %v", name, err)
		}
		if len(stub.got) != 2 {
			t.Errorf("%s: sent %d times", name, len(stub.got))
		}
	}
	// Every nullable member reads as nil, and a word this release was not built
	// with as served.
	bare := `{"id":"d","kind":"pigeon","name":"","state":"resting","next":null,"target":"","config":{},
"mode":null,"retention_days":null,"files":[],"host_key_fingerprints":[],"paused_reason":null,
"failing_since":null,"last_error":null,"last_success":null,"verified":null,"set_up_by":null,
"created":"` + stamp + `","updated":"` + stamp + `"}`
	stub := &accountStub{answer: one(bare)}
	got, err := stub.client(t).Delivery.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	d := got.Destinations[0]
	if d.Next != nil || d.RetentionDays != nil || d.SetUpBy != nil || d.Verified != nil || d.Kind != "pigeon" {
		t.Errorf("%+v", d)
	}
	// A rotation whose new secret could not be read back.
	stub = &accountStub{answer: `{"rc":"SUCCESS"}`}
	secret, err := stub.client(t).Delivery.RotateSecret(context.Background(), destinationID)
	if secret != "" || err != nil {
		t.Errorf("rotate with no secret: %q %v", secret, err)
	}
}

func TestAnIDGoesInThePathEscaped(t *testing.T) {
	calls := map[string]func(context.Context, *Client, string) error{
		"get": func(ctx context.Context, c *Client, id string) error { _, err := c.Delivery.Get(ctx, id); return err },
		"update": func(ctx context.Context, c *Client, id string) error {
			_, err := c.Delivery.Update(ctx, id, DeliveryUpdateRequest{})
			return err
		},
		"delete": func(ctx context.Context, c *Client, id string) error { return c.Delivery.Delete(ctx, id) },
		"test":   func(ctx context.Context, c *Client, id string) error { _, err := c.Delivery.Test(ctx, id); return err },
		"activate": func(ctx context.Context, c *Client, id string) error {
			_, err := c.Delivery.Activate(ctx, id)
			return err
		},
		"pause": func(ctx context.Context, c *Client, id string) error { _, err := c.Delivery.Pause(ctx, id); return err },
		"resume": func(ctx context.Context, c *Client, id string) error {
			_, err := c.Delivery.Resume(ctx, id)
			return err
		},
		"deliver": func(ctx context.Context, c *Client, id string) error {
			_, err := c.Delivery.DeliverNow(ctx, id, DeliverNowOptions{})
			return err
		},
		"attempts": func(ctx context.Context, c *Client, id string) error {
			_, err := c.Delivery.WebhookAttempts(ctx, id, WebhookAttemptsQuery{})
			return err
		},
		"resend id": func(ctx context.Context, c *Client, id string) error { return c.Delivery.ResendWebhook(ctx, id, "m") },
		"resend msg": func(ctx context.Context, c *Client, id string) error {
			return c.Delivery.ResendWebhook(ctx, "d", id)
		},
		"secret": func(ctx context.Context, c *Client, id string) error {
			_, err := c.Delivery.Secret(ctx, id)
			return err
		},
		"rotate": func(ctx context.Context, c *Client, id string) error {
			_, err := c.Delivery.RotateSecret(ctx, id)
			return err
		},
		"update alert": func(ctx context.Context, c *Client, id string) error {
			_, err := c.Usage.UpdateAlert(ctx, id, UsageAlertUpdateRequest{})
			return err
		},
		"delete alert": func(ctx context.Context, c *Client, id string) error { return c.Usage.DeleteAlert(ctx, id) },
	}
	stub := &accountStub{status: 404, answer: `{"rc":"NOT_FOUND"}`}
	client := stub.client(t)
	for name, call := range calls {
		for _, id := range []string{"", ".", "..", "a/b", "/", "../usage"} {
			var refused *Error
			err := call(context.Background(), client, id)
			if !errors.As(err, &refused) || refused.Kind != KindBadRequest || refused.StatusCode != 0 {
				t.Errorf("%s of %q: %v", name, id, err)
			}
		}
		before := len(stub.got)
		_ = call(context.Background(), client, "a b?c#d%2e")
		if len(stub.got) != before+1 {
			t.Fatalf("%s: sent %d", name, len(stub.got)-before)
		}
		path := stub.got[before].URL.EscapedPath()
		if !strings.Contains(path, "/a%20b%3Fc%23d%252e") || stub.got[before].URL.RawQuery != "" {
			t.Errorf("%s: sent %s", name, path)
		}
	}
	for _, id := range []string{".", "..", "a/b"} {
		before := len(stub.got)
		_, err := client.Delivery.History(context.Background(), DeliveryHistoryQuery{DestinationID: id})
		if err == nil || len(stub.got) != before {
			t.Errorf("history of %q: %v", id, err)
		}
	}
}

func TestAKeylessAccountCallSendsNoKey(t *testing.T) {
	stub := &accountStub{status: 401, answer: `{"rc":"NO_CREDENTIAL"}`}
	server := httptest.NewServer(stub)
	defer server.Close()
	client, err := New(WithBaseURL(server.URL + "/prefix/"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Billing.Plans(context.Background())
	var refused *Error
	if !errors.As(err, &refused) || refused.Kind != KindUnauthorized {
		t.Fatal(err)
	}
	if sent := stub.got[0]; sent.Header.Get("Authorization") != "" || sent.URL.Path != "/prefix/api/v1/iam/billing/plans" {
		t.Errorf("sent %s with %q", sent.URL.Path, sent.Header.Get("Authorization"))
	}
}

// net/http follows a 301, 302 or 303 of a write as a GET, which would answer for
// a write that never happened.
func TestARedirectThatWouldTurnAWriteIntoAReadIsNotFollowed(t *testing.T) {
	for _, status := range []int{301, 302, 303} {
		for _, c := range accountCalls() {
			if c.method == "GET" {
				continue
			}
			var methods []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				methods = append(methods, r.Method)
				if r.Method != "GET" {
					w.Header().Set("Location", r.URL.Path)
					w.WriteHeader(status)
					return
				}
				_, _ = io.WriteString(w, c.answer)
			}))
			client, err := New(WithBaseURL(server.URL), WithAPIKey("k"))
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.call(context.Background(), client)
			var refused *Error
			if !errors.As(err, &refused) || refused.StatusCode != status || len(methods) != 1 {
				t.Errorf("%s on %d: %v, sent %v", c.name, status, err, methods)
			}
			server.Close()
		}
	}
}
