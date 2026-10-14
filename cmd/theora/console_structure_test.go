package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/store"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func structureNote(t *testing.T, s *store.Store, run int64, commit, key string, lines, from, to int) {
	data, err := json.Marshal(map[string]any{"line_step": map[string]any{"commit": commit, "package": "core/engine", "task": map[string]string{"goal": "g", "id": "t"}, "keys": map[string]any{key: map[string]int{"lines": lines, "from": from, "to": to}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(context.Background(), run, "note", string(data), time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
}
func TestConsoleSnapshotStructureInbox(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	run := seedRun(t, s, "merge", 1)
	task, err := s.Task(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	structureNote(t, s, run, "A", "core_package_lines", 12010, 10000, 12000)
	structureNote(t, s, run, "B", "core_lines", 15010, 10000, 15000)
	structureNote(t, s, run, "C", "core_lines", 14900, 15000, 10000)
	structureNote(t, s, run, "D", "core_package_lines", 12050, 12000, 12000)
	if _, err := s.CloseGoal(context.Background(), "g", "closed", "human"); err != nil {
		t.Fatal(err)
	}
	d, err := consoleSnapshot(context.Background(), s, dir)
	if err != nil || len(d.Inbox) != 1 {
		t.Fatal(d.Inbox, err)
	}
	row := d.Inbox[0]
	for key, want := range (consoleRow{"kind": "structure", "id": "core_package_lines:core/engine", "goal": "g", "task": "t", "seq": task.Seq, "task_title": task.Title, "title": "📐 구조 검토", "text": "core/engine 12010줄 — 12000 단계를 넘음", "url": "", "run": 0}) {
		if row[key] != want {
			t.Fatal(key, row)
		}
	}
	if row["at"] == "" {
		t.Fatal(row)
	}
	structureNote(t, s, run, "E", "core_package_lines", 11900, 12000, 10000)
	d, err = consoleSnapshot(context.Background(), s, dir)
	if err != nil || len(d.Inbox) != 0 {
		t.Fatal(d.Inbox, err)
	}
}
func TestConsoleStructureKindLabel(t *testing.T) {
	t.Parallel()
	data, err := consoleFiles.ReadFile("console/console.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "structure:'📐 구조 검토'") {
		t.Fatal("missing structure kind label")
	}
}
func TestConsoleSettingsNextStep(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	writeTestFile(t, filepath.Join(dir, "theora.budget.json"), `{"core_lines":5000,"core_package_lines":2000,"cmd_theora_lines":2000,"core_packages":2,"sqlite_tables":2}`)
	writeTestFile(t, filepath.Join(dir, "core", "demo", "source.go"), "package demo\n"+strings.Repeat("var X = 1\n", 2000))
	writeTestFile(t, filepath.Join(dir, "cmd", "theora", "source.go"), "package main\n")
	writeTestFile(t, filepath.Join(dir, "core", "store", "schema.sql"), "CREATE TABLE t (id INTEGER);\n")
	var got struct {
		Next map[string]int `json:"next_step"`
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/settings/budget")), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Next) != 3 || got.Next["core_lines"] != 5000 || got.Next["core_package_lines"] != 4000 || got.Next["cmd_theora_lines"] != 2000 {
		t.Fatal(got)
	}
	data, err := consoleFiles.ReadFile("console/views.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "다음 단계 ${esc(budget.next_step[key])}") {
		t.Fatal("next step missing from card")
	}
}
func TestTelegramNotifiesStructurePerCrossing(t *testing.T) {
	t.Parallel()
	b, s, api := newTelegramTest(t)
	ref := seedTask(t, s)
	run := seedRun(t, s, "merge", 1)
	structureNote(t, s, run, "seed", "core_package_lines", 12010, 10000, 12000)
	telegramBind(t, b, s)
	seeded := len(api.sends)
	if yes, err := s.HasTelegramMessage(context.Background(), "structure:core_package_lines:seed"); err != nil || !yes {
		t.Fatal(yes, err)
	}
	structureNote(t, s, run, "down", "core_package_lines", 11900, 12000, 10000)
	structureNote(t, s, run, "up1", "core_package_lines", 12010, 10000, 12000)
	structureNote(t, s, run, "down2", "core_package_lines", 11900, 12000, 10000)
	structureNote(t, s, run, "up2", "core_package_lines", 14010, 10000, 14000)
	// Main structure notifications remain visible even if their originating Goal closes.
	if _, err := s.CloseGoal(context.Background(), "g", "closed", "human"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := b.notify(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	task, err := s.Task(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if len(api.sends) != seeded+2 {
		t.Fatal(api.sends)
	}
	for i, to := range []int{12000, 14000} {
		want := fmt.Sprintf("📐 구조 검토 core/engine %d줄 — %d 단계를 넘음 (T-%d)", to+10, to, task.Seq)
		if api.sends[seeded+i]["text"] != want {
			t.Fatal(api.sends)
		}
	}
}
