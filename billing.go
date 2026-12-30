package internetdata

import (
	"context"

	"github.com/internetdata/sdk-go/v3/internal/api"
)

// BillingAPI is the plans on sale, reached through Client.Billing.
type BillingAPI struct {
	api     *api.ClientWithResponses
	retries int
}

// Plans is the plans on sale with their prices, the plan the organization is
// on, and a link for each price, where a person signs in to the console to
// review and pay. No call makes a payment. Any active key may ask.
func (b *BillingAPI) Plans(ctx context.Context) (*BillingPlans, error) {
	return withRetry(ctx, b.retries, func() (*BillingPlans, error) {
		return decodeAccount[BillingPlans](b.api.BillingPlans(ctx))
	})
}

// The billing shapes. A BlockedBy or an Interval this release was not built
// with is handed back as served.
type (
	BillingPlans         = api.BillingPlans
	BillingPlan          = api.BillingPlan
	BillingPrice         = api.BillingPrice
	BillingOrgPlan       = api.BillingOrgPlan
	BillingScheduledPlan = api.BillingScheduledPlan
)
