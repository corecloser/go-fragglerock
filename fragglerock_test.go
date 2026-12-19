package fragglerock_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"go.farcloser.world/fragglerock"
)

func TestWhatARefusalMatches(t *testing.T) {
	t.Parallel()

	for status, want := range map[int]error{
		http.StatusNotFound:            fragglerock.ErrNotFound,
		http.StatusUnauthorized:        fragglerock.ErrUnauthorized,
		http.StatusForbidden:           fragglerock.ErrUnauthorized,
		http.StatusBadRequest:          nil,
		http.StatusTooManyRequests:     nil,
		http.StatusInternalServerError: nil,
	} {
		err := fmt.Errorf("reading the zone: %w", &fragglerock.Error{Status: status})

		for _, sentinel := range []error{
			fragglerock.ErrInvalid, fragglerock.ErrNotFound, fragglerock.ErrUnauthorized, fragglerock.ErrUnexpected,
		} {
			if got := errors.Is(err, sentinel); got != errors.Is(sentinel, want) {
				t.Errorf("a %d matches %q: %t", status, sentinel, got)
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
