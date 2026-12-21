package github

import (
	"context"
	"errors"
	"net/url"

	"go.farcloser.world/fragglerock"
)

// Repository is a repository's settings.
//
// GitHub gives the merge settings to a token that may write to the
// repository only, and SecurityAndAnalysis to one that may administer it:
// what GitHub does not give is nil, or empty, which says nothing of the
// repository. Permissions is what the token may.
type Repository struct {
	Name          string   `json:"name"`
	FullName      string   `json:"full_name"`
	Description   string   `json:"description"`
	Homepage      string   `json:"homepage"`
	DefaultBranch string   `json:"default_branch"`
	SSHURL        string   `json:"ssh_url"`
	Topics        []string `json:"topics"`
	Private       bool     `json:"private"`
	Archived      bool     `json:"archived"`

	HasIssues                bool `json:"has_issues"`
	HasWiki                  bool `json:"has_wiki"`
	HasProjects              bool `json:"has_projects"`
	HasDiscussions           bool `json:"has_discussions"`
	AllowForking             bool `json:"allow_forking"`
	WebCommitSignoffRequired bool `json:"web_commit_signoff_required"`

	// Permissions is nil when the request had no token GitHub knows.
	Permissions *Permissions `json:"permissions"`

	// The merge settings: each is nil, and the title and the message "",
	// when GitHub does not give it.
	AllowMergeCommit         *bool  `json:"allow_merge_commit"`
	AllowSquashMerge         *bool  `json:"allow_squash_merge"`
	AllowRebaseMerge         *bool  `json:"allow_rebase_merge"`
	AllowAutoMerge           *bool  `json:"allow_auto_merge"`
	AllowUpdateBranch        *bool  `json:"allow_update_branch"`
	DeleteBranchOnMerge      *bool  `json:"delete_branch_on_merge"`
	SquashMergeCommitTitle   string `json:"squash_merge_commit_title"`
	SquashMergeCommitMessage string `json:"squash_merge_commit_message"`

	SecurityAndAnalysis *SecurityAndAnalysis `json:"security_and_analysis"`
}

// Permissions is what one may do in a repository.
type Permissions struct {
	Pull     bool `json:"pull"`
	Triage   bool `json:"triage"`
	Push     bool `json:"push"`
	Maintain bool `json:"maintain"`
	Admin    bool `json:"admin"`
}

// SecurityAndAnalysis is the state of a repository's security features.
// One that GitHub does not report for the repository is nil.
type SecurityAndAnalysis struct {
	SecretScanning               *Feature `json:"secret_scanning"`
	SecretScanningPushProtection *Feature `json:"secret_scanning_push_protection"`
}

// Feature is the state of one security feature: "enabled" or "disabled".
type Feature struct {
	Status string `json:"status"`
}

// Repository returns the repository's settings. The error of one that
// does not exist, or that the token may not see, matches
// fragglerock.ErrNotFound.
func (r *Reader) Repository(ctx context.Context, owner, repo string) (*Repository, error) {
	return get[Repository](ctx, r.reads, within(owner, repo))
}

// VulnerabilityAlerts reports whether Dependabot alerts are on for the
// repository. GitHub says it by the status alone: a repository the token
// may not see reads as one where they are off.
func (r *Reader) VulnerabilityAlerts(ctx context.Context, owner, repo string) (bool, error) {
	return answers(ctx, r.reads, within(owner, repo, "vulnerability-alerts"))
}

// AutomatedSecurityFixes reports whether Dependabot security updates are
// on for the repository. GitHub answers a repository where they cannot be,
// its alerts being off, as it does one the token may not see: both read as
// off.
func (r *Reader) AutomatedSecurityFixes(ctx context.Context, owner, repo string) (bool, error) {
	return enabled(ctx, r, within(owner, repo, "automated-security-fixes"), true)
}

// PrivateVulnerabilityReporting reports whether a vulnerability can be
// reported to the repository in private.
func (r *Reader) PrivateVulnerabilityReporting(ctx context.Context, owner, repo string) (bool, error) {
	return enabled(ctx, r, within(owner, repo, "private-vulnerability-reporting"), false)
}

// enabled reads a setting GitHub gives as an object that says whether it
// is enabled. A setting GitHub answers with a 404 where it is off reads as
// off when absent says so.
func enabled(ctx context.Context, reader *Reader, path []string, absent bool) (bool, error) {
	type setting struct {
		Enabled bool `json:"enabled"`
	}

	got, err := get[setting](ctx, reader.reads, path)
	if absent && errors.Is(err, fragglerock.ErrNotFound) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	return got.Enabled, nil
}

// Branch is a branch, and whether a classic protection rule covers it. A
// ruleset that covers the branch is not said here: see [Reader.Rulesets].
type Branch struct {
	Name       string           `json:"name"`
	Protected  bool             `json:"protected"`
	Protection BranchProtection `json:"protection"`
}

// BranchProtection is a branch's classic protection.
type BranchProtection struct {
	Enabled bool `json:"enabled"`
}

// Branch returns the branch, a name with slashes included. The error of a
// repository with no such branch matches fragglerock.ErrNotFound.
func (r *Reader) Branch(ctx context.Context, owner, repo, branch string) (*Branch, error) {
	return get[Branch](ctx, r.reads, within(owner, repo, append([]string{"branches"}, steps(branch)...)...))
}

// Pages reports whether the repository has a GitHub Pages site. GitHub
// says it by the status alone: a repository the token may not see reads as
// one that has none.
func (r *Reader) Pages(ctx context.Context, owner, repo string) (bool, error) {
	return answers(ctx, r.reads, within(owner, repo, "pages"))
}

// Issue is an issue, or a pull request, which GitHub lists among the
// issues.
type Issue struct {
	Number int64  `json:"number"`
	Title  string `json:"title"`
	// PullRequest is nil for an issue that is no pull request.
	PullRequest *IssuePullRequest `json:"pull_request"`
}

// IssuePullRequest is what an issue that is a pull request says of it.
type IssuePullRequest struct {
	HTMLURL string `json:"html_url"`
}

// OpenIssues returns the repository's open issues, pull requests
// included, that the creator opened, and all of them when it is "". An
// app is named as GitHub does: "app/" and its slug.
func (r *Reader) OpenIssues(ctx context.Context, owner, repo, creator string) ([]Issue, error) {
	query := url.Values{"state": {"open"}}
	if creator != "" {
		query.Set("creator", creator)
	}

	return list[Issue](ctx, r.reads, within(owner, repo, "issues"), query, "")
}
