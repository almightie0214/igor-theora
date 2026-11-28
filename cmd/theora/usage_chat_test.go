package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func caseHelpAndChatArguments(t *testing.T) {
	dir := t.TempDir()
	code, text, stderr := invoke(t, dir, "help")
	if code != 0 || stderr != "" {
		t.Fatal(code, text, stderr)
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	commands := cliCommands()
	if len(lines) != len(commands)+1 {
		t.Fatalf("help lines: %s", text)
	}
	for i, command := range commands {
		want := strings.Join(strings.Fields("theora "+command.name+" "+command.syntax+" "+command.description), " ")
		if got := strings.Join(strings.Fields(lines[i]), " "); got != want {
			t.Fatalf("help %s: %q; want %q", command.name, got, want)
		}
	}
	for _, args := range [][]string{
		{"usage", "chat", "abc"}, {"usage", "chat", "1", "extra"},
		{"usage", "chat", "9223372036854775808"}, {"help", "extra"},
		{"unknown"}, {"status", "--raw"}, {"--unknown"}, {"goal", "show"},
	} {
		code, _, stderr := invoke(t, dir, args...)
		if code != 2 || !strings.Contains(stderr, "theora help") {
			t.Fatalf("%v: %d %s", args, code, stderr)
		}
	}
	for _, args := range [][]string{{"usage"}, {"usage", "g"}, {"usage", "chat"}} {
		a, err := parseArguments(args, dir)
		if err != nil || a.command != "usage" {
			t.Fatal(args, a, err)
		}
	}
	var out bytes.Buffer
	if err := helpOutput(failingChatWriter{}); err == nil {
		t.Fatal("help ignored write failure")
	}
	if code := execute(context.Background(), []string{"help"}, dir, &out, io.Discard, ""); code != 0 {
		t.Fatal("settings-free help", code)
	}
}

func caseChatUsage(t *testing.T) {
	dir, s := projectStore(t)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	chat, ids := seedChatUsage(t, dir, s, at)
	code, text, stderr := invoke(t, t.TempDir(), "usage", "chat", fmt.Sprint(chat), "--project", dir)
	if code != 0 || stderr != "" {
		t.Fatal(code, text, stderr)
	}
	want := []string{
		"턴 종류 만든 시각 상태 모델 요청 입력 캐시 읽기 캐시 쓰기 출력",
		fmt.Sprintf("%d chat 2026-01-02T03:04:05Z 답함 claude/main,codex/main,xai/tried 3 18 4 12 2", ids[0]),
		fmt.Sprintf("%d review 2026-01-02T03:04:05Z 중단 codex/m 3 7 - - -", ids[1]),
		fmt.Sprintf("%d revise 2026-01-02T03:04:05Z 실패 codex/unknown 1 - - - -", ids[2]),
		fmt.Sprintf("%d compact 2026-01-02T03:04:05Z 답함 codex/zero 1 0 0 0 0", ids[3]),
		fmt.Sprintf("%d chat 2026-01-02T03:04:05Z 대기 - - - - - -", ids[4]),
		fmt.Sprintf("%d chat 2026-01-02T03:04:05Z 답함 - - - - - -", ids[5]),
		fmt.Sprintf("%d chat 2026-01-02T03:04:05Z 중단 codex/m 2 24 - - -", ids[6]),
		"judge judge - - typesafe/jev 1 100 - - 11",
		"합계 - - - - 11 149 4 12 13",
	}
	assertChatUsageLines(t, text, want)
	empty, err := s.AddDesignChat(t.Context(), "sandbox", nil, at)
	designOK(t, err)
	code, text, stderr = invoke(t, dir, "usage", "chat", fmt.Sprint(empty))
	if code != 0 || stderr != "" {
		t.Fatal(code, text, stderr)
	}
	assertChatUsageLines(t, text, []string{want[0], "합계 - - - - 0 0 0 0 0"})
	code, _, stderr = invoke(t, dir, "usage", "chat", "99999")
	if code != 1 || !strings.Contains(stderr, "대화 99999가 없다") {
		t.Fatal(code, stderr)
	}
	addSeqGoal(t, s, `{"title":"chat","spec":"spec","tasks":[{"title":"task","spec":"spec","touches":["t.txt"]}]}`)
	code, text, stderr = invoke(t, dir, "usage", "G-1")
	if code != 0 || stderr != "" || !strings.HasPrefix(text, "ID") || !strings.Contains(text, "TOTAL") {
		t.Fatal("Goal usage G-1", code, text, stderr)
	}
	code, _, stderr = invoke(t, dir, "usage", "chat")
	if code != 2 || stderr == "" {
		t.Fatal("slug usage chat should exit 2", code, stderr)
	}
	if err := usageChatOutput(t.Context(), s, fmt.Sprint(chat), failingChatWriter{}); err == nil {
		t.Fatal("usage ignored write failure")
	}
}

func seedChatUsage(t *testing.T, dir string, s *store.Store, at time.Time) (int64, []int64) {
	t.Helper()
	ctx := t.Context()
	chat, err := s.AddDesignChat(ctx, "sandbox", nil, at)
	designOK(t, err)
	db := compareDB(t, dir)
	var ids []int64
	for _, kind := range []string{"", "review", "revise", "compact", "", "", ""} {
		d, err := s.AcceptDesignTurn(ctx, chat, store.DesignTurnInput{Text: "question", Mode: "queue", RequestID: fmt.Sprint("usage-", len(ids))}, at)
		designOK(t, err)
		ids = append(ids, d.ID)
		compareSQL(t, db, "UPDATE design_turns SET kind=? WHERE id=?", kind, d.ID)
	}
	first := chatUsageRun(t, s, at)
	compareSQL(t, db, "UPDATE design_turns SET run_id=?,answer='answer' WHERE id=?", first, ids[0])
	designOK(t, s.AppendEvent(ctx, first, "model_response", `{"Provider":"codex","Model":"main","Usage":{"Input":10,"CachedInput":4,"Output":2,"CacheWrite5m":2,"CacheWrite1h":3,"Known":{"Input":true,"CachedInput":true,"Output":true,"CacheWrite5m":true,"CacheWrite1h":true}},"Tried":[{"Provider":"xai","Model":"tried","Usage":{"Input":3,"Known":{"Input":true}}}]}`, at))
	designOK(t, s.FinishRun(ctx, first, "succeeded", "", "{}", at))
	// Cache refresh is recorded after the turn's answer and run completion.
	designOK(t, s.AppendEvent(ctx, first, "model_response", `{"Provider":"claude","Model":"main","Refresh":true,"Usage":{"Input":5,"CachedInput":0,"Output":0,"CacheWrite5m":7,"Known":{"Input":true,"CachedInput":true,"Output":true,"CacheWrite5m":true}}}`, at.Add(time.Minute)))
	designOK(t, s.AddJudgeCall(ctx, store.JudgeCall{RunID: first, At: at, Provider: "typesafe", Model: "jev", Input: new(int64(100)), Output: new(int64(11))}))
	compareSQL(t, db, "UPDATE design_turns SET run_id=? WHERE id=?", chatUsageChain(t, s, at, []int{1, 2, 4}), ids[1])
	compareSQL(t, db, "UPDATE design_turns SET run_id=? WHERE id=?", chatUsageChain(t, s, at, []int{8, 16}), ids[6])
	unknown := chatUsageRun(t, s, at)
	designOK(t, s.AppendEvent(ctx, unknown, "model_response", `{"Provider":"codex","Model":"unknown"}`, at))
	designOK(t, s.AppendEvent(ctx, unknown, "note", fmt.Sprintf(`{"continued_from":%d}`, first), at))
	compareSQL(t, db, "UPDATE design_turns SET run_id=?,error='failed' WHERE id=?", unknown, ids[2])
	zero := chatUsageRun(t, s, at)
	designOK(t, s.AppendEvent(ctx, zero, "model_response", `{"Provider":"codex","Model":"zero","Usage":{"Input":0,"CachedInput":0,"Output":0,"CacheWrite1h":0,"Known":{"Input":true,"CachedInput":true,"Output":true,"CacheWrite1h":true}}}`, at))
	compareSQL(t, db, "UPDATE design_turns SET run_id=?,answer='compacted' WHERE id=?", zero, ids[3])
	compareSQL(t, db, "UPDATE design_turns SET answer='Task answer' WHERE id=?", ids[5])
	return chat, ids
}

func chatUsageChain(t *testing.T, s *store.Store, at time.Time, inputs []int) int64 {
	t.Helper()
	var prior int64
	for _, input := range inputs {
		run := chatUsageRun(t, s, at)
		designOK(t, s.AppendEvent(t.Context(), run, "model_response", fmt.Sprintf(`{"Provider":"codex","Model":"m","Usage":{"Input":%d,"Known":{"Input":true}}}`, input), at))
		if prior != 0 {
			designOK(t, s.AppendEvent(t.Context(), run, "note", fmt.Sprintf(`{"turn_prior_run":%d}`, prior), at))
		}
		prior = run
	}
	return prior
}

func chatUsageRun(t *testing.T, s *store.Store, at time.Time) int64 {
	t.Helper()
	id, err := s.StartRun(t.Context(), store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	designOK(t, err)
	return id
}

func assertChatUsageLines(t *testing.T, text string, want []string) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) != len(want) {
		t.Fatalf("rows: %s; want %v", text, want)
	}
	for i, line := range lines {
		fields := strings.Fields(line)
		if i > 0 && len(fields) == 10 {
			models := strings.Split(fields[4], ",")
			slices.Sort(models)
			fields[4] = strings.Join(models, ",")
		}
		if got := strings.Join(fields, " "); got != want[i] {
			t.Errorf("row %d: %q; want %q", i, got, want[i])
		}
	}
}

type failingChatWriter struct{}

func (failingChatWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
