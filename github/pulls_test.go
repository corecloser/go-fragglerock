package github_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/github"
)

const pullBody = `{
	"number": 7, "title": "Retire a key", "state": "open", "draft": true, "locked": false,
	"html_url": "https://github.com/octo/hello/pull/7",
	"user": {"login": "bot"},
	"head": {"label": "octo:fix", "ref": "fix", "sha": "aaaa", "repo": {"name": "hello", "full_name": "Octo/Hello"}},
	"base": {"label": "octo:main", "ref": "main", "sha": "bbbb", "repo": {"name": "hello", "full_name": "octo/hello"}}
}`

func pull() github.PullRequest {
	return github.PullRequest{
		Number: 7, Title: "Retire a key", State: "open", Draft: true,
		HTMLURL: "https://github.com/octo/hello/pull/7",
		Head: github.PullRequestBranch{
			Ref: "fix", SHA: "aaaa", Repo: &github.Repository{Name: "hello", FullName: "Octo/Hello"},
		},
		Base: github.PullRequestBranch{
			Ref: "main", SHA: "bbbb", Repo: &github.Repository{Name: "hello", FullName: "octo/hello"},
		},
	}
}

func pullReads() map[string]read {
	const gone = `{
		"number": 8, "title": "From a fork that is gone", "state": "open", "draft": false,
		"html_url": "https://github.com/octo/hello/pull/8",
		"head": {"ref": "patch", "sha": "cccc", "repo": null},
		"base": {"ref": "main", "sha": "bbbb", "repo": {"name": "hello", "full_name": "octo/hello"}}
	}`

	return map[string]read{
		"the open pull requests": {
			path: "/repos/octo/hello/pulls", query: "per_page=100&state=open",
			body: "[" + pullBody + "," + gone + "]",
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OpenPullRequests(ctx, "octo", "hello", "")
			},
			want: []github.PullRequest{pull(), {
				Number: 8, Title: "From a fork that is gone", State: "open",
				HTMLURL: "https://github.com/octo/hello/pull/8",
				Head:    github.PullRequestBranch{Ref: "patch", SHA: "cccc"},
				Base: github.PullRequestBranch{
					Ref: "main", SHA: "bbbb", Repo: &github.Repository{Name: "hello", FullName: "octo/hello"},
				},
			}},
		},
		"the open pull requests of one head": {
			path: "/repos/octo/hello/pulls", query: "head=octo%3Arelease%2F1.x&per_page=100&state=open",
			body: "[" + pullBody + "]",
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.OpenPullRequests(ctx, "octo", "hello", "octo:release/1.x")
			},
			want: []github.PullRequest{pull()},
		},
		"a branch's reference": {
			path: "/repos/octo/hello/git/ref/heads/release/1.x",
			body: `{
				"ref": "refs/heads/release/1.x", "node_id": "x",
				"object": {"type": "commit", "sha": "aaaa", "url": "https://example.org"}
			}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Ref(ctx, "octo", "hello", "heads/release/1.x")
			},
			want: &github.Ref{Ref: "refs/heads/release/1.x", Object: github.RefObject{SHA: "aaaa", Type: "commit"}},
		},
		"a comparison": {
			path: "/repos/octo/hello/compare/main...release/1.x",
			body: `{
				"status": "diverged", "ahead_by": 1, "behind_by": 42, "total_commits": 1,
				"commits": [{"sha": "aaaa"}], "files": []
			}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Compare(ctx, "octo", "hello", "main", "release/1.x")
			},
			want: &github.Comparison{Status: "diverged", AheadBy: 1, BehindBy: 42},
		},
		"a comparison of a base with slashes": {
			path: "/repos/octo/hello/compare/release/1.x...aaaa",
			body: `{"status": "identical", "ahead_by": 0, "behind_by": 0, "total_commits": 0}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Compare(ctx, "octo", "hello", "release/1.x", "aaaa")
			},
			want: &github.Comparison{Status: "identical"},
		},
		"a subscription": {
			path: "/repos/octo/hello/subscription",
			body: `{"subscribed": true, "ignored": false, "reason": null, "created_at": "2012-10-06T21:34:12Z"}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Subscription(ctx, "octo", "hello")
			},
			want: github.Subscription{Subscribed: true},
		},
		"a repository that is muted": {
			path: "/repos/octo/hello/subscription",
			body: `{"subscribed": false, "ignored": true}`,
			ask: func(ctx context.Context, reader *github.Reader) (any, error) {
				return reader.Subscription(ctx, "octo", "hello")
			},
			want: github.Subscription{Ignored: true},
		},
	}
}

func pullWrites() map[string]write {
	const repository = "/repos/octo/hello"

	opened := pull()

	return map[string]write{
		"a pull request": {
			method: http.MethodPost, path: repository + "/pulls",
			body:   `{"title": "Retire a key", "head": "fix", "base": "main", "body": "Why, and what."}`,
			answer: answer{status: http.StatusCreated, body: pullBody},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return writer.CreatePullRequest(ctx, "octo", "hello", github.NewPullRequest{
					Title: "Retire a key", Head: "fix", Base: "main", Body: "Why, and what.",
				})
			},
			want: &opened,
		},
		"a draft that says nothing": {
			method: http.MethodPost, path: repository + "/pulls",
			body:   `{"title": "Retire a key", "head": "octo:fix", "base": "main", "draft": true}`,
			answer: answer{status: http.StatusCreated, body: pullBody},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return writer.CreatePullRequest(ctx, "octo", "hello", github.NewPullRequest{
					Title: "Retire a key", Head: "octo:fix", Base: "main", Draft: true,
				})
			},
			want: &opened,
		},
		"labels": {
			method: http.MethodPost,
			path:   repository + "/issues/7/labels",
			body:   `{"labels": ["internal", "breaking"]}`,
			answer: answer{body: `[{"id": 1, "name": "internal"}, {"id": 2, "name": "breaking"}]`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.AddLabels(ctx, "octo", "hello", 7, []string{"internal", "breaking"}))
			},
		},
		"a subscription": {
			method: http.MethodPut, path: repository + "/subscription",
			body:   `{"subscribed": true, "ignored": false}`,
			answer: answer{body: `{"subscribed": true, "ignored": false}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetSubscription(ctx, "octo", "hello", github.Subscription{Subscribed: true}))
			},
		},
		"no subscription": {
			method: http.MethodDelete, path: repository + "/subscription", answer: answer{status: http.StatusNoContent},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetSubscription(ctx, "octo", "hello", github.Subscription{}))
			},
		},
		"a repository muted": {
			method: http.MethodPut, path: repository + "/subscription",
			body:   `{"subscribed": false, "ignored": true}`,
			answer: answer{body: `{"subscribed": false, "ignored": true}`},
			do: func(ctx context.Context, writer *github.Writer) (any, error) {
				return none(writer.SetSubscription(ctx, "octo", "hello", github.Subscription{Ignored: true}))
			},
		},
	}
}

// A comparison is of two names, a reference of one, and the head of a
// pull request of an owner and a branch: with one missing, one that steps
// out of its place in the path, or one that the dots of a comparison
// could be read into, nothing is asked.
func TestAComparisonAndAReferenceAreOfWholeNames(t *testing.T) {
	t.Parallel()

	for name, ask := range map[string]func(ctx context.Context, reader *github.Reader) error{
		"no base": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "", "fix")

			return err
		},
		"no head": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "main", "")

			return err
		},
		"neither": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "", "")

			return err
		},
		"a head that steps up": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "main", "fix/../../../other/repo")

			return err
		},
		"a base with an empty step": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "release//1", "fix")

			return err
		},
		"a base that is a dot": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", ".", "fix")

			return err
		},
		"a base that is two": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "..", "fix")

			return err
		},
		"a base that ends with a slash": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "a/", "fix")

			return err
		},
		"a base that ends with a dot": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "a/.", "fix")

			return err
		},
		"a head that is a dot": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "main", ".")

			return err
		},
		"a head that is two": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "main", "..")

			return err
		},
		"a head that starts with a slash": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "main", "/a")

			return err
		},
		"a head that starts with two dots": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "main", "../b")

			return err
		},
		"a base that ends with a dot of its own": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "a.", "fix")

			return err
		},
		"a head that begins with a dot": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "main", "release/.b")

			return err
		},
		"a base that is a comparison": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "a...b", "c")

			return err
		},
		"a head that is a comparison": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Compare(ctx, "octo", "hello", "a", "b...c")

			return err
		},
		"a head of a pull request with no owner": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.OpenPullRequests(ctx, "octo", "hello", "fix")

			return err
		},
		"a head of a pull request with an empty owner": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.OpenPullRequests(ctx, "octo", "hello", ":fix")

			return err
		},
		"a head of a pull request with no branch": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.OpenPullRequests(ctx, "octo", "hello", "octo:")

			return err
		},
		"no reference": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Ref(ctx, "octo", "hello", "")

			return err
		},
		"a reference that steps up": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Ref(ctx, "octo", "hello", "heads/../../contents/secret")

			return err
		},
		"a reference that ends with a slash": func(ctx context.Context, reader *github.Reader) error {
			_, err := reader.Ref(ctx, "octo", "hello", "heads/")

			return err
		},
	} {
		reader, came := answering(t, nil)

		if err := ask(t.Context(), reader); !errors.Is(err, fragglerock.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}

		if requests := came(); len(requests) != 0 {
			t.Errorf("%s: %+v was asked", name, requests)
		}
	}
}

// No label is nothing to add: GitHub wants one at least, and is not asked.
func TestNoLabelAsksNothing(t *testing.T) {
	t.Parallel()

	for _, labels := range [][]string{nil, {}} {
		writer, came := taking(t, nil)

		if err := writer.AddLabels(t.Context(), "octo", "hello", 7, labels); err != nil {
			t.Errorf("AddLabels with no label: %v", err)
		}

		if requests := came(); len(requests) != 0 {
			t.Errorf("AddLabels with no label asked %+v", requests)
		}
	}
}

// An account that has no subscription has the zero one, which GitHub says
// with a 404; any other refusal is one.
func TestNoSubscriptionIsTheZeroOne(t *testing.T) {
	t.Parallel()

	const path = "/repos/octo/hello/subscription"

	reader, _ := answering(t, map[string]answer{path: {
		status: http.StatusNotFound, body: `{"message":"Not Found","status":"404"}`,
	}})

	got, err := reader.Subscription(t.Context(), "octo", "hello")
	if err != nil || got != (github.Subscription{}) {
		t.Errorf("a 404: %+v, %v; want no subscription", got, err)
	}

	for status, sentinel := range map[int]error{
		http.StatusForbidden:           fragglerock.ErrUnauthorized,
		http.StatusUnauthorized:        fragglerock.ErrUnauthorized,
		http.StatusInternalServerError: nil,
	} {
		// What a refusal says is not read as a subscription.
		reader, _ := answering(t, map[string]answer{path: {
			status: status, body: `{"message":"no","subscribed":true,"ignored":true}`,
		}})

		got, err := reader.Subscription(t.Context(), "octo", "hello")

		refusal, refused := errors.AsType[*fragglerock.Error](err)
		if !refused || refusal.Status != status || got != (github.Subscription{}) {
			t.Errorf("a %d: %+v, %v; want the refusal and no subscription", status, got, err)
		}

		if sentinel != nil && !errors.Is(err, sentinel) {
			t.Errorf("a %d: err = %v, want %v", status, err, sentinel)
		}
	}
}
