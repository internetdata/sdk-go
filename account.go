package internetdata

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// Nullable is a request member the API reads three ways: left out, which the
// zero value is, sent with a value (Set), or sent as null (Null).
type Nullable[T any] struct {
	value T
	state nullableState
}

// Set is a Nullable sent with value.
func Set[T any](value T) Nullable[T] {
	return Nullable[T]{value: value, state: nullableSet}
}

// Null is a Nullable sent as null.
func Null[T any]() Nullable[T] {
	return Nullable[T]{state: nullableNull}
}

// IsZero reports whether the member is left out, which is how encoding/json
// reads it under omitzero.
func (n Nullable[T]) IsZero() bool {
	return n.state == nullableLeftOut
}

// MarshalJSON writes the value, or null where there is none.
func (n Nullable[T]) MarshalJSON() ([]byte, error) {
	if n.state != nullableSet {
		return []byte("null"), nil
	}
	return json.Marshal(n.value)
}

type nullableState uint8

const (
	nullableLeftOut nullableState = iota
	nullableSet
	nullableNull
)

const jsonContentType = "application/json"

// The body of an account call. What the encoder says of a request it cannot
// write is not repeated, since a request may hold a secret.
func requestBody(request any) (io.Reader, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return nil, &Error{Kind: KindBadRequest, Message: "the request could not be written as JSON"}
	}
	return bytes.NewReader(body), nil
}

// An ID goes into the path escaped, which leaves a dot segment as it is, and a
// server may read an escaped / as a separator, so neither is sent.
func checkID(id string) error {
	if id == "" || id == "." || id == ".." || strings.Contains(id, "/") {
		return &Error{Kind: KindBadRequest, Message: `an ID must not be empty, "." or "..", or hold a /`}
	}
	return nil
}

// Reads an account call's answer. A refusal keeps the details its body gives,
// and a 2xx must hold every member the spec requires, a nullable one too.
func decodeAccount[T any](res *http.Response, err error) (*T, error) {
	if err != nil {
		return nil, errorFromTransport(err)
	}
	body, err := readBody(res)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, accountError(res.StatusCode, res.Header, body)
	}
	answer, ok := decodeStrict[T](body, true)
	if !ok {
		return nil, unreadable(res.StatusCode, "the response was not the answer this call returns")
	}
	return answer, nil
}

// An account call's refusal. A detail of the wrong type is left out.
func accountError(status int, header http.Header, body []byte) *Error {
	failure := errorFromResponse(status, header, body)
	var detail map[string]json.RawMessage
	if json.Unmarshal(body, &detail) != nil {
		return failure
	}
	var fields []any
	if json.Unmarshal(detail["errors"], &fields) == nil {
		for _, field := range fields {
			text, ok := field.(string)
			if !ok {
				failure.Errors = nil
				break
			}
			failure.Errors = append(failure.Errors, text)
		}
	}
	var limit int
	if json.Unmarshal(detail["limit"], &limit) == nil {
		failure.Limit = limit
	}
	// TOO_SOON is a rate limit with or without a Retry-After, and its wait can
	// be an hour, so no call sits it out.
	var rc string
	if status == http.StatusTooManyRequests && json.Unmarshal(detail["rc"], &rc) == nil && rc == "TOO_SOON" {
		failure.Kind, failure.held = KindRateLimited, true
		if _, asked := parseRetryAfter(header.Get("Retry-After")); !asked {
			failure.RetryAfter = timeUntil(detail["retry_after"])
		}
	}
	return failure
}

// The wait until a JSON date-time, zero for a past one or anything else.
func timeUntil(raw json.RawMessage) time.Duration {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return 0
	}
	spelled, ok := rfc3339(text)
	when, err := time.Parse(time.RFC3339Nano, spelled)
	if !ok || err != nil {
		return 0
	}
	return max(0, time.Until(when))
}
