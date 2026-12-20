package github

import "context"

// Environment is a deployment environment of a repository, and what
// guards a deployment to it.
type Environment struct {
	Name            string           `json:"name"`
	ProtectionRules []ProtectionRule `json:"protection_rules"`
	// DeploymentBranchPolicy is nil when any branch and any tag may deploy
	// to the environment.
	DeploymentBranchPolicy *DeploymentBranchPolicy `json:"deployment_branch_policy"`
	// CanAdminsBypass says whether an administrator may deploy past the
	// rules. It is nil when GitHub does not say.
	CanAdminsBypass *bool `json:"can_admins_bypass"`
}

// ProtectionRule is one rule of an environment. Its type says which of
// its fields are its own: "required_reviewers" has the reviewers and
// whether one may approve their own deployment, "wait_timer" the wait, in
// minutes, and "branch_policy" none.
type ProtectionRule struct {
	Type              string     `json:"type"`
	Reviewers         []Reviewer `json:"reviewers"`
	PreventSelfReview bool       `json:"prevent_self_review"`
	WaitTimer         int        `json:"wait_timer"`
}

// Reviewer is one who may approve a deployment: a "User" or a "Team".
type Reviewer struct {
	Type     string           `json:"type"`
	Reviewer ReviewerIdentity `json:"reviewer"`
}

// ReviewerIdentity is a reviewer's number at GitHub.
type ReviewerIdentity struct {
	ID int64 `json:"id"`
}

// DeploymentBranchPolicy is which branches and tags may deploy to an
// environment: the protected branches, or the ones its policies name,
// never both.
type DeploymentBranchPolicy struct {
	ProtectedBranches    bool `json:"protected_branches"`
	CustomBranchPolicies bool `json:"custom_branch_policies"`
}

// BranchPolicy is one pattern of branches, or of tags, that may deploy to
// an environment.
type BranchPolicy struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Type is "branch" or "tag".
	Type string `json:"type"`
}

// Environments returns the repository's deployment environments.
func (r *Reader) Environments(ctx context.Context, owner, repo string) ([]Environment, error) {
	return list[Environment](ctx, r.reads, within(owner, repo, "environments"), nil, "environments")
}

// EnvironmentSecrets returns the secrets of one of the repository's
// environments.
func (r *Reader) EnvironmentSecrets(ctx context.Context, owner, repo, environment string) ([]Secret, error) {
	return list[Secret](ctx, r.reads, within(owner, repo, "environments", environment, "secrets"), nil, "secrets")
}

// DeploymentBranchPolicies returns the patterns of branches and of tags
// that may deploy to one of the repository's environments.
func (r *Reader) DeploymentBranchPolicies(
	ctx context.Context, owner, repo, environment string,
) ([]BranchPolicy, error) {
	return list[BranchPolicy](
		ctx, r.reads,
		within(owner, repo, "environments", environment, "deployment-branch-policies"), nil, "branch_policies",
	)
}
