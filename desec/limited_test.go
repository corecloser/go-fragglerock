package desec_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/desec"
)

// answering is a transport that answers every request with one status and
// one header, and reaches no network: a test under testing/synctest's
// clock has none.
type answering struct {
	status int
	header http.Header
}

func (a answering) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: a.status,
		Header:     a.header.Clone(),
		Body:       io.NopCloser(strings.NewReader(`{"detail":"Request was throttled."}`)),
		Request:    req,
	}, nil
}

// A refusal carries the wait deSEC asks for with Retry-After, in seconds
// or as a date, and a 429 is ErrRateLimited whether it says a wait or not.
// The clock is testing/synctest's, so a date is an exact wait.
func TestARefusalCarriesTheWaitDeSECAsksFor(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		in90 := time.Now().Add(90 * time.Second).UTC().Format(http.TimeFormat)

		for name, test := range map[string]struct {
			status  int
			after   []string
			limited bool
			wait    time.Duration
		}{
			"throttled, in seconds":          {http.StatusTooManyRequests, []string{"17"}, true, 17 * time.Second},
			"throttled, to a date":           {http.StatusTooManyRequests, []string{in90}, true, 90 * time.Second},
			"throttled, no wait said":        {http.StatusTooManyRequests, nil, true, 0},
			"throttled, a wait unread":       {http.StatusTooManyRequests, []string{"soon"}, true, 0},
			"unavailable, in seconds":        {http.StatusServiceUnavailable, []string{"120"}, false, 2 * time.Minute},
			"not found, no wait said":        {http.StatusNotFound, nil, false, 0},
			"forbidden, a wait all the same": {http.StatusForbidden, []string{"5"}, false, 5 * time.Second},
		} {
			header := http.Header{}
			for _, value := range test.after {
				header.Add("Retry-After", value)
			}

			client := &http.Client{Transport: answering{status: test.status, header: header}}

			writer, err := desec.NewWriter(client, desec.DefaultBaseURL, "secret")
			if err != nil {
				t.Fatal(err)
			}

			err = writer.PutRRsets(
				t.Context(), "example.org", []desec.RRset{{Type: "A", TTL: 3600, Records: []string{"192.0.2.1"}}},
			)

			var refusal *fragglerock.Error
			if !errors.As(err, &refusal) {
				t.Fatalf("%s: err = %v, want a refusal", name, err)
			}

			if refusal.Status != test.status || refusal.RetryAfter != test.wait || refusal.Limited != test.limited ||
				errors.Is(err, fragglerock.ErrRateLimited) != test.limited {
				t.Errorf(
					"%s: status %d, wait %v, rate limited %t; want %d, %v, %t",
					name, refusal.Status, refusal.RetryAfter, errors.Is(err, fragglerock.ErrRateLimited),
					test.status, test.wait, test.limited,
				)
			}
		}
	})
}
