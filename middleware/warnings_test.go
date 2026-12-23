package middleware

import (
	"fmt"
	"io"
	"log/slog"
	"testing"
)

// The record of warnings holds the kind, so an address a request adds nothing.
func TestTheWarningRecordHoldsOneEntryHoweverManyPrivateAddresses(t *testing.T) {
	core, err := New(Options[string]{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))},
		func(address string) string { return address })
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for n := range 20_000 {
		ip := fmt.Sprintf("10.%d.%d.%d", n>>16, n>>8&0xff, n&0xff)
		if _, err := core.Evaluate(t.Context(), ip); err != nil {
			t.Fatalf("%s: %v", ip, err)
		}
	}
	if got := len(core.warned.seen); got != 1 {
		t.Errorf("the record holds %d entries after 20000 private addresses, want 1", got)
	}
}
