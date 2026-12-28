// Package desec is a slice of deSEC's API: a domain, its DNSSEC keys, a
// zone's record sets and their replacement in bulk, and the account's
// tokens and their policies.
//
// What reads and what writes are apart, each made with a token of its own:
// a [Reader] has no method that changes anything at deSEC, so that what
// only looks is given a token that can only look; a [Writer] has none that
// reads. An [Admin] manages the account's tokens, which takes a token no
// other call needs. None of the three converts to another.
//
// The base URL of each is https. A token goes to that URL's host and to no
// other, a host a redirect leads to included, and never in cleartext. The
// HTTP client supplies the retries and the rate limiting, and is left as it
// is: deSEC allows two writes of record sets a second for one domain.
//
// A redirect is followed as the HTTP client follows one, but the 301, 302
// or 303 that answers a write: followed, it is a read of somewhere else.
// It is the write's error, a [fragglerock.Error] of that status, which
// does not say whether the vendor made the write: a 303 may answer one
// that was made.
//
// A list comes whole up to a hundred pages, 50,000 items at the 500 a page
// deSEC gives, and an answer up to 8 MiB: past either the error is
// fragglerock.ErrUnexpected, and never a part of the list.
package desec

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/internal/call"
)

// DefaultBaseURL is the production API.
const DefaultBaseURL = "https://desec.io/api/v1/"

// maxResponseBytes caps a response body; a zone's record sets are small.
const maxResponseBytes = 8 << 20

// vendor is deSEC's name, as an error says it.
const vendor = "deSEC"

// maxPages is how many pages of a list are read: a longer list is not read
// to its end.
const maxPages = 100

// connect returns deSEC's API under a token. Every path of it ends with a
// slash.
func connect(httpClient *http.Client, baseURL, token string) (*call.API, error) {
	return call.New(
		call.Vendor{Name: vendor, Scheme: "Token", Limit: maxResponseBytes, Slash: true}, httpClient, baseURL, token,
	)
}

// zonePath is the path of the account's zones, or of the one of them that
// is named, or of what is named under that one.
func zonePath(name ...string) []string {
	return append([]string{"domains"}, name...)
}

// list returns every item of one of deSEC's lists. deSEC gives a list in
// pages of 500, and refuses one of more that is not asked for by page: the
// first page is the one of an empty cursor, and each names the next in its
// Link header, by a cursor that is deSEC's alone to read. A list of one
// page comes with no link at all.
func list[T any](ctx context.Context, api *call.API, path []string) ([]T, error) {
	var (
		all    []T
		cursor string
	)

	asked := map[string]bool{}

	for range maxPages {
		asked[cursor] = true

		var page []T

		header, err := api.Get(ctx, path, url.Values{"cursor": {cursor}}, &page)
		if err != nil {
			return nil, err
		}

		all = append(all, page...)

		next, more := call.Link(header, "next")
		if !more {
			return all, nil
		}

		// The link is read for its cursor and not followed: the next
		// page is asked of the API the client was made for, whatever host
		// and path the link names.
		following := ""
		if link, parseErr := url.Parse(next); parseErr == nil {
			following = link.Query().Get("cursor")
		}

		// Without this, pages that name one another as the next, or one
		// that names itself, are read until the bound.
		if following == "" || asked[following] {
			return nil, fmt.Errorf(
				"%w: %s: GET %s/: the page after cursor %q is said to be at %q, which was read already",
				fragglerock.ErrUnexpected, vendor, strings.Join(path, "/"), cursor, next,
			)
		}

		cursor = following
	}

	return nil, fmt.Errorf(
		"%w: %s: GET %s/: the list is longer than the %d pages read of one",
		fragglerock.ErrUnexpected, vendor, strings.Join(path, "/"), maxPages,
	)
}

// Reader reads the zones of one deSEC account. Any token of the account
// reads them, one whose policies let it write nothing included.
type Reader struct {
	// The field has a name of its own in each of the package's three
	// types: with one name, a caller's conversion would make a Writer of
	// a Reader, token and all.
	reads *call.API
}

// Writer writes into one deSEC account, with what its token may: the
// record sets its policies cover, and a new zone when it has the right to
// create one (perm_create_domain). The two rights are two tokens when the
// one that writes every day is not to hold the other, and then two
// Writers.
type Writer struct {
	writes *call.API
}

// Domain is a zone as deSEC returns it.
type Domain struct {
	Name string `json:"name"`
	Keys []Key  `json:"keys"`
}

// Key is one DNSSEC key of a zone. DNSKEY is "flags protocol algorithm
// key"; Managed says deSEC generated it.
type Key struct {
	DNSKey  string   `json:"dnskey"`
	DS      []string `json:"ds"`
	Flags   int      `json:"flags"`
	KeyType string   `json:"keytype"`
	Managed bool     `json:"managed"`
}

// RRset is a record set as deSEC exchanges it. A Records that is empty, or
// nil, in a bulk write deletes the set.
type RRset struct {
	Subname string   `json:"subname"`
	Type    string   `json:"type"`
	TTL     int      `json:"ttl"`
	Records []string `json:"records"`
}

// NewReader returns what reads the account's zones with the token.
func NewReader(httpClient *http.Client, baseURL, token string) (*Reader, error) {
	api, err := connect(httpClient, baseURL, token)
	if err != nil {
		return nil, err
	}

	return &Reader{reads: api}, nil
}

// NewWriter returns what writes into the account with the token.
func NewWriter(httpClient *http.Client, baseURL, token string) (*Writer, error) {
	api, err := connect(httpClient, baseURL, token)
	if err != nil {
		return nil, err
	}

	return &Writer{writes: api}, nil
}

// GetDomain returns the zone with its keys. The error of a zone the
// account does not hold matches fragglerock.ErrNotFound.
func (r *Reader) GetDomain(ctx context.Context, name string) (*Domain, error) {
	var domain Domain
	if err := r.reads.Do(ctx, http.MethodGet, zonePath(name), nil, &domain); err != nil {
		return nil, err
	}

	if err := domain.answers(http.MethodGet, zonePath(name), name); err != nil {
		return nil, err
	}

	return &domain, nil
}

// answers refuses an answer that is not the zone asked for, by the name it
// gives: a success that is JSON and no zone, or another zone, has the keys
// of none, or of another. A name is compared as DNS reads one: whatever its
// case, with the dot of the root or without.
func (d *Domain) answers(method string, path []string, name string) error {
	if strings.EqualFold(strings.TrimSuffix(d.Name, "."), strings.TrimSuffix(name, ".")) {
		return nil
	}

	return fmt.Errorf(
		"%w: %s: %s %s/: the answer names the zone %q, and not %q",
		fragglerock.ErrUnexpected, vendor, method, strings.Join(path, "/"), d.Name, name,
	)
}

// ListRRsets returns every record set of the zone. More of them than the
// package reads of a list is an error, as its documentation says.
func (r *Reader) ListRRsets(ctx context.Context, domain string) ([]RRset, error) {
	return list[RRset](ctx, r.reads, zonePath(domain, "rrsets"))
}

// CreateDomain creates the zone, which takes a token that may
// (perm_create_domain). deSEC returns the zone's keys in the answer, so
// the DNSSEC chain can be published without a read.
func (w *Writer) CreateDomain(ctx context.Context, name string) (*Domain, error) {
	var domain Domain
	if err := w.writes.Do(ctx, http.MethodPost, zonePath(), map[string]string{"name": name}, &domain); err != nil {
		return nil, err
	}

	if err := domain.answers(http.MethodPost, zonePath(), name); err != nil {
		return nil, err
	}

	return &domain, nil
}

// PutRRsets creates, replaces and deletes record sets in one atomic
// request: every set given is written as given, and one with no records is
// deleted. Sets not given are untouched. With no set given, nothing is
// asked of deSEC.
func (w *Writer) PutRRsets(ctx context.Context, domain string, sets []RRset) error {
	if len(sets) == 0 {
		return nil
	}

	// A copy: the sets are the caller's, and are left as they are.
	sent := slices.Clone(sets)
	for index := range sent {
		sent[index].Records = call.Listed(sent[index].Records)
	}

	return w.writes.Do(ctx, http.MethodPut, zonePath(domain, "rrsets"), sent, nil)
}
