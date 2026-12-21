package github

import (
	"context"
	"encoding/json"
	"net/url"
)

// Collaborator is one who has access to a repository, and what access.
type Collaborator struct {
	Login string `json:"login"`
	// RoleName is the role: "read", "triage", "write", "maintain",
	// "admin", or the name of one the organization made.
	RoleName    string      `json:"role_name"`
	Permissions Permissions `json:"permissions"`
}

// OutsideCollaborators returns who has access to the repository without
// being a member of its organization.
func (r *Reader) OutsideCollaborators(ctx context.Context, owner, repo string) ([]Collaborator, error) {
	return list[Collaborator](
		ctx, r.reads, within(owner, repo, "collaborators"), url.Values{"affiliation": {"outside"}}, "",
	)
}

// TeamGrant is a team's access to a repository.
type TeamGrant struct {
	Slug string `json:"slug"`
	// Permission is "pull", "triage", "push", "maintain" or "admin".
	Permission string `json:"permission"`
}

// Teams returns the teams that have access to the repository.
func (r *Reader) Teams(ctx context.Context, owner, repo string) ([]TeamGrant, error) {
	return list[TeamGrant](ctx, r.reads, within(owner, repo, "teams"), nil, "")
}

// Hook is a webhook of a repository.
type Hook struct {
	ID     int64      `json:"id"`
	Config HookConfig `json:"config"`
}

// HookConfig is where a webhook delivers, and how.
type HookConfig struct {
	URL string
	// Secret is not the secret: GitHub gives stars in its place, and
	// nothing when the webhook has none.
	Secret string
	// InsecureSSL says the certificate of the URL's host is not verified.
	// It is nil when GitHub does not say which.
	InsecureSSL *bool
}

// UnmarshalJSON reads a configuration as GitHub gives it, whose
// insecure_ssl is 0 or 1 and comes as a number or as a string.
func (c *HookConfig) UnmarshalJSON(data []byte) error {
	var given struct {
		URL         string      `json:"url"`
		Secret      string      `json:"secret"`
		InsecureSSL json.Number `json:"insecure_ssl"`
	}

	if err := json.Unmarshal(data, &given); err != nil {
		return err //nolint:wrapcheck // the decoder's own error, to the decoder that called
	}

	*c = HookConfig{URL: given.URL, Secret: given.Secret}

	if given.InsecureSSL != "" {
		c.InsecureSSL = new(given.InsecureSSL != "0")
	}

	return nil
}

// Hooks returns the repository's webhooks.
func (r *Reader) Hooks(ctx context.Context, owner, repo string) ([]Hook, error) {
	return list[Hook](ctx, r.reads, within(owner, repo, "hooks"), nil, "")
}

// DeployKey is an SSH key that has access to one repository.
type DeployKey struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	// ReadOnly says the key cannot push.
	ReadOnly bool `json:"read_only"`
}

// DeployKeys returns the repository's deploy keys.
func (r *Reader) DeployKeys(ctx context.Context, owner, repo string) ([]DeployKey, error) {
	return list[DeployKey](ctx, r.reads, within(owner, repo, "keys"), nil, "")
}
