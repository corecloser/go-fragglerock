package github

import "context"

// User is an account at GitHub: a person, an organization or a bot.
type User struct {
	Login string `json:"login"`
	ID    int64  `json:"id"`
}

// User returns the account of that login, an organization's included. The
// error of a login nobody has matches fragglerock.ErrNotFound.
func (r *Reader) User(ctx context.Context, login string) (*User, error) {
	return get[User](ctx, r.reads, []string{"users", login})
}

// AuthenticatedUser returns the account the token is of. GitHub refuses
// the question of a token that is an installation's and no user's.
func (r *Reader) AuthenticatedUser(ctx context.Context) (*User, error) {
	return get[User](ctx, r.reads, []string{"user"})
}
