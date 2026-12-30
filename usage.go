package internetdata

import (
	"context"
	"time"

	"github.com/internetdata/sdk-go/v3/internal/api"
)

// UsageAPI is the organization's request counts and usage alerts, reached
// through Client.Usage. The reads need a key with the usage.read scope
// (ListAlerts also takes alerts.manage), and changing an alert needs
// alerts.manage.
//
// Only the reads are retried. The API takes a few distinct count queries a
// minute: past that, the call is a KindRateLimited *Error whose RetryAfter says
// how long to wait, and no call waits that out by itself.
type UsageAPI struct {
	api     *api.ClientWithResponses
	retries int
}

// Series is the number of requests in each hour or day of a period, the last 30
// days by default.
func (u *UsageAPI) Series(ctx context.Context, query UsageQuery) (*Usage, error) {
	params := &api.UsageSeriesParams{Since: given(query.Since), Until: given(query.Until)}
	if query.By != "" {
		by := api.UsageSeriesParamsBy(query.By)
		params.By = &by
	}
	return withRetry(ctx, u.retries, func() (*Usage, error) {
		return decodeAccount[Usage](u.api.UsageSeries(ctx, params))
	})
}

// Top is the most frequent values of one property of the requests, or of the
// addresses looked up.
func (u *UsageAPI) Top(ctx context.Context, query UsageTopQuery) (*UsageRanking, error) {
	params := &api.UsageTopParams{
		By: api.UsageTopParamsBy(query.By), Since: given(query.Since), Until: given(query.Until),
	}
	return withRetry(ctx, u.retries, func() (*UsageRanking, error) {
		return decodeAccount[UsageRanking](u.api.UsageTop(ctx, params))
	})
}

// ListAlerts is the organization's usage alerts, and the most it may have.
func (u *UsageAPI) ListAlerts(ctx context.Context) (*UsageAlertList, error) {
	return withRetry(ctx, u.retries, func() (*UsageAlertList, error) {
		return decodeAccount[UsageAlertList](u.api.UsageListAlerts(ctx))
	})
}

// CreateAlert makes an alert, which emails the organization's members when
// usage reaches a percentage of the quota.
func (u *UsageAPI) CreateAlert(ctx context.Context, request UsageAlertCreateRequest) (*UsageAlert, error) {
	body, err := requestBody(request)
	if err != nil {
		return nil, err
	}
	return alertOf(decodeAccount[api.UsageAlertResult](
		u.api.UsageCreateAlertWithBody(ctx, jsonContentType, body)))
}

// UpdateAlert changes the members the request carries.
func (u *UsageAPI) UpdateAlert(
	ctx context.Context, id string, request UsageAlertUpdateRequest,
) (*UsageAlert, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	body, err := requestBody(request)
	if err != nil {
		return nil, err
	}
	return alertOf(decodeAccount[api.UsageAlertResult](
		u.api.UsageUpdateAlertWithBody(ctx, id, jsonContentType, body)))
}

// DeleteAlert removes an alert.
func (u *UsageAPI) DeleteAlert(ctx context.Context, id string) error {
	if err := checkID(id); err != nil {
		return err
	}
	_, err := decodeAccount[api.AccountRc](u.api.UsageDeleteAlert(ctx, id))
	return err
}

func alertOf(answer *api.UsageAlertResult, err error) (*UsageAlert, error) {
	if err != nil {
		return nil, err
	}
	return &answer.Alert, nil
}

// A query's time, left out when it is the zero one.
func given(when time.Time) *time.Time {
	if when.IsZero() {
		return nil
	}
	return &when
}

// UsageQuery is what Series counts. A member left at its zero value is not sent.
type UsageQuery struct {
	// Since is the start of the period, inclusive, and Until its end, exclusive.
	Since, Until time.Time
	// By splits the counts by status or key.
	By string
}

// UsageTopQuery is what Top ranks. By is required: status, key, client_ip,
// user_agent, dataset, kind, country, asn or company_type. A zero time is not
// sent.
type UsageTopQuery struct {
	By           string
	Since, Until time.Time
}

// UsageAlertCreateRequest is the alert CreateAlert makes.
type UsageAlertCreateRequest struct {
	Name string `json:"name,omitzero"`
	// ThresholdPct is a percentage of the quota.
	ThresholdPct int `json:"threshold_pct"`
}

// UsageAlertUpdateRequest is what UpdateAlert changes. A nil Name keeps the
// present one and an empty one removes it: new("") is a pointer to one.
type UsageAlertUpdateRequest struct {
	Name         *string `json:"name,omitempty"`
	ThresholdPct int     `json:"threshold_pct,omitzero"`
}

// The usage shapes.
type (
	Usage           = api.Usage
	UsageSeries     = api.UsageSeries
	UsagePoint      = api.UsagePoint
	UsageRanking    = api.UsageRanking
	UsageRankingRow = api.UsageRankingRow
	UsageAlert      = api.UsageAlert
	UsageAlertList  = api.UsageAlertList
)
