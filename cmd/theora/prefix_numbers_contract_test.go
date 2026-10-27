package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestNumberArguments(t *testing.T) {
	testHome(t)
	t.Run("PrefixArguments", casePrefixArguments)
	t.Run("PrefixOutputs", casePrefixOutputs)
	t.Run("SeqArguments", caseSeqArguments)
	t.Run("SeqArgumentPrefersSlug", caseSeqArgumentPrefersSlug)
}

func prefixProject(t *testing.T) (string, string, *store.Store) {
	home := projectHome(t)
	project, s := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{
		{Name: "target", Path: project, Prefix: "IT"},
		{Name: "other", Path: t.TempDir(), Prefix: "OT"},
	})
	return filepath.Join(home, ".theora", "projects.json"), project, s
}

func casePrefixArguments(t *testing.T) {
	testHome(t)
	t.Run("registry reads", casePrefixRegistry)
	_, project, s := prefixProject(t)
	ref := seedTask(t, s)
	for _, command := range []string{"status", "usage"} {
		code, want, stderr := invoke(t, project, command, "g")
		if code != 0 || stderr != "" {
			t.Fatal(code, want, stderr)
		}
		for _, arg := range []string{"IT-5", "it-5"} {
			code, out, stderr := invoke(t, project, command, arg)
			if code != 0 || out != want || stderr != "" {
				t.Fatal(command, arg, code, out, stderr, want)
			}
		}
	}
	for _, tc := range []struct {
		args []string
		code int
		text string
	}{
		{[]string{"status", "G-5"}, 2, "IT-<n>"},
		{[]string{"status", "OT-5"}, 2, "other"},
		{[]string{"goal", "close", "OT-5", "why"}, 2, "other"},
		{[]string{"goal", "stop", "OT-5"}, 2, "other"},
		{[]string{"goal", "issue", "OT-5"}, 2, "other"},
		{[]string{"status", "IT-99"}, 2, "unknown goal IT-99"},
		{[]string{"status", "XYZ-5"}, 2, "IT-<n>"},
		{[]string{"status", "IT-999999999999999999999999"}, 2, "unknown goal IT-999999999999999999999999"},
	} {
		prefixRefusal(t, project, s, ref, tc.args, tc.code, tc.text)
	}
	addSeqGoal(t, s, `{"id":"it-5","title":"slug","spec":"s","tasks":[{"id":"t","title":"slug task","spec":"s","touches":["t.txt"]}]}`)
	code, want, stderr := invoke(t, project, "status", "it-5")
	if code != 0 || stderr != "" || !strings.Contains(want, "it-5/t") || strings.Contains(want, "g/t") {
		t.Fatal("slug did not take precedence", code, want, stderr)
	}
}

func casePrefixRegistry(t *testing.T) {
	testHome(t)
	path, project, s := prefixProject(t)
	ref := seedTask(t, s)
	addSeqGoal(t, s, `{"id":"it-5","title":"slug","spec":"s","tasks":[{"id":"t","title":"slug task","spec":"s","touches":["t.txt"]}]}`)
	writeTestFile(t, path, "invalid")
	for _, args := range [][]string{{"status", "G-5"}, {"status", "IT-5"}, {"goal", "close", "G-5", "why"}} {
		prefixRefusal(t, project, s, ref, args, 1, "접두를 확인하지 못했다")
	}
	for _, slug := range []string{"g", "it-5"} {
		if code, out, stderr := invoke(t, project, "status", slug); code != 0 || stderr != "" || out == "" {
			t.Fatal("slug with unreadable list", code, out, stderr)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	left, lo, le := invoke(t, project, "status", "G-5")
	right, ro, re := invoke(t, project, "status", "g")
	if left != 0 || right != 0 || lo != ro || le != "" || re != "" {
		t.Fatal("missing registry", left, lo, le, right, ro, re)
	}
}

func prefixRefusal(t *testing.T, project string, s *store.Store, ref graph.TaskRef, args []string, want int, text string) {
	before, err := s.Task(contractContext(t), ref)
	if err != nil {
		t.Fatal(err)
	}
	code, out, stderr := invoke(t, project, args...)
	after, err := s.Task(contractContext(t), ref)
	if code != want || out != "" || !strings.Contains(stderr, text) || err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal(args, code, out, stderr, before, after, err)
	}
}

func casePrefixOutputs(t *testing.T) {
	testHome(t)
	t.Run("status and stop", func(t *testing.T) {
		_, project, s := prefixProject(t)
		seedTask(t, s)
		_, err := s.SetRunControl(context.Background(), store.RunControl{Mode: store.ControlStopped}, nil)
		designOK(t, err)
		setEndpointContract(t, project, 1)
		readyConsoleExecution(t, project)
		prefixStatus(t, project, "IT-5")
		code, out, stderr := invoke(t, project, "goal", "stop", "IT-5")
		if code != 0 || out != "종료 요청 (중단·정리 확인 중): goal g · 명령 세대 1\n" || stderr != "" {
			t.Fatal(code, out, stderr)
		}
	})
	t.Run("attempts", func(t *testing.T) {
		_, project, s := prefixProject(t)
		seedRetroAttempt(t, s)
		code, out, stderr := invoke(t, project, "retro", "attempts")
		if code != 0 || stderr != "" || !strings.HasPrefix(strings.Split(strings.TrimSpace(out), "\n")[1], "IT-5/T-5 ") {
			t.Fatal(code, out, stderr)
		}
	})
	for _, mode := range []string{"unregistered", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			path, project, s := prefixProject(t)
			seedTask(t, s)
			if mode == "invalid" {
				writeTestFile(t, path, "invalid")
			} else {
				writeConsoleSourceRegistry(t, filepath.Dir(filepath.Dir(path)), []projectEntry{{Name: "other", Path: t.TempDir(), Prefix: "OT"}})
			}
			prefixStatus(t, project, "G-5")
		})
	}
}

func prefixStatus(t *testing.T, project, label string) {
	code, out, stderr := invoke(t, project, "status")
	if code != 0 || stderr != "" {
		t.Fatal(code, out, stderr)
	}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && fields[1] == "g" {
			if fields[0] != label {
				t.Fatal("NO column", fields[0], label)
			}
			return
		}
	}
	t.Fatal("missing Goal row", out)
}

func caseTelegramGoalPrefix(t *testing.T) {
	testHome(t)
	for _, mode := range []string{"registered", "unregistered", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			path, project, s := prefixProject(t)
			ref := seedTask(t, s)
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			run := seedRun(t, s, "merge", 1)
			at := time.Date(2026, 1, 2, 3, 5, 0, 0, time.UTC)
			ctx := context.Background()
			if err := s.AppendEvent(ctx, run, "note", `{"issue_close_failed":7}`, at); err != nil {
				t.Fatal(err)
			}
			if err := s.FinishRun(ctx, run, "succeeded", "", "", store.Usage{}, at); err != nil {
				t.Fatal(err)
			}
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
			label := "IT-5"
			if mode == "unregistered" {
				writeConsoleSourceRegistry(t, filepath.Dir(filepath.Dir(path)), []projectEntry{{Name: "other", Path: t.TempDir(), Prefix: "OT"}})
				label = "G-5"
			} else if mode == "invalid" {
				writeTestFile(t, path, "invalid")
				label = "G-5"
			}
			notices, err := telegramCandidates(ctx, s, project)
			if err != nil || len(notices) != 2 {
				t.Fatal(notices, err)
			}
			want := []string{fmt.Sprintf("✅ %s | goal 완료 (1 Tasks)", label), fmt.Sprintf("⚠️ %s | g: main 병합됨, issue #7을 닫지 못함 — 직접 닫아 주세요", label)}
			for i, text := range want {
				if notices[i].text != text {
					t.Fatal(notices[i], text)
				}
			}
		})
	}
}
