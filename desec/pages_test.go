package desec_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/desec"
)

// pageSize is how many items deSEC gives at a time.
const pageSize = 500

// paged is a server that gives a list of so many items the way deSEC does:
// whole when it fits a page, refused when it does not and no cursor asks
// for a page of it, and else a page at a time, each naming the next one in
// its Link header. The links name deSEC's own host, where a test must not
// go. It says, in order, which cursors it was asked with.
func paged(t *testing.T, items int, item func(index int) any) (*httptest.Server, func() []string) {
	t.Helper()

	var (
		lock    sync.Mutex
		cursors []string
	)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()

		lock.Lock()

		if query.Has("cursor") {
			cursors = append(cursors, query.Get("cursor"))
		} else {
			cursors = append(cursors, "none")
		}

		lock.Unlock()

		if items > pageSize && !query.Has("cursor") {
			w.Header().Set("Link", `<https://desec.io`+r.URL.Path+`?cursor=>; rel="first"`)
			http.Error(w, `{"detail":"Pagination required."}`, http.StatusBadRequest)

			return
		}

		from := 0

		if cursor := query.Get("cursor"); cursor != "" {
			var err error

			from, err = strconv.Atoi(cursor)
			if err != nil {
				http.Error(w, "no such cursor", http.StatusNotFound)

				return
			}
		}

		until := min(from+pageSize, items)

		if items > pageSize {
			links := `<https://desec.io` + r.URL.Path + `?cursor=>; rel="first"`

			if from > 0 {
				links += fmt.Sprintf(`, <https://desec.io%s?cursor=%d>; rel="prev"`, r.URL.Path, max(from-pageSize, 0))
			}

			if until < items {
				links += fmt.Sprintf(`, <https://desec.io%s?cursor=%d>; rel="next"`, r.URL.Path, until)
			}

			w.Header().Set("Link", links)
		}

		page := make([]any, 0, until-from)
		for index := from; index < until; index++ {
			page = append(page, item(index))
		}

		_ = json.NewEncoder(w).Encode(page)
	}))
	t.Cleanup(srv.Close)

	return srv, func() []string {
		lock.Lock()
		defer lock.Unlock()

		return append([]string(nil), cursors...)
	}
}

// named is the name of each item of a list, and nil of a list that is nil.
func named[T any](items []T, name func(item T) string) []string {
	if items == nil {
		return nil
	}

	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, name(item))
	}

	return names
}

// lists is what reads each of the package's lists from a server, by its
// items' names.
func lists() map[string]func(t *testing.T, srv *httptest.Server) (names []string, err error) {
	return map[string]func(t *testing.T, srv *httptest.Server) (names []string, err error){
		"record sets": func(t *testing.T, srv *httptest.Server) ([]string, error) {
			t.Helper()

			client, err := desec.NewReader(srv.Client(), srv.URL+"/api/v1/", "secret")
			if err != nil {
				t.Fatal(err)
			}

			sets, err := client.ListRRsets(t.Context(), "example.org")

			return named(sets, func(set desec.RRset) string { return set.Subname }), err
		},
		"tokens": func(t *testing.T, srv *httptest.Server) ([]string, error) {
			t.Helper()

			admin, err := desec.NewAdmin(srv.Client(), srv.URL+"/api/v1/", "secret")
			if err != nil {
				t.Fatal(err)
			}

			tokens, err := admin.Tokens(t.Context())

			return named(tokens, func(token desec.Token) string { return token.Name }), err
		},
		"policies": func(t *testing.T, srv *httptest.Server) ([]string, error) {
			t.Helper()

			admin, err := desec.NewAdmin(srv.Client(), srv.URL+"/api/v1/", "secret")
			if err != nil {
				t.Fatal(err)
			}

			policies, err := admin.Policies(t.Context(), "3a6b94b5-d20e-40bd-a7cc-521f5c79fab3")

			return named(policies, func(policy desec.Policy) string { return *policy.Subname }), err
		},
	}
}

// numbered is the item at an index of a list, which reads as an item of
// any of the three: the name is where each of them has one.
func numbered(index int) any {
	name := "n" + strconv.Itoa(index)

	return map[string]any{"subname": name, "name": name, "type": "TXT", "records": []string{}}
}

// A list comes whole, whatever number of pages deSEC gives it in, and in
// deSEC's order: one request for a list of one page, one for each page of
// a longer one, and none without a cursor, which deSEC refuses for a long
// list.
func TestAListIsReadPageAfterPage(t *testing.T) {
	t.Parallel()

	asked := map[int][]string{
		0:    {""},
		3:    {""},
		500:  {""},
		501:  {"", "500"},
		1203: {"", "500", "1000"},
	}

	for what, read := range lists() {
		for items, cursors := range asked {
			t.Run(what+" "+strconv.Itoa(items), func(t *testing.T) {
				t.Parallel()

				srv, seen := paged(t, items, numbered)

				names, err := read(t, srv)
				if err != nil {
					t.Fatal(err)
				}

				if len(names) != items {
					t.Fatalf("%d items of %d", len(names), items)
				}

				for index, name := range names {
					if name != "n"+strconv.Itoa(index) {
						t.Fatalf("item %d is %q", index, name)
					}
				}

				if got := seen(); fmt.Sprint(got) != fmt.Sprint(cursors) {
					t.Errorf("asked with cursors %q, want %q", got, cursors)
				}
			})
		}
	}
}

// A list that goes on past the hundred pages read of one is an error, and
// no part of it comes: a deSEC that names a new page after every page is
// not read for ever.
func TestAListLongerThanIsRead(t *testing.T) {
	t.Parallel()

	for what, read := range lists() {
		t.Run(what, func(t *testing.T) {
			t.Parallel()

			// One item more than the hundred pages hold.
			srv, seen := paged(t, 100*pageSize+1, numbered)

			names, err := read(t, srv)
			if !errors.Is(err, fragglerock.ErrUnexpected) || names != nil {
				t.Fatalf("%d items, err = %v, want none and ErrUnexpected", len(names), err)
			}

			if got := len(seen()); got != 100 {
				t.Errorf("%d requests, want 100", got)
			}
		})
	}
}

// A list that holds exactly what a hundred pages hold is read whole: the
// bound is on what is past them.
func TestAListAsLongAsIsRead(t *testing.T) {
	t.Parallel()

	for what, read := range lists() {
		t.Run(what, func(t *testing.T) {
			t.Parallel()

			srv, seen := paged(t, 100*pageSize, numbered)

			names, err := read(t, srv)
			if err != nil || len(names) != 100*pageSize {
				t.Fatalf("%d items, %v", len(names), err)
			}

			if got := len(seen()); got != 100 {
				t.Errorf("%d requests, want 100", got)
			}
		})
	}
}

// ring is pages that each name the next of the cursors as the page after
// them, the last naming the first of them, and the list's first page
// naming that one too.
func ring(list, first string, others ...string) map[string]string {
	cursors := append([]string{first}, others...)
	next := map[string]string{"": `<` + list + `?cursor=` + first + `>; rel="next"`}

	for index, cursor := range cursors {
		next[cursor] = `<` + list + `?cursor=` + cursors[(index+1)%len(cursors)] + `>; rel="next"`
	}

	return next
}

// A next page that was read already is not read again: the list would
// never end. It is the first one, the one just read, or any before it,
// pages that name one another in a ring.
func TestAListWhoseNextPageIsNotANewOne(t *testing.T) {
	t.Parallel()

	const rrsets = "https://desec.io/api/v1/domains/example.org/rrsets/"

	// The next page each page names, by the cursor it is asked with; "*"
	// is any page.
	for name, test := range map[string]struct {
		next     map[string]string
		requests int
	}{
		"the same page":     {map[string]string{"*": `<` + rrsets + `?cursor=abc>; rel="next"`}, 2},
		"the first page":    {map[string]string{"*": `<` + rrsets + `?cursor=>; rel="next"`}, 1},
		"no cursor":         {map[string]string{"*": `<` + rrsets + `>; rel="next"`}, 1},
		"no URL":            {map[string]string{"*": `<https://desec.io/%zz?cursor=abc>; rel="next"`}, 1},
		"no target":         {map[string]string{"*": `<>; rel="next"`}, 1},
		"a ring of two":     {ring(rrsets, "a", "b"), 3},
		"a ring of three":   {ring(rrsets, "a", "b", "c"), 4},
		"back to the first": {map[string]string{"": `<` + rrsets + `?cursor=a>; rel="next"`, "a": `<` + rrsets + `?cursor=>; rel="next"`}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var (
				lock     sync.Mutex
				requests int
			)

			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				lock.Lock()
				requests++
				lock.Unlock()

				link, named := test.next[r.URL.Query().Get("cursor")]
				if !named {
					link = test.next["*"]
				}

				w.Header().Set("Link", link)
				_, _ = w.Write([]byte(`[{"subname":"www","type":"A","ttl":3600,"records":["192.0.2.1"]}]`))
			}))
			defer srv.Close()

			client, err := desec.NewReader(srv.Client(), srv.URL+"/api/v1/", "secret")
			if err != nil {
				t.Fatal(err)
			}

			// The deadline is what ends a list that would not.
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()

			sets, err := client.ListRRsets(ctx, "example.org")
			if !errors.Is(err, fragglerock.ErrUnexpected) || sets != nil {
				t.Fatalf("%d sets, err = %v, want none and ErrUnexpected", len(sets), err)
			}

			lock.Lock()
			defer lock.Unlock()

			if requests != test.requests {
				t.Errorf("%d requests, want %d", requests, test.requests)
			}
		})
	}
}
