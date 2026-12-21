package github

import (
	"context"
	"errors"
	"net/http"

	"go.farcloser.world/fragglerock"
)

// Subscription is whether the token's account is told of what happens in
// a repository: Subscribed when it watches it, Ignored when it has muted
// it. An account that does neither is told of what it takes part in.
type Subscription struct {
	Subscribed bool `json:"subscribed"`
	Ignored    bool `json:"ignored"`
}

// Subscription returns the account's subscription to the repository, and
// the zero one when it has none: GitHub says that with a 404, which is
// also what it answers a token that may not read notifications, and for
// a repository the token may not see.
func (r *Reader) Subscription(ctx context.Context, owner, repo string) (Subscription, error) {
	var current Subscription

	err := r.reads.Do(ctx, http.MethodGet, within(owner, repo, "subscription"), nil, &current)
	if err != nil && !errors.Is(err, fragglerock.ErrNotFound) {
		return Subscription{}, err
	}

	return current, nil
}

// SetSubscription makes the subscription the account's to the repository.
// The zero one ends the subscription the account has, which is what
// [Reader.Subscription] then reads.
func (w *Writer) SetSubscription(ctx context.Context, owner, repo string, subscription Subscription) error {
	if subscription == (Subscription{}) {
		return w.write(ctx, http.MethodDelete, within(owner, repo, "subscription"), nil, nil)
	}

	return w.write(ctx, http.MethodPut, within(owner, repo, "subscription"), subscription, nil)
}
