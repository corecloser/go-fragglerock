// Package gandi is a slice of Gandi's domain API: a
// domain's nameserver delegation, the DNSSEC keys published for it, and
// the state of its registration.
package gandi

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"go.farcloser.world/fragglerock/internal/call"
)

// vendor is Gandi's name, as an error says it.
const vendor = "Gandi"

// scheme is the scheme of the Authorization Gandi reads a token from.
const scheme = "Bearer"

// DefaultBaseURL is the production API, domain section.
const DefaultBaseURL = "https://api.gandi.net/v5/domain/"

// KeyTypeKSK is the key type a zone-signing key published for delegation
// carries at Gandi; deSEC's managed key, flags 257, is one.
const KeyTypeKSK = "ksk"

// maxResponseBytes caps a response body; a key list is small.
const maxResponseBytes = 1 << 20

// Client talks to one Gandi account through a personal access token.
type Client struct {
	api *call.API
}

// Key is a DNSSEC key as Gandi holds it.
type Key struct {
	ID        int    `json:"id"`
	Algorithm int    `json:"algorithm"`
	Type      string `json:"type"`
	PublicKey string `json:"public_key"` //nolint:tagliatelle // the API spells it public_key
}

// KeySpec is what creating a key takes.
type KeySpec struct {
	Algorithm int    `json:"algorithm"`
	Type      string `json:"type"`
	PublicKey string `json:"public_key"` //nolint:tagliatelle // the API spells it public_key
}

// Matches reports whether the published key is the one specified.
func (k Key) Matches(s KeySpec) bool {
	return k.Algorithm == s.Algorithm && k.Type == s.Type && k.PublicKey == s.PublicKey
}

// Domain is a registration as Gandi holds it, less everything the tool does
// not read. A field Gandi's answer lacks is nil, not false or zero: the
// reader says it does not know, and does not report a lock as off or a
// domain as expired for want of a field.
type Domain struct {
	// Status is the registry's EPP statuses, clientTransferProhibited
	// among them when the transfer lock is on.
	Status []string `json:"status"`
	// CanTLDLock is whether the top-level domain offers a transfer lock.
	CanTLDLock *bool     `json:"can_tld_lock"` //nolint:tagliatelle // the API spells it can_tld_lock
	AutoRenew  AutoRenew `json:"autorenew"`
	Dates      Dates     `json:"dates"`
}

// AutoRenew is whether Gandi renews the registration by itself.
type AutoRenew struct {
	Enabled *bool `json:"enabled"`
}

// Dates is when the registration ends at the registry.
type Dates struct {
	RegistryEndsAt *time.Time `json:"registry_ends_at"` //nolint:tagliatelle // the API spells it registry_ends_at
}

// New returns a client. The base URL is https. The token goes to its host
// and to no other, a host a redirect leads to included, and never in
// cleartext. The HTTP client is left as it is.
func New(httpClient *http.Client, baseURL, token string) (*Client, error) {
	api, err := call.New(vendor, httpClient, baseURL, scheme, token, maxResponseBytes)
	if err != nil {
		return nil, err
	}

	return &Client{api: api}, nil
}

// Nameservers returns the domain's delegation.
func (c *Client) Nameservers(ctx context.Context, domain string) ([]string, error) {
	var ns []string
	if err := c.api.Do(ctx, http.MethodGet, "domains/"+domain+"/nameservers", nil, &ns); err != nil {
		return nil, err
	}

	return ns, nil
}

// Domain returns the domain's registration.
func (c *Client) Domain(ctx context.Context, domain string) (*Domain, error) {
	var details Domain
	if err := c.api.Do(ctx, http.MethodGet, "domains/"+domain, nil, &details); err != nil {
		return nil, err
	}

	return &details, nil
}

// SetNameservers replaces the domain's delegation.
func (c *Client) SetNameservers(ctx context.Context, domain string, ns []string) error {
	return c.api.Do(ctx, http.MethodPut, "domains/"+domain+"/nameservers", map[string][]string{"nameservers": ns}, nil)
}

// Keys returns the DNSSEC keys published for the domain.
func (c *Client) Keys(ctx context.Context, domain string) ([]Key, error) {
	var keys []Key
	if err := c.api.Do(ctx, http.MethodGet, "domains/"+domain+"/dnskeys", nil, &keys); err != nil {
		return nil, err
	}

	return keys, nil
}

// CreateKey publishes a key.
func (c *Client) CreateKey(ctx context.Context, domain string, spec KeySpec) error {
	return c.api.Do(ctx, http.MethodPost, "domains/"+domain+"/dnskeys", spec, nil)
}

// DeleteKey withdraws a key.
func (c *Client) DeleteKey(ctx context.Context, domain string, id int) error {
	return c.api.Do(ctx, http.MethodDelete, "domains/"+domain+"/dnskeys/"+strconv.Itoa(id), nil, nil)
}
