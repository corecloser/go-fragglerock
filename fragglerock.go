// Package fragglerock is what its vendors' packages share: the errors of
// a client that was made of what cannot work, and of an API that refused.
//
// Each vendor has a package of its own, desec and gandi, which is a typed
// client for the part of that vendor's API it covers. What an API refuses
// comes back as an *Error, whatever the vendor:
//
//	_, err := zones.GetDomain(ctx, "example.org")
//	if errors.Is(err, fragglerock.ErrNotFound) {
//		// There is no such zone, or the token may not see it.
//	}
//
// An error that is none of this package's is the one the caller's own
// *http.Client gave, unchanged in the chain: the request did not get its
// answer.
package fragglerock

import (
	"errors"
	"net/http"
	"strconv"
)

var (
	// ErrInvalid is the error of a client made with what cannot work, and
	// of a call given what no request can be made of. Fix the argument
	// the error names. Nothing was sent.
	ErrInvalid = errors.New("not valid")
	// ErrNotFound is matched by an [Error] whose status is 404: there is
	// no such thing at the vendor, or none the token may see.
	ErrNotFound = errors.New("not found")
	// ErrUnauthorized is matched by an [Error] whose status is 401 or 403:
	// the vendor does not take the token, or the token may not do this.
	// [Error.Status] says which.
	ErrUnauthorized = errors.New("unauthorized")
	// ErrUnexpected is the error of a vendor that answered with a success,
	// and not with what its API documents for one.
	ErrUnexpected = errors.New("not the answer the API documents")
)

// Error is a vendor's refusal: an answer whose status is not a success.
// The request reached the vendor and was turned down.
type Error struct {
	// Vendor is who refused, as the vendor writes its own name.
	Vendor string
	// Method and Path are the request's, the path as it follows the API's
	// base, with no query.
	Method string
	Path   string
	// Status is the answer's.
	Status int
	// Message is what the vendor said: the start of the answer's body, as
	// it came.
	Message string
}

func (e *Error) Error() string {
	text := e.Vendor + ": " + e.Method + " " + e.Path + ": " + strconv.Itoa(e.Status)
	if status := http.StatusText(e.Status); status != "" {
		text += " " + status
	}

	if e.Message != "" {
		text += ": " + e.Message
	}

	return text
}

// Is reports whether the refusal is the one target names: [ErrNotFound]
// for a 404, [ErrUnauthorized] for a 401 and a 403.
func (e *Error) Is(target error) bool {
	switch e.Status {
	case http.StatusNotFound:
		return target == ErrNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return target == ErrUnauthorized
	default:
		return false
	}
}
