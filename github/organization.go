package github

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"go.farcloser.world/fragglerock/internal/call"
)

// Organization is an organization's settings.
//
// GitHub says a setting to those it concerns: none of them to a token of
// no member, and to a member that is no owner not whether two factors are
// required, nor what every member may in a repository. A setting GitHub
// did not say is nil, or "", which says nothing of the organization.
type Organization struct {
	Login       string `json:"login"`
	ID          int64  `json:"id"`
	Description string `json:"description"`
	// Plan is what the organization pays for.
	Plan *Plan `json:"plan"`

	TwoFactorRequirementEnabled *bool `json:"two_factor_requirement_enabled"`
	// DefaultRepositoryPermission is what every member may in every
	// repository: "read", "write", "admin" or "none".
	DefaultRepositoryPermission        string `json:"default_repository_permission"`
	MembersCanCreateRepositories       *bool  `json:"members_can_create_repositories"`
	MembersCanCreatePublicRepositories *bool  `json:"members_can_create_public_repositories"`
	MembersCanForkPrivateRepositories  *bool  `json:"members_can_fork_private_repositories"`
	MembersCanChangeRepoVisibility     *bool  `json:"members_can_change_repo_visibility"`
	MembersCanDeleteRepositories       *bool  `json:"members_can_delete_repositories"`
	MembersCanCreatePublicPages        *bool  `json:"members_can_create_public_pages"`
	WebCommitSignoffRequired           *bool  `json:"web_commit_signoff_required"`
}

// Plan is the plan of an organization: "free", "team", "enterprise".
type Plan struct {
	Name string `json:"name"`
}

// beneath is the path of an organization, or of what is named under it.
func beneath(org string, under ...string) []string {
	return append([]string{"orgs", org}, under...)
}

// Organization returns the organization's settings. The error of an
// account that is no organization matches fragglerock.ErrNotFound.
func (r *Reader) Organization(ctx context.Context, org string) (*Organization, error) {
	return get[Organization](ctx, r.reads, beneath(org))
}

// OrganizationChange is what changes in an organization's settings: a
// setting that is nil is left as it is.
type OrganizationChange struct {
	// DefaultRepositoryPermission is what every member may in every
	// repository: "read", "write", "admin" or "none".
	DefaultRepositoryPermission        *string `json:"default_repository_permission,omitzero"`
	MembersCanCreateRepositories       *bool   `json:"members_can_create_repositories,omitzero"`
	MembersCanCreatePublicRepositories *bool   `json:"members_can_create_public_repositories,omitzero"`
	MembersCanForkPrivateRepositories  *bool   `json:"members_can_fork_private_repositories,omitzero"`
	MembersCanCreatePublicPages        *bool   `json:"members_can_create_public_pages,omitzero"`
	WebCommitSignoffRequired           *bool   `json:"web_commit_signoff_required,omitzero"`
}

// UpdateOrganization changes the settings the change names, and no other.
func (w *Writer) UpdateOrganization(ctx context.Context, org string, change OrganizationChange) error {
	return w.write(ctx, http.MethodPatch, beneath(org), change, nil)
}

// OrganizationOwners returns the organization's owners, of the members
// the token may see: every one of them to a member, and to another the
// ones whose membership is public.
func (r *Reader) OrganizationOwners(ctx context.Context, org string) ([]User, error) {
	return list[User](ctx, r.reads, beneath(org, "members"), url.Values{"role": {"admin"}}, "")
}

// OrganizationRepositories returns the organization's repositories the
// token may see, the archived ones included, each with what GitHub gives
// of one in a list: the merge settings it leaves out are nil, whatever
// the token may, and SecurityAndAnalysis is but to an owner.
func (r *Reader) OrganizationRepositories(ctx context.Context, org string) ([]Repository, error) {
	return list[Repository](ctx, r.reads, beneath(org, "repos"), url.Values{"type": {"all"}}, "")
}

// OrganizationActionsPermissions is in which of an organization's
// repositories GitHub Actions runs, "all", "none" or "selected", and
// which actions may: "all", "local_only" or "selected". A write sends
// no AllowedActions that is "".
type OrganizationActionsPermissions struct {
	EnabledRepositories string `json:"enabled_repositories"`
	AllowedActions      string `json:"allowed_actions,omitzero"`
	// SHAPinningRequired is nil when GitHub does not say, and a write
	// leaves the setting as it is when it is nil.
	SHAPinningRequired *bool `json:"sha_pinning_required,omitzero"`
}

// OrganizationActionsPermissions returns where GitHub Actions runs in the
// organization, and which actions may.
func (r *Reader) OrganizationActionsPermissions(
	ctx context.Context, org string,
) (*OrganizationActionsPermissions, error) {
	return get[OrganizationActionsPermissions](ctx, r.reads, beneath(org, "actions", "permissions"))
}

// OrganizationWorkflowPermissions returns what a workflow's token may by
// default in the organization's repositories.
func (r *Reader) OrganizationWorkflowPermissions(ctx context.Context, org string) (*WorkflowPermissions, error) {
	return get[WorkflowPermissions](ctx, r.reads, beneath(org, "actions", "permissions", "workflow"))
}

// OrganizationSelectedActions returns which actions may run in the
// organization. GitHub refuses the question, with a 409, of an
// organization whose allowed actions are not "selected".
func (r *Reader) OrganizationSelectedActions(ctx context.Context, org string) (*SelectedActions, error) {
	return get[SelectedActions](ctx, r.reads, beneath(org, "actions", "permissions", "selected-actions"))
}

// OrganizationForkApproval returns which contributors' pull requests from
// a fork wait for an approval in the organization's repositories, as
// [Reader.ForkApproval] does for one.
func (r *Reader) OrganizationForkApproval(ctx context.Context, org string) (string, error) {
	return approvalPolicy(ctx, r, beneath(org, "actions", "permissions", "fork-pr-contributor-approval"))
}

// Runner is a self-hosted runner.
type Runner struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// OrganizationRunners returns the organization's self-hosted runners.
func (r *Reader) OrganizationRunners(ctx context.Context, org string) ([]Runner, error) {
	return list[Runner](ctx, r.reads, beneath(org, "actions", "runners"), nil, "runners")
}

// OrganizationSecrets returns the organization's secrets for GitHub
// Actions.
func (r *Reader) OrganizationSecrets(ctx context.Context, org string) ([]Secret, error) {
	return list[Secret](ctx, r.reads, beneath(org, "actions", "secrets"), nil, "secrets")
}

// OrganizationHooks returns the organization's webhooks.
func (r *Reader) OrganizationHooks(ctx context.Context, org string) ([]Hook, error) {
	return list[Hook](ctx, r.reads, beneath(org, "hooks"), nil, "")
}

// Installation is a GitHub App installed in an organization.
type Installation struct {
	ID      int64  `json:"id"`
	AppSlug string `json:"app_slug"`
}

// Installations returns the GitHub Apps installed in the organization.
func (r *Reader) Installations(ctx context.Context, org string) ([]Installation, error) {
	return list[Installation](ctx, r.reads, beneath(org, "installations"), nil, "installations")
}

// TokenGrant is a fine-grained personal access token that has access to
// an organization's resources.
type TokenGrant struct {
	ID        int64  `json:"id"`
	TokenName string `json:"token_name"`
	// Owner is whose token it is.
	Owner User `json:"owner"`
}

// PersonalAccessTokens returns the fine-grained personal access tokens
// that have access to the organization's resources. GitHub answers it to
// a GitHub App only.
func (r *Reader) PersonalAccessTokens(ctx context.Context, org string) ([]TokenGrant, error) {
	return list[TokenGrant](ctx, r.reads, beneath(org, "personal-access-tokens"), nil, "")
}

// SecurityConfiguration is a code security configuration: a set of
// security settings an organization applies to repositories. Each
// setting is "enabled", "disabled" or "not_set".
type SecurityConfiguration struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// TargetType is whose the configuration is: "global" for GitHub's
	// own, "organization" or "enterprise".
	TargetType string `json:"target_type"`
	// Enforcement is "enforced" when a repository cannot change what the
	// configuration sets, "enterprise_enforced" when its enterprise made
	// it so, and else "unenforced".
	Enforcement string `json:"enforcement"`
	// AdvancedSecurity is "enabled", "disabled", "code_security" or
	// "secret_protection".
	AdvancedSecurity              string `json:"advanced_security"`
	DependencyGraph               string `json:"dependency_graph"`
	DependabotAlerts              string `json:"dependabot_alerts"`
	DependabotSecurityUpdates     string `json:"dependabot_security_updates"`
	SecretScanning                string `json:"secret_scanning"`
	SecretScanningPushProtection  string `json:"secret_scanning_push_protection"`
	PrivateVulnerabilityReporting string `json:"private_vulnerability_reporting"`
	CodeScanningDefaultSetup      string `json:"code_scanning_default_setup"`
}

// SecurityConfigurationDefault is a configuration an organization applies
// to its new repositories, and to which of them: "public",
// "private_and_internal" or "all".
type SecurityConfigurationDefault struct {
	DefaultForNewRepos string                `json:"default_for_new_repos"`
	Configuration      SecurityConfiguration `json:"configuration"`
}

// SecurityConfigurations returns the code security configurations the
// organization can apply, GitHub's own included.
func (r *Reader) SecurityConfigurations(ctx context.Context, org string) ([]SecurityConfiguration, error) {
	return list[SecurityConfiguration](ctx, r.reads, beneath(org, "code-security", "configurations"), nil, "")
}

// SecurityConfigurationDefaults returns the code security configurations
// the organization applies to its new repositories.
func (r *Reader) SecurityConfigurationDefaults(
	ctx context.Context, org string,
) ([]SecurityConfigurationDefault, error) {
	defaults, err := get[[]SecurityConfigurationDefault](
		ctx, r.reads, beneath(org, "code-security", "configurations", "defaults"),
	)
	if err != nil {
		return nil, err
	}

	return *defaults, nil
}

// SetOrganizationActionsPermissions sets where GitHub Actions runs in the
// organization, and which actions may.
func (w *Writer) SetOrganizationActionsPermissions(
	ctx context.Context, org string, permissions OrganizationActionsPermissions,
) error {
	return w.write(ctx, http.MethodPut, beneath(org, "actions", "permissions"), permissions, nil)
}

// SetOrganizationWorkflowPermissions sets what a workflow's token may by
// default in the organization's repositories.
func (w *Writer) SetOrganizationWorkflowPermissions(
	ctx context.Context, org string, permissions WorkflowPermissions,
) error {
	return w.write(ctx, http.MethodPut, beneath(org, "actions", "permissions", "workflow"), permissions, nil)
}

// SetOrganizationSelectedActions sets which actions may run in the
// organization, whose allowed actions are "selected".
func (w *Writer) SetOrganizationSelectedActions(ctx context.Context, org string, selected SelectedActions) error {
	selected.PatternsAllowed = call.Listed(selected.PatternsAllowed)

	return w.write(ctx, http.MethodPut, beneath(org, "actions", "permissions", "selected-actions"), selected, nil)
}

// SetOrganizationForkApproval sets whose pull requests from a fork wait
// for an approval before their workflows run, as [Writer.SetForkApproval]
// does for one repository.
func (w *Writer) SetOrganizationForkApproval(ctx context.Context, org, policy string) error {
	return w.write(
		ctx, http.MethodPut, beneath(org, "actions", "permissions", "fork-pr-contributor-approval"),
		map[string]string{"approval_policy": policy}, nil,
	)
}

// SecurityConfigurationSettings is a code security configuration as it is
// written. A setting that is empty is not sent: GitHub gives a new
// configuration its default for it, and leaves a configuration that is
// updated the one it has. Name and Description are a new one's to have.
type SecurityConfigurationSettings struct {
	Name        string `json:"name,omitzero"`
	Description string `json:"description,omitzero"`
	// Enforcement is "enforced" or "unenforced".
	Enforcement string `json:"enforcement,omitzero"`
	// Each of these is "enabled", "disabled" or "not_set", and
	// AdvancedSecurity "code_security" or "secret_protection" as well.
	AdvancedSecurity              string `json:"advanced_security,omitzero"`
	DependencyGraph               string `json:"dependency_graph,omitzero"`
	DependabotAlerts              string `json:"dependabot_alerts,omitzero"`
	DependabotSecurityUpdates     string `json:"dependabot_security_updates,omitzero"`
	SecretScanning                string `json:"secret_scanning,omitzero"`
	SecretScanningPushProtection  string `json:"secret_scanning_push_protection,omitzero"`
	PrivateVulnerabilityReporting string `json:"private_vulnerability_reporting,omitzero"`
	CodeScanningDefaultSetup      string `json:"code_scanning_default_setup,omitzero"`
}

// CreateSecurityConfiguration makes a code security configuration of the
// organization, and returns it as GitHub made it, with its ID. GitHub
// does not hold a configuration's name to be the only one of it.
func (w *Writer) CreateSecurityConfiguration(
	ctx context.Context, org string, settings SecurityConfigurationSettings,
) (*SecurityConfiguration, error) {
	var made SecurityConfiguration

	err := w.write(ctx, http.MethodPost, beneath(org, "code-security", "configurations"), settings, &made)
	if err != nil {
		return nil, err
	}

	return &made, nil
}

// UpdateSecurityConfiguration changes the settings of a configuration
// that the change names, and no other.
func (w *Writer) UpdateSecurityConfiguration(
	ctx context.Context, org string, id int64, change SecurityConfigurationSettings,
) error {
	return w.write(
		ctx, http.MethodPatch, beneath(org, "code-security", "configurations", strconv.FormatInt(id, 10)),
		change, nil,
	)
}

// SetSecurityConfigurationDefault makes the configuration the one the
// organization applies to its new repositories: to "all" of them, to the
// "public" ones, to the "private_and_internal" ones, or to "none".
func (w *Writer) SetSecurityConfigurationDefault(ctx context.Context, org string, id int64, repositories string) error {
	return w.write(
		ctx, http.MethodPut,
		beneath(org, "code-security", "configurations", strconv.FormatInt(id, 10), "defaults"),
		map[string]string{"default_for_new_repos": repositories}, nil,
	)
}
