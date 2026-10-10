package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func appendReleaseStep(t *testing.T, s *store.Store, id int64, step string) {
	if err := s.AppendEvent(context.Background(), id, "note", `{"release_step":"`+step+`"}`, time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
}

func setReleaseBranch(t *testing.T, dir, branch string) {
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	// Historical release rows remain viewable without a release setting.
	_ = branch
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
}

func TestConsoleReleaseProgress(t *testing.T) {
	t.Parallel()
	checkConsoleReleaseRunning(t)
	checkConsoleReleaseFixStatus(t)
	checkConsoleReleaseInterrupted(t)
}

func checkConsoleReleaseRunning(t *testing.T) {
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "release", 1)
	appendReleaseStep(t, s, id, "push")
	appendReleaseStep(t, s, id, "gate")
	appendReleaseStep(t, s, id, "gate")
	if err := s.AppendEvent(context.Background(), id, "tool_result", `{"other":true}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	body := consoleGet(t, s, dir, "/api/snapshot")
	if !strings.Contains(body, `"finished_at":null`) {
		t.Fatal(body)
	}
	var data consoleData
	if err := json.Unmarshal([]byte(body), &data); err != nil {
		t.Fatal(err)
	}
	rel := data.Release
	steps, _ := rel["steps"].([]any)
	text, _ := rel["text"].(string)
	if rel["state"] != "running" || rel["step"] != "gate" || rel["finished_at"] != nil || len(steps) != 2 || steps[0] != "push" || steps[1] != "gate" {
		t.Fatalf("running release: %#v", rel)
	}
	if rel["started_at"] != "2026-01-02T03:04:05Z" || rel["goal"] != "g" || rel["task"] != "t" || !strings.HasSuffix(text, "running gate") {
		t.Fatalf("running fields: %#v", rel)
	}
}

func checkConsoleReleaseFixStatus(t *testing.T) {
	dir, s := projectStore(t)
	seedTask(t, s)
	seedStatusRelease(t, s, releaseStatusCase{
		status: "succeeded", result: `{"pr":7,"url":"https://example.test/pull/7","fix_goal":"fix-7-1"}`, fixStatus: "open",
	})
	var data consoleData
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &data); err != nil {
		t.Fatal(err)
	}
	if data.Release["state"] != "fix_goal" || data.Release["detail"] != "fix-7-1" || data.Release["fix_status"] != "open" {
		t.Fatal(data.Release)
	}
}

func checkConsoleReleaseInterrupted(t *testing.T) {
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "release", 1)
	if err := s.FinishRun(context.Background(), id, "interrupted", graph.Interrupted, `{}`, store.Usage{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	var data consoleData
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &data); err != nil {
		t.Fatal(err)
	}
	if data.Release["state"] != "interrupted" || data.Release["detail"] != "" {
		t.Fatal(data.Release)
	}
}

func TestConsoleReleaseChipAssets(t *testing.T) {
	t.Parallel()
	_, _, _, h := writeConsole(t)
	html := servedConsoleText(t, h, "/")
	chip := strings.Index(html, `id="release-chip"`)
	engine := strings.Index(html, `id="engine"`)
	stripped := strings.ReplaceAll(html, `id="release-chip"`, "")
	if chip < 0 || engine < chip || strings.Contains(stripped, `id="release"`) {
		t.Fatal("chip placement")
	}
	views := servedConsoleText(t, h, "/static/views.js")
	requireConsoleText(t, views, "function releaseCard", `id="release"`, "브랜치 올리는 중", "gate 검사 중", "PR 준비 중", "리뷰 중", "리뷰 결과 기록 중", "병합 중", "수정 중", "병합됨", "로그 보기", "/task/", "/projects#release", "noopener", "noreferrer", `^https?:\/\/`)
	js := servedConsoleText(t, h, "/static/console.js")
	requireConsoleText(t, js, "60000", "scrollIntoView", "#release")
	css := servedConsoleText(t, h, "/static/console.css")
	requireConsoleText(t, css, "prefers-reduced-motion")
}

func TestStatusShowsReleaseStep(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "release", 1)
	appendReleaseStep(t, s, id, "review")
	code, text, stderr := invoke(t, dir, "status")
	if code != 0 || stderr != "" || !strings.Contains(text, "PR    running review  2026-01-02T03:04:05Z") {
		t.Fatalf("status step: %d %q %s", code, text, stderr)
	}
	dir, s = projectStore(t)
	seedTask(t, s)
	seedRun(t, s, "release", 1)
	code, text, stderr = invoke(t, dir, "status")
	if code != 0 || stderr != "" || !strings.Contains(text, "PR    running  2026-01-02T03:04:05Z") || strings.Contains(text, "running review") {
		t.Fatalf("status plain: %d %q %s", code, text, stderr)
	}
}
