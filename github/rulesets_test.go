package github_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"go.farcloser.world/fragglerock"
	"go.farcloser.world/fragglerock/github"
)

// rulesetPath is where a ruleset is read and written back in these tests.
const rulesetPath = "/repos/octo/hello/rulesets/42"

// rewritten is the body a ruleset is written back with: the ruleset is
// read from a server that serves it with the rules, changed the way a
// caller changes one between the read and the write, and written whole.
func rewritten(t *testing.T, rules string, change func(t *testing.T, read *github.Ruleset)) string {
	t.Helper()

	reader, _ := answering(t, map[string]answer{rulesetPath: {body: `{
		"id": 42, "name": "main", "target": "branch", "source_type": "Repository", "source": "octo/hello",
		"enforcement": "active", "bypass_actors": [],
		"conditions": {"ref_name": {"include": ["~DEFAULT_BRANCH"], "exclude": []}},
		"rules": ` + rules + `}`}})

	read, err := reader.Ruleset(t.Context(), "octo", "hello", 42)
	if err != nil {
		t.Fatal(err)
	}

	if change != nil {
		change(t, read)
	}

	definition := github.RulesetDefinition{
		Name: read.Name, Target: read.Target, Enforcement: read.Enforcement,
		Conditions: read.Conditions, Rules: read.Rules,
	}

	if read.BypassActors != nil {
		definition.BypassActors = *read.BypassActors
	}

	writer, came := taking(t, map[string]answer{rulesetPath: {body: `{"id": 42}`}})

	if _, err = writer.UpdateRuleset(t.Context(), "octo", "hello", 42, definition); err != nil {
		t.Fatal(err)
	}

	requests := came()
	if len(requests) != 1 || requests[0].method != http.MethodPut {
		t.Fatalf("the write came as %+v, want one PUT", requests)
	}

	return requests[0].body
}

// only is the parameters of the one rule a ruleset was read with.
func only(t *testing.T, read *github.Ruleset) *github.RuleParameters {
	t.Helper()

	if len(read.Rules) != 1 || read.Rules[0].Parameters == nil {
		t.Fatalf("read the rules %+v, want one that has parameters", read.Rules)
	}

	return read.Rules[0].Parameters
}

// written is the body a ruleset with the rules is written with.
func written(rules string) string {
	return `{
		"name": "main", "target": "branch", "enforcement": "active", "bypass_actors": [],
		"conditions": {"ref_name": {"include": ["~DEFAULT_BRANCH"], "exclude": []}},
		"rules": ` + rules + `}`
}

// A ruleset that is read and written back is written with every parameter
// GitHub gave its rules, the ones this package has no name for included:
// a write that left one out would weaken a rule the caller did not touch,
// or have GitHub refuse the rule. What the caller changed of a parameter
// that is named is what is written of it.
func TestARulesetWrittenBackKeepsTheParametersItWasReadWith(t *testing.T) {
	t.Parallel()

	const reviews = `{"type": "pull_request", "parameters": {
		"required_approving_review_count": 1, "dismiss_stale_reviews_on_push": true,
		"require_code_owner_review": false, "require_last_push_approval": false,
		"required_review_thread_resolution": false, "allowed_merge_methods": ["merge", "squash"],
		"automatic_copilot_code_review_enabled": false,
		"required_reviewers": [
			{"minimum_approvals": 1, "file_patterns": ["*.go"], "reviewer": {"id": 7, "type": "Team"}}
		]
	}}`

	for name, test := range map[string]struct {
		rules  string
		change func(t *testing.T, read *github.Ruleset)
		// want is the rules that are written, and "" for the ones served.
		want string
	}{
		"rules of types that are not named": {
			rules: `[
				{"type": "merge_queue", "parameters": {
					"check_response_timeout_minutes": 60, "grouping_strategy": "ALLGREEN",
					"max_entries_to_build": 5, "max_entries_to_merge": 5, "merge_method": "SQUASH",
					"min_entries_to_merge": 1, "min_entries_to_merge_wait_minutes": 5
				}},
				{"type": "workflows", "parameters": {
					"do_not_enforce_on_create": false,
					"workflows": [
						{"path": ".github/workflows/ci.yml", "ref": "refs/heads/main", "repository_id": 1296269},
						{"path": ".github/workflows/scan.yml", "repository_id": 1296270, "sha": "20a1"}
					]
				}},
				{"type": "code_scanning", "parameters": {"code_scanning_tools": [
					{"tool": "CodeQL", "security_alerts_threshold": "high_or_higher", "alerts_threshold": "errors"}
				]}},
				{"type": "commit_message_pattern", "parameters": {
					"name": "", "negate": false, "operator": "regex", "pattern": "^(fix|feat)<&>: "
				}}
			]`,
		},
		"parameters that are not named, of rules of the types that are": {
			rules: `[` + reviews + `, {"type": "required_status_checks", "parameters": {
				"strict_required_status_checks_policy": true, "do_not_enforce_on_create": true,
				"required_status_checks": [{"context": "lint", "integration_id": 15368}, {"context": "test"}]
			}}]`,
		},
		"a parameter that is not named and is null": {
			rules: `[{"type": "required_deployments", "parameters": {
				"required_deployment_environments": ["release"], "later": null
			}}]`,
		},
		"rules with no parameters, beside one that has some": {
			rules: `[
				{"type": "deletion"}, {"type": "non_fast_forward", "parameters": null},
				{"type": "required_signatures", "parameters": {}},
				{"type": "update", "parameters": {"update_allows_fetch_and_merge": true}}
			]`,
			want: `[
				{"type": "deletion"}, {"type": "non_fast_forward"},
				{"type": "required_signatures", "parameters": {}},
				{"type": "update", "parameters": {"update_allows_fetch_and_merge": true}}
			]`,
		},
		"a named parameter the caller changes": {
			rules: `[` + reviews + `]`,
			change: func(t *testing.T, read *github.Ruleset) {
				t.Helper()

				parameters := only(t, read)
				parameters.RequiredApprovingReviewCount = new(2)
				parameters.AllowedMergeMethods = []string{"rebase"}
			},
			want: `[{"type": "pull_request", "parameters": {
				"required_approving_review_count": 2, "dismiss_stale_reviews_on_push": true,
				"require_code_owner_review": false, "require_last_push_approval": false,
				"required_review_thread_resolution": false, "allowed_merge_methods": ["rebase"],
				"automatic_copilot_code_review_enabled": false,
				"required_reviewers": [
					{"minimum_approvals": 1, "file_patterns": ["*.go"], "reviewer": {"id": 7, "type": "Team"}}
				]
			}}]`,
		},
		"a named parameter the caller takes out": {
			rules: `[` + reviews + `]`,
			change: func(t *testing.T, read *github.Ruleset) {
				t.Helper()

				only(t, read).AllowedMergeMethods = nil
			},
			want: `[{"type": "pull_request", "parameters": {
				"required_approving_review_count": 1, "dismiss_stale_reviews_on_push": true,
				"require_code_owner_review": false, "require_last_push_approval": false,
				"required_review_thread_resolution": false,
				"automatic_copilot_code_review_enabled": false,
				"required_reviewers": [
					{"minimum_approvals": 1, "file_patterns": ["*.go"], "reviewer": {"id": 7, "type": "Team"}}
				]
			}}]`,
		},
		// The decoder reads a name in any case into the field that has it:
		// the parameter is that field's, and is not written a second time
		// under the name it came with.
		"a named parameter that came under another case, and that the caller changes": {
			rules: `[{"type": "pull_request", "parameters": {
				"Allowed_Merge_Methods": ["merge"], "required_reviewers": []
			}}]`,
			change: func(t *testing.T, read *github.Ruleset) {
				t.Helper()

				only(t, read).AllowedMergeMethods = []string{"squash"}
			},
			want: `[{"type": "pull_request", "parameters": {
				"allowed_merge_methods": ["squash"], "required_reviewers": []
			}}]`,
		},
		"a rule the caller adds beside the ones that were read": {
			rules: `[{"type": "required_deployments", "parameters": {"required_deployment_environments": ["live"]}}]`,
			change: func(_ *testing.T, read *github.Ruleset) {
				read.Rules = append(read.Rules, github.Rule{
					Type: "pull_request", Parameters: &github.RuleParameters{RequiredApprovingReviewCount: new(1)},
				})
			},
			want: `[
				{"type": "required_deployments", "parameters": {"required_deployment_environments": ["live"]}},
				{"type": "pull_request", "parameters": {"required_approving_review_count": 1}}
			]`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			want := test.want
			if want == "" {
				want = test.rules
			}

			if body := rewritten(t, test.rules, test.change); !same(t, body, written(want)) {
				t.Errorf("wrote back\n%s\nwant\n%s", body, written(want))
			}
		})
	}
}

// A rule made here is written as its fields say and in their order, with
// no parameters for one that has none, and with empty ones for one whose
// parameters name nothing.
func TestARuleMadeHereIsWrittenAsItsFieldsSay(t *testing.T) {
	t.Parallel()

	writer, came := taking(t, map[string]answer{rulesetPath: {body: `{"id": 42}`}})

	_, err := writer.UpdateRuleset(t.Context(), "octo", "hello", 42, github.RulesetDefinition{
		Name: "main", Target: "branch", Enforcement: "active",
		Rules: []github.Rule{
			{Type: "deletion"},
			{Type: "required_signatures", Parameters: &github.RuleParameters{}},
			{Type: "pull_request", Parameters: &github.RuleParameters{
				RequiredApprovingReviewCount: new(1), DismissStaleReviewsOnPush: new(true),
				RequireCodeOwnerReview: new(false), RequireLastPushApproval: new(false),
				RequiredReviewThreadResolution: new(false), AllowedMergeMethods: []string{"merge", "squash"},
			}},
			{Type: "required_status_checks", Parameters: &github.RuleParameters{
				StrictRequiredStatusChecksPolicy: new(false),
				RequiredStatusChecks: []github.StatusCheck{
					{Context: "gate"}, {Context: "scan", IntegrationID: new(int64(15368))},
				},
			}},
			{Type: "pull_request", Parameters: &github.RuleParameters{AllowedMergeMethods: []string{}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	const want = `{"name":"main","target":"branch","enforcement":"active","rules":[` +
		`{"type":"deletion"},` +
		`{"type":"required_signatures","parameters":{}},` +
		`{"type":"pull_request","parameters":{"required_approving_review_count":1,` +
		`"dismiss_stale_reviews_on_push":true,"require_code_owner_review":false,` +
		`"require_last_push_approval":false,"required_review_thread_resolution":false,` +
		`"allowed_merge_methods":["merge","squash"]}},` +
		`{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,` +
		`"required_status_checks":[{"context":"gate"},{"context":"scan","integration_id":15368}]}},` +
		`{"type":"pull_request","parameters":{"allowed_merge_methods":[]}}]}`

	requests := came()
	if len(requests) != 1 || requests[0].body != want {
		t.Errorf("wrote\n%+v\nwant the one body\n%s", requests, want)
	}
}

// Parameters that are kept are written in the order of their names with
// the named ones, the same at every write, and each as the JSON it was: a
// number keeps its digits, which a float64 would not hold.
func TestKeptParametersAreWrittenInTheOrderOfTheirNames(t *testing.T) {
	t.Parallel()

	const (
		read = `{"type": "pull_request", "parameters": {
			"zeta": [ 1.50, 1e400 ],
			"required_approving_review_count": 1,
			"alpha": {"id": 12345678901234567890123, "of": {"z": null, "a": ""}},
			"allowed_merge_methods": ["merge"]
		}}`
		want = `{"type":"pull_request","parameters":{` +
			`"allowed_merge_methods":["merge"],` +
			`"alpha":{"id":12345678901234567890123,"of":{"z":null,"a":""}},` +
			`"required_approving_review_count":1,"zeta":[1.50,1e400]}}`
	)

	// What is kept is not the bytes it was read from, which are the
	// decoder's to use again.
	from := []byte(read)

	var rule github.Rule
	if err := json.Unmarshal(from, &rule); err != nil {
		t.Fatal(err)
	}

	clear(from)

	for range 8 {
		got, err := json.Marshal(rule)
		if err != nil {
			t.Fatal(err)
		}

		if string(got) != want {
			t.Fatalf("wrote\n%s\nwant\n%s", got, want)
		}
	}

	// A value is written as a pointer to it is.
	if rule.Parameters == nil {
		t.Fatal("the rule was read with no parameters")
	}

	got, err := json.Marshal(struct {
		Type       string                `json:"type"`
		Parameters github.RuleParameters `json:"parameters"`
	}{Type: rule.Type, Parameters: *rule.Parameters})
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != want {
		t.Errorf("a value wrote\n%s\nwant\n%s", got, want)
	}
}

// A copy of parameters is its own: what is read into one after the copy
// was made, and what is set in it, is not in the other. Parameters read
// into ones that hold some already are added to them, as a named one is.
func TestACopyOfParametersKeepsWhatItWasMadeWith(t *testing.T) {
	t.Parallel()

	var first github.RuleParameters
	if err := json.Unmarshal([]byte(`{"environments": ["release"], "wait": 5}`), &first); err != nil {
		t.Fatal(err)
	}

	second := first
	second.RequiredApprovingReviewCount = new(2)

	if err := json.Unmarshal([]byte(`{"wait": 9, "later": true}`), &second); err != nil {
		t.Fatal(err)
	}

	third := second
	if err := json.Unmarshal([]byte(`null`), &third); err != nil {
		t.Fatal(err)
	}

	const again = `{"environments":["release"],"later":true,"required_approving_review_count":2,"wait":9}`

	for name, test := range map[string]struct {
		parameters github.RuleParameters
		want       string
	}{
		"the first":                  {parameters: first, want: `{"environments":["release"],"wait":5}`},
		"its copy, read into again":  {parameters: second, want: again},
		"a copy a null is read into": {parameters: third, want: again},
	} {
		got, err := json.Marshal(test.parameters)
		if err != nil {
			t.Fatal(err)
		}

		if string(got) != test.want {
			t.Errorf("%s wrote\n%s\nwant\n%s", name, got, test.want)
		}
	}
}

// Parameters that are no object, and a named one that is not of its type,
// are an answer that is not the one documented: the read is refused, and
// returns no ruleset.
func TestParametersThatAreNotTheOnesDocumentedAreRefused(t *testing.T) {
	t.Parallel()

	for name, parameters := range map[string]string{
		"a list":                           `[]`,
		"a sentence":                       `"none"`,
		"a number":                         `7`,
		"a boolean":                        `true`,
		"a named one of another type":      `{"required_approving_review_count": "two"}`,
		"a named one that is an object":    `{"allowed_merge_methods": {"merge": true}}`,
		"checks that are not each a check": `{"required_status_checks": ["lint"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			reader, _ := answering(t, map[string]answer{rulesetPath: {body: `{
				"id": 42, "name": "main", "target": "branch", "enforcement": "active",
				"rules": [{"type": "pull_request", "parameters": ` + parameters + `}]}`}})

			read, err := reader.Ruleset(t.Context(), "octo", "hello", 42)
			if !errors.Is(err, fragglerock.ErrUnexpected) {
				t.Errorf("err = %v, want ErrUnexpected", err)
			}

			if _, typed := errors.AsType[*json.UnmarshalTypeError](err); !typed {
				t.Errorf("err = %v, want the decoder's error of a type in its chain", err)
			}

			if read != nil {
				t.Errorf("read %+v with the refusal", read)
			}
		})
	}
}
