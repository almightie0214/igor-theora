package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type parentRestartRequired struct{}

func (parentRestartRequired) Error() string {
	return lang.Text(lang.Current(), "엔진을 다시 켜야 합니다")
}

func writeChildControl(ctx context.Context, project string, a arguments) (code int, err error) {
	if a.until != "" {
		return 2, errors.New(lang.Text(lang.Current(), "--until은 제거되었습니다. start [goal[/task]]을 사용하세요"))
	}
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
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return 1, err
	}
	if control.Contract > executionChildContract {
		return 1, fmt.Errorf(lang.Text(lang.Current(), "자식이 실행 계약 %d을 지원하지 않습니다"), control.Contract)
	}
	if control.Contract == 0 && executionActivationReady {
		generation, failure := activateParentExecution(ctx, project, s)
		if failure != nil {
			return 1, failure
		}
		err = selectExecutionColdStart(ctx, s, a, generation)
	} else {
		err = writeExecutionColdStart(ctx, s, a)
	}
	if err != nil {
		return 1, err
	}
	if err := os.Remove(runtimePath(project, "halt")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return 1, err
	}
	return 0, nil
}

func coldChildControl(ctx context.Context, project string, a arguments, opts parentOptions) (code int, err error) {
	release, err := lockExecutionControl(ctx, project)
	if err != nil {
		return 1, err
	}
	defer func() {
		err = errors.Join(err, release())
		if err != nil && code == 0 {
			code = 1
		}
	}()
	path := filepath.Join(project, ".theora", "data", "run.lock")
	lock, err := acquireLock(path)
	if err != nil {
		return 1, err
	}
	defer func() {
		err = errors.Join(err, lock.Close(), os.Remove(path))
		if err != nil && code == 0 {
			code = 1
		}
	}()
	if _, err = fmt.Fprint(lock, os.Getpid()); err != nil {
		return 1, err
	}
	if err = checkParentUIExecution(ctx, project, opts); err != nil {
		return 1, err
	}
	state, err := readRunState(project)
	if err != nil {
		return 1, err
	}
	done, err := childColdDone(state)
	if err != nil {
		return 1, err
	}
	if done == a.coldStart {
		return 0, nil
	}
	if code, err = writeChildControl(ctx, project, a); err != nil {
		return code, err
	}
	state["cold_done"], _ = json.Marshal(a.coldStart)
	delete(state, "parent")
	err = writeChildState(project, state)
	return resultCode(err), err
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
	dir := filepath.Join(project, ".theora", "data")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "child-state-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(state)
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err = os.Rename(file.Name(), filepath.Join(dir, "run.state")); err != nil {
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
