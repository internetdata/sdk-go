package middleware_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/internetdata/sdk-go/v3/middleware"
)

// Options are what an app logs at startup, and they hold the key.
func TestPrintedOptionsHoldNoKeyAndNoLogin(t *testing.T) {
	// As an adapter's Options does.
	type embedding struct{ middleware.Options[string] }
	type holding struct{ Middleware middleware.Options[string] }

	for _, base := range []string{
		"", "https://alice:s3cretpw@api.example.test", "https://s3crettoken@api.example.test",
		"https://alice:12/s3cretpw@api.example.test", "//alice:s3cretpw@api.example.test",
		"https://alice:s3cretpw@bad host",
		"https://alice:p@s3cret/pw@api.example.test", "https://alice:p@s3cret?pw@api.example.test",
		"https://alice:p@s3cret#pw@api.example.test",
		// A password with no @ in sight: the host left off, or the @ encoded.
		"https://alice:s3cretpw", "https://alice:s3cretpw%40api.example.test",
		"https://alice:12/s3cretpw%40api.example.test", "https://s3crettoken/x%40api.example.test",
	} {
		options := middleware.Options[string]{APIKey: "s3cretkey", BaseURL: base, Timeout: 3 * time.Second}
		var logged bytes.Buffer
		slog.New(slog.NewTextHandler(&logged, nil)).Info("starting", "options", options)
		slog.New(slog.NewJSONHandler(&logged, nil)).Info("starting", "options", options)
		said := []string{logged.String(), fmt.Sprint(options)}
		for _, value := range []any{options, &options, embedding{options}, holding{options}} {
			for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
				said = append(said, fmt.Sprintf(verb, value))
			}
		}
		for _, text := range said {
			if strings.Contains(text, "s3cret") {
				t.Errorf("base %q: printed %s", base, text)
			}
		}
	}
}

// The rest of the options still print.
func TestPrintedOptionsStillSayWhatTheyHold(t *testing.T) {
	options := middleware.Options[string]{
		APIKey: "s3cretkey", BaseURL: "https://alice:s3cretpw@api.example.test/v", Timeout: 3 * time.Second,
		FailClosed: true,
	}
	said := fmt.Sprintf("%+v", options)
	for _, want := range []string{"APIKey:[redacted]", "BaseURL:https://api.example.test/v", "Timeout:3s",
		"FailClosed:true"} {
		if !strings.Contains(said, want) {
			t.Errorf("printed %s, want it to say %s", said, want)
		}
	}
	// No key reads as none.
	if said := fmt.Sprintf("%+v", middleware.Options[string]{}); !strings.Contains(said, "APIKey: ") {
		t.Errorf("printed %s, want an empty APIKey", said)
	}
}
