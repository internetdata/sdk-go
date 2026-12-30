package api

// Written by hand, beside the generated file: the account answers that hold a
// secret print it hidden, so that logging one does not give it away. Their
// members still read as served.

import "fmt"

const hidden = "[redacted]"

// Format prints the answer with the key hidden.
func (k AccountCreatedApikey) Format(state fmt.State, verb rune) {
	// The same fields without this method, or printing them would come back here.
	type createdKey AccountCreatedApikey
	shown := createdKey(k)
	if shown.Key != "" {
		shown.Key = hidden
	}
	_, _ = fmt.Fprintf(state, fmt.FormatString(state, verb), shown)
}

// Format prints the answer with the values under Setup hidden, their names
// kept. SigningSecret is a pointer, which prints as its address.
func (r DeliveryDestinationResult) Format(state fmt.State, verb rune) {
	type destinationResult DeliveryDestinationResult
	shown := destinationResult(r)
	if shown.Setup != nil {
		setup := make(map[string]interface{}, len(shown.Setup))
		for name := range shown.Setup {
			setup[name] = hidden
		}
		shown.Setup = setup
	}
	_, _ = fmt.Fprintf(state, fmt.FormatString(state, verb), shown)
}
