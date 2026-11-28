package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"math"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"time"
)

type testJudge struct {
	model     string
	calls     int
	state     string
	questions []codex.JudgeQuestion
	run       func(context.Context, []codex.JudgeQuestion) (map[string]float64, error)
}

func (j *testJudge) Nouls(ctx context.Context, state string, qs []codex.JudgeQuestion) (map[string]float64, []codex.RequestUsage, error) {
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
	return answers, []codex.RequestUsage{{Model: j.model, Usage: codex.Usage{Input: 99, Known: codex.UsageKnown{Input: true}}, Failed: err != nil}}, err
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

	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	g.state.commits[f.base].files[".theora/a.go"] = []byte("package forbidden\n")
	g.state.mu.Unlock()
	j := &testJudge{}
	f.deps.Judge = j
	f.e = New(f.deps)
	return f, j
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

func caseRelevantFilesNamedFallback(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"error", "timeout", "off", "too_many", "ranked"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) {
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
			task := f.task("T-1")
			task.Attempt = 1
			a := f.e.newAttempt(task, nil)

			a.task.Spec = paths[20] + " " + strings.Join(paths[:20], " ")
			if count > 21 {
				a.task.Spec = strings.Join(paths, " ")
			}
			if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
				t.Fatal(err)
			}
			checkNamedFallback(t, f, j, a, paths, mode)
		}))
	}
}

func checkNamedFallback(t *testing.T, f *fixture, j *testJudge, a *attemptState, paths []string, mode string) {
	note := relevantFromEvents(relevantEvents(t, f, f.runs("T-1")[0]))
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

func caseRelevantFilesUsageNote(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"submitted", "no_submit"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) {

			checkRelevantUsage(t, mode)
		}))
	}
	t.Run("last_submit_round_one", checkRelevantSubmitNotes)
	t.Run("null_submit", func(t *testing.T) {
		t.Parallel()
		events := []store.Event{
			{Kind: "note", Payload: `{"submit_files":["src/f01.go"]}`},
			{Kind: "note", Payload: `{"submit_files":null}`},
		}
		read, edited := map[string]bool{}, map[string]bool{}
		countRelevantTools(events, read, edited)
		if len(edited) != 0 {
			t.Fatalf("null submit must clear edited: %v", edited)
		}
	})
}

func checkRelevantUsage(t *testing.T, mode string) {
	f, _ := relevantFixture(t)
	f.write("src/f07.go", "package src\n"+strings.Repeat("// "+strings.Repeat("x", 28)+"\n", 2200))
	f.commit(nil)
	f.moveMain("HEAD")
	var a *attemptState
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			return codex.Response{}, errors.New("ended without submit")
		}
		// A command can change a file without a file-tool result event.
		if err := os.WriteFile(filepath.Join(a.worktree, "src/f04.go"), []byte("package changed"), 0600); err != nil {
			t.Fatal(err)
		}
		items := []codex.Item{
			toolCall("read_file", map[string]any{"path": "src/f00.go"}),
			toolCall("read_file", map[string]any{"path": "src/missing.go"}),
			toolCall("read_file", map[string]any{"path": "src/f03.go", "offset": -1}),
			toolCall("read_file", map[string]any{"paths": []string{"src/f05.go", "src/missing.go", "src/f06.go"}}),
			toolCall("read_file", map[string]any{"paths": []string{"src/f07.go", "src/f08.go"}}),
			toolCall("write_file", map[string]any{"path": "{tmp}/src/f09.go", "content": "package src"}),
			toolCall("read_file", map[string]any{"path": "{tmp}/src/f09.go"}),
			toolCall("edit_file", map[string]any{"edits": []map[string]any{
				{"path": "src/f01.go", "old": "SECRET", "new": "changed"},
				{"path": "src/f02.go", "old": "absent", "new": "bad"},
				{"path": "src/f03.go", "old": "SECRET", "new": "not applied"},
			}}),
			toolCall("write_file", map[string]any{"path": "src/f11.go", "content": "package changed"}),
			toolCall("write_file", map[string]any{"path": "src/a_test.go", "content": "package test"}),
		}
		if mode == "submitted" {
			items = append(items, toolCall("submit", map[string]any{"summary": "Use classifier files", "tests_run": []string{}}))
		}
		return response(items...), nil
	})
	var paths []string
	for i := 0; i < 10; i++ {
		paths = append(paths, fmt.Sprintf("src/f%02d.go", i))
	}
	a = prepareRelevant(t, f, strings.Join(paths, " "))
	err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) })
	checkRelevantReadNotes(t, f)
	if mode == "no_submit" {
		if err == nil {
			t.Fatal("attempt unexpectedly submitted")
		}
		got, err := f.e.collectRelevantUsed(f.ctx, a)
		want := &relevantUsed{Read: []string{"src/f00.go", "src/f05.go", "src/f06.go", "src/f07.go"}, Edited: []string{}, Unused: []string{"src/f01.go", "src/f02.go", "src/f03.go", "src/f04.go", "src/f08.go", "src/f09.go"}, Missed: []string{}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("usage without submit=%+v want=%+v err=%v", got, want, err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	var got *relevantUsed
	for _, run := range f.runs("T-1") {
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
	want := &relevantUsed{Read: []string{"src/f00.go", "src/f05.go", "src/f06.go", "src/f07.go"}, Edited: []string{"src/f01.go", "src/f04.go"}, Unused: []string{"src/f02.go", "src/f03.go", "src/f08.go", "src/f09.go"}, Missed: []string{"src/f11.go"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("usage=%+v want=%+v", got, want)
	}
}

func checkRelevantReadNotes(t *testing.T, f *fixture) {
	var got [][]string
	for _, run := range f.runs("T-1") {
		if run.Stage != "implement" || run.Round != 1 {
			continue
		}
		events := relevantEvents(t, f, run)
		for i, event := range events {
			var note map[string]json.RawMessage
			if event.Kind != "note" || json.Unmarshal([]byte(event.Payload), &note) != nil {
				continue
			}
			if raw, ok := note["read_files"]; ok {
				var files []string
				if err := json.Unmarshal(raw, &files); err != nil {
					t.Fatal(err)
				}
				if i == 0 || events[i-1].Kind != "tool_result" {
					t.Fatal("read note must follow its tool result")
				}
				got = append(got, files)
			}
		}
	}
	want := [][]string{{"src/f00.go"}, {"src/f05.go", "src/f06.go"}, {"src/f07.go"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read notes=%v want=%v", got, want)
	}
}

func checkRelevantSubmitNotes(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(fmt.Sprintf("empty=%t", empty), parallelFixtureBubble(func(t *testing.T) {

			f, _ := relevantFixture(t)
			a := prepareRelevant(t, f, "src/f01.go src/f02.go src/f03.go")
			submit := func(files map[string]string) {
				err := f.e.stage(f.ctx, a, "implement", func() error {
					for name, body := range files {
						if err := os.WriteFile(filepath.Join(a.worktree, name), []byte(body), 0600); err != nil {
							return err
						}
					}
					notice, err := f.e.submitNotice(f.ctx, a, agent.Submit{})
					if notice != "" {
						t.Fatalf("empty allowed must not reject submit: %s", notice)
					}
					return err
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			submit(map[string]string{"src/f01.go": "package first"})
			files := map[string]string{"src/f01.go": f.fileAt(a.base, "src/f01.go")}
			want := &relevantUsed{Read: []string{}, Edited: []string{}, Unused: []string{"src/f01.go", "src/f02.go", "src/f03.go"}, Missed: []string{}}
			if !empty {
				files["src/f02.go"] = "package last"
				want.Edited = []string{"src/f02.go"}
				want.Unused = []string{"src/f01.go", "src/f03.go"}
			}
			submit(files)
			a.round = 2
			submit(map[string]string{"src/f03.go": "package later_round"})
			got, err := f.e.collectRelevantUsed(f.ctx, a)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("last round-one submit usage=%+v want=%+v err=%v", got, want, err)
			}
		}))
	}
}

func prepareRelevant(t *testing.T, f *fixture, specs ...string) *attemptState {
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	task := f.task("T-1")
	a := f.e.newAttempt(task, nil)
	if len(specs) > 0 {
		a.task.Spec = specs[0]
	}
	if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	return a
}

func relevantEvents(t *testing.T, f *fixture, run store.Run) []store.Event {
	events, err := f.db.Events(f.ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func caseRelevantRetrieval(t *testing.T) {
	for _, mode := range []string{"decision", "embedding", "error", "explicit"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkRelevantRetrieval(t, mode) }))
	}
}

func relevantRetrievalFixture(t *testing.T) (*fixture, *testJudge, []string, []string) {
	f := newFixture(t, oneTask(), nil)
	f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=0 -->\n")
	j := &testJudge{}
	f.deps.Judge = j
	paths, names := []string{}, []string{}
	for i := range 22 {
		name := fmt.Sprintf("rank/f%02d.go", i)
		paths = append(paths, name)
		names = append(names, path.Base(name))
		f.write(name, fmt.Sprintf("package rank\nfunc Candidate%d() {}\n", i))
	}
	names[20] = paths[20] // A stronger path bonus must not influence embedding ranking.
	f.commit(nil)
	f.moveMain("HEAD")
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Round: 1, Stage: "review", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	result := attemptRunResult{Verdict: "changes_requested", Findings: []agent.Finding{{File: paths[21], Summary: "Fix current behavior"}}}
	if err := f.db.FinishRun(f.ctx, run, "succeeded", "", briefJSON(result), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	j.run = func(_ context.Context, qs []codex.JudgeQuestion) (map[string]float64, error) {
		scores := map[string]float64{}
		for _, q := range qs {
			scores[q.ID] = .1
		}
		scores[paths[21]] = .01
		return scores, nil
	}
	return f, j, paths, names
}

func relevantRetrievalVectors(mode string, paths []string) *testRankVectors {
	vectors := &testRankVectors{ready: true}
	vectors.run = func(_ context.Context, texts []string, query bool) ([][]float32, []codex.RequestUsage, error) {
		if mode == "error" {
			return nil, nil, errors.New("embedding failed")
		}
		if query {
			return [][]float32{{1, 0}}, nil, nil
		}
		out := make([][]float32, len(texts))
		for i, text := range texts {
			var n int
			if _, err := fmt.Sscanf(text, "rank/f%d.go", &n); err != nil {
				return nil, nil, err
			}
			want := fmt.Sprintf("%s\npackage rank\nfunc Candidate%d()", paths[n], n)
			if text != want {
				return nil, nil, fmt.Errorf("wrong file document: %q want %q", text, want)
			}
			out[i] = []float32{float32(n), 10}
			if n == 20 {
				out[i] = []float32{0, 1}
			}
			if n == 21 {
				out[i] = []float32{-1, 0}
			}
		}
		return out, nil, nil
	}
	return vectors
}

func checkRelevantRetrieval(t *testing.T, mode string) {
	f, j, paths, names := relevantRetrievalFixture(t)
	vectors := relevantRetrievalVectors(mode, paths)
	method := "embedding"
	if mode == "decision" {
		method = mode
	}
	f.deps.Embedder = &testRetrievalEmbedder{settings: config.Retrieval{Method: method, Provider: "local", Model: "test"}, target: vectors}
	f.e = New(f.deps)
	if mode == "explicit" {
		names = names[:2]
	}
	a := prepareRelevant(t, f, strings.Join(names, " "))
	note := relevantFromEvents(relevantEvents(t, f, runsAt(f.runs("T-1"), "prepare")[0]))
	want := []string{paths[21], paths[0], paths[1], paths[2], paths[3]}
	switch mode {
	case "decision":
		want = []string{paths[21], paths[20], paths[0], paths[1], paths[2]}
	case "embedding":
		want = []string{paths[21], paths[19], paths[18], paths[17], paths[16]}
	case "explicit":
		want = want[:3]
	}
	if note == nil || !reflect.DeepEqual(note.Paths, want) || !reflect.DeepEqual(sectionPaths(a.packet.RelevantFiles), want) {
		t.Fatalf("%s paths: %+v want %v packet=%s", mode, note, want, a.packet.RelevantFiles)
	}
	checkRelevantRetrievalRoute(t, mode, method, note, j.calls, vectors.calls)
	if mode != "explicit" {
		checkRelevantRetrievalScores(t, mode, note, paths)
	}
}

func checkRelevantRetrievalRoute(t *testing.T, mode, method string, note *relevantNote, judgeCalls, embedCalls int) {
	t.Helper()
	if mode == "explicit" {
		if judgeCalls != 0 || embedCalls != 0 || note.Selection != "explicit" || note.Method != "embedding" {
			t.Fatalf("explicit ranked: %+v", note)
		}
		return
	}
	if note.Method != method || (note.Input != nil) != (method == "decision") || judgeCalls != map[bool]int{true: 1}[method == "decision"] {
		t.Fatalf("method/input/judge: %+v judge=%d", note, judgeCalls)
	}
}

func checkRelevantRetrievalScores(t *testing.T, mode string, note *relevantNote, paths []string) {
	if mode == "error" {
		if note.Selection != "judge_error" || note.Error != "embedding failed" {
			t.Fatal(note)
		}
	} else if mode == "embedding" {
		if len(note.Bonuses) != 0 || note.Scores[0] != -1 || math.Abs(note.Scores[1]-19/math.Sqrt(461)) > 1e-9 || note.Selection != "ranked" {
			t.Fatal(note)
		}
	} else if note.Probabilities[paths[0]] != .1 || note.Scores[0] != 1.01 || note.Scores[1] != 2.1 {
		t.Fatalf("decision probabilities/bonuses changed: %+v", note)
	}
}
