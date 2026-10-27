package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type parentRestartRequired struct{}

func (parentRestartRequired) Error() string {
	return lang.Text(lang.Current(), "엔진을 다시 켜야 합니다")
}

func writeChildControl(ctx context.Context, project string, a arguments) (code int, err error) {
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return 1, err
	}
	defer func() {
		err = errors.Join(err, s.Close())
		if err != nil && code == 0 {
			code = 1
		}
	}()
	err = writeExecutionColdStart(ctx, s, a)
	if err != nil {
		return 1, err
	}
	return 0, nil
}

func readBinaryRevision(ctx context.Context, binary string) (string, error) {
	info, err := os.Lstat(binary)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("binary must be a regular file")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "version")
	output := childStderr{out: io.Discard}
	cmd.Stdout, cmd.Stderr = &output, io.Discard
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("read binary revision: %w", err)
	}
	return binaryVersion(string(output.data))
}

func checkChildExecution(_ context.Context, _ string) error {
	root, err := engineRoot()
	if err != nil {
		return err
	}
	parent, err := readParentState()
	if err != nil {
		return err
	}
	if parent.Protocol < 3 || parent.PID <= 0 || !processAlive(parent.PID) {
		state, err := readEngineState()
		if err != nil {
			return err
		}
		state["parent_restart_required"] = json.RawMessage("true")
		delete(state, "parent")
		if err := writeChildState(root, state); err != nil {
			return err
		}
		return parentRestartRequired{}
	}
	return nil
}

// The lock orders cold-start reset with console comparison Goal control.
func lockExecutionControl(ctx context.Context, project string) (func() error, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	release, err := codex.LockFile(ctx, filepath.Join(project, ".theora", "data", "execution-control.lock"))
	if err != nil {
		return nil, fmt.Errorf("execution control is busy; retry /execution: %w", err)
	}
	return release, nil
}

func writeExecutionColdStart(ctx context.Context, s *store.Store, a arguments) error {
	generation, err := s.ResetExecution(ctx)
	if err != nil {
		return err
	}
	return selectExecutionColdStart(ctx, s, a, generation)
}

func selectExecutionColdStart(ctx context.Context, s *store.Store, a arguments, generation int64) error {
	if !a.start {
		return nil
	}
	request := store.ExecutionRequest{Action: "start", Scope: "project", ExpectedGeneration: generation}
	_, err := s.SelectExecution(ctx, request)
	return err
}

func childColdDone(state map[string]json.RawMessage) (int, error) {
	var done int
	if len(state["cold_done"]) == 0 {
		return done, nil
	}
	err := json.Unmarshal(state["cold_done"], &done)
	return done, err
}

func writeChildState(project string, state map[string]json.RawMessage) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode run.state: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Join(project, ".theora", "data")
	path := filepath.Join(dir, "run.state")
	before, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read run.state: %w", err)
	}
	if bytes.Equal(before, data) {
		return nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "child-state-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err = os.Rename(file.Name(), path); err != nil {
		return err
	}
	sendChange(project, []string{"run.state"})
	return nil
}

func addStartupGoal(ctx context.Context, project, binary, head string, code int, stderr []byte) (err error) {
	language := lang.Current()
	if len(stderr) > 8*1024 {
		stderr = stderr[len(stderr)-8*1024:]
	}
	evidence := fmt.Sprintf(lang.Text(language, "교체 자식 시작 실패: binary=%s\nhead=%s\nexit=%d\n\nstderr (마지막 부분):\n%s\n"), binary, head, code, stderr)
	spec := evidence + "\n그 head의 바이너리가 교체 자식으로 시작하지 못한 원인을 고치고 그 실패를 재현하는 테스트를 더한다. 전체 검사는 gate가 한다."
	paths := []string{"core", "cmd/theora", "docs/core", "roles"}
	data, err := json.Marshal(map[string]any{
		"id": "replace-" + head[:12], "title": fmt.Sprintf(lang.Text(language, "교체 바이너리 시작 실패를 고친다 (%s)"), head[:8]),
		"summary": lang.Text(language, "교체 자식의 시작 실패 원인을 수정하고 재현 테스트로 검증한다."), "spec": spec,
		"tasks": []any{map[string]any{"id": "startup-fix", "title": lang.Text(language, "교체 자식 시작 실패 원인을 고친다"), "spec": spec + "\n\n리뷰 전 필수 검사: 구현자가 더한 재현 테스트의 go test 명령을 실행한다. build·vet·전체 검사는 gate가 하며 작업 루트에 실행 파일을 만들지 않는다. 읽을 DESIGN 절: §15.1·§15.2·§15.4·§5.2.", "touches": paths, "allowed": paths,
			"brief": map[string]string{"why": "교체 실패에도 엔진이 계속 돌며 내부에서 원인을 고쳐야 한다.", "what": "실패 head의 시작 오류를 고치고 재현 테스트를 더한다.", "how": "실패 증거로 원인을 찾아 수정하고 재현 테스트와 gate·독립 리뷰를 거친다."}}}})
	if err != nil {
		return fmt.Errorf("encode startup Goal: %w", err)
	}
	goal, tasks, edges, err := graph.ParseGoalSpec(data)
	if err != nil {
		return fmt.Errorf("validate startup Goal: %w", err)
	}
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return fmt.Errorf("open startup Goal store: %w", err)
	}
	defer func() {
		if closeErr := s.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close startup Goal store: %w", closeErr))
		}
	}()
	if _, err := s.Goal(ctx, goal.ID); err == nil {
		return nil
	} else if !errors.Is(err, store.ErrGoalNotFound) {
		return fmt.Errorf("find startup Goal: %w", err)
	}
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		return fmt.Errorf("add startup Goal: %w", err)
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return fmt.Errorf("read startup Goal execution: %w", err)
	}
	_, err = s.SelectExecution(ctx, store.ExecutionRequest{Scope: "goal", Action: "start", Target: goal.ID, ExpectedGeneration: control.Generation})
	if err != nil {
		return fmt.Errorf("select startup Goal execution: %w", err)
	}
	return nil
}
