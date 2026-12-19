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

// DefaultBaseURL is the production API, domain section.
const DefaultBaseURL = "https://api.gandi.net/v5/domain/"

// KeyTypeKSK is the key type a zone-signing key published for delegation
// carries at Gandi; deSEC's managed key, flags 257, is one.
const KeyTypeKSK = "ksk"

// maxResponseBytes caps a response body; a key list is small.
const maxResponseBytes = 1 << 20

// domainPath is the path of a domain, or of what is named under it.
func domainPath(domain string, under ...string) []string {
	return append([]string{"domains", domain}, under...)
}

// keysPath is the path of a domain's keys, or of the one of them that is
// named.
func keysPath(domain string, id ...string) []string {
	return append(domainPath(domain, "dnskeys"), id...)
}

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
	api, err := call.New(
		call.Vendor{Name: "Gandi", Scheme: "Bearer", Limit: maxResponseBytes}, httpClient, baseURL, token,
	)
	if err != nil {
		return nil, err
	}

	return &Client{api: api}, nil
}

// Nameservers returns the domain's delegation.
func (c *Client) Nameservers(ctx context.Context, domain string) ([]string, error) {
	var ns []string
	if err := c.api.Do(ctx, http.MethodGet, domainPath(domain, "nameservers"), nil, &ns); err != nil {
		return nil, err
	}

	return ns, nil
}

// Domain returns the domain's registration.
func (c *Client) Domain(ctx context.Context, domain string) (*Domain, error) {
	var details Domain
	if err := c.api.Do(ctx, http.MethodGet, domainPath(domain), nil, &details); err != nil {
		return nil, err
	}

	return &details, nil
}

// delegation is what replacing a domain's delegation takes.
type delegation struct {
	Nameservers []string `json:"nameservers"`
}

// SetNameservers replaces the domain's delegation.
func (c *Client) SetNameservers(ctx context.Context, domain string, ns []string) error {
	return c.api.Do(
		ctx, http.MethodPut, domainPath(domain, "nameservers"), delegation{Nameservers: ns}, nil,
	)
}

// Keys returns the DNSSEC keys published for the domain.
func (c *Client) Keys(ctx context.Context, domain string) ([]Key, error) {
	var keys []Key
	if err := c.api.Do(ctx, http.MethodGet, keysPath(domain), nil, &keys); err != nil {
		return nil, err
	}

	return keys, nil
}

// CreateKey publishes a key.
func (c *Client) CreateKey(ctx context.Context, domain string, spec KeySpec) error {
	return c.api.Do(ctx, http.MethodPost, keysPath(domain), spec, nil)
}

// DeleteKey withdraws a key.
func (c *Client) DeleteKey(ctx context.Context, domain string, id int) error {
	return c.api.Do(ctx, http.MethodDelete, keysPath(domain, strconv.Itoa(id)), nil, nil)
}
