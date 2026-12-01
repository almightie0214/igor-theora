package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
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
	for _, key := range []string{"push_failed", "touch_waits", "merge_lock"} {
		if value, ok := local[key]; ok {
			state[key] = value
		}
	}
	keys := make([]string, 0, len(state))
	for key := range state {
		if key != "binary_revision" && key != "parent" && key != "writer_pid" {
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
	language := lang.Current()
	row, err := consoleEngine(ctx, project)
	if err != nil {
		return lang.Text(language, "상태 확인 불가") + ": " + reasonCell(err.Error())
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
	return line
}
