package taskloop_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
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
	checkReviewReuse(t, requests)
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

// A changed requirement can obsolete a project expectation without changing the
// pinned acceptance test. Only a new candidate or an explained retry runs again.
func TestTaskUpdatesOldExpectationWithoutRepinning(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.task.Criteria[0].Verify = "auto"
	f.task.Criteria[0].Text = "Publish ready instead of draft"
	const restriction = "Do not modify the existing checks in project.cjs"
	f.task.Constraints = []string{restriction}
	count := filepath.Join(f.root, "runs.txt")
	name, err := json.Marshal(count)
	if err != nil {
		t.Fatal(err)
	}
	const check = "node project.cjs"
	const acceptance = "node acceptance.cjs"
	const pinned = "require('assert').strictEqual(require('fs').readFileSync('document.txt', 'utf8'), 'ready')"
	gateBase(f, gate.Definition{Prepare: []string{}, Checks: []gate.Check{{Run: check, Paths: []string{"document.txt", "expected.txt"}}}}, map[string]string{
		"document.txt": "draft", "expected.txt": "draft",
		"project.cjs": "const fs = require('fs'); fs.appendFileSync(" + string(name) + ", fs.readFileSync('expected.txt','utf8')+'\\n'); require('assert').strictEqual(fs.readFileSync('document.txt','utf8'),fs.readFileSync('expected.txt','utf8'))",
	})
	again := call("propose_done", "reason", "same files")
	const evidence = "confirmed the test service recovered"
	f.coord = turns(gatePropose(true, call("propose_done", "reason", "published")),
		respond(again),
		respond(call("propose_done", "reason", "verify again", "retry_reason", evidence)),
		gateRepair("p2", 1))
	f.impl = turns(respond(write("acceptance.cjs", pinned), call("report", "status", "done", "summary", "check published text", "command", acceptance)),
		respond(write("document.txt", "ready"), done()),
		respond(write("expected.txt", "ready"), gateFixed("updated only the old publication expectation", "", 1)))
	f.review = turns(testdir.NoFindings(), gateClosed(true, 1), testdir.NoFindings())
	coord, author, review := gateRecord(&f.coord), gateRecord(&f.impl), gateRecord(&f.review)
	f.finish()
	if !gateMessageContains(author()[:1], check, "expected.txt") || !gateMessageContains(review()[:1], check, "expected.txt", acceptance) {
		t.Fatal("missing existing check or affected paths before pinning")
	}
	rejected := gateRejected(t, coord(), again.CallID)
	if !strings.Contains(rejected.Reason, "다시 실행하지 않았습니다") || len(rejected.Findings) != 1 || rejected.Findings[0].Location != check {
		t.Fatalf("lost the actionable failure on unchanged submission: %+v", rejected)
	}
	checkExpectationGuidance(t, restriction, rejected.Findings[0].Expected, coord(), author(), review())
	runs, err := os.ReadFile(count)
	if err != nil || strings.Join(strings.Fields(string(runs)), ",") != "draft,draft,draft,ready" || !strings.Contains(f.log.String(), evidence) {
		t.Fatalf("expected base, failed candidate, explicit retry and corrected candidate. Got %q (%v)\n%s", runs, err, f.log.String())
	}
	e := gateEvidenceFor(t, review())
	if gateCheck(t, e.Checks, acceptance).Exit != 0 || gateCheck(t, e.Checks, check).Exit != 0 || f.file("acceptance.cjs") != pinned || f.file("expected.txt") != "ready" || strings.Count(f.log.String(), "인수 테스트 고정 ") != 1 {
		t.Fatalf("changed the pin or failed to publish the updated expectation: %+v", e)
	}
}

const (
	conflictSetup      = "git show HEAD:base.txt"
	conflictCheck      = "node project.cjs"
	conflictAcceptance = "node acceptance.cjs"
	conflictClaim      = "Task forbids changing project.cjs, which expects draft instead of the required ready"
)

func conflictTask(t *testing.T, changes ...codex.Item) *taskFixture {
	t.Helper()
	f := newTask(t)
	f.task.Criteria[0] = gate.Criterion{Text: "Publish ready instead of draft and preserve base.txt", Verify: "auto"}
	f.task.Constraints = []string{"Do not change the expectation in project.cjs"}
	const pinned = "require('assert').strictEqual(require('fs').readFileSync('document.txt','utf8'),'ready')"
	gateBase(f, gate.Definition{Prepare: []string{conflictSetup}, Checks: []gate.Check{
		{Run: conflictCheck}, {Run: "git grep -q base HEAD -- base.txt"},
	}}, map[string]string{"document.txt": "draft", "project.cjs": strings.Replace(pinned, "'ready'", "'draft'", 1)})
	f.impl = turns(
		respond(write("acceptance.cjs", pinned), call("report", "status", "done", "summary", "require ready", "command", conflictAcceptance)),
		respond(append(changes, done())...),
	)
	return f
}

func TestGateReviewsCheckConflictAndLands(t *testing.T) {
	t.Parallel()
	f := conflictTask(t, write("document.txt", "ready"))
	first := call("propose_done", "reason", "published")
	f.coord = turns(gatePropose(true, first), respond(call("propose_done", "reason", "published", "check_conflict", conflictClaim)))
	read := call("read", "path", "project.cjs")
	f.review = turns(testdir.NoFindings(), respond(read), testdir.NoFindings())
	coord, review := gateRecord(&f.coord), gateRecord(&f.review)
	f.finish()
	v := gateRejected(t, coord(), first.CallID)
	if v.Review.Findings != nil || len(v.Failed) != 1 || v.Failed[0].Command != conflictCheck {
		t.Fatalf("first submission should stop before final review: %+v", v)
	}
	checkConflictEvidence(t, review(), read, f.task.Constraints[0])
	log := f.log.String()
	if got := f.result(); got.Reason != "passed" || got.Round != 2 || f.git("show", "main:document.txt") != "ready" ||
		!strings.Contains(f.file("project.cjs"), "'draft'") || !strings.Contains(log, "harness: 최종 리뷰에서 변경 금지 충돌 확인 후 통과 ("+conflictClaim+" · 실패한 checks: "+conflictCheck) {
		t.Fatalf("expected reviewed landing with the original test: %+v\n%s", got, log)
	}
}

func checkConflictEvidence(t *testing.T, requests []codex.Request, read codex.Item, restriction string) {
	t.Helper()
	e := gateEvidenceFor(t, requests)
	if len(requests) != 3 || e.CheckConflict != conflictClaim || !testdir.ContainsText(requests[1], restriction) ||
		!strings.Contains(testdir.ToolOutput(requests[2], read.CallID), "'draft'") ||
		gateCheck(t, e.Checks, conflictSetup).Exit != 0 || gateCheck(t, e.Checks, conflictAcceptance).Exit != 0 ||
		gateCheck(t, e.Checks, conflictCheck).Exit == 0 {
		t.Fatalf("missing independent comparison: %+v", e)
	}
}

func TestGateRejectsCheckConflict(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, expected string
		changes        []codex.Item
	}{
		{"regression", "최종 리뷰 지적", []codex.Item{write("document.txt", "ready"), write("base.txt", "lost")}},
		{"failed acceptance", "cmd:" + conflictAcceptance, []codex.Item{write("document.txt", "incomplete")}},
		{"changed pin", "acceptance:acceptance.cjs", []codex.Item{write("document.txt", "ready"), write("acceptance.cjs", "// bypass")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := conflictTask(t, tc.changes...)
			first := call("propose_done", "reason", "published", "check_conflict", conflictClaim)
			again := call("propose_done", "reason", "unchanged", "check_conflict", conflictClaim)
			idle := testdir.Text("blocked")
			f.coord = turns(gatePropose(true, first), respond(again), idle, idle, idle, idle, idle, idle)
			finding := session.Finding{Number: 2, Location: "base.txt", Observation: "original text lost", Expected: "preserve base"}
			f.review = turns(testdir.NoFindings(), respond(call("report", "findings", []session.Finding{finding})))
			coord, review := gateRecord(&f.coord), gateRecord(&f.review)
			f.finish()
			v := gateRejected(t, coord(), first.CallID)
			replay := gateRejected(t, coord(), again.CallID)
			if replay.PreviousCheckRound != 1 || !reflect.DeepEqual(replay.Review, v.Review) ||
				!slices.Contains(v.FailureKeys, "cmd:"+conflictCheck) || f.git("show", "main:document.txt") != "draft" {
				t.Fatalf("expected unchanged rejection without landing: %+v then %+v", v, replay)
			}
			if tc.name == "regression" {
				if len(review()) != 2 || !strings.Contains(v.Reason, tc.expected) || !slices.Equal(v.Review.Findings, []session.Finding{finding}) ||
					len(v.Failed) != 2 || gateEvidenceFor(t, review()).CheckConflict != conflictClaim {
					t.Fatalf("missing review rejection for mixed failures: %+v", v)
				}
			} else if len(review()) != 1 || v.Review.Findings != nil || !slices.Contains(v.FailureKeys, tc.expected) {
				t.Fatalf("acceptance failure must prevent final review: %+v", v)
			}
		})
	}
}

func checkExpectationGuidance(t *testing.T, restriction, expected string, coord, author, review []codex.Request) {
	t.Helper()
	const priority = "변경 금지는 일반 테스트 갱신 지침과 조율자 결정보다 항상 우선"
	for role, q := range map[string]codex.Request{"planner": coord[0], "test author": author[0], "implementer": author[1], "reviewer": review[0]} {
		if !testdir.ContainsText(q, restriction) || !strings.Contains(q.Instructions, priority) {
			t.Errorf("%s did not receive the restriction and its priority", role)
		}
	}
	if !gateMessageContains(review[:1], "# 인수 테스트 검토", "기존 필수 검사", "충돌하는 조건", "재현 근거") ||
		!gateMessageContains(review, "# 최종 리뷰", "기존 테스트 기대값", "조율자 승인과 관계없이") {
		t.Error("missing conflict guidance for acceptance or final review")
	}
	for _, word := range []string{priority, "기존 필수 검사", "충돌하는 조건", "재현 근거"} {
		if !strings.Contains(expected, word) {
			t.Errorf("check failure lacks %q: %s", word, expected)
		}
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

func checkReviewReuse(t *testing.T, reviews []codex.Request) {
	t.Helper()
	last := reviews[len(reviews)-1]
	earlier := reviews[len(reviews)-2]
	if len(last.Items) <= len(earlier.Items) || !reflect.DeepEqual(last.Items[:len(earlier.Items)], earlier.Items) {
		t.Fatal("final review changed the previous review prefix")
	}
	latest := last.Items[len(last.Items)-1].Text
	if !strings.Contains(latest, "와 동일] diff --git a/document_test.go") ||
		!strings.Contains(latest, "+ready") || !strings.Contains(latest, "# Task and gate evidence") {
		t.Fatalf("missing unchanged test reference, new document or evidence: %.700s", latest)
	}
	count := 0
	for _, item := range last.Items {
		count += strings.Count(item.Text, "+func TestDocumentPreservesBase(")
	}
	// Each of the three distinct revisions must appear once.
	if count != 3 {
		t.Fatalf("got %d complete test patches, want 3", count)
	}
}

func checkAuthorTransition(t *testing.T, requestsByAuthor []codex.Request, read codex.Item) {
	t.Helper()

	implementation := requestsByAuthor[len(requestsByAuthor)-1]
	if !strings.Contains(testdir.ToolOutput(implementation, read.CallID), "environment-ready") || !testdir.ContainsText(implementation, "# Piece p2") {
		t.Fatal("the pinned author lost its earlier tool result or its new assignment")
	}
	acceptance := requestsByAuthor[len(requestsByAuthor)-2]
	if implementation.Instructions != acceptance.Instructions || !reflect.DeepEqual(implementation.Tools, acceptance.Tools) ||
		len(implementation.Items) <= len(acceptance.Items) || !reflect.DeepEqual(implementation.Items[:len(acceptance.Items)], acceptance.Items) {
		t.Fatal("switching to implementation changed the acceptance request prefix")
	}
	if !testdir.ContainsText(acceptance, "현재 단계: 인수 테스트 작성") || !strings.Contains(implementation.Items[len(implementation.Items)-1].Text, "현재 단계: 기능 구현") {
		t.Fatal("implementation did not receive its new assignment after the acceptance history")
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
		testdir.Check(respond(call("report", "status", "done", "summary", "wrong stage", "command", check)), func(q codex.Request) {
			if testdir.ToolOutput(q, read.CallID) != "" || !testdir.ContainsText(q, check) {
				t.Error("fresh assignment must receive the pin without the author's transcript")
			}
		}),
		testdir.Check(respond(write("story.txt", "published"), done()), func(q codex.Request) {
			if !strings.Contains(q.Items[len(q.Items)-1].Output, "command is only allowed for acceptance tests") {
				t.Error("an implementation report cannot set an acceptance command")
			}
		}))
	f.finish()
}
