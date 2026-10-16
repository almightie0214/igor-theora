package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

var (
	consoleInboxDismissing sync.Mutex // Serialize the snapshot-to-write decision.
	consoleInboxFile       sync.Mutex // Windows reads must not overlap file replacement.
)

func consoleInboxPath(project string) string {
	return filepath.Join(project, ".theora", "data", "inbox-dismissed.json")
}

// A key names one occurrence rather than the time of the latest Task edit.
func consoleInboxKey(n consoleRow, occurrence any) string {
	if key, ok := n["key"].(string); ok && key != "" {
		return key
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%v\x00%v\x00%v\x00%v\x00%v\x00%v\x00%v", n["kind"], n["id"], n["goal"], n["task"], n["run"], n["text"], occurrence)))
	return hex.EncodeToString(sum[:8])
}

// Maestro runs supervise a stop; only Task-work runs make the stop new.
func consoleInboxOccurrence(ctx context.Context, s *store.Store, n consoleRow) (any, error) {
	if n["kind"] != "blocked" && n["kind"] != "needs_input" {
		return n["at"], nil
	}
	goal, _ := n["goal"].(string)
	task, _ := n["task"].(string)
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: goal, ID: task}, nil)
	if err != nil {
		return nil, err
	}
	last := int64(0)
	for _, run := range runs {
		if run.Stage != "maestro" {
			last = run.ID
		}
	}
	return last, nil
}

// Questions and blocked reasons become human work only after coordination ends.
func consoleInboxHandover(ctx context.Context, s *store.Store, d *consoleData) error {
	shown := d.Inbox[:0]
	for _, n := range d.Inbox {
		if n["kind"] == "blocked" || n["kind"] == "needs_input" {
			task, err := s.Task(ctx, graph.TaskRef{GoalID: n["goal"].(string), ID: n["task"].(string)})
			if err != nil {
				return err
			}
			handed, err := engine.TaskHandedOver(ctx, s, task)
			if err != nil {
				return err
			}
			if !handed {
				continue
			}
		}
		shown = append(shown, n)
	}
	d.Inbox = shown
	return nil
}

func consoleInboxRead(project string) ([]string, error) {
	consoleInboxFile.Lock()
	data, err := os.ReadFile(consoleInboxPath(project))
	consoleInboxFile.Unlock()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var keys []string
	if json.Unmarshal(data, &keys) != nil {
		slog.Warn("ignore invalid inbox dismiss list", "file", consoleInboxPath(project))
		return nil, nil
	}
	return keys, nil
}

func consoleInboxWrite(project string, keys []string) error {
	data, _ := json.Marshal(keys)
	path := consoleInboxPath(project)
	temp := path + ".tmp"
	consoleInboxFile.Lock()
	defer consoleInboxFile.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}

func consoleInboxHide(ctx context.Context, s *store.Store, d *consoleData, project string) error {
	keys, err := consoleInboxRead(project)
	if err != nil {
		return err
	}
	hidden := map[string]bool{}
	for _, key := range keys {
		hidden[key] = true
	}
	shown := d.Inbox[:0]
	for _, n := range d.Inbox {
		occurrence, err := consoleInboxOccurrence(ctx, s, n)
		if err != nil {
			return err
		}
		key := consoleInboxKey(n, occurrence)
		n["key"] = key
		if hidden[key] {
			d.dismissed = append(d.dismissed, key)
			continue
		}
		shown = append(shown, n)
	}
	d.Inbox = shown
	return nil
}

func (c *consoleControl) inboxDismiss(ctx context.Context, data []byte, s *store.Store) (consoleRow, int, error) {
	var input struct {
		Keys []string `json:"keys"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if len(input.Keys) == 0 {
		return nil, 400, errors.New("keys required")
	}
	consoleInboxDismissing.Lock()
	defer consoleInboxDismissing.Unlock()
	d, err := consoleSnapshot(ctx, s, c.project)
	if err != nil {
		return nil, 500, err
	}
	shown := map[string]bool{}
	for _, n := range d.Inbox {
		shown[n["key"].(string)] = true
	}
	keys := append([]string{}, d.dismissed...)
	for _, key := range input.Keys {
		if shown[key] {
			keys = append(keys, key)
			delete(shown, key)
		}
	}
	if err := consoleInboxWrite(c.project, keys); err != nil {
		return nil, 500, err
	}
	return consoleRow{"dismissed": len(keys)}, 200, nil
}
