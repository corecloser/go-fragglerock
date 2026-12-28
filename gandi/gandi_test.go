package gandi_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/gandi"
)

// Neither is made with what cannot work, or would send the token in
// cleartext, and neither is the other by a conversion.
func TestWhatEachIsMadeOf(t *testing.T) {
	t.Parallel()

	for made, connect := range map[string]func(httpClient *http.Client, baseURL, token string) error{
		"a reader": func(httpClient *http.Client, baseURL, token string) error {
			_, err := gandi.NewReader(httpClient, baseURL, token)

			return err
		},
		"a writer": func(httpClient *http.Client, baseURL, token string) error {
			_, err := gandi.NewWriter(httpClient, baseURL, token)

			return err
		},
	} {
		for name, err := range map[string]error{
			"no token":  connect(http.DefaultClient, gandi.DefaultBaseURL, ""),
			"no client": connect(nil, gandi.DefaultBaseURL, "pat"),
			"cleartext": connect(http.DefaultClient, "http://api.gandi.example/v5/domain/", "pat"),
			"a user":    connect(http.DefaultClient, "https://someone:hunter2@api.gandi.example/v5/domain/", "pat"),
			"a key":     connect(http.DefaultClient, "https://api.gandi.example/v5/domain/?key=hunter2", "pat"),
			"two lines": connect(http.DefaultClient, gandi.DefaultBaseURL, "p\nat"),
			"not a URL": connect(http.DefaultClient, "://", "pat"),
			"no scheme": connect(http.DefaultClient, "api.gandi.example/v5/domain/", "pat"),
		} {
			if !errors.Is(err, fragglerock.ErrInvalid) || strings.Contains(err.Error(), "hunter2") {
				t.Errorf("%s, %s: err = %v, want ErrInvalid with nothing of a password or a key", made, name, err)
			}
		}

		mine := &http.Client{}
		if err := connect(mine, gandi.DefaultBaseURL, "pat"); err != nil || mine.Transport != nil {
			t.Errorf("%s: err = %v, and the caller's transport is now %v", made, err, mine.Transport)
		}
	}

	reader, writer := reflect.TypeFor[gandi.Reader](), reflect.TypeFor[gandi.Writer]()
	if reader.ConvertibleTo(writer) || writer.ConvertibleTo(reader) {
		t.Error("a Reader and a Writer convert to one another")
	}
}

func TestNameserversAndKeys(t *testing.T) {
	t.Parallel()

	var (
		putNS   []string
		postKey gandi.KeySpec
		deleted string
	)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer pat" {
			http.Error(w, "no token", http.StatusForbidden)

			return
		}

		switch r.Method + " " + r.URL.Path {
		case "GET /v5/domain/domains/example.org/nameservers":
			_, _ = io.WriteString(w, `["ns-1.gandi.net","ns-2.gandi.net"]`)
		case "PUT /v5/domain/domains/example.org/nameservers":
			var body struct {
				Nameservers []string `json:"nameservers"`
			}

			_ = json.NewDecoder(r.Body).Decode(&body)
			putNS = body.Nameservers

			w.WriteHeader(http.StatusAccepted)
		case "GET /v5/domain/domains/example.org/dnskeys":
			_, _ = io.WriteString(
				w,
				`[{"id":7,"algorithm":13,"type":"ksk","public_key":"AAAA","digest":"x","digest_type":2,"keytag":1}]`,
			)
		case "POST /v5/domain/domains/example.org/dnskeys":
			_ = json.NewDecoder(r.Body).Decode(&postKey)

			w.WriteHeader(http.StatusCreated)
		case "DELETE /v5/domain/domains/example.org/dnskeys/7":
			deleted = r.URL.Path

			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, r.Method+" "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := gandi.NewReader(srv.Client(), srv.URL+"/v5/domain/", "pat")
	if err != nil {
		t.Fatal(err)
	}

	writer, err := gandi.NewWriter(srv.Client(), srv.URL+"/v5/domain/", "pat")
	if err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()

	ns, err := c.Nameservers(ctx, "example.org")
	if err != nil || len(ns) != 2 {
		t.Fatalf("Nameservers: %v %v", ns, err)
	}

	if setErr := writer.SetNameservers(ctx, "example.org", []string{"ns1.desec.io", "ns2.desec.org"}); setErr != nil {
		t.Fatalf("SetNameservers: %v", setErr)
	}

	if len(putNS) != 2 || putNS[0] != "ns1.desec.io" {
		t.Fatalf("PUT body = %v", putNS)
	}

	keys, err := c.Keys(ctx, "example.org")
	if err != nil || len(keys) != 1 || keys[0].ID != 7 {
		t.Fatalf("Keys: %v %v", keys, err)
	}

	spec := gandi.KeySpec{Algorithm: 13, Type: gandi.KeyTypeKSK, PublicKey: "AAAA"}
	if !keys[0].Matches(spec) {
		t.Fatalf("key %+v should match %+v", keys[0], spec)
	}

	if createErr := writer.CreateKey(ctx, "example.org", spec); createErr != nil || postKey != spec {
		t.Fatalf("CreateKey: err=%v body=%+v", createErr, postKey)
	}

	if deleteErr := writer.DeleteKey(ctx, "example.org", 7); deleteErr != nil || deleted == "" {
		t.Fatalf("DeleteKey: err=%v deleted=%q", deleteErr, deleted)
	}

	_, err = c.Nameservers(ctx, "absent.org")
	if !errors.Is(err, fragglerock.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}

	bad, err := gandi.NewReader(srv.Client(), srv.URL+"/v5/domain/", "wrong")
	if err != nil {
		t.Fatal(err)
	}

	_, err = bad.Nameservers(ctx, "example.org")

	var refusal *fragglerock.Error
	if !errors.Is(err, fragglerock.ErrUnauthorized) || !errors.As(err, &refusal) ||
		refusal.Status != http.StatusForbidden || refusal.Vendor != "Gandi" {
		t.Fatalf("err = %v, want Gandi's ErrUnauthorized with a 403", err)
	}
}

// A registration is read with the four things the tool judges, and a field
// the answer lacks stays nil: unknown, not off.
func TestDomainReadsTheRegistration(t *testing.T) {
	t.Parallel()

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v5/domain/domains/example.org":
			_, _ = io.WriteString(w, `{
				"fqdn": "example.org", "tld": "org", "can_tld_lock": true,
				"status": ["clientTransferProhibited"],
				"autorenew": {"href": "x", "enabled": true, "duration": 1},
				"dates": {"registry_created_at": "2019-02-13T10:04:18Z", "registry_ends_at": "2027-02-13T10:04:18Z"},
				"nameservers": ["ns1.desec.io"]
			}`)
		case "GET /v5/domain/domains/bare.org":
			_, _ = io.WriteString(w, `{"fqdn": "bare.org"}`)
		default:
			http.Error(w, r.Method+" "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := gandi.NewReader(srv.Client(), srv.URL+"/v5/domain/", "pat")
	if err != nil {
		t.Fatal(err)
	}

	got, err := c.Domain(t.Context(), "example.org")
	if err != nil {
		t.Fatalf("Domain: %v", err)
	}

	ends := got.Dates.RegistryEndsAt
	if ends == nil || ends.UTC().Format("2006-01-02T15:04:05Z") != "2027-02-13T10:04:18Z" {
		t.Errorf("registry_ends_at = %v", ends)
	}

	if got.AutoRenew.Enabled == nil || !*got.AutoRenew.Enabled || got.CanTLDLock == nil || !*got.CanTLDLock {
		t.Errorf("autorenew %v, can_tld_lock %v", got.AutoRenew.Enabled, got.CanTLDLock)
	}

	if len(got.Status) != 1 || got.Status[0] != "clientTransferProhibited" {
		t.Errorf("status = %v", got.Status)
	}

	bare, err := c.Domain(t.Context(), "bare.org")
	if err != nil {
		t.Fatalf("Domain: %v", err)
	}

	if bare.Dates.RegistryEndsAt != nil || bare.AutoRenew.Enabled != nil || bare.CanTLDLock != nil ||
		bare.Status != nil {
		t.Errorf("a field the answer lacks is not nil: %+v", bare)
	}

	if _, err = c.Domain(t.Context(), "absent.org"); !errors.Is(err, fragglerock.ErrNotFound) {
		t.Errorf("absent domain: err = %v, want ErrNotFound", err)
	}
}

// A name is one step of a request's path, and one that could be read as
// more makes no request.
func TestANameIsOneStepOfThePath(t *testing.T) {
	t.Parallel()

	requests := make(chan string, 4)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Method + " " + r.RequestURI

		_, _ = io.WriteString(w, `[]`)
	}))
	defer srv.Close()

	c, err := gandi.NewReader(srv.Client(), srv.URL+"/v5/domain", "pat")
	if err != nil {
		t.Fatal(err)
	}

	writer, err := gandi.NewWriter(srv.Client(), srv.URL+"/v5/domain", "pat")
	if err != nil {
		t.Fatal(err)
	}

	_, err = c.Keys(t.Context(), "example.org?x#y")
	if want := "GET /v5/domain/domains/example.org%3Fx%23y/dnskeys"; err != nil || len(requests) != 1 {
		t.Fatalf("err = %v, after %d requests; want %q", err, len(requests), want)
	} else if got := <-requests; got != want {
		t.Fatalf("asked %q, want %q", got, want)
	}

	for _, name := range []string{"..", "example.org/../../billing", `example.org\..\..\billing`, ""} {
		if _, err = c.Keys(t.Context(), name); !errors.Is(err, fragglerock.ErrInvalid) || len(requests) != 0 {
			t.Fatalf("%q: err = %v, after %d requests; want ErrInvalid and none", name, err, len(requests))
		}

		if err = writer.DeleteKey(t.Context(), name, 7); !errors.Is(err, fragglerock.ErrInvalid) || len(requests) != 0 {
			t.Fatalf("%q: err = %v, after %d requests; want ErrInvalid and none", name, err, len(requests))
		}
	}
}

// A success that is JSON's null is no list and no registration: it is
// ErrUnexpected, and nothing is returned of it.
func TestAnAnswerThatIsNull(t *testing.T) {
	t.Parallel()

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "null\n")
	}))
	defer srv.Close()

	reader, err := gandi.NewReader(srv.Client(), srv.URL+"/v5/domain/", "secret")
	if err != nil {
		t.Fatal(err)
	}

	ns, err := reader.Nameservers(t.Context(), "example.org")
	if !errors.Is(err, fragglerock.ErrUnexpected) || ns != nil {
		t.Errorf("nameservers: %v, err = %v, want none and ErrUnexpected", ns, err)
	}

	keys, err := reader.Keys(t.Context(), "example.org")
	if !errors.Is(err, fragglerock.ErrUnexpected) || keys != nil {
		t.Errorf("keys: %v, err = %v, want none and ErrUnexpected", keys, err)
	}

	registration, err := reader.Domain(t.Context(), "example.org")
	if !errors.Is(err, fragglerock.ErrUnexpected) || registration != nil {
		t.Errorf("a registration: %+v, err = %v, want none and ErrUnexpected", registration, err)
	}
}

// Gandi's answers are read up to 1 MiB.
const answerCap = 1 << 20

func TestAnAnswerLongerThanIsRead(t *testing.T) {
	t.Parallel()

	// A list of keys that is valid JSON whole, and no JSON cut at the cap.
	long := `[{"id":1,"type":"ksk","public_key":"` + strings.Repeat("A", answerCap) + `"}]`

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v5/domain/domains/refused.test/") {
			w.WriteHeader(http.StatusBadGateway)
		}

		_, _ = io.WriteString(w, long)
	}))
	defer srv.Close()

	reader, err := gandi.NewReader(srv.Client(), srv.URL+"/v5/domain/", "secret")
	if err != nil {
		t.Fatal(err)
	}

	_, err = reader.Keys(t.Context(), "example.test")
	if !errors.Is(err, fragglerock.ErrUnexpected) || !strings.Contains(err.Error(), "longer than the 1048576 bytes") {
		t.Errorf("a success longer than the cap: %v, want ErrUnexpected that says so, with the cap", err)
	}

	_, err = reader.Keys(t.Context(), "refused.test")

	refusal, is := errors.AsType[*fragglerock.Error](err)
	if !is || refusal.Status != http.StatusBadGateway || errors.Is(err, fragglerock.ErrUnexpected) ||
		!strings.HasPrefix(refusal.Message, `[{"id":1`) {
		t.Errorf("a refusal longer than the cap: %v, want the refusal, with its status and the start of its body", err)
	}
}

func TestAnAnswerAsLongAsIsRead(t *testing.T) {
	t.Parallel()

	head, tail := `[{"id":1,"type":"ksk","public_key":"`, `"}]`
	whole := head + strings.Repeat("A", answerCap-len(head)-len(tail)) + tail

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, whole)
	}))
	defer srv.Close()

	reader, err := gandi.NewReader(srv.Client(), srv.URL+"/v5/domain/", "secret")
	if err != nil {
		t.Fatal(err)
	}

	keys, err := reader.Keys(t.Context(), "example.test")
	if err != nil || len(keys) != 1 || len(keys[0].PublicKey) != answerCap-len(head)-len(tail) {
		t.Errorf("an answer of exactly the cap: %d keys, %v; want it read whole", len(keys), err)
	}
}
