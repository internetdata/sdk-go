package internetdata

import (
	"context"
	"time"

	"github.com/internetdata/sdk-go/v3/internal/api"
)

// APIKeysAPI makes narrower API keys and replaces or ends the key in use,
// reached through Client.APIKeys. Its calls need a key with the apikeys.create
// scope, which the console grants as Make narrower keys.
//
// Each call is sent once, whatever fails: a repeated create or rotation is a
// second one, and after a rotation the asking key no longer works.
type APIKeysAPI struct {
	api *api.ClientWithResponses
}

// Create makes a key narrower than this client's: its scopes are among this
// key's, its allowed addresses within this key's, and it expires no later.
// apikeys.create, usage.read, alerts.manage and delivery.manage cannot be
// passed on. The answer's Key is the secret, and a new key is accepted within
// about 30 seconds.
func (a *APIKeysAPI) Create(ctx context.Context, request APIKeyCreateRequest) (*CreatedAPIKey, error) {
	body, err := requestBody(request)
	if err != nil {
		return nil, err
	}
	return decodeAccount[CreatedAPIKey](a.api.AccountCreateApikeyWithBody(ctx, jsonContentType, body))
}

// RotateSelf replaces the secret of this client's key and answers the new one.
// The old one stops working at once, this client's included: build another with
// the answer's Key.
func (a *APIKeysAPI) RotateSelf(ctx context.Context) (*CreatedAPIKey, error) {
	return decodeAccount[CreatedAPIKey](a.api.AccountRotateSelf(ctx))
}

// RevokeSelf ends this client's key. Keys it created are not revoked.
func (a *APIKeysAPI) RevokeSelf(ctx context.Context) error {
	_, err := decodeAccount[api.AccountRc](a.api.AccountRevokeSelf(ctx))
	return err
}

// APIKeyCreateRequest is the key APIKeys.Create makes. A member left at its
// zero value is not sent.
type APIKeyCreateRequest struct {
	// Name is a label shown wherever the key is listed.
	Name string `json:"name"`
	// AllowedScopes is what the new key may do, ip.lookup and db.download among
	// them. A request made with an API key must name it.
	AllowedScopes []string `json:"allowed_scopes,omitzero"`
	// AllowedCIDRs is the IP addresses and CIDR ranges the key accepts requests
	// from. Left out, it is this key's list.
	AllowedCIDRs []string `json:"allowed_cidrs,omitzero"`
	// Expires is when the key stops working: Set a time, or Null for never.
	// Left out, it is this key's expiry, if it has one.
	Expires Nullable[time.Time] `json:"expires,omitzero"`
}

// CreatedAPIKey is a key just made or rotated. Key is its secret, which no list
// ever shows, and printing the value hides it, though not from an unexported
// field, which fmt cannot call through.
type CreatedAPIKey = api.AccountCreatedApikey
