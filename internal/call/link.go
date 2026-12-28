package call

import (
	"iter"
	"net/http"
	"strings"
)

// Link returns the target of the link the answer's Link header gives for
// the relation (RFC 8288), as the vendor wrote it, and whether it gives
// one: a target may be empty, which names the page the answer is of.
func Link(header http.Header, relation string) (string, bool) {
	for _, value := range header.Values("Link") {
		for target, parameters := range links(value) {
			if related(parameters, relation) {
				return target, true
			}
		}
	}

	return "", false
}

// links gives the links of one value of the header, each as its target
// and its parameters, up to the first that is not one.
func links(value string) iter.Seq2[string, string] {
	return func(yield func(target, parameters string) bool) {
		for {
			_, after, found := strings.Cut(value, "<")
			if !found {
				return
			}

			target, parameters, found := strings.Cut(after, ">")
			if !found {
				return
			}

			value = ""
			if end := outside(parameters, ','); end >= 0 {
				parameters, value = parameters[:end], parameters[end+1:]
			}

			if !yield(target, parameters) {
				return
			}
		}
	}
}

// related reports whether a link's parameters name the relation. A rel
// holds one relation or several, with spaces between them, and a link has
// the one rel: RFC 8288 has a parser ignore every rel after the first.
func related(parameters, relation string) bool {
	for parameters != "" {
		one := parameters

		if end := outside(parameters, ';'); end < 0 {
			parameters = ""
		} else {
			one, parameters = parameters[:end], parameters[end+1:]
		}

		name, value, _ := strings.Cut(one, "=")
		if !strings.EqualFold(strings.TrimSpace(name), "rel") {
			continue
		}

		for held := range strings.FieldsSeq(strings.Trim(strings.TrimSpace(value), `"`)) {
			if strings.EqualFold(held, relation) {
				return true
			}
		}

		return false
	}

	return false
}

// outside is where the separator first stands outside a quoted string, and
// -1 when it does not: a comma or a semicolon between quotes is the
// parameter's own.
func outside(text string, separator byte) int {
	quoted := false

	for index := 0; index < len(text); index++ {
		switch at := text[index]; {
		case quoted && at == '\\':
			index++
		case at == '"':
			quoted = !quoted
		case at == separator && !quoted:
			return index
		}
	}

	return -1
}
