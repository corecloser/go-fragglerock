// Package gandi is a slice of Gandi's domain API: a domain's nameserver
// delegation, the DNSSEC keys published for it, and the state of its
// registration.
//
// What reads and what writes are apart, each made with a personal access
// token of its own: a [Reader] has no method that changes anything at
// Gandi, so that what only looks is given a token that can only look; a
// [Writer] has none that reads. Neither converts to the other.
//
// The base URL of each is https. A token goes to that URL's host and to no
// other, a host a redirect leads to included, and never in cleartext. The
// HTTP client supplies the retries and the rate limiting, and is left as it
// is.
//
// A redirect is followed as the HTTP client follows one, but the 301, 302
// or 303 that answers a write: followed, it is a read of somewhere else.
// It is the write's error, a [fragglerock.Error] of that status, which
// does not say whether the vendor made the write: a 303 may answer one
// that was made.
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

// Reader reads the domains of one Gandi account.
type Reader struct {
	// The field has a name of its own in each of the two types: with one
	// name, a caller's conversion would make a Writer of a Reader, token
	// and all.
	reads *call.API
}

// Writer changes the domains of one Gandi account.
type Writer struct {
	writes *call.API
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

// Domain is a registration as Gandi holds it, less the fields no call here
// reads. A field Gandi's answer lacks is nil, not false or zero: it is not
// known, where a lock said to be off or a domain said to have expired
// would be a fact.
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

// connect returns Gandi's API under a token.
func connect(httpClient *http.Client, baseURL, token string) (*call.API, error) {
	return call.New(
		call.Vendor{Name: "Gandi", Scheme: "Bearer", Limit: maxResponseBytes}, httpClient, baseURL, token,
	)
}

// NewReader returns what reads the account's domains with the token.
func NewReader(httpClient *http.Client, baseURL, token string) (*Reader, error) {
	api, err := connect(httpClient, baseURL, token)
	if err != nil {
		return nil, err
	}

	return &Reader{reads: api}, nil
}

// NewWriter returns what changes the account's domains with the token.
func NewWriter(httpClient *http.Client, baseURL, token string) (*Writer, error) {
	api, err := connect(httpClient, baseURL, token)
	if err != nil {
		return nil, err
	}

	return &Writer{writes: api}, nil
}

// Nameservers returns the domain's delegation.
func (r *Reader) Nameservers(ctx context.Context, domain string) ([]string, error) {
	var ns []string
	if err := r.reads.Do(ctx, http.MethodGet, domainPath(domain, "nameservers"), nil, &ns); err != nil {
		return nil, err
	}

	return ns, nil
}

// Domain returns the domain's registration.
func (r *Reader) Domain(ctx context.Context, domain string) (*Domain, error) {
	var details Domain
	if err := r.reads.Do(ctx, http.MethodGet, domainPath(domain), nil, &details); err != nil {
		return nil, err
	}

	return &details, nil
}

// delegation is what replacing a domain's delegation takes.
type delegation struct {
	Nameservers []string `json:"nameservers"`
}

// SetNameservers replaces the domain's delegation.
func (w *Writer) SetNameservers(ctx context.Context, domain string, ns []string) error {
	return w.writes.Do(
		ctx, http.MethodPut, domainPath(domain, "nameservers"), delegation{Nameservers: ns}, nil,
	)
}

// Keys returns the DNSSEC keys published for the domain.
func (r *Reader) Keys(ctx context.Context, domain string) ([]Key, error) {
	var keys []Key
	if err := r.reads.Do(ctx, http.MethodGet, keysPath(domain), nil, &keys); err != nil {
		return nil, err
	}

	return keys, nil
}

// CreateKey publishes a key.
func (w *Writer) CreateKey(ctx context.Context, domain string, spec KeySpec) error {
	return w.writes.Do(ctx, http.MethodPost, keysPath(domain), spec, nil)
}

// DeleteKey withdraws a key.
func (w *Writer) DeleteKey(ctx context.Context, domain string, id int) error {
	return w.writes.Do(ctx, http.MethodDelete, keysPath(domain, strconv.Itoa(id)), nil, nil)
}
