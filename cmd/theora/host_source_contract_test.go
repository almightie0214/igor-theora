package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func consoleSourceHost(t *testing.T) (*engineHost, string) {
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	h := &engineHost{home: filepath.Join(root, ".theora"), revision: func() string { return "ui-head" },
		order: []string{"other", "source"}, states: map[string]hostProjectState{
			"other": {Path: t.TempDir(), Status: "running"}, "source": {Path: source, Status: "running"},
		}}
	writeConsoleSourceRegistry(t, root, []projectEntry{{Name: "other", Path: h.states["other"].Path}, {Name: "source", Path: source}})
	binary, err := binaryEntry()
	designOK(t, err)
	if err := writeParentState(parentState{Binary: binary, Installed: "installed-head"}); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(executionEndpoint{PID: os.Getpid(), Address: "127.0.0.1:12345"})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, runtimePath(root, "execution.json"), string(data))
	return h, source
}

func publishConsoleSource(t *testing.T, h *engineHost, key string) {
	h.replace.setSource(key)
	h.stateMu.Lock()
	err := h.writeStateLocked()
	h.stateMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
}

func caseConsoleHostSource(t *testing.T) {
	testHome(t)
	h, source := consoleSourceHost(t)
	project := h.states["other"].Path
	for _, tc := range []struct {
		name, key string
		ready     bool
		gitErr    error
	}{
		{"different-ui-project", "source", true, nil},
		{"source-handoff", "other", true, nil},
		{"no-source", "", true, nil},
		{"unrelated-installed-revision", "source", false, errors.New("not a descendant")},
		{"source-git-failure", "source", false, errors.New("source git failed")},
		{"relative-source", "relative", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			publishConsoleSource(t, h, tc.key)
			if tc.key == "relative" {
				publishStatusSource(t, `"relative"`)
			}
			want := source
			switch tc.key {
			case "other":
				want = h.states[tc.key].Path
			case "", "relative":
				want = tc.key
			}
			calls := 0
			metadata := func(_ context.Context, path string, args ...string) ([]byte, error) {
				calls++
				if path != want || !reflect.DeepEqual(args, []string{"merge-base", "--is-ancestor", "ui-head", "installed-head"}) {
					t.Error("readiness must use the host's source owner", path, args)
					return nil, errors.New("not a source ancestor")
				}
				return nil, tc.gitErr
			}
			for _, query := range []string{source, project} {
				row, err := consoleEngineFromGit(t.Context(), query, "ui-head", metadata)
				if err != nil || row["next_ready"] != tc.ready {
					t.Fatalf("next_ready=%v want=%t metadata calls=%d error=%v", row["next_ready"], tc.ready, calls, err)
				}
			}
			if (calls > 0) != (tc.key != "" && (tc.ready || tc.gitErr != nil)) {
				t.Fatal("unexpected comparison calls", calls)
			}
			state, err := readEngineState()
			if err != nil {
				t.Fatal(err)
			}
			var got string
			if err := json.Unmarshal(state["source_project"], &got); err != nil || got != want {
				t.Fatal("source ownership observation", got, err)
			}
		})
	}
}

func statusHostSource(t *testing.T) {
	for _, tc := range []struct {
		name, source, config, want string
		exists                     bool
		gitErr                     error
	}{
		{name: "unrelated-repositories", source: "owner", exists: true, want: "main보다 2 commit 뒤, 빌드 대상 변경 있음 · 부모 parent-head 코드 바뀜 → run 재시작 필요"},
		{name: "no-source", source: `""`},
		{name: "absent-source"},
		{name: "malformed-source", source: `42`, want: "main 비교 실패:"},
		{name: "relative-source", source: `"relative"`, want: "main 비교 실패:"},
		{name: "missing-path", source: "missing", want: "main 비교 실패:"},
		{name: "invalid-config", source: "owner", config: `{`, want: "main 비교 실패:"},
		{name: "missing-revision", source: "owner", want: `commit "binary-head" 없음`},
		{name: "git-failure", source: "owner", exists: true, gitErr: errors.New("source git failed"), want: "main 비교 실패: source git failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, sa, b, _, _, _, _ := consoleExecutionFixture(t)
			readyConsoleExecution(t, a)
			cfg := tc.config
			if cfg == "" {
				cfg = `{"project":{"branch":"source-branch"}}`
			}
			writeTestFile(t, filepath.Join(a, ".theora", "config", "theora.json"), cfg)
			writeTestFile(t, filepath.Join(b, ".theora", "config", "theora.json"), `{"project":{"branch":"other-branch"}}`)
			raw := tc.source
			if raw == "owner" || raw == "missing" {
				path := a
				if raw == "missing" {
					path = filepath.Join(a, "missing")
				}
				data, _ := json.Marshal(path)
				raw = string(data)
			}
			publishStatusSource(t, raw)
			if err := writeParentState(parentState{PID: os.Getpid(), Revision: "parent-head", Protocol: 3}); err != nil {
				t.Fatal(err)
			}
			opens := 0
			open := func(_ context.Context, path, branch string) (statusRepository, error) {
				opens++
				if path != a || branch != "source-branch" {
					t.Error("comparison used unrelated repository/branch", path, branch)
					return readStub{head: "other-head"}, nil // The other repository lacks the binary commit.
				}
				return readStub{head: "source-head", exists: tc.exists, changed: true, err: tc.gitErr}, nil
			}
			metadata := sourceStatusMetadata(t, a)
			left := engineLineFromGit(t.Context(), a, open, metadata)
			right := engineLineFromGit(t.Context(), b, open, metadata)
			if left != right || !strings.Contains(right, tc.want) {
				t.Fatalf("source=%q other=%q want=%q", left, right, tc.want)
			}
			if tc.want == "" && (opens != 0 || strings.Contains(right, "main") || strings.Contains(right, "부모")) {
				t.Fatal("absent source must omit comparisons", opens, right)
			}
			if tc.name == "invalid-config" {
				var out bytes.Buffer
				if err := statusOutput(t.Context(), sa, nil, &out, b); err != nil || !strings.Contains(out.String(), "main 비교 실패:") {
					t.Fatal("comparison failure must not fail status", out.String(), err)
				}
			}
		})
	}
}

func publishStatusSource(t *testing.T, source string) {
	state, err := readEngineState()
	if err != nil {
		t.Fatal(err)
	}
	state["binary_revision"] = json.RawMessage(`"binary-head"`)
	if source != "" {
		state["source_project"] = json.RawMessage(source)
	}
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	root, err := engineRoot()
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, ".theora", "data", "run.state"), string(data))
}

func sourceStatusMetadata(t *testing.T, source string) gitMetadata {
	return func(_ context.Context, path string, args ...string) ([]byte, error) {
		if path != source {
			t.Error("binary and parent metadata must use host source", path)
			return nil, errors.New("unrelated repository")
		}
		switch args[0] {
		case "merge-base":
			return nil, nil
		case "rev-list":
			return []byte("2\n"), nil
		case "diff":
			return []byte("cmd/theora/parent.go\n"), nil
		}
		t.Fatalf("unexpected metadata %q", args)
		return nil, nil
	}
}

func uiSourceRevision(t *testing.T) {
	testHome(t)
	h, source := consoleSourceHost(t)
	publishConsoleSource(t, h, "source")
	c, f, cancel, result := uiExitFixture(t)
	defer cancel()
	if c.home == source {
		t.Fatal("UI must start outside the source project")
	}
	c.mu.Lock()
	c.engineState = func(ctx context.Context, project string) (consoleRow, error) {
		row, err := consoleEngineFromGit(ctx, project, "ui-head", func(_ context.Context, path string, args ...string) ([]byte, error) {
			if path != source {
				return nil, errors.New("UI project does not contain Theora history")
			}
			return nil, nil
		})
		f.reads <- row
		return row, err
	}
	c.mu.Unlock()
	c.signals.change(c.home, []string{"run.state"})
	alarm := nextUIAlarm(t, f, 15*time.Second)
	<-f.reads
	f.set(15, os.Getpid(), true)
	alarm.fire <- f.now()
	select {
	case next := <-result:
		if next != c.binary {
			t.Fatal(next, c.binary)
		}
	case <-contractContext(t).Done():
		t.Fatal("source-owned installed revision did not replace unrelated-project UI")
	}
	<-f.reads
	t.Log("host source differs from UI context; installed descendant schedules one 15s check and replaces the UI")
}
