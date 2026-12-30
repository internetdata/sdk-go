package internetdata

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ErrorKind says why a request failed.
//
// KindRateLimited and KindQuotaExceeded both arrive as HTTP 429 and are NOT the
// same thing. A rate limit is the API protecting itself, carries Retry-After,
// and retrying works. A spent quota carries no such header and retrying soon
// will not help. It is the organization's quota or a paid plan's overage cap,
// until it resets or the organization turns on overage or raises the cap, or,
// with no key, the address's own quota, which a free key gets past. The header
// is the only thing that distinguishes the two.
type ErrorKind string

const (
	KindBadRequest    ErrorKind = "bad_request"
	KindUnauthorized  ErrorKind = "unauthorized"
	KindForbidden     ErrorKind = "forbidden"
	KindRateLimited   ErrorKind = "rate_limited"
	KindQuotaExceeded ErrorKind = "quota_exceeded"
	KindServerError   ErrorKind = "server_error"
	KindNetwork       ErrorKind = "network"
)

// Error is what every failure from this package unwraps to. Recover it with
// errors.As and branch on Kind.
type Error struct {
	Kind ErrorKind
	// Message is the API's own explanation for a lookup and its result code for
	// a database call, or a transport failure's text. The codes are
	// deliberately not an enum on the wire, so one added later stays readable
	// to a client built today.
	Message string
	// StatusCode is the HTTP status, or 0 when no response was received.
	StatusCode int
	// RetryAfter is how long the server asked us to wait. Zero when it did not
	// ask, or asked for no time at all. On a 429 the Kind tells a spent quota,
	// which sends no Retry-After, from a rate limit.
	RetryAfter time.Duration
	// Errors is what an account call's refusal says is wrong, each a member and
	// its code, such as url:BAD_URL. Nil on a lookup or database call's error.
	Errors []string
	// Limit is the most the organization may have, on an account call refused
	// with LIMIT_REACHED, and otherwise 0.
	Limit int

	cause error
	// held is a refusal no call waits out by itself, however short its wait.
	held bool
}

func (e *Error) Error() string {
	message := e.Message
	if len(e.Errors) > 0 {
		message += " (" + strings.Join(e.Errors, ", ") + ")"
	}
	if e.StatusCode == 0 {
		return fmt.Sprintf("internetdata: %s: %s", e.Kind, message)
	}
	return fmt.Sprintf("internetdata: %s (HTTP %d): %s", e.Kind, e.StatusCode, message)
}

// Retryable reports whether retrying this exact request could succeed.
func (e *Error) Retryable() bool {
	switch e.Kind {
	case KindRateLimited, KindServerError, KindNetwork:
		return true
	}
	return false
}

func (e *Error) Unwrap() error {
	return e.cause
}

// CappedError is what a lookup returns for an answer whose cap_reached is
// true. The API answers none that way today: a key past its organization's
// quota is refused with a 429, a KindQuotaExceeded Error. Were one to, this
// error holds the answer, so a program does not run on reading answers without
// the fields it was built on.
//
// It unwraps to an Error of KindQuotaExceeded, status 200, never retried, so
// errors.As finds either; recover the answer with errors.As to a *CappedError
// of the call's own answer type: Result for Lookup, MyIP and a batch's entries,
// AsnLookupResponse for LookupASN, DomainLookupResponse for LookupDomain. No
// option turns it off.
type CappedError[T any] struct {
	// Result is the answer the API gave, the basics, as the call would have
	// returned it.
	Result *T

	err *Error
}

func (e *CappedError[T]) Error() string {
	return e.err.Error()
}

// Retryable is always false: a retry is answered the same until the
// organization's quota resets or its plan or overage cap changes.
func (e *CappedError[T]) Retryable() bool {
	return false
}

func (e *CappedError[T]) Unwrap() error {
	return e.err
}

// The message every capped answer carries, naming no figure or plan.
const cappedMessage = "this organization's quota is used up; this answer has the basics"

// capped is the error for an answer whose cap_reached is true, nil for any other.
func capped[T any](result *T, reached *bool) error {
	if !BoolValue(reached) {
		return nil
	}
	return &CappedError[T]{
		Result: result,
		err:    &Error{Kind: KindQuotaExceeded, Message: cappedMessage, StatusCode: http.StatusOK},
	}
}

// answered is a lookup's outcome as the caller gets it: the error, or the
// capped answer's error in place of the answer.
func answered(result *Result, err error) (*Result, error) {
	if err != nil {
		return nil, err
	}
	if raised := capped(result, result.CapReached); raised != nil {
		return nil, raised
	}
	return result, nil
}

func errorFromResponse(status int, header http.Header, body []byte) *Error {
	message := messageOf(body)
	if message == "" {
		message = fmt.Sprintf("request failed with status %d", status)
	}
	retryAfter, asked := parseRetryAfter(header.Get("Retry-After"))

	switch status {
	case http.StatusTooManyRequests:
		// Present means transient, absent means a quota is spent. Nothing
		// else in the response separates the two.
		if !asked {
			return &Error{Kind: KindQuotaExceeded, Message: message, StatusCode: status}
		}
		return &Error{
			Kind: KindRateLimited, Message: message, StatusCode: status, RetryAfter: retryAfter,
		}
	case http.StatusBadRequest:
		return &Error{Kind: KindBadRequest, Message: message, StatusCode: status}
	case http.StatusUnauthorized:
		return &Error{Kind: KindUnauthorized, Message: message, StatusCode: status}
	case http.StatusForbidden:
		return &Error{Kind: KindForbidden, Message: message, StatusCode: status}
	}
	// Any other 4xx is a CLIENT error, and 404 is the one this API actually
	// serves: an ID it does not publish. Falling through to the server_error
	// default would make it retryable, so a misspelled ID would be requested
	// three times before failing. Only 5xx and transport failures are worth a
	// retry.
	if status < http.StatusInternalServerError {
		return &Error{Kind: KindBadRequest, Message: message, StatusCode: status}
	}
	return &Error{Kind: KindServerError, Message: message, StatusCode: status}
}

// A 2xx the call cannot read as its answer. It is the server's fault rather than
// the caller's, so it is retried like any 5xx, and it carries the status.
func unreadable(status int, message string) *Error {
	return &Error{Kind: KindServerError, Message: message, StatusCode: status}
}

// A failure with no response of its own: a refused connection, a timeout, a
// canceled context, or a body the client could not decode. All are worth
// another attempt, and the cause is kept so errors.Is still sees it.
func errorFromTransport(err error) *Error {
	return &Error{Kind: KindNetwork, Message: err.Error(), cause: err}
}

// A per-entry failure inside a successful batch: the status the single lookup
// would have answered, and its message, with no headers at all - so a 429 here
// is a spent quota, which is the only kind the API puts in an entry.
func errorFromEntry(status int, message string) *Error {
	body, _ := json.Marshal(map[string]string{"error": message})
	return errorFromResponse(status, http.Header{}, body)
}

// The two APIs behind this host answer with different envelopes: the lookups
// use `error`, the database endpoints `rc`. Both are read here so a caller
// never has to know which one they hit. An rc is more use than the status
// alone: NOT_LICENSED and LICENSE_EXPIRED are both 403 and mean different
// things to do next.
func messageOf(body []byte) string {
	var envelope struct {
		Error string `json:"error"`
		Rc    string `json:"rc"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return ""
	}
	if envelope.Error != "" {
		return envelope.Error
	}
	return envelope.Rc
}

// The wait a Retry-After asks for, and whether it holds one at all: 0, or a
// date already past, asks for no wait and is still a throttle.
func parseRetryAfter(value string) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	// Seconds are digits alone: ParseInt would also take a sign, and read +1
	// as a second.
	if strings.Trim(value, "0123456789") == "" {
		// Saturated rather than wrapped: 2^63 - 1 seconds multiplied out
		// wrapped to -1s, and 18446744074 to 290ms. Digits past an int64 fail
		// to parse, and ask for as long.
		seconds, err := strconv.ParseInt(value, 10, 64)
		if err != nil || seconds > math.MaxInt64/int64(time.Second) {
			return math.MaxInt64, true
		}
		return time.Duration(seconds) * time.Second, true
	}
	// The header also permits an HTTP date, in GMT. http.ParseTime reads RFC
	// 850's form with any zone, so through v2.8.2 a date in PST was waited out
	// as if it were GMT.
	for _, layout := range httpDateLayouts {
		if when, err := time.Parse(layout, value); err == nil {
			return max(0, time.Until(when)), true
		}
	}
	return 0, false
}

// RFC 9110's three HTTP date forms, each in GMT: the IMF-fixdate, RFC 850's
// and asctime's, which carries no zone at all.
var httpDateLayouts = []string{http.TimeFormat, "Monday, 02-Jan-06 15:04:05 GMT", time.ANSIC}
