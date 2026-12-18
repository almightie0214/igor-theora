package taskloop_test

import (
	"encoding/json"
	"net/http"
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

func TestDocumentPreservesBase(t *testing.T) {
    data, err := os.ReadFile("base.txt")
    if err != nil || string(data) != "base\n" {
        t.Fatalf("original document changed: %q, error = %v", data, err)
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
	const command = "go test -v -count=1 -run TestDocument document_test.go"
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
	checkAuthorTransition(t, authors(), read)
	if !gateMessageContains(authors()[:1], setup) {
		t.Fatal("acceptance author did not receive the setup commands")
	}
	if !slices.ContainsFunc(authors(), func(q codex.Request) bool {
		return strings.Contains(testdir.ToolOutput(q, read.CallID), "environment-ready")
	}) {
		t.Fatal("acceptance author could not read the prepared file")
	}
	if !gateMessageContains(authors(), "ReadDocumnt", "테스트 단위 실패", "명령 단위", command) ||
		!gateMessageContains(reviewer(), "--- FAIL: TestDocument", "--- PASS: TestDocumentPreservesBase", "document.txt", "고정 전 실행") {
		t.Fatal("missing compile diagnostic for the acceptance author or base test failure for the reviewer")
	}
	requests := reviewer()
	last := requests[len(requests)-1]
	if !testdir.ContainsText(last, "# 고정 전 실행 확인") || !testdir.ContainsText(last, "# 원인 확인") ||
		!slices.ContainsFunc(last.Items, func(i codex.Item) bool {
			return i.Name == "report" && strings.Contains(i.Arguments, "any nonempty document passes")
		}) {
		t.Fatal("final review lost the acceptance review and cause checks")
	}
	e := gateEvidenceFor(t, requests)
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
	if !gateMessageContains(authors()[1:2], "# Piece p2", command, file, expected) {
		t.Fatal("the implementer did not receive the pinned command and both protected paths before editing")
	}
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

// Only one implementation may inherit the acceptance author's conversation.
// A later review must deliver its first finding even if the author already
// answered a finding with the same sequence number while writing tests.
func TestTaskContinuesAuthorAlongsideParallelWork(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.task.Criteria[0].Verify = "auto"
	const command = "node check.cjs"
	const test = "const assert=require('assert');assert.equal(require('fs').readFileSync('story.txt','utf8'),'finished')"
	read := call("read", "path", "base.txt")
	issue := session.Finding{Number: 1, Location: "check.cjs", Observation: "check the title", Expected: "correct title"}
	f.coord = turns(respond(call("spawn", "acceptance", true, "description", "check the story"), call("wait"),
		call("spawn", "description", "write the story"), call("spawn", "description", "draw the cover"), call("wait"), call("wait"),
		call("propose_done", "reason", "edition finished")), gateRepair("p2", 1))
	f.impl = testdir.Steps(testdir.Fixed(respond(read, write("check.cjs", test), call("report", "status", "done", "summary", "checked the story", "command", command))),
		testdir.Fixed(respond(write("check.cjs", test+"\n"), gateFixed("checked the title", command, 1))),
		implementationReply(t, read), implementationReply(t, read),
		testdir.Check(respond(write("copyright.txt", "publisher"), gateFixed("add copyright", "", 1)), func(q codex.Request) {
			if !testdir.ContainsText(q, "missing copyright") || testdir.ToolOutput(q, read.CallID) == "" {
				t.Error("first implementation finding or author context was lost")
			}
		}))
	f.review = turns(respond(call("report", "findings", []session.Finding{issue})), gateClosed(true, 1), testdir.NoFindings(),
		respond(call("report", "findings", []session.Finding{{Number: 1, Location: "copyright.txt", Observation: "missing copyright", Expected: "name publisher"}})), gateClosed(true, 1), testdir.NoFindings())
	f.finish()
	detail, err := f.opts.Store.ConsoleDetail(t.Context(), f.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(detail.Sessions)
	if err != nil {
		t.Fatal(err)
	}
	var sessions []struct {
		Role, Piece string
		Prior       string `json:"prior_piece"`
	}
	if err = json.Unmarshal(data, &sessions); err != nil {
		t.Fatal(err)
	}
	var owners []string
	for _, s := range sessions {
		if s.Role == "implementer" {
			owners = append(owners, s.Prior+"/"+s.Piece)
		}
	}
	slices.Sort(owners)
	if !slices.Equal(owners, []string{"/p3", "p1/p2"}) {
		t.Fatalf("session owners %v", owners)
	}
	if f.file("story.txt") != "finished" || f.file("cover.txt") != "green" || f.file("copyright.txt") != "publisher" {
		t.Fatal("incomplete edition")
	}
}

func implementationReply(t *testing.T, read codex.Item) testdir.Answer {
	return func(_ *http.Request, q codex.Request) (codex.Response, error) {
		continued := testdir.ToolOutput(q, read.CallID) != ""
		if testdir.ContainsText(q, "# Piece p3") {
			if continued {
				t.Error("parallel implementation took over the same transcript")
			}
			return respond(write("cover.txt", "green"), done()), nil
		}
		if !continued || !testdir.ContainsText(q, "# Piece p2") {
			t.Error("missing author history")
		}
		return respond(write("story.txt", "finished"), done()), nil
	}
}

func checkAuthorTransition(t *testing.T, requestsByAuthor []codex.Request, read codex.Item) {
	t.Helper()

	implementation := requestsByAuthor[len(requestsByAuthor)-1]
	if !strings.Contains(testdir.ToolOutput(implementation, read.CallID), "environment-ready") || !testdir.ContainsText(implementation, "# Piece p2") {
		t.Fatal("the pinned author lost its earlier tool result or its new assignment")
	}
	if strings.Contains(implementation.Instructions, "인수 테스트만 작성") || !strings.Contains(implementation.Instructions, "기능을 구현") {
		t.Fatal("implementation received the wrong contract")
	}
	for _, tool := range implementation.Tools {
		if tool.Name == "report" && strings.Contains(string(tool.Parameters), "command") {
			t.Error("the acceptance command is still part of the report schema")
		}
	}
}

func TestTaskFreshImplementationAfterPin(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.task.Criteria[0].Verify = "auto"
	const check = "node check.cjs"
	read := call("read", "path", "base.txt")
	f.coord = turns(respond(call("spawn", "acceptance", true, "description", "verify publication"), call("wait"),
		call("spawn", "description", "publish draft", "fresh", true), call("wait"), call("propose_done", "reason", "ready")))
	f.impl = testdir.Steps(testdir.Fixed(respond(read, write("check.cjs", "require('fs').accessSync('story.txt')"),
		call("report", "status", "done", "summary", "verify the published story", "command", check))),
		testdir.Check(respond(write("story.txt", "published"), done()), func(q codex.Request) {
			if testdir.ToolOutput(q, read.CallID) != "" || !testdir.ContainsText(q, check) {
				t.Error("fresh assignment must receive the pin without the author's transcript")
			}
		}))
	f.finish()
}
