// Package fragglerock is what its vendors' packages share: the errors of
// a client that was made of what cannot work, and of an API that refused.
//
// Each vendor has a package of its own, desec, gandi and github, which is
// a typed client for the part of that vendor's API it covers. What an API refuses
// comes back as an *Error, whatever the vendor:
//
//	_, err := zones.GetDomain(ctx, "example.org")
//	if errors.Is(err, fragglerock.ErrNotFound) {
//		// There is no such zone, or the token may not see it.
//	}
//
// A vendor that takes no more requests for now is [ErrRateLimited], and
// the *Error says for how long when the vendor does:
//
//	var refusal *fragglerock.Error
//	if errors.As(err, &refusal) && errors.Is(err, fragglerock.ErrRateLimited) {
//		// Ask again in refusal.RetryAfter, or give up.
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
	"time"
)

var (
	// ErrInvalid is the error of a client made with what cannot work, and
	// of a call given what no request can be made of. Fix the argument
	// the error names. Nothing was sent.
	ErrInvalid = errors.New("not valid")
	// ErrNotFound is matched by an [Error] whose status is 404: there is
	// no such thing at the vendor, or none the token may see.
	ErrNotFound = errors.New("not found")
	// ErrUnauthorized is matched by an [Error] whose status is 401 or 403,
	// and that is no [ErrRateLimited]: the vendor does not take the token,
	// or the token may not do this. [Error.Status] says which.
	ErrUnauthorized = errors.New("unauthorized")
	// ErrRateLimited is matched by an [Error] whose status is 429, and by
	// one that is [Error.Limited] whatever its status: the vendor takes no
	// more requests for now. [Error.RetryAfter] is for how long, when the
	// vendor says. Whether to wait and ask again is the caller's to
	// decide: nothing here does.
	ErrRateLimited = errors.New("rate limited")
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
	// Message is what the vendor said, of which the first 4 KiB are kept.
	// At GitHub it is the message of the answer's body, with what each of
	// its errors says, and the body as it came when it has neither. At
	// deSEC and at Gandi it is the body as it came.
	Message string
	// RetryAfter is how long the vendor asks to be left before it is asked
	// again, counted from when the answer was read; zero when it does not
	// say. It is the answer's Retry-After, and at a vendor that says when
	// a spent allowance is given again, the time until then. A 429 says it
	// at the vendors that say it at all, and any refusal may.
	RetryAfter time.Duration
	// Limited says the vendor refused for the rate of the requests: with
	// a 429, and at a vendor that says it otherwise, as that vendor does.
	// GitHub answers a spent allowance with a 403, and such a refusal is
	// [ErrRateLimited] and not [ErrUnauthorized].
	Limited bool
}

func (e *Error) Error() string {
	text := e.Vendor + ": " + e.Method + " " + e.Path + ": " + strconv.Itoa(e.Status)
	if status := http.StatusText(e.Status); status != "" {
		text += " " + status
	}

	if e.RetryAfter > 0 {
		text += ", to be asked again in " + e.RetryAfter.String()
	}

	if e.Message != "" {
		text += ": " + e.Message
	}

	return text
}

// Is reports whether the refusal is the one target names: [ErrRateLimited]
// for a 429 and for one that is Limited, and else [ErrNotFound] for a 404
// and [ErrUnauthorized] for a 401 and a 403.
func (e *Error) Is(target error) bool {
	if e.Limited {
		return target == ErrRateLimited
	}

	switch e.Status {
	case http.StatusNotFound:
		return target == ErrNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return target == ErrUnauthorized
	case http.StatusTooManyRequests:
		return target == ErrRateLimited
	default:
		return false
	}
}
