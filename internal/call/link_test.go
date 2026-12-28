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
		"a second rel":                    {[]string{`<https://a.example/2>; rel="prev"; rel="next"`}, "next", ""},
		"a second rel, the first empty":   {[]string{`<https://a.example/2>; rel=""; rel="next"`}, "next", ""},
		"a second rel, in another case":   {[]string{`<https://a.example/2>; REL=prev; rel=next`}, "next", ""},
		"the first rel of two": {
			[]string{`<https://a.example/2>; rel="prev"; rel="next"`}, "prev", "https://a.example/2",
		},
		"a second link after two rels": {
			[]string{`<https://a.example/1>; rel="prev"; rel="next", <https://a.example/2>; rel="next"`},
			"next",
			"https://a.example/2",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			header := http.Header{}
			for _, value := range test.header {
				header.Add("Link", value)
			}

			got, found := call.Link(header, test.relation)
			if got != test.want || found != (test.want != "") {
				t.Errorf("%q in %q is %q, found %t, want %q", test.relation, test.header, got, found, test.want)
			}
		})
	}
}

// A link with an empty target is a link, to the page that gives it (RFC
// 3986, section 4.4), and is told from no link at all.
func TestALinkWithAnEmptyTarget(t *testing.T) {
	t.Parallel()

	for _, value := range []string{`<>; rel="next"`, `<https://a.example/1>; rel="prev", <>; rel="next"`} {
		if got, found := call.Link(http.Header{"Link": {value}}, "next"); got != "" || !found {
			t.Errorf("next in %q is %q, found %t, want an empty target that is found", value, got, found)
		}
	}

	if got, found := call.Link(http.Header{"Link": {`<>; rel="prev"`}}, "next"); got != "" || found {
		t.Errorf("a link that is not the next is %q, found %t", got, found)
	}
}

// Whatever a vendor writes in the header, a link read from it is one the
// header holds between angle brackets.
func FuzzLink(f *testing.F) {
	f.Add(`<https://a.example/1>; rel="first", <https://a.example/2>; rel="next"`, "next")
	f.Add(`<https://a.example/1>; title="a, \"b"; rel=next prev`, "prev")
	f.Add(`<<>>;;==,,""\`, "")

	f.Fuzz(func(t *testing.T, value, relation string) {
		got, found := call.Link(http.Header{"Link": {value}}, relation)
		if found && !strings.Contains(value, "<"+got+">") {
			t.Fatalf("%q in %q is %q", relation, value, got)
		}

		if !found && got != "" {
			t.Fatalf("%q in %q is %q, and not found", relation, value, got)
		}
	})
}
