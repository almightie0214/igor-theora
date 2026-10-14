package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type testJudge struct {
	calls     int
	state     string
	questions []codex.JudgeQuestion
	run       func(context.Context, []codex.JudgeQuestion) (map[string]float64, error)
}

func (j *testJudge) Nouls(ctx context.Context, state string, qs []codex.JudgeQuestion) (map[string]float64, codex.JudgeUsage, error) {
	j.calls++
	j.state = state
	j.questions = qs
	answers := map[string]float64{}
	for _, q := range qs {
		answers[q.ID] = .6
	}
	var err error
	if j.run != nil {
		answers, err = j.run(ctx, qs)
	}
	return answers, codex.JudgeUsage{Requests: (len(qs) + 39) / 40, InputTokens: 99}, err
}

func relevantFixture(t *testing.T) (*fixture, *testJudge) {
	f := newFixture(t, oneTask(), nil)
	f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=0 -->\n")
	for i := 0; i < 12; i++ {
		f.write(fmt.Sprintf("src/f%02d.go", i), "package src\nfunc value() string { return \"SECRET\" }\n")
	}
	for _, name := range []string{"src/a_test.go", "src/a.test.ts", "src/a.spec.js", "test/a.py", "tests/a.rs", "__tests__/a.java", "testdata/a.go", "vendor/a.kt", "node_modules/a.js", ".theora/a.go", "notes.md"} {
		f.write(name, "package forbidden\n")
	}
	long := "func " + strings.Repeat("長", 150) + "() {}"
	f.write("src/f00.go", "package src\n"+long+"\n"+strings.Repeat("type T struct { Secret string }\n", 20))
	f.commit(nil)
	f.moveMain("HEAD")
	f.base = f.head()
	// The real fixture force-tracked this ignored path; keep it in the
	// classifier input so its exclusion is still exercised on the fake.
	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	g.state.commits[f.base].files[".theora/a.go"] = []byte("package forbidden\n")
	g.state.mu.Unlock()
	j := &testJudge{}
	f.deps.Judge = j
	f.e = New(f.deps)
	return f, j
}

func prepareRelevant(t *testing.T, f *fixture, specs ...string) *attemptState {
	task := f.task("t1")
	task.Attempt = 1
	a := f.e.newAttempt(task, nil)
	if len(specs) > 0 {
		a.task.Spec = specs[0]
	}
	if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	return a
}

func prepareRankedRelevant(t *testing.T, f *fixture) *attemptState {
	var paths []string
	for i := 0; i < 21; i++ {
		name := fmt.Sprintf("src/f%02d.go", i)
		paths = append(paths, name)
		if i >= 12 {
			f.write(name, "package src\nfunc Check() {}\n")
		}
	}
	f.commit(nil)
	f.moveMain("HEAD")
	return prepareRelevant(t, f, strings.Join(paths, " "))
}

func relevantEvents(t *testing.T, f *fixture, run store.Run) []store.Event {
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func TestRelevantFilesPacketSection(t *testing.T) {
	t.Parallel()
	for _, named := range []bool{true, false} {
		t.Run(fmt.Sprint(named), func(t *testing.T) {
			f, j := relevantFixture(t)
			task := f.task("t1")
			task.Attempt = 1
			a := f.e.newAttempt(task, nil)
			j.run = func(_ context.Context, qs []codex.JudgeQuestion) (map[string]float64, error) {
				answers := map[string]float64{}
				for _, q := range qs {
					answers[q.ID] = .2
				}
				answers["src/f09.go"] = .6
				return answers, nil
			}
			a.task.Spec = "Change src/ behavior " + strings.Repeat("字", 7000)
			want := &relevantNote{Candidates: 12}
			if named {
				a.task.Spec = "Change src/f11.go and f10.go and " + a.task.Spec
				want = &relevantNote{Paths: []string{"src/f11.go", "src/f10.go"}, Scores: []float64{2, 1}, Candidates: 12, Named: 2}
			}
			if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
				t.Fatal(err)
			}
			if named && j.calls != 0 {
				t.Fatal("named files called judge")
			}
			if !named && (j.calls != 0 || len(j.questions) != 0 || j.state != "") {
				t.Fatalf("questions=%d state runes=%d", len(j.questions), len([]rune(j.state)))
			}
			for _, q := range j.questions {
				if !relevantCandidate(q.ID) || strings.Contains(q.Instructions, "SECRET") || strings.Contains(q.Instructions, "Secret string") {
					t.Fatalf("unsafe question: %+v", q)
				}
			}
			checkRelevantRanking(t, f, j, a, want)
		})
	}
}

func checkRelevantRanking(t *testing.T, f *fixture, j *testJudge, a *attemptState, wantNote *relevantNote) {
	note := relevantFromEvents(relevantEvents(t, f, f.runs("t1")[0]))
	wantNote.BaseCommit = a.base
	// Expanded audit fields have independent full assertions in TestRelevantSelectionNote.
	wantNote.Input, wantNote.Selection = note.Input, note.Selection
	wantNote.Probabilities, wantNote.Bonuses = note.Probabilities, note.Bonuses
	wantNote.Direct, wantNote.Truncated = note.Direct, note.Truncated
	if !reflect.DeepEqual(note, wantNote) {
		t.Fatalf("note=%+v want=%+v", note, wantNote)
	}
	if !reflect.DeepEqual(sectionPaths(a.packet.RelevantFiles), wantNote.Paths) || strings.Contains(a.packet.RelevantFiles, "SECRET") {
		t.Fatalf("selected section: %s", a.packet.RelevantFiles)
	}
	a.packet.Previous = &agent.PreviousAttempt{Failure: "review_rejected"}
	packet := f.e.agentSpec(f.ctx, a, "implementer").Packet
	checkRelevantPacketOrder(t, packet, len(wantNote.Paths) > 0)
	heads := declarationHeads("src/f00.go", []byte("package src\nfunc "+strings.Repeat("長", 150)+"() {}\n"+strings.Repeat("type T struct {}\n", 20)))
	if len(heads) != 12 || len([]rune(heads[1])) != 120 {
		t.Fatalf("summary limits: %v", heads)
	}
	// Changes in the worktree are not part of the selected summaries.
	f.write("src/f01.go", "package wrong\n")
	restarted := &attemptState{task: a.task, round: 1, base: a.base, packetBase: a.base}
	if err := f.e.taskPacket(f.ctx, restarted); err != nil {
		t.Fatal(err)
	}
	if restarted.packet.RelevantFiles != a.packet.RelevantFiles || j.calls != wantNote.Requests {
		t.Fatal("selection not retained across a fresh packet")
	}
}

func checkRelevantPacketOrder(t *testing.T, packet string, selected bool) {
	repo, rel, prev := strings.Index(packet, "# Repository"), strings.Index(packet, "# Relevant files"), strings.Index(packet, "# Previous attempt")
	if repo < 0 || prev < repo || selected && (rel < repo || prev < rel) || !selected && rel != -1 {
		t.Fatalf("packet ordering: %s", packet)
	}
}

func TestRelevantPickNamed(t *testing.T) {
	t.Parallel()
	candidates := []string{"src/c.go", "src/b.go", "src/a.go", "other/d.go"}
	for i := 0; i < 601; i++ {
		candidates = append(candidates, fmt.Sprintf("other/unused%03d.rs", i))
	}
	pick := relevantPick(candidates, "src/c.go a.go b.go")
	if !reflect.DeepEqual(pick, relevantPlan{pool: []string{"src/c.go", "src/a.go", "src/b.go"}, named: 3, limit: 20}) {
		t.Fatalf("three named: %+v", pick)
	}
	if candidates[0] != "src/c.go" || candidates[1] != "src/b.go" {
		t.Fatal("selection changed its input")
	}
	for _, count := range []int{0, 20, 21, 600, 601} {
		paths := []string{}
		for i := 0; i < count; i++ {
			paths = append(paths, fmt.Sprintf("src/f%03d.go", i))
		}
		all := append(append([]string{}, paths...), "other/unnamed.go")
		pick = relevantPick(all, strings.Join(paths, " "))
		if count > 0 {
			want := relevantPlan{pool: paths, named: count, limit: 20, judge: count > 20}
			if count > 20 {
				want.limit = 5
			}
			if !reflect.DeepEqual(pick, want) {
				t.Fatalf("%d named: %+v", count, pick)
			}
		}
		pick = relevantPick(paths, "no file names")
		want := relevantPlan{limit: 20}
		if !reflect.DeepEqual(pick, want) {
			t.Fatalf("%d unnamed: %+v", count, pick)
		}
	}
}

func TestRelevantFilesNamedWithoutJudge(t *testing.T) {
	t.Parallel()
	for _, absent := range []bool{false, true} {
		t.Run(fmt.Sprint(absent), func(t *testing.T) {
			f, j := relevantFixture(t)
			f.deps.Judge = &keyedJudge{before: func() { j.calls++ }}
			if absent {
				f.deps.Judge = nil
			}
			f.e = New(f.deps)
			task := f.task("t1")
			task.Attempt = 1
			a := f.e.newAttempt(task, nil)
			a.task.Spec = "Change src/f11.go and f10.go"
			if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
				t.Fatal(err)
			}
			want := &relevantNote{Paths: []string{"src/f11.go", "src/f10.go"}, Scores: []float64{2, 1}, Candidates: 12, Named: 2}
			checkRelevantRanking(t, f, j, a, want)
			rows, err := f.db.JudgeUsageBy(f.ctx, "")
			if err != nil || len(rows) != 0 || j.calls != 0 || strings.Contains(f.log.String(), `"level":"WARN"`) {
				t.Fatalf("off judge: calls=%d rows=%v err=%v logs=%s", j.calls, rows, err, f.log.String())
			}
		})
	}
}

func TestRelevantFilesNamedFallback(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"error", "timeout", "off", "too_many", "ranked"} {
		t.Run(mode, func(t *testing.T) {
			f, j := relevantFixture(t)
			count := 21
			if mode == "too_many" {
				count = 601
			}
			paths := []string{}
			for i := 0; i < count; i++ {
				name := fmt.Sprintf("named/f%03d.go", i)
				f.write(name, "package named\nfunc value() {}\n")
				paths = append(paths, name)
			}
			f.commit(nil)
			f.moveMain("HEAD")
			j.run = func(ctx context.Context, qs []codex.JudgeQuestion) (map[string]float64, error) {
				if mode == "timeout" {
					f.clock.advance(61 * time.Second)
					<-ctx.Done()
				}
				if mode == "ranked" {
					answers := map[string]float64{}
					for _, q := range qs {
						answers[q.ID] = 0
					}
					answers[paths[20]] = 1
					return answers, nil
				}
				return nil, errors.New("test judge failed")
			}
			if mode == "off" {
				f.deps.Judge = nil
				f.e = New(f.deps)
			}
			task := f.task("t1")
			task.Attempt = 1
			a := f.e.newAttempt(task, nil)
			// Reverse the first mention: ties must still use path order.
			a.task.Spec = paths[20] + " " + strings.Join(paths[:20], " ")
			if count > 21 {
				a.task.Spec = strings.Join(paths, " ")
			}
			if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
				t.Fatal(err)
			}
			checkNamedFallback(t, f, j, a, paths, mode)
		})
	}
}

func checkNamedFallback(t *testing.T, f *fixture, j *testJudge, a *attemptState, paths []string, mode string) {
	note := relevantFromEvents(relevantEvents(t, f, f.runs("t1")[0]))
	want := append([]string{}, paths[:5]...)
	wantCalls, wantWarns := 1, 1
	if mode == "off" || mode == "too_many" {
		wantCalls, wantWarns = 0, 0
	} else if mode == "ranked" {
		want = append([]string{paths[20]}, paths[:4]...)
		wantWarns = 0
	}
	if note == nil || note.Named != len(paths) || !reflect.DeepEqual(note.Paths, want) || j.calls != wantCalls || (note.Error != "") != (wantWarns == 1) {
		t.Fatalf("%s: note=%+v calls=%d", mode, note, j.calls)
	}
	if wantCalls == 1 {
		got := []string{}
		for _, q := range j.questions {
			got = append(got, q.ID)
		}
		if !reflect.DeepEqual(got, paths) {
			t.Fatalf("judge pool=%v want=%v", got, paths)
		}
	}
	checkNamedSection(t, f, a, note, want, paths, mode, wantWarns)
}

func sectionPaths(section string) []string {
	var paths []string
	for _, line := range strings.Split(section, "\n") {
		if strings.HasPrefix(line, "- ") {
			paths = append(paths, strings.TrimPrefix(line, "- "))
		}
	}
	return paths
}

func checkNamedSection(t *testing.T, f *fixture, a *attemptState, note *relevantNote, want, paths []string, mode string, wantWarns int) {
	if !reflect.DeepEqual(sectionPaths(a.packet.RelevantFiles), want) {
		t.Fatalf("section paths=%v want=%v", sectionPaths(a.packet.RelevantFiles), want)
	}
	for i, name := range want {
		score := 2.0
		if mode == "ranked" && i == 0 {
			score = 3
		}
		if !strings.Contains(a.packet.RelevantFiles, "- "+name+"\n  package named") || note.Scores[i] != score {
			t.Fatalf("section or score missing %s: %+v %s", name, note, a.packet.RelevantFiles)
		}
	}
	if strings.Contains(a.packet.RelevantFiles, "- "+paths[20]+"\n") != (mode == "ranked") || strings.Count(f.log.String(), `"level":"WARN"`) != wantWarns {
		t.Fatalf("%s: section=%s logs=%s", mode, a.packet.RelevantFiles, f.log.String())
	}
}

func TestDeclarationHeadsDropBodies(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, line, want string }{
		{"a.go", `func value() string { return "x" }`, "func value() string"},
		{"a.go", `type T = "secret" // comment`, "type T"},
		{"a.js", `export const key = "x";`, "export const key"},
		{"a.py", `def f(a):  return 1`, "def f"},
		{"a.js", `export default createClient(x);`, ""},
		{"a.rb", `def token; Secret.value; end`, "def token"},
		{"a.ts", `export function f(a: T): R {`, "export function f"},
		{"a.ts", `export async function f(a: T) {`, "export async function f"},
		{"a.js", `class Name extends Secret {`, "class Name"},
		{"a.rs", `pub fn name(x: T) -> R {`, "pub fn name"},
		{"a.py", `def "secret"`, ""},
		{"a.go", `// func comment() {}`, ""},
		{"a.ts", `"export function secret()"`, ""},
	}
	for _, tc := range cases {
		got := declarationHeads(tc.name, []byte(tc.line))
		want := []string{}
		if tc.want != "" {
			want = append(want, tc.want)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s %q -> %q want %q", tc.name, tc.line, got, want)
		}
	}
}

func TestRelevantFilesSkipsOnJudgeError(t *testing.T) {
	t.Parallel()
	for _, timeout := range []bool{false, true} {
		t.Run(fmt.Sprint(timeout), func(t *testing.T) {
			t.Parallel()

			f, j := relevantFixture(t)
			j.run = func(ctx context.Context, _ []codex.JudgeQuestion) (map[string]float64, error) {
				if timeout {
					f.clock.advance(61 * time.Second)
					<-ctx.Done()
				}
				return nil, errors.New("test judge failed")
			}
			a := prepareRankedRelevant(t, f)
			note := relevantFromEvents(relevantEvents(t, f, f.runs("t1")[0]))
			if len(sectionPaths(a.packet.RelevantFiles)) != 5 || note == nil || note.Error == "" || !strings.Contains(f.log.String(), `"level":"WARN"`) {
				t.Fatalf("fail-open: note=%+v logs=%s", note, f.log.String())
			}
			f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
				return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "done"}), toolCall("submit", map[string]any{"summary": "Done", "tests_run": []string{}})), nil
			})
			if err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }); err != nil {
				t.Fatalf("attempt did not continue: %v", err)
			}
		})
	}
}

func TestRelevantFilesOnlyForNewConversation(t *testing.T) {
	t.Parallel()
	t.Run("inherited limit", func(t *testing.T) {
		t.Parallel()
		checkRelevantInheritance(t, true)
	})
	t.Run("inherited gate failure", func(t *testing.T) {
		t.Parallel()
		checkRelevantInheritance(t, false)
	})
	t.Run("new conversation", func(t *testing.T) {
		t.Parallel()
		f, j := relevantFixture(t)
		a := prepareRankedRelevant(t, f)
		if j.calls != 1 || a.packet.RelevantFiles == "" {
			t.Fatal("new conversation omitted selection")
		}
		a.round = 2
		if strings.Contains(f.e.agentSpec(f.ctx, a, "implementer").Packet, "# Relevant files") {
			t.Fatal("fix packet included selection")
		}
		a.round = 1
		a.conversation = &agent.Conversation{}
		if err := f.e.selectRelevant(f.ctx, a); err != nil || j.calls != 1 || a.packet.RelevantFiles != "" {
			t.Fatalf("continued conversation classified: %v", err)
		}
		a.conversation = nil
		// Rejection starts a new attempt; a repeated prepare in this attempt uses its snapshot.
		a.task.Attempt++
		a.packet.Previous = &agent.PreviousAttempt{InheritedWorktree: "yes", Failure: "review_rejected"}
		if err := f.e.openStage(f.ctx, a, "prepare"); err != nil {
			t.Fatal(err)
		}
		if err := f.e.selectRelevant(f.ctx, a); err != nil || j.calls != 2 || a.packet.RelevantFiles == "" {
			t.Fatalf("inherited new conversation: %v", err)
		}
		if strings.Contains(f.e.agentSpec(f.ctx, a, "reviewer").Packet, "# Relevant files") {
			t.Fatal("reviewer received selection")
		}

	})
}

func checkRelevantInheritance(t *testing.T, continued bool) {
	f, j := relevantFixture(t)
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return writeSubmit("t1.txt", "candidate"), nil
	})
	a := prepareRankedRelevant(t, f)
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	cause := &agent.RunError{Failure: string(graph.BudgetExhausted), Budget: "limit"}
	if !continued {
		if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
			t.Fatal(err)
		}
		if err := f.e.openStage(f.ctx, a, "gate"); err != nil {
			t.Fatal(err)
		}
		cause = &agent.RunError{Failure: string(graph.GateFailed)}
	}
	if err := f.e.closeStage(f.ctx, a, cause, ""); err != nil {
		t.Fatal(err)
	}
	task := a.task
	task.Attempt = 2
	next := f.e.newAttempt(task, nil)
	if err := f.e.stage(f.ctx, next, "prepare", func() error { return f.e.prepare(f.ctx, next) }); err != nil {
		t.Fatal(err)
	}
	if (next.conversation != nil) != continued {
		t.Fatalf("inherited conversation = %v", next.conversation != nil)
	}
	wantCalls := 2
	if continued {
		wantCalls = 1
	}
	if j.calls != wantCalls {
		t.Fatalf("classifier calls %d, want %d", j.calls, wantCalls)
	}
	if (next.packet.RelevantFiles == "") != continued {
		t.Fatalf("inherited packet section = %q", next.packet.RelevantFiles)
	}
}

func TestRelevantFilesSkipCandidateCounts(t *testing.T) {
	t.Parallel()
	for _, count := range []int{0, 601} {
		f := newFixture(t, oneTask(), nil)
		for i := 0; i < count; i++ {
			f.write(fmt.Sprintf("src/f%d.go", i), "package src")
		}
		if count > 0 {
			f.commit(nil)
			f.moveMain("HEAD")
		}
		j := &testJudge{}
		f.deps.Judge = j
		f.e = New(f.deps)
		a := prepareRelevant(t, f)
		note := relevantFromEvents(relevantEvents(t, f, f.runs("t1")[0]))
		want := "no_targets"
		if note == nil || note.Selection != want || note.Candidates != count || j.calls != 0 || a.packet.RelevantFiles != "" {
			t.Fatalf("count %d: %+v", count, note)
		}
	}
}

func TestRelevantFilesUsageNote(t *testing.T) {
	t.Parallel()
	f, _ := relevantFixture(t)
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return response(
			toolCall("read_file", map[string]any{"path": "src/f00.go"}),
			toolCall("read_file", map[string]any{"path": "src/missing.go"}),
			toolCall("read_file", map[string]any{"path": "src/f03.go", "offset": -1}),
			toolCall("edit_file", map[string]any{"path": "src/f01.go", "old": "SECRET", "new": "changed"}),
			toolCall("edit_file", map[string]any{"path": "src/f02.go", "old": "absent", "new": "bad"}),
			toolCall("write_file", map[string]any{"path": "src/f11.go", "content": "package changed"}),
			toolCall("write_file", map[string]any{"path": "src/a_test.go", "content": "package test"}),
			toolCall("submit", map[string]any{"summary": "Use classifier files", "tests_run": []string{}})), nil
	})
	var paths []string
	for i := 0; i < 10; i++ {
		paths = append(paths, fmt.Sprintf("src/f%02d.go", i))
	}
	a := prepareRelevant(t, f, strings.Join(paths, " "))
	if err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	// A second round-1 run contributes its successful tools too.
	if err := f.e.stage(f.ctx, a, "implement", func() error {
		call := codex.Item{Kind: "function_call", CallID: "second", Name: "write_file", Arguments: `{"path":"src/f04.go","content":"x"}`}
		out := codex.Item{Kind: "function_call_output", CallID: "second", Output: "ok"}
		for _, event := range []struct {
			kind string
			item codex.Item
		}{{agent.ToolCall, call}, {agent.ToolResult, out}} {
			data, _ := json.Marshal(event.item)
			if err := f.db.AppendEvent(f.ctx, a.runID, event.kind, string(data), f.clock.Now()); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	var got *relevantUsed
	for _, run := range f.runs("t1") {
		if run.Stage != "capture" {
			continue
		}
		for _, event := range relevantEvents(t, f, run) {
			var value struct {
				Used *relevantUsed `json:"relevant_files_used"`
			}
			if json.Unmarshal([]byte(event.Payload), &value) == nil && value.Used != nil {
				got = value.Used
			}
		}
	}
	want := &relevantUsed{Read: []string{"src/f00.go"}, Edited: []string{"src/f01.go", "src/f04.go"}, Unused: []string{"src/f02.go", "src/f03.go", "src/f05.go", "src/f06.go", "src/f07.go", "src/f08.go", "src/f09.go"}, Missed: []string{"src/f11.go"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("usage=%+v want=%+v", got, want)
	}
}
