// The Go-specific API surface, as distinct from the shared conformance corpus
// in conformance_test.go.

package internetdata

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The key is an option, not an argument, because what this API serves without a
// license is a product decision and a New that could not be called without one
// would have to change shape to follow it. What must never go out is
// "Authorization: Bearer " with nothing after it, which reads as a wrong key
// rather than as none.
func TestAClientBuildsWithNoKeyAndSendsNoAuthorizationHeader(t *testing.T) {
	routes := okRoutes("8.8.8.8")
	routes[pathList] = stubRoute{body: catalog("bogon_ip")}
	stub := newStub(routes)
	client, err := New(WithHTTPClient(stub.client()))
	if err != nil {
		t.Fatalf("New with no key: %v", err)
	}

	if _, err := client.Lookup(t.Context(), "8.8.8.8"); err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if _, err := client.Database.List(t.Context()); err != nil {
		t.Fatalf("List: %v", err)
	}

	for _, call := range stub.seen() {
		if call.auth != "" {
			t.Errorf("a keyless client sent Authorization: %q to %s, want no header at all", call.auth, call.path)
		}
	}
	if stub.count() != 2 {
		t.Errorf("issued %d request(s), want 2", stub.count())
	}
}

// A key pasted with blanks around it, a line ending above all, is the key; a key
// of blanks alone is no key.
func TestTheKeyIsTrimmedAndBlanksAloneAreNoKey(t *testing.T) {
	cases := map[string]string{
		" a-real-key\r\n": "Bearer a-real-key",
		"\ta-real-key ":   "Bearer a-real-key",
		"   ":             "",
		"\t":              "",
		"\r\n":            "",
	}
	for key, want := range cases {
		t.Run(key, func(t *testing.T) {
			stub := newStub(map[string]stubRoute{pathList: {body: catalog("bogon_ip")}})
			client, err := New(WithHTTPClient(stub.client()), WithRetries(0), WithAPIKey(key))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			if _, err := client.Database.List(t.Context()); err != nil {
				t.Fatalf("List: %v", err)
			}
			if got := stub.seen()[0].auth; got != want {
				t.Errorf("Authorization = %q, want %q", got, want)
			}
		})
	}
}

// A control character inside the key is refused where it is set, before any
// request is built from it.
func TestNewRefusesAKeyHoldingAControlCharacter(t *testing.T) {
	for _, key := range []string{"key\r\nX-Injected: 1", "ke\ty", "key\x00", "key\x7f", "k\ney"} {
		t.Run(key, func(t *testing.T) {
			if _, err := New(WithAPIKey(key)); err == nil {
				t.Error("New should have refused the key")
			}
		})
	}
}

func TestNewRejectsUnusableOptions(t *testing.T) {
	cases := []struct {
		name   string
		option Option
	}{
		{"zero concurrency", WithConcurrency(0)},
		{"negative retries", WithRetries(-1)},
		{"empty cache", WithCache(0, time.Hour)},
		{"expired cache", WithCache(10, 0)},
		{"nil http client", WithHTTPClient(nil)},
		{"base url with no scheme", WithBaseURL("internetdata.io")},
		{"base url with no host", WithBaseURL("https://")},
		{"unparseable base url", WithBaseURL("://")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := New(WithAPIKey("key"), c.option); err == nil {
				t.Error("New should have rejected the option")
			}
		})
	}
}

// The expirable LRU sweeps every ttl/100, so a TTL under 100ns used to make New
// succeed and a goroutine panic a moment later, taking the process with it. A
// bare 60, as in WithCache(1000, 60), is 60ns.
func TestNewRefusesACacheTTLTheLRUCannotRun(t *testing.T) {
	for _, ttl := range []time.Duration{-time.Second, 0, 1, time.Nanosecond, 60, 99 * time.Nanosecond} {
		client, err := New(WithCache(1000, ttl))
		if err == nil {
			t.Errorf("WithCache(1000, %s) was accepted", ttl)
		}
		if client != nil {
			t.Errorf("WithCache(1000, %s) built a client beside its error", ttl)
		}
	}
	// A cache that was built would have started its sweep, and panicked, by now.
	time.Sleep(100 * time.Millisecond)
}

// The key is the whole identity here, so a client that quietly stopped sending
// it would fail every call with a refusal that reads like a license problem.
func TestTheKeyIsSentAsABearerTokenOnEveryEndpoint(t *testing.T) {
	stub := newStub(map[string]stubRoute{
		pathList:      {body: catalog("bogon_ip")},
		pathMetadata:  {body: map[string]any{"id": "bogon_ip_v1", "updated": "2026-09-04", "entries": 42, "schema": map[string]any{}, "size": map[string]int64{"csvgz": 760}}},
		pathChecksum:  {body: checksumBody},
		pathDownloads: {body: map[string]any{"downloads": []any{}}},
	})
	client := newKeyedTestClient(t, stub, "a-real-key")

	if _, err := client.Database.List(t.Context()); err != nil {
		t.Fatalf("List: %v", err)
	}
	if _, err := client.Database.Metadata(t.Context(), "bogon_ip_v1"); err != nil {
		t.Fatalf("Metadata: %v", err)
	}
	if _, err := client.Database.Checksums(t.Context(), "bogon_ip_v1", FormatCSVGZ); err != nil {
		t.Fatalf("Checksums: %v", err)
	}
	if _, err := client.Database.Downloads(t.Context(), 10); err != nil {
		t.Fatalf("Downloads: %v", err)
	}

	calls := stub.seen()
	if len(calls) != 4 {
		t.Fatalf("issued %d request(s), want 4", len(calls))
	}
	for _, call := range calls {
		if call.key != "a-real-key" {
			t.Errorf("%s carried key %q, want the bearer token", call.path, call.key)
		}
	}
}

// The digests hang under a `checksums` key. Reading a top-level sha256 shipped
// broken in one of the vpndetection SDKs, so the depth is pinned here.
func TestChecksumsUnwrapsPastTheEnvelopeAndKeepsAllFour(t *testing.T) {
	stub := newStub(map[string]stubRoute{pathChecksum: {body: checksumBody}})
	client := newTestClient(t, stub)

	sums, err := client.Database.Checksums(t.Context(), "bogon_ip_v1", FormatCSVGZ)
	if err != nil {
		t.Fatalf("Checksums: %v", err)
	}

	if sums.MD5 != "d41d8cd9" || sums.SHA1 != "da39a3ee" ||
		sums.SHA256 != "e3b0c442" || sums.SHA512 != "cf83e135" {
		t.Errorf("Checksums = %+v, and did not unwrap the four digests", sums)
	}
	if query := stub.seen()[0].query; query != "id=bogon_ip_v1&format=csvgz" {
		t.Errorf("asked for %q, want id=bogon_ip_v1&format=csvgz", query)
	}
}

// `open` marks an Open family, whose standing stays as served, and a download
// of one.
func TestOpenIsReadFromTheListingAndTheDownloadHistory(t *testing.T) {
	listing := catalog("asn", "vpn_ip")
	families := listing["databases"].([]map[string]any)
	families[0]["open"], families[0]["standing"], families[0]["license_type"] = true, "unlicensed", nil
	stub := newStub(map[string]stubRoute{
		pathList: {body: listing},
		pathDownloads: {body: map[string]any{"downloads": []any{
			map[string]any{"dataset_id": "asn_v1", "format": "csvgz", "outcome": "ok", "sample": false,
				"open": true, "bytes": 760, "http_status": 302, "apikey_id": "ak_1", "client_ip": nil,
				"user_agent": nil, "created": "2026-10-08T10:00:00Z"},
			map[string]any{"dataset_id": "vpn_ip_v1", "format": "mmdb", "outcome": "ok", "sample": false,
				"open": false, "bytes": 760, "http_status": 302, "apikey_id": "ak_1", "client_ip": nil,
				"user_agent": nil, "created": "2026-10-08T09:00:00Z"},
		}}},
	})
	client := newTestClient(t, stub)

	databases, err := client.Database.List(t.Context())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(databases) != 2 || !databases[0].Open || databases[1].Open {
		t.Errorf("List read open as %v, want [true false]", openOf(databases))
	}
	if databases[0].Standing != StandingUnlicensed {
		t.Errorf("an Open family's standing = %q, want it as served", databases[0].Standing)
	}

	attempts, err := client.Database.Downloads(t.Context(), 0)
	if err != nil {
		t.Fatalf("Downloads: %v", err)
	}
	if len(attempts) != 2 || !attempts[0].Open || attempts[1].Open {
		t.Errorf("Downloads read %d attempt(s), want open as [true false]", len(attempts))
	}
}

func openOf(databases []Database) []bool {
	open := make([]bool, len(databases))
	for i, d := range databases {
		open[i] = d.Open
	}
	return open
}

// A 2xx a call cannot read as its answer is the server's fault: a retried
// server_error carrying the status, never a raw decode error and never an empty
// answer. Through v2.6.0 an HTML page was a bad_request sent once, a cut-off body
// a network error with no status, and `{}` an empty catalog.
func TestAnAnswerACallCannotReadIsARetriedServerError(t *testing.T) {
	type call struct {
		path, wrongType, entry string
		do                     func(*Client) error
	}
	calls := map[string]call{
		"List": {pathList, `{"databases":"x"}`, `{"databases":[{}]}`, func(c *Client) error {
			_, err := c.Database.List(context.Background())
			return err
		}},
		"Metadata": {pathMetadata, `{"id":"a_v1","updated":"2026-10-08","entries":"x","schema":{},"size":{}}`,
			`{"id":"a_v1"}`, func(c *Client) error {
				_, err := c.Database.Metadata(context.Background(), "a_v1")
				return err
			}},
		"Checksums": {pathChecksum, `{"id":"a_v1","format":"csvgz","checksums":"x"}`,
			`{"id":"a_v1","format":"csvgz","checksums":{}}`, func(c *Client) error {
				_, err := c.Database.Checksums(context.Background(), "a_v1", FormatCSVGZ)
				return err
			}},
		"Downloads": {pathDownloads, `{"downloads":"x"}`, `{"downloads":[{}]}`, func(c *Client) error {
			_, err := c.Database.Downloads(context.Background(), 0)
			return err
		}},
		// The link answering in place of its redirect, whatever the body.
		"DownloadURL": {pathDownload, `{"url":1}`, `{"url":"https://storage.example.test/x"}`,
			func(c *Client) error {
				_, err := c.Database.DownloadURL(context.Background(), "a_v1", FormatCSVGZ)
				return err
			}},
	}
	for name, c := range calls {
		bodies := map[string]string{
			"html": "<html>gateway</html>", "cut off": `{"databases":[`, "empty": "", "array": "[]",
			"string": `"x"`, "null": "null", "object": "{}", "wrong type": c.wrongType, "entry": c.entry,
		}
		for kind, body := range bodies {
			t.Run(name+"/"+kind, func(t *testing.T) {
				t.Parallel()
				route := stubRoute{body: []byte(body)}
				if kind == "html" {
					route.headers = map[string]string{"Content-Type": "text/html"}
				}
				stub := newStub(map[string]stubRoute{c.path: route})
				err := c.do(newTestClient(t, stub, WithRetries(1)))

				if n := stub.count(); n != 2 {
					t.Errorf("sent %d request(s), want 2: an unreadable answer is retried", n)
				}
				var apiErr *Error
				if !errors.As(err, &apiErr) || apiErr.Kind != KindServerError || apiErr.StatusCode != 200 {
					t.Errorf("error was %v, want a server_error carrying 200", err)
				}
			})
		}
	}
}

// A date-time is read only with a zone RFC 3339 allows. time.Time reads an
// offset hour of 24 and a minute of 60 too, so through v2.8.2 +24:00 was a date
// a day off; every other made-up date it already refused.
func TestADateTimeIsReadOnlyWithAZoneRFC3339Allows(t *testing.T) {
	read := map[string]bool{
		"2026-10-05T10:00:00Z": true, "2026-10-05T10:00:00.123Z": true, "2026-10-05T10:00:00+23:59": true,
		"2026-10-05T10:00:00-00:00": true, "2026-10-05T10:00:00+05:30": true,
		"2026-10-05T10:00:00+24:00": false, "2026-10-05T10:00:00-24:00": false, "2026-10-05T10:00:00+24:59": false,
		"2026-10-05T10:00:00+05:60": false, "2026-10-05T10:00:00+0500": false, "2026-10-05T10:00:00": false,
	}
	for value, want := range read {
		t.Run(value, func(t *testing.T) {
			t.Parallel()
			listing := catalog("asn")
			listing["databases"].([]map[string]any)[0]["starts"] = value
			download := map[string]any{"dataset_id": "asn_v1", "format": "csvgz", "outcome": "ok", "sample": false,
				"open": false, "bytes": 760, "http_status": 302, "apikey_id": "ak_1", "client_ip": nil,
				"user_agent": nil, "created": value}
			stub := newStub(map[string]stubRoute{
				pathList:      {body: listing},
				pathDownloads: {body: map[string]any{"downloads": []any{download}}},
			})
			client := newTestClient(t, stub, WithRetries(0))

			_, listErr := client.Database.List(t.Context())
			_, downloadsErr := client.Database.Downloads(t.Context(), 0)
			for call, err := range map[string]error{"List": listErr, "Downloads": downloadsErr} {
				var apiErr *Error
				switch {
				case want && err != nil:
					t.Errorf("%s: %v, want the date read", call, err)
				case !want && (!errors.As(err, &apiErr) || apiErr.Kind != KindServerError || apiErr.StatusCode != 200):
					t.Errorf("%s: error was %v, want a server_error carrying 200", call, err)
				}
			}
		})
	}
}

// A date-time is read in RFC 3339's form alone, its T and Z in either case.
// time.Time refuses a lowercase t or z and reads a one-digit hour and a comma
// before the fraction, so through v2.8.3 the first failed the call and the
// others were dates.
func TestADateTimeIsReadInRFC3339sFormAlone(t *testing.T) {
	at := time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	read := map[string]time.Time{
		"2026-10-05t10:00:00z": at, "2026-10-05t10:00:00Z": at, "2026-10-05T10:00:00z": at,
		"2026-10-05t15:30:00.5+05:30": at.Add(500 * time.Millisecond),
	}
	refused := []string{
		"2026-10-05T1:00:00Z", "2026-10-05T10:00:00,5Z", "2026-10-05T10:00:00.Z", "2026-10-05T10:00Z",
		"2026-10-05 10:00:00Z", " 2026-10-05T10:00:00Z", "2026-10-05T10:00:00Z\n", "٢026-10-05T10:00:00Z",
	}
	answers := map[string]struct {
		path string
		body func(value string) any
		read func(c *Client) (time.Time, error)
	}{
		"List": {pathList, func(value string) any {
			listing := catalog("asn")
			listing["databases"].([]map[string]any)[0]["starts"] = value
			return listing
		}, func(c *Client) (time.Time, error) {
			list, err := c.Database.List(context.Background())
			if err != nil {
				return time.Time{}, err
			}
			return *list[0].Starts, nil
		}},
		"Downloads": {pathDownloads, func(value string) any {
			return map[string]any{"downloads": []any{map[string]any{"dataset_id": "asn_v1", "format": "csvgz",
				"outcome": "ok", "sample": false, "open": false, "bytes": 760, "http_status": 302,
				"apikey_id": "ak_1", "client_ip": nil, "user_agent": nil, "created": value}}}
		}, func(c *Client) (time.Time, error) {
			downloads, err := c.Database.Downloads(context.Background(), 0)
			if err != nil {
				return time.Time{}, err
			}
			return downloads[0].Created, nil
		}},
	}
	for name, answer := range answers {
		for value, want := range read {
			t.Run(name+" reads "+value, func(t *testing.T) {
				t.Parallel()
				stub := newStub(map[string]stubRoute{answer.path: {body: answer.body(value)}})
				got, err := answer.read(newTestClient(t, stub, WithRetries(0)))
				if err != nil || !got.Equal(want) {
					t.Errorf("read %v, %v; want %v", got, err, want)
				}
			})
		}
		for _, value := range refused {
			t.Run(name+" refuses "+value, func(t *testing.T) {
				t.Parallel()
				stub := newStub(map[string]stubRoute{answer.path: {body: answer.body(value)}})
				_, err := answer.read(newTestClient(t, stub, WithRetries(1)))
				var apiErr *Error
				if !errors.As(err, &apiErr) || apiErr.Kind != KindServerError || apiErr.StatusCode != 200 {
					t.Errorf("error was %v, want a server_error carrying 200", err)
				}
				if n := stub.count(); n != 2 {
					t.Errorf("sent %d request(s), want 2", n)
				}
			})
		}
	}
}

// A number keeps every digit through the walk that respells a date-time.
func TestANumberPastAFloatsPrecisionIsReadExactly(t *testing.T) {
	stub := newStub(map[string]stubRoute{pathDownloads: {body: []byte(`{"downloads":[{"dataset_id":"asn_v1",` +
		`"format":"csvgz","outcome":"ok","sample":false,"open":false,"bytes":9007199254740993,` +
		`"http_status":302,"apikey_id":"ak_1","client_ip":null,"user_agent":null,"created":"2026-10-05T10:00:00Z"}]}`)}})
	downloads, err := newTestClient(t, stub).Database.Downloads(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := *downloads[0].Bytes; got != 9007199254740993 {
		t.Errorf("bytes read as %d, want 9007199254740993", got)
	}
}

// An answer followed by anything but whitespace is not the answer.
func TestAnAnswerWithTrailingDataIsARetriedServerError(t *testing.T) {
	stub := newStub(map[string]stubRoute{pathList: {body: []byte(`{"databases":[]} {"databases":[]}`)}})
	_, err := newTestClient(t, stub, WithRetries(1)).Database.List(context.Background())
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Kind != KindServerError || apiErr.StatusCode != 200 {
		t.Errorf("error was %v, want a server_error carrying 200", err)
	}
	if n := stub.count(); n != 2 {
		t.Errorf("sent %d request(s), want 2", n)
	}
}

// Seconds as digits, or an HTTP date in any of its three forms, in GMT, and
// nothing else: through v2.6.0 ParseInt read +1 as a second.
func TestARetryAfterIsDigitsOrAnHTTPDate(t *testing.T) {
	at := time.Now().UTC().Add(time.Hour)
	cases := map[string]ErrorKind{
		"+1": KindQuotaExceeded, "0x10": KindQuotaExceeded, "1_0": KindQuotaExceeded, "1e3": KindQuotaExceeded,
		"1.5": KindQuotaExceeded, "-1": KindQuotaExceeded, "x": KindQuotaExceeded, "tomorrow": KindQuotaExceeded,
		"120": KindRateLimited, at.Format(http.TimeFormat): KindRateLimited,
		"0": KindRateLimited, "Thu, 01 Jan 2026 00:00:00 GMT": KindRateLimited,
		"99999999999999999999":                      KindRateLimited,
		at.Format("Monday, 02-Jan-06 15:04:05 GMT"): KindRateLimited, at.Format(time.ANSIC): KindRateLimited,
		// Through v2.8.2 RFC 850's form was read in any zone.
		at.Format("Monday, 02-Jan-06 15:04:05 PST"):  KindQuotaExceeded,
		at.Format("Monday, 02-Jan-06 15:04:05 XYZ"):  KindQuotaExceeded,
		at.Format("Mon, 02 Jan 2006 15:04:05 PST"):   KindQuotaExceeded,
		at.Format("Mon, 02 Jan 2006 15:04:05 +0000"): KindQuotaExceeded,
	}
	for value, want := range cases {
		got := errorFromResponse(http.StatusTooManyRequests, http.Header{"Retry-After": {value}}, nil)
		if got.Kind != want {
			t.Errorf("Retry-After %q read as %s, want %s", value, got.Kind, want)
		}
	}
}

// A Retry-After of 0, or a date already past, asks for no particular wait and
// is still a throttle, retried on the client's own backoff. Through v3.5.2 it
// read as a spent quota, never retried.
func TestARetryAfterOfNoTimeIsARateLimitRetriedOnTheBackoff(t *testing.T) {
	for _, header := range []string{"0", "Thu, 01 Jan 2026 00:00:00 GMT"} {
		t.Run(header, func(t *testing.T) {
			stub := newStub(map[string]stubRoute{
				pathList: {
					status:  http.StatusTooManyRequests,
					body:    map[string]string{"rc": "RATE_LIMITED"},
					headers: map[string]string{"Retry-After": header},
				},
			})
			client := newTestClient(t, stub, WithRetries(1))

			start := time.Now()
			_, err := client.Database.List(t.Context())

			var apiErr *Error
			if !errors.As(err, &apiErr) || apiErr.Kind != KindRateLimited || !apiErr.Retryable() {
				t.Fatalf("error was %v, want a retryable rate_limited *Error", err)
			}
			if n := stub.count(); n != 2 {
				t.Errorf("sent %d request(s), want the first and one retry", n)
			}
			if waited := time.Since(start); waited < retryBaseDelay {
				t.Errorf("retried after %s, want the backoff of %s", waited, retryBaseDelay)
			}
		})
	}
}

// Zero means "the API's own default", which is what a caller who does not care
// passes. Sending limit=0 would be rejected by the schema's minimum of 1.
func TestDownloadsOmitsALimitItWasNotGiven(t *testing.T) {
	stub := newStub(map[string]stubRoute{
		pathDownloads: {body: map[string]any{"downloads": []any{}}},
	})
	client := newTestClient(t, stub)

	for _, limit := range []int{0, -1} {
		if _, err := client.Database.Downloads(t.Context(), limit); err != nil {
			t.Fatalf("Downloads(%d): %v", limit, err)
		}
	}
	if _, err := client.Database.Downloads(t.Context(), 25); err != nil {
		t.Fatalf("Downloads(25): %v", err)
	}

	want := []string{"", "", "limit=25"}
	for i, call := range stub.seen() {
		if call.query != want[i] {
			t.Errorf("request %d asked %q, want %q", i, call.query, want[i])
		}
	}
}

func TestDownloadURLReturnsTheRedirectRatherThanFollowingIt(t *testing.T) {
	const location = "https://s3.example.test/bogon_ip_v1.csv.gz?X-Amz-Signature=abc"
	stub := newStub(map[string]stubRoute{
		pathDownload: {status: http.StatusFound, headers: map[string]string{"Location": location}},
	})
	client := newTestClient(t, stub)

	url, err := client.Database.DownloadURL(t.Context(), "bogon_ip_v1", FormatCSVGZ)
	if err != nil {
		t.Fatalf("DownloadURL: %v", err)
	}

	if url != location {
		t.Errorf("DownloadURL = %q, want %q", url, location)
	}
	// Following it would have streamed the database itself into memory.
	if stub.count() != 1 {
		t.Errorf("issued %d request(s), want 1", stub.count())
	}
}

// A 302 with nothing to follow is the API failing, not the caller: returning an
// empty string would send a caller off to fetch "".
func TestA302WithNoLocationIsAnError(t *testing.T) {
	stub := newStub(map[string]stubRoute{pathDownload: {status: http.StatusFound}})
	client := newTestClient(t, stub, WithRetries(0))

	_, err := client.Database.DownloadURL(t.Context(), "bogon_ip_v1", FormatCSVGZ)

	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Kind != KindServerError {
		t.Fatalf("error was %v, want a server_error *Error", err)
	}
}

func TestRetriesAreConfigurable(t *testing.T) {
	stub := newStub(map[string]stubRoute{
		pathList: {status: http.StatusInternalServerError, body: map[string]string{"rc": "INTERNAL"}},
	})
	client := newTestClient(t, stub, WithRetries(3))

	if _, err := client.Database.List(t.Context()); err == nil {
		t.Fatal("a 500 should have failed the call")
	}
	// One initial attempt plus three retries.
	if stub.count() != 4 {
		t.Errorf("issued %d request(s), want 4", stub.count())
	}
}

// A 429 with no Retry-After is a spent quota, and retrying it is hammering
// it, since it will not recover until its window rolls over.
func TestASpentQuotaIsNeverRetried(t *testing.T) {
	stub := newStub(map[string]stubRoute{
		pathList: {status: http.StatusTooManyRequests, body: map[string]string{"rc": "QUOTA_EXCEEDED"}},
	})
	client := newTestClient(t, stub, WithRetries(5))

	_, err := client.Database.List(t.Context())
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Kind != KindQuotaExceeded {
		t.Fatalf("error was %v, want a quota_exceeded *Error", err)
	}
	if stub.count() != 1 {
		t.Errorf("issued %d request(s), want 1", stub.count())
	}
}

func TestARateLimitIsRetriedAfterTheServerSuppliedWait(t *testing.T) {
	stub := newStub(map[string]stubRoute{
		pathList: {
			status:  http.StatusTooManyRequests,
			body:    map[string]string{"rc": "RATE_LIMITED"},
			headers: map[string]string{"Retry-After": "1"},
		},
	})
	client := newTestClient(t, stub, WithRetries(1))

	start := time.Now()
	if _, err := client.Database.List(t.Context()); err == nil {
		t.Fatal("the call should still have failed after its retry")
	}

	if stub.count() != 2 {
		t.Errorf("issued %d request(s), want 2", stub.count())
	}
	// The header, not the backoff schedule, decides the wait.
	if waited := time.Since(start); waited < time.Second {
		t.Errorf("waited %s before retrying, want at least the 1s Retry-After", waited)
	}
}

// A Retry-After may also be an HTTP date, and reading it as an integer silently
// yields zero, which reclassifies a throttle as a spent quota.
func TestRetryAfterIsReadAsSecondsOrAsAnHTTPDate(t *testing.T) {
	cases := []struct {
		header string
		want   ErrorKind
	}{
		{"2", KindRateLimited},
		{time.Now().Add(2 * time.Second).UTC().Format(http.TimeFormat), KindRateLimited},
		{"-5", KindQuotaExceeded},
		{"not-a-delay", KindQuotaExceeded},
		{"", KindQuotaExceeded},
	}
	for _, c := range cases {
		t.Run(c.header, func(t *testing.T) {
			stub := newStub(map[string]stubRoute{
				pathList: {
					status:  http.StatusTooManyRequests,
					body:    map[string]string{"rc": "RATE_LIMITED"},
					headers: map[string]string{"Retry-After": c.header},
				},
			})
			client := newTestClient(t, stub, WithRetries(0))

			_, err := client.Database.List(t.Context())
			var apiErr *Error
			if !errors.As(err, &apiErr) {
				t.Fatalf("error was %v, want an *Error", err)
			}
			if apiErr.Kind != c.want {
				t.Errorf("Retry-After %q classified as %q, want %q", c.header, apiErr.Kind, c.want)
			}
		})
	}
}

// A Retry-After past 2^31 - 1 ms is still a throttle, but the server's word is
// not held to: the call waits the client's own backoff and stays rate_limited.
// Through v2.3.1 2147484 held a call ~24.8 days and a year-9999 date for good,
// 2^63 - 1 seconds multiplied out wrapped to -1s, a spent quota, and
// 18446744074 to a 290ms wait.
func TestARetryAfterTooLongToHoldWaitsTheBackoff(t *testing.T) {
	for _, header := range []string{
		"2147484", "9223372036", "9223372036854775807", "18446744074", "Fri, 31 Dec 9999 23:59:59 GMT",
	} {
		t.Run(header, func(t *testing.T) {
			stub := newStub(map[string]stubRoute{
				pathList: {
					status:  http.StatusTooManyRequests,
					body:    map[string]string{"rc": "RATE_LIMITED"},
					headers: map[string]string{"Retry-After": header},
				},
			})
			client := newTestClient(t, stub, WithRetries(1))
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			_, err := client.Database.List(ctx)

			var apiErr *Error
			if !errors.As(err, &apiErr) || apiErr.Kind != KindRateLimited {
				t.Fatalf("error was %v, want rate_limited after one retry", err)
			}
			if stub.count() != 2 {
				t.Errorf("issued %d request(s), want 2", stub.count())
			}
		})
	}
}

// Every path the client appends starts with a slash, so one left on the base
// URL doubled into //api/v2/..., which the API answers with a redirect this
// client never follows: through v2.3.1 two or three trailing slashes failed
// every call, the database and OAuth alike.
func TestEveryTrailingSlashOnTheBaseURLIsDropped(t *testing.T) {
	for _, suffix := range []string{"/", "//", "///"} {
		t.Run(suffix, func(t *testing.T) {
			routes := okRoutes("8.8.8.8", "9.9.9.9")
			routes["myip"] = stubRoute{body: answerAbout("8.8.4.4", nil)}
			routes["asn/9009"] = stubRoute{body: corpusBody("asn-free-answer")}
			routes["domain/example.com"] = stubRoute{body: corpusBody("domain-free-answer")}
			routes[pathList] = stubRoute{body: catalog("bogon_ip")}
			routes[pathDownload] = stubRoute{
				status:  http.StatusFound,
				headers: map[string]string{"Location": "https://s3.example.test/x?X-Amz-Signature=abc"},
			}
			routes[".well-known/oauth-authorization-server"] = stubRoute{body: map[string]string{
				"issuer":                 "https://example.test",
				"authorization_endpoint": "https://example.test/oauth/authorize",
				"token_endpoint":         "https://example.test/oauth/token",
			}}
			stub := newStub(routes)
			client := newTestClient(t, stub, WithBaseURL("https://api.example.test"+suffix), WithRetries(0))

			if _, err := client.Lookup(t.Context(), "8.8.8.8"); err != nil {
				t.Errorf("Lookup: %v", err)
			}
			if _, err := client.LookupBatch(t.Context(), []string{"9.9.9.9"}); err != nil {
				t.Errorf("LookupBatch: %v", err)
			}
			if _, err := client.MyIP(t.Context()); err != nil {
				t.Errorf("MyIP: %v", err)
			}
			if _, err := client.LookupASN(t.Context(), 9009); err != nil {
				t.Errorf("LookupASN: %v", err)
			}
			if _, err := client.LookupDomain(t.Context(), "example.com"); err != nil {
				t.Errorf("LookupDomain: %v", err)
			}
			if _, err := client.Database.List(t.Context()); err != nil {
				t.Errorf("List: %v", err)
			}
			if _, err := client.Database.DownloadURL(t.Context(), "bogon_ip_v1", FormatCSVGZ); err != nil {
				t.Errorf("DownloadURL: %v", err)
			}
			if _, err := client.Oauth.Metadata(t.Context()); err != nil {
				t.Errorf("Oauth.Metadata: %v", err)
			}
			for _, call := range stub.seen() {
				if strings.HasPrefix(call.path, "//") || strings.HasPrefix(call.path, "/api//") {
					t.Errorf("sent %s", call.url)
				}
			}
			if n := stub.count(); n != 8 {
				t.Errorf("sent %d request(s), want one per call", n)
			}
		})
	}
}

// A refusal with no readable body still has to say something useful. The
// fallback is the status, and it must not be an empty message.
func TestARefusalWithNoEnvelopeStillCarriesAMessage(t *testing.T) {
	stub := newStub(map[string]stubRoute{
		pathList: {status: http.StatusServiceUnavailable},
	})
	client := newTestClient(t, stub, WithRetries(0))

	_, err := client.Database.List(t.Context())
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("error was %v, want an *Error", err)
	}
	if apiErr.Message == "" {
		t.Error("Message is empty, so the failure says nothing at all")
	}
	if !strings.Contains(apiErr.Error(), "503") {
		t.Errorf("Error() = %q, and does not name the status it fell back to", apiErr)
	}
}

// The retry loop takes its deadline from ctx, or a canceled call would sleep
// out the whole backoff schedule before noticing.
func TestACanceledContextEndsTheRetryLoop(t *testing.T) {
	stub := newStub(map[string]stubRoute{
		pathList: {
			status:  http.StatusTooManyRequests,
			body:    map[string]string{"rc": "RATE_LIMITED"},
			headers: map[string]string{"Retry-After": "30"},
		},
	})
	client := newTestClient(t, stub, WithRetries(2))
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	if _, err := client.Database.List(ctx); err == nil {
		t.Fatal("the call should have failed")
	}

	if waited := time.Since(start); waited > 5*time.Second {
		t.Errorf("waited %s, so the 30s Retry-After outlived the context", waited)
	}
}

var checksumBody = map[string]any{
	"id": "bogon_ip_v1", "format": "csvgz",
	"checksums": map[string]string{
		"md5": "d41d8cd9", "sha1": "da39a3ee", "sha256": "e3b0c442", "sha512": "cf83e135",
	},
}
