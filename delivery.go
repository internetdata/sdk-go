package internetdata

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/internetdata/sdk-go/v3/internal/api"
)

// Test can take 90 seconds, so it is bounded by at least this.
const deliveryTestTimeout = 120 * time.Second

// DeliveryAPI is database delivery, reached through Client.Delivery: a webhook
// told about each new build, or storage of yours that each new build is written
// to. Its calls need a key with the delivery.manage scope, which the console
// grants as Manage database delivery.
//
// Only the calls that read are retried. Every other is sent once, whatever
// fails: a repeated create, test, full send, rotation or resend is a second
// one. A call refused as too soon is a KindRateLimited *Error whose RetryAfter
// says how long to wait, and no call waits that out by itself.
type DeliveryAPI struct {
	api     *api.ClientWithResponses
	retries int
	// The HTTP client's own Timeout, which Test stretches.
	timeout time.Duration
}

// List is every destination, with the limit for each kind.
func (d *DeliveryAPI) List(ctx context.Context) (*DeliveryDestinationList, error) {
	return withRetry(ctx, d.retries, func() (*DeliveryDestinationList, error) {
		return decodeAccount[DeliveryDestinationList](d.api.DeliveryListDestinations(ctx))
	})
}

// Get is one destination and the setup your side needs for it.
func (d *DeliveryAPI) Get(ctx context.Context, id string) (*DeliveryDestinationResult, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	return withRetry(ctx, d.retries, func() (*DeliveryDestinationResult, error) {
		return decodeAccount[DeliveryDestinationResult](d.api.DeliveryGetDestination(ctx, id))
	})
}

// Create makes a destination, which is a draft and receives nothing until Test
// has passed and Activate is called. The answer's Setup is what to configure on
// your side, and SigningSecret a new webhook's secret.
func (d *DeliveryAPI) Create(
	ctx context.Context, request DeliveryCreateRequest,
) (*DeliveryDestinationResult, error) {
	body, err := requestBody(request)
	if err != nil {
		return nil, err
	}
	return decodeAccount[DeliveryDestinationResult](
		d.api.DeliveryCreateDestinationWithBody(ctx, jsonContentType, body))
}

// Update changes the members the request carries. Config replaces the whole of
// the old one, and a new location or credential returns the destination to a
// draft.
func (d *DeliveryAPI) Update(
	ctx context.Context, id string, request DeliveryUpdateRequest,
) (*DeliveryDestinationResult, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	body, err := requestBody(request)
	if err != nil {
		return nil, err
	}
	return decodeAccount[DeliveryDestinationResult](
		d.api.DeliveryUpdateDestinationWithBody(ctx, id, jsonContentType, body))
}

// Delete removes a destination. Files already delivered are not touched.
func (d *DeliveryAPI) Delete(ctx context.Context, id string) error {
	if err := checkID(id); err != nil {
		return err
	}
	_, err := decodeAccount[api.AccountRc](d.api.DeliveryDeleteDestination(ctx, id))
	return err
}

// Test checks a destination end to end: storage has a small file written and
// deleted, a webhook receives a database.test event. A check that did not pass
// is an answer with OK false, not an error. It can take 90 seconds, so it is
// bounded by the client's timeout or 120 seconds, whichever is longer.
func (d *DeliveryAPI) Test(ctx context.Context, id string) (*DeliveryTestResult, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	// Zero or less is no bound, and stays none.
	if d.timeout > 0 {
		ctx = context.WithValue(ctx, timeoutKey{}, max(d.timeout, deliveryTestTimeout))
	}
	return decodeAccount[DeliveryTestResult](d.api.DeliveryTestDestination(ctx, id))
}

// Activate starts delivery to a draft that has databases selected and has
// passed Test.
func (d *DeliveryAPI) Activate(ctx context.Context, id string) (*DeliveryDestinationResult, error) {
	return d.change(id, func() (*http.Response, error) { return d.api.DeliveryActivateDestination(ctx, id) })
}

// Pause stops an active destination.
func (d *DeliveryAPI) Pause(ctx context.Context, id string) (*DeliveryDestinationResult, error) {
	return d.change(id, func() (*http.Response, error) { return d.api.DeliveryPauseDestination(ctx, id) })
}

// Resume restarts a paused destination and delivers what changed meanwhile.
func (d *DeliveryAPI) Resume(ctx context.Context, id string) (*DeliveryDestinationResult, error) {
	return d.change(id, func() (*http.Response, error) { return d.api.DeliveryResumeDestination(ctx, id) })
}

func (d *DeliveryAPI) change(
	id string, send func() (*http.Response, error),
) (*DeliveryDestinationResult, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	return decodeAccount[DeliveryDestinationResult](send())
}

// DeliverNow sends the files that changed right away, or every file with Full,
// which the API takes at most once an hour for a destination.
func (d *DeliveryAPI) DeliverNow(
	ctx context.Context, id string, options DeliverNowOptions,
) (*DeliveryNowResult, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	body, err := requestBody(options)
	if err != nil {
		return nil, err
	}
	return decodeAccount[DeliveryNowResult](d.api.DeliveryDeliverNowWithBody(ctx, id, jsonContentType, body))
}

// History is the last 90 days of deliveries and failures, newest first, a page
// at a time: one destination's, or every destination's with no DestinationID.
func (d *DeliveryAPI) History(ctx context.Context, query DeliveryHistoryQuery) (*DeliveryHistory, error) {
	var page, size *int
	if query.Page != 0 {
		page = &query.Page
	}
	if query.PageSize != 0 {
		size = &query.PageSize
	}
	send := func() (*http.Response, error) {
		return d.api.DeliveryHistory(ctx, &api.DeliveryHistoryParams{Page: page, PageSize: size})
	}
	if id := query.DestinationID; id != "" {
		if err := checkID(id); err != nil {
			return nil, err
		}
		send = func() (*http.Response, error) {
			params := &api.DeliveryDestinationHistoryParams{Page: page, PageSize: size}
			return d.api.DeliveryDestinationHistory(ctx, id, params)
		}
	}
	return withRetry(ctx, d.retries, func() (*DeliveryHistory, error) {
		return decodeAccount[DeliveryHistory](send())
	})
}

// WebhookAttempts is the events sent to a webhook with the response each got,
// newest first. Pass the answer's Next as Iterator for older ones.
func (d *DeliveryAPI) WebhookAttempts(
	ctx context.Context, id string, query WebhookAttemptsQuery,
) (*DeliveryWebhookAttempts, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	params := &api.DeliveryWebhookAttemptsParams{}
	if query.Limit != 0 {
		params.Limit = &query.Limit
	}
	if query.Iterator != "" {
		params.Iterator = &query.Iterator
	}
	return withRetry(ctx, d.retries, func() (*DeliveryWebhookAttempts, error) {
		return decodeAccount[DeliveryWebhookAttempts](d.api.DeliveryWebhookAttempts(ctx, id, params))
	})
}

// ResendWebhook sends a webhook event again, named by its MsgID.
func (d *DeliveryAPI) ResendWebhook(ctx context.Context, id, msgID string) error {
	if err := checkID(id); err != nil {
		return err
	}
	if err := checkID(msgID); err != nil {
		return err
	}
	_, err := decodeAccount[api.AccountRc](d.api.DeliveryResendWebhook(ctx, id, msgID))
	return err
}

// Secret is a webhook's signing secret, which your endpoint verifies each event
// with.
func (d *DeliveryAPI) Secret(ctx context.Context, id string) (string, error) {
	if err := checkID(id); err != nil {
		return "", err
	}
	answer, err := withRetry(ctx, d.retries, func() (*api.DeliverySecret, error) {
		return decodeAccount[api.DeliverySecret](d.api.DeliveryRevealSecret(ctx, id))
	})
	if err != nil {
		return "", err
	}
	return answer.Secret, nil
}

// RotateSecret replaces a webhook's signing secret and answers the new one.
// Events verify against the old one for another 24 hours. An empty answer with
// no error means the secret was rotated and could not be read back: call
// Secret for it.
func (d *DeliveryAPI) RotateSecret(ctx context.Context, id string) (string, error) {
	if err := checkID(id); err != nil {
		return "", err
	}
	answer, err := decodeAccount[api.DeliveryRotatedSecret](d.api.DeliveryRotateSecret(ctx, id))
	if err != nil || answer.SigningSecret == nil {
		return "", err
	}
	return *answer.SigningSecret, nil
}

// DeliveryCreateRequest is the destination Create makes. Only Kind and Name are
// required, and a member left at its zero value is not sent. Printing one hides
// Secret and SASURL, but fmt cannot do so through an unexported field, so a
// struct holding it in one still prints them.
type DeliveryCreateRequest struct {
	// Kind is webhook, s3, s3_compatible, gcs, azure_blob, sftp or ftps.
	Kind string `json:"kind"`
	// Name is a label of your own.
	Name string `json:"name"`
	// Config is the location, its members by Kind: url for a webhook; bucket,
	// region, roleArn and prefix for s3; and so on, as the API's documentation
	// lists them.
	Config map[string]any `json:"config,omitzero"`
	// Secret is the credential: accessKeyId and secretAccessKey for
	// s3_compatible, or password for ftps and sftp.
	Secret map[string]string `json:"secret,omitzero"`
	// SASURL is the container SAS URL for azure_blob.
	SASURL string `json:"sas_url,omitzero"`
	// Mode is mirror, which overwrites each file, or archive, which keeps each
	// build in a dated folder.
	Mode string `json:"mode,omitzero"`
	// RetentionDays is how long archive keeps a build: Set a number of days, or
	// Null to keep every build.
	RetentionDays Nullable[int] `json:"retention_days,omitzero"`
	// Files is the databases to deliver, replacing the present selection.
	Files []DeliveryFileChoice `json:"files,omitzero"`
}

// Format prints the request with its credential hidden.
func (r DeliveryCreateRequest) Format(state fmt.State, verb rune) {
	// The same fields without this method, or printing them would come back here.
	type request DeliveryCreateRequest
	shown := request(r)
	shown.Secret, shown.SASURL = hiddenCredential(shown.Secret, shown.SASURL)
	_, _ = fmt.Fprintf(state, fmt.FormatString(state, verb), shown)
}

// DeliveryUpdateRequest is what Update changes. A member left at its zero value
// keeps its present value. Printing one hides Secret and SASURL, as
// DeliveryCreateRequest does and within the same limit.
type DeliveryUpdateRequest struct {
	Name string `json:"name,omitzero"`
	// Config replaces the whole of the old location.
	Config map[string]any    `json:"config,omitzero"`
	Secret map[string]string `json:"secret,omitzero"`
	SASURL string            `json:"sas_url,omitzero"`
	Mode   string            `json:"mode,omitzero"`
	// RetentionDays is Set to a number of days, or Null to keep every build.
	RetentionDays Nullable[int] `json:"retention_days,omitzero"`
	// Files replaces the present selection; an empty slice that is not nil
	// selects none.
	Files []DeliveryFileChoice `json:"files,omitzero"`
	// ResetHostKey forgets the pinned host key of an sftp server whose key you
	// replaced.
	ResetHostKey bool `json:"reset_host_key,omitzero"`
}

// Format prints the request with its credential hidden.
func (r DeliveryUpdateRequest) Format(state fmt.State, verb rune) {
	type request DeliveryUpdateRequest
	shown := request(r)
	shown.Secret, shown.SASURL = hiddenCredential(shown.Secret, shown.SASURL)
	_, _ = fmt.Fprintf(state, fmt.FormatString(state, verb), shown)
}

const hidden = "[redacted]"

// A copy to print, its member names kept and every value hidden.
func hiddenCredential(secret map[string]string, sasURL string) (map[string]string, string) {
	if sasURL != "" {
		sasURL = hidden
	}
	if secret == nil {
		return nil, sasURL
	}
	shown := make(map[string]string, len(secret))
	for name := range secret {
		shown[name] = hidden
	}
	return shown, sasURL
}

// DeliverNowOptions is what DeliverNow sends: Full delivers every file again,
// the unchanged ones too.
type DeliverNowOptions struct {
	Full bool `json:"full,omitzero"`
}

// DeliveryHistoryQuery picks a page of History. A member left at its zero value
// is not sent.
type DeliveryHistoryQuery struct {
	DestinationID string
	Page          int
	PageSize      int
}

// WebhookAttemptsQuery picks a page of WebhookAttempts. A member left at its
// zero value is not sent.
type WebhookAttemptsQuery struct {
	Limit    int
	Iterator string
}

// The delivery shapes. A Kind, State or Outcome this release was not built with
// is handed back as served.
type (
	DeliveryDestinationList = api.DeliveryDestinationList
	// DeliveryDestinationResult is one destination, what to configure outside
	// InternetData, and a new webhook's signing secret. Printing one hides the
	// values under Setup.
	DeliveryDestinationResult = api.DeliveryDestinationResult
	DeliveryDestination       = api.DeliveryDestination
	DeliveryLimit             = api.DeliveryLimit
	DeliveryFile              = api.DeliveryFile
	// DeliveryFileChoice is a database, by the ID the download calls take, in
	// one of its formats.
	DeliveryFileChoice      = api.DeliveryFileChoice
	DeliverySetUpBy         = api.DeliverySetUpBy
	DeliveryTestResult      = api.DeliveryTestResult
	DeliveryTestStep        = api.DeliveryTestStep
	DeliveryNowResult       = api.DeliveryNowResult
	DeliveryHistory         = api.DeliveryHistory
	DeliveryAttempt         = api.DeliveryAttempt
	DeliveryWebhookAttempts = api.DeliveryWebhookAttempts
	DeliveryWebhookAttempt  = api.DeliveryWebhookAttempt
)
