package desec_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/desec"
)

// moved is a server that answers every request under the API's path with
// a redirect of one status to the same path under /moved, answers there
// with an empty object, and says, in order, what was asked of it.
func moved(t *testing.T, status int) (*httptest.Server, func() []string) {
	t.Helper()

	var (
		lock  sync.Mutex
		asked []string
	)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		lock.Lock()

		asked = append(asked, r.Method+" "+r.URL.Path+" "+string(body))
		lock.Unlock()

		if after, there := strings.CutPrefix(r.URL.Path, "/api/v1/"); there {
			w.Header().Set("Location", "/moved/"+after)
			w.WriteHeader(status)

			return
		}

		_, _ = io.WriteString(w, granted(r, body))
	}))
	t.Cleanup(srv.Close)

	return srv, func() []string {
		lock.Lock()
		defer lock.Unlock()

		return append([]string(nil), asked...)
	}
}

// net/http follows a 301, a 302 and a 303 with a GET, whatever was asked:
// followed, a write would be answered by a read of somewhere else, and
// that read's answer taken for the write's. Such a redirect of a write
// is its error, with nothing more asked. A 307 and a 308 ask the same again,
// which is the write still: it is followed, but for a creation that must
// not be sent twice. A read is followed as it was.
func TestARedirectedWriteIsNotAnsweredByARead(t *testing.T) {
	t.Parallel()

	const (
		followed = iota
		refused
		// once is a creation that is not sent a second time.
		once
	)

	for name, test := range map[string]struct {
		kind  int
		first string
		ask   func(ctx context.Context, httpClient *http.Client, baseURL string) error
	}{
		"a read": {
			kind: followed, first: "GET /api/v1/domains/example.org/ ",
			ask: func(ctx context.Context, httpClient *http.Client, baseURL string) error {
				reader, err := desec.NewReader(httpClient, baseURL, "secret")
				if err != nil {
					return err
				}

				_, err = reader.GetDomain(ctx, "example.org")

				return err
			},
		},
		"a POST": {
			kind: refused, first: `POST /api/v1/domains/ {"name":"example.org"}`,
			ask: func(ctx context.Context, httpClient *http.Client, baseURL string) error {
				writer, err := desec.NewWriter(httpClient, baseURL, "secret")
				if err != nil {
					return err
				}

				_, err = writer.CreateDomain(ctx, "example.org")

				return err
			},
		},
		"a PUT": {
			kind:  refused,
			first: `PUT /api/v1/domains/example.org/rrsets/ [{"subname":"www","type":"A","ttl":3600,"records":["192.0.2.1"]}]`,
			ask: func(ctx context.Context, httpClient *http.Client, baseURL string) error {
				writer, err := desec.NewWriter(httpClient, baseURL, "secret")
				if err != nil {
					return err
				}

				return writer.PutRRsets(ctx, "example.org", []desec.RRset{
					{Subname: "www", Type: "A", TTL: 3600, Records: []string{"192.0.2.1"}},
				})
			},
		},
		"a PATCH": {
			kind:  refused,
			first: `PATCH /api/v1/auth/tokens/one/ {"perm_create_domain":true,"perm_delete_domain":false,"perm_manage_tokens":false,"auto_policy":false}`,
			ask: func(ctx context.Context, httpClient *http.Client, baseURL string) error {
				admin, err := desec.NewAdmin(httpClient, baseURL, "secret")
				if err != nil {
					return err
				}

				return admin.SetTokenRights(ctx, "one", desec.TokenSpec{PermCreateDomain: true})
			},
		},
		"a DELETE": {
			kind: refused, first: "DELETE /api/v1/auth/tokens/one/policies/rrsets/two/ ",
			ask: func(ctx context.Context, httpClient *http.Client, baseURL string) error {
				admin, err := desec.NewAdmin(httpClient, baseURL, "secret")
				if err != nil {
					return err
				}

				return admin.DeletePolicy(ctx, "one", "two")
			},
		},
		"a creation sent once": {
			kind:  once,
			first: `POST /api/v1/auth/tokens/ {"name":"new","perm_create_domain":false,"perm_delete_domain":false,"perm_manage_tokens":false,"auto_policy":false}`,
			ask: func(ctx context.Context, httpClient *http.Client, baseURL string) error {
				admin, err := desec.NewAdmin(httpClient, baseURL, "secret")
				if err != nil {
					return err
				}

				_, err = admin.CreateToken(ctx, desec.TokenSpec{Name: "new"})

				return err
			},
		},
	} {
		for _, status := range []int{
			http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
			http.StatusTemporaryRedirect, http.StatusPermanentRedirect,
		} {
			t.Run(name+", "+http.StatusText(status), func(t *testing.T) {
				t.Parallel()

				srv, asked := moved(t, status)

				err := test.ask(t.Context(), srv.Client(), srv.URL+"/api/v1/")

				// The same again: the method and the body it was first
				// asked with.
				again := status == http.StatusTemporaryRedirect || status == http.StatusPermanentRedirect
				follows := test.kind == followed || (again && test.kind == refused)

				want := []string{test.first}
				if follows {
					method, rest, _ := strings.Cut(test.first, " ")
					want = append(want, method+" "+strings.Replace(rest, "/api/v1/", "/moved/", 1))
				}

				if got := asked(); strings.Join(got, "\n") != strings.Join(want, "\n") {
					t.Errorf("asked\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
				}

				if follows {
					if err != nil {
						t.Errorf("err = %v, want the answer of where it was sent", err)
					}

					return
				}

				var refusal *fragglerock.Error
				if !errors.As(err, &refusal) || refusal.Status != status {
					t.Errorf("err = %v, want the refusal of a %d", err, status)
				}
			})
		}
	}
}

// errPolicy is what a client's own policy refuses a redirect with.
var errPolicy = errors.New("no further")

// What the caller's client makes of a redirect is the caller's still: one
// that follows none is answered with the redirect, and one with no policy
// follows ten and no more, as net/http has it.
func TestTheCallersPolicyForARedirectIsKept(t *testing.T) {
	t.Parallel()

	t.Run("a client that follows none", func(t *testing.T) {
		t.Parallel()

		srv, asked := moved(t, http.StatusFound)

		httpClient := srv.Client()
		httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

		reader, err := desec.NewReader(httpClient, srv.URL+"/api/v1/", "secret")
		if err != nil {
			t.Fatal(err)
		}

		_, err = reader.GetDomain(t.Context(), "example.org")

		var refusal *fragglerock.Error
		if !errors.As(err, &refusal) || refusal.Status != http.StatusFound || len(asked()) != 1 {
			t.Errorf("err = %v after %d requests, want the refusal of a 302 after one", err, len(asked()))
		}
	})

	t.Run("a client that refuses one", func(t *testing.T) {
		t.Parallel()

		srv, asked := moved(t, http.StatusFound)

		httpClient := srv.Client()
		httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return errPolicy }

		reader, err := desec.NewReader(httpClient, srv.URL+"/api/v1/", "secret")
		if err != nil {
			t.Fatal(err)
		}

		if _, err = reader.GetDomain(t.Context(), "example.org"); !errors.Is(err, errPolicy) || len(asked()) != 1 {
			t.Errorf("err = %v after %d requests, want the policy's after one", err, len(asked()))
		}
	})

	// Its policy is asked of what is followed, and a write that would
	// become a read is not: no policy brings that back.
	t.Run("a client that follows all, of a write", func(t *testing.T) {
		t.Parallel()

		srv, asked := moved(t, http.StatusFound)

		httpClient := srv.Client()
		httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return nil }

		writer, err := desec.NewWriter(httpClient, srv.URL+"/api/v1/", "secret")
		if err != nil {
			t.Fatal(err)
		}

		_, err = writer.CreateDomain(t.Context(), "example.org")

		var refusal *fragglerock.Error
		if !errors.As(err, &refusal) || refusal.Status != http.StatusFound || len(asked()) != 1 {
			t.Errorf("err = %v after %d requests, want the refusal of a 302 after one", err, len(asked()))
		}
	})

	t.Run("a client with no policy", func(t *testing.T) {
		t.Parallel()

		var (
			lock  sync.Mutex
			count int
		)

		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			lock.Lock()
			count++
			lock.Unlock()

			http.Redirect(w, r, r.URL.Path, http.StatusFound)
		}))
		defer srv.Close()

		reader, err := desec.NewReader(srv.Client(), srv.URL+"/api/v1/", "secret")
		if err != nil {
			t.Fatal(err)
		}

		_, err = reader.GetDomain(t.Context(), "example.org")

		lock.Lock()
		defer lock.Unlock()

		if err == nil || !strings.Contains(err.Error(), "stopped after 10 redirects") || count != 10 {
			t.Errorf("err = %v after %d requests, want net/http's stop after ten", err, count)
		}
	})
}
