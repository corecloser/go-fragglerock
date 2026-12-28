// Package call makes one request to a vendor's API and reads its answer,
// the same way for every vendor: JSON out, JSON back, and a refusal as a
// *fragglerock.Error.
package call

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.farcloser.world/xhttp"
	"go.farcloser.world/xhttp/retry"

	"go.farcloser.world/fragglerock"
)

// messageLimit is how much of a refusal's body its error keeps.
const messageLimit = 4 << 10

// Vendor is what one vendor's API has of its own.
type Vendor struct {
	// Name is the vendor's, as an error says it.
	Name string
	// Scheme is the scheme of the Authorization the API reads a token
	// from.
	Scheme string
	// Limit is how many bytes of an answer are read at most.
	Limit int64
	// Slash says that every path of the API ends with a slash.
	Slash bool
	// Slashed reports whether the segment at index of a path is a name
	// that may hold slashes, at a vendor whose API has such a name in
	// one place of a path and reads it whole with each slash written
	// %2F. With none, no segment holds a slash.
	Slashed func(path []string, index int) bool
	// Accept is the media type a request asks for, when it is not
	// application/json: the answer is JSON all the same.
	Accept string
	// Header is what every request carries beside its own.
	Header http.Header
	// Limited reports whether a refusal is for the rate of the requests,
	// and the wait the vendor asks for with it, at a vendor whose answer
	// says more of it than a 429 and a Retry-After. It is asked of a
	// refusal only, with as much of its body as was read.
	Limited func(resp *http.Response, body []byte) (wait time.Duration, limited bool)
	// Message reads what the vendor said from a refusal's body, at a
	// vendor whose refusals have a message of their own; "" when the body
	// has none.
	Message func(body []byte) string
}

// API is one vendor's API under one token.
type API struct {
	vendor Vendor
	client *http.Client
	// base ends with a slash.
	base string
}

// New returns the vendor's API at baseURL, which every path of a request
// follows, reached through client with the token.
//
// The token is a credential of xhttp's for the base URL's host: it goes to
// that host, over https, and with no request a redirect leads elsewhere.
// The client is the caller's and is left as it is: the API has a copy of
// it, on the same transport, that follows a redirect as the caller's does
// but one that would turn a write into a read.
func New(vendor Vendor, client *http.Client, baseURL, token string) (*API, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: %s: no HTTP client", fragglerock.ErrInvalid, vendor.Name)
	}

	// A refused base URL is never said whole: one may hold a password or a
	// key, and the error of url.Parse quotes all of it.
	base, err := url.Parse(baseURL)
	if err != nil {
		if parse, ok := errors.AsType[*url.Error](err); ok {
			err = parse.Err
		}

		return nil, fmt.Errorf("%w: %s: base URL: %w", fragglerock.ErrInvalid, vendor.Name, err)
	}

	said := (&url.URL{Scheme: base.Scheme, Host: base.Host, Path: base.Path}).String()

	switch {
	case base.Scheme != "https":
		return nil, fmt.Errorf("%w: %s: base URL %q is not https", fragglerock.ErrInvalid, vendor.Name, said)
	case base.User != nil, base.RawQuery != "", base.ForceQuery, base.Fragment != "":
		return nil, fmt.Errorf(
			"%w: %s: base URL %q has more than a host and a path", fragglerock.ErrInvalid, vendor.Name, said,
		)
	}

	credential, err := xhttp.NewCredential(vendor.Scheme, token, base.Host)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", fragglerock.ErrInvalid, vendor.Name, err)
	}

	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}

	authorized := *client
	authorized.Transport = xhttp.Authorize(transport, credential)
	authorized.CheckRedirect = redirects(client.CheckRedirect)

	return &API{
		vendor: vendor,
		client: &authorized,
		base:   strings.TrimSuffix(base.String(), "/") + "/",
	}, nil
}

// maxRedirects is how many requests net/http makes of one that is
// redirected, for a client with no policy of its own.
const maxRedirects = 10

// errRedirects is net/http's own error, which it keeps to itself.
var errRedirects = errors.New("stopped after 10 redirects")

// redirects is the client's policy for a redirect, kept, but for the
// redirect that would ask with another method than the request's.
//
// net/http follows a 301, a 302 and a 303 with a GET, whatever was asked:
// a write would be answered by a read of somewhere else, and that read's
// success taken for the write's. Not followed, the redirect is the answer,
// and an error that does not say whether the write was made.
func redirects(policy func(req *http.Request, via []*http.Request) error) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if req.Method != via[0].Method {
			return http.ErrUseLastResponse
		}

		if policy != nil {
			return policy(req, via)
		}

		// What net/http does of a client with no policy.
		if len(via) >= maxRedirects {
			return errRedirects
		}

		return nil
	}
}

// Listed is a list as a request sends it: one that is nil is sent as an
// empty list, where JSON's null is another thing to a vendor.
func Listed[T any](items []T) []T {
	if items == nil {
		return []T{}
	}

	return items
}

// Do makes the request and decodes its answer into out. The path is its
// segments under the API's base, each of them one name: one that could
// be read as more than a name, or as a step in the path, is refused, and
// nothing is sent. A body that is not nil is sent as JSON; an out that is
// nil reads no answer, and an answer that is JSON's null is none to read:
// it is fragglerock.ErrUnexpected.
func (a *API) Do(ctx context.Context, method string, path []string, body, out any) error {
	_, err := a.send(ctx, method, path, nil, body, out, false)

	return err
}

// Get reads the path with a query, decodes the answer into out, and
// returns the answer's header with it: where a vendor says what follows a
// page of a list.
func (a *API) Get(ctx context.Context, path []string, query url.Values, out any) (http.Header, error) {
	return a.send(ctx, http.MethodGet, path, query, nil, out, false)
}

// Once is Do for a request that must not reach the vendor twice, a
// creation whose second copy is a second thing. Its body cannot be read
// again, which is what a client that sends a request again needs of one:
// whatever the caller's client retries, it does not retry this.
func (a *API) Once(ctx context.Context, method string, path []string, body, out any) error {
	_, err := a.send(ctx, method, path, nil, body, out, true)

	return err
}

// escaped is the path as a URL writes it. A segment that is empty, or
// that a server reads as a step in the path and not as a name, is refused:
// with it the request would be for another path than the one it is made
// for. One that holds a slash is such a segment however it is escaped: a
// server that decodes a path before it routes reads %2F as a slash. The
// vendor's own word that it reads one whole is what lets a slash through.
func (a *API) escaped(path []string) (string, error) {
	var written strings.Builder

	for index, segment := range path {
		if !a.named(path, index) {
			return "", fmt.Errorf(
				"%w: %s: %q is no name in a path, after %q",
				fragglerock.ErrInvalid, a.vendor.Name, segment, written.String(),
			)
		}

		if index > 0 {
			written.WriteByte('/')
		}

		written.WriteString(url.PathEscape(segment))
	}

	if a.vendor.Slash {
		written.WriteByte('/')
	}

	return written.String(), nil
}

// named reports whether the segment at index of path is one name of it.
func (a *API) named(path []string, index int) bool {
	if a.vendor.Slashed == nil || !a.vendor.Slashed(path, index) {
		return name(path[index])
	}

	// Each part a name of its own: a server that decodes the path before
	// it routes then walks down it, never up and never from its root.
	for part := range strings.SplitSeq(path[index], "/") {
		if !name(part) {
			return false
		}
	}

	return true
}

// name reports whether a segment is a name, and no step in a path.
func name(segment string) bool {
	return segment != "" && segment != "." && segment != ".." && !strings.ContainsAny(segment, `/\`)
}

func (a *API) send(
	ctx context.Context, method string, segments []string, query url.Values, body, out any, once bool,
) (http.Header, error) {
	path, err := a.escaped(segments)
	if err != nil {
		return nil, err
	}

	target := a.base + path
	if query != nil {
		target += "?" + query.Encode()
	}

	req, err := a.request(ctx, method, path, target, body, once)
	if err != nil {
		return nil, err
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %s %s: %w", a.vendor.Name, method, path, err)
	}

	defer func() { _ = resp.Body.Close() }()

	// The cap keeps a wrong endpoint from streaming for ever. One byte past
	// it tells an answer that is longer from one that is as long.
	data, err := io.ReadAll(io.LimitReader(resp.Body, a.vendor.Limit+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %s %s: reading the answer: %w", a.vendor.Name, method, path, err)
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, a.refusal(method, path, resp, data)
	}

	if out == nil {
		return resp.Header, nil
	}

	// Said before it is decoded: cut at the cap it is no JSON, and the
	// decoder's error would speak of its syntax.
	if int64(len(data)) > a.vendor.Limit {
		return nil, fmt.Errorf(
			"%w: %s: %s %s: the answer is longer than the %d bytes read of one",
			fragglerock.ErrUnexpected, a.vendor.Name, method, path, a.vendor.Limit,
		)
	}

	// The decoder takes a null for anything, with no error, and leaves out
	// as it was: every field zero, or a list of nothing.
	if string(bytes.Trim(data, " \t\r\n")) == "null" {
		return nil, fmt.Errorf(
			"%w: %s: %s %s: the answer is null", fragglerock.ErrUnexpected, a.vendor.Name, method, path,
		)
	}

	if err := json.Unmarshal(data, out); err != nil {
		return nil, fmt.Errorf("%w: %s: %s %s: %w", fragglerock.ErrUnexpected, a.vendor.Name, method, path, err)
	}

	return resp.Header, nil
}

// refusal is the error of an answer that is no success, with as much of
// its body as was read.
func (a *API) refusal(method, path string, resp *http.Response, body []byte) *fragglerock.Error {
	refused := &fragglerock.Error{
		Vendor: a.vendor.Name,
		Method: method,
		Path:   path,
		Status: resp.StatusCode,
	}

	refused.RetryAfter, _ = retry.After(resp.Header)
	refused.Limited = resp.StatusCode == http.StatusTooManyRequests

	if a.vendor.Limited != nil {
		if wait, limited := a.vendor.Limited(resp, body); limited {
			refused.RetryAfter, refused.Limited = wait, true
		}
	}

	if a.vendor.Message != nil {
		refused.Message = a.vendor.Message(body)
	}

	if refused.Message == "" {
		refused.Message = string(body)
	}

	refused.Message = strings.TrimSpace(refused.Message[:min(len(refused.Message), messageLimit)])

	return refused
}

// request is the request for the target, with the body as JSON when there
// is one.
func (a *API) request(ctx context.Context, method, path, target string, body any, once bool) (*http.Request, error) {
	var payload io.Reader

	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: %s %s: %w", fragglerock.ErrInvalid, a.vendor.Name, method, path, err)
		}

		payload = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %s %s: %w", fragglerock.ErrInvalid, a.vendor.Name, method, path, err)
	}

	if once {
		req.GetBody = nil
	}

	for name, values := range a.vendor.Header {
		req.Header[name] = append([]string(nil), values...)
	}

	req.Header.Set("Accept", cmp.Or(a.vendor.Accept, "application/json"))

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	return req, nil
}
