package desec_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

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
