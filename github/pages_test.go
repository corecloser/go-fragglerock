package github_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/github"
)

// paged is a server that gives a list of so many items the way GitHub
// does: so many a page as it is asked for, each page naming the next one
// in its Link header, an array or an object that holds the array under a
// name. The links name GitHub's own host and its own path for the list,
// which is not the one asked, as GitHub's do; a test must go to neither.
// It says, in order, the queries it was asked with.
func paged(t *testing.T, items int, under string, next func(page int) int) (*httptest.Server, func() []string) {
	t.Helper()

	var (
		lock    sync.Mutex
		queries []string
	)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()

		lock.Lock()

		queries = append(queries, r.URL.RawQuery)
		lock.Unlock()

		// The path the links name is GitHub's, and nothing is there.
		if strings.HasPrefix(r.URL.Path, "/repositories/") {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)

			return
		}

		size, err := strconv.Atoi(query.Get("per_page"))
		if err != nil {
			size = 30
		}

		page := 1
		if query.Has("page") {
			page, _ = strconv.Atoi(query.Get("page"))
		}

		from := min((page-1)*size, items)
		until := min(from+size, items)

		if until < items {
			following := query
			following.Set("page", strconv.Itoa(next(page)))
			w.Header().Set("Link", fmt.Sprintf(
				`<https://api.github.com/repositories/1296269/things?%s>; rel="next", `+
					`<https://api.github.com/repositories/1296269/things?page=99>; rel="last"`,
				following.Encode(),
			))
		}

		names := make([]map[string]any, 0, until-from)
		for index := from; index < until; index++ {
			names = append(names, map[string]any{"name": "s" + strconv.Itoa(index), "id": index, "title": "k"})
		}

		if under == "" {
			_ = json.NewEncoder(w).Encode(names)

			return
		}

		_ = json.NewEncoder(w).Encode(map[string]any{"total_count": items, under: names})
	}))
	t.Cleanup(srv.Close)

	return srv, func() []string {
		lock.Lock()
		defer lock.Unlock()

		return append([]string(nil), queries...)
	}
}

func after(page int) int { return page + 1 }

// A list comes whole and in GitHub's order, whatever number of pages
// GitHub gives it in, an array or an object that holds one: a hundred
// items are asked for at a time, one request for each page, and each page
// after the first is asked for with what the link of the one before says,
// of the path of the list and not of the link's.
func TestAListIsReadPageAfterPage(t *testing.T) {
	t.Parallel()

	for _, items := range []int{0, 1, 100, 101, 250, 300} {
		for _, under := range []string{"", "secrets"} {
			srv, asked := paged(t, items, under, after)

			reader, err := github.NewReader(srv.Client(), srv.URL+"/", "secret")
			if err != nil {
				t.Fatal(err)
			}

			var names []string

			if under == "" {
				keys, listErr := reader.DeployKeys(t.Context(), "octo", "hello")
				if listErr != nil {
					t.Fatalf("%d items: %v", items, listErr)
				}

				for _, key := range keys {
					names = append(names, "s"+strconv.FormatInt(key.ID, 10))
				}
			} else {
				secrets, listErr := reader.Secrets(t.Context(), "octo", "hello")
				if listErr != nil {
					t.Fatalf("%d items under %q: %v", items, under, listErr)
				}

				for _, secret := range secrets {
					names = append(names, secret.Name)
				}
			}

			if len(names) != items {
				t.Fatalf("%d items under %q: read %d", items, under, len(names))
			}

			for index, name := range names {
				if name != "s"+strconv.Itoa(index) {
					t.Fatalf("%d items under %q: item %d is %q", items, under, index, name)
				}
			}

			want := []string{"per_page=100"}
			for page := 2; (page-1)*100 < items; page++ {
				want = append(want, "page="+strconv.Itoa(page)+"&per_page=100")
			}

			if got := asked(); !reflect.DeepEqual(got, want) {
				t.Errorf("%d items under %q: asked %q, want %q", items, under, got, want)
			}
		}
	}
}

// What a list is asked with beside its paging is asked of every page of
// it.
func TestAListKeepsItsQuestionOnEveryPage(t *testing.T) {
	t.Parallel()

	srv, asked := paged(t, 150, "", after)

	reader, err := github.NewReader(srv.Client(), srv.URL+"/", "secret")
	if err != nil {
		t.Fatal(err)
	}

	issues, err := reader.OpenIssues(t.Context(), "octo", "hello", "app/renovate")
	if err != nil || len(issues) != 150 {
		t.Fatalf("%d issues, %v", len(issues), err)
	}

	want := []string{
		"creator=app%2Frenovate&per_page=100&state=open",
		"creator=app%2Frenovate&page=2&per_page=100&state=open",
	}
	if got := asked(); !reflect.DeepEqual(got, want) {
		t.Errorf("asked %q, want %q", got, want)
	}
}

// A list whose pages name one another as the next, or one that names
// itself, is an error after each was read once, and so is one that goes
// on past the hundred pages read of one: none is read for ever.
func TestAListThatDoesNotEnd(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		next     func(page int) int
		requests int
	}{
		// The first page is asked for with no number, and is read again
		// when a link gives it one.
		"the first names itself":     {func(page int) int { return page }, 2},
		"the second names itself":    {func(int) int { return 2 }, 2},
		"two that name one another":  {func(page int) int { return 3 - page }, 3},
		"the fifth names the second": {func(page int) int { return map[bool]int{true: 2, false: page + 1}[page == 5] }, 5},
		"more pages than are read":   {after, 100},
	} {
		for _, under := range []string{"", "environments"} {
			// More items than the hundred pages hold.
			srv, asked := paged(t, 100*100+1, under, test.next)

			reader, err := github.NewReader(srv.Client(), srv.URL+"/", "secret")
			if err != nil {
				t.Fatal(err)
			}

			var listErr error

			if under == "" {
				var keys []github.DeployKey

				keys, listErr = reader.DeployKeys(t.Context(), "octo", "hello")
				if keys != nil {
					t.Errorf("%s: %d keys came with the error", name, len(keys))
				}
			} else {
				var environments []github.Environment

				environments, listErr = reader.Environments(t.Context(), "octo", "hello")
				if environments != nil {
					t.Errorf("%s: %d environments came with the error", name, len(environments))
				}
			}

			if !errors.Is(listErr, fragglerock.ErrUnexpected) {
				t.Errorf("%s: err = %v, want ErrUnexpected", name, listErr)
			}

			if got := len(asked()); got != test.requests {
				t.Errorf("%s: %d requests, want %d", name, got, test.requests)
			}
		}
	}
}

// A next page that a link names with no query is no page to ask for: it
// would be the first again. A link with no target at all is one, and not
// the end of the list.
func TestANextPageWithNoQuery(t *testing.T) {
	t.Parallel()

	for _, link := range []string{
		`<https://api.github.com/repositories/1296269/keys>; rel="next"`,
		`<https://api.github.com/repositories/1296269/keys?>; rel="next"`,
		`<https://api.github.com/%zz?page=2>; rel="next"`,
		`<>; rel="next"`,
	} {
		reader, came := answering(t, map[string]answer{
			"/repos/octo/hello/keys": {header: http.Header{"Link": {link}}, body: `[{"id": 1}]`},
		})

		keys, err := reader.DeployKeys(t.Context(), "octo", "hello")
		if !errors.Is(err, fragglerock.ErrUnexpected) || keys != nil {
			t.Errorf("%s: %d keys, err %v; want none, and ErrUnexpected", link, len(keys), err)
		}

		if asked := came(); len(asked) != 1 {
			t.Errorf("%s: %d requests, want 1", link, len(asked))
		}
	}
}

// A link is the next page by its first rel alone: one whose second rel
// says next is of another relation, and ends the list.
func TestALinkWhoseSecondRelIsNext(t *testing.T) {
	t.Parallel()

	reader, came := answering(t, map[string]answer{
		"/repos/octo/hello/keys": {
			header: http.Header{"Link": {
				`<https://api.github.com/repositories/1296269/keys?per_page=100&page=7>; rel="prev"; rel="next"`,
			}},
			body: `[{"id": 1}]`,
		},
	})

	keys, err := reader.DeployKeys(t.Context(), "octo", "hello")
	if err != nil || len(keys) != 1 {
		t.Fatalf("%d keys, %v; want the one key of the one page", len(keys), err)
	}

	if asked := came(); len(asked) != 1 {
		t.Errorf("%d requests, want 1", len(asked))
	}
}

// A list that holds exactly what a hundred pages hold is read whole: the
// bound is on what is past them.
func TestAListAsLongAsIsRead(t *testing.T) {
	t.Parallel()

	srv, asked := paged(t, 100*100, "", after)

	reader, err := github.NewReader(srv.Client(), srv.URL+"/", "secret")
	if err != nil {
		t.Fatal(err)
	}

	keys, err := reader.DeployKeys(t.Context(), "octo", "hello")
	if err != nil || len(keys) != 100*100 {
		t.Fatalf("%d keys, %v", len(keys), err)
	}

	if got := len(asked()); got != 100 {
		t.Errorf("%d requests, want 100", got)
	}
}

// A page that is not the list GitHub documents is an error: an object
// with no list under the name, an array where an object is documented,
// and the reverse.
func TestAPageThatIsNoList(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		path string
		body string
		ask  func(reader *github.Reader) error
	}{
		"no list under the name": {
			"/repos/octo/hello/actions/secrets", `{"total_count": 0}`,
			func(reader *github.Reader) error { _, err := reader.Secrets(t.Context(), "octo", "hello"); return err },
		},
		"an array for an object": {
			"/repos/octo/hello/actions/secrets", `[{"name": "KEY"}]`,
			func(reader *github.Reader) error { _, err := reader.Secrets(t.Context(), "octo", "hello"); return err },
		},
		"what is under the name is no list": {
			"/repos/octo/hello/environments", `{"environments": {"name": "release"}}`,
			func(reader *github.Reader) error {
				_, err := reader.Environments(t.Context(), "octo", "hello")

				return err
			},
		},
		"an object for an array": {
			"/repos/octo/hello/keys", `{"keys": [{"id": 1}]}`,
			func(reader *github.Reader) error {
				_, err := reader.DeployKeys(t.Context(), "octo", "hello")
				return err
			},
		},
		"no JSON": {
			"/repos/octo/hello/keys", `<html>`,
			func(reader *github.Reader) error {
				_, err := reader.DeployKeys(t.Context(), "octo", "hello")
				return err
			},
		},
	} {
		reader, _ := answering(t, map[string]answer{test.path: {body: test.body}})

		if err := test.ask(reader); !errors.Is(err, fragglerock.ErrUnexpected) {
			t.Errorf("%s: err = %v, want ErrUnexpected", name, err)
		}
	}
}
