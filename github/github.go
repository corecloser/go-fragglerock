// Package github is a slice of GitHub's REST API: the settings of a
// repository and of an organization and what guards each, an
// organization's teams, and an account, as its own API returns them.
//
// A [Reader] has no method that changes anything at GitHub, so that what
// only looks is given a token that can only look.
//
// The base URL is https. A token goes to that URL's host and to no other,
// a host a redirect leads to included, and never in cleartext. The HTTP
// client supplies the User-Agent GitHub requires, the retries and the
// waits, and is left as it is: nothing here waits or asks again. A refusal
// for the rate of the requests matches fragglerock.ErrRateLimited whatever
// status GitHub gives it, and [Limited] tells one from the answer alone,
// for a client that waits.
//
// A list comes whole, however many pages GitHub gives it in.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.farcloser.world/xhttp/retry"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/internal/call"
)

// DefaultBaseURL is github.com's API. A GitHub Enterprise Server has its
// own, which ends with /api/v3/.
const DefaultBaseURL = "https://api.github.com/"

// maxResponseBytes caps a response body. The longest answer read here is
// a file's contents, which GitHub gives this way up to 1 MB, in base64.
const maxResponseBytes = 8 << 20

// vendor is GitHub's name, as an error says it.
const vendor = "GitHub"

// perPage is the most GitHub gives of a list at a time, and maxPages how
// many pages of one are read: a list longer than their product is not
// read to its end.
const (
	perPage  = 100
	maxPages = 100
)

// connect returns GitHub's API under a token, at the version of it this
// package is written for.
func connect(httpClient *http.Client, baseURL, token string) (*call.API, error) {
	return call.New(
		call.Vendor{
			Name:   vendor,
			Scheme: "Bearer",
			Limit:  maxResponseBytes,
			Accept: "application/vnd.github+json",
			Header: http.Header{"X-GitHub-Api-Version": {"2022-11-28"}},
			Limited: func(resp *http.Response, body []byte) (time.Duration, bool) {
				return limitedBy(resp, func() []byte { return body })
			},
			Message: message,
		},
		httpClient, baseURL, token,
	)
}

// Limited reports whether an answer is GitHub refusing for the rate of
// the requests, and how long GitHub asks to be left: what a client that
// waits and asks again decides by.
//
// GitHub refuses for a rate with a 429, and with a 403 that is told from a
// refusal of the token by what comes with it: a Retry-After, an allowance
// that is spent (X-RateLimit-Remaining is 0), or a body that says it is a
// secondary rate limit, in its message or by the documentation it points
// to. The wait is the Retry-After when there is one, and else the time
// until the spent allowance is given again (X-RateLimit-Reset). It is zero
// when the answer says neither: GitHub's documentation asks for a minute
// at least then, and for longer after each refusal that follows.
//
// Limited reads the status and the header, and of a 403 they do not
// settle the first 16 KiB of the body, which it waits for as any read of
// the body does: the answer is left with its body whole, for whoever reads
// it next. It is asked before the body is read: of a body that was read
// already, and of one longer than that, it says what the status and the
// header say.
func Limited(resp *http.Response) (wait time.Duration, limited bool) {
	if resp == nil {
		return 0, false
	}

	return limitedBy(resp, func() []byte { return peek(resp) })
}

// peeked is how much of a refusal's body Limited reads: GitHub's are a
// message and a link.
const peeked = 16 << 10

// peek reads the start of an answer's body, and gives the answer a body
// that reads from that start again.
func peek(resp *http.Response) []byte {
	if resp.Body == nil {
		return nil
	}

	// An error is the body's to give again, to whoever reads past the
	// start.
	start, _ := io.ReadAll(io.LimitReader(resp.Body, peeked))

	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(start), resp.Body), resp.Body}

	return start
}

// secondary reports whether a refusal's body says it is for a secondary
// rate limit, which GitHub called an abuse rate limit before.
func secondary(body []byte) bool {
	var refusal struct {
		Message       string `json:"message"`
		Documentation string `json:"documentation_url"`
	}

	if err := json.Unmarshal(body, &refusal); err != nil {
		return false
	}

	return strings.Contains(strings.ToLower(refusal.Message), "secondary rate limit") ||
		strings.HasSuffix(refusal.Documentation, "secondary-rate-limits") ||
		strings.HasSuffix(refusal.Documentation, "#abuse-rate-limits")
}

// limitedBy is [Limited], of an answer whose body is read when the status
// and the header do not settle it.
func limitedBy(resp *http.Response, body func() []byte) (time.Duration, bool) {
	spent := resp.Header.Get("X-Ratelimit-Remaining") == "0"

	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
	case resp.StatusCode == http.StatusForbidden &&
		(spent || resp.Header.Get("Retry-After") != "" || secondary(body())):
	default:
		return 0, false
	}

	if after, asked := retry.After(resp.Header); asked {
		return after, true
	}

	if !spent {
		return 0, true
	}

	// Seconds since the epoch. ParseInt alone also reads a sign.
	reset := resp.Header.Get("X-Ratelimit-Reset")
	if reset == "" || strings.ContainsFunc(reset, func(char rune) bool { return char < '0' || char > '9' }) {
		return 0, true
	}

	seconds, err := strconv.ParseInt(reset, 10, 64)
	if err != nil {
		return 0, true
	}

	return max(time.Until(time.Unix(seconds, 0)), 0), true
}

// message is the message of one of GitHub's refusals, and "" for a body
// that is not one.
func message(body []byte) string {
	var refusal struct {
		Message string `json:"message"`
	}

	if err := json.Unmarshal(body, &refusal); err != nil {
		return ""
	}

	return refusal.Message
}

// errNoList is the error of a page that is an object with no list in it.
var errNoList = errors.New("the answer has no list under")

// page is one page of a list: an array, or an object that holds the array
// under a name, which is how GitHub gives some of its lists.
type page[T any] struct {
	under string
	items []T
}

func (p *page[T]) UnmarshalJSON(data []byte) error {
	if p.under != "" {
		var holder map[string]json.RawMessage
		if err := json.Unmarshal(data, &holder); err != nil {
			return err //nolint:wrapcheck // the decoder's own error, to the decoder that called
		}

		held, found := holder[p.under]
		if !found {
			return fmt.Errorf("%w %q", errNoList, p.under)
		}

		data = held
	}

	return json.Unmarshal(data, &p.items) //nolint:wrapcheck // the decoder's own error, to the decoder that called
}

// list returns every item of one of GitHub's lists, the query being what
// the list is asked with beside its paging, and under the name the list
// has in an answer that is an object. GitHub gives a list a page at a
// time, and names the next page in the Link header of each.
func list[T any](ctx context.Context, api *call.API, path []string, query url.Values, under string) ([]T, error) {
	asking := url.Values{}
	maps.Copy(asking, query)

	asking.Set("per_page", strconv.Itoa(perPage))

	var all []T

	asked := map[string]bool{}

	for range maxPages {
		asked[asking.Encode()] = true

		got := page[T]{under: under}

		header, err := api.Get(ctx, path, asking, &got)
		if err != nil {
			return nil, err
		}

		all = append(all, got.items...)

		next := call.Link(header, "next")
		if next == "" {
			return all, nil
		}

		// The link is read for its query and not followed: the next page
		// is asked of the API the client was made for, at the path of the
		// list, whatever host and path the link names.
		var following url.Values
		if link, parseErr := url.Parse(next); parseErr == nil {
			following = link.Query()
		}

		// Without this, pages that name one another as the next, or one
		// that names itself, are read until the bound.
		if len(following) == 0 || asked[following.Encode()] {
			return nil, fmt.Errorf(
				"%w: %s: GET %s: the page after %q is said to be at %q, which was read already",
				fragglerock.ErrUnexpected, vendor, strings.Join(path, "/"), asking.Encode(), next,
			)
		}

		asking = following
	}

	return nil, fmt.Errorf(
		"%w: %s: GET %s: the list is longer than the %d pages read of one",
		fragglerock.ErrUnexpected, vendor, strings.Join(path, "/"), maxPages,
	)
}

// Reader reads what a token may see at GitHub.
type Reader struct {
	reads *call.API
}

// NewReader returns what reads GitHub with the token.
func NewReader(httpClient *http.Client, baseURL, token string) (*Reader, error) {
	api, err := connect(httpClient, baseURL, token)
	if err != nil {
		return nil, err
	}

	return &Reader{reads: api}, nil
}

// get reads one object.
func get[T any](ctx context.Context, api *call.API, path []string) (*T, error) {
	var out T
	if err := api.Do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

// answers reports whether GitHub answers the path with a success, for
// what GitHub says by the status alone: a 404 is its no.
func answers(ctx context.Context, api *call.API, path []string) (bool, error) {
	err := api.Do(ctx, http.MethodGet, path, nil, nil)

	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fragglerock.ErrNotFound):
		return false, nil
	default:
		return false, err
	}
}

// within is the path of a repository, or of what is named under it.
func within(owner, repo string, under ...string) []string {
	return append([]string{"repos", owner, repo}, under...)
}

// steps is a name GitHub writes with slashes, a branch or a path in a
// tree, as the names of a path: each goes into the URL as one, so that
// none is read as a step elsewhere.
func steps(name string) []string {
	return strings.Split(name, "/")
}
