package github

import "context"

// ActionsPermissions is whether GitHub Actions runs in a repository, and
// which actions may: "all", "local_only" or "selected".
type ActionsPermissions struct {
	Enabled            bool   `json:"enabled"`
	AllowedActions     string `json:"allowed_actions"`
	SHAPinningRequired bool   `json:"sha_pinning_required"`
}

// WorkflowPermissions is what a workflow's token may by default, "read" or
// "write", and whether a workflow may approve a pull request.
type WorkflowPermissions struct {
	DefaultWorkflowPermissions   string `json:"default_workflow_permissions"`
	CanApprovePullRequestReviews bool   `json:"can_approve_pull_request_reviews"`
}

// SelectedActions is which actions may run where the allowed ones are
// "selected".
type SelectedActions struct {
	GitHubOwnedAllowed bool     `json:"github_owned_allowed"`
	VerifiedAllowed    bool     `json:"verified_allowed"`
	PatternsAllowed    []string `json:"patterns_allowed"`
}

// DefaultSetup is the state of code scanning's default setup:
// "configured" or "not-configured".
type DefaultSetup struct {
	State string `json:"state"`
}

// ActionsPermissions returns whether GitHub Actions runs in the
// repository, and which actions may.
func (r *Reader) ActionsPermissions(ctx context.Context, owner, repo string) (*ActionsPermissions, error) {
	return get[ActionsPermissions](ctx, r.reads, within(owner, repo, "actions", "permissions"))
}

// WorkflowPermissions returns what a workflow's token may by default in
// the repository.
func (r *Reader) WorkflowPermissions(ctx context.Context, owner, repo string) (*WorkflowPermissions, error) {
	return get[WorkflowPermissions](ctx, r.reads, within(owner, repo, "actions", "permissions", "workflow"))
}

// SelectedActions returns which actions may run in the repository. GitHub
// refuses the question, with a 409, of a repository whose allowed actions
// are not "selected".
func (r *Reader) SelectedActions(ctx context.Context, owner, repo string) (*SelectedActions, error) {
	return get[SelectedActions](ctx, r.reads, within(owner, repo, "actions", "permissions", "selected-actions"))
}

// ForkApproval returns which contributors' pull requests from a fork wait
// for an approval before their workflows run: "first_time_contributors_new_to_github",
// "first_time_contributors" or "all_external_contributors".
func (r *Reader) ForkApproval(ctx context.Context, owner, repo string) (string, error) {
	return approvalPolicy(ctx, r, within(owner, repo, "actions", "permissions", "fork-pr-contributor-approval"))
}

// approvalPolicy reads the policy for the pull requests of forks at a
// path.
func approvalPolicy(ctx context.Context, reader *Reader, path []string) (string, error) {
	type approval struct {
		ApprovalPolicy string `json:"approval_policy"`
	}

	got, err := get[approval](ctx, reader.reads, path)
	if err != nil {
		return "", err
	}

	return got.ApprovalPolicy, nil
}

// ActionsAccess returns which other repositories may use the actions and
// reusable workflows of this one, which is private or internal: "none",
// "user", "organization" or "enterprise".
func (r *Reader) ActionsAccess(ctx context.Context, owner, repo string) (string, error) {
	type access struct {
		AccessLevel string `json:"access_level"`
	}

	got, err := get[access](ctx, r.reads, within(owner, repo, "actions", "permissions", "access"))
	if err != nil {
		return "", err
	}

	return got.AccessLevel, nil
}

// CodeScanningDefaultSetup returns the state of code scanning's default
// setup in the repository.
func (r *Reader) CodeScanningDefaultSetup(ctx context.Context, owner, repo string) (*DefaultSetup, error) {
	return get[DefaultSetup](ctx, r.reads, within(owner, repo, "code-scanning", "default-setup"))
}

// Secret is a secret, of which GitHub gives the name and never the value.
type Secret struct {
	Name string `json:"name"`
}

// Secrets returns the repository's secrets for GitHub Actions.
func (r *Reader) Secrets(ctx context.Context, owner, repo string) ([]Secret, error) {
	return list[Secret](ctx, r.reads, within(owner, repo, "actions", "secrets"), nil, "secrets")
}
