package github

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"go.farcloser.world/fragglerock/internal/call"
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
	// Conditions is which refs the ruleset applies to, and nil when GitHub
	// gives none: a ruleset of the target "push" has none.
	Conditions *RulesetConditions `json:"conditions"`
	// Rules is given by [Reader.Ruleset], and not by [Reader.Rulesets].
	Rules []Rule `json:"rules"`
}

// BypassActor is one who may bypass a ruleset.
type BypassActor struct {
	// ActorID is nil for an actor that has no number, a deploy key, and is
	// sent as null then. GitHub reads none for an organization's
	// administrators.
	ActorID *int64 `json:"actor_id"`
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
	Parameters *RuleParameters `json:"parameters,omitzero"`
}

// RuleParameters is the parameters of a rule, of the ones read here: each
// belongs to one type of rule, and is nil or empty in another's.
//
// A rule that is written is sent the ones that are not nil, and GitHub
// wants every one of its type's but AllowedMergeMethods.
type RuleParameters struct {
	// These are a "pull_request" rule's.
	RequiredApprovingReviewCount   *int     `json:"required_approving_review_count,omitzero"`
	DismissStaleReviewsOnPush      *bool    `json:"dismiss_stale_reviews_on_push,omitzero"`
	RequireCodeOwnerReview         *bool    `json:"require_code_owner_review,omitzero"`
	RequireLastPushApproval        *bool    `json:"require_last_push_approval,omitzero"`
	RequiredReviewThreadResolution *bool    `json:"required_review_thread_resolution,omitzero"`
	AllowedMergeMethods            []string `json:"allowed_merge_methods,omitzero"`
	// These are a "required_status_checks" rule's.
	StrictRequiredStatusChecksPolicy *bool         `json:"strict_required_status_checks_policy,omitzero"`
	RequiredStatusChecks             []StatusCheck `json:"required_status_checks,omitzero"`
}

// StatusCheck is a check a "required_status_checks" rule requires.
type StatusCheck struct {
	Context string `json:"context"`
	// IntegrationID is the app the check is to come from, and nil for a
	// check any may report.
	IntegrationID *int64 `json:"integration_id,omitzero"`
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

// RulesetDefinition is a ruleset as it is written: all of one, which a
// write makes the ruleset be.
type RulesetDefinition struct {
	Name string `json:"name"`
	// Target is what the ruleset guards: "branch", "tag" or "push".
	Target string `json:"target"`
	// Enforcement is "active", "evaluate" or "disabled".
	Enforcement string `json:"enforcement"`
	// BypassActors is who may bypass the ruleset. Nil is not sent, which
	// leaves a ruleset that is updated the ones it has; empty is nobody.
	BypassActors []BypassActor `json:"bypass_actors,omitzero"`
	// Conditions is which refs the ruleset applies to, and nil for a
	// ruleset of the target "push", which has none.
	Conditions *RulesetConditions `json:"conditions,omitzero"`
	Rules      []Rule             `json:"rules"`
}

// RulesetConditions is what a ruleset applies to.
type RulesetConditions struct {
	RefName RefNames `json:"ref_name"`
}

// RefNames is the refs a ruleset applies to, each a pattern over a ref's
// whole name ("refs/heads/main", "refs/tags/v*"), or one of GitHub's
// names for a set of them: "~DEFAULT_BRANCH", "~ALL".
type RefNames struct {
	Include []string `json:"include"`
	Exclude []string `json:"exclude"`
}

// MarshalJSON writes both lists, the ones that are nil as empty: GitHub
// wants the two.
func (r RefNames) MarshalJSON() ([]byte, error) {
	//nolint:wrapcheck // the encoder's own error, to the encoder that called
	return json.Marshal(map[string][]string{"include": call.Listed(r.Include), "exclude": call.Listed(r.Exclude)})
}

// CreateRuleset makes a ruleset of the repository, and returns it as
// GitHub made it, with its ID.
func (w *Writer) CreateRuleset(
	ctx context.Context, owner, repo string, definition RulesetDefinition,
) (*Ruleset, error) {
	return ruleset(ctx, w, http.MethodPost, within(owner, repo, "rulesets"), definition)
}

// UpdateRuleset makes the ruleset be the definition, and returns it as
// GitHub then has it.
func (w *Writer) UpdateRuleset(
	ctx context.Context, owner, repo string, id int64, definition RulesetDefinition,
) (*Ruleset, error) {
	return ruleset(
		ctx, w, http.MethodPut, within(owner, repo, "rulesets", strconv.FormatInt(id, 10)), definition,
	)
}

func ruleset(
	ctx context.Context, writer *Writer, method string, path []string, definition RulesetDefinition,
) (*Ruleset, error) {
	definition.Rules = call.Listed(definition.Rules)

	var made Ruleset
	if err := writer.write(ctx, method, path, definition, &made); err != nil {
		return nil, err
	}

	return &made, nil
}
