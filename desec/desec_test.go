package desec_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/desec"
)

func TestGetDomain(t *testing.T) {
	t.Parallel()

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Token secret" {
			http.Error(w, "no token", http.StatusUnauthorized)

			return
		}

		switch r.URL.Path {
		case "/api/v1/domains/example.org/":
			_, _ = io.WriteString(
				w,
				`{"name":"example.org","keys":[{"dnskey":"257 3 13 AAAA","ds":["1 13 2 ab"],"flags":257,"keytype":"csk","managed":true}]}`,
			)
		default:
			http.Error(w, "nope", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := desec.NewReader(srv.Client(), srv.URL+"/api/v1/", "secret")
	if err != nil {
		t.Fatal(err)
	}

	d, err := c.GetDomain(t.Context(), "example.org")
	if err != nil {
		t.Fatalf("GetDomain: %v", err)
	}

	if d.Name != "example.org" || len(d.Keys) != 1 || d.Keys[0].Flags != 257 || !d.Keys[0].Managed {
		t.Fatalf("unexpected domain: %+v", d)
	}

	_, err = c.GetDomain(t.Context(), "absent.org")
	if !errors.Is(err, fragglerock.ErrNotFound) {
		t.Fatalf("err = %v, want not found", err)
	}

	bad, err := desec.NewReader(srv.Client(), srv.URL+"/api/v1/", "wrong")
	if err != nil {
		t.Fatal(err)
	}

	_, err = bad.GetDomain(t.Context(), "example.org")
	if !errors.Is(err, fragglerock.ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
}

func TestPutRRsetsIsOneBulkRequest(t *testing.T) {
	t.Parallel()

	var (
		method string
		path   string
		body   []desec.RRset
		calls  int
	)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		method, path = r.Method, r.URL.Path

		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)

			return
		}

		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `[]`)
	}))
	defer srv.Close()

	c, err := desec.NewWriter(srv.Client(), srv.URL+"/api/v1/", "secret")
	if err != nil {
		t.Fatal(err)
	}

	sets := []desec.RRset{
		{Subname: "www", Type: "CNAME", TTL: 3600, Records: []string{"site.pages.dev."}},
		{Subname: "old", Type: "A", TTL: 3600, Records: []string{}},
		{Subname: "older", Type: "A", TTL: 3600},
	}

	if err := c.PutRRsets(t.Context(), "example.org", sets); err != nil {
		t.Fatalf("PutRRsets: %v", err)
	}

	if calls != 1 || method != http.MethodPut || path != "/api/v1/domains/example.org/rrsets/" {
		t.Fatalf("calls=%d method=%s path=%s", calls, method, path)
	}

	// The decoder leaves a list nil for JSON's null, which is no empty
	// array to deSEC.
	if len(body) != 3 || body[1].Records == nil || len(body[1].Records) != 0 ||
		body[2].Records == nil || len(body[2].Records) != 0 {
		t.Fatalf("deletion must be sent as an empty records array, got %+v", body)
	}

	if sets[2].Records != nil {
		t.Fatalf("the caller's set was given records: %+v", sets[2])
	}

	if err := c.PutRRsets(t.Context(), "example.org", nil); err != nil || calls != 1 {
		t.Fatalf("an empty write must not call the API: err=%v calls=%d", err, calls)
	}
}

func TestErrorBodyIsReported(t *testing.T) {
	t.Parallel()

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `[{"records":["Record content of type CNAME needs a trailing dot."]}]`, http.StatusBadRequest)
	}))
	defer srv.Close()

	c, err := desec.NewWriter(srv.Client(), srv.URL+"/api/v1/", "secret")
	if err != nil {
		t.Fatal(err)
	}

	err = c.PutRRsets(
		t.Context(),
		"example.org",
		[]desec.RRset{{Subname: "www", Type: "CNAME", TTL: 3600, Records: []string{"x"}}},
	)

	var refusal *fragglerock.Error
	if !errors.As(err, &refusal) || refusal.Status != http.StatusBadRequest || refusal.Vendor != "deSEC" ||
		refusal.Method != http.MethodPut || refusal.Path != "domains/example.org/rrsets/" {
		t.Fatalf("err = %#v, want deSEC's refusal of the PUT with a 400", err)
	}

	if want := "trailing dot"; !strings.Contains(refusal.Message, want) || !strings.Contains(refusal.Error(), want) {
		t.Fatalf("error %q should carry the API's message %q", err, want)
	}

	if errors.Is(err, fragglerock.ErrNotFound) || errors.Is(err, fragglerock.ErrUnauthorized) {
		t.Fatalf("a 400 matches %v", err)
	}
}

// What reads, what writes records and what creates a zone are each made
// with a token, and each asks with its own: the one that reads is not
// sent with a write, nor the one that writes every day with a creation.
func TestEachAsksWithItsOwnToken(t *testing.T) {
	t.Parallel()

	var (
		lock sync.Mutex
		seen []string
	)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lock.Lock()

		seen = append(seen, r.Method+" "+r.URL.Path+" as "+r.Header.Get("Authorization"))
		lock.Unlock()

		switch {
		case r.Method == http.MethodPost && r.Header.Get("Authorization") != "Token creates":
			http.Error(w, `{"detail":"You do not have permission to perform this action."}`, http.StatusForbidden)
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)

			fallthrough
		case r.Method == http.MethodGet:
			_, _ = io.WriteString(
				w,
				`{"name":"example.org","keys":[{"dnskey":"257 3 13 K","ds":[],"flags":257,"keytype":"csk","managed":true}]}`,
			)
		default:
			_, _ = io.WriteString(w, `[]`)
		}
	}))
	defer srv.Close()

	base := srv.URL + "/api/v1/"

	reader, err := desec.NewReader(srv.Client(), base, "looks")
	if err != nil {
		t.Fatal(err)
	}

	writer, err := desec.NewWriter(srv.Client(), base, "writes")
	if err != nil {
		t.Fatal(err)
	}

	creator, err := desec.NewWriter(srv.Client(), base, "creates")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = reader.GetDomain(t.Context(), "example.org"); err != nil {
		t.Fatal(err)
	}

	err = writer.PutRRsets(
		t.Context(), "example.org", []desec.RRset{{Type: "A", TTL: 3600, Records: []string{"192.0.2.1"}}},
	)
	if err != nil {
		t.Fatal(err)
	}

	domain, err := creator.CreateDomain(t.Context(), "example.org")
	if err != nil || domain.Name != "example.org" || len(domain.Keys) != 1 {
		t.Fatalf("CreateDomain: %+v, %v", domain, err)
	}

	// A token with no right to create is told so by deSEC, and by nothing
	// before it.
	if _, err = writer.CreateDomain(t.Context(), "example.org"); !errors.Is(err, fragglerock.ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}

	lock.Lock()
	defer lock.Unlock()

	if got, want := seen, []string{
		"GET /api/v1/domains/example.org/ as Token looks",
		"PUT /api/v1/domains/example.org/rrsets/ as Token writes",
		"POST /api/v1/domains/ as Token creates",
		"POST /api/v1/domains/ as Token writes",
	}; !slices.Equal(got, want) {
		t.Errorf("asked %q, want %q", got, want)
	}
}

// A refusal keeps the start of what the vendor said, and not a body of any
// length.
func TestARefusalKeepsTheStartOfItsBody(t *testing.T) {
	t.Parallel()

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "the start"+strings.Repeat(" and more", 1<<16))
	}))
	defer srv.Close()

	c, err := desec.NewReader(srv.Client(), srv.URL+"/api/v1/", "secret")
	if err != nil {
		t.Fatal(err)
	}

	_, err = c.GetDomain(t.Context(), "example.org")

	var refusal *fragglerock.Error
	if !errors.As(err, &refusal) || refusal.Status != http.StatusInternalServerError {
		t.Fatalf("err = %v, want a refusal with a 500", err)
	}

	if !strings.HasPrefix(refusal.Message, "the start and more") || len(refusal.Message) > 4<<10 {
		t.Fatalf("the message is %d bytes long and starts %.20q", len(refusal.Message), refusal.Message)
	}
}

// An answer that is a success and no JSON is not taken for one, and
// neither is JSON's null, which is no zone and no list: nothing is
// returned of either.
func TestASuccessThatIsNotTheAPIs(t *testing.T) {
	t.Parallel()

	for _, body := range []string{"<html>a portal</html>", "null", " null\n"} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, body)
		}))
		t.Cleanup(srv.Close)

		c, err := desec.NewReader(srv.Client(), srv.URL+"/api/v1/", "secret")
		if err != nil {
			t.Fatal(err)
		}

		zone, err := c.GetDomain(t.Context(), "example.org")
		if !errors.Is(err, fragglerock.ErrUnexpected) || zone != nil {
			t.Errorf("%q for a zone: %+v, err = %v, want none and ErrUnexpected", body, zone, err)
		}

		sets, err := c.ListRRsets(t.Context(), "example.org")
		if !errors.Is(err, fragglerock.ErrUnexpected) || sets != nil {
			t.Errorf("%q for a list: %+v, err = %v, want none and ErrUnexpected", body, sets, err)
		}

		writer, err := desec.NewWriter(srv.Client(), srv.URL+"/api/v1/", "secret")
		if err != nil {
			t.Fatal(err)
		}

		made, err := writer.CreateDomain(t.Context(), "example.org")
		if !errors.Is(err, fragglerock.ErrUnexpected) || made != nil {
			t.Errorf("%q for a zone made: %+v, err = %v, want none and ErrUnexpected", body, made, err)
		}
	}
}

// A zone is the one asked for by the name it gives. A success that is JSON
// and names no zone, or another, has the keys of none or of another: it is
// not the zone read, nor the zone made.
func TestAZoneThatIsNotTheOneAskedFor(t *testing.T) {
	t.Parallel()

	for body, same := range map[string]bool{
		`{}`:                           false,
		`{"name":null}`:                false,
		`{"name":""}`:                  false,
		`{"name":"example.com"}`:       false,
		`{"name":"a.example.org"}`:     false,
		`{"name":"example.org"}`:       true,
		`{"name":"example.org."}`:      true,
		`{"name":"EXAMPLE.org"}`:       true,
		`{"name":"example.org","x":1}`: true,
	} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, body)
		}))
		t.Cleanup(srv.Close)

		reader, err := desec.NewReader(srv.Client(), srv.URL+"/api/v1/", "secret")
		if err != nil {
			t.Fatal(err)
		}

		writer, err := desec.NewWriter(srv.Client(), srv.URL+"/api/v1/", "secret")
		if err != nil {
			t.Fatal(err)
		}

		read, readErr := reader.GetDomain(t.Context(), "example.org")
		made, madeErr := writer.CreateDomain(t.Context(), "example.org")

		if same {
			if readErr != nil || read == nil || madeErr != nil || made == nil {
				t.Errorf(
					"%s for example.org: read %+v, %v; made %+v, %v; want the zone twice",
					body,
					read,
					readErr,
					made,
					madeErr,
				)
			}

			continue
		}

		if !errors.Is(readErr, fragglerock.ErrUnexpected) || read != nil {
			t.Errorf("%s for a zone read: %+v, err = %v, want none and ErrUnexpected", body, read, readErr)
		}

		if !errors.Is(madeErr, fragglerock.ErrUnexpected) || made != nil {
			t.Errorf("%s for a zone made: %+v, err = %v, want none and ErrUnexpected", body, made, madeErr)
		}
	}
}

// A redirect to another host takes the request there and not the token:
// the host is told apart by its port too, which net/http's own rule for
// an Authorization header is not.
func TestARedirectElsewhereCarriesNoToken(t *testing.T) {
	t.Parallel()

	elsewhereSaw, elsewhereAsked := "", 0

	elsewhere := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhereAsked++
		elsewhereSaw = r.Header.Get("Authorization")

		_, _ = io.WriteString(w, `{"name":"example.org"}`)
	}))
	defer elsewhere.Close()

	var saw string

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		saw = r.Header.Get("Authorization")

		http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()

	c, err := desec.NewReader(srv.Client(), srv.URL+"/api/v1/", "secret")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = c.GetDomain(t.Context(), "example.org"); err != nil {
		t.Fatalf("GetDomain: %v", err)
	}

	if saw != "Token secret" || elsewhereAsked != 1 || elsewhereSaw != "" {
		t.Fatalf("the API saw %q; the other host was asked %d times and saw %q", saw, elsewhereAsked, elsewhereSaw)
	}
}

// A token is not given to what would send it in cleartext, and the
// caller's HTTP client is its own still, whatever was made of it. It is so
// of each of the three.
func TestWhatEachIsMadeOf(t *testing.T) {
	t.Parallel()

	for made, connect := range map[string]func(httpClient *http.Client, baseURL, token string) error{
		"a reader": func(httpClient *http.Client, baseURL, token string) error {
			_, err := desec.NewReader(httpClient, baseURL, token)

			return err
		},
		"a writer": func(httpClient *http.Client, baseURL, token string) error {
			_, err := desec.NewWriter(httpClient, baseURL, token)

			return err
		},
		"an admin": func(httpClient *http.Client, baseURL, token string) error {
			_, err := desec.NewAdmin(httpClient, baseURL, token)

			return err
		},
	} {
		for name, base := range map[string]string{
			"cleartext":           "http://desec.example/api/v1/",
			"no scheme":           "desec.example/api/v1/",
			"no host":             "https:///api/v1/",
			"no URL":              "://",
			"a query":             "https://desec.example/api/v1/?page=2",
			"a part":              "https://desec.example/api/v1/#tokens",
			"a user":              "https://someone:hunter2@desec.example/api/v1/",
			"a key":               "https://desec.example/api/v1/?key=hunter2",
			"a user in cleartext": "http://someone:hunter2@desec.example/api/v1/",
			"a user and no URL":   "https://someone:hunter2@desec.example:port/api/v1/",
		} {
			err := connect(http.DefaultClient, base, "secret")
			if !errors.Is(err, fragglerock.ErrInvalid) || strings.Contains(err.Error(), "hunter2") {
				t.Errorf(
					"%s, %s: err = %v, want ErrInvalid, and nothing of the URL that is not its host and path",
					made, name, err,
				)
			}
		}

		if err := connect(nil, desec.DefaultBaseURL, "secret"); !errors.Is(err, fragglerock.ErrInvalid) {
			t.Errorf("%s, no client: err = %v, want ErrInvalid", made, err)
		}

		if err := connect(http.DefaultClient, desec.DefaultBaseURL, ""); !errors.Is(err, fragglerock.ErrInvalid) {
			t.Errorf("%s, no token: err = %v, want ErrInvalid", made, err)
		}

		if err := connect(http.DefaultClient, desec.DefaultBaseURL, "sec\nret"); !errors.Is(
			err, fragglerock.ErrInvalid,
		) || strings.Contains(err.Error(), "ret") {
			t.Errorf("%s, a token of two lines: err = %v, want ErrInvalid without the token", made, err)
		}

		mine := &http.Client{}
		if err := connect(mine, desec.DefaultBaseURL, "secret"); err != nil || mine.Transport != nil {
			t.Errorf("%s: err = %v, and the caller's transport is now %v", made, err, mine.Transport)
		}
	}
}

// granted is what a server that grants every request answers: the zone asked
// for, named as its path names it or as the body that creates it does, and an
// empty object to anything else.
func granted(r *http.Request, body []byte) string {
	steps := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	last := steps[len(steps)-1]

	switch {
	case r.Method == http.MethodGet && len(steps) > 1 && steps[len(steps)-2] == "domains":
		zone, _ := json.Marshal(map[string]string{"name": last})

		return string(zone)
	case r.Method == http.MethodPost && last == "domains":
		return string(body)
	default:
		return `{}`
	}
}

// asked is a server that grants every request and says, in order, what was
// asked of it.
func asked(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()

	requests := make(chan string, 16)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Method + " " + r.RequestURI

		_, _ = io.WriteString(w, granted(r, nil))
	}))
	t.Cleanup(srv.Close)

	return srv, func() []string {
		var seen []string

		for {
			select {
			case request := <-requests:
				seen = append(seen, request)
			default:
				return seen
			}
		}
	}
}

// A name is one step of a request's path: a zone named with a slash, or
// with what a server reads as a step back, makes no request, where it
// would make one for another path, with the token that goes with it.
func TestANameIsOneStepOfThePath(t *testing.T) {
	t.Parallel()

	srv, seen := asked(t)

	c, err := desec.NewReader(srv.Client(), srv.URL+"/api/v1/", "secret")
	if err != nil {
		t.Fatal(err)
	}

	writer, err := desec.NewWriter(srv.Client(), srv.URL+"/api/v1/", "secret")
	if err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{
		"example.org":  "GET /api/v1/domains/example.org/",
		"a?c=d#e":      "GET /api/v1/domains/a%3Fc=d%23e/",
		"a%2Fb":        "GET /api/v1/domains/a%252Fb/",
		"example.org.": "GET /api/v1/domains/example.org./",
	} {
		_, err = c.GetDomain(t.Context(), name)
		if got := seen(); err != nil || len(got) != 1 || got[0] != want {
			t.Errorf("%q: asked %q, want %q; err = %v", name, got, want, err)
		}
	}

	for _, name := range []string{
		"", ".", "..", "../auth/tokens", "example.org/../..", "example.org/rrsets", `..\auth\tokens`, "/", `\`,
	} {
		_, err = c.GetDomain(t.Context(), name)
		if got := seen(); !errors.Is(err, fragglerock.ErrInvalid) || len(got) != 0 {
			t.Errorf("%q: err = %v, asked %q; want ErrInvalid and no request", name, err, got)
		}

		err = writer.PutRRsets(t.Context(), name, []desec.RRset{{Type: "A", TTL: 3600, Records: []string{"192.0.2.1"}}})
		if got := seen(); !errors.Is(err, fragglerock.ErrInvalid) || len(got) != 0 {
			t.Errorf("%q: err = %v, asked %q; want ErrInvalid and no request", name, err, got)
		}
	}

	admin, err := desec.NewAdmin(srv.Client(), srv.URL+"/api/v1/", "admin")
	if err != nil {
		t.Fatal(err)
	}

	err = admin.DeletePolicy(t.Context(), "a b", "c")
	if got, want := seen(), "DELETE /api/v1/auth/tokens/a%20b/policies/rrsets/c/"; err != nil || len(got) != 1 ||
		got[0] != want {
		t.Errorf("asked %q, want %q; err = %v", got, want, err)
	}

	for _, ids := range [][2]string{{"..", "c"}, {"a/b", "c"}, {"a", "c/d"}, {"a", ""}} {
		err = admin.DeletePolicy(t.Context(), ids[0], ids[1])
		if got := seen(); !errors.Is(err, fragglerock.ErrInvalid) || len(got) != 0 {
			t.Errorf("%q: err = %v, asked %q; want ErrInvalid and no request", ids, err, got)
		}
	}
}

// A base URL is the same API with a slash at its end and without.
func TestABaseURLWithNoSlashAtItsEnd(t *testing.T) {
	t.Parallel()

	srv, seen := asked(t)

	for _, base := range []string{srv.URL + "/api/v1/", srv.URL + "/api/v1"} {
		c, err := desec.NewReader(srv.Client(), base, "secret")
		if err != nil {
			t.Fatal(err)
		}

		_, err = c.GetDomain(t.Context(), "example.org")
		if got, want := seen(), "GET /api/v1/domains/example.org/"; err != nil || len(got) != 1 || got[0] != want {
			t.Errorf("%s: asked %q, want %q; err = %v", base, got, want, err)
		}
	}
}
