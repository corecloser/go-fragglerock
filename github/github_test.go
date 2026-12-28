package github_test

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/github"
)

// request is one request a server was asked, as it came.
type request struct {
	method string
	// path is the path as the URL wrote it, escapes and all.
	path   string
	query  string
	header http.Header
}

// answer is what a server answers one path with. A status of zero is a
// 200.
type answer struct {
	status int
	header http.Header
	body   string
}

// answering is a server that stands for GitHub's API at /api/v3/, the way
// a GitHub Enterprise Server has it, and answers each path with what the
// test gives for it, and any other with GitHub's 404. It returns a reader
// of it, and what says the requests that came, in order.
func answering(t *testing.T, answers map[string]answer) (*github.Reader, func() []request) {
	t.Helper()

	var (
		lock sync.Mutex
		came []request
	)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lock.Lock()

		came = append(came, request{
			method: r.Method,
			path:   strings.TrimPrefix(r.URL.EscapedPath(), "/api/v3"),
			query:  r.URL.RawQuery,
			header: r.Header.Clone(),
		})
		lock.Unlock()

		given, known := answers[strings.TrimPrefix(r.URL.EscapedPath(), "/api/v3")]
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

	reader, err := github.NewReader(srv.Client(), srv.URL+"/api/v3/", "secret")
	if err != nil {
		t.Fatal(err)
	}

	return reader, func() []request {
		lock.Lock()
		defer lock.Unlock()

		return append([]request(nil), came...)
	}
}

// Every request says which of GitHub's media types and which version of
// its API it is written for, and carries the token the way GitHub reads
// one.
func TestWhatEveryRequestCarries(t *testing.T) {
	t.Parallel()

	reader, came := answering(t, map[string]answer{"/repos/octo/hello": {body: `{"name":"hello"}`}})

	if _, err := reader.Repository(t.Context(), "octo", "hello"); err != nil {
		t.Fatal(err)
	}

	asked := came()
	if len(asked) != 1 {
		t.Fatalf("%d requests, want 1", len(asked))
	}

	for name, want := range map[string]string{
		"Accept":               "application/vnd.github+json",
		"X-GitHub-Api-Version": "2022-11-28",
		"Authorization":        "Bearer secret",
	} {
		if got := asked[0].header.Values(name); !reflect.DeepEqual(got, []string{want}) {
			t.Errorf("%s: %q, want %q alone", name, got, want)
		}
	}

	if asked[0].method != http.MethodGet || asked[0].query != "" {
		t.Errorf("asked %s with %q", asked[0].method, asked[0].query)
	}
}

// A reader is made of an https base URL, a client and a token, and of
// nothing less. The caller's HTTP client is its own still, whatever was
// made of it.
func TestWhatAReaderIsMadeOf(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		client *http.Client
		base   string
		token  string
	}{
		"no client":             {nil, github.DefaultBaseURL, "secret"},
		"no token":              {http.DefaultClient, github.DefaultBaseURL, ""},
		"cleartext":             {http.DefaultClient, "http://api.github.com/", "secret"},
		"no base URL":           {http.DefaultClient, "", "secret"},
		"a query in the base":   {http.DefaultClient, "https://api.github.com/?per_page=1", "secret"},
		"a user in the base":    {http.DefaultClient, "https://octo@api.github.com/", "secret"},
		"a base that is no URL": {http.DefaultClient, "https://api.github.com/%zz", "secret"},
	} {
		reader, err := github.NewReader(test.client, test.base, test.token)
		if !errors.Is(err, fragglerock.ErrInvalid) || reader != nil {
			t.Errorf("%s: reader %v, err %v; want none, and ErrInvalid", name, reader, err)
		}
	}

	if _, err := github.NewReader(http.DefaultClient, github.DefaultBaseURL, "secret"); err != nil {
		t.Errorf("github.com's API: %v", err)
	}

	mine := &http.Client{}
	if _, err := github.NewReader(mine, github.DefaultBaseURL, "secret"); err != nil ||
		!reflect.DeepEqual(mine, &http.Client{}) {
		t.Errorf("err = %v, and the caller's client is now %+v", err, mine)
	}
}

// A redirect to another host takes the request there and not the token:
// the host is told apart by its port too, which net/http's own rule for
// an Authorization header is not. It is so of a read, and of a write that
// a 307 has asked again of the other host, with its method and its body.
func TestARedirectElsewhereCarriesNoToken(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		asks string
		ask  func(ctx context.Context, httpClient *http.Client, baseURL string) error
	}{
		"a read": {
			asks: "GET /repos/octo/hello ",
			ask: func(ctx context.Context, httpClient *http.Client, baseURL string) error {
				reader, err := github.NewReader(httpClient, baseURL, "secret")
				if err != nil {
					return err
				}

				_, err = reader.Repository(ctx, "octo", "hello")

				return err
			},
		},
		"a write": {
			asks: `PUT /repos/octo/hello/topics {"names":["dns"]}`,
			ask: func(ctx context.Context, httpClient *http.Client, baseURL string) error {
				writer, err := github.NewWriter(httpClient, baseURL, "secret")
				if err != nil {
					return err
				}

				return writer.ReplaceTopics(ctx, "octo", "hello", []string{"dns"})
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var (
				lock sync.Mutex
				// What each host was asked, and with which Authorization.
				here, there []string
			)

			seen := func(came *[]string, r *http.Request) {
				body, _ := io.ReadAll(r.Body)

				lock.Lock()
				defer lock.Unlock()

				*came = append(*came, r.Method+" "+r.URL.Path+" "+string(body)+" as "+r.Header.Get("Authorization"))
			}

			elsewhere := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen(&there, r)

				_, _ = io.WriteString(w, `{"name":"hello"}`)
			}))
			defer elsewhere.Close()

			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen(&here, r)

				http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusTemporaryRedirect)
			}))
			defer srv.Close()

			if err := test.ask(t.Context(), srv.Client(), srv.URL+"/"); err != nil {
				t.Fatal(err)
			}

			lock.Lock()
			defer lock.Unlock()

			if !slices.Equal(here, []string{test.asks + " as Bearer secret"}) ||
				!slices.Equal(there, []string{test.asks + " as "}) {
				t.Errorf("the API was asked %q, and the other host %q", here, there)
			}
		})
	}
}

// A refusal says what GitHub said: the message of its answer, and the
// answer as it came when it is none of GitHub's own.
func TestARefusalSaysWhatGitHubSaid(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("no ", 4<<10)

	for name, test := range map[string]struct {
		body string
		want string
	}{
		"one of GitHub's": {
			`{"message":"Resource not accessible by personal access token","documentation_url":"https://docs.github.com/rest","status":"403"}`,
			"Resource not accessible by personal access token",
		},
		"JSON with no message": {`{"error":"teapot"}`, `{"error":"teapot"}`},
		"a message that is no text": {
			`{"message":{"text":"teapot"}}`, `{"message":{"text":"teapot"}}`,
		},
		"no JSON":        {"<html>Bad Gateway</html>\n", "<html>Bad Gateway</html>"},
		"nothing":        {"", ""},
		"a long message": {`{"message":"` + long + `"}`, strings.TrimSpace(long[:4<<10])},
	} {
		reader, _ := answering(t, map[string]answer{
			"/repos/octo/hello": {status: http.StatusForbidden, body: test.body},
		})

		_, err := reader.Repository(t.Context(), "octo", "hello")

		var refusal *fragglerock.Error
		if !errors.As(err, &refusal) {
			t.Fatalf("%s: err = %v, want a refusal", name, err)
		}

		if refusal.Message != test.want {
			t.Errorf("%s: message %q, want %q", name, refusal.Message, test.want)
		}

		if refusal.Vendor != "GitHub" || refusal.Method != http.MethodGet || refusal.Path != "repos/octo/hello" ||
			refusal.Status != http.StatusForbidden || !errors.Is(err, fragglerock.ErrUnauthorized) {
			t.Errorf("%s: refusal %+v", name, refusal)
		}
	}
}

// An environment's name may hold slashes, and is one name of the path
// all the same: GitHub's API description asks that "any slashes in the
// name must be replaced with %2F", and that is what is sent, with every
// other character escaped as in any name.
func TestAnEnvironmentWithASlashIsOneNameOfThePath(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	for name, written := range map[string]string{
		"release/eu":       "release%2Feu",
		"release/eu/west":  "release%2Feu%2Fwest",
		"a b/c%2Fd":        "a%20b%2Fc%252Fd",
		"release/…/?x=1#y": "release%2F%E2%80%A6%2F%3Fx=1%23y",
		"production":       "production",
	} {
		under := "/repos/octo/hello/environments/" + written

		reader, read := answering(t, map[string]answer{
			under + "/secrets":                    {body: `{"total_count":0,"secrets":[]}`},
			under + "/deployment-branch-policies": {body: `{"total_count":0,"branch_policies":[]}`},
		})

		if _, err := reader.EnvironmentSecrets(ctx, "octo", "hello", name); err != nil {
			t.Errorf("%q: the secrets: %v", name, err)
		}

		if _, err := reader.DeploymentBranchPolicies(ctx, "octo", "hello", name); err != nil {
			t.Errorf("%q: the policies: %v", name, err)
		}

		writer, wrote := taking(t, map[string]answer{
			under:                                   {body: `{}`},
			under + "/deployment-branch-policies":   {body: `{"id":7,"name":"v*","type":"tag"}`},
			under + "/deployment-branch-policies/7": {status: http.StatusNoContent},
		})

		if err := writer.SetEnvironment(ctx, "octo", "hello", name, github.EnvironmentSettings{}); err != nil {
			t.Errorf("%q: the settings: %v", name, err)
		}

		if _, err := writer.CreateDeploymentBranchPolicy(ctx, "octo", "hello", name, "v*", "tag"); err != nil {
			t.Errorf("%q: a policy made: %v", name, err)
		}

		if err := writer.DeleteDeploymentBranchPolicy(ctx, "octo", "hello", name, 7); err != nil {
			t.Errorf("%q: a policy removed: %v", name, err)
		}

		var paths []string

		for _, came := range read() {
			paths = append(paths, came.path)
		}

		for _, came := range wrote() {
			paths = append(paths, came.path)
		}

		want := []string{
			under + "/secrets", under + "/deployment-branch-policies",
			under, under + "/deployment-branch-policies", under + "/deployment-branch-policies/7",
		}
		if !slices.Equal(paths, want) {
			t.Errorf("%q: the paths asked were %q, want %q", name, paths, want)
		}
	}
}

// An owner and a repository are each one name of the path, a branch and
// a path in a tree are names with slashes between them, and an
// environment is one name that may hold slashes: one that would make the
// request another path's is refused, and nothing is sent.
func TestANameThatIsNoStepOfThePath(t *testing.T) {
	t.Parallel()

	reader, came := answering(t, nil)
	ctx := t.Context()

	for name, ask := range map[string]func() error{
		"no owner": func() error { _, err := reader.Repository(ctx, "", "hello"); return err },
		"an owner with a slash": func() error {
			_, err := reader.Repository(ctx, "octo/hello", "hooks")

			return err
		},
		"a repository that steps up": func() error { _, err := reader.Rulesets(ctx, "octo", ".."); return err },
		"a repository that stays":    func() error { _, err := reader.Pages(ctx, "octo", "."); return err },
		"no environment": func() error {
			_, err := reader.EnvironmentSecrets(ctx, "octo", "hello", "")

			return err
		},
		"an environment with an empty name in it": func() error {
			_, err := reader.EnvironmentSecrets(ctx, "octo", "hello", "release//eu")

			return err
		},
		"an environment from the root": func() error {
			_, err := reader.EnvironmentSecrets(ctx, "octo", "hello", "/release")

			return err
		},
		"an environment that ends with a slash": func() error {
			_, err := reader.DeploymentBranchPolicies(ctx, "octo", "hello", "release/")

			return err
		},
		"an environment that steps up": func() error {
			_, err := reader.EnvironmentSecrets(ctx, "octo", "hello", "release/../../../../orgs/octo")

			return err
		},
		"an environment that stays": func() error {
			_, err := reader.DeploymentBranchPolicies(ctx, "octo", "hello", "release/./eu")

			return err
		},
		"an environment with a slash and a backslash": func() error {
			_, err := reader.EnvironmentSecrets(ctx, "octo", "hello", `release/eu\west`)

			return err
		},
		"a repository named as environments are": func() error {
			_, err := reader.Rulesets(ctx, "octo", "environments/release")

			return err
		},
		"an environment with a backslash": func() error {
			_, err := reader.DeploymentBranchPolicies(ctx, "octo", "hello", `release\eu`)

			return err
		},
		"no branch": func() error { _, err := reader.Branch(ctx, "octo", "hello", ""); return err },
		"a branch that steps up": func() error {
			_, err := reader.Branch(ctx, "octo", "hello", "../../../orgs/octo")

			return err
		},
		"a branch with an empty name in it": func() error {
			_, err := reader.Branch(ctx, "octo", "hello", "release//1.0")

			return err
		},
		"no file": func() error { _, err := reader.File(ctx, "octo", "hello", "", ""); return err },
		"a file from the root": func() error {
			_, err := reader.File(ctx, "octo", "hello", "/README.md", "")

			return err
		},
		"a file that steps up": func() error {
			_, err := reader.File(ctx, "octo", "hello", "docs/../../other/contents/README.md", "")

			return err
		},
		"a directory that ends with a slash": func() error {
			_, err := reader.Directory(ctx, "octo", "hello", ".github/workflows/", "")

			return err
		},
	} {
		if err := ask(); !errors.Is(err, fragglerock.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}

	if asked := came(); len(asked) != 0 {
		t.Errorf("%d requests were sent: %+v", len(asked), asked)
	}
}
