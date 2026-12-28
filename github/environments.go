package github

import (
	"context"
	"net/http"
	"strconv"

	"go.farcloser.world/fragglerock/internal/call"
)

// Environment is a deployment environment of a repository, and what
// guards a deployment to it.
type Environment struct {
	// Name may hold slashes, and is one name all the same to every call
	// that takes an environment's.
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

// EnvironmentSettings is what guards an environment, as it is written:
// all of it, which a write makes the environment's.
type EnvironmentSettings struct {
	// WaitTimer is the minutes a deployment waits before it runs.
	WaitTimer         int  `json:"wait_timer"`
	PreventSelfReview bool `json:"prevent_self_review"`
	// Reviewers is who may approve a deployment: none leaves the
	// environment with no required reviewer.
	Reviewers []RequiredReviewer `json:"reviewers"`
	// CanAdminsBypass is left as it is when nil.
	CanAdminsBypass *bool `json:"can_admins_bypass,omitzero"`
	// DeploymentBranchPolicy is nil for an environment any branch may
	// deploy to.
	DeploymentBranchPolicy *DeploymentBranchPolicy `json:"deployment_branch_policy"`
}

// RequiredReviewer is one who may approve a deployment, as it is written:
// a "User" or a "Team", by its number.
type RequiredReviewer struct {
	Type string `json:"type"`
	ID   int64  `json:"id"`
}

// SetEnvironment makes the settings the environment's, and makes the
// environment when the repository has none of that name.
func (w *Writer) SetEnvironment(
	ctx context.Context, owner, repo, environment string, settings EnvironmentSettings,
) error {
	settings.Reviewers = call.Listed(settings.Reviewers)

	return w.write(ctx, http.MethodPut, within(owner, repo, "environments", environment), settings, nil)
}

// CreateDeploymentBranchPolicy adds a pattern of the branches, or of the
// tags when kind is "tag", that may deploy to the environment, and returns
// it with its ID. kind is "branch" or "tag".
//
// GitHub answers a pattern the environment has already with a 303: nothing
// is made, and the error is a fragglerock.Error of that status.
func (w *Writer) CreateDeploymentBranchPolicy(
	ctx context.Context, owner, repo, environment, pattern, kind string,
) (*BranchPolicy, error) {
	var made BranchPolicy

	err := w.write(
		ctx, http.MethodPost, within(owner, repo, "environments", environment, "deployment-branch-policies"),
		map[string]string{"name": pattern, "type": kind}, &made,
	)
	if err != nil {
		return nil, err
	}

	return &made, nil
}

// DeleteDeploymentBranchPolicy removes one pattern of what may deploy to
// the environment.
func (w *Writer) DeleteDeploymentBranchPolicy(
	ctx context.Context, owner, repo, environment string, id int64,
) error {
	return w.write(
		ctx, http.MethodDelete,
		within(owner, repo, "environments", environment, "deployment-branch-policies", strconv.FormatInt(id, 10)),
		nil, nil,
	)
}
