package taskloop_test

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

const gateDocumentTest = `package document

import (
    "os"
    "testing"
)

func TestDocument(t *testing.T) {
    data, err := os.ReadFile("document.txt")
    if err != nil || string(data) != "ready" {
        t.Fatalf("document = %q, error = %v", data, err)
    }
}
`

// Behavior 39: acceptance tests are pinned once after verification on the base and closure of review findings and causes; command-level failure returns its output and reason to the author.
func TestGatePinsReviewedAcceptance(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.task.Criteria[0].Verify = "auto"
	f.task.Criteria[0].Text = "document.txt contains exactly ready"
	const setup = "echo environment-ready > prepared.local"
	gateBase(f, gate.Definition{Prepare: []string{setup}, Checks: []gate.Check{{Run: "git hash-object prepared.local"}}}, nil)
	read := call("read", "path", "prepared.local")
	const command = "go test -count=1 -run TestDocument document_test.go"
	const file = "document_test.go"
	broken := strings.Replace(gateDocumentTest, "os.ReadFile", "os.ReadDocumnt", 1)
	weak := strings.Replace(gateDocumentTest, `string(data) != "ready"`, "len(data) == 0", 1)
	partial := strings.Replace(gateDocumentTest, `string(data) != "ready"`, "len(data) != 5", 1)
	f.coord = turns(gatePropose(true, call("propose_done", "reason", "document ready")))
	f.impl = turns(
		respond(read),
		respond(write(file, broken), call("report", "status", "done", "summary", "check exact text", "command", command)),
		respond(write(file, weak), gateFixed("corrected the reader", command, 1)),
		respond(write(file, partial), gateFixed("checked the required size", command, 7)),
		respond(write(file, gateDocumentTest), gateFixed("compared the required text", command, 7)),
		respond(write("document.txt", "ready"), done()),
	)
	f.review = turns(
		respond(call("report", "findings", []session.Finding{{Number: 7, Location: file, Observation: "any nonempty document passes", Expected: "require the exact text"}})),
		gateClosed(false, 7), gateClosed(true, 7), testdir.NoFindings(), testdir.NoFindings(),
	)
	authors, reviewer := gateRecord(&f.impl), gateRecord(&f.review)
	f.finish()
	if !gateMessageContains(authors()[:1], setup) {
		t.Fatal("acceptance author did not receive the setup commands")
	}
	if !slices.ContainsFunc(authors(), func(q codex.Request) bool {
		return strings.Contains(testdir.ToolOutput(q, read.CallID), "environment-ready")
	}) {
		t.Fatal("acceptance author could not read the prepared file")
	}
	if !gateMessageContains(authors(), "ReadDocumnt", "테스트 단위 실패", "명령 단위", command) ||
		!gateMessageContains(reviewer(), "--- FAIL: TestDocument", "document.txt", "고정 전 실행") {
		t.Fatal("missing compile diagnostic for the acceptance author or base test failure for the reviewer")
	}
	e := gateEvidenceFor(t, reviewer())
	if e.Acceptance.Command != command || !slices.Equal(e.Acceptance.Files, []string{file}) ||
		f.git("show", "main:"+file) != strings.TrimSpace(gateDocumentTest) || gateCheck(t, e.Checks, command).Exit != 0 {
		t.Fatalf("final acceptance: %v", e.Acceptance)
	}
	if pins := strings.Count(f.log.String(), "인수 테스트 고정 "); pins != 1 {
		t.Fatalf("announced %d pins:\n%s", pins, f.log.String())
	}
}

// Behavior 40: the implementation must satisfy the pinned tests; changing or deleting pinned files rejects the candidate with findings for each file.
func TestGateProtectsPinnedAcceptance(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.task.Criteria[0].Verify = "auto"
	f.task.Criteria[0].Text = "document.txt matches the approved text"
	const command = "go test -count=1 document_test.go"
	const file = "document_test.go"
	const expected = "approved.txt"
	source := strings.Replace(gateDocumentTest, `if err != nil || string(data) != "ready" {`,
		`want, readErr := os.ReadFile("approved.txt")
    if readErr != nil || err != nil || string(data) != string(want) {`, 1)
	removeExpected := "rm " + expected
	if runtime.GOOS == "windows" {
		removeExpected = "del " + expected
	}
	proposal := call("propose_done", "reason", "document ready")
	f.coord = turns(gatePropose(true, proposal), gateRepair("p2", 1, 2))
	f.impl = turns(
		respond(write(file, source), write(expected, "ready"), call("report", "status", "done", "summary", "compare the document with approved text", "command", command)),
		respond(write(file, "package document\nimport \"testing\"\nfunc TestDocument(t *testing.T) {}\n"), call("shell", "command", removeExpected), write("document.txt", "draft"), done()),
		respond(write(file, source), write(expected, "ready"), write("document.txt", "ready"), gateFixed("restored the checks and corrected the document", "", 1, 2)),
	)
	f.review = turns(testdir.NoFindings(), gateClosed(true, 1, 2), testdir.NoFindings())
	coordinator, authors, reviewer := gateRecord(&f.coord), gateRecord(&f.impl), gateRecord(&f.review)
	f.finish()
	v := gateRejected(t, coordinator(), proposal.CallID)
	for path, word := range map[string]string{file: "바뀌", expected: "지웠"} {
		if !slices.ContainsFunc(v.Findings, func(f session.Finding) bool { return f.Location == path && strings.Contains(f.Observation, word) }) {
			t.Errorf("missing %s finding for %s: %v", word, path, v.Findings)
		}
	}
	if !gateMessageContains(authors(), "# 지적", file, expected, "복원") {
		t.Error("implementation did not receive both file findings")
	}
	e := gateEvidenceFor(t, reviewer())
	if e.Acceptance.Command != command || !slices.Contains(e.Acceptance.Files, file) || !slices.Contains(e.Acceptance.Files, expected) {
		t.Fatalf("pinned command and files: %v", e.Acceptance)
	}
	if check := gateCheck(t, e.Checks, command); check.Exit != 0 {
		t.Fatalf("restored acceptance failed: %s", check.Tail)
	}
	for path, want := range map[string]string{file: strings.TrimSpace(source), expected: "ready", "document.txt": "ready"} {
		if got := f.git("show", "main:"+path); got != want {
			t.Errorf("published %s = %q, want %q", path, got, want)
		}
	}
}

func gateMessageContains(requests []codex.Request, words ...string) bool {
	for _, q := range requests {
		for _, item := range q.Items {
			if item.Role == "user" && !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(item.Text, word) }) {
				return true
			}
		}
	}
	return false
}
