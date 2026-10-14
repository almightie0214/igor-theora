package engine

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
)

var jevEvidence = flag.String("jev-evidence", "", "optional evidence directory name under repository .theora/evidence")
var jevSource = flag.String("jev-source", "working-tree", "tested source identity, not the synthetic base commit")
var jevPython = flag.String("jev-python", "", "optional Python executable for offline evaluation checks")

type jevCase struct {
	ID, Task, Category, Work string
	Touches, Allowed, Edit   []string
	Finding                  *agent.Finding
	Scores                   map[string]float64
	Off, Missing             bool
	ExpectedReason           string   `json:"expected_reason"`
	ExpectedPaths            []string `json:"expected_paths"`
	ExpectedTypes            []string `json:"expected_types"`
}

type jevData struct {
	Files      map[string]string
	DigestText string `json:"digest_text"`
	Cases      []jevCase
}

type jevCall struct {
	State     string                `json:"state"`
	Questions []codex.JudgeQuestion `json:"questions"`
}

type jevJudge struct {
	data  jevCase
	calls map[string]jevCall
}

func (j *jevJudge) Nouls(_ context.Context, state string, qs []codex.JudgeQuestion) (map[string]float64, codex.JudgeUsage, error) {
	kind := "lessons"
	if strings.Contains(qs[0].ID, "/") {
		kind = "files"
	}
	j.calls[kind] = jevCall{state, append([]codex.JudgeQuestion(nil), qs...)}
	answers := map[string]float64{}
	for _, q := range qs {
		p, ok := j.data.Scores[q.ID]
		if !ok {
			p = .09
		}
		answers[q.ID] = p
	}
	if j.data.Missing {
		delete(answers, qs[0].ID)
	}
	return answers, codex.JudgeUsage{Requests: 1, InputTokens: 42}, nil
}

type jevRecord struct {
	Request       *jevCall      `json:"request"`
	Prepare       any           `json:"prepare"`
	CaptureStatus string        `json:"capture_status"`
	Used          *relevantUsed `json:"used,omitempty"`
}

type jevExport struct {
	ID         string         `json:"id"`
	Goal       string         `json:"goal"`
	Task       string         `json:"task"`
	Attempt    int            `json:"attempt"`
	Base       string         `json:"base"`
	Digest     string         `json:"digest"`
	Files      jevRecord      `json:"files"`
	Lessons    jevRecord      `json:"lessons"`
	Diff       []string       `json:"diff"`
	Outside    []string       `json:"outside"`
	ToolCounts map[string]int `json:"tool_counts"`
}

func TestJevSelectionCases(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/jev-selection/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtureData jevData
	if err := json.Unmarshal(data, &fixtureData); err != nil {
		t.Fatal(err)
	}
	var exports []jevExport
	for _, tc := range fixtureData.Cases {
		t.Run(tc.ID, func(t *testing.T) {
			exports = append(exports, runJevCase(t, fixtureData, tc))
		})
	}
	if t.Failed() {
		return
	}
	if *jevEvidence != "" {
		exportJevCases(t, data, exports)
	} else if *jevPython != "" {
		t.Fatal("jev-python requires jev-evidence")
	}
}

func runJevCase(t *testing.T, data jevData, tc jevCase) jevExport {
	f := newFixture(t, []graph.Task{{ID: tc.Task}}, nil)
	f.commit(data.Files)
	f.moveMain("HEAD")
	f.write(".theora/lessons/digest.md", data.DigestText)
	j := &jevJudge{data: tc, calls: map[string]jevCall{}}
	f.deps.Judge = j
	f.deps.JudgeSettings = &config.Judge{Provider: "typesafe", Model: "jev-fixture"}
	if tc.Off {
		f.deps.Judge = nil
	}
	f.e = New(f.deps)
	f.transition(tc.Task, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	task := f.task(tc.Task)
	task.Attempt = 1
	task.Spec, task.Touches, task.Allowed = tc.Work, tc.Touches, tc.Allowed
	a := f.e.newAttempt(task, nil)
	if tc.Finding != nil {
		payload, err := json.Marshal(map[string]any{"needs": "fix", "verdict": "changes_requested", "findings": []agent.Finding{*tc.Finding}})
		if err != nil {
			t.Fatal(err)
		}
		seedJudgeRun(t, f, a, "goal_review", 0, "succeeded", string(payload))
	}
	lessons, files := prepareJudge(t, f, a)
	if tc.Finding != nil {
		state := j.calls["lessons"].State
		requireText(t, state, tc.Finding.File, tc.Finding.Summary, tc.Finding.Reason, "현재 수정 지적 (Goal review)")
	}
	if files == nil || files.Selection != tc.ExpectedReason || !reflect.DeepEqual(append([]string{}, files.Paths...), tc.ExpectedPaths) {
		t.Fatalf("selection: %+v want=%s %v", files, tc.ExpectedReason, tc.ExpectedPaths)
	}
	if !reflect.DeepEqual(sectionPaths(a.packet.RelevantFiles), tc.ExpectedPaths) && len(tc.ExpectedPaths) != 0 {
		t.Fatal("packet selection differs")
	}
	checkJevNoTargets(t, tc, files, j)
	if len(tc.ExpectedPaths) == 0 && a.packet.RelevantFiles != "" {
		t.Fatal("empty selection produced packet section")
	}
	if tc.ExpectedTypes != nil && !reflect.DeepEqual(lessons.Given.Types, tc.ExpectedTypes) {
		t.Fatalf("lesson selection=%v", lessons.Given.Types)
	}
	out := jevExport{ID: tc.ID, Goal: "g1", Task: tc.Task, Attempt: 1, Base: a.base, Digest: lessons.Given.Digest}
	out.Files = jevRecord{Request: jevRequest(t, j, "files", files.Input), Prepare: files, CaptureStatus: "pending"}
	out.Lessons = jevRecord{Request: jevRequest(t, j, "lessons", lessons.Given.Input), Prepare: lessons.Given, CaptureStatus: "not_applicable"}
	out.UsedCapture(t, f, a, tc.Edit)
	return out
}

func checkJevNoTargets(t *testing.T, tc jevCase, files *relevantNote, j *jevJudge) {
	if tc.ExpectedReason == "no_targets" && (files.Input != nil || files.Requests != 0 || len(j.calls["files"].Questions) != 0) {
		t.Fatal("unnamed work called file judge")
	}
}

func jevRequest(t *testing.T, j *jevJudge, kind string, input *judgeInputNote) *jevCall {
	call, called := j.calls[kind]
	if !called {
		if input != nil {
			t.Fatal("uncalled selection has transmitted input")
		}
		return nil
	}
	if input == nil || input.State != call.State || input.QuestionHash == "" || input.InputHash == "" {
		t.Fatal("note does not identify actual call")
	}
	if !strings.Contains(call.State, "# Work") || len([]rune(call.State)) > 6000 {
		t.Fatal("invalid call state")
	}
	return &call
}

func (out *jevExport) UsedCapture(t *testing.T, f *fixture, a *attemptState, edits []string) {
	f.provider.set(a.task.ID+"/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		items := []codex.Item{}
		for _, path := range edits {
			items = append(items, toolCall("write_file", map[string]any{"path": path, "content": "package src\nfunc Changed() {}\n"}))
		}
		dispositions := []agent.Disposition{}
		for i := range a.findings {
			dispositions = append(dispositions, agent.Disposition{Finding: i + 1, Action: "fixed", Reason: "Synthetic capture only"})
		}
		items = append(items, toolCall("edit_file", map[string]any{"path": "src/validate.go", "old": "absent", "new": "bad"}),
			toolCall("write_file", map[string]any{"path": "src/a_test.go", "content": "package src\n// synthetic change\n"}),
			toolCall("submit", map[string]any{"summary": "Fixture capture", "tests_run": []string{}, "dispositions": dispositions,
				"adjacent": []agent.Adjacent{{File: "src/a_test.go", Rule: "1", Reason: "Synthetic test setup written by the capture fixture"}}}))
		for i := range items {
			items[i].CallID = fmt.Sprintf("fixture-%d", i)
		}
		return response(items...), nil
	})
	if err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	out.captureRecord(t, f, a, edits)
}

func (out *jevExport) captureRecord(t *testing.T, f *fixture, a *attemptState, edits []string) {
	read, edited := map[string]bool{}, map[string]bool{}
	for _, run := range f.runs(a.task.ID) {
		if run.Stage == "implement" {
			countRelevantTools(relevantEvents(t, f, run), read, edited)
		}
		if run.Stage == "capture" {
			out.Files.CaptureStatus = run.Status
			for _, event := range relevantEvents(t, f, run) {
				var note struct {
					Used *relevantUsed `json:"relevant_files_used"`
				}
				if err := json.Unmarshal([]byte(event.Payload), &note); err == nil && note.Used != nil {
					out.Files.Used = note.Used
				}
			}
		}
	}
	expected := append([]string{}, edits...)
	sort.Strings(expected)
	if out.Files.Used == nil || !reflect.DeepEqual(out.Files.Used.Missed, expected) {
		t.Fatalf("capture missing successful edits: %+v", out.Files)
	}
	var err error
	out.Diff, err = f.git.ChangedFiles(f.ctx, a.base, a.candidate)
	if err != nil {
		t.Fatal(err)
	}
	out.Outside = []string{}
	for _, name := range out.Diff {
		if !relevantCandidate(name) {
			out.Outside = append(out.Outside, name)
		}
	}
	// One call per path in this fixed script; count observed successful tool results.
	out.ToolCounts = map[string]int{"read": len(read), "write": len(edited)}
	if f.provider.count(a.task.ID+"/implementer") != 1 || len(edited) != len(edits)+1 || edited["src/validate.go"] {
		t.Fatalf("script/tool results differ: %v", edited)
	}
}

func exportJevCases(t *testing.T, data []byte, cases []jevExport) {
	if filepath.Base(*jevEvidence) != *jevEvidence || *jevEvidence == "." || *jevEvidence == ".." {
		t.Fatal("evidence must be a directory name")
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(filepath.Dir(cwd))
	dir := filepath.Join(root, ".theora", "evidence", *jevEvidence)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	writeJevEvidence(t, dir, "manifest.json", data)
	payload, err := json.MarshalIndent(map[string]any{"source": *jevSource, "policy": "candidate", "origin": "fake", "revision": "unknown", "cases": cases}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeJevEvidence(t, dir, "candidate.json", payload)
	if *jevPython != "" {
		checkJevPython(t, root, dir)
	}
	t.Logf("fixture and actual boundary export: %s; JEV quality 미검증", dir)
}

func writeJevEvidence(t *testing.T, dir, name string, data []byte) {
	if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func checkJevPython(t *testing.T, root, dir string) {
	docs := filepath.Join(root, "docs", "evaluation")
	commands := [][]string{{"-B", "-m", "unittest", "-v", "test_jev_selection"},
		{"-B", "jev_selection.py", "--manifest", filepath.Join(dir, "manifest.json"), "--export", filepath.Join(dir, "candidate.json")}}
	for i, args := range commands {
		cmd := exec.Command(*jevPython, args...)
		cmd.Dir = docs
		output, err := cmd.CombinedOutput()
		writeJevEvidence(t, dir, fmt.Sprintf("offline-%d.txt", i), output)
		if err != nil {
			t.Fatalf("offline Python %v: %v\n%s", args, err, output)
		}
		t.Logf("offline Python %v:\n%s", args, output)
	}
}
