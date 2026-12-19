// Package call makes one request to a vendor's API and reads its answer,
// the same way for every vendor: JSON out, JSON back, and a refusal as a
// *fragglerock.Error.
package call

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"go.farcloser.world/xhttp"

	"go.farcloser.world/fragglerock"
)

// messageLimit is how much of a refusal's body its error keeps.
const messageLimit = 4 << 10

// API is one vendor's API under one token.
type API struct {
	vendor string
	client *http.Client
	base   *url.URL
	limit  int64
}

// New returns the API of vendor at baseURL, which every path of a request
// follows, reached through client with the token under scheme. No answer
// is read past limit bytes.
//
// The token is a credential of xhttp's for the base URL's host: it goes to
// that host, over https, and with no request a redirect leads elsewhere.
// The client is the caller's and is left as it is: the API has a copy of
// it, on the same transport.
func New(vendor string, client *http.Client, baseURL, scheme, token string, limit int64) (*API, error) {
	if client == nil {
		return nil, fmt.Errorf("%w: %s: no HTTP client", fragglerock.ErrInvalid, vendor)
	}

	base, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: base URL %q: %w", fragglerock.ErrInvalid, vendor, baseURL, err)
	}

	if base.Scheme != "https" {
		return nil, fmt.Errorf("%w: %s: base URL %q is not https", fragglerock.ErrInvalid, vendor, baseURL)
	}

	credential, err := xhttp.NewCredential(scheme, token, base.Host)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", fragglerock.ErrInvalid, vendor, err)
	}

	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}

	authorized := *client
	authorized.Transport = xhttp.Authorize(transport, credential)

	return &API{vendor: vendor, client: &authorized, base: base, limit: limit}, nil
}

// Do makes the request and decodes its answer into out. A body that is
// not nil is sent as JSON; an out that is nil reads no answer.
func (a *API) Do(ctx context.Context, method, path string, body, out any) error {
	return a.send(ctx, method, path, body, out, false)
}

// Once is Do for a request that must not reach the vendor twice, a
// creation whose second copy is a second thing. Its body cannot be read
// again, which is what a client that sends a request again needs of one:
// whatever the caller's client retries, it does not retry this.
func (a *API) Once(ctx context.Context, method, path string, body, out any) error {
	return a.send(ctx, method, path, body, out, true)
}

func (a *API) send(ctx context.Context, method, path string, body, out any, once bool) error {
	ref, err := url.Parse(path)
	if err != nil {
		return fmt.Errorf("%w: %s: path %q: %w", fragglerock.ErrInvalid, a.vendor, path, err)
	}

	var payload io.Reader

	if body != nil {
		encoded, encodeErr := json.Marshal(body)
		if encodeErr != nil {
			return fmt.Errorf("%w: %s: %s %s: %w", fragglerock.ErrInvalid, a.vendor, method, path, encodeErr)
		}

		payload = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, a.base.ResolveReference(ref).String(), payload)
	if err != nil {
		return fmt.Errorf("%w: %s: %s %s: %w", fragglerock.ErrInvalid, a.vendor, method, path, err)
	}

	if once {
		req.GetBody = nil
	}

	req.Header.Set("Accept", "application/json")

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %s %s: %w", a.vendor, method, path, err)
	}

	defer func() { _ = resp.Body.Close() }()

	// The cap keeps a wrong endpoint from streaming for ever.
	data, err := io.ReadAll(io.LimitReader(resp.Body, a.limit))
	if err != nil {
		return fmt.Errorf("%s: %s %s: reading the answer: %w", a.vendor, method, path, err)
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return &fragglerock.Error{
			Vendor:  a.vendor,
			Method:  method,
			Path:    path,
			Status:  resp.StatusCode,
			Message: string(bytes.TrimSpace(data[:min(len(data), messageLimit)])),
		}
	}

	if out == nil {
		return nil
	}

	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: %s: %s %s: %w", fragglerock.ErrUnexpected, a.vendor, method, path, err)
	}

	return nil
}
