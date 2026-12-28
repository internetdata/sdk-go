// The download path, exercised against a real HTTP origin rather than the stub
// transport: the whole point of these methods is what the client does with a
// 302 and with a body too large to hold, and a stub answers neither.

package internetdata

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var small = []byte("start_ip,end_ip\n10.0.0.0,10.255.255.255\n")

func TestDownloadFileFollowsTheRedirectAndWritesTheFile(t *testing.T) {
	origin := newOrigin(t, originConfig{})
	path := filepath.Join(t.TempDir(), "bogon_ip_v1.csv.gz")

	written, err := origin.client.Database.DownloadFile(t.Context(), "bogon_ip_v1", FormatCSVGZ, path)
	if err != nil {
		t.Fatalf("DownloadFile: %v", err)
	}

	if written != int64(len(small)) {
		t.Errorf("wrote %d byte(s), want %d", written, len(small))
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the download back: %v", err)
	}
	if !bytes.Equal(got, small) {
		t.Errorf("the file holds %q, want %q", got, small)
	}
	if _, err := os.Stat(path + ".part"); !os.IsNotExist(err) {
		t.Error("the .part file outlived a successful transfer")
	}
	origin.assertPaths(t, pathDownload, "/blob")
}

func TestDownloadStreamsIntoAWriter(t *testing.T) {
	origin := newOrigin(t, originConfig{})
	var sink bytes.Buffer

	written, err := origin.client.Database.Download(t.Context(), "bogon_ip_v1", FormatCSVGZ, &sink)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}

	if written != int64(len(small)) {
		t.Errorf("wrote %d byte(s), want %d", written, len(small))
	}
	if !bytes.Equal(sink.Bytes(), small) {
		t.Errorf("the writer holds %q, want %q", sink.Bytes(), small)
	}
}

func TestDownloadBytesAgreesWithTheStreamedCopy(t *testing.T) {
	origin := newOrigin(t, originConfig{})
	var streamed bytes.Buffer
	if _, err := origin.client.Database.Download(
		t.Context(), "bogon_ip_v1", FormatCSVGZ, &streamed); err != nil {
		t.Fatalf("Download: %v", err)
	}

	got, err := origin.client.Database.DownloadBytes(t.Context(), "bogon_ip_v1", FormatCSVGZ)
	if err != nil {
		t.Fatalf("DownloadBytes: %v", err)
	}

	if !bytes.Equal(got, streamed.Bytes()) {
		t.Errorf("DownloadBytes = %q, and the streamed copy = %q", got, streamed.Bytes())
	}
	if !bytes.Equal(got, small) {
		t.Errorf("DownloadBytes = %q, want %q", got, small)
	}
}

// A body shorter than the Content-Length it declared is a transfer that was cut
// off, and handing back what did arrive would look like a smaller database.
func TestDownloadBytesRefusesATruncatedBody(t *testing.T) {
	origin := newOrigin(t, originConfig{blobBytes: 4 << 20, dieAfterBytes: 1 << 20})

	got, err := origin.client.Database.DownloadBytes(t.Context(), "bogon_ip_v1", FormatCSVGZ)

	if err == nil {
		t.Fatalf("a truncated transfer returned %d byte(s) and no error", len(got))
	}
	if got != nil {
		t.Errorf("a failed DownloadBytes handed back %d byte(s)", len(got))
	}
}

// The key authorizes the API call that mints the link. The link is presigned and
// authorizes itself, so forwarding the key on would hand a credential to a host
// that has no business seeing it.
func TestTheAPIKeyReachesTheAPIAndNeverObjectStorage(t *testing.T) {
	origin := newOrigin(t, originConfig{})

	path := filepath.Join(t.TempDir(), "keys.csv.gz")
	if _, err := origin.client.Database.DownloadFile(
		t.Context(), "bogon_ip_v1", FormatCSVGZ, path); err != nil {
		t.Fatalf("DownloadFile: %v", err)
	}

	api := origin.request(t, pathDownload)
	if !strings.Contains(api.Header.Get("Authorization"), testKey) {
		t.Error("the API request carried no key, so this proves nothing about the second one")
	}
	storage := origin.request(t, "/blob")
	for name, values := range storage.Header {
		for _, value := range values {
			if strings.Contains(value, testKey) {
				t.Errorf("the key leaked to object storage in %s: %s", name, value)
			}
		}
	}
	if strings.Contains(storage.URL.RawQuery, testKey) {
		t.Errorf("the key leaked into the storage query string: %s", storage.URL.RawQuery)
	}
}

// The assertion that matters most: a body far larger than any sane buffer has to
// move through the process without ever being resident. The threshold is an
// eighth of the payload, so a buffering implementation cannot slip under it.
func TestALargeBodyIsStreamedNotBuffered(t *testing.T) {
	const size int64 = 2 << 30
	const ceiling = size / 8
	origin := newOrigin(t, originConfig{blobBytes: size})

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	written, err := origin.client.Database.Download(t.Context(), "bogon_ip_v1", FormatCSVGZ, io.Discard)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}

	if written != size {
		t.Errorf("transferred %d byte(s) of a %d byte body", written, size)
	}
	// Memory taken from the OS, not the live heap: a buffering implementation
	// frees its buffer at the end of the call but cannot hide having held it.
	grew := int64(after.HeapSys) - int64(before.HeapSys)
	if grew > ceiling {
		t.Errorf("the heap grew %d MiB for a %d MiB body, so the body was held",
			grew>>20, size>>20)
	}
}

// A known-size body is held once: filled into a buffer of its declared length
// and handed back. Sized to it, a Buffer grew again before it could see the end
// of a body that hands its end over apart from its last bytes, as HTTP/2 does,
// and a body past the pre-size doubled on the way. TotalAlloc counts every byte
// allocated, which is what a doubling spends and a single buffer does not.
func TestDownloadBytesAllocatesNearTheBody(t *testing.T) {
	for _, size := range []int64{48 << 20, 200 << 20} {
		for _, apart := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d MiB, end apart %v", size>>20, apart), func(t *testing.T) {
				origin := newOrigin(t, originConfig{blobBytes: size, endsSeparately: apart})

				var before, after runtime.MemStats
				runtime.GC()
				runtime.ReadMemStats(&before)
				got, err := origin.client.Database.DownloadBytes(t.Context(), "bogon_ip_v1", FormatMMDB)
				runtime.ReadMemStats(&after)
				if err != nil {
					t.Fatalf("DownloadBytes: %v", err)
				}
				if int64(len(got)) != size {
					t.Fatalf("DownloadBytes returned %d byte(s) of a %d byte body", len(got), size)
				}

				allocated := int64(after.TotalAlloc - before.TotalAlloc)
				t.Logf("a %d MiB body allocated %d MiB", size>>20, allocated>>20)
				if allocated > size*3/2 {
					t.Errorf("a %d MiB body allocated %d MiB, want under %d MiB", size>>20, allocated>>20, size*3/2>>20)
				}
			})
		}
	}
}

func TestObjectStorageRefusingTheLinkIsNotReportedAsACatalogFailure(t *testing.T) {
	origin := newOrigin(t, originConfig{storageStatus: http.StatusForbidden})

	_, err := origin.client.Database.DownloadBytes(t.Context(), "bogon_ip_v1", FormatCSVGZ)

	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("DownloadBytes error is %T (%v), want *Error", err, err)
	}
	if apiErr.Kind != KindForbidden {
		t.Errorf("Kind = %q, want %q", apiErr.Kind, KindForbidden)
	}
	if apiErr.Retryable() {
		t.Error("a refused link is not worth retrying")
	}
	if !strings.Contains(apiErr.Message, "object storage") {
		t.Errorf("Message = %q, and does not say which host refused", apiErr.Message)
	}
}

// A truncated file that looks complete is worse than no file: the next run reads
// it as a whole database. The bytes land beside the destination and the name
// only appears on success.
func TestATransferThatDiesPartWayLeavesNothingAtTheDestination(t *testing.T) {
	origin := newOrigin(t, originConfig{blobBytes: 4 << 20, dieAfterBytes: 1 << 20})
	path := filepath.Join(t.TempDir(), "half-a-database.csv.gz")

	_, err := origin.client.Database.DownloadFile(t.Context(), "bogon_ip_v1", FormatCSVGZ, path)

	if err == nil {
		t.Fatal("a transfer that lost its connection reported success")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a truncated file is sitting at the destination")
	}
	if _, err := os.Stat(path + ".part"); !os.IsNotExist(err) {
		t.Error("the .part file was left behind")
	}
}

// The declared length is the server's word, so it sizes nothing unchecked:
// make([]byte, 1<<62) panicked with "makeslice: len out of range" in the
// caller's goroutine. The call fails instead. At least a buffer's worth is
// written before the abort, or the head never leaves the server and this
// measures a retried header failure instead.
func TestDownloadBytesFailsALengthNoProcessCanHold(t *testing.T) {
	origin := newOrigin(t, originConfig{blobBytes: 1 << 62, dieAfterBytes: 1 << 20})

	got, err := origin.client.Database.DownloadBytes(t.Context(), "bogon_ip_v1", FormatCSVGZ)
	if err == nil {
		t.Fatalf("a 4 EiB promise came back as %d byte(s)", len(got))
	}
	if n := origin.blobRequests(); n != 1 {
		t.Errorf("object storage was asked %d time(s), want 1", n)
	}
}

// Object storage's Retry-After is the server's word too: past 2^31 - 1 ms the
// transfer waits the client's own backoff rather than ~24.8 days.
func TestAStorageRetryAfterTooLongToHoldWaitsTheBackoff(t *testing.T) {
	origin := newOrigin(t, originConfig{storageRefusals: 1, storageRetryAfter: "2147484", retries: 1})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	got, err := origin.client.Database.DownloadBytes(ctx, "bogon_ip_v1", FormatCSVGZ)
	if err != nil {
		t.Fatalf("DownloadBytes: %v", err)
	}
	if !bytes.Equal(got, small) {
		t.Errorf("got %d byte(s), want the %d-byte file", len(got), len(small))
	}
	if n := origin.blobRequests(); n != 2 {
		t.Errorf("object storage was asked %d time(s), want 2", n)
	}
}

// The half of the .part guard a cleanup step cannot fake: a destination opened
// directly is truncated before the first byte arrives, so yesterday's good copy
// is gone whether or not the refresh then succeeds.
func TestAFailedRefreshLeavesThePreviousCopyIntact(t *testing.T) {
	origin := newOrigin(t, originConfig{blobBytes: 4 << 20, dieAfterBytes: 1 << 20})
	path := filepath.Join(t.TempDir(), "bogon_ip_v1.csv.gz")
	if err := os.WriteFile(path, small, 0o644); err != nil {
		t.Fatalf("seeding the previous copy: %v", err)
	}

	if _, err := origin.client.Database.DownloadFile(
		t.Context(), "bogon_ip_v1", FormatCSVGZ, path); err == nil {
		t.Fatal("a transfer that lost its connection reported success")
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the previous copy is gone: %v", err)
	}
	if !bytes.Equal(got, small) {
		t.Errorf("the previous copy now holds %d byte(s), want the %d it had", len(got), len(small))
	}
}

// Only the response HEAD of a transfer is retried. A 5xx there has written
// nothing, so it is as transient as the API's; a body that dies part way is
// never fetched again, or the second copy would append to the bytes already
// written. Each half pins the other, so neither passes vacuously.
func TestAStorage5xxBeforeTheBodyIsRetried(t *testing.T) {
	origin := newOrigin(t, originConfig{storageRefusals: 1, retries: 2})

	got, err := origin.client.Database.DownloadBytes(t.Context(), "bogon_ip_v1", FormatCSVGZ)

	if n := origin.blobRequests(); n != 2 {
		t.Fatalf("object storage was asked %d time(s), want 2: the 503 and its retry", n)
	}
	if err != nil {
		t.Fatalf("DownloadBytes: %v", err)
	}
	if !bytes.Equal(got, small) {
		t.Errorf("got %q, want %q", got, small)
	}
}

func TestATransferThatDiesPartWayIsNotFetchedAgain(t *testing.T) {
	for name, download := range map[string]func(*testOrigin) error{
		"DownloadFile": func(o *testOrigin) error {
			path := filepath.Join(t.TempDir(), "bogon_ip_v1.csv.gz")
			_, err := o.client.Database.DownloadFile(t.Context(), "bogon_ip_v1", FormatCSVGZ, path)
			return err
		},
		"DownloadBytes": func(o *testOrigin) error {
			_, err := o.client.Database.DownloadBytes(t.Context(), "bogon_ip_v1", FormatCSVGZ)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			origin := newOrigin(t, originConfig{blobBytes: 4 << 20, dieAfterBytes: 1 << 20, retries: 2})

			err := download(origin)

			if n := origin.blobRequests(); n != 1 {
				t.Fatalf("object storage was asked %d time(s), want 1: a dead body is never fetched again", n)
			}
			if err == nil {
				t.Fatal("a transfer that lost its connection reported success")
			}
		})
	}
}

const testKey = "secret-key"

type originConfig struct {
	blobBytes     int64
	storageStatus int
	dieAfterBytes int
	// How many storage requests are answered 503 before the file is served, or
	// 429 with storageRetryAfter where one is set.
	storageRefusals   int
	storageRetryAfter string
	retries           int
	// Serves the body the way HTTP/2 hands one over: the last bytes in one
	// Read, and the end in the next.
	endsSeparately bool
}

// Serves the API's 302 and the object storage it points at, on one origin, and
// records every request so a test can assert what did NOT happen.
type testOrigin struct {
	client *Client

	mu   sync.Mutex
	seen []*http.Request
}

func newOrigin(t *testing.T, cfg originConfig) *testOrigin {
	t.Helper()
	origin := &testOrigin{}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin.record(r)
		// Absolute, and carrying a signature, as the real 302 to object storage
		// is: a presigned URL is on another host entirely, so nothing here may
		// lean on a relative one.
		origin.serve(w, r, server.URL+"/blob?X-Amz-Signature=abc", cfg)
	}))
	t.Cleanup(server.Close)

	options := []Option{WithAPIKey(testKey), WithBaseURL(server.URL), WithRetries(cfg.retries)}
	if cfg.endsSeparately {
		options = append(options, WithHTTPClient(&http.Client{Transport: endsSeparately{http.DefaultTransport}}))
	}
	client, err := New(options...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	origin.client = client
	return origin
}

func (o *testOrigin) serve(w http.ResponseWriter, r *http.Request, blobURL string, cfg originConfig) {
	if r.URL.Path == pathDownload {
		http.Redirect(w, r, blobURL, http.StatusFound)
		return
	}
	if r.URL.Path != "/blob" {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"rc":"UNKNOWN_DATASET"}`)
		return
	}
	if o.blobRequests() <= cfg.storageRefusals {
		if cfg.storageRetryAfter != "" {
			w.Header().Set("Retry-After", cfg.storageRetryAfter)
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if cfg.storageStatus != 0 && cfg.storageStatus != http.StatusOK {
		w.WriteHeader(cfg.storageStatus)
		fmt.Fprint(w, "<Error><Code>AccessDenied</Code></Error>")
		return
	}
	if cfg.blobBytes == 0 {
		w.Header().Set("Content-Length", fmt.Sprint(len(small)))
		w.Write(small)
		return
	}
	w.Header().Set("Content-Length", fmt.Sprint(cfg.blobBytes))
	if cfg.dieAfterBytes > 0 {
		// Promises blobBytes and delivers fewer, then drops the connection: the
		// transfer fails with the destination already part written.
		io.CopyN(w, filler{}, int64(cfg.dieAfterBytes))
		panic(http.ErrAbortHandler)
	}
	io.CopyN(w, filler{}, cfg.blobBytes)
}

func (o *testOrigin) record(r *http.Request) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.seen = append(o.seen, r.Clone(r.Context()))
}

func (o *testOrigin) blobRequests() int {
	n := 0
	for _, path := range o.paths() {
		if path == "/blob" {
			n++
		}
	}
	return n
}

func (o *testOrigin) paths() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.pathsLocked()
}

func (o *testOrigin) pathsLocked() []string {
	paths := make([]string, len(o.seen))
	for i, r := range o.seen {
		paths[i] = r.URL.Path
	}
	return paths
}

func (o *testOrigin) assertPaths(t *testing.T, want ...string) {
	t.Helper()
	got := o.paths()
	if len(got) != len(want) {
		t.Fatalf("the origin saw %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("request %d went to %q, want %q", i, got[i], want[i])
		}
	}
}

func (o *testOrigin) request(t *testing.T, path string) *http.Request {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, r := range o.seen {
		if r.URL.Path == path {
			return r
		}
	}
	t.Fatalf("the origin was never asked for %q, it saw %v", path, o.pathsLocked())
	return nil
}

type endsSeparately struct{ http.RoundTripper }

func (e endsSeparately) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := e.RoundTripper.RoundTrip(req)
	if err == nil {
		res.Body = separateEnd{res.Body}
	}
	return res, err
}

type separateEnd struct{ io.ReadCloser }

func (b separateEnd) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 && err == io.EOF {
		err = nil
	}
	return n, err
}

// A reader with no end, so a multi-gigabyte body costs the server nothing to
// serve and the test measures the client rather than the fixture.
type filler struct{}

func (filler) Read(p []byte) (int, error) {
	return len(p), nil
}

func TestABuildGoesOnTheDownloadRequestAndNoneWithoutOne(t *testing.T) {
	origin := newOrigin(t, originConfig{})
	db := origin.client.Database
	ctx := t.Context()
	build := db.AtBuild("20261105.0t53s5")

	if _, err := build.DownloadURL(ctx, "bogon_ip_v1", FormatCSVGZ); err != nil {
		t.Fatalf("DownloadURL: %v", err)
	}
	if _, err := build.DownloadBytes(ctx, "bogon_ip_v1", FormatCSVGZ); err != nil {
		t.Fatalf("DownloadBytes: %v", err)
	}
	if _, err := build.Download(ctx, "bogon_ip_v1", FormatCSVGZ, io.Discard); err != nil {
		t.Fatalf("Download: %v", err)
	}
	path := filepath.Join(t.TempDir(), "built.csv.gz")
	if _, err := build.DownloadFile(ctx, "bogon_ip_v1", FormatCSVGZ, path); err != nil {
		t.Fatalf("DownloadFile: %v", err)
	}
	if _, err := db.AtBuild("").DownloadURL(ctx, "bogon_ip_v1", FormatCSVGZ); err != nil {
		t.Fatalf("DownloadURL with an empty build: %v", err)
	}
	if _, err := db.DownloadBytes(ctx, "bogon_ip_v1", FormatCSVGZ); err != nil {
		t.Fatalf("DownloadBytes with no build: %v", err)
	}

	var got []string
	origin.mu.Lock()
	for _, r := range origin.seen {
		if r.URL.Path == pathDownload {
			got = append(got, r.URL.Query().Encode())
		}
	}
	origin.mu.Unlock()
	named := "build=20261105.0t53s5&format=csvgz&id=bogon_ip_v1"
	live := "format=csvgz&id=bogon_ip_v1"
	want := []string{named, named, named, named, live, live}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the download requests asked\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAGoneBuildIsABadRequestAskedOnce(t *testing.T) {
	stub := newStub(map[string]stubRoute{
		pathDownload: {status: http.StatusGone, body: map[string]string{"rc": "BUILD_GONE"}},
	})
	client := newTestClient(t, stub)

	_, err := client.Database.AtBuild("20261029.aaaaaa").DownloadURL(t.Context(), "bogon_ip_v1", FormatCSVGZ)
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("error was %v, want an *internetdata.Error", err)
	}
	if apiErr.Kind != KindBadRequest || apiErr.Retryable() || apiErr.Message != "BUILD_GONE" {
		t.Errorf("got Kind %q, Retryable %v, Message %q; want bad_request, false, BUILD_GONE",
			apiErr.Kind, apiErr.Retryable(), apiErr.Message)
	}
	if n := stub.count(); n != 1 {
		t.Errorf("sent %d request(s), want 1", n)
	}
}

// The download calls keep v2.8's signatures, on DatabaseAPI and on a build
// alike, so an interface a caller declared from them is still satisfied.
// v2.9.0 broke one by giving each a variadic option.
var _ interface {
	DownloadURL(ctx context.Context, id string, format Format) (string, error)
	Download(ctx context.Context, id string, format Format, dst io.Writer) (int64, error)
	DownloadFile(ctx context.Context, id string, format Format, path string) (int64, error)
	DownloadBytes(ctx context.Context, id string, format Format) ([]byte, error)
} = (*DatabaseAPI)(nil)

var _ interface {
	DownloadURL(ctx context.Context, id string, format Format) (string, error)
	Download(ctx context.Context, id string, format Format, dst io.Writer) (int64, error)
	DownloadFile(ctx context.Context, id string, format Format, path string) (int64, error)
	DownloadBytes(ctx context.Context, id string, format Format) ([]byte, error)
} = (*BuildDownloads)(nil)

// A link is handed back only whole, its scheme and host named: anything else
// means something only to whoever resolves it, which the caller handed the link
// cannot. Refused as an empty Location is.
func TestOnlyAWholeHTTPLinkIsHandedBack(t *testing.T) {
	const signed = "?X-Amz-Signature=secretsignature"
	ask := func(location string) (string, error, int) {
		stub := newStub(map[string]stubRoute{
			pathDownload: {status: http.StatusFound, headers: map[string]string{"Location": location}},
		})
		client := newTestClient(t, stub, WithRetries(1))
		link, err := client.Database.DownloadURL(t.Context(), "bogon_ip_v1", FormatCSVGZ)
		return link, err, stub.count()
	}

	for _, location := range []string{
		"/dl/x" + signed, "//s3.example.test/x" + signed, "x" + signed, "dl/x" + signed, "http:x" + signed,
		"https:/x" + signed, "https:///x" + signed, "http://:80/x" + signed, "ftp://s3.example.test/x" + signed,
	} {
		link, err, asked := ask(location)
		var apiErr *Error
		if link != "" || !errors.As(err, &apiErr) || apiErr.Kind != KindServerError ||
			apiErr.StatusCode != http.StatusFound {
			t.Errorf("%s: handed back %q and %v, want a server_error", location, link, err)
			continue
		}
		if asked != 2 {
			t.Errorf("%s: asked %d time(s), want it retried once", location, asked)
		}
		if said := chain(err); strings.Contains(said, "secretsignature") {
			t.Errorf("%s: the error holds the link: %s", location, said)
		}
	}

	for _, location := range []string{
		"https://s3.example.test/x" + signed, "HTTP://s3.example.test:9000/x" + signed,
		"http://[::1]:9000/x" + signed,
	} {
		if link, err, _ := ask(location); err != nil || link != location {
			t.Errorf("%s: handed back %q and %v, want it as served", location, link, err)
		}
	}
}

// A download link's query is a signature, so no failure prints it, nor keeps it
// in an error an app can unwrap: through v3.5.2 a refused connection printed the
// whole link, and so did a Location net/http could not parse.
func TestAFailedDownloadNeverPrintsTheLink(t *testing.T) {
	const signature = "secretsignature"
	cases := map[string]string{
		"refused":          "http://127.0.0.1:1/files/bogon_ip_v1.csv.gz?X-Amz-Signature=" + signature,
		"unparseable":      "http://[bad/files/x?X-Amz-Signature=" + signature,
		"unparseable path": "http://127.0.0.1:1/%zz?X-Amz-Signature=" + signature,
	}
	for name, location := range cases {
		t.Run(name, func(t *testing.T) {
			stub := newStub(map[string]stubRoute{
				pathDownload: {status: http.StatusFound, headers: map[string]string{"Location": location}},
			})
			client := newTestClient(t, stub, WithRetries(0))
			// The transfer goes over a real client, which makes the errors an app sees.
			client.Database.transfer = &http.Client{}

			_, err := client.Database.DownloadBytes(t.Context(), "bogon_ip_v1", FormatCSVGZ)

			var apiErr *Error
			if !errors.As(err, &apiErr) || apiErr.Kind != KindNetwork {
				t.Fatalf("error was %v, want a network *Error", err)
			}
			for cause := err; cause != nil; cause = errors.Unwrap(cause) {
				if shown := fmt.Sprintf("%v %+v", cause, cause); strings.Contains(shown, signature) {
					t.Errorf("the link reached the error: %s", shown)
				}
			}
		})
	}
}

// A transport of the app's own, a retrying client's say, may put the link in the
// error it returns. That one is not printed either, and errors.Is still answers.
func TestATransportsOwnErrorNeverPrintsTheLink(t *testing.T) {
	const location = "http://s3.example.test/files/x?X-Amz-Signature=secretsignature"
	stub := newStub(map[string]stubRoute{
		pathDownload: {status: http.StatusFound, headers: map[string]string{"Location": location}},
	})
	client := newTestClient(t, stub, WithRetries(0))
	client.Database.transfer = &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("GET %s giving up after 3 attempts: %w", req.URL, &url.Error{
			Op: "Get", URL: req.URL.String(), Err: context.DeadlineExceeded,
		})
	})}

	_, err := client.Database.DownloadBytes(t.Context(), "bogon_ip_v1", FormatCSVGZ)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error %v, want context.DeadlineExceeded", err)
	}
	var timeout interface{ Timeout() bool }
	if !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Errorf("error %v, want one that reads as a timeout", err)
	}
	for cause := err; cause != nil; cause = errors.Unwrap(cause) {
		if shown := fmt.Sprintf("%v %+v", cause, cause); strings.Contains(shown, "secretsignature") {
			t.Errorf("the link reached the error: %s", shown)
		}
	}
}

// Without the link the error still names the host, and still says why.
func TestAFailedDownloadNamesTheHostAndKeepsItsCause(t *testing.T) {
	stub := newStub(map[string]stubRoute{pathDownload: {
		status:  http.StatusFound,
		headers: map[string]string{"Location": "http://s3.example.test/files/x?X-Amz-Signature=secretsignature"},
	}})
	client := newTestClient(t, stub, WithRetries(0))
	ctx, cancel := context.WithCancel(t.Context())
	client.Database.transfer = &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		cancel()
		return nil, context.Canceled
	})}

	_, err := client.Database.DownloadBytes(ctx, "bogon_ip_v1", FormatCSVGZ)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want context.Canceled", err)
	}
	var failed *url.Error
	if !errors.As(err, &failed) || failed.URL != "http://s3.example.test" {
		t.Errorf("error %v, want a *url.Error naming the host alone", err)
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
