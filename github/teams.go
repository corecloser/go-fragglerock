package github

import (
	"context"
	"net/http"
)

// Team is a team of an organization.
type Team struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// TeamRepository is a repository a team has access to, and what access:
// "read", "triage", "write", "maintain", "admin", or the name of a role
// the organization made.
type TeamRepository struct {
	Name     string `json:"name"`
	RoleName string `json:"role_name"`
	Archived bool   `json:"archived"`
}

// OrganizationTeams returns the organization's teams the token may see.
func (r *Reader) OrganizationTeams(ctx context.Context, org string) ([]Team, error) {
	return list[Team](ctx, r.reads, beneath(org, "teams"), nil, "")
}

// TeamMembers returns the members of a team, named by its slug, the
// members of its child teams included.
func (r *Reader) TeamMembers(ctx context.Context, org, team string) ([]User, error) {
	return list[User](ctx, r.reads, beneath(org, "teams", team, "members"), nil, "")
}

// TeamRepositories returns the repositories a team, named by its slug,
// has access to.
func (r *Reader) TeamRepositories(ctx context.Context, org, team string) ([]TeamRepository, error) {
	return list[TeamRepository](ctx, r.reads, beneath(org, "teams", team, "repos"), nil, "")
}

// SetTeamRepository gives the team a permission on the repository, or
// changes the one it has: "pull", "triage", "push", "maintain", "admin",
// or the name of a role of the organization's own.
func (w *Writer) SetTeamRepository(ctx context.Context, org, team, owner, repo, permission string) error {
	return w.write(
		ctx, http.MethodPut, beneath(org, "teams", team, "repos", owner, repo),
		map[string]string{"permission": permission}, nil,
	)
}
