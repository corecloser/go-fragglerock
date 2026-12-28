package gandi_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/gandi"
)

// A write answered with a redirect that net/http follows with a GET is
// refused with the redirect's status, and nothing more is asked: the read
// it would become is no answer to the write.
func TestARedirectedWriteIsNotAnsweredByARead(t *testing.T) {
	t.Parallel()

	for name, write := range map[string]func(ctx context.Context, writer *gandi.Writer) error{
		"a PUT": func(ctx context.Context, writer *gandi.Writer) error {
			return writer.SetNameservers(ctx, "example.org", []string{"ns1.example.net"})
		},
		"a POST": func(ctx context.Context, writer *gandi.Writer) error {
			return writer.CreateKey(ctx, "example.org", gandi.KeySpec{Algorithm: 13, Type: "ksk", PublicKey: "key"})
		},
		"a DELETE": func(ctx context.Context, writer *gandi.Writer) error {
			return writer.DeleteKey(ctx, "example.org", 7)
		},
	} {
		for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther} {
			t.Run(name+", "+http.StatusText(status), func(t *testing.T) {
				t.Parallel()

				var (
					lock  sync.Mutex
					asked []string
				)

				srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					lock.Lock()

					asked = append(asked, r.Method+" "+r.URL.Path)
					lock.Unlock()

					if r.URL.Path != "/moved" {
						w.Header().Set("Location", "/moved")
						w.WriteHeader(status)
					}
				}))
				defer srv.Close()

				writer, err := gandi.NewWriter(srv.Client(), srv.URL+"/v5/", "secret")
				if err != nil {
					t.Fatal(err)
				}

				err = write(t.Context(), writer)

				lock.Lock()
				defer lock.Unlock()

				var refusal *fragglerock.Error
				if !errors.As(err, &refusal) || refusal.Status != status || len(asked) != 1 {
					t.Errorf("err = %v after %v, want the refusal of a %d after one request", err, asked, status)
				}
			})
		}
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
			asks: "GET /v5/domain/domains/example.org/nameservers ",
			ask: func(ctx context.Context, httpClient *http.Client, baseURL string) error {
				reader, err := gandi.NewReader(httpClient, baseURL, "secret")
				if err != nil {
					return err
				}

				_, err = reader.Nameservers(ctx, "example.org")

				return err
			},
		},
		"a write": {
			asks: `PUT /v5/domain/domains/example.org/nameservers {"nameservers":["ns1.example.net"]}`,
			ask: func(ctx context.Context, httpClient *http.Client, baseURL string) error {
				writer, err := gandi.NewWriter(httpClient, baseURL, "secret")
				if err != nil {
					return err
				}

				return writer.SetNameservers(ctx, "example.org", []string{"ns1.example.net"})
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

				_, _ = io.WriteString(w, `["ns1.example.net"]`)
			}))
			defer elsewhere.Close()

			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen(&here, r)

				http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusTemporaryRedirect)
			}))
			defer srv.Close()

			if err := test.ask(t.Context(), srv.Client(), srv.URL+"/v5/domain/"); err != nil {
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
