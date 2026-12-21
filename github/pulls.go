package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"go.farcloser.world/fragglerock"
)

// PullRequest is a pull request.
type PullRequest struct {
	Number  int    `json:"number"`
	Title   string `json:"title"`
	HTMLURL string `json:"html_url"`
	// State is "open" or "closed".
	State string `json:"state"`
	Draft bool   `json:"draft"`
	// Head is what the pull request brings, and Base where it brings it.
	Head PullRequestBranch `json:"head"`
	Base PullRequestBranch `json:"base"`
}

// PullRequestBranch is one side of a pull request: a branch, the commit
// it was at, and the repository it is in.
type PullRequestBranch struct {
	Ref string `json:"ref"`
	SHA string `json:"sha"`
	// Repo is nil for the head of a pull request whose fork is gone.
	Repo *Repository `json:"repo"`
}

// OpenPullRequests returns the repository's open pull requests, and only
// those from one head when head is not "": the owner of the head's
// repository, a colon and the branch, as GitHub writes it ("octo:fix").
// The filter names an owner and no repository: Head.Repo is the
// repository the branch is in.
//
// A head with no owner is refused: GitHub takes it for no filter, and
// answers with every open pull request.
func (r *Reader) OpenPullRequests(ctx context.Context, owner, repo, head string) ([]PullRequest, error) {
	query := url.Values{"state": {"open"}}

	if head != "" {
		if from, branch, found := strings.Cut(head, ":"); !found || from == "" || branch == "" {
			return nil, fmt.Errorf(
				"%w: %s: the head %q of a pull request in %s/%s is not an owner, a colon and a branch",
				fragglerock.ErrInvalid, vendor, head, owner, repo,
			)
		}

		query.Set("head", head)
	}

	return list[PullRequest](ctx, r.reads, within(owner, repo, "pulls"), query, "")
}

// NewPullRequest is a pull request to open.
type NewPullRequest struct {
	Title string `json:"title"`
	// Head is the branch to bring, of the repository itself, or of a fork
	// when it is written with the fork's owner ("octo:fix"); Base is the
	// branch to bring it to.
	Head  string `json:"head"`
	Base  string `json:"base"`
	Body  string `json:"body,omitzero"`
	Draft bool   `json:"draft,omitzero"`
}

// CreatePullRequest opens a pull request, and returns it as GitHub opened
// it: its Head.SHA is the commit GitHub found the branch at, which is the
// branch's of that moment and may not be the one the caller last saw.
func (w *Writer) CreatePullRequest(
	ctx context.Context, owner, repo string, pull NewPullRequest,
) (*PullRequest, error) {
	var opened PullRequest
	if err := w.write(ctx, http.MethodPost, within(owner, repo, "pulls"), pull, &opened); err != nil {
		return nil, err
	}

	return &opened, nil
}

// AddLabels adds labels to an issue or to a pull request, by its number,
// beside the ones it has. With no label given, nothing is asked of GitHub.
func (w *Writer) AddLabels(ctx context.Context, owner, repo string, number int, labels []string) error {
	if len(labels) == 0 {
		return nil
	}

	return w.write(
		ctx, http.MethodPost, within(owner, repo, "issues", strconv.Itoa(number), "labels"),
		map[string][]string{"labels": labels}, nil,
	)
}
