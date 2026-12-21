package fragglerock_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"go.farcloser.world/fragglerock"
)

func TestWhatARefusalMatches(t *testing.T) {
	t.Parallel()

	for status, want := range map[int]error{
		http.StatusNotFound:            fragglerock.ErrNotFound,
		http.StatusUnauthorized:        fragglerock.ErrUnauthorized,
		http.StatusForbidden:           fragglerock.ErrUnauthorized,
		http.StatusBadRequest:          nil,
		http.StatusTooManyRequests:     fragglerock.ErrRateLimited,
		http.StatusServiceUnavailable:  nil,
		http.StatusInternalServerError: nil,
	} {
		err := fmt.Errorf("reading the zone: %w", &fragglerock.Error{Status: status})

		for _, sentinel := range []error{
			fragglerock.ErrInvalid, fragglerock.ErrNotFound, fragglerock.ErrUnauthorized, fragglerock.ErrUnexpected,
			fragglerock.ErrRateLimited,
		} {
			if got := errors.Is(err, sentinel); got != errors.Is(sentinel, want) {
				t.Errorf("a %d matches %q: %t", status, sentinel, got)
			}
		}
	}
}

// A refusal for the rate of the requests is that and nothing else,
// whatever its status: GitHub gives it a 403, which is no refusal of the
// token.
func TestARefusalForTheRateIsNoOther(t *testing.T) {
	t.Parallel()

	for _, status := range []int{
		http.StatusForbidden, http.StatusTooManyRequests, http.StatusNotFound, http.StatusUnauthorized,
	} {
		err := fmt.Errorf("reading the repository: %w", &fragglerock.Error{Status: status, Limited: true})

		for _, sentinel := range []error{
			fragglerock.ErrInvalid, fragglerock.ErrNotFound, fragglerock.ErrUnauthorized, fragglerock.ErrUnexpected,
			fragglerock.ErrRateLimited,
		} {
			if got := errors.Is(err, sentinel); got != errors.Is(sentinel, fragglerock.ErrRateLimited) {
				t.Errorf("a %d for the rate matches %q: %t", status, sentinel, got)
			}
		}
	}
}

func TestHowARefusalReads(t *testing.T) {
	t.Parallel()

	refusal := &fragglerock.Error{
		Vendor: "deSEC", Method: http.MethodGet, Path: "domains/example.org/", Status: http.StatusNotFound,
	}
	if got, want := refusal.Error(), "deSEC: GET domains/example.org/: 404 Not Found"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	refusal.Message = `{"detail":"Not found."}`
	if got, want := refusal.Error(), `deSEC: GET domains/example.org/: 404 Not Found: {"detail":"Not found."}`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	// A status with no name of its own.
	refusal.Status, refusal.Message = 520, "edge"
	if got, want := refusal.Error(), "deSEC: GET domains/example.org/: 520: edge"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A refusal that says how long the vendor is to be left says it where it
// is read, and one that does not says nothing of it.
func TestARefusalSaysTheWaitItWasGiven(t *testing.T) {
	t.Parallel()

	refusal := &fragglerock.Error{
		Vendor: "deSEC", Method: http.MethodPut, Path: "domains/example.org/rrsets/",
		Status: http.StatusTooManyRequests, RetryAfter: 90 * time.Second,
	}

	want := "deSEC: PUT domains/example.org/rrsets/: 429 Too Many Requests, to be asked again in 1m30s"
	if got := refusal.Error(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	refusal.Message = `{"detail":"Request was throttled."}`
	if got := refusal.Error(); got != want+`: {"detail":"Request was throttled."}` {
		t.Errorf("got %q", got)
	}

	refusal.RetryAfter = 0
	if got, bare := refusal.Error(),
		`deSEC: PUT domains/example.org/rrsets/: 429 Too Many Requests: {"detail":"Request was throttled."}`; got != bare {
		t.Errorf("got %q, want %q", got, bare)
	}
}
