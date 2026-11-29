// A capped answer raises from every call that reads one, however the answer
// reached it: served, from the cache, or shared with the call that led the
// request. The corpus pins the lookups, the AS, the domain and the batch; these
// hold the calls it does not name and the paths a case does not take.

package internetdata

import (
	"errors"
	"net/http"
	"runtime"
	"sync"
	"testing"
	"time"
)

func cappedAbout(ip string) map[string]any {
	return answerAbout(ip, map[string]any{"cap_reached": true})
}

func TestMyIPRaisesACappedAnswerAndSendsItOnce(t *testing.T) {
	transport := &fixedTransport{status: 200, contentType: "application/json", body: jsonOf(t, cappedAbout("9.9.9.9"))}
	client := fixedClient(t, transport, WithRetries(3))

	result, err := client.MyIP(t.Context())
	var raised *CappedError[Result]
	if result != nil || !errors.As(err, &raised) || raised.Result.IP != "9.9.9.9" || !BoolValue(raised.Result.CapReached) {
		t.Fatalf("MyIP = %v, %v, want quota_exceeded carrying the answer", result, err)
	}
	assertRaises(t, err, corpusRaises{Kind: "quota_exceeded", Status: 200, Message: cappedMessage})
	if transport.sent() != 1 {
		t.Errorf("sent %d requests, want 1: a capped answer is never retried", transport.sent())
	}
}

// Only an answer flagged true raises: false is a full answer, and a bogon and a
// keyless answer carry no flag.
func TestOnlyAnAnswerWithCapReachedTrueRaises(t *testing.T) {
	for name, members := range map[string]map[string]any{
		"cap_reached false": {"cap_reached": false},
		"no flag":           nil,
	} {
		transport := &fixedTransport{status: 200, contentType: "application/json",
			body: jsonOf(t, answerAbout("9.9.9.9", members))}
		client := fixedClient(t, transport)
		for call, do := range answeringCalls {
			if call != "Lookup" && call != "MyIP" {
				continue
			}
			if err := do(t.Context(), client); err != nil {
				t.Errorf("%s: %s raised %v", name, call, err)
			}
		}
	}
	client := fixedClient(t, &fixedTransport{status: 200, contentType: "application/json", body: "{}"})
	if result, err := client.Lookup(t.Context(), "10.0.0.1"); err != nil || !result.IsBogon {
		t.Errorf("a bogon = %v, %v, want its local answer", result, err)
	}
}

// Callers awaiting one request each get their own error and their own copy of
// the answer, and the origin is asked once.
func TestCallersAwaitingACappedRequestAllRaiseWithTheirOwnCopy(t *testing.T) {
	stub := newStub(map[string]stubRoute{"9.9.9.9": {body: cappedAbout("9.9.9.9")}})
	stub.delay = 100 * time.Millisecond
	client := newTestClient(t, stub)

	const callers = 12
	raised := make([]*CappedError[Result], callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() {
			result, err := client.Lookup(t.Context(), "9.9.9.9")
			if result != nil {
				t.Errorf("caller %d got an answer: %+v", i, result)
			}
			if !errors.As(err, &raised[i]) {
				t.Errorf("caller %d: %v", i, err)
			}
		})
	}
	wg.Wait()
	if stub.count() != 1 {
		t.Errorf("issued %d requests, want 1", stub.count())
	}
	for i, one := range raised {
		if one == nil {
			continue
		}
		for j, other := range raised {
			if i != j && other != nil && one.Result == other.Result {
				t.Fatalf("callers %d and %d share one answer", i, j)
			}
		}
	}
}

// A lookup arriving while a batch's request is in flight awaits it, and a
// capped entry raises for that lookup too.
func TestALookupAwaitingABatchEntryThatIsCappedRaises(t *testing.T) {
	stub := newStub(map[string]stubRoute{
		"9.9.9.9": {body: cappedAbout("9.9.9.9")}, "1.1.1.1": {body: answerAbout("1.1.1.1", nil)},
	})
	stub.delay = 100 * time.Millisecond
	client := newTestClient(t, stub)

	var wg sync.WaitGroup
	wg.Go(func() {
		got, err := client.LookupBatch(t.Context(), []string{"9.9.9.9", "1.1.1.1"})
		if err != nil {
			t.Errorf("LookupBatch: %v", err)
		}
		if _, ok := cappedResultOf[Result](got["9.9.9.9"].Err); !ok || got["1.1.1.1"].Err != nil {
			t.Errorf("batch = %+v, want the capped entry raising and the other answered", got)
		}
	})
	for deadline := time.Now().Add(5 * time.Second); stub.count() == 0; runtime.Gosched() {
		if time.Now().After(deadline) {
			t.Fatal("the batch's request never reached the origin")
		}
	}
	_, err := client.Lookup(t.Context(), "9.9.9.9")
	if _, ok := cappedResultOf[Result](err); !ok {
		t.Errorf("Lookup = %v, want quota_exceeded carrying the answer", err)
	}
	wg.Wait()
	if got := stub.count(); got != 1 {
		t.Errorf("issued %d requests, want 1", got)
	}
}

// A rate limit and a keyless day spent are the API's own refusals and carry no
// answer: they stay KindRateLimited and a 429 quota_exceeded, not this error.
func TestAnAPIRefusalIsNotACappedError(t *testing.T) {
	transport := &fixedTransport{status: http.StatusTooManyRequests, contentType: "application/json",
		body: `{"error":"daily allowance used"}`}
	_, err := fixedClient(t, transport).Lookup(t.Context(), "9.9.9.9")
	var raised *CappedError[Result]
	var apiErr *Error
	if errors.As(err, &raised) || !errors.As(err, &apiErr) || apiErr.Kind != KindQuotaExceeded || apiErr.StatusCode != 429 {
		t.Errorf("Lookup = %v, want a 429 quota_exceeded that carries no answer", err)
	}
}
