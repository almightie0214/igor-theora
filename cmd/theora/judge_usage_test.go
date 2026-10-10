package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestJudgeCostEstimate(t *testing.T) {
	price := func(v float64) *float64 { return &v }
	for _, tc := range []struct {
		judge *config.Judge
		input int64
		want  string
	}{
		{nil, 1000000, "$0.0420"},
		{&config.Judge{}, 2940, "$0.0001"}, // 0.00012348 at the default price
		{&config.Judge{USDPerMillionInput: price(1.5)}, 2000, "$0.0030"},
		{&config.Judge{USDPerMillionInput: price(0)}, 5000000, "$0.0000"},
	} {
		if got := judgeCostText(tc.judge.Cost(tc.input)); got != tc.want {
			t.Errorf("cost(%d) = %s; want %s", tc.input, got, tc.want)
		}
	}
	dir, s := projectStore(t)
	setProjectJudge(t, dir, &config.Judge{Provider: "typesafe", Model: "jev-test", USDPerMillionInput: price(2)})
	// Output tokens are free and must not change the estimate.
	addJudgeRow(t, s, "g", 1500, 9000000)
	view, err := judgeView(context.Background(), s, projectJudge(dir), dir, time.Now())
	if err != nil || view["all"].(consoleRow)["cost"] != "$0.0030" || view["today"].(consoleRow)["output"] != int64(9000000) {
		t.Fatalf("view = %+v, %v", view, err)
	}
}

func setProjectJudge(t *testing.T, dir string, judge *config.Judge) {
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Judge = judge
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
}

func addJudgeRow(t *testing.T, s *store.Store, goal string, input, output int64) {
	row := store.JudgeUsage{At: time.Now(), Purpose: "relevant_files", GoalID: goal, TaskID: "t", Model: "jev-test", Requests: 1, InputTokens: input, OutputTokens: output}
	if err := s.AddJudgeUsage(context.Background(), row); err != nil {
		t.Fatal(err)
	}
}

func TestUsageShowsJudgeRow(t *testing.T) {
	dir, s := projectStore(t)
	seedTask(t, s)
	var plain bytes.Buffer
	if err := usageOutput(context.Background(), s, nil, &plain, dir); err != nil || strings.Contains(plain.String(), "Jev") {
		t.Fatalf("judge shown while off and unused: %q %v", plain.String(), err)
	}
	if snapshotJudge(t, s, dir) != nil {
		t.Fatal("sidebar Jev line while off and unused")
	}
	setProjectJudge(t, dir, &config.Judge{Provider: "typesafe", Model: "jev-test", MonthlyUSDCap: .05})
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "typesafe-auth.json"), `{"api_key":"test-key"}`)
	addJudgeRow(t, s, "g", 1000000, 40)
	var out bytes.Buffer
	if err := usageOutput(context.Background(), s, nil, &out, dir); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"JEV(EST)", "Jev (TypeSafe)", "today (UTC)", "month (UTC)", "monthly cap", "$0.05", "84%", "정상", judgeConsoleURL} {
		if !strings.Contains(text, want) {
			t.Fatalf("usage text lacks %q:\n%s", want, text)
		}
	}
	if rows := strings.Split(text, "\n"); !strings.HasPrefix(rows[1], "g ") || !strings.HasSuffix(strings.TrimSpace(rows[1]), "$0.0420") {
		t.Fatalf("goal row lacks Jev column:\n%s", text)
	}
	var usage struct {
		Rows  []map[string]any `json:"rows"`
		Total map[string]any   `json:"total"`
		Judge map[string]any   `json:"judge"`
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/usage?by=goal")), &usage); err != nil {
		t.Fatal(err)
	}
	if usage.Judge["name"] != "Jev (TypeSafe)" || usage.Judge["month"].(map[string]any)["cost"] != "$0.0420" || usage.Rows[0]["jev"] != "$0.0420" || usage.Total["jev"] != "$0.0420" || usage.Judge["url"] != judgeConsoleURL {
		t.Fatalf("usage API: %+v", usage)
	}
	checkJudgeLine(t, s, dir)
}

func snapshotJudge(t *testing.T, s *store.Store, dir string) map[string]any {
	var d struct {
		Judge map[string]any `json:"judge"`
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &d); err != nil {
		t.Fatal(err)
	}
	return d.Judge
}

func checkJudgeLine(t *testing.T, s *store.Store, dir string) {
	line := snapshotJudge(t, s, dir)
	if line["status"] != "정상" || line["cap"] != "$0.05" || line["percent"] != float64(84) || line["month"].(map[string]any)["cost"] != "$0.0420" || line["url"] != judgeConsoleURL {
		t.Fatalf("sidebar Jev line: %+v", line)
	}
	addJudgeRow(t, s, "g", 200000, 0)
	if line = snapshotJudge(t, s, dir); line["status"] != "한도 도달" || line["percent"] != float64(101) {
		t.Fatalf("cap reached: %+v", line)
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.state"), `{"judge_unauthorized":"2026-10-10T00:00:00Z"}`)
	if line = snapshotJudge(t, s, dir); line["status"] != "인증 오류 (HTTP 401)" {
		t.Fatalf("unauthorized: %+v", line)
	}
	// The next engine child drops judge_unauthorized; the line follows run.state.
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.state"), `{"parent":{"pid":7}}`)
	if line = snapshotJudge(t, s, dir); line["status"] != "한도 도달" {
		t.Fatalf("after child reset: %+v", line)
	}
	// Off or keyless Jev keeps its used rows visible with that status (§17.43).
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "judge.json"), `{"enabled":false}`)
	if line = snapshotJudge(t, s, dir); line["status"] != "꺼짐" {
		t.Fatalf("off: %+v", line)
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "judge.json"), `{"enabled":true}`)
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "typesafe-auth.json"), `{}`)
	if line = snapshotJudge(t, s, dir); line["status"] != "키 없음" {
		t.Fatalf("keyless: %+v", line)
	}
	views, js := mustConsoleAsset(t, "views.js"), mustConsoleAsset(t, "console.js")
	requireConsoleText(t, consoleTextSection(t, views, "export function judgeLine", "export function taskOverview"), "<strong>Jev</strong>", "j.status", "j.month.cost", "(추정)", "j.cap", "j.percent", "href=\"${esc(j.url)}\"", "TypeSafe 콘솔")
	requireConsoleText(t, consoleTextSection(t, views, "export function judgeUsage", "export function judgeLine"), "오늘 (UTC)", "이번 달 (UTC)", "전체", "비용 (추정)", "TypeSafe 콘솔")
	requireConsoleText(t, consoleTextSection(t, views, "export function usage(data,", "export function judgeUsage"), "<th>Jev (추정)</th>", "esc(r.jev)")
	requireConsoleText(t, js, "${V.judgeLine(state.snapshot.judge)}</div></details>", "+V.judgeUsage(data.judge)")
}
