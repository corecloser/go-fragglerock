package gandi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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
