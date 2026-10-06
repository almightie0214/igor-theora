package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gitops"
)

func cliRevision() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				return setting.Value
			}
		}
	}
	return ""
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

func writeParentState(project string, parent parentState) error {
	state, err := readRunState(project)
	if err != nil {
		return err
	}
	state["parent"], err = json.Marshal(parent)
	if err != nil {
		return err
	}
	data, err := json.Marshal(state)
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
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, "run.state"))
}

func stateLines(ctx context.Context, project string) (string, error) {
	state, err := readRunState(project)
	if err != nil {
		return "", err
	}
	keys := make([]string, 0, len(state))
	for key, value := range state {
		if string(value) != "null" {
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
		fmt.Fprintf(&b, "%s: %s\n", key, compact.String())
	}
	var parent parentState
	if json.Unmarshal(state["parent"], &parent) == nil && parent.Revision != "" {
		cfg, err := config.Load(filepath.Join(project, ".theora", "config", "theora.json"))
		if err != nil {
			return "", err
		}
		repo, err := gitops.Open(ctx, project, cfg.Project.Branch)
		if err != nil {
			return "", err
		}
		head, err := repo.Head(ctx)
		if err != nil {
			return "", err
		}
		if parent.Revision != head {
			b.WriteString("부모 바이너리 revision ≠ head\n")
		}
	}
	return b.String(), nil
}
