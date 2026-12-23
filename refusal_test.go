package internetdata

import "testing"

// The refusal names the calls for an AS and a domain, in the words every
// InternetData library uses, and escapes whatever was passed.
func TestTheRefusalOfANonAddressNamesTheOtherCalls(t *testing.T) {
	for in, quoted := range map[string]string{"example.com": "example.com", "a\x1b\nb": `a\x1b\nb`} {
		stub := newStub(nil)
		_, err := newTestClient(t, stub).Lookup(t.Context(), in)
		want := "'" + quoted + "' is not an IP address: look up an AS with LookupASN, and a domain with LookupDomain"
		apiErr, ok := err.(*Error)
		if !ok || apiErr.Kind != KindBadRequest || apiErr.Message != want {
			t.Errorf("Lookup(%q) = %v, want a bad_request saying %q", in, err, want)
		}
		if stub.count() != 0 {
			t.Errorf("Lookup(%q) sent %d request(s), want none", in, stub.count())
		}
	}
}
