package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
)

func engineRoot() (string, error) {
	home, err := config.HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Dir(home), nil
}

func readEngineState() (map[string]json.RawMessage, error) {
	root, err := engineRoot()
	if err != nil {
		return nil, err
	}
	return readRunState(root)
}

func readRunState(project string) (map[string]json.RawMessage, error) {
	state := make(map[string]json.RawMessage)
	data, err := os.ReadFile(filepath.Join(project, ".theora", "data", "run.state"))
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &state)
	}
	if state == nil {
		state = make(map[string]json.RawMessage)
	}
	return state, err
}

func readParentState() (parentState, error) {
	var state parentState
	root, err := engineRoot()
	if err != nil {
		return state, err
	}
	data, err := os.ReadFile(filepath.Join(root, ".theora", "data", "parent.state"))
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &state)
	}
	return state, err
}

func writeParentState(parent parentState) error {
	project, err := engineRoot()
	if err != nil {
		return err
	}
	dir := filepath.Join(project, ".theora", "data")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "parent-state-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(parent)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(dir, "parent.state")); err != nil {
		return err
	}
	sendChange(project, []string{"run.state"})
	return nil
}

func stateLines(ctx context.Context, project string) (string, error) {
	state, err := readEngineState()
	if err != nil {
		return "", err
	}
	local, err := readRunState(project)
	if err != nil {
		return "", err
	}
	for _, key := range []string{"push_failed", "touch_waits", "local_main_diverged"} {
		if value, ok := local[key]; ok {
			state[key] = value
		}
	}
	keys := make([]string, 0, len(state))
	for key := range state {
		if key != "binary_revision" && key != "parent" && key != "rebuild" && key != "writer_pid" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, key := range keys {
		var compact bytes.Buffer
		if err := json.Compact(&compact, state[key]); err != nil {
			return "", err
		}
		value := compact.String()
		if value != "null" && value != "{}" && value != "[]" {
			fmt.Fprintf(&b, "%s: %s\n", key, value)
		}
	}
	return b.String(), nil
}

func engineLine(ctx context.Context, project string) string {
	return engineLineFromGit(ctx, project, openStatusGit, consoleGitMetadata)
}

func openStatusGit(ctx context.Context, project, branch string) (statusRepository, error) {
	return gitops.Open(ctx, project, branch)
}

func engineLineFromGit(ctx context.Context, project string, open func(context.Context, string, string) (statusRepository, error), metadata gitMetadata) string {
	language := lang.Current()
	row, err := consoleEngineFromGit(ctx, project, engine.BinaryRevision(), metadata)
	if err != nil {
		return lang.Text(language, "엔진: main 비교 실패: ") + reasonCell(err.Error())
	}
	running := row["state"] == "running"
	revision, _ := row["revision"].(string)
	line := lang.Text(language, "엔진: 꺼짐")
	if running {
		line = lang.Text(language, "엔진: 켜짐")
	}
	if revision == "" {
		line += lang.Text(language, " · 바이너리 기록 없음")
	} else if running {
		line += lang.Text(language, " · 바이너리 ") + commitCell(revision)
	} else {
		line += lang.Text(language, " · 마지막 바이너리 ") + commitCell(revision)
	}
	parent, err := readParentState()
	if err != nil {
		return line + lang.Text(language, " · main 비교 실패: ") + reasonCell(err.Error())
	}
	if (!running || revision == "") && parent.Revision == "" {
		return line
	}
	source, _ := row["source_project"].(json.RawMessage)
	facts, err := engineFacts(ctx, source, revision, parent.Revision, running, open, metadata)
	if err != nil {
		return line + facts + lang.Text(language, " · main 비교 실패: ") + reasonCell(err.Error())
	}
	return line + facts
}

func engineFacts(ctx context.Context, source json.RawMessage, revision, parent string, running bool, open func(context.Context, string, string) (statusRepository, error), metadata gitMetadata) (string, error) {
	var project string
	if len(source) > 0 {
		if err := json.Unmarshal(source, &project); err != nil {
			return "", err
		}
	}
	if project == "" {
		return "", nil
	}
	if err := consoleProjectPathError(project); err != nil {
		return "", err
	}
	cfg, err := config.Load(filepath.Join(project, ".theora", "config", "theora.json"))
	if err != nil {
		return "", err
	}
	repo, err := open(ctx, project, cfg.Project.Branch)
	if err != nil {
		return "", err
	}
	return engineFactsFromGit(ctx, repo, project, revision, parent, running, metadata)
}

func engineFactsFromGit(ctx context.Context, repo statusRepository, project, revision, parent string, running bool, metadata gitMetadata) (string, error) {
	head, err := repo.IntegrationHead(ctx)
	if err != nil {
		return "", err
	}
	facts := ""
	if running && revision != "" {
		facts, err = binaryComparison(ctx, repo, project, revision, head, metadata)
		if err != nil {
			return "", err
		}
	}
	tail, err := parentCodeTail(ctx, repo, project, parent, head, metadata)
	return facts + tail, err
}

func binaryComparison(ctx context.Context, repo statusRepository, project, revision, head string, metadata gitMetadata) (string, error) {
	language := lang.Current()
	if revision == head {
		return " = main", nil
	}
	ancestor, err := statusAncestor(ctx, repo, project, revision, head, metadata)
	if err != nil {
		return "", err
	}
	if !ancestor {
		return lang.Text(language, " · main의 조상이 아님"), nil
	}
	count, err := metadata(ctx, project, "rev-list", "--count", revision+".."+head)
	if err != nil {
		return "", err
	}
	changed, err := repo.BuildChanged(ctx, revision, head)
	if err != nil {
		return "", err
	}
	change := lang.Text(language, "없음")
	if changed {
		change = lang.Text(language, "있음")
	}
	return fmt.Sprintf(lang.Text(language, " · main보다 %s commit 뒤, 빌드 대상 변경 %s"), strings.TrimSpace(string(count)), change), nil
}

func statusAncestor(ctx context.Context, repo statusRepository, project, revision, head string, metadata gitMetadata) (bool, error) {
	exists, err := repo.CommitExists(ctx, revision)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, fmt.Errorf(lang.Text(lang.Current(), "commit %q 없음"), revision)
	}
	_, err = metadata(ctx, project, "merge-base", "--is-ancestor", revision, head)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

func parentCodeTail(ctx context.Context, repo statusRepository, project, revision, head string, metadata gitMetadata) (string, error) {
	if revision == "" || revision == head {
		return "", nil
	}
	ancestor, err := statusAncestor(ctx, repo, project, revision, head, metadata)
	if err != nil || !ancestor {
		return "", err
	}
	paths, err := metadata(ctx, project, "diff", "--name-only", "--no-ext-diff", "--no-textconv", revision, head, "--", "cmd/theora/parent*.go", ":(exclude)*_test.go")
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return fmt.Sprintf(lang.Text(lang.Current(), " · 부모 %s 코드 바뀜 → run 재시작 필요"), commitCell(revision)), nil
}
