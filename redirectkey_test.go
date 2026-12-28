// The API key, or a base URL's login, follows a redirect to its own origin
// alone.

package internetdata

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type redirecting struct {
	to    string
	after []string
}

func (r *redirecting) RoundTrip(req *http.Request) (*http.Response, error) {
	res := &http.Response{
		StatusCode: http.StatusForbidden, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}")),
		Request: req,
	}
	if req.URL.String() != r.to {
		res.StatusCode = http.StatusFound
		res.Header.Set("Location", r.to)
		return res, nil
	}
	r.after = append(r.after, req.Header.Get("Authorization"))
	return res, nil
}

func TestACredentialFollowsARedirectToItsOwnOriginAlone(t *testing.T) {
	for _, c := range []struct {
		from, to string
		kept     bool
	}{
		{"https://api.example.test", "https://api.example.test/moved", true},
		{"http://api.example.test", "https://api.example.test/moved", true},
		{"https://api.example.test", "http://api.example.test/moved", false},
		{"https://api.example.test", "https://api.example.test:8443/moved", false},
		{"https://api.example.test", "https://eu.api.example.test/moved", false},
		{"https://api.example.test", "https://other.test/moved", false},
		// One origin spelled two ways, its default port written out.
		{"https://api.example.test", "https://api.example.test:443/moved", true},
		{"https://api.example.test:443", "https://api.example.test/moved", true},
		{"http://api.example.test:80", "https://api.example.test/moved", true},
		{"https://api.example.test", "https://api.example.test:80/moved", false},
	} {
		login := strings.Replace(c.from, "://", "://alice:s3cretpw@", 1)
		for name, options := range map[string][]Option{
			"key":   {WithBaseURL(c.from), WithAPIKey("s3cretkey")},
			"login": {WithBaseURL(login)},
		} {
			transport := &redirecting{to: c.to}
			client, err := New(append(options, WithRetries(0), WithHTTPClient(&http.Client{Transport: transport}))...)
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			_, _ = client.Lookup(t.Context(), "1.1.1.1")
			if len(transport.after) != 1 {
				t.Fatalf("%s %s -> %s: followed %d times", name, c.from, c.to, len(transport.after))
			}
			if got := transport.after[0] != ""; got != c.kept {
				t.Errorf("%s %s -> %s: sent %v, want %v", name, c.from, c.to, got, c.kept)
			}
		}
	}
}

// net/http sends a body again on a 307 or 308, an OAuth form's tokens and codes
// included, so one is not followed to another origin.
func TestABodyFollowsARedirectToItsOwnOriginAlone(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		for to, followed := range map[string]bool{
			"https://id.example.test/moved":     true,
			"https://ID.example.test:443/moved": true,
			"http://id.example.test/moved":      false,
			"https://eu.id.example.test/moved":  false,
			"https://other.test/moved":          false,
		} {
			var sent []string
			transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				res := &http.Response{
					StatusCode: http.StatusForbidden, Header: http.Header{},
					Body: io.NopCloser(strings.NewReader("{}")), Request: req,
				}
				if req.URL.String() != to {
					res.StatusCode = status
					res.Header.Set("Location", to)
					return res, nil
				}
				body, _ := io.ReadAll(req.Body)
				sent = append(sent, string(body))
				return res, nil
			})
			client, err := New(WithBaseURL("https://id.example.test"), WithRetries(0),
				WithHTTPClient(&http.Client{Transport: transport}))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			_, _ = client.Oauth.ExchangeRefreshToken(t.Context(), "id", "s3crettoken")
			_, _ = client.LookupBatch(t.Context(), []string{"1.1.1.1", "8.8.8.8"})
			if got := len(sent) == 2; got != followed || !followed && len(sent) != 0 {
				t.Errorf("%d to %s: sent %q there, want followed %v", status, to, sent, followed)
			}
		}
	}
}
