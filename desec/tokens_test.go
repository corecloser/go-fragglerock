package desec_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/desec"
)

// again is a transport that sends a request again, three times at most,
// whenever its attempt failed or was answered with a 502, whatever the
// request is: every one whose body it can read again, which is what
// net/http has a transport ask.
type again struct{ base http.RoundTripper }

func (a again) RoundTrip(req *http.Request) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		resp, err := a.base.RoundTrip(req)

		failed := err != nil || resp == nil || resp.StatusCode == http.StatusBadGateway
		if !failed || attempt == 3 || (req.Body != nil && req.GetBody == nil) {
			return resp, err
		}

		if resp != nil {
			_ = resp.Body.Close()
		}

		if req.GetBody != nil {
			body, bodyErr := req.GetBody()
			if bodyErr != nil {
				return nil, errors.Join(err, bodyErr)
			}

			req = req.Clone(req.Context())
			req.Body = body
		}
	}
}

// A token is created by one request, on a client that sends every request
// again: deSEC made the token before its answer was lost, and a second
// request would make a second one. The same client does send a read again.
func TestATokenIsCreatedByOneRequest(t *testing.T) {
	t.Parallel()

	for name, lose := range map[string]func(http.ResponseWriter){
		"a gateway's error": func(w http.ResponseWriter) { http.Error(w, "bad gateway", http.StatusBadGateway) },
		"a dropped connection": func(w http.ResponseWriter) {
			hijacker, ok := w.(http.Hijacker)
			if !ok {
				return
			}

			if conn, _, err := hijacker.Hijack(); err == nil {
				_ = conn.Close()
			}
		},
	} {
		var creations, reads atomic.Int32

		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost:
				creations.Add(1)
				lose(w)
			case reads.Add(1) == 1:
				lose(w)
			default:
				_, _ = w.Write([]byte(`[{"id": "1", "name": "infra-plan"}]`))
			}
		}))
		t.Cleanup(srv.Close)

		client := srv.Client()
		client.Transport = again{base: client.Transport}

		admin, err := desec.NewAdmin(client, srv.URL+"/api/v1/", "admin")
		if err != nil {
			t.Fatal(err)
		}

		if _, err = admin.CreateToken(t.Context(), desec.TokenSpec{Name: "infra-plan"}); err == nil ||
			creations.Load() != 1 {
			t.Errorf("%s: CreateToken = %v, after %d requests, want an error after 1", name, err, creations.Load())
		}

		if held, readErr := admin.Tokens(t.Context()); readErr != nil || len(held) != 1 || reads.Load() != 2 {
			t.Errorf(
				"%s: Tokens = %v, %v, after %d requests, want the tokens after 2",
				name,
				held,
				readErr,
				reads.Load(),
			)
		}
	}
}

// Whether the account holds a zone is asked with the token that manages
// tokens, of the zone and of nothing more: a zone deSEC does not find is
// not held, and any other refusal is that refusal.
func TestWhetherTheAccountHoldsAZone(t *testing.T) {
	t.Parallel()

	var asked atomic.Value

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Store(r.Method + " " + r.URL.Path + " as " + r.Header.Get("Authorization"))

		switch r.URL.Path {
		case "/api/v1/domains/example.org/", "/api/v1/domains/EXAMPLE.org./":
			_, _ = w.Write([]byte(`{"name":"example.org","keys":[]}`))
		case "/api/v1/domains/rooted.org/":
			_, _ = w.Write([]byte(`{"name":"Rooted.ORG.","keys":[]}`))
		case "/api/v1/domains/other.org/":
			_, _ = w.Write([]byte(`{"name":"another.org","keys":[]}`))
		case "/api/v1/domains/longer.org/":
			_, _ = w.Write([]byte(`{"name":"www.longer.org","keys":[]}`))
		case "/api/v1/domains/unnamed.org/":
			_, _ = w.Write([]byte(`{}`))
		case "/api/v1/domains/down.org/":
			_, _ = w.Write([]byte(`{"detail":"We are down for maintenance."}`))
		case "/api/v1/domains/null.org/":
			_, _ = w.Write([]byte(`null`))
		case "/api/v1/domains/absent.org/":
			http.Error(w, `{"detail":"Not found."}`, http.StatusNotFound)
		case "/api/v1/domains/portal.org/":
			_, _ = w.Write([]byte(`<html>a portal</html>`))
		case "/api/v1/domains/empty.org/":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "down", http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()

	admin, err := desec.NewAdmin(srv.Client(), srv.URL+"/api/v1/", "root")
	if err != nil {
		t.Fatal(err)
	}

	if held, hasErr := admin.HasDomain(t.Context(), "example.org"); hasErr != nil || !held {
		t.Errorf("a zone held: %t, %v", held, hasErr)
	}

	if got, want := asked.Load(), "GET /api/v1/domains/example.org/ as Token root"; got != want {
		t.Errorf("asked %q, want %q", got, want)
	}

	if held, hasErr := admin.HasDomain(t.Context(), "absent.org"); hasErr != nil || held {
		t.Errorf("a zone not held: %t, %v", held, hasErr)
	}

	// The zone is the one asked by its name as DNS reads one: in any
	// case, with the root's dot or without.
	for _, name := range []string{"EXAMPLE.org.", "rooted.org"} {
		if held, hasErr := admin.HasDomain(t.Context(), name); hasErr != nil || !held {
			t.Errorf("%s: %t, %v; want a zone held", name, held, hasErr)
		}
	}

	// A success that is not the zone is not a zone held: no JSON, JSON
	// that names no zone, or one that names another.
	for _, name := range []string{
		"portal.org", "empty.org", "null.org", "unnamed.org", "down.org", "other.org", "longer.org",
	} {
		if held, hasErr := admin.HasDomain(t.Context(), name); held || !errors.Is(hasErr, fragglerock.ErrUnexpected) {
			t.Errorf("%s: %t, %v; want false and ErrUnexpected", name, held, hasErr)
		}
	}

	var refusal *fragglerock.Error
	if held, hasErr := admin.HasDomain(t.Context(), "broken.org"); held || !errors.As(hasErr, &refusal) ||
		refusal.Status != http.StatusServiceUnavailable {
		t.Errorf("a zone deSEC cannot say of: %t, %v", held, hasErr)
	}
}

// None of the three is another by a conversion: one made with a token
// that only looks does not become what writes, with that token.
func TestNoneConvertsToAnother(t *testing.T) {
	t.Parallel()

	three := []reflect.Type{
		reflect.TypeFor[desec.Reader](),
		reflect.TypeFor[desec.Writer](),
		reflect.TypeFor[desec.Admin](),
	}

	for _, from := range three {
		for _, into := range three {
			if from != into && from.ConvertibleTo(into) {
				t.Errorf("a %v converts to a %v", from, into)
			}
		}
	}
}
