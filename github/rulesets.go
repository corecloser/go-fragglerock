package github

import (
	"context"
	"strconv"
)

// Ruleset is a ruleset that applies to a repository.
type Ruleset struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Target is what the ruleset guards: "branch", "tag", "push" or
	// "repository".
	Target string `json:"target"`
	// Enforcement is "active", "evaluate" or "disabled".
	Enforcement string `json:"enforcement"`
	// BypassActors is nil when GitHub does not say who may bypass the
	// ruleset, and empty when nobody may: it does not say to a token that
	// may write to the repository and not administer it, and
	// [Reader.Rulesets] never says.
	BypassActors *[]BypassActor `json:"bypass_actors"`
	// Rules is given by [Reader.Ruleset], and not by [Reader.Rulesets].
	Rules []Rule `json:"rules"`
}

// BypassActor is one who may bypass a ruleset.
type BypassActor struct {
	// ActorID is zero for an actor that has no number: an organization's
	// administrators, a deploy key.
	ActorID int64 `json:"actor_id"`
	// ActorType is "Integration", "OrganizationAdmin", "RepositoryRole",
	// "Team", "DeployKey" or "User".
	ActorType string `json:"actor_type"`
	// BypassMode is "always", "pull_request" or "exempt".
	BypassMode string `json:"bypass_mode"`
}

// Rule is one rule of a ruleset.
type Rule struct {
	Type string `json:"type"`
	// Parameters is nil for a rule that has none.
	Parameters *RuleParameters `json:"parameters"`
}

// RuleParameters is the parameters of a rule, of the ones read here: each
// belongs to one type of rule, and is nil or empty in another's.
type RuleParameters struct {
	// These are a "pull_request" rule's.
	RequiredApprovingReviewCount *int     `json:"required_approving_review_count"`
	DismissStaleReviewsOnPush    *bool    `json:"dismiss_stale_reviews_on_push"`
	AllowedMergeMethods          []string `json:"allowed_merge_methods"`
	// This one is a "required_status_checks" rule's.
	RequiredStatusChecks []StatusCheck `json:"required_status_checks"`
}

// StatusCheck is a check a "required_status_checks" rule requires.
type StatusCheck struct {
	Context string `json:"context"`
}

// Rulesets returns the rulesets that apply to the repository, the ones of
// its organization included, without their rules.
func (r *Reader) Rulesets(ctx context.Context, owner, repo string) ([]Ruleset, error) {
	return list[Ruleset](ctx, r.reads, within(owner, repo, "rulesets"), nil, "")
}

// Ruleset returns the ruleset with its rules.
func (r *Reader) Ruleset(ctx context.Context, owner, repo string, id int64) (*Ruleset, error) {
	return get[Ruleset](ctx, r.reads, within(owner, repo, "rulesets", strconv.FormatInt(id, 10)))
}
