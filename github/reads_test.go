package github_test

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"testing"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/github"
)

// read is one read: where GitHub documents it, an answer of the shape
// GitHub documents for it, which holds more than is read, and what the
// read makes of that answer.
type read struct {
	path  string
	query string
	body  string
	ask   func(ctx context.Context, reader *github.Reader) (any, error)
	want  any
}

// everyRead is the reads of a repository with those of an organization,
// of a team and of an account.
func everyRead() map[string]read {
	every := reads()
	maps.Copy(every, organizationReads())
	maps.Copy(every, pullReads())

	return every
}

func reads() map[string]read {
	return map[string]read{
		"a repository": {
			path: "/repos/octo/hello",
			body: `{
				"id": 1296269, "name": "hello", "full_name": "octo/hello", "private": true, "archived": true,
				"owner": {"login": "octo", "id": 1},
				"description": "A greeting", "homepage": "https://example.org", "default_branch": "main",
				"ssh_url": "git@github.com:octo/hello.git", "topics": ["go", "greeting"],
				"has_issues": true, "has_wiki": true, "has_projects": true, "has_discussions": true,
				"permissions": {"admin": true, "maintain": true, "push": true, "triage": true, "pull": true},
				"allow_merge_commit": true, "allow_squash_merge": true, "allow_rebase_merge": true,
				"allow_auto_merge": true, "allow_update_branch": true, "allow_forking": true,
				"delete_branch_on_merge": true, "web_commit_signoff_required": true,
				"squash_merge_commit_title": "PR_TITLE", "squash_merge_commit_message": "PR_BODY",
				"security_and_analysis": {
					"secret_scanning": {"status": "enabled"},
					"secret_scanning_push_protection": {"status": "disabled"},
					"dependabot_security_updates": {"status": "enabled"}
				}
			}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Repository(ctx, "octo", "hello")
			},
			want: &github.Repository{
				Name:           "hello",
				FullName:       "octo/hello",
				Description:    "A greeting",
				Homepage:       "https://example.org",
				DefaultBranch:  "main",
				SSHURL:         "git@github.com:octo/hello.git",
				Topics:         []string{"go", "greeting"},
				Private:        true,
				Archived:       true,
				HasIssues:      true,
				HasWiki:        true,
				HasProjects:    true,
				HasDiscussions: true,
				Permissions: &github.Permissions{
					Pull:     true,
					Triage:   true,
					Push:     true,
					Maintain: true,
					Admin:    true,
				},
				AllowMergeCommit:         new(true),
				AllowSquashMerge:         new(true),
				AllowRebaseMerge:         new(true),
				AllowAutoMerge:           new(true),
				AllowUpdateBranch:        new(true),
				AllowForking:             true,
				DeleteBranchOnMerge:      new(true),
				WebCommitSignoffRequired: true,
				SquashMergeCommitTitle:   "PR_TITLE",
				SquashMergeCommitMessage: "PR_BODY",
				SecurityAndAnalysis: &github.SecurityAndAnalysis{
					SecretScanning:               &github.Feature{Status: "enabled"},
					SecretScanningPushProtection: &github.Feature{Status: "disabled"},
				},
			},
		},
		"a repository whose merge settings are off": {
			path: "/repos/octo/hello",
			body: `{
				"name": "hello", "full_name": "octo/hello", "default_branch": "main", "topics": [],
				"allow_merge_commit": false, "allow_squash_merge": false, "allow_rebase_merge": false,
				"allow_auto_merge": false, "allow_update_branch": false, "delete_branch_on_merge": false,
				"permissions": {"admin": false, "maintain": false, "push": true, "triage": true, "pull": true}
			}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Repository(ctx, "octo", "hello")
			},
			want: &github.Repository{
				Name: "hello", FullName: "octo/hello", DefaultBranch: "main", Topics: []string{},
				AllowMergeCommit: new(false), AllowSquashMerge: new(false), AllowRebaseMerge: new(false),
				AllowAutoMerge: new(false), AllowUpdateBranch: new(false), DeleteBranchOnMerge: new(false),
				Permissions: &github.Permissions{Pull: true, Triage: true, Push: true},
			},
		},
		"a repository, to a token that may only read it": {
			path: "/repos/octo/hello",
			body: `{
				"name": "hello", "full_name": "octo/hello", "description": null, "homepage": null,
				"default_branch": "main", "topics": [], "allow_forking": true, "web_commit_signoff_required": true,
				"permissions": {"admin": false, "maintain": false, "push": false, "triage": false, "pull": true}
			}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Repository(ctx, "octo", "hello")
			},
			want: &github.Repository{
				Name: "hello", FullName: "octo/hello", DefaultBranch: "main", Topics: []string{},
				AllowForking: true, WebCommitSignoffRequired: true,
				Permissions: &github.Permissions{Pull: true},
			},
		},
		"security updates, on": {
			path: "/repos/octo/hello/automated-security-fixes",
			body: `{"enabled": true, "paused": false}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.AutomatedSecurityFixes(ctx, "octo", "hello")
			},
			want: true,
		},
		"security updates, off": {
			path: "/repos/octo/hello/automated-security-fixes",
			body: `{"enabled": false, "paused": false}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.AutomatedSecurityFixes(ctx, "octo", "hello")
			},
			want: false,
		},
		"private reports, on": {
			path: "/repos/octo/hello/private-vulnerability-reporting",
			body: `{"enabled": true}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.PrivateVulnerabilityReporting(ctx, "octo", "hello")
			},
			want: true,
		},
		"private reports, off": {
			path: "/repos/octo/hello/private-vulnerability-reporting",
			body: `{"enabled": false}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.PrivateVulnerabilityReporting(ctx, "octo", "hello")
			},
			want: false,
		},
		"a branch whose name has slashes": {
			path: "/repos/octo/hello/branches/release/1.0",
			body: `{
				"name": "release/1.0", "commit": {"sha": "7fd1a60b01f91b314f59955a4e4d4e80d8edf11d"},
				"protected": true, "protection": {"enabled": true, "required_status_checks": {"contexts": []}},
				"protection_url": "https://api.github.com/repos/octo/hello/branches/release/1.0/protection"
			}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Branch(ctx, "octo", "hello", "release/1.0")
			},
			want: &github.Branch{
				Name: "release/1.0", Protected: true, Protection: github.BranchProtection{Enabled: true},
			},
		},
		"open issues of one creator": {
			path:  "/repos/octo/hello/issues",
			query: "creator=app%2Frenovate&per_page=100&state=open",
			body: `[
				{"number": 12, "title": "Dependency Dashboard", "state": "open", "user": {"login": "renovate[bot]"}},
				{"number": 14, "title": "Update dependency go to v1.27.1", "state": "open",
				 "pull_request": {"url": "https://api.github.com/repos/octo/hello/pulls/14",
				                  "html_url": "https://github.com/octo/hello/pull/14"}}
			]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OpenIssues(ctx, "octo", "hello", "app/renovate")
			},
			want: []github.Issue{
				{Number: 12, Title: "Dependency Dashboard"},
				{
					Number: 14, Title: "Update dependency go to v1.27.1",
					PullRequest: &github.IssuePullRequest{HTMLURL: "https://github.com/octo/hello/pull/14"},
				},
			},
		},
		"open issues of anyone": {
			path:  "/repos/octo/hello/issues",
			query: "per_page=100&state=open",
			body:  `[]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OpenIssues(ctx, "octo", "hello", "")
			},
			want: []github.Issue(nil),
		},
		"whether Actions runs": {
			path: "/repos/octo/hello/actions/permissions",
			body: `{"enabled": true, "allowed_actions": "selected", "sha_pinning_required": true,
				"selected_actions_url": "https://api.github.com/repos/octo/hello/actions/permissions/selected-actions"}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.ActionsPermissions(ctx, "octo", "hello")
			},
			want: &github.ActionsPermissions{Enabled: true, AllowedActions: "selected", SHAPinningRequired: new(true)},
		},
		"what a workflow's token may": {
			path: "/repos/octo/hello/actions/permissions/workflow",
			body: `{"default_workflow_permissions": "read", "can_approve_pull_request_reviews": true}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.WorkflowPermissions(ctx, "octo", "hello")
			},
			want: &github.WorkflowPermissions{DefaultWorkflowPermissions: "read", CanApprovePullRequestReviews: true},
		},
		"which actions may run": {
			path: "/repos/octo/hello/actions/permissions/selected-actions",
			body: `{"github_owned_allowed": true, "verified_allowed": true, "patterns_allowed": ["octo/*", "docker/login-action@*"]}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.SelectedActions(ctx, "octo", "hello")
			},
			want: &github.SelectedActions{
				GitHubOwnedAllowed: true, VerifiedAllowed: true,
				PatternsAllowed: []string{"octo/*", "docker/login-action@*"},
			},
		},
		"whose fork waits for an approval": {
			path: "/repos/octo/hello/actions/permissions/fork-pr-contributor-approval",
			body: `{"approval_policy": "all_external_contributors"}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.ForkApproval(ctx, "octo", "hello")
			},
			want: "all_external_contributors",
		},
		"who may use its workflows": {
			path: "/repos/octo/hello/actions/permissions/access",
			body: `{"access_level": "organization"}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.ActionsAccess(ctx, "octo", "hello")
			},
			want: "organization",
		},
		"code scanning's default setup": {
			path: "/repos/octo/hello/code-scanning/default-setup",
			body: `{"state": "configured", "languages": ["go"], "query_suite": "default", "schedule": "weekly"}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.CodeScanningDefaultSetup(ctx, "octo", "hello")
			},
			want: &github.DefaultSetup{State: "configured"},
		},
		"the secrets": {
			path:  "/repos/octo/hello/actions/secrets",
			query: "per_page=100",
			body: `{"total_count": 2, "secrets": [
				{"name": "RELEASE_KEY", "created_at": "2026-01-10T10:59:22Z", "updated_at": "2026-01-10T11:11:11Z"},
				{"name": "SIGNING_KEY", "created_at": "2026-01-10T10:59:22Z", "updated_at": "2026-01-10T11:11:11Z"}
			]}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Secrets(ctx, "octo", "hello")
			},
			want: []github.Secret{{Name: "RELEASE_KEY"}, {Name: "SIGNING_KEY"}},
		},
		"the rulesets": {
			path:  "/repos/octo/hello/rulesets",
			query: "per_page=100",
			body: `[
				{"id": 42, "name": "main", "target": "branch", "source_type": "Repository", "source": "octo/hello",
				 "enforcement": "active"},
				{"id": 43, "name": "tags", "target": "tag", "source_type": "Organization", "source": "octo",
				 "enforcement": "evaluate"}
			]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Rulesets(ctx, "octo", "hello")
			},
			want: []github.Ruleset{
				{ID: 42, Name: "main", Target: "branch", Enforcement: "active"},
				{ID: 43, Name: "tags", Target: "tag", Enforcement: "evaluate"},
			},
		},
		"a ruleset": {
			path: "/repos/octo/hello/rulesets/42",
			body: `{
				"id": 42, "name": "main", "target": "branch", "enforcement": "active",
				"bypass_actors": [
					{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"},
					{"actor_id": null, "actor_type": "OrganizationAdmin", "bypass_mode": "pull_request"}
				],
				"conditions": {"ref_name": {"include": ["~DEFAULT_BRANCH"], "exclude": []}},
				"rules": [
					{"type": "deletion"},
					{"type": "pull_request", "parameters": {
						"required_approving_review_count": 0, "dismiss_stale_reviews_on_push": false,
						"require_code_owner_review": true, "allowed_merge_methods": ["merge", "squash"]}},
					{"type": "required_status_checks", "parameters": {
						"strict_required_status_checks_policy": true,
						"required_status_checks": [{"context": "lint", "integration_id": 15368}, {"context": "test"}]}}
				]
			}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Ruleset(ctx, "octo", "hello", 42)
			},
			want: &github.Ruleset{
				ID: 42, Name: "main", Target: "branch", Enforcement: "active",
				BypassActors: &[]github.BypassActor{
					{ActorID: new(int64(5)), ActorType: "RepositoryRole", BypassMode: "always"},
					{ActorType: "OrganizationAdmin", BypassMode: "pull_request"},
				},
				Conditions: &github.RulesetConditions{
					RefName: github.RefNames{Include: []string{"~DEFAULT_BRANCH"}, Exclude: []string{}},
				},
				Rules: []github.Rule{
					{Type: "deletion"},
					{Type: "pull_request", Parameters: &github.RuleParameters{
						RequiredApprovingReviewCount: new(0), DismissStaleReviewsOnPush: new(false),
						RequireCodeOwnerReview: new(true), AllowedMergeMethods: []string{"merge", "squash"},
					}},
					{Type: "required_status_checks", Parameters: &github.RuleParameters{
						StrictRequiredStatusChecksPolicy: new(true),
						RequiredStatusChecks: []github.StatusCheck{
							{Context: "lint", IntegrationID: new(int64(15368))}, {Context: "test"},
						},
					}},
				},
			},
		},
		"a ruleset nobody may bypass": {
			path: "/repos/octo/hello/rulesets/42",
			body: `{"id": 42, "name": "main", "target": "branch", "enforcement": "active", "bypass_actors": [], "rules": []}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Ruleset(ctx, "octo", "hello", 42)
			},
			want: &github.Ruleset{
				ID: 42, Name: "main", Target: "branch", Enforcement: "active",
				BypassActors: &[]github.BypassActor{}, Rules: []github.Rule{},
			},
		},
		"a ruleset, to a token that is not told who may bypass it": {
			path: "/repos/octo/hello/rulesets/42",
			body: `{"id": 42, "name": "main", "target": "branch", "enforcement": "active", "rules": [{"type": "deletion"}]}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Ruleset(ctx, "octo", "hello", 42)
			},
			want: &github.Ruleset{
				ID: 42, Name: "main", Target: "branch", Enforcement: "active", Rules: []github.Rule{{Type: "deletion"}},
			},
		},
		"a directory at a ref": {
			path:  "/repos/octo/hello/contents/.github/workflows",
			query: "ref=v1.2.3",
			body: `[
				{"type": "file", "size": 625, "name": "ci.yml", "path": ".github/workflows/ci.yml", "sha": "20a1"},
				{"type": "dir", "size": 0, "name": "shared", "path": ".github/workflows/shared", "sha": "a84d"}
			]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Directory(ctx, "octo", "hello", ".github/workflows", "v1.2.3")
			},
			want: []github.Entry{
				{Name: "ci.yml", Path: ".github/workflows/ci.yml", Type: "file"},
				{Name: "shared", Path: ".github/workflows/shared", Type: "dir"},
			},
		},
		"the root of the tree": {
			path: "/repos/octo/hello/contents",
			body: `[{"type": "file", "name": "go.mod", "path": "go.mod"}]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Directory(ctx, "octo", "hello", "", "")
			},
			want: []github.Entry{{Name: "go.mod", Path: "go.mod", Type: "file"}},
		},
		"the outside collaborators": {
			path:  "/repos/octo/hello/collaborators",
			query: "affiliation=outside&per_page=100",
			body: `[{"login": "mona", "id": 7, "role_name": "write", "type": "User",
				"permissions": {"pull": true, "triage": true, "push": true, "maintain": false, "admin": false}}]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OutsideCollaborators(ctx, "octo", "hello")
			},
			want: []github.Collaborator{{
				Login: "mona", RoleName: "write", Permissions: github.Permissions{Pull: true, Triage: true, Push: true},
			}},
		},
		"the teams": {
			path:  "/repos/octo/hello/teams",
			query: "per_page=100",
			body: `[{"id": 1, "name": "Agents", "slug": "agents", "permission": "push", "privacy": "closed"},
				{"id": 2, "name": "Owners", "slug": "owners", "permission": "admin", "privacy": "secret"}]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Teams(ctx, "octo", "hello")
			},
			want: []github.TeamGrant{{Slug: "agents", Permission: "push"}, {Slug: "owners", Permission: "admin"}},
		},
		"the webhooks": {
			path:  "/repos/octo/hello/hooks",
			query: "per_page=100",
			body: `[
				{"type": "Repository", "id": 1, "name": "web", "active": true,
				 "config": {"content_type": "json", "insecure_ssl": "0", "url": "https://example.org/a", "secret": "********"}},
				{"id": 2, "config": {"insecure_ssl": "1", "url": "https://example.org/b"}},
				{"id": 3, "config": {"insecure_ssl": 0, "url": "https://example.org/c"}},
				{"id": 4, "config": {"insecure_ssl": 1, "url": "https://example.org/d"}},
				{"id": 5, "config": {"url": "https://example.org/e"}},
				{"id": 6, "config": {"url": "https://example.org/f", "insecure_ssl": null}}
			]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Hooks(ctx, "octo", "hello")
			},
			want: []github.Hook{
				{ID: 1, Config: github.HookConfig{
					URL: "https://example.org/a", Secret: "********", InsecureSSL: new(false),
				}},
				{ID: 2, Config: github.HookConfig{URL: "https://example.org/b", InsecureSSL: new(true)}},
				{ID: 3, Config: github.HookConfig{URL: "https://example.org/c", InsecureSSL: new(false)}},
				{ID: 4, Config: github.HookConfig{URL: "https://example.org/d", InsecureSSL: new(true)}},
				{ID: 5, Config: github.HookConfig{URL: "https://example.org/e"}},
				{ID: 6, Config: github.HookConfig{URL: "https://example.org/f"}},
			},
		},
		"the deploy keys": {
			path:  "/repos/octo/hello/keys",
			query: "per_page=100",
			body: `[{"id": 1, "key": "ssh-ed25519 AAAA", "title": "release", "verified": true, "read_only": true},
				{"id": 2, "key": "ssh-ed25519 BBBB", "title": "mirror", "verified": true, "read_only": false}]`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.DeployKeys(ctx, "octo", "hello")
			},
			want: []github.DeployKey{{ID: 1, Title: "release", ReadOnly: true}, {ID: 2, Title: "mirror"}},
		},
		"the environments": {
			path:  "/repos/octo/hello/environments",
			query: "per_page=100",
			body: `{"total_count": 2, "environments": [
				{"id": 161088068, "name": "release", "can_admins_bypass": true,
				 "protection_rules": [
					{"id": 3736, "type": "wait_timer", "wait_timer": 30},
					{"id": 3755, "type": "required_reviewers", "prevent_self_review": true,
					 "reviewers": [{"type": "User", "reviewer": {"login": "octocat", "id": 1}},
					               {"type": "Team", "reviewer": {"slug": "owners", "id": 9}}]},
					{"id": 3756, "type": "branch_policy"}],
				 "deployment_branch_policy": {"protected_branches": false, "custom_branch_policies": true}},
				{"id": 161088069, "name": "preview", "can_admins_bypass": false, "protection_rules": [],
				 "deployment_branch_policy": null},
				{"id": 161088070, "name": "unsaid", "protection_rules": []}
			]}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Environments(ctx, "octo", "hello")
			},
			want: []github.Environment{
				{
					Name: "release", CanAdminsBypass: new(true),
					ProtectionRules: []github.ProtectionRule{
						{Type: "wait_timer", WaitTimer: 30},
						{Type: "required_reviewers", PreventSelfReview: true, Reviewers: []github.Reviewer{
							{Type: "User", Reviewer: github.ReviewerIdentity{ID: 1}},
							{Type: "Team", Reviewer: github.ReviewerIdentity{ID: 9}},
						}},
						{Type: "branch_policy"},
					},
					DeploymentBranchPolicy: &github.DeploymentBranchPolicy{CustomBranchPolicies: true},
				},
				{Name: "preview", CanAdminsBypass: new(false), ProtectionRules: []github.ProtectionRule{}},
				{Name: "unsaid", ProtectionRules: []github.ProtectionRule{}},
			},
		},
		"an environment's secrets": {
			path:  "/repos/octo/hello/environments/release/secrets",
			query: "per_page=100",
			body:  `{"total_count": 1, "secrets": [{"name": "RELEASE_KEY", "created_at": "2026-01-10T10:59:22Z"}]}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.EnvironmentSecrets(ctx, "octo", "hello", "release")
			},
			want: []github.Secret{{Name: "RELEASE_KEY"}},
		},
		"what may deploy to an environment": {
			path:  "/repos/octo/hello/environments/release/deployment-branch-policies",
			query: "per_page=100",
			body: `{"total_count": 2, "branch_policies": [
				{"id": 361471, "node_id": "MDE2", "name": "release/*", "type": "branch"},
				{"id": 361472, "node_id": "MDE3", "name": "v*", "type": "tag"}]}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.DeploymentBranchPolicies(ctx, "octo", "hello", "release")
			},
			want: []github.BranchPolicy{
				{ID: 361471, Name: "release/*", Type: "branch"}, {ID: 361472, Name: "v*", Type: "tag"},
			},
		},
	}
}

// Each read asks the one path GitHub documents for it, with the query it
// documents and no other, and makes of the documented answer what its
// type says.
func TestEachReadAsksItsPathAndReadsItsAnswer(t *testing.T) {
	t.Parallel()

	for name, test := range everyRead() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			reader, came := answering(t, map[string]answer{test.path: {body: test.body}})

			got, err := test.ask(t.Context(), reader)
			if err != nil {
				t.Fatal(err)
			}

			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("read\n%#v\nwant\n%#v", got, test.want)
			}

			// One request: a second may be answered otherwise than the
			// first was.
			if asked := came(); len(asked) != 1 {
				t.Errorf("asked %d times, want once", len(asked))
			}

			for _, asked := range came() {
				if asked.method != http.MethodGet || asked.path != test.path || asked.query != test.query {
					t.Errorf(
						"asked %s %s ?%s, want GET %s ?%s",
						asked.method,
						asked.path,
						asked.query,
						test.path,
						test.query,
					)
				}
			}
		})
	}
}

// What a read is refused with is the refusal, of the path it asked: a
// repository that is not there, or that the token may not see, is
// ErrNotFound for every read that has an answer to give.
func TestEachReadReturnsItsRefusal(t *testing.T) {
	t.Parallel()

	notFound := map[string]any{
		"/repos/octo/hello/subscription": github.Subscription{},
	}

	for name, test := range everyRead() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for status, sentinel := range map[int]error{
				http.StatusNotFound:            fragglerock.ErrNotFound,
				http.StatusUnauthorized:        fragglerock.ErrUnauthorized,
				http.StatusInternalServerError: nil,
			} {
				reader, _ := answering(t, map[string]answer{
					test.path: {status: status, body: `{"message":"no"}`},
				})

				// An account has no subscription where GitHub answers a
				// 404: that one is no refusal.
				got, err := test.ask(t.Context(), reader)
				if none, answered := notFound[test.path]; answered && status == http.StatusNotFound {
					if err != nil || got != none {
						t.Errorf("a 404: %v, %v; want %v", got, err, none)
					}

					continue
				}

				var refusal *fragglerock.Error
				if !errors.As(err, &refusal) || refusal.Status != status || "/"+refusal.Path != test.path {
					t.Fatalf("a %d: err = %v, want the refusal of %s", status, err, test.path)
				}

				if sentinel != nil && !errors.Is(err, sentinel) {
					t.Errorf("a %d: err = %v, want %v", status, err, sentinel)
				}

				if value := reflect.ValueOf(got); value.IsValid() && !value.IsZero() {
					t.Errorf("a %d: read %#v with the refusal", status, got)
				}
			}
		})
	}
}

// A success that is JSON's null is no answer GitHub documents for a read,
// with space around it or without: it is ErrUnexpected, and nothing is
// read of it.
func TestEachReadRefusesAnAnswerThatIsNull(t *testing.T) {
	t.Parallel()

	for name, test := range everyRead() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for _, body := range []string{"null", " \tnull\r\n"} {
				reader, _ := answering(t, map[string]answer{test.path: {body: body}})

				got, err := test.ask(t.Context(), reader)
				if !errors.Is(err, fragglerock.ErrUnexpected) {
					t.Errorf("%q: err = %v, want ErrUnexpected", body, err)
				}

				if value := reflect.ValueOf(got); value.IsValid() && !value.IsZero() {
					t.Errorf("%q: read %#v of it", body, got)
				}
			}
		})
	}
}

// What GitHub says by the status alone is read from it: a success is a
// yes, a 404 a no, and any other refusal an error.
func TestWhatGitHubSaysByTheStatusAlone(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		path string
		ask  func(ctx context.Context, reader *github.Reader) (bool, error)
	}{
		"alerts": {
			"/repos/octo/hello/vulnerability-alerts",
			func(ctx context.Context, reader *github.Reader) (bool, error) {
				return reader.VulnerabilityAlerts(ctx, "octo", "hello")
			},
		},
		"a site": {
			"/repos/octo/hello/pages",
			func(ctx context.Context, reader *github.Reader) (bool, error) {
				return reader.Pages(ctx, "octo", "hello")
			},
		},
	} {
		for status, want := range map[int]bool{http.StatusNoContent: true, http.StatusOK: true, http.StatusNotFound: false} {
			reader, came := answering(t, map[string]answer{test.path: {status: status}})

			got, err := test.ask(t.Context(), reader)
			if err != nil || got != want {
				t.Errorf("%s, a %d: %t, %v; want %t", name, status, got, err, want)
			}

			if asked := came(); len(asked) != 1 || asked[0].method != http.MethodGet || asked[0].path != test.path {
				t.Errorf("%s, a %d: asked %+v", name, status, asked)
			}
		}

		for _, status := range []int{http.StatusForbidden, http.StatusUnauthorized, http.StatusBadGateway} {
			reader, _ := answering(t, map[string]answer{test.path: {status: status}})

			var refusal *fragglerock.Error
			if got, err := test.ask(t.Context(), reader); !errors.As(err, &refusal) || refusal.Status != status || got {
				t.Errorf("%s, a %d: %t, %v; want the refusal", name, status, got, err)
			}
		}
	}
}
