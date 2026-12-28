package desec

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/internal/call"
)

// Admin manages the tokens of a deSEC account, with a token that may
// (perm_manage_tokens). That token can give itself, or any other, every
// right the account has: it is the account's root, and is given to
// nothing else. Reading the tokens takes the same right as changing them,
// so what reads them and what writes them are not two types: deSEC has no
// token that could only look. What managing tokens needs to read of the
// account is here too, so that the token makes no other value.
type Admin struct {
	manages *call.API
}

// Token is an API token as deSEC returns it, less the fields no call here
// reads. Secret is the token itself, which deSEC returns once, in the
// answer to its creation, and never again.
type Token struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	PermCreateDomain bool   `json:"perm_create_domain"`
	PermDeleteDomain bool   `json:"perm_delete_domain"`
	PermManageTokens bool   `json:"perm_manage_tokens"`
	AutoPolicy       bool   `json:"auto_policy"`
	// IsValid is false once the token's maximum age or unused period has
	// passed; nil when the answer does not say.
	IsValid *bool  `json:"is_valid"`
	Secret  string `json:"token"`
}

// TokenSpec is the rights a token is created with, or set to.
type TokenSpec struct {
	Name             string `json:"name,omitempty"`
	PermCreateDomain bool   `json:"perm_create_domain"`
	PermDeleteDomain bool   `json:"perm_delete_domain"`
	PermManageTokens bool   `json:"perm_manage_tokens"`
	AutoPolicy       bool   `json:"auto_policy"`
}

// Policy is one write policy of a token. Domain, Subname and Type say what
// it covers, nil meaning any; all three nil is the token's default policy,
// which must exist before any other and outlive them all. The policy that
// covers a record set is the one that names the most of it: its zone before
// its name, its name before its type. A token with no policy writes any
// record set of the account.
type Policy struct {
	ID        string  `json:"id,omitempty"`
	Domain    *string `json:"domain"`
	Subname   *string `json:"subname"`
	Type      *string `json:"type"`
	PermWrite bool    `json:"perm_write"`
}

// IsDefault reports whether the policy is the token's default one.
func (p Policy) IsDefault() bool {
	return p.Domain == nil && p.Subname == nil && p.Type == nil
}

// Covers reports whether the two policies cover the same record sets.
func (p Policy) Covers(other Policy) bool {
	return same(p.Domain, other.Domain) && same(p.Subname, other.Subname) && same(p.Type, other.Type)
}

func same(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}

	return *a == *b
}

// NewAdmin returns what manages the account's tokens with the token.
func NewAdmin(httpClient *http.Client, baseURL, token string) (*Admin, error) {
	api, err := connect(httpClient, baseURL, token)
	if err != nil {
		return nil, err
	}

	return &Admin{manages: api}, nil
}

// HasDomain reports whether the account holds the zone: a policy can name
// only a zone that exists.
func (a *Admin) HasDomain(ctx context.Context, name string) (bool, error) {
	// The answer is read as the zone it is to be, and is that zone by the
	// name it gives: a success that is anything else, a portal's page for
	// one or JSON that is no zone, is not a zone held.
	var held Domain

	err := a.manages.Do(ctx, http.MethodGet, zonePath(name), nil, &held)

	switch {
	case errors.Is(err, fragglerock.ErrNotFound):
		return false, nil
	case err != nil:
		return false, err
	// As DNS reads a name: whatever its case, with the dot of the root
	// or without.
	case !strings.EqualFold(strings.TrimSuffix(held.Name, "."), strings.TrimSuffix(name, ".")):
		return false, fmt.Errorf(
			"%w: %s: GET %s/: the answer names the zone %q, and not %q",
			fragglerock.ErrUnexpected, vendor, strings.Join(zonePath(name), "/"), held.Name, name,
		)
	default:
		return true, nil
	}
}

// Tokens returns every token of the account. More of them than the package
// reads of a list is an error, as its documentation says.
func (a *Admin) Tokens(ctx context.Context) ([]Token, error) {
	return list[Token](ctx, a.manages, tokenPath())
}

// CreateToken creates a token and returns it, its secret included. The
// request is made once, whatever the HTTP client retries: a name is a label
// at deSEC, so a second request is a second token, and the first one's
// secret is gone with the answer that was lost. An error does not say that
// nothing was created; Tokens does.
func (a *Admin) CreateToken(ctx context.Context, spec TokenSpec) (*Token, error) {
	var token Token
	if err := a.manages.Once(ctx, http.MethodPost, tokenPath(), spec, &token); err != nil {
		return nil, err
	}

	if token.ID == "" || token.Secret == "" {
		return nil, fmt.Errorf(
			"%w: %s created a token and returned no id or no secret",
			fragglerock.ErrUnexpected,
			vendor,
		)
	}

	return &token, nil
}

// SetTokenRights sets the token's rights to the specification's. The name
// is left as it is.
func (a *Admin) SetTokenRights(ctx context.Context, id string, spec TokenSpec) error {
	spec.Name = ""

	return a.manages.Do(ctx, http.MethodPatch, tokenPath(id), spec, nil)
}

// Policies returns every policy of the token. More of them than the package
// reads of a list is an error, as its documentation says.
func (a *Admin) Policies(ctx context.Context, tokenID string) ([]Policy, error) {
	return list[Policy](ctx, a.manages, policiesPath(tokenID))
}

// CreatePolicy adds a policy to the token. One that names a zone the
// account does not hold is refused by deSEC.
func (a *Admin) CreatePolicy(ctx context.Context, tokenID string, policy Policy) error {
	policy.ID = ""

	return a.manages.Do(ctx, http.MethodPost, policiesPath(tokenID), policy, nil)
}

// SetPolicyWrite sets whether the policy lets the token write.
func (a *Admin) SetPolicyWrite(ctx context.Context, tokenID, policyID string, write bool) error {
	return a.manages.Do(
		ctx, http.MethodPatch, policiesPath(tokenID, policyID), map[string]bool{"perm_write": write}, nil,
	)
}

// DeletePolicy removes a policy from the token.
func (a *Admin) DeletePolicy(ctx context.Context, tokenID, policyID string) error {
	return a.manages.Do(ctx, http.MethodDelete, policiesPath(tokenID, policyID), nil, nil)
}

// tokenPath is the path of the account's tokens, or of the one of them
// that is named.
func tokenPath(id ...string) []string {
	return append([]string{"auth", "tokens"}, id...)
}

// policiesPath is the path of a token's policies, or of the one of them
// that is named.
func policiesPath(tokenID string, policyID ...string) []string {
	return append(tokenPath(tokenID, "policies", "rrsets"), policyID...)
}
