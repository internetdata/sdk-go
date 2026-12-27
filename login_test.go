// A user and password inside a base URL are sent as they were, and reach
// nothing the library prints or hands to a browser.

package internetdata

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestALoginInTheBaseURLIsSentAndNeverPrinted(t *testing.T) {
	var basic []string
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, _ := r.BasicAuth()
		basic = append(basic, user+" "+password)
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":"no"}`)
	}))
	t.Cleanup(origin.Close)
	address := strings.TrimPrefix(origin.URL, "http://")

	for _, login := range []string{"alice:s3cretpw", "s3crettoken"} {
		basic = nil
		client, err := New(WithBaseURL("http://" + login + "@" + address))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		_, _ = client.Lookup(t.Context(), "1.1.1.1")
		_, _ = client.Oauth.Metadata(t.Context())
		user, password, _ := strings.Cut(login, ":")
		if want := user + " " + password; len(basic) != 2 || basic[0] != want || basic[1] != want {
			t.Errorf("%s: the origin was sent %q, want %q twice", login, basic, want)
		}
		link, err := client.Oauth.AuthorizationURL("id", "https://app.example/cb", "challenge", AuthorizationURLOptions{})
		if err != nil {
			t.Fatalf("AuthorizationURL: %v", err)
		}
		if want := "http://" + address + "/oauth/authorize?"; !strings.HasPrefix(link, want) {
			t.Errorf("AuthorizationURL = %q, want it to start %q", link, want)
		}
		printed := fmt.Sprintf("%v %+v %#v %v %+v %#v %v %#v", client, client, client, client.Oauth, client.Oauth,
			client.Oauth, client.Database, client.Database)
		assertNoLogin(t, "a printed client", printed+link)

		// Nothing listens: the transport's own error names the request.
		closed, err := New(WithBaseURL("http://"+login+"@127.0.0.1:1"), WithRetries(0))
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		calls := map[string]func(context.Context) error{
			"Lookup": func(ctx context.Context) error { _, err := closed.Lookup(ctx, "1.1.1.1"); return err },
			"LookupBatch": func(ctx context.Context) error {
				answers, err := closed.LookupBatch(ctx, []string{"1.1.1.1"})
				return errors.Join(err, answers["1.1.1.1"].Err)
			},
			"List":     func(ctx context.Context) error { _, err := closed.Database.List(ctx); return err },
			"Metadata": func(ctx context.Context) error { _, err := closed.Oauth.Metadata(ctx); return err },
			"Revoke":   func(ctx context.Context) error { return closed.Oauth.Revoke(ctx, "id", "token") },
			"DownloadFile": func(ctx context.Context) error {
				_, err := closed.Database.DownloadFile(ctx, "bogon_ip_v1", FormatCSVGZ, t.TempDir()+"/x")
				return err
			},
		}
		for name, call := range calls {
			err := call(t.Context())
			if err == nil {
				t.Fatalf("%s: answered", name)
			}
			assertNoLogin(t, name, chain(err))
		}
	}
}

// A base URL New refuses is not repeated where it may hold a login.
func TestARefusedBaseURLDoesNotRepeatItsLogin(t *testing.T) {
	for _, base := range []string{
		"alice:s3cretpw@api.example.test",
		"https://alice:s3cretpw@bad host",
		"https://alice:s3cretpw%zz@api.example.test",
		"https://alice:s3cretpw/x@api.example.test",
		"//alice:s3cretpw@api.example.test",
		"https://alice:s3cretpw",
	} {
		_, err := New(WithBaseURL(base))
		if err == nil {
			t.Errorf("New(%q) built a client", base)
			continue
		}
		assertNoLogin(t, base, chain(err))
	}
}

// A password holding a raw / is read as a port and a path, and the URL is
// accepted, since an @ in a path is legitimate. Requests and AuthorizationURL go
// where it says; an error and a printed client hide the path up to its @.
func TestAnAtInTheBaseURLsPathIsSentAndNotPrinted(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, r.URL.Path)
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(origin.Close)

	// The stub's host and port stand for the user name and the password's first digits.
	const rest = "/s3cret/more@pw@api.example.test"
	client, err := New(WithBaseURL(origin.URL+rest), WithRetries(0))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, _ = client.Lookup(t.Context(), "1.1.1.1")
	_, _ = client.Oauth.Metadata(t.Context())
	want := []string{rest + "/1.1.1.1", rest + "/.well-known/oauth-authorization-server"}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(asked, want) {
		t.Errorf("asked for %q, want %q", asked, want)
	}
	link, err := client.Oauth.AuthorizationURL("id", "https://app.example/cb", "challenge", AuthorizationURLOptions{})
	if err != nil || !strings.HasPrefix(link, origin.URL+rest+"/oauth/authorize?") {
		t.Errorf("AuthorizationURL = %q, %v, want it under the base URL as given", link, err)
	}
	printed := fmt.Sprintf("%v %+v %#v %v %+v %#v %v %+v %#v", client, client, client, client.Oauth, client.Oauth,
		client.Oauth, *client.Oauth, *client.Oauth, *client.Oauth)
	assertNoLogin(t, "a printed client", printed)

	// Nothing listens: the transport's own error names the request.
	closed, err := New(WithBaseURL("http://127.0.0.1:1"+rest), WithRetries(0))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	calls := map[string]func(context.Context) error{
		"Lookup":       func(ctx context.Context) error { _, err := closed.Lookup(ctx, "1.1.1.1"); return err },
		"MyIP":         func(ctx context.Context) error { _, err := closed.MyIP(ctx); return err },
		"LookupASN":    func(ctx context.Context) error { _, err := closed.LookupASN(ctx, 13335); return err },
		"LookupDomain": func(ctx context.Context) error { _, err := closed.LookupDomain(ctx, "a.test"); return err },
		"LookupBatch": func(ctx context.Context) error {
			answers, err := closed.LookupBatch(ctx, []string{"1.1.1.1"})
			return errors.Join(err, answers["1.1.1.1"].Err)
		},
		"MyEntitlement": func(ctx context.Context) error { _, err := closed.MyEntitlement(ctx); return err },
		"List":          func(ctx context.Context) error { _, err := closed.Database.List(ctx); return err },
		"Metadata":      func(ctx context.Context) error { _, err := closed.Oauth.Metadata(ctx); return err },
		"Revoke":        func(ctx context.Context) error { return closed.Oauth.Revoke(ctx, "id", "token") },
		"DownloadFile": func(ctx context.Context) error {
			_, err := closed.Database.DownloadFile(ctx, "bogon_ip_v1", FormatCSVGZ, t.TempDir()+"/x")
			return err
		},
	}
	for name, call := range calls {
		err := call(t.Context())
		if err == nil {
			t.Fatalf("%s: answered", name)
		}
		assertNoLogin(t, name, chain(err))
	}
	// What follows the @ still says which request failed.
	_, err = closed.Lookup(t.Context(), "1.1.1.1")
	if err == nil || !strings.Contains(err.Error(), "@api.example.test/1.1.1.1") {
		t.Errorf("Lookup = %v, want it to name the request after the @", err)
	}
}

// Everything an error says, its causes' included.
func chain(err error) string {
	var said strings.Builder
	var walk func(error)
	walk = func(err error) {
		if err == nil {
			return
		}
		fmt.Fprintf(&said, "%v|%+v|%#v|", err, err, err)
		var named *url.Error
		if errors.As(err, &named) {
			said.WriteString(named.URL + "|")
		}
		switch wrapped := err.(type) {
		case interface{ Unwrap() error }:
			walk(wrapped.Unwrap())
		case interface{ Unwrap() []error }:
			for _, inner := range wrapped.Unwrap() {
				walk(inner)
			}
		}
	}
	walk(err)
	return said.String()
}

func assertNoLogin(t *testing.T, where, said string) {
	t.Helper()
	for _, secret := range []string{"alice", "s3cret"} {
		if strings.Contains(said, secret) {
			t.Errorf("%s holds the login: %s", where, said)
			return
		}
	}
}

// A redirect carries the login to its own origin alone, as a login left in the
// URL would: net/http copies its header to another port on the same host.
func TestALoginIsNotSentToAnotherOriginByARedirect(t *testing.T) {
	var mu sync.Mutex
	got := map[string]string{}
	note := func(r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		got[r.URL.Path] = r.Header.Get("Authorization")
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		note(r)
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(other.Close)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		note(r)
		switch r.URL.Path {
		case "/1.1.1.1":
			http.Redirect(w, r, other.URL+"/elsewhere", http.StatusFound)
		case "/8.8.8.8":
			http.Redirect(w, r, "/here", http.StatusFound)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	t.Cleanup(origin.Close)
	client, err := New(WithBaseURL("http://alice:s3cretpw@" + strings.TrimPrefix(origin.URL, "http://")))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, _ = client.Lookup(t.Context(), "1.1.1.1")
	_, _ = client.Lookup(t.Context(), "8.8.8.8")
	mu.Lock()
	defer mu.Unlock()
	if sent, asked := got["/elsewhere"]; !asked || sent != "" {
		t.Errorf("another origin was asked %v and sent %q, want no login", asked, sent)
	}
	if got["/here"] == "" {
		t.Error("a redirect on the same origin carried no login")
	}
}
