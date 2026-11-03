package engine

import "testing"

type submitScopeCase struct {
	name, file, rule, match string
	check                   []string
	noAllowed               bool
}

func TestSubmitScope(t *testing.T) {
	t.Parallel()
	for _, tc := range []submitScopeCase{
		{name: "missing grounds and spec claim", file: "src/setup_test.go", match: "[test] — 근거 없음"},
		{name: "other directory 2a", file: "other/extra.go", rule: "2a", check: gateArgs("content", "other/extra.go", "changed\n"), match: "[other] — §3.5 밖"},
		{name: "production rule 1", file: "src/extra.go", rule: "1", match: "[same-dir] — §3.5 밖"},
		{name: "2a without check", file: "src/extra.go", rule: "2a", match: "[same-dir] — §3.5 밖"},
		{name: "test rule 2b", file: "src/extra_test.go", rule: "2b", match: "[test] — §3.5 밖"},
		{name: "JSON path", file: "src/extra&name.go", match: "[same-dir] — 근거 없음"},
		{name: "valid test grounds", file: "src/extra_test.go", rule: "1", match: "[test] — rule 1: file-specific grounds"},
		{name: "valid declaration grounds", file: "src/extra.go", rule: "2b", match: "[same-dir] — rule 2b: file-specific grounds"},
		{name: "inside allowed", file: "src/main.go"},
		{name: "no allowed", file: "other/extra.go", rule: "2a", noAllowed: true},
	} {
		t.Run(tc.name, parallelFixtureBubble(func(t *testing.T) {

			checkScopeSubmission(t, tc)
		}))
	}
}
