package middleware

import (
	"fmt"
	"net/url"
	"strings"
)

const hidden = "[redacted]"

// Format prints the options with APIKey, and a user and password in BaseURL,
// hidden, so that logging them gives neither away. A type that embeds Options
// prints as the Options it embeds, its own fields left out, unless it has a
// Format of its own. fmt cannot call a method through an unexported field, so a
// struct holding Options in one still prints them whole.
func (o Options[Req]) Format(state fmt.State, verb rune) {
	// The same fields without this method, or printing them would come back here.
	type options Options[Req]
	shown := options(o)
	if shown.APIKey != "" {
		shown.APIKey = hidden
	}
	shown.BaseURL = withoutLogin(shown.BaseURL)
	_, _ = fmt.Fprintf(state, fmt.FormatString(state, verb), shown)
}

// withoutLogin is a base URL that can be printed. One the client would refuse
// may hold a password with no @ in sight, its host left off, and one with an @
// or %40 that is not part of a user and password may still hold one, so none of
// either is printed. A password of digits with the host left off reads as a
// port, and prints.
func withoutLogin(baseURL string) string {
	if baseURL == "" {
		return ""
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return hidden
	}
	if !holdsAt(baseURL) {
		return baseURL
	}
	if parsed.User == nil {
		return hidden
	}
	parsed.User = nil
	// A password with a bare @ and then a /, ? or # leaves the rest of itself
	// after the host.
	if shown := parsed.String(); !holdsAt(shown) {
		return shown
	}
	return hidden
}

func holdsAt(text string) bool {
	return strings.Contains(text, "@") || strings.Contains(text, "%40")
}
