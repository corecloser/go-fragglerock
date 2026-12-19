package call_test

import (
	"net/http"
	"strings"
	"testing"

	"go.farcloser.world/fragglerock/internal/call"
)

func TestWhatALinkHeaderGives(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		header   []string
		relation string
		want     string
	}{
		"none":             {nil, "next", ""},
		"empty":            {[]string{""}, "next", ""},
		"the one":          {[]string{`<https://a.example/?cursor=x>; rel="next"`}, "next", "https://a.example/?cursor=x"},
		"not the one":      {[]string{`<https://a.example/?cursor=x>; rel="prev"`}, "next", ""},
		"the second":       {[]string{`<https://a.example/1>; rel="first", <https://a.example/2>; rel="next"`}, "next", "https://a.example/2"},
		"on several lines": {[]string{`<https://a.example/1>; rel="first"`, `<https://a.example/2>; rel="next"`}, "next", "https://a.example/2"},
		"no quotes":        {[]string{`<https://a.example/2>; rel=next`}, "next", "https://a.example/2"},
		"no spaces":        {[]string{`<https://a.example/1>;rel="prev",<https://a.example/2>;rel="next"`}, "next", "https://a.example/2"},
		"any case":         {[]string{`<https://a.example/2>; REL="Next"`}, "next", "https://a.example/2"},
		"several relations": {
			[]string{`<https://a.example/2>; rel="last next"`}, "next", "https://a.example/2",
		},
		"other parameters": {
			[]string{`<https://a.example/2>; title="a, b; c"; rel="next"`}, "next", "https://a.example/2",
		},
		"a comma in a title": {
			[]string{`<https://a.example/1>; rel="prev"; title="one, <https://b.example/>; rel=\"next\"", <https://a.example/2>; rel="next"`},
			"next",
			"https://a.example/2",
		},
		"a comma in a target": {[]string{`<https://a.example/?a=1,2>; rel="next"`}, "next", "https://a.example/?a=1,2"},
		"a relation that only starts the same": {
			[]string{`<https://a.example/2>; rel="nextish"`}, "next", "",
		},
		"another parameter of that value": {[]string{`<https://a.example/2>; title="next"`}, "next", ""},
		"no end to the target":            {[]string{`<https://a.example/2; rel="next"`}, "next", ""},
		"no target":                       {[]string{`rel="next"`}, "next", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			header := http.Header{}
			for _, value := range test.header {
				header.Add("Link", value)
			}

			if got := call.Link(header, test.relation); got != test.want {
				t.Errorf("%q in %q is %q, want %q", test.relation, test.header, got, test.want)
			}
		})
	}
}

// Whatever a vendor writes in the header, a link read from it is one the
// header holds between angle brackets.
func FuzzLink(f *testing.F) {
	f.Add(`<https://a.example/1>; rel="first", <https://a.example/2>; rel="next"`, "next")
	f.Add(`<https://a.example/1>; title="a, \"b"; rel=next prev`, "prev")
	f.Add(`<<>>;;==,,""\`, "")

	f.Fuzz(func(t *testing.T, value, relation string) {
		got := call.Link(http.Header{"Link": {value}}, relation)
		if got != "" && !strings.Contains(value, "<"+got+">") {
			t.Fatalf("%q in %q is %q", relation, value, got)
		}
	})
}
