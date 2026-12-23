package internetdata

import "testing"

// A peer on a local interface arrives with its zone, and is a bogon all the
// same: answered with no request, under the text as passed.
func TestAZonedBogonSendsNoRequestAndKeepsItsText(t *testing.T) {
	ips := []string{"fe80::1%eth0", "FE80::1%12", "::1%lo", "::ffff:10.0.0.1%eth0"}
	stub := newStub(nil)
	client := newTestClient(t, stub)

	for _, ip := range ips {
		result, err := client.Lookup(t.Context(), ip)
		if err != nil {
			t.Errorf("Lookup(%q): %v", ip, err)
		} else if !result.IsBogon || result.IP != ip {
			t.Errorf("Lookup(%q) answered %q, bogon %v; want a bogon under the text passed", ip, result.IP, result.IsBogon)
		}
	}
	results, err := client.LookupBatch(t.Context(), ips)
	if err != nil {
		t.Fatalf("LookupBatch: %v", err)
	}
	for _, ip := range ips {
		got := results[ip]
		if got.Err != nil || got.Result == nil {
			t.Errorf("batch entry %q = %+v, want a bogon answer", ip, got)
		} else if !got.Result.IsBogon || got.Result.IP != ip {
			t.Errorf("batch entry %q answered %q, bogon %v; want a bogon under the text passed",
				ip, got.Result.IP, got.Result.IsBogon)
		}
	}
	if stub.count() != 0 {
		t.Errorf("sent %d request(s), want none: %v", stub.count(), stub.calls)
	}
}
