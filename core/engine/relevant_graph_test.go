package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestRelevantGraphDiscovery(t *testing.T) {
	for _, seed := range []string{"touches", "mention"} {
		t.Run(seed, fixtureBubble(func(t *testing.T) {
			f := newFixture(t, []graph.Task{{ID: "T-1", Touches: []string{"entry.go"}}}, nil)
			f.commit(map[string]string{
				"go.mod":        "module example.com/retrieval\n\ngo 1.26\n",
				"entry.go":      "package sample\nfunc Entry() { Dependency() }\n",
				"dep.go":        "package sample\nfunc Dependency() {}\n",
				"entry_test.go": "package sample\nfunc TestEntry() { Entry() }\n",
			})
			f.moveMain("HEAD")
			f.write("untracked.go", "package sample\nfunc Untracked() { Entry() }\n")
			a := f.e.newAttempt(f.task("T-1"), nil)
			a.task.Attempt = 1
			a.base, a.worktree = f.head(), f.dir
			a.task.Spec = "Improve the entry behavior"
			if seed == "mention" {
				a.task.Touches = nil
				a.task.Spec = "Improve entry.go"
			}
			note := selectGraphRelevant(t, f, a)
			if !slices.Equal(note.GraphExpanded, []string{"dep.go"}) || !slices.Equal(note.Paths, []string{"entry.go", "dep.go"}) || note.Bonuses["dep.go"] != .5 {
				t.Fatalf("graph selection trace: %+v", note)
			}
			if !strings.Contains(a.packet.RelevantFiles, "- dep.go\n  package sample\n  func Dependency()") {
				t.Fatalf("missing unmentioned dependency declarations: %s", a.packet.RelevantFiles)
			}
			section := a.packet.RelevantFiles
			a.worktree = ""
			if err := f.e.selectRelevant(f.ctx, a); err != nil || a.packet.RelevantFiles != section {
				t.Fatalf("persisted graph selection changed: %s, error=%v", a.packet.RelevantFiles, err)
			}
		}))
	}
}

func selectGraphRelevant(t *testing.T, f *fixture, a *attemptState) *relevantNote {
	t.Helper()
	if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.selectRelevant(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	runs := f.runs("T-1")
	note := relevantFromEvents(relevantEvents(t, f, runs[len(runs)-1]))
	if note == nil {
		t.Fatal("missing relevant selection trace")
	}
	return note
}

func TestRelevantGraphRankingAndUsage(t *testing.T) {
	for _, method := range []string{"decision", "embedding"} {
		t.Run(method, fixtureBubble(func(t *testing.T) {
			f := newFixture(t, []graph.Task{{ID: "T-1", Touches: []string{"entry.go"}}}, nil)
			var calls strings.Builder
			for i := range 22 {
				fmt.Fprintf(&calls, "Dep%d(); ", i)
				f.write(fmt.Sprintf("dep%02d.go", i), fmt.Sprintf("package sample\nfunc Dep%d() {}\n", i))
			}
			f.commit(map[string]string{
				"go.mod":   "module example.com/retrieval\n\ngo 1.26\n",
				"entry.go": "package sample\nfunc Entry() { " + calls.String() + " }\n",
			})
			f.moveMain("HEAD")
			var received []string
			j := &testJudge{run: func(_ context.Context, qs []codex.JudgeQuestion) (map[string]float64, error) {
				scores := map[string]float64{}
				for _, q := range qs {
					received = append(received, q.ID)
					scores[q.ID] = 0
				}
				scores["dep19.go"] = 1
				return scores, nil
			}}
			vectors := graphRankVectors(&received)
			f.e.deps.Judge = j
			f.e.deps.Embedder = &testRetrievalEmbedder{settings: config.Retrieval{Method: method}, target: vectors}
			a := f.e.newAttempt(f.task("T-1"), nil)
			a.task.Attempt, a.task.Spec = 1, "Improve entry behavior"
			a.base, a.worktree = f.head(), f.dir
			note := selectGraphRelevant(t, f, a)
			wantPool := []string{"entry.go"}
			for i := range 20 {
				wantPool = append(wantPool, fmt.Sprintf("dep%02d.go", i))
			}
			if !slices.Equal(received, wantPool) || !slices.Equal(note.GraphExpanded, wantPool[1:]) || note.Named != 21 || note.Selection != "ranked" || note.Method != method {
				t.Fatalf("reranker pool=%v trace=%+v", received, note)
			}
			want := []string{"dep19.go", "dep00.go", "dep01.go", "dep02.go", "dep03.go"}
			if !slices.Equal(note.Paths, want) || !slices.Equal(sectionPaths(a.packet.RelevantFiles), want) {
				t.Fatalf("ranked selection=%v section=%s", note.Paths, a.packet.RelevantFiles)
			}
			if method == "embedding" && (note.Bonuses != nil || note.Scores[0] != 1 || j.calls != 0 || vectors.calls != 2) {
				t.Fatalf("embedding must use pure semantic scores: %+v judge=%d embed=%d", note, j.calls, vectors.calls)
			}
			checkGraphRelevantUsage(t, f, a)
		}))
	}
}

func graphRankVectors(received *[]string) *testRankVectors {
	return &testRankVectors{ready: true, run: func(_ context.Context, texts []string, query bool) ([][]float32, []codex.RequestUsage, error) {
		if query {
			return [][]float32{{1, 0}}, nil, nil
		}
		vectors := make([][]float32, len(texts))
		for i, text := range texts {
			file, _, _ := strings.Cut(text, "\n")
			*received = append(*received, file)
			vectors[i] = []float32{0, 1}
			if file == "dep19.go" {
				vectors[i] = []float32{1, 0}
			}
		}
		return vectors, nil, nil
	}}
}

func checkGraphRelevantUsage(t *testing.T, f *fixture, a *attemptState) {
	t.Helper()
	if err := f.e.stage(f.ctx, a, "implement", func() error {
		return f.e.writeNote(f.ctx, a.runID, map[string]any{
			"read_files": []string{"dep19.go"}, "submit_files": []string{"dep00.go", "dep18.go"},
		})
	}); err != nil {
		t.Fatal(err)
	}
	used, err := f.e.collectRelevantUsed(f.ctx, a)
	want := &relevantUsed{Read: []string{"dep19.go"}, Edited: []string{"dep00.go"},
		Unused: []string{"dep01.go", "dep02.go", "dep03.go"}, Missed: []string{"dep18.go"}}
	if err != nil || !reflect.DeepEqual(used, want) {
		t.Fatalf("graph usage=%+v want=%+v error=%v", used, want, err)
	}
}

func TestRelevantGraphFallbackAndSources(t *testing.T) {
	for _, mode := range []string{"empty", "missing", "file", "bad_gate", "build_error", "unsupported", "sources", "no_seeds"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			f.commit(map[string]string{
				"go.mod":   "module example.com/retrieval\n\ngo 1.26\n",
				"entry.go": "package sample\nfunc Entry() { Dependency() }\n",
				"dep.go":   "package sample\nfunc Dependency() {}\n",
			})
			f.moveMain("HEAD")
			a := f.e.newAttempt(f.task("T-1"), nil)
			a.task.Attempt, a.task.Spec = 1, "Improve entry.go"
			a.base, a.worktree = f.head(), f.dir
			switch mode {
			case "empty":
				a.worktree = ""
			case "missing":
				a.worktree = filepath.Join(t.TempDir(), "missing")
			case "file":
				a.worktree = filepath.Join(f.dir, "entry.go")
			case "bad_gate":
				f.write("theora.gate.json", "{")
			case "build_error":
				if err := os.WriteFile(f.e.gateCacheDir("codegraph"), []byte("not a cache directory"), 0600); err != nil {
					t.Fatal(err)
				}
			case "unsupported":
				a.worktree = t.TempDir()
			case "sources":
				f.write("theora.gate.json", `{"commands":[["go","version"]],"sources":{"roots":["."],"exclude":["dep.go"]}}`)
			case "no_seeds":
				a.task.Spec = "Improve behavior"
			}
			note := selectGraphRelevant(t, f, a)
			want := []string{"entry.go"}
			if mode == "no_seeds" {
				want = nil
			}
			if len(note.GraphExpanded) != 0 || note.Error != "" || !slices.Equal(note.Paths, want) || !slices.Equal(sectionPaths(a.packet.RelevantFiles), want) {
				t.Fatalf("lexical fallback changed: %+v section=%s", note, a.packet.RelevantFiles)
			}
		}))
	}
}
