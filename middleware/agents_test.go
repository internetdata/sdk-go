package middleware

import (
	"fmt"
	"strings"
	"testing"
)

const crawler = "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"

// A visitor can write any text into a header a selector reads, so only a public
// address is remembered, under the one text it is sent as.
func TestOnlyAPublicAddressIsRemembered(t *testing.T) {
	ledger := newAgentLedger()
	long := strings.Repeat("z", 8192)
	for n := range 1000 {
		// Two ways a header carries 8 KB: a zone after an address, and no address.
		for _, ip := range []string{
			fmt.Sprintf("2606:4700:4700::1111%%%d%s", n, long),
			fmt.Sprintf("9.9.9.9 %d%s", n, long),
		} {
			if claim := ledger.claim(ip, crawler); claim.sent != "" {
				t.Fatalf("an agent is sent for %.40q", ip)
			}
		}
	}
	for _, ip := range []string{
		"10.0.0.1", "127.0.0.1", "::1", "fd00::7", "fe80::1%eth0", "::ffff:10.0.0.1%eth0",
		"2606:4700:4700::1111%eth0", "10.0.0.1%eth0", "example.com", "9.9.9.9:443", "",
	} {
		ledger.claim(ip, crawler)
	}
	if got := ledger.seen.Len(); got != 0 {
		t.Errorf("%d records are kept for addresses that are not public, want none", got)
	}
	for _, ip := range []string{
		"2606:4700:4700::1111", "2606:4700:4700:0:0:0:0:1111", "8.8.8.8", "::ffff:8.8.8.8", "::ffff:8.8.8.8%eth0",
	} {
		if claim := ledger.claim(ip, crawler); claim.sent != crawler {
			t.Errorf("no agent is sent for %s", ip)
		}
	}
	want := []string{"2606:4700:4700::1111", "8.8.8.8"}
	if got := ledger.seen.Keys(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("remembered %q, want %q", got, want)
	}
}
