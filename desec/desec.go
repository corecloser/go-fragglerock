// Package desec is a slice of deSEC's API: a domain, its
// DNSSEC keys, bulk replacement of record sets, and, for the one who holds
// a token that may, the account's tokens and their policies (tokens.go).
package desec

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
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

	for {
		asked[cursor] = true

		var page []T

		header, err := api.Get(ctx, path, url.Values{"cursor": {cursor}}, &page)
		if err != nil {
			return nil, err
		}

		all = append(all, page...)

		next := call.Link(header, "next")
		if next == "" {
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
		// that names itself, are read for ever.
		if following == "" || asked[following] {
			return nil, fmt.Errorf(
				"%w: %s: GET %s/: the page after cursor %q is said to be at %q, which was read already",
				fragglerock.ErrUnexpected, vendor, strings.Join(path, "/"), cursor, next,
			)
		}

		cursor = following
	}
}

// Client talks to one deSEC account with two tokens: one that may write
// into the account's zones, and one whose only right is to create a zone,
// held apart so the routine token never carries it.
type Client struct {
	api *call.API
	// create is nil when no creation token was given.
	create *call.API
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

// RRset is a record set as deSEC exchanges it. An empty Records in a bulk
// write deletes the set.
type RRset struct {
	Subname string   `json:"subname"`
	Type    string   `json:"type"`
	TTL     int      `json:"ttl"`
	Records []string `json:"records"`
}

// New returns a client. The HTTP client supplies retries and rate limiting;
// deSEC allows two record-set writes per second per domain. createToken may
// be empty: then CreateDomain refuses, and every other call works.
//
// The base URL is https. A token goes to its host and to no other, a host
// a redirect leads to included, and never in cleartext. The HTTP client is
// left as it is.
func New(httpClient *http.Client, baseURL, token, createToken string) (*Client, error) {
	api, err := connect(httpClient, baseURL, token)
	if err != nil {
		return nil, err
	}

	client := &Client{api: api}

	if createToken != "" {
		client.create, err = connect(httpClient, baseURL, createToken)
		if err != nil {
			return nil, err
		}
	}

	return client, nil
}

// CanCreateDomains reports whether a creation token was given.
func (c *Client) CanCreateDomains() bool {
	return c.create != nil
}

// GetDomain returns the zone with its keys. The error of a zone the
// account does not hold matches fragglerock.ErrNotFound.
func (c *Client) GetDomain(ctx context.Context, name string) (*Domain, error) {
	var d Domain
	if err := c.api.Do(ctx, http.MethodGet, zonePath(name), nil, &d); err != nil {
		return nil, err
	}

	return &d, nil
}

// CreateDomain creates the zone with the creation token. deSEC returns the
// zone's keys in the response, so the DNSSEC chain can be published without
// a second read.
func (c *Client) CreateDomain(ctx context.Context, name string) (*Domain, error) {
	if c.create == nil {
		return nil, fmt.Errorf(
			"%w: %s: creating zone %s needs a creation token",
			fragglerock.ErrInvalid,
			vendor,
			name,
		)
	}

	var domain Domain
	if err := c.create.Do(
		ctx,
		http.MethodPost,
		zonePath(),
		map[string]string{"name": name},
		&domain,
	); err != nil {
		return nil, err
	}

	return &domain, nil
}

// ListRRsets returns every record set of the zone, however many pages
// deSEC gives them in.
func (c *Client) ListRRsets(ctx context.Context, domain string) ([]RRset, error) {
	return list[RRset](ctx, c.api, zonePath(domain, "rrsets"))
}

// PutRRsets creates, replaces and deletes record sets in one atomic
// request: every set given is written as given, and one with no records is
// deleted. Sets not given are untouched.
func (c *Client) PutRRsets(ctx context.Context, domain string, sets []RRset) error {
	if len(sets) == 0 {
		return nil
	}

	return c.api.Do(ctx, http.MethodPut, zonePath(domain, "rrsets"), sets, nil)
}
