// Package github is a slice of GitHub's REST API: the settings of a
// repository and of an organization and what guards each, an
// organization's teams, and an account, as its own API returns them, and
// the writes that change those settings; a repository's pull requests
// and references, and the account's subscription to it.
//
// What reads and what writes are apart, each made with a token of its own:
// a [Reader] has no method that changes anything at GitHub, so that what
// only looks is given a token that can only look; a [Writer] has none that
// reads, and returns of GitHub's answers only what a write made. Neither
// converts to the other.
//
// The base URL is https. A token goes to that URL's host and to no other,
// a host a redirect leads to included, and never in cleartext. The HTTP
// client supplies the User-Agent GitHub requires, the retries and the
// waits, and is left as it is: nothing here waits or asks again. A refusal
// for the rate of the requests matches fragglerock.ErrRateLimited whatever
// status GitHub gives it, and [Limited] tells one from the answer alone,
// for a client that waits.
//
// A list comes whole up to a hundred pages, 10,000 items at the hundred a
// page GitHub gives, and an answer up to 8 MiB: past either the error is
// fragglerock.ErrUnexpected, and never a part of the list.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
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

// maxResponseBytes caps a response body. The longest answers read here
// are a file's contents, which GitHub gives this way up to 1 MB, in
// base64, and a page of a hundred pull requests, of some 2 MB.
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
			// An environment's name, the one GitHub has with slashes in
			// a single place of a path: "any slashes in the name must be
			// replaced with %2F".
			Slashed: func(path []string, index int) bool {
				const repository, kind, environment = "repos", 3, 4

				return index == environment && path[0] == repository && path[kind] == "environments"
			},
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
// until the spent allowance is given again (X-RateLimit-Reset): the
// longest Duration, for a time further than one counts. It is zero when
// the answer says neither: GitHub's documentation asks for a minute at
// least then, and for longer after each refusal that follows.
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

	// All digits, so the one error is of a number no int64 holds.
	seconds, err := strconv.ParseInt(reset, 10, 64)
	if err != nil {
		return math.MaxInt64, true
	}

	// Of the last seconds an int64 holds, time.Unix wraps to a time before
	// the epoch, which would read as an allowance given again long ago.
	again := time.Unix(seconds, 0)
	if again.Before(time.Unix(0, 0)) {
		return math.MaxInt64, true
	}

	return max(time.Until(again), 0), true
}

// message is what one of GitHub's refusals says, and "" for a body that is
// not one: its message, and after it what each of its errors says, which
// is where GitHub says why a write was not valid.
func message(body []byte) string {
	var refusal struct {
		Message string          `json:"message"`
		Errors  json.RawMessage `json:"errors"`
	}

	if err := json.Unmarshal(body, &refusal); err != nil {
		return ""
	}

	said := []string{}
	if refusal.Message != "" {
		said = append(said, refusal.Message)
	}

	// GitHub gives its errors as a list, of objects or of sentences, and
	// here and there as one sentence.
	var each []json.RawMessage
	if err := json.Unmarshal(refusal.Errors, &each); err != nil {
		each = []json.RawMessage{refusal.Errors}
	}

	for _, one := range each {
		if why := reason(one); why != "" {
			said = append(said, why)
		}
	}

	return strings.Join(said, ": ")
}

// reason is what one of a refusal's errors says: the sentence it is, or
// its message, or else what it names, a resource, a field and a code.
func reason(one json.RawMessage) string {
	var sentence string
	if err := json.Unmarshal(one, &sentence); err == nil {
		return sentence
	}

	var named struct {
		Message  string `json:"message"`
		Resource string `json:"resource"`
		Field    string `json:"field"`
		Code     string `json:"code"`
	}

	if err := json.Unmarshal(one, &named); err != nil {
		return ""
	}

	if named.Message != "" {
		return named.Message
	}

	return strings.Join(slices.DeleteFunc(
		[]string{named.Resource, named.Field, named.Code},
		func(part string) bool { return part == "" },
	), " ")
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

		next, more := call.Link(header, "next")
		if !more {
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

// ErrEnforced is the error of a write GitHub refuses because the setting
// is not the repository's to change: a code security configuration that
// its organization enforces has it. GitHub answers such a write with a 422
// that says so in words, and the refusal is in the error's chain. What
// changes the setting is the configuration, in the organization.
var ErrEnforced = errors.New("the setting is held by an enforced code security configuration")

// enforced is how GitHub words the refusal ErrEnforced names.
const enforced = "enforced security configuration"

// Writer changes what a token may change at GitHub: the settings of a
// repository and of an organization, and what guards each.
//
// A write is sent as it is given, and nothing is read first: what a write
// replaces whole, a ruleset or an environment, becomes what it is given.
// Nothing here keeps the HTTP client from sending a request again, and a
// creation it sends twice may be made twice: a caller for whom that
// matters gives a client that sends no POST a second time.
type Writer struct {
	writes *call.API
}

// NewWriter returns what writes to GitHub with the token.
func NewWriter(httpClient *http.Client, baseURL, token string) (*Writer, error) {
	api, err := connect(httpClient, baseURL, token)
	if err != nil {
		return nil, err
	}

	return &Writer{writes: api}, nil
}

// write makes a request that changes something, and decodes into out what
// GitHub answers when out is not nil.
func (w *Writer) write(ctx context.Context, method string, path []string, body, out any) error {
	err := w.writes.Do(ctx, method, path, body, out)

	refusal, refused := errors.AsType[*fragglerock.Error](err)
	if refused && refusal.Status == http.StatusUnprocessableEntity && strings.Contains(refusal.Message, enforced) {
		return fmt.Errorf("%w: %w", ErrEnforced, err)
	}

	return err
}

// toggle turns on, with a PUT, or off, with a DELETE, what GitHub has at
// a path for as long as it is on.
func (w *Writer) toggle(ctx context.Context, path []string, on bool) error {
	method := http.MethodDelete
	if on {
		method = http.MethodPut
	}

	return w.write(ctx, method, path, nil, nil)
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
