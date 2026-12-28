package github_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/github"
)

// sent is one request a server was sent, with its body as it came.
type sent struct {
	method string
	// path is the path as the URL wrote it, escapes and all.
	path   string
	body   string
	header http.Header
}

// taking is a server that stands for GitHub's API at /api/v3/ and answers
// each path with what the test gives for it, and any other with GitHub's
// 404. It returns a writer to it, and what says the requests that came,
// in order.
func taking(t *testing.T, answers map[string]answer) (*github.Writer, func() []sent) {
	t.Helper()

	var (
		lock sync.Mutex
		came []sent
	)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		path := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v3")

		lock.Lock()

		came = append(came, sent{method: r.Method, path: path, body: string(body), header: r.Header.Clone()})
		lock.Unlock()

		given, known := answers[path]
		if !known {
			given = answer{status: http.StatusNotFound, body: `{"message":"Not Found","status":"404"}`}
		}

		maps.Copy(w.Header(), given.header)

		if given.status != 0 {
			w.WriteHeader(given.status)
		}

		_, _ = w.Write([]byte(given.body))
	}))
	t.Cleanup(srv.Close)

	writer, err := github.NewWriter(srv.Client(), srv.URL+"/api/v3/", "secret")
	if err != nil {
		t.Fatal(err)
	}

	return writer, func() []sent {
		lock.Lock()
		defer lock.Unlock()

		return append([]sent(nil), came...)
	}
}

// write is one write: where GitHub documents it and with which method,
// the body it is to send, "" for none, what GitHub answers it, and what
// the write returns of that answer, nil for a write that returns none.
type write struct {
	method string
	path   string
	body   string
	answer answer
	do     func(ctx context.Context, writer *github.Writer) (any, error)
	want   any
}

// everyWrite is the writes of what guards a repository and an
// organization with those of a pull request and of a subscription.
func everyWrite() map[string]write {
	every := writes()
	maps.Copy(every, pullWrites())

	return every
}

// none is a write that returns an error alone.
func none(err error) (any, error) { return nil, err }

func writes() map[string]write {
	const (
		repository = "/repos/octo/hello"
		permission = repository + "/actions/permissions"
		org        = "/orgs/octo"
	)

	noContent := answer{status: http.StatusNoContent}

	main := github.RulesetDefinition{
		Name: "main", Target: "branch", Enforcement: "active",
		BypassActors: []github.BypassActor{
			{ActorID: new(int64(5)), ActorType: "RepositoryRole", BypassMode: "always"},
			{ActorType: "DeployKey", BypassMode: "always"},
		},
		Conditions: &github.RulesetConditions{RefName: github.RefNames{Include: []string{"~DEFAULT_BRANCH"}}},
		Rules: []github.Rule{
			{Type: "deletion"},
			{Type: "pull_request", Parameters: &github.RuleParameters{
				RequiredApprovingReviewCount: new(1), DismissStaleReviewsOnPush: new(true),
				RequireCodeOwnerReview: new(false), RequireLastPushApproval: new(false),
				RequiredReviewThreadResolution: new(false), AllowedMergeMethods: []string{"merge", "squash"},
			}},
			{Type: "required_status_checks", Parameters: &github.RuleParameters{
				StrictRequiredStatusChecksPolicy: new(false),
				RequiredStatusChecks: []github.StatusCheck{
					{Context: "gate"}, {Context: "scan", IntegrationID: new(int64(15368))},
				},
			}},
		},
	}

	const mainBody = `{
		"name": "main", "target": "branch", "enforcement": "active",
		"bypass_actors": [
			{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"},
			{"actor_id": null, "actor_type": "DeployKey", "bypass_mode": "always"}
		],
		"conditions": {"ref_name": {"include": ["~DEFAULT_BRANCH"], "exclude": []}},
		"rules": [
			{"type": "deletion"},
			{"type": "pull_request", "parameters": {
				"required_approving_review_count": 1, "dismiss_stale_reviews_on_push": true,
				"require_code_owner_review": false, "require_last_push_approval": false,
				"required_review_thread_resolution": false, "allowed_merge_methods": ["merge", "squash"]
			}},
			{"type": "required_status_checks", "parameters": {
				"strict_required_status_checks_policy": false, "required_status_checks": [{"context": "gate"}, {"context": "scan", "integration_id": 15368}]
			}}
		]
	}`

	const madeBody = `{
		"id": 42, "name": "main", "target": "branch", "source_type": "Repository", "source": "octo/hello",
		"enforcement": "active", "bypass_actors": [],
		"conditions": {"ref_name": {"include": ["refs/heads/main"], "exclude": ["refs/heads/dev/*"]}},
		"rules": [{"type": "deletion"}]
	}`

	made := &github.Ruleset{
		ID: 42, Name: "main", Target: "branch", Enforcement: "active",
		BypassActors: &[]github.BypassActor{}, Rules: []github.Rule{{Type: "deletion"}},
		Conditions: &github.RulesetConditions{
			RefName: github.RefNames{Include: []string{"refs/heads/main"}, Exclude: []string{"refs/heads/dev/*"}},
		},
	}

	return map[string]write{
		"some settings of a repository": {
			method: http.MethodPatch, path: repository,
			body: `{
				"description": "", "has_wiki": false, "allow_auto_merge": true,
				"squash_merge_commit_title": "PR_TITLE",
				"security_and_analysis": {"secret_scanning_push_protection": {"status": "enabled"}}
			}`,
			answer: answer{body: `{"id": 1, "name": "hello"}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.UpdateRepository(ctx, "octo", "hello", github.RepositoryChange{
					Description: new(""), HasWiki: new(false), AllowAutoMerge: new(true),
					SquashMergeCommitTitle: new("PR_TITLE"),
					SecurityAndAnalysis: &github.SecurityAndAnalysis{
						SecretScanningPushProtection: &github.Feature{Status: "enabled"},
					},
				}))
			},
		},
		"every setting of a repository": {
			method: http.MethodPatch, path: repository,
			body: `{
				"description": "A greeting", "homepage": "https://example.org",
				"has_issues": true, "has_wiki": true, "has_projects": true, "has_discussions": true,
				"allow_forking": true, "web_commit_signoff_required": true,
				"allow_merge_commit": true, "allow_squash_merge": true, "allow_rebase_merge": true,
				"allow_auto_merge": true, "allow_update_branch": true, "delete_branch_on_merge": true,
				"squash_merge_commit_title": "PR_TITLE", "squash_merge_commit_message": "PR_BODY",
				"security_and_analysis": {
					"secret_scanning": {"status": "enabled"},
					"secret_scanning_push_protection": {"status": "disabled"}
				}
			}`,
			answer: answer{body: `{"id": 1, "name": "hello"}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.UpdateRepository(ctx, "octo", "hello", github.RepositoryChange{
					Description: new("A greeting"), Homepage: new("https://example.org"),
					HasIssues: new(true), HasWiki: new(true), HasProjects: new(true), HasDiscussions: new(true),
					AllowForking: new(true), WebCommitSignoffRequired: new(true),
					AllowMergeCommit: new(true), AllowSquashMerge: new(true), AllowRebaseMerge: new(true),
					AllowAutoMerge: new(true), AllowUpdateBranch: new(true), DeleteBranchOnMerge: new(true),
					SquashMergeCommitTitle: new("PR_TITLE"), SquashMergeCommitMessage: new("PR_BODY"),
					SecurityAndAnalysis: &github.SecurityAndAnalysis{
						SecretScanning:               &github.Feature{Status: "enabled"},
						SecretScanningPushProtection: &github.Feature{Status: "disabled"},
					},
				}))
			},
		},
		"no setting of a repository": {
			method: http.MethodPatch, path: repository, body: `{}`,
			answer: answer{body: `{"id": 1, "name": "hello"}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.UpdateRepository(ctx, "octo", "hello", github.RepositoryChange{}))
			},
		},
		"a branch's name": {
			method: http.MethodPost, path: repository + "/branches/release/1.x/rename",
			body:   `{"new_name": "main"}`,
			answer: answer{status: http.StatusCreated, body: `{"name": "main"}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.RenameBranch(ctx, "octo", "hello", "release/1.x", "main"))
			},
		},
		"alerts on": {
			method: http.MethodPut, path: repository + "/vulnerability-alerts", answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetVulnerabilityAlerts(ctx, "octo", "hello", true))
			},
		},
		"alerts off": {
			method: http.MethodDelete, path: repository + "/vulnerability-alerts", answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetVulnerabilityAlerts(ctx, "octo", "hello", false))
			},
		},
		"security updates on": {
			method: http.MethodPut, path: repository + "/automated-security-fixes", answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetAutomatedSecurityFixes(ctx, "octo", "hello", true))
			},
		},
		"security updates off": {
			method: http.MethodDelete, path: repository + "/automated-security-fixes", answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetAutomatedSecurityFixes(ctx, "octo", "hello", false))
			},
		},
		"private reporting on": {
			method: http.MethodPut, path: repository + "/private-vulnerability-reporting", answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetPrivateVulnerabilityReporting(ctx, "octo", "hello", true))
			},
		},
		"private reporting off": {
			method: http.MethodDelete, path: repository + "/private-vulnerability-reporting", answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetPrivateVulnerabilityReporting(ctx, "octo", "hello", false))
			},
		},
		"topics": {
			method: http.MethodPut, path: repository + "/topics", body: `{"names": ["go", "greeting"]}`,
			answer: answer{body: `{"names": ["go", "greeting"]}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.ReplaceTopics(ctx, "octo", "hello", []string{"go", "greeting"}))
			},
		},
		"no topic": {
			method: http.MethodPut, path: repository + "/topics", body: `{"names": []}`,
			answer: answer{body: `{"names": []}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.ReplaceTopics(ctx, "octo", "hello", nil))
			},
		},
		"what Actions may": {
			method: http.MethodPut, path: permission, body: `{"enabled": true, "allowed_actions": "selected"}`,
			answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetActionsPermissions(ctx, "octo", "hello", github.ActionsPermissions{
					Enabled: true, AllowedActions: "selected",
				}))
			},
		},
		"no Actions": {
			method: http.MethodPut, path: permission, body: `{"enabled": false}`,
			answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetActionsPermissions(ctx, "octo", "hello", github.ActionsPermissions{}))
			},
		},
		"what Actions may, and no pinning": {
			method: http.MethodPut, path: permission,
			body:   `{"enabled": false, "allowed_actions": "all", "sha_pinning_required": false}`,
			answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetActionsPermissions(ctx, "octo", "hello", github.ActionsPermissions{
					AllowedActions: "all", SHAPinningRequired: new(false),
				}))
			},
		},
		"what a workflow's token may": {
			method: http.MethodPut, path: permission + "/workflow",
			body:   `{"default_workflow_permissions": "read", "can_approve_pull_request_reviews": false}`,
			answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetWorkflowPermissions(ctx, "octo", "hello", github.WorkflowPermissions{
					DefaultWorkflowPermissions: "read",
				}))
			},
		},
		"the actions selected": {
			method: http.MethodPut, path: permission + "/selected-actions",
			body:   `{"github_owned_allowed": true, "verified_allowed": false, "patterns_allowed": ["octo/*"]}`,
			answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetSelectedActions(ctx, "octo", "hello", github.SelectedActions{
					GitHubOwnedAllowed: true, PatternsAllowed: []string{"octo/*"},
				}))
			},
		},
		"no action selected by a pattern": {
			method: http.MethodPut, path: permission + "/selected-actions",
			body:   `{"github_owned_allowed": false, "verified_allowed": true, "patterns_allowed": []}`,
			answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetSelectedActions(ctx, "octo", "hello", github.SelectedActions{
					VerifiedAllowed: true,
				}))
			},
		},
		"the approval of forks": {
			method: http.MethodPut, path: permission + "/fork-pr-contributor-approval",
			body: `{"approval_policy": "all_external_contributors"}`, answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetForkApproval(ctx, "octo", "hello", "all_external_contributors"))
			},
		},
		"the access to its actions": {
			method: http.MethodPut, path: permission + "/access", body: `{"access_level": "none"}`,
			answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetActionsAccess(ctx, "octo", "hello", "none"))
			},
		},
		"the default setup": {
			method: http.MethodPatch, path: repository + "/code-scanning/default-setup",
			body:   `{"state": "configured"}`,
			answer: answer{status: http.StatusAccepted, body: `{"run_id": 42, "run_url": "https://example.org"}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetCodeScanningDefaultSetup(ctx, "octo", "hello", "configured"))
			},
		},
		"a new ruleset": {
			method: http.MethodPost, path: repository + "/rulesets", body: mainBody,
			answer: answer{status: http.StatusCreated, body: madeBody},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return writer.CreateRuleset(ctx, "octo", "hello", main)
			},
			want: made,
		},
		"a new ruleset of pushes, with no rule": {
			method: http.MethodPost, path: repository + "/rulesets",
			body:   `{"name": "pushes", "target": "push", "enforcement": "disabled", "bypass_actors": [], "rules": []}`,
			answer: answer{status: http.StatusCreated, body: madeBody},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return writer.CreateRuleset(ctx, "octo", "hello", github.RulesetDefinition{
					Name: "pushes", Target: "push", Enforcement: "disabled", BypassActors: []github.BypassActor{},
				})
			},
			want: made,
		},
		"a ruleset that is replaced": {
			method: http.MethodPut, path: repository + "/rulesets/42",
			body: `{
				"name": "tags", "target": "tag", "enforcement": "active",
				"conditions": {"ref_name": {"include": ["refs/tags/v*"], "exclude": ["refs/tags/v0*"]}},
				"rules": [{"type": "creation"}]
			}`,
			answer: answer{body: madeBody},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return writer.UpdateRuleset(ctx, "octo", "hello", 42, github.RulesetDefinition{
					Name: "tags", Target: "tag", Enforcement: "active",
					Conditions: &github.RulesetConditions{RefName: github.RefNames{
						Include: []string{"refs/tags/v*"}, Exclude: []string{"refs/tags/v0*"},
					}},
					Rules: []github.Rule{{Type: "creation"}},
				})
			},
			want: made,
		},
		"a ruleset of no ref": {
			method: http.MethodPut, path: repository + "/rulesets/42",
			body: `{
				"name": "none", "target": "branch", "enforcement": "evaluate",
				"conditions": {"ref_name": {"include": [], "exclude": []}}, "rules": []
			}`,
			answer: answer{body: madeBody},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return writer.UpdateRuleset(ctx, "octo", "hello", 42, github.RulesetDefinition{
					Name: "none", Target: "branch", Enforcement: "evaluate", Conditions: &github.RulesetConditions{},
				})
			},
			want: made,
		},
		"an environment": {
			method: http.MethodPut, path: repository + "/environments/release",
			body: `{
				"wait_timer": 30, "prevent_self_review": true,
				"reviewers": [{"type": "User", "id": 7}, {"type": "Team", "id": 9}],
				"can_admins_bypass": false,
				"deployment_branch_policy": {"protected_branches": false, "custom_branch_policies": true}
			}`,
			answer: answer{body: `{"id": 1, "name": "release"}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetEnvironment(ctx, "octo", "hello", "release", github.EnvironmentSettings{
					WaitTimer: 30, PreventSelfReview: true,
					Reviewers:              []github.RequiredReviewer{{Type: "User", ID: 7}, {Type: "Team", ID: 9}},
					CanAdminsBypass:        new(false),
					DeploymentBranchPolicy: &github.DeploymentBranchPolicy{CustomBranchPolicies: true},
				}))
			},
		},
		"an environment that nothing guards": {
			method: http.MethodPut, path: repository + "/environments/a%20stage",
			body: `{
				"wait_timer": 0, "prevent_self_review": false, "reviewers": [], "deployment_branch_policy": null
			}`,
			answer: answer{body: `{"id": 1, "name": "a stage"}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetEnvironment(ctx, "octo", "hello", "a stage", github.EnvironmentSettings{}))
			},
		},
		"a pattern of what may deploy": {
			method: http.MethodPost, path: repository + "/environments/release/deployment-branch-policies",
			body:   `{"name": "v*", "type": "tag"}`,
			answer: answer{body: `{"id": 7, "node_id": "x", "name": "v*", "type": "tag"}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return writer.CreateDeploymentBranchPolicy(ctx, "octo", "hello", "release", "v*", "tag")
			},
			want: &github.BranchPolicy{ID: 7, Name: "v*", Type: "tag"},
		},
		"a pattern that is removed": {
			method: http.MethodDelete, path: repository + "/environments/release/deployment-branch-policies/7",
			answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.DeleteDeploymentBranchPolicy(ctx, "octo", "hello", "release", 7))
			},
		},
		"a team's permission": {
			method: http.MethodPut, path: org + "/teams/agents/repos/octo/hello", body: `{"permission": "push"}`,
			answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetTeamRepository(ctx, "octo", "agents", "octo", "hello", "push"))
			},
		},
		"what Actions may in an organization": {
			method: http.MethodPut, path: org + "/actions/permissions",
			body:   `{"enabled_repositories": "all", "allowed_actions": "selected", "sha_pinning_required": true}`,
			answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetOrganizationActionsPermissions(
					ctx, "octo", github.OrganizationActionsPermissions{
						EnabledRepositories: "all", AllowedActions: "selected", SHAPinningRequired: new(true),
					},
				))
			},
		},
		"no Actions in an organization": {
			method: http.MethodPut, path: org + "/actions/permissions", body: `{"enabled_repositories": "none"}`,
			answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetOrganizationActionsPermissions(
					ctx, "octo", github.OrganizationActionsPermissions{EnabledRepositories: "none"},
				))
			},
		},
		"what Actions may in an organization, its pinning left": {
			method: http.MethodPut, path: org + "/actions/permissions",
			body:   `{"enabled_repositories": "all", "allowed_actions": "selected"}`,
			answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetOrganizationActionsPermissions(
					ctx, "octo", github.OrganizationActionsPermissions{
						EnabledRepositories: "all", AllowedActions: "selected",
					},
				))
			},
		},
		"what a workflow's token may in an organization": {
			method: http.MethodPut, path: org + "/actions/permissions/workflow",
			body:   `{"default_workflow_permissions": "write", "can_approve_pull_request_reviews": true}`,
			answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetOrganizationWorkflowPermissions(ctx, "octo", github.WorkflowPermissions{
					DefaultWorkflowPermissions: "write", CanApprovePullRequestReviews: true,
				}))
			},
		},
		"some settings of an organization": {
			method: http.MethodPatch, path: org,
			body:   `{"default_repository_permission": "none", "members_can_create_public_pages": false}`,
			answer: answer{body: `{"login": "octo", "id": 1}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.UpdateOrganization(ctx, "octo", github.OrganizationChange{
					DefaultRepositoryPermission: new("none"), MembersCanCreatePublicPages: new(false),
				}))
			},
		},
		"every setting of an organization": {
			method: http.MethodPatch, path: org,
			body: `{
				"default_repository_permission": "read", "members_can_create_repositories": true,
				"members_can_create_public_repositories": false, "members_can_fork_private_repositories": true,
				"members_can_create_public_pages": true, "web_commit_signoff_required": true
			}`,
			answer: answer{body: `{"login": "octo", "id": 1}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.UpdateOrganization(ctx, "octo", github.OrganizationChange{
					DefaultRepositoryPermission: new("read"), MembersCanCreateRepositories: new(true),
					MembersCanCreatePublicRepositories: new(false), MembersCanForkPrivateRepositories: new(true),
					MembersCanCreatePublicPages: new(true), WebCommitSignoffRequired: new(true),
				}))
			},
		},
		"no setting of an organization": {
			method: http.MethodPatch, path: org, body: `{}`,
			answer: answer{body: `{"login": "octo", "id": 1}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.UpdateOrganization(ctx, "octo", github.OrganizationChange{}))
			},
		},
		"the actions selected in an organization": {
			method: http.MethodPut, path: org + "/actions/permissions/selected-actions",
			body:   `{"github_owned_allowed": true, "verified_allowed": true, "patterns_allowed": []}`,
			answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetOrganizationSelectedActions(ctx, "octo", github.SelectedActions{
					GitHubOwnedAllowed: true, VerifiedAllowed: true,
				}))
			},
		},
		"the approval of forks in an organization": {
			method: http.MethodPut, path: org + "/actions/permissions/fork-pr-contributor-approval",
			body: `{"approval_policy": "first_time_contributors"}`, answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetOrganizationForkApproval(ctx, "octo", "first_time_contributors"))
			},
		},
		"a new security configuration": {
			method: http.MethodPost, path: org + "/code-security/configurations",
			body: `{
				"name": "baseline", "description": "What every repository has", "enforcement": "enforced",
				"advanced_security": "enabled", "dependency_graph": "enabled", "dependabot_alerts": "enabled",
				"dependabot_security_updates": "disabled", "secret_scanning": "enabled",
				"secret_scanning_push_protection": "enabled", "private_vulnerability_reporting": "enabled",
				"code_scanning_default_setup": "not_set"
			}`,
			answer: answer{status: http.StatusCreated, body: `{
				"id": 17, "name": "baseline", "target_type": "organization", "description": "What every repository has",
				"enforcement": "enforced", "advanced_security": "enabled", "dependabot_security_updates": "disabled"
			}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return writer.CreateSecurityConfiguration(ctx, "octo", github.SecurityConfigurationSettings{
					Name: "baseline", Description: "What every repository has", Enforcement: "enforced",
					AdvancedSecurity: "enabled", DependencyGraph: "enabled", DependabotAlerts: "enabled",
					DependabotSecurityUpdates: "disabled", SecretScanning: "enabled",
					SecretScanningPushProtection: "enabled", PrivateVulnerabilityReporting: "enabled",
					CodeScanningDefaultSetup: "not_set",
				})
			},
			want: &github.SecurityConfiguration{
				ID: 17, Name: "baseline", TargetType: "organization", Description: "What every repository has",
				Enforcement: "enforced", AdvancedSecurity: "enabled", DependabotSecurityUpdates: "disabled",
			},
		},
		"one setting of a security configuration": {
			method: http.MethodPatch, path: org + "/code-security/configurations/17",
			body:   `{"dependabot_security_updates": "disabled"}`,
			answer: answer{body: `{"id": 17, "name": "baseline"}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.UpdateSecurityConfiguration(ctx, "octo", 17, github.SecurityConfigurationSettings{
					DependabotSecurityUpdates: "disabled",
				}))
			},
		},
		"a security configuration GitHub says nothing of": {
			method: http.MethodPatch, path: org + "/code-security/configurations/17",
			body: `{"name": "floor"}`, answer: noContent,
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.UpdateSecurityConfiguration(ctx, "octo", 17, github.SecurityConfigurationSettings{
					Name: "floor",
				}))
			},
		},
		"the configuration of new repositories": {
			method: http.MethodPut, path: org + "/code-security/configurations/17/defaults",
			body:   `{"default_for_new_repos": "all"}`,
			answer: answer{body: `{"default_for_new_repos": "all", "configuration": {"id": 17}}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetSecurityConfigurationDefault(ctx, "octo", 17, "all"))
			},
		},
	}
}

// same reports whether two bodies say the same JSON, or are both none.
func same(t *testing.T, got, want string) bool {
	t.Helper()

	if got == "" || want == "" {
		return got == want
	}

	var one, other any
	if err := json.Unmarshal([]byte(got), &one); err != nil {
		t.Fatalf("the body sent is no JSON: %v: %s", err, got)
	}

	if err := json.Unmarshal([]byte(want), &other); err != nil {
		t.Fatalf("the body wanted is no JSON: %v: %s", err, want)
	}

	return reflect.DeepEqual(one, other)
}

// Each write is one request, of the method GitHub documents for it, at
// the path GitHub documents for it, with the body GitHub documents for it
// and nothing more in it, and returns what GitHub made where it makes
// something.
func TestEachWriteSendsItsBodyToItsPath(t *testing.T) {
	t.Parallel()

	for name, test := range everyWrite() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			writer, came := taking(t, map[string]answer{test.path: test.answer})

			got, err := test.do(t.Context(), writer)
			if err != nil {
				t.Fatal(err)
			}

			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("returned\n%#v\nwant\n%#v", got, test.want)
			}

			requests := came()
			if len(requests) != 1 {
				t.Fatalf("%d requests came, want one: %+v", len(requests), requests)
			}

			asked := requests[0]
			if asked.method != test.method || asked.path != test.path || !same(t, asked.body, test.body) {
				t.Errorf("sent %s %s\n%s\nwant %s %s\n%s", asked.method, asked.path, asked.body,
					test.method, test.path, test.body)
			}

			if kind := asked.header.Get("Content-Type"); (kind == "application/json") != (test.body != "") {
				t.Errorf("the body %q was sent as %q", asked.body, kind)
			}

			if asked.header.Get("Authorization") != "Bearer secret" ||
				asked.header.Get("X-Github-Api-Version") != "2022-11-28" {
				t.Errorf("the request carried %v", asked.header)
			}
		})
	}
}

// What a write is refused with is the refusal, of the path it was for,
// and nothing is returned with it.
func TestEachWriteReturnsItsRefusal(t *testing.T) {
	t.Parallel()

	for name, test := range everyWrite() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for status, sentinel := range map[int]error{
				http.StatusNotFound:            fragglerock.ErrNotFound,
				http.StatusForbidden:           fragglerock.ErrUnauthorized,
				http.StatusUnprocessableEntity: nil,
				http.StatusInternalServerError: nil,
			} {
				writer, _ := taking(t, map[string]answer{
					test.path: {status: status, body: `{"message":"no"}`},
				})

				got, err := test.do(t.Context(), writer)

				refusal, refused := errors.AsType[*fragglerock.Error](err)
				if !refused || refusal.Status != status || "/"+refusal.Path != test.path ||
					refusal.Method != test.method {
					t.Fatalf("a %d: err = %v, want the refusal of %s %s", status, err, test.method, test.path)
				}

				if sentinel != nil && !errors.Is(err, sentinel) {
					t.Errorf("a %d: err = %v, want %v", status, err, sentinel)
				}

				if errors.Is(err, github.ErrEnforced) {
					t.Errorf("a %d that names no configuration: err = %v, which is ErrEnforced", status, err)
				}

				if value := reflect.ValueOf(got); value.IsValid() && !value.IsNil() {
					t.Errorf("a %d: returned %#v with the refusal", status, got)
				}
			}
		})
	}
}

// A write that returns what GitHub made returns nothing of an answer that
// is JSON's null: it is ErrUnexpected. A write that returns nothing reads
// no answer, and is made by that one as by any.
func TestWhatAWriteMakesOfAnAnswerThatIsNull(t *testing.T) {
	t.Parallel()

	for name, test := range everyWrite() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			writer, _ := taking(t, map[string]answer{test.path: {body: "null"}})

			got, err := test.do(t.Context(), writer)

			switch {
			case test.want == nil && err != nil:
				t.Errorf("err = %v, of a write that reads no answer", err)
			case test.want != nil && !errors.Is(err, fragglerock.ErrUnexpected):
				t.Errorf("err = %v, want ErrUnexpected", err)
			}

			if value := reflect.ValueOf(got); value.IsValid() && !value.IsNil() {
				t.Errorf("returned %#v of it", got)
			}
		})
	}
}

// A write GitHub answers with a 301, a 302 or a 303 is refused with that
// status, after the one request: net/http would follow it with a GET, and
// what that read answers is not what the write made. GitHub answers so a
// deployment pattern the environment has already.
func TestAWriteThatIsRedirectedIsRefused(t *testing.T) {
	t.Parallel()

	for name, test := range everyWrite() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther} {
				writer, came := taking(t, map[string]answer{
					test.path: {status: status, header: http.Header{"Location": {"/api/v3/moved"}}},
					"/moved":  {body: `{"id": 7, "name": "there"}`},
				})

				got, err := test.do(t.Context(), writer)

				refusal, refused := errors.AsType[*fragglerock.Error](err)
				if !refused || refusal.Status != status || refusal.Method != test.method {
					t.Fatalf("a %d: err = %v, want the refusal of %s %s", status, err, test.method, test.path)
				}

				if asked := came(); len(asked) != 1 || asked[0].method != test.method {
					t.Errorf("a %d: %d requests came, want the write alone", status, len(asked))
				}

				if value := reflect.ValueOf(got); value.IsValid() && !value.IsNil() {
					t.Errorf("a %d: returned %#v with the refusal", status, got)
				}
			}
		})
	}
}

// A write GitHub refuses for an enforced configuration of the organization
// is ErrEnforced, with the refusal: a 422 that says so, in its message or
// in one of its errors, and no other answer.
func TestAWriteAnEnforcedConfigurationHolds(t *testing.T) {
	t.Parallel()

	const path = "/repos/octo/hello/automated-security-fixes"

	for name, test := range map[string]struct {
		status   int
		body     string
		enforced bool
	}{
		"said in the message": {
			http.StatusUnprocessableEntity,
			`{"message":"This setting is managed by an enforced security configuration.","status":"422"}`, true,
		},
		"said in an error that is a sentence": {
			http.StatusUnprocessableEntity,
			`{"message":"Validation Failed","errors":["Held by an enforced security configuration"]}`, true,
		},
		"said in an error that is an object": {
			http.StatusUnprocessableEntity,
			`{"message":"Validation Failed","errors":[{"code":"custom","message":"an enforced security configuration has it"}]}`,
			true,
		},
		"said in the errors, which are one sentence": {
			http.StatusUnprocessableEntity,
			`{"message":"Validation Failed","errors":"an enforced security configuration has it"}`, true,
		},
		"said in a body that is no JSON": {
			http.StatusUnprocessableEntity, `held by an enforced security configuration`, true,
		},
		"another 422": {
			http.StatusUnprocessableEntity, `{"message":"Validation Failed","errors":[{"code":"invalid"}]}`, false,
		},
		"said with a 403": {
			http.StatusForbidden, `{"message":"an enforced security configuration has it"}`, false,
		},
		"said with a 409": {
			http.StatusConflict, `{"message":"an enforced security configuration has it"}`, false,
		},
	} {
		writer, _ := taking(t, map[string]answer{path: {status: test.status, body: test.body}})

		err := writer.SetAutomatedSecurityFixes(t.Context(), "octo", "hello", false)

		refusal, refused := errors.AsType[*fragglerock.Error](err)
		if !refused || refusal.Status != test.status {
			t.Errorf("%s: err = %v, want GitHub's refusal in its chain", name, err)
		}

		if errors.Is(err, github.ErrEnforced) != test.enforced {
			t.Errorf("%s: err = %v; ErrEnforced: want %t", name, err, test.enforced)
		}
	}

	// And of any write, a repository's settings as well.
	writer, _ := taking(t, map[string]answer{"/repos/octo/hello": {
		status: http.StatusUnprocessableEntity,
		body:   `{"message":"Secret scanning is set by an enforced security configuration"}`,
	}})

	err := writer.UpdateRepository(t.Context(), "octo", "hello", github.RepositoryChange{
		SecurityAndAnalysis: &github.SecurityAndAnalysis{SecretScanning: &github.Feature{Status: "disabled"}},
	})
	if !errors.Is(err, github.ErrEnforced) {
		t.Errorf("a repository's settings: err = %v, want ErrEnforced", err)
	}
}

// A refusal says why GitHub refused: its message, and what each of its
// errors says, whatever shape GitHub gives them.
func TestARefusalSaysWhyAWriteWasNotValid(t *testing.T) {
	t.Parallel()

	const path = "/repos/octo/hello/rulesets"

	for name, test := range map[string]struct {
		body string
		want string
	}{
		"errors that are objects with a message": {
			`{"message":"Validation Failed","errors":[{"resource":"Ruleset","code":"custom","field":"name","message":"Name must be unique"},{"message":"Target is invalid"}]}`,
			"Validation Failed: Name must be unique: Target is invalid",
		},
		"errors that name a resource, a field and a code": {
			`{"message":"Validation Failed","errors":[{"resource":"Ruleset","field":"name","code":"already_exists"},{"code":"missing"}]}`,
			"Validation Failed: Ruleset name already_exists: missing",
		},
		"errors that are sentences": {
			`{"message":"Invalid request","errors":["no rule of that type","no such actor"]}`,
			"Invalid request: no rule of that type: no such actor",
		},
		"errors that are one sentence": {
			`{"message":"Invalid request","errors":"no rule of that type"}`,
			"Invalid request: no rule of that type",
		},
		"errors and no message": {`{"errors":["no rule of that type"]}`, "no rule of that type"},
		"errors that say nothing": {
			`{"message":"Validation Failed","errors":[{}, "", 7, null, []]}`, "Validation Failed",
		},
		"no error":         {`{"message":"Validation Failed","errors":[]}`, "Validation Failed"},
		"errors of a kind": {`{"message":"Validation Failed","errors":{"name":"taken"}}`, "Validation Failed"},
		"nothing of GitHub's": {
			`{"error":"upstream"}`, `{"error":"upstream"}`,
		},
	} {
		writer, _ := taking(t, map[string]answer{path: {status: http.StatusUnprocessableEntity, body: test.body}})

		_, err := writer.CreateRuleset(t.Context(), "octo", "hello", github.RulesetDefinition{Name: "main"})

		refusal, refused := errors.AsType[*fragglerock.Error](err)
		if !refused || refusal.Message != test.want {
			t.Errorf("%s: err = %v, want a refusal that says %q", name, err, test.want)
		}
	}
}

// A name that would be read as another path is refused, and nothing is
// sent: a write changes what it names and nothing else.
func TestAWriteOfANameThatIsNoStepOfThePath(t *testing.T) {
	t.Parallel()

	for name, do := range map[string]func(ctx context.Context, writer *github.Writer) error{
		"no owner": func(ctx context.Context, writer *github.Writer) error {
			return writer.UpdateRepository(ctx, "", "hello", github.RepositoryChange{})
		},
		"a repository that is a step up": func(ctx context.Context, writer *github.Writer) error {
			return writer.SetVulnerabilityAlerts(ctx, "octo", "..", false)
		},
		"a repository with a slash": func(ctx context.Context, writer *github.Writer) error {
			return writer.ReplaceTopics(ctx, "octo", "hello/topics", nil)
		},
		"a branch with an empty step": func(ctx context.Context, writer *github.Writer) error {
			return writer.RenameBranch(ctx, "octo", "hello", "release//1", "main")
		},
		"a branch that steps up": func(ctx context.Context, writer *github.Writer) error {
			return writer.RenameBranch(ctx, "octo", "hello", "../../other/repo/branches/main", "main")
		},
		"no branch": func(ctx context.Context, writer *github.Writer) error {
			return writer.RenameBranch(ctx, "octo", "hello", "", "main")
		},
		"an environment with an empty name in it": func(ctx context.Context, writer *github.Writer) error {
			return writer.SetEnvironment(ctx, "octo", "hello", "release//eu", github.EnvironmentSettings{})
		},
		"an environment that steps up after a name": func(ctx context.Context, writer *github.Writer) error {
			return writer.SetEnvironment(ctx, "octo", "hello", "release/../../hello2", github.EnvironmentSettings{})
		},
		"an environment with a backslash": func(ctx context.Context, writer *github.Writer) error {
			return writer.DeleteDeploymentBranchPolicy(ctx, "octo", "hello", `release\eu`, 7)
		},
		"no environment": func(ctx context.Context, writer *github.Writer) error {
			return writer.DeleteDeploymentBranchPolicy(ctx, "octo", "hello", "", 7)
		},
		"an environment that is a step up": func(ctx context.Context, writer *github.Writer) error {
			_, err := writer.CreateDeploymentBranchPolicy(ctx, "octo", "hello", "..", "v*", "tag")

			return err
		},
		"a team with a slash": func(ctx context.Context, writer *github.Writer) error {
			return writer.SetTeamRepository(ctx, "octo", "agents/repos", "octo", "hello", "admin")
		},
		"a team's repository that is a step up": func(ctx context.Context, writer *github.Writer) error {
			return writer.SetTeamRepository(ctx, "octo", "agents", "octo", "..", "admin")
		},
		"no organization": func(ctx context.Context, writer *github.Writer) error {
			return writer.SetOrganizationForkApproval(ctx, "", "all_external_contributors")
		},
		"an organization that is a step up": func(ctx context.Context, writer *github.Writer) error {
			return writer.UpdateOrganization(ctx, "..", github.OrganizationChange{})
		},
		"an organization with a backslash": func(ctx context.Context, writer *github.Writer) error {
			_, err := writer.CreateSecurityConfiguration(ctx, `octo\x`, github.SecurityConfigurationSettings{})

			return err
		},
	} {
		writer, came := taking(t, nil)

		if err := do(t.Context(), writer); !errors.Is(err, fragglerock.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}

		if requests := came(); len(requests) != 0 {
			t.Errorf("%s: %+v was sent", name, requests)
		}
	}
}

// A writer is made of what a reader is made of, and is refused the same.
// The caller's HTTP client is its own still, whatever was made of it.
func TestWhatAWriterIsMadeOf(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		client *http.Client
		base   string
		token  string
	}{
		"no client":           {nil, github.DefaultBaseURL, "secret"},
		"no token":            {http.DefaultClient, github.DefaultBaseURL, ""},
		"cleartext":           {http.DefaultClient, "http://api.github.com/", "secret"},
		"no base URL":         {http.DefaultClient, "", "secret"},
		"a query in the base": {http.DefaultClient, "https://api.github.com/?per_page=1", "secret"},
	} {
		writer, err := github.NewWriter(test.client, test.base, test.token)
		if !errors.Is(err, fragglerock.ErrInvalid) || writer != nil {
			t.Errorf("%s: writer %v, err %v; want none, and ErrInvalid", name, writer, err)
		}
	}

	if _, err := github.NewWriter(http.DefaultClient, github.DefaultBaseURL, "secret"); err != nil {
		t.Errorf("github.com's API: %v", err)
	}

	mine := &http.Client{}
	if _, err := github.NewWriter(mine, github.DefaultBaseURL, "secret"); err != nil ||
		!reflect.DeepEqual(mine, &http.Client{}) {
		t.Errorf("err = %v, and the caller's client is now %+v", err, mine)
	}
}
