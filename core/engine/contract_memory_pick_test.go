package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

const memoryIndex = "- [Alpha](a.md) — alpha description\n- [Beta](b.md) — beta description\n- [Gamma](c.md) — gamma description\n"

type memoryCase struct {
	name, index, outcome, want                             string
	scores                                                 map[string]float64
	given                                                  []string
	err                                                    error
	off, longBodies, longState, choice, missingFile, reset bool
}

func TestMemoryPick(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	ranked := memoryIndex + "\n\n## Gamma\ngamma description\nC-BODY\n\n## Alpha\nalpha description\nA-BODY"
	longIndex := memoryIndex + strings.Repeat("색", 9000)
	cases := []memoryCase{
		{name: "ranked", outcome: "ranked", want: ranked, given: []string{"c.md", "a.md"}},
		{name: "missing answer", outcome: "judge_error", want: memoryIndex, scores: map[string]float64{"a.md": .7, "b.md": .5}},
		{name: "outside probability", outcome: "judge_error", want: memoryIndex, scores: map[string]float64{"a.md": .7, "b.md": 1.1, "c.md": .9}},
		{name: "nonfinite probability", outcome: "judge_error", want: memoryIndex, scores: map[string]float64{"a.md": math.NaN(), "b.md": .5, "c.md": .9}},
		{name: "judge error", outcome: "judge_error", want: memoryIndex, err: errors.New("judge unavailable")},
		{name: "judge off", index: longIndex, outcome: "judge_off", want: string([]rune(longIndex)[:8000]), off: true},
		{name: "body limit", outcome: "ranked", want: memoryIndex + "\n\n## Gamma\n" + strings.Repeat("丙", 7000) + "\n\n## Alpha\n" + strings.Repeat("甲", 5000), given: []string{"c.md", "a.md"}, longBodies: true},
		{name: "no topics", index: "plain index", outcome: "no_topics", want: "plain index"},
		{name: "outside folder", index: "- [Outside](../outside.md) — private\n- [Alias](..\\outside.md) — private\n", outcome: "no_topics", want: "- [Outside](../outside.md) — private\n- [Alias](..\\outside.md) — private\n"},
		{name: "below threshold", outcome: "below_threshold", want: memoryIndex, scores: map[string]float64{"a.md": .69, "b.md": 0, "c.md": .1}},
		{name: "missing topic file", outcome: "read_error", want: memoryIndex, missingFile: true},
		{name: "bounded state", outcome: "ranked", want: ranked, given: []string{"c.md", "a.md"}, longState: true},
		{name: "question and answer", outcome: "ranked", want: ranked, given: []string{"c.md", "a.md"}, choice: true},
		{name: "reset context", outcome: "ranked", want: ranked, given: []string{"c.md", "a.md"}, reset: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, fixtureBubble(func(t *testing.T) {

			runMemoryCase(t, tc)
		}))
	}
}

func runMemoryCase(t *testing.T, tc memoryCase) {
	f := newDesignFixture(t, nil)
	if tc.index == "" {
		tc.index = memoryIndex
	}
	f.write(".theora/assistant/memory/MEMORY.md", tc.index)
	f.write(".theora/assistant/memory/b.md", "beta description\nB-BODY")
	a, c := "alpha description\nA-BODY", "gamma description\nC-BODY"
	if tc.longBodies {
		a, c = strings.Repeat("甲", 7000), strings.Repeat("丙", 7000)
	}
	f.write(".theora/assistant/memory/a.md", a)
	if !tc.missingFile {
		f.write(".theora/assistant/memory/c.md", c)
	}
	f.write(".theora/assistant/outside.md", "OUTSIDE-SECRET")
	turn := memoryTurn(t, f, tc)
	j := &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
		if tc.scores != nil {
			return tc.scores, tc.err
		}
		return map[string]float64{"a.md": .7, "b.md": .5, "c.md": .9}, tc.err
	}}
	if !tc.off {
		f.e.deps.Judge = j
	}
	requests := make(chan codex.Request, 1)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return response(toolCall("reply", map[string]any{"text": "memory answer"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, requests)
	row := readDesignTurn(t, f, turn)
	if row.Answer != "memory answer" || row.Error != "" {
		t.Fatal(row)
	}
	_, memory, ok := strings.Cut(req.Items[0].Text, "\n# Memory\n")
	memory, _, end := strings.Cut(memory, "\n# Turn\n")
	if !ok || !end || memory != tc.want {
		t.Fatalf("memory = %q; want %q", memory, tc.want)
	}
	checkMemoryRecord(t, f, row.RunID, tc, j)
}

func memoryTurn(t *testing.T, f *fixture, tc memoryCase) store.DesignTurn {
	old := queueDesign(t, f, 0, "OLDER-USER")
	designOK(t, f.db.AnswerDesignTurn(f.ctx, old.ID, 0, "OLDER-ANSWER", store.DesignTurnMeta{}, f.clock.Now()))
	var prior store.DesignTurn
	if tc.choice {
		delivery, err := f.db.AcceptDesignTurn(f.ctx, old.ChatID, store.DesignTurnInput{Text: "PRIVATE-USER", Model: old.Model, AcceptsChoices: true}, f.clock.Now())
		designOK(t, err)
		prior = delivery.DesignTurn
	} else {
		prior = queueDesign(t, f, old.ChatID, "PRIVATE-USER")
	}
	answer := "previous answer"
	if tc.longState {
		answer += strings.Repeat("답", 7000)
	}
	meta := store.DesignTurnMeta{Notice: "PRIVATE-NOTICE"}
	if tc.choice {
		meta.Decision = []byte(`{"questions":[{"title":"topic question","description":"question details","options":[{"id":"a","label":"chosen answer"},{"id":"b","label":"other"}],"recommended":"a"}]}`)
	}
	designOK(t, f.db.AnswerDesignTurn(f.ctx, prior.ID, 0, answer, meta, f.clock.Now()))
	if tc.choice {
		delivery, err := f.db.AnswerDesignChoice(f.ctx, prior.ChatID, prior.ID, []store.DesignAnswer{{OptionID: "a"}}, store.DesignTurnInput{RequestID: "memory-answer"}, f.clock.Now())
		designOK(t, err)
		return delivery.DesignTurn
	}
	if tc.reset {
		designOK(t, f.db.ResetDesignChat(f.ctx, prior.ChatID, f.clock.Now()))
	}
	request := "current request"
	if tc.longState {
		request += strings.Repeat("글", 7000)
	}
	return queueDesign(t, f, prior.ChatID, request)
}

func checkMemoryRecord(t *testing.T, f *fixture, runID int64, tc memoryCase, j *testJudge) {
	events, err := f.db.Events(f.ctx, runID)
	designOK(t, err)
	var picked *memoryPickNote
	for _, event := range events {
		var note struct {
			Pick *memoryPickNote `json:"memory_pick"`
		}
		if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Pick != nil {
			picked = note.Pick
		}
	}
	given := tc.given
	if given == nil {
		given = []string{}
	}
	if picked == nil || picked.Outcome != tc.outcome || !reflect.DeepEqual(picked.Given, given) {
		t.Fatalf("note = %+v; want %s, %v", picked, tc.outcome, given)
	}
	called := !tc.off && tc.outcome != "no_topics"
	wantRows := 0
	if called {
		wantRows = 1
		checkMemoryInput(t, j, tc)
		if tc.outcome != "judge_error" && len(picked.Scores) != 3 {
			t.Fatalf("scores = %v", picked.Scores)
		}
	} else if j.calls != 0 {
		t.Fatalf("unexpected judge calls = %d", j.calls)
	}
	checkMemoryUsage(t, f, runID, tc.outcome, wantRows)
}

func checkMemoryUsage(t *testing.T, f *fixture, runID int64, outcome string, wantRows int) {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer db.Close()
	var count, requests, tokens int
	var failure string
	err = db.QueryRowContext(f.ctx, `SELECT COUNT(*),COUNT(*),COALESCE(SUM(input),0),COALESCE(MAX(status),'') FROM usage WHERE kind='judge' AND run_id=? AND stage='memory'`, runID).Scan(&count, &requests, &tokens, &failure)
	designOK(t, err)
	if count != wantRows || requests != wantRows || tokens != wantRows*99 || (failure != "") != (outcome == "judge_error") {
		t.Fatalf("usage = %d %d %d %q", count, requests, tokens, failure)
	}
}

func checkMemoryInput(t *testing.T, j *testJudge, tc memoryCase) {
	if j.calls != 1 || len(j.questions) != 3 || utf8.RuneCountInString(j.state) > 6000 {
		t.Fatal(j.calls, j.questions, utf8.RuneCountInString(j.state))
	}
	for i, file := range []string{"a.md", "b.md", "c.md"} {
		q := j.questions[i]
		if q.ID != file || q.True != "필요하다" || q.False != "필요하지 않다" || !strings.Contains(q.Instructions, []string{"alpha description", "beta description", "gamma description"}[i]) {
			t.Fatal(q)
		}
	}
	if tc.reset {
		if strings.Contains(j.state, "previous answer") {
			t.Fatalf("reset answer entered judge state: %q", j.state)
		}
	} else {
		requireText(t, j.state, "previous answer")
	}
	if tc.choice {
		requireText(t, j.state, "topic question", "chosen answer")
	} else {
		requireText(t, j.state, "current request")
	}
	if tc.longState {
		requireText(t, j.state, "[truncated]")
	}
	for _, absent := range []string{"OLDER-USER", "OLDER-ANSWER", "PRIVATE-USER", "PRIVATE-NOTICE", "A-BODY", "B-BODY", "C-BODY"} {
		if strings.Contains(j.state, absent) {
			t.Fatalf("judge state contains %q", absent)
		}
	}
}
