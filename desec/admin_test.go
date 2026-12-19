package desec_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"go.farcloser.world/fragglerock/desec"
)

// request is one request as deSEC would see it.
type request struct {
	method, path, token string
	// body is the JSON object sent, nil when none was.
	body map[string]any
}

// tokens is a server that takes what an Admin asks, answers each request
// with the answer given for its method and path, an empty object when none
// is, and says, in order, what was asked of it.
func tokens(t *testing.T, answers map[string]string) (*desec.Admin, func() []request) {
	t.Helper()

	var (
		lock sync.Mutex
		seen []request
	)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked := request{method: r.Method, path: r.URL.Path, token: r.Header.Get("Authorization")}

		if raw, err := io.ReadAll(r.Body); err == nil && len(raw) > 0 {
			if err = json.Unmarshal(raw, &asked.body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)

				return
			}
		}

		lock.Lock()

		seen = append(seen, asked)
		lock.Unlock()

		answer, known := answers[r.Method+" "+r.URL.Path]
		if !known {
			answer = `{}`
		}

		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)

	admin, err := desec.NewAdmin(srv.Client(), srv.URL+"/api/v1/", "root")
	if err != nil {
		t.Fatal(err)
	}

	return admin, func() []request {
		lock.Lock()
		defer lock.Unlock()

		asked := seen
		seen = nil

		return asked
	}
}

// only is the one request made, which the test ends without.
func only(t *testing.T, asked []request) request {
	t.Helper()

	if len(asked) != 1 {
		t.Fatalf("%d requests, want one: %+v", len(asked), asked)
	}

	return asked[0]
}

// sent reports whether the body sent is the object wanted, field for
// field: no field more, none less.
func sent(body, want map[string]any) bool {
	if len(body) != len(want) {
		return false
	}

	for field, value := range want {
		if got, held := body[field]; !held || got != value {
			return false
		}
	}

	return true
}

const tokenID = "3a6b94b5-d20e-40bd-a7cc-521f5c79fab3"

// A token as deSEC answers with it: the fields read are read, one that
// says nothing of its validity says nothing, and the rest is left.
func TestATokenIsReadAsDeSECGivesIt(t *testing.T) {
	t.Parallel()

	admin, asked := tokens(t, map[string]string{
		"GET /api/v1/auth/tokens/": `[
			{"id":"` + tokenID + `","name":"plan","created":"2026-01-01T00:00:00Z","perm_create_domain":false,
			 "perm_delete_domain":false,"perm_manage_tokens":false,"auto_policy":true,"is_valid":false,
			 "allowed_subnets":["0.0.0.0/0"]},
			{"id":"7","name":"root","perm_create_domain":true,"perm_delete_domain":true,"perm_manage_tokens":true}
		]`,
	})

	held, err := admin.Tokens(t.Context())
	if err != nil || len(held) != 2 {
		t.Fatalf("%d tokens, err = %v", len(held), err)
	}

	if got := only(t, asked()); got.method != http.MethodGet || got.token != "Token root" {
		t.Errorf("asked %+v", got)
	}

	plan, root := held[0], held[1]

	if plan.ID != tokenID || plan.Name != "plan" || plan.PermCreateDomain || plan.PermDeleteDomain ||
		plan.PermManageTokens || !plan.AutoPolicy || plan.IsValid == nil || *plan.IsValid || plan.Secret != "" {
		t.Errorf("the first token is %+v", plan)
	}

	if root.ID != "7" || !root.PermCreateDomain || !root.PermDeleteDomain || !root.PermManageTokens ||
		root.AutoPolicy || root.IsValid != nil {
		t.Errorf("the second token is %+v", root)
	}
}

// A token is created with its name and every right said, the ones it does
// not have as much as the ones it has, and comes back with its secret.
func TestATokenIsCreatedWithEveryRightSaid(t *testing.T) {
	t.Parallel()

	admin, asked := tokens(t, map[string]string{
		"POST /api/v1/auth/tokens/": `{"id":"` + tokenID + `","name":"plan","token":"the-secret","auto_policy":true}`,
	})

	token, err := admin.CreateToken(t.Context(), desec.TokenSpec{Name: "plan", AutoPolicy: true})
	if err != nil || token.ID != tokenID || token.Secret != "the-secret" || !token.AutoPolicy {
		t.Fatalf("token %+v, err = %v", token, err)
	}

	got := only(t, asked())
	if got.method != http.MethodPost || got.path != "/api/v1/auth/tokens/" || !sent(got.body, map[string]any{
		"name": "plan", "perm_create_domain": false, "perm_delete_domain": false, "perm_manage_tokens": false,
		"auto_policy": true,
	}) {
		t.Errorf("asked %+v", got)
	}
}

// A token's rights are set all four at once, a right taken away being
// said as much as one given, and its name is not among what is sent: the
// name stays what it is.
func TestATokensRightsAreSetAndItsNameLeft(t *testing.T) {
	t.Parallel()

	admin, asked := tokens(t, nil)

	err := admin.SetTokenRights(t.Context(), tokenID, desec.TokenSpec{Name: "another name", PermCreateDomain: true})
	if err != nil {
		t.Fatal(err)
	}

	got := only(t, asked())
	if got.method != http.MethodPatch || got.path != "/api/v1/auth/tokens/"+tokenID+"/" ||
		!sent(got.body, map[string]any{
			"perm_create_domain": true, "perm_delete_domain": false, "perm_manage_tokens": false, "auto_policy": false,
		}) {
		t.Errorf("asked %+v", got)
	}
}

// A policy is created with what it covers said in full, what it leaves
// open as null, and without an id, which is deSEC's to give.
func TestAPolicyIsCreatedWithWhatItCovers(t *testing.T) {
	t.Parallel()

	zone, name, kind := "example.org", "www", "TXT"

	for what, test := range map[string]struct {
		policy desec.Policy
		want   map[string]any
	}{
		"the default one": {
			desec.Policy{ID: "not deSEC's"},
			map[string]any{"domain": nil, "subname": nil, "type": nil, "perm_write": false},
		},
		"a zone's": {
			desec.Policy{Domain: &zone, PermWrite: true},
			map[string]any{"domain": zone, "subname": nil, "type": nil, "perm_write": true},
		},
		"a record set's": {
			desec.Policy{Domain: &zone, Subname: &name, Type: &kind, PermWrite: true},
			map[string]any{"domain": zone, "subname": name, "type": kind, "perm_write": true},
		},
		"the apex's": {
			desec.Policy{Domain: &zone, Subname: new(string), Type: &kind},
			map[string]any{"domain": zone, "subname": "", "type": kind, "perm_write": false},
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()

			admin, asked := tokens(t, nil)

			if err := admin.CreatePolicy(t.Context(), tokenID, test.policy); err != nil {
				t.Fatal(err)
			}

			got := only(t, asked())
			if got.method != http.MethodPost || got.path != "/api/v1/auth/tokens/"+tokenID+"/policies/rrsets/" ||
				!sent(got.body, test.want) {
				t.Errorf("asked %+v, want a POST of %v", got, test.want)
			}
		})
	}
}

// A policy's write is set with that one field, and a policy is removed by
// its id, each under its token.
func TestAPolicyIsSetAndRemovedByItsID(t *testing.T) {
	t.Parallel()

	const policyID = "f0ab2b6f-0b5c-4a5e-9a7b-2a7ef1b1b4a1"

	admin, asked := tokens(t, nil)

	path := "/api/v1/auth/tokens/" + tokenID + "/policies/rrsets/" + policyID + "/"

	for _, write := range []bool{true, false} {
		if err := admin.SetPolicyWrite(t.Context(), tokenID, policyID, write); err != nil {
			t.Fatal(err)
		}

		got := only(t, asked())
		if got.method != http.MethodPatch || got.path != path || !sent(got.body, map[string]any{"perm_write": write}) {
			t.Errorf("asked %+v", got)
		}
	}

	if err := admin.DeletePolicy(t.Context(), tokenID, policyID); err != nil {
		t.Fatal(err)
	}

	if got := only(t, asked()); got.method != http.MethodDelete || got.path != path || got.body != nil {
		t.Errorf("asked %+v", got)
	}
}

// The policies of a token are read as deSEC gives them, null being what a
// policy leaves open and an empty name the zone's apex.
func TestPoliciesAreReadAsDeSECGivesThem(t *testing.T) {
	t.Parallel()

	admin, asked := tokens(t, map[string]string{
		"GET /api/v1/auth/tokens/" + tokenID + "/policies/rrsets/": `[
			{"id":"1","domain":null,"subname":null,"type":null,"perm_write":false},
			{"id":"2","domain":"example.org","subname":"","type":"TXT","perm_write":true}
		]`,
	})

	policies, err := admin.Policies(t.Context(), tokenID)
	if err != nil || len(policies) != 2 {
		t.Fatalf("%d policies, err = %v", len(policies), err)
	}

	if got := only(t, asked()); got.method != http.MethodGet {
		t.Errorf("asked %+v", got)
	}

	first, second := policies[0], policies[1]

	if first.ID != "1" || !first.IsDefault() || first.PermWrite {
		t.Errorf("the first policy is %+v", first)
	}

	if second.ID != "2" || second.IsDefault() || !second.PermWrite || second.Domain == nil ||
		*second.Domain != "example.org" || second.Subname == nil || *second.Subname != "" ||
		second.Type == nil || *second.Type != "TXT" {
		t.Errorf("the second policy is %+v", second)
	}
}

// Two policies cover the same record sets when each of the three says the
// same, an open one and an empty one not being the same.
func TestWhichPoliciesCoverTheSame(t *testing.T) {
	t.Parallel()

	zone, other, apex, name, kind := "example.org", "example.net", "", "www", "TXT"

	for what, test := range map[string]struct {
		one, two desec.Policy
		same     bool
	}{
		"two default ones":           {desec.Policy{}, desec.Policy{ID: "9", PermWrite: true}, true},
		"the default one and a zone": {desec.Policy{}, desec.Policy{Domain: &zone}, false},
		"one zone twice":             {desec.Policy{Domain: &zone}, desec.Policy{Domain: new(zone)}, true},
		"two zones":                  {desec.Policy{Domain: &zone}, desec.Policy{Domain: &other}, false},
		"any name and the apex": {
			desec.Policy{Domain: &zone}, desec.Policy{Domain: &zone, Subname: &apex}, false,
		},
		"a name twice": {
			desec.Policy{Domain: &zone, Subname: &name, Type: &kind},
			desec.Policy{Domain: &zone, Subname: new(name), Type: new(kind)},
			true,
		},
		"a name and any type of it": {
			desec.Policy{Domain: &zone, Subname: &name, Type: &kind},
			desec.Policy{Domain: &zone, Subname: &name},
			false,
		},
	} {
		if got := test.one.Covers(test.two); got != test.same {
			t.Errorf("%s: %t, want %t", what, got, test.same)
		}

		if got := test.two.Covers(test.one); got != test.same {
			t.Errorf("%s, the other way: %t, want %t", what, got, test.same)
		}
	}

	if !(desec.Policy{}).IsDefault() || (desec.Policy{Type: &kind}).IsDefault() ||
		(desec.Policy{Subname: &apex}).IsDefault() || (desec.Policy{Domain: &zone}).IsDefault() {
		t.Error("the default policy is the one that names nothing, and no other")
	}
}
