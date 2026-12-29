package middleware

import (
	"strings"
	"testing"
)

func TestOnlyAPortAndBracketsAreReadOffAnAddress(t *testing.T) {
	for sent, want := range map[string]string{
		"45.83.91.1:0":                  "45.83.91.1",
		"45.83.91.1:99999":              "45.83.91.1",
		"[2001:db8::1]:8":               "2001:db8::1",
		"[2001:DB8:0:0:0:0:0:1]:443":    "2001:DB8:0:0:0:0:0:1",
		"[fe80::1%eth0]:443":            "fe80::1%eth0",
		"[::ffff:45.83.91.1]":           "45.83.91.1",
		"":                              "",
		"45.83.91.1":                    "45.83.91.1",
		"::ffff:45.83.91.1":             "::ffff:45.83.91.1",
		"2001:db8::1":                   "2001:db8::1",
		"45.83.91.1:":                   "45.83.91.1:",
		"45.83.91.1:123456":             "45.83.91.1:123456",
		"45.83.91.1:80a":                "45.83.91.1:80a",
		"45.83.91.1:-1":                 "45.83.91.1:-1",
		"45.83.91.1:８０":                 "45.83.91.1:８０",
		"45.83.91.1:80:80":              "45.83.91.1:80:80",
		"45.83.91:80":                   "45.83.91:80",
		"999.1.1.1:80":                  "999.1.1.1:80",
		"example.com:443":               "example.com:443",
		"[45.83.91.1]:80":               "[45.83.91.1]:80",
		"[example.com]:80":              "[example.com]:80",
		"[]:80":                         "[]:80",
		"[2001:db8::1]:":                "[2001:db8::1]:",
		"[2001:db8::1]80":               "[2001:db8::1]80",
		"[2001:db8::1":                  "[2001:db8::1",
		"[2001:db8::1]:443, 45.83.91.1": "[2001:db8::1]:443, 45.83.91.1",
	} {
		if got := bareAddress(sent); got != want {
			t.Errorf("bareAddress(%q) = %q, want %q", sent, got, want)
		}
	}
	long := "[fe80::1%" + strings.Repeat("z", 1<<20) + "]:443"
	if got := bareAddress(long); got != long {
		t.Errorf("a megabyte of text was read: %d bytes came back", len(got))
	}
}
