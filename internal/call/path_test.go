package call_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/internal/call"
)

// A segment of a path is one name: one with a slash is refused, but where
// the vendor says its API reads a name whole with its slashes written
// %2F. There each part between two slashes is a name of its own, so that
// the name leads nowhere else when a server decodes it.
func TestASegmentHoldsASlashWhereTheVendorSaysSo(t *testing.T) {
	t.Parallel()

	var (
		lock sync.Mutex
		came []string
	)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		lock.Lock()
		defer lock.Unlock()

		came = append(came, r.URL.EscapedPath())
	}))
	t.Cleanup(srv.Close)

	// The second segment of a path that starts with "named", and no other.
	second := func(path []string, index int) bool { return index == 1 && path[0] == "named" }

	for name, test := range map[string]struct {
		slashed func(path []string, index int) bool
		path    []string
		want    string
	}{
		"where it says so":            {second, []string{"named", "a/b", "c"}, "/named/a%2Fb/c"},
		"several slashes":             {second, []string{"named", "a/b/c"}, "/named/a%2Fb%2Fc"},
		"no slash where it may be":    {second, []string{"named", "a"}, "/named/a"},
		"in the segment before":       {second, []string{"x/named", "a"}, ""},
		"in the segment after":        {second, []string{"named", "a", "b/c"}, ""},
		"under another first segment": {second, []string{"other", "a/b"}, ""},
		"an empty part":               {second, []string{"named", "a//b"}, ""},
		"from the root":               {second, []string{"named", "/a"}, ""},
		"a slash at the end":          {second, []string{"named", "a/"}, ""},
		"a step up":                   {second, []string{"named", "a/../.."}, ""},
		"a step that stays":           {second, []string{"named", "a/./b"}, ""},
		"a backslash":                 {second, []string{"named", `a/b\c`}, ""},
		"nothing":                     {second, []string{"named", ""}, ""},
		"a vendor that names none":    {nil, []string{"named", "a/b"}, ""},
	} {
		api, err := call.New(call.Vendor{Name: "Stand-in", Scheme: "Bearer", Limit: 1 << 10, Slashed: test.slashed},
			srv.Client(), srv.URL, "secret")
		if err != nil {
			t.Fatal(err)
		}

		lock.Lock()
		came = nil
		lock.Unlock()

		err = api.Do(t.Context(), http.MethodGet, test.path, nil, nil)

		lock.Lock()
		asked := slices.Clone(came)
		lock.Unlock()

		switch {
		case test.want == "":
			if !errors.Is(err, fragglerock.ErrInvalid) || len(asked) != 0 {
				t.Errorf("%s: err = %v after %q was asked, want ErrInvalid and nothing asked", name, err, asked)
			}
		case err != nil || !slices.Equal(asked, []string{test.want}):
			t.Errorf("%s: err = %v after %q was asked, want %q", name, err, asked, test.want)
		}
	}
}
