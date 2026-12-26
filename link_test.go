// A download link the transport cannot fetch or parse ends as an *Error that
// holds neither the link nor its signature.

package internetdata

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestALinkThatCannotBeFetchedIsAnErrorWithoutIt(t *testing.T) {
	const signature = "X-Amz-Signature=5ignedvalue"
	for name, link := range map[string]string{
		"relative":              "/bucket/file?" + signature,
		"no scheme":             "bucket/file?" + signature,
		"a port past 65535":     "http://127.0.0.1:70000/file?" + signature,
		"a port that is a word": "http://127.0.0.1:port/file?" + signature,
		"a login, and refused":  "http://user:pa55word@127.0.0.1:1/file?" + signature,
		"a bad host":            "http://bad host/file?" + signature,
		"an unclosed bracket":   "http://[::1/file?" + signature,
		"a bad escape":          "http://127.0.0.1:1/%zz?" + signature,
		"a closed port":         "http://127.0.0.1:1/file?" + signature,
		"an unknown scheme":     "ftp://127.0.0.1/file?" + signature,
		"a control character":   "http://127.0.0.1:1/\x01?" + signature,
	} {
		t.Run(name, func(t *testing.T) {
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header()["Location"] = []string{link}
				w.WriteHeader(http.StatusFound)
			}))
			t.Cleanup(origin.Close)
			client, err := New(WithBaseURL(origin.URL), WithRetries(0))
			if err != nil {
				t.Fatalf("New: %v", err)
			}

			_, err = client.Database.Download(t.Context(), "bogon_ip_v1", FormatCSVGZ, io.Discard)

			var apiErr *Error
			if !errors.As(err, &apiErr) {
				t.Fatalf("%v, want an *Error", err)
			}
			said := chain(err)
			for _, secret := range []string{"5ignedvalue", "pa55word"} {
				if strings.Contains(said, secret) {
					t.Errorf("the error holds the link: %s", said)
				}
			}
		})
	}
}

// A body cut off part way is handed back as it happened, with nothing of the
// link.
func TestADownloadCutOffPartWaySaysNothingOfTheLink(t *testing.T) {
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000000")
		_, _ = w.Write(make([]byte, 1000))
		panic(http.ErrAbortHandler)
	}))
	t.Cleanup(storage.Close)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", storage.URL+"/file?X-Amz-Signature=5ignedvalue")
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(origin.Close)
	client, err := New(WithBaseURL(origin.URL), WithRetries(0))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, toWriter := client.Database.Download(t.Context(), "bogon_ip_v1", FormatCSVGZ, io.Discard)
	_, toFile := client.Database.DownloadFile(t.Context(), "bogon_ip_v1", FormatCSVGZ, t.TempDir()+"/x")
	_, toBytes := client.Database.DownloadBytes(t.Context(), "bogon_ip_v1", FormatCSVGZ)
	for _, err := range []error{toWriter, toFile, toBytes} {
		if err == nil || strings.Contains(chain(err), "5ignedvalue") {
			t.Errorf("%v, want an error without the link", err)
		}
	}
}
