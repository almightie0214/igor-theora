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
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/fileio"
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
	data, err := fileio.ReadFile(filepath.Join(project, ".theora", "data", "run.state"))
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
	data, err := fileio.ReadFile(filepath.Join(root, ".theora", "data", "parent.state"))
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
	if err := writeConfigJSON(filepath.Join(project, ".theora", "data"), "parent.state", parent); err != nil {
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
	for _, key := range []string{"push_failed", "touch_waits", "switch_held", "merge_lock"} {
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
		if err := appendStateLine(&b, key, state[key], time.Now()); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

func appendStateLine(b *strings.Builder, key string, raw json.RawMessage, now time.Time) error {
	if key == "merge_lock" {
		if line := mergeLockLine(raw, now); line != "" {
			b.WriteString(line + "\n")
		}
		return nil
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return err
	}
	value := compact.String()
	if value != "null" && value != "{}" && value != "[]" {
		fmt.Fprintf(b, "%s: %s\n", key, value)
	}
	return nil
}

// mergeLockLine names the merge lock holder and how long it has held it; elapsed is read here, not stored.
func mergeLockLine(raw json.RawMessage, now time.Time) string {
	var lock struct {
		Holder string
		Run    int64
		Since  time.Time
	}
	if len(raw) == 0 || json.Unmarshal(raw, &lock) != nil || lock.Holder == "" {
		return ""
	}
	code := lang.Current()
	label := fmt.Sprintf(lang.Text(code, "병합 잠금: %s"), lock.Holder)
	if lock.Run != 0 {
		label += fmt.Sprintf(" run %d", lock.Run)
	}
	if !lock.Since.IsZero() {
		label += " " + elapsedText(code, max(0, int(now.Sub(lock.Since)/time.Second)))
	}
	return label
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
	facts, err := engineFacts(ctx, source, revision, running, open, metadata)
	if err != nil {
		return line + facts + lang.Text(language, " · main 비교 실패: ") + reasonCell(err.Error())
	}
	return line + facts
}

func engineFacts(ctx context.Context, source json.RawMessage, revision string, running bool, open func(context.Context, string, string) (statusRepository, error), metadata gitMetadata) (string, error) {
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
	return engineFactsFromGit(ctx, repo, project, revision, running, metadata)
}

func engineFactsFromGit(ctx context.Context, repo statusRepository, project, revision string, running bool, metadata gitMetadata) (string, error) {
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
	return facts, nil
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
