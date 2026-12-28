package github_test

import (
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/github"
)

// refusing is a transport that answers every request with one status, one
// header and one body, and reaches no network: a test under
// testing/synctest's clock has none.
type refusing struct {
	status int
	header http.Header
	body   string
}

// What GitHub says of a refusal that is for no rate, and of the two that
// are for a secondary one, as its documentation gives them.
const (
	denied    = `{"message":"Resource not accessible by personal access token","documentation_url":"https://docs.github.com/rest/repos/repos#get-a-repository","status":"403"}`
	secondary = `{"message":"You have exceeded a secondary rate limit. Please wait a few minutes before you try again.","documentation_url":"https://docs.github.com/rest/overview/rate-limits-for-the-rest-api#about-secondary-rate-limits"}`
	// Told by where it points alone.
	pointed = `{"message":"Slow down.","documentation_url":"https://docs.github.com/free-pro-team@latest/rest/overview/rate-limits-for-the-rest-api#about-secondary-rate-limits","status":"403"}`
	// As GitHub named it before.
	abuse = `{"message":"You have triggered an abuse detection mechanism. Please wait a few minutes before you try again.","documentation_url":"https://docs.github.com/rest/overview/resources-in-the-rest-api#abuse-rate-limits"}`
	// Told by what it says alone.
	worded = `{"message":"You have exceeded a Secondary Rate Limit and have been temporarily blocked from content creation."}`
)

func (r refusing) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: r.status,
		Header:     r.header.Clone(),
		Body:       io.NopCloser(strings.NewReader(r.body)),
		Request:    req,
	}, nil
}

// GitHub refuses for the rate of the requests with a 429, and with a 403
// that a Retry-After, a spent allowance or a body that says a secondary
// rate limit tells from a refusal of the token; the wait is the
// Retry-After, and else the time until a spent allowance is given again,
// the longest wait there is for a time that is past every wait, every
// time or every number. Limited says it of an answer, and a refusal
// carries the same: it is ErrRateLimited and no ErrUnauthorized, with the
// wait. The clock is testing/synctest's, so a date is an exact wait.
func TestWhatIsARefusalForTheRate(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		in90 := strconv.FormatInt(time.Now().Add(90*time.Second).Unix(), 10)
		ago := strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)
		date := time.Now().Add(45 * time.Second).UTC().Format(http.TimeFormat)

		// GitHub writes them X-RateLimit-Remaining and X-RateLimit-Reset;
		// a header is read whatever the case of its name.
		const (
			after     = "Retry-After"
			remaining = "X-Ratelimit-Remaining"
			reset     = "X-Ratelimit-Reset"
		)

		for name, test := range map[string]struct {
			status int
			header map[string]string
			// body is what GitHub says, and one of a refusal of the token
			// when the row gives none.
			body    string
			limited bool
			wait    time.Duration
			// said is the wait a refusal carries when it is not for the
			// rate, which Limited does not give.
			said time.Duration
		}{
			"429, nothing said":            {status: 429, limited: true},
			"429, a wait":                  {status: 429, header: map[string]string{after: "30"}, limited: true, wait: 30 * time.Second},
			"429, a wait to a date":        {status: 429, header: map[string]string{after: date}, limited: true, wait: 45 * time.Second},
			"429, spent":                   {status: 429, header: map[string]string{remaining: "0", reset: in90}, limited: true, wait: 90 * time.Second},
			"429, a wait and spent":        {status: 429, header: map[string]string{after: "30", remaining: "0", reset: in90}, limited: true, wait: 30 * time.Second},
			"429, not spent":               {status: 429, header: map[string]string{remaining: "5", reset: in90}, limited: true},
			"403, nothing said":            {status: 403},
			"403, not spent":               {status: 403, header: map[string]string{remaining: "4999", reset: in90}},
			"403, a reset alone":           {status: 403, header: map[string]string{reset: in90}},
			"403, a wait":                  {status: 403, header: map[string]string{after: "60"}, limited: true, wait: time.Minute},
			"403, a wait and not spent":    {status: 403, header: map[string]string{after: "60", remaining: "12", reset: in90}, limited: true, wait: time.Minute},
			"403, a wait that is not read": {status: 403, header: map[string]string{after: "soon"}, limited: true},
			"403, a wait unread and spent": {status: 403, header: map[string]string{after: "soon", remaining: "0", reset: in90}, limited: true, wait: 90 * time.Second},
			"403, spent":                   {status: 403, header: map[string]string{remaining: "0", reset: in90}, limited: true, wait: 90 * time.Second},
			"403, spent, given again":      {status: 403, header: map[string]string{remaining: "0", reset: ago}, limited: true},
			"403, spent, no reset":         {status: 403, header: map[string]string{remaining: "0"}, limited: true},
			"403, spent, a signed reset":   {status: 403, header: map[string]string{remaining: "0", reset: "+" + in90}, limited: true},
			"403, spent, a reset unread":   {status: 403, header: map[string]string{remaining: "0", reset: "later"}, limited: true},
			"403, spent, a reset too long": {status: 403, header: map[string]string{remaining: "0", reset: "99999999999999999999"}, limited: true, wait: math.MaxInt64},
			"403, spent, the last second":  {status: 403, header: map[string]string{remaining: "0", reset: "9223372036854775807"}, limited: true, wait: math.MaxInt64},
			"403, spent, past every time":  {status: 403, header: map[string]string{remaining: "0", reset: "9223372000000000000"}, limited: true, wait: math.MaxInt64},
			"403, spent, past every wait":  {status: 403, header: map[string]string{remaining: "0", reset: "99999999999"}, limited: true, wait: math.MaxInt64},
			"403, secondary":               {status: 403, body: secondary, limited: true},
			"403, secondary, not spent":    {status: 403, header: map[string]string{remaining: "4987", reset: in90}, body: secondary, limited: true},
			"403, secondary, a wait":       {status: 403, header: map[string]string{after: "60", remaining: "4987"}, body: secondary, limited: true, wait: time.Minute},
			"403, secondary, spent":        {status: 403, header: map[string]string{remaining: "0", reset: in90}, body: secondary, limited: true, wait: 90 * time.Second},
			"403, secondary by its link":   {status: 403, body: pointed, limited: true},
			"403, secondary as it was":     {status: 403, body: abuse, limited: true},
			"403, secondary by its words":  {status: 403, body: worded, limited: true},
			"403, no JSON":                 {status: 403, body: "secondary rate limit"},
			"403, no body":                 {status: 403, body: " "},
			"429, secondary":               {status: 429, body: secondary, limited: true},
			"401, secondary":               {status: 401, body: secondary},
			"404, secondary":               {status: 404, body: secondary},
			"404, spent":                   {status: 404, header: map[string]string{remaining: "0", reset: in90}},
			"401, a wait":                  {status: 401, header: map[string]string{after: "60"}, said: time.Minute},
			"503, a wait":                  {status: 503, header: map[string]string{after: "120"}, said: 2 * time.Minute},
			"500, spent":                   {status: 500, header: map[string]string{remaining: "0", reset: in90}},
		} {
			header := http.Header{}
			for key, value := range test.header {
				header.Set(key, value)
			}

			if test.body == "" {
				test.body = denied
			}

			answer := &http.Response{
				StatusCode: test.status, Header: header, Body: io.NopCloser(strings.NewReader(test.body)),
			}

			wait, limited := github.Limited(answer)
			if wait != test.wait || limited != test.limited {
				t.Errorf("%s: Limited says %v, %t; want %v, %t", name, wait, limited, test.wait, test.limited)
			}

			// Whoever reads the answer next reads all of it.
			if left, err := io.ReadAll(answer.Body); err != nil || string(left) != test.body {
				t.Errorf("%s: Limited left the body %q, %v", name, left, err)
			}

			reader, err := github.NewReader(
				&http.Client{Transport: refusing{status: test.status, header: header, body: test.body}},
				github.DefaultBaseURL, "secret",
			)
			if err != nil {
				t.Fatal(err)
			}

			_, err = reader.Repository(t.Context(), "octo", "hello")

			var refusal *fragglerock.Error
			if !errors.As(err, &refusal) {
				t.Fatalf("%s: err = %v, want a refusal", name, err)
			}

			if refusal.Status != test.status || refusal.Limited != test.limited ||
				refusal.RetryAfter != test.wait+test.said || errors.Is(err, fragglerock.ErrRateLimited) != test.limited {
				t.Errorf("%s: the refusal is %+v", name, refusal)
			}

			unauthorized := !test.limited && (test.status == 401 || test.status == 403)
			if errors.Is(err, fragglerock.ErrUnauthorized) != unauthorized {
				t.Errorf("%s: a refusal of the token: %t, want %t", name, !unauthorized, unauthorized)
			}

			if !strings.Contains(test.body, refusal.Message) || (refusal.Message == "") != (test.body == " ") {
				t.Errorf("%s: message %q", name, refusal.Message)
			}
		}

		// An answer that is no refusal is none for the rate, whatever its
		// header says, and neither is no answer.
		spent := http.Header{}
		spent.Set(remaining, "0")
		spent.Set(reset, in90)
		spent.Set(after, "30")

		for _, status := range []int{http.StatusOK, http.StatusNoContent, http.StatusNotModified, http.StatusFound} {
			if wait, limited := github.Limited(
				&http.Response{StatusCode: status, Header: spent},
			); limited ||
				wait != 0 {
				t.Errorf("a %d: Limited says %v, %t", status, wait, limited)
			}
		}

		// A body longer than what is read of one is left whole too, and
		// an answer with none is read by its header.
		long := `{"message":"` + strings.Repeat("secondary rate limit ", 4<<10) + `"}`
		answer := &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader(long))}

		github.Limited(answer)

		if left, err := io.ReadAll(answer.Body); err != nil || string(left) != long {
			t.Errorf("Limited left %d bytes of a body of %d, %v", len(left), len(long), err)
		}

		if wait, limited := github.Limited(&http.Response{StatusCode: http.StatusForbidden}); limited || wait != 0 {
			t.Errorf("a 403 with no body: Limited says %v, %t", wait, limited)
		}

		if wait, limited := github.Limited(nil); limited || wait != 0 {
			t.Errorf("no answer: Limited says %v, %t", wait, limited)
		}

		if wait, limited := github.Limited(
			&http.Response{StatusCode: http.StatusTooManyRequests},
		); !limited ||
			wait != 0 {
			t.Errorf("a 429 with no header: Limited says %v, %t", wait, limited)
		}
	})
}
