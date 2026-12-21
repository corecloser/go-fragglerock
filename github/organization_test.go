package github_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/github"
)

func organizationReads() map[string]read {
	workflow := `{"default_workflow_permissions": "write", "can_approve_pull_request_reviews": false}`
	configuration := `{
		"id": 17, "target_type": "organization", "name": "baseline", "description": "What every repository has",
		"advanced_security": "disabled", "dependency_graph": "enabled", "dependabot_alerts": "enabled",
		"dependabot_security_updates": "not_set", "code_scanning_default_setup": "enabled",
		"secret_scanning": "enabled", "secret_scanning_push_protection": "enabled",
		"secret_scanning_validity_checks": "disabled", "private_vulnerability_reporting": "enabled",
		"enforcement": "enforced", "url": "https://api.github.com/orgs/octo/code-security/configurations/17"
	}`
	baseline := github.SecurityConfiguration{
		ID: 17, Name: "baseline", Description: "What every repository has", TargetType: "organization",
		Enforcement: "enforced", AdvancedSecurity: "disabled", DependencyGraph: "enabled",
		DependabotAlerts: "enabled", DependabotSecurityUpdates: "not_set", SecretScanning: "enabled",
		SecretScanningPushProtection: "enabled", PrivateVulnerabilityReporting: "enabled",
		CodeScanningDefaultSetup: "enabled",
	}

	return map[string]read{
		"an organization, to an owner": {
			path: "/orgs/octo",
			body: `{
				"login": "octo", "id": 368692064, "description": "Greetings", "type": "Organization",
				"plan": {"name": "team", "space": 976562499, "private_repos": 10000, "filled_seats": 2, "seats": 5},
				"two_factor_requirement_enabled": true, "default_repository_permission": "read",
				"members_can_create_repositories": true, "members_can_create_public_repositories": false,
				"members_can_fork_private_repositories": false, "members_can_change_repo_visibility": false,
				"members_can_delete_repositories": false, "members_can_create_public_pages": true,
				"web_commit_signoff_required": true
			}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Organization(ctx, "octo")
			},
			want: &github.Organization{
				Login: "octo", ID: 368692064, Description: "Greetings", Plan: &github.Plan{Name: "team"},
				TwoFactorRequirementEnabled: new(true), DefaultRepositoryPermission: "read",
				MembersCanCreateRepositories:       new(true),
				MembersCanCreatePublicRepositories: new(false), MembersCanForkPrivateRepositories: new(false),
				MembersCanChangeRepoVisibility: new(false), MembersCanDeleteRepositories: new(false),
				MembersCanCreatePublicPages: new(true), WebCommitSignoffRequired: new(true),
			},
		},
		"an organization, to a member that is no owner": {
			path: "/orgs/octo",
			body: `{
				"login": "octo", "id": 368692064, "description": null,
				"plan": {"name": "free", "space": 976562499, "private_repos": 10000},
				"two_factor_requirement_enabled": null, "default_repository_permission": null,
				"members_can_create_public_repositories": false, "members_can_fork_private_repositories": false,
				"members_can_change_repo_visibility": false, "members_can_delete_repositories": false,
				"members_can_create_public_pages": false, "web_commit_signoff_required": true
			}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Organization(ctx, "octo")
			},
			want: &github.Organization{
				Login: "octo", ID: 368692064, Plan: &github.Plan{Name: "free"},
				MembersCanCreatePublicRepositories: new(false), MembersCanForkPrivateRepositories: new(false),
				MembersCanChangeRepoVisibility: new(false), MembersCanDeleteRepositories: new(false),
				MembersCanCreatePublicPages: new(false), WebCommitSignoffRequired: new(true),
			},
		},
		"an organization, to a token of no member": {
			path: "/orgs/octo",
			body: `{"login": "octo", "id": 368692064, "description": "Greetings", "type": "Organization"}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Organization(ctx, "octo")
			},
			want: &github.Organization{Login: "octo", ID: 368692064, Description: "Greetings"},
		},
		"an organization's owners": {
			path:  "/orgs/octo/members",
			query: "per_page=100&role=admin",
			body:  `[{"login": "mona", "id": 7, "type": "User"}, {"login": "hubot", "id": 9, "type": "Bot"}]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OrganizationOwners(ctx, "octo")
			},
			want: []github.User{{Login: "mona", ID: 7}, {Login: "hubot", ID: 9}},
		},
		"an organization's repositories": {
			path:  "/orgs/octo/repos",
			query: "per_page=100&type=all",
			body: `[
				{"id": 1, "name": "hello", "full_name": "octo/hello", "private": false, "archived": false,
				 "default_branch": "main", "delete_branch_on_merge": false,
				 "permissions": {"admin": true, "push": true, "pull": true}},
				{"id": 2, "name": "old", "full_name": "octo/old", "private": true, "archived": true,
				 "default_branch": "master"}
			]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OrganizationRepositories(ctx, "octo")
			},
			want: []github.Repository{
				{
					Name: "hello", FullName: "octo/hello", DefaultBranch: "main",
					// No other merge setting, to a token that may administer.
					DeleteBranchOnMerge: new(false),
					Permissions:         &github.Permissions{Pull: true, Push: true, Admin: true},
				},
				{Name: "old", FullName: "octo/old", DefaultBranch: "master", Private: true, Archived: true},
			},
		},
		"where Actions runs in an organization": {
			path: "/orgs/octo/actions/permissions",
			body: `{"enabled_repositories": "selected", "allowed_actions": "selected", "sha_pinning_required": true,
				"selected_repositories_url": "https://api.github.com/orgs/octo/actions/permissions/repositories"}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OrganizationActionsPermissions(ctx, "octo")
			},
			want: &github.OrganizationActionsPermissions{
				EnabledRepositories: "selected", AllowedActions: "selected", SHAPinningRequired: new(true),
			},
		},
		"what a workflow's token may in an organization": {
			path: "/orgs/octo/actions/permissions/workflow",
			body: workflow,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OrganizationWorkflowPermissions(ctx, "octo")
			},
			want: &github.WorkflowPermissions{DefaultWorkflowPermissions: "write"},
		},
		"which actions may run in an organization": {
			path: "/orgs/octo/actions/permissions/selected-actions",
			body: `{"github_owned_allowed": true, "verified_allowed": false, "patterns_allowed": ["octo/*"]}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OrganizationSelectedActions(ctx, "octo")
			},
			want: &github.SelectedActions{GitHubOwnedAllowed: true, PatternsAllowed: []string{"octo/*"}},
		},
		"whose fork waits for an approval in an organization": {
			path: "/orgs/octo/actions/permissions/fork-pr-contributor-approval",
			body: `{"approval_policy": "first_time_contributors"}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OrganizationForkApproval(ctx, "octo")
			},
			want: "first_time_contributors",
		},
		"an organization's runners": {
			path:  "/orgs/octo/actions/runners",
			query: "per_page=100",
			body: `{"total_count": 1, "runners": [
				{"id": 23, "name": "builder", "os": "linux", "status": "online", "busy": false, "labels": []}]}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OrganizationRunners(ctx, "octo")
			},
			want: []github.Runner{{ID: 23, Name: "builder"}},
		},
		"an organization's secrets": {
			path:  "/orgs/octo/actions/secrets",
			query: "per_page=100",
			body:  `{"total_count": 1, "secrets": [{"name": "RELEASE_KEY", "visibility": "selected"}]}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OrganizationSecrets(ctx, "octo")
			},
			want: []github.Secret{{Name: "RELEASE_KEY"}},
		},
		"an organization's webhooks": {
			path:  "/orgs/octo/hooks",
			query: "per_page=100",
			body: `[{"id": 1, "name": "web", "active": true,
				"config": {"url": "https://example.org/a", "insecure_ssl": "1", "secret": "********"}}]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OrganizationHooks(ctx, "octo")
			},
			want: []github.Hook{
				{
					ID:     1,
					Config: github.HookConfig{URL: "https://example.org/a", Secret: "********", InsecureSSL: new(true)},
				},
			},
		},
		"the apps installed": {
			path:  "/orgs/octo/installations",
			query: "per_page=100",
			body: `{"total_count": 2, "installations": [
				{"id": 25381, "app_id": 2740, "app_slug": "renovate", "target_type": "Organization"},
				{"id": 25382, "app_id": 2741, "app_slug": "codecov", "target_type": "Organization"}]}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Installations(ctx, "octo")
			},
			want: []github.Installation{{ID: 25381, AppSlug: "renovate"}, {ID: 25382, AppSlug: "codecov"}},
		},
		"the tokens with access": {
			path:  "/orgs/octo/personal-access-tokens",
			query: "per_page=100",
			body: `[{"id": 25381, "token_name": "release", "repository_selection": "subset",
				"owner": {"login": "mona", "id": 7, "type": "User"}, "permissions": {"repository": {"contents": "write"}}}]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.PersonalAccessTokens(ctx, "octo")
			},
			want: []github.TokenGrant{{ID: 25381, TokenName: "release", Owner: github.User{Login: "mona", ID: 7}}},
		},
		"the security configurations": {
			path:  "/orgs/octo/code-security/configurations",
			query: "per_page=100",
			body:  `[` + configuration + `, {"id": 3, "target_type": "global", "name": "GitHub recommended", "description": null}]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.SecurityConfigurations(ctx, "octo")
			},
			want: []github.SecurityConfiguration{baseline, {ID: 3, Name: "GitHub recommended", TargetType: "global"}},
		},
		"the security configurations of new repositories": {
			path: "/orgs/octo/code-security/configurations/defaults",
			body: `[{"default_for_new_repos": "all", "configuration": ` + configuration + `}]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.SecurityConfigurationDefaults(ctx, "octo")
			},
			want: []github.SecurityConfigurationDefault{{DefaultForNewRepos: "all", Configuration: baseline}},
		},
		"no security configuration of new repositories": {
			path: "/orgs/octo/code-security/configurations/defaults",
			body: `[]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.SecurityConfigurationDefaults(ctx, "octo")
			},
			want: []github.SecurityConfigurationDefault{},
		},
		"an organization's teams": {
			path:  "/orgs/octo/teams",
			query: "per_page=100",
			body: `[{"id": 1, "name": "Agents", "slug": "agents", "privacy": "closed"},
				{"id": 2, "name": "The Owners", "slug": "the-owners", "privacy": "secret"}]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OrganizationTeams(ctx, "octo")
			},
			want: []github.Team{{Slug: "agents", Name: "Agents"}, {Slug: "the-owners", Name: "The Owners"}},
		},
		"a team's members": {
			path:  "/orgs/octo/teams/agents/members",
			query: "per_page=100",
			body:  `[{"login": "hubot", "id": 9, "type": "Bot"}]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.TeamMembers(ctx, "octo", "agents")
			},
			want: []github.User{{Login: "hubot", ID: 9}},
		},
		"a team's repositories": {
			path:  "/orgs/octo/teams/agents/repos",
			query: "per_page=100",
			body: `[{"id": 1, "name": "hello", "full_name": "octo/hello", "role_name": "write", "archived": false,
				 "permissions": {"admin": false, "maintain": false, "push": true, "triage": true, "pull": true}},
				{"id": 2, "name": "old", "full_name": "octo/old", "role_name": "read", "archived": true}]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.TeamRepositories(ctx, "octo", "agents")
			},
			want: []github.TeamRepository{
				{Name: "hello", RoleName: "write"}, {Name: "old", RoleName: "read", Archived: true},
			},
		},
		"an account": {
			path: "/users/octo",
			body: `{"login": "octo", "id": 368692064, "type": "Organization", "site_admin": false}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.User(ctx, "octo")
			},
			want: &github.User{Login: "octo", ID: 368692064},
		},
		"the account the token is of": {
			path: "/user",
			body: `{"login": "hubot", "id": 9, "type": "User", "two_factor_authentication": true}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.AuthenticatedUser(ctx)
			},
			want: &github.User{Login: "hubot", ID: 9},
		},
	}
}

// An organization, a team and a login are each one name of the path: one
// that would make the request another path's is refused, and nothing is
// sent.
func TestAnOrganizationIsOneStepOfThePath(t *testing.T) {
	t.Parallel()

	reader, came := answering(t, nil)
	ctx := t.Context()

	for name, ask := range map[string]func() error{
		"no organization": func() error { _, err := reader.Organization(ctx, ""); return err },
		"an organization with a slash": func() error {
			_, err := reader.OrganizationHooks(ctx, "octo/teams")

			return err
		},
		"an organization that steps up": func() error {
			_, err := reader.OrganizationRepositories(ctx, "..")

			return err
		},
		"no team": func() error { _, err := reader.TeamMembers(ctx, "octo", ""); return err },
		"a team with a slash": func() error {
			_, err := reader.TeamRepositories(ctx, "octo", "agents/members")

			return err
		},
		"no login":              func() error { _, err := reader.User(ctx, ""); return err },
		"a login that steps up": func() error { _, err := reader.User(ctx, ".."); return err },
		"a login with a slash":  func() error { _, err := reader.User(ctx, "octo/repos"); return err },
	} {
		if err := ask(); !errors.Is(err, fragglerock.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}

	if asked := came(); len(asked) != 0 {
		t.Errorf("%d requests were sent: %+v", len(asked), asked)
	}
}

// The list of the defaults is an array GitHub does not page: it is asked
// for once, with no paging.
func TestTheDefaultsAreAskedForOnce(t *testing.T) {
	t.Parallel()

	reader, came := answering(t, map[string]answer{
		"/orgs/octo/code-security/configurations/defaults": {body: `[]`},
	})

	defaults, err := reader.SecurityConfigurationDefaults(t.Context(), "octo")
	if err != nil || !reflect.DeepEqual(defaults, []github.SecurityConfigurationDefault{}) {
		t.Fatalf("%+v, %v", defaults, err)
	}

	if asked := came(); len(asked) != 1 || asked[0].query != "" {
		t.Errorf("asked %+v", asked)
	}
}
