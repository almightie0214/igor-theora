package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

var (
	consoleInboxDismissing sync.Mutex // Serialize the key file read-modify-write.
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

func (c *consoleControl) inboxDismiss(data []byte, target consoleTarget) (consoleRow, int, error) {
	var input struct {
		Keys []string `json:"keys"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if len(input.Keys) == 0 {
		return nil, 400, errors.New("keys required")
	}
	for _, key := range input.Keys {
		if len(key) == 0 || len(key) > 256 {
			return nil, 400, errors.New("keys must be 1–256 bytes")
		}
	}
	consoleInboxDismissing.Lock()
	defer consoleInboxDismissing.Unlock()
	keys, err := consoleInboxRead(target.Path)
	if err != nil {
		return nil, 500, err
	}
	hidden := map[string]bool{}
	for _, key := range keys {
		hidden[key] = true
	}
	before := len(keys)
	for _, key := range input.Keys {
		if !hidden[key] {
			keys = append(keys, key)
			hidden[key] = true
		}
	}
	if len(keys) > before {
		if err := consoleInboxWrite(target.Path, keys); err != nil {
			return nil, 500, err
		}
		c.signals.change(target.Path, []string{"inbox.hidden"})
	}
	return consoleRow{"dismissed": len(keys)}, 200, nil
}

func consoleActionInbox(ctx context.Context, s *store.Store, d *consoleData, tasks []graph.Task, closed map[string]bool) error {
	notices, err := s.HumanMaestroNotices(ctx, "")
	if err != nil {
		return err
	}
	if err := consoleMaestroInbox(ctx, s, d, notices, closed); err != nil {
		return err
	}
	if err := consoleRunRequestInbox(ctx, s, d, tasks, closed); err != nil {
		return err
	}
	if err := consoleHandoverInbox(ctx, s, d, tasks, closed); err != nil {
		return err
	}
	if err := consoleLandingInbox(ctx, s, d); err != nil {
		return err
	}
	ready, err := s.DesignReady(ctx)
	if err != nil {
		return err
	}
	for _, draft := range ready {
		id := fmt.Sprintf("%d/%s", draft.ChatID, draft.ID)
		d.Inbox = append(d.Inbox, consoleRow{
			"kind": "design_ready", "id": id, "chat": draft.ChatID, "goal": draft.ID, "revision": draft.Revision,
			"title": draft.ChatTitle, "text": fmt.Sprintf(lang.Text(lang.Current(), "대화 %s에서 등록 준비가 된 설계가 있습니다."), draft.ChatTitle),
			"key": fmt.Sprintf("design-ready:%s:r%d", id, draft.Revision),
		})
	}
	return nil
}

func consoleHandoverInbox(ctx context.Context, s *store.Store, d *consoleData, tasks []graph.Task, closed map[string]bool) error {
	for _, task := range tasks {
		if closed[task.GoalID] {
			continue
		}
		run, err := engine.TaskHandover(ctx, s, task)
		if err != nil {
			return err
		}
		if run == 0 {
			continue
		}
		key := fmt.Sprintf("handover:%s/%s:%d", task.GoalID, task.ID, run)
		turn, err := s.HandoverTurn(ctx, key)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if !turn.Complete() {
			continue
		}
		text, at := turn.DisplayAnswer(), turn.AnsweredAt
		if text == "" {
			text = turn.Error
		}
		if at.IsZero() {
			at = turn.CreatedAt
		}
		project, _ := d.Project["path"].(string)
		cfg, err := config.Load(projectConfigPath(project))
		if err != nil {
			return err
		}
		lines := strings.SplitN(text, "\n", 3)
		d.Inbox = append(d.Inbox, consoleRow{
			"assistant_name": config.AssistantDisplayName(cfg.Assistant),
			"kind":           "handover", "chat": turn.ChatID, "goal": task.GoalID, "task": task.ID, "key": key,
			"title": fmt.Sprintf("T-%d | %s", task.Seq, task.Title),
			"text":  strings.Join(lines[:min(2, len(lines))], "\n"), "at": at,
		})
	}
	return nil
}

func runRequestsByTask(ctx context.Context, s *store.Store) (map[string][]store.RunRequest, error) {
	requests, err := s.UndecidedRunRequests(ctx)
	if err != nil {
		return nil, err
	}
	byTask := map[string][]store.RunRequest{}
	for _, request := range requests {
		key := request.Task.GoalID + "/" + request.Task.ID
		byTask[key] = append(byTask[key], request)
	}
	return byTask, nil
}

func consoleRunRequestInbox(ctx context.Context, s *store.Store, d *consoleData, tasks []graph.Task, closed map[string]bool) error {
	byTask, err := runRequestsByTask(ctx, s)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if closed[task.GoalID] {
			continue
		}
		for _, request := range byTask[task.GoalID+"/"+task.ID] {
			argv, _ := json.Marshal(request.Argv)
			d.Inbox = append(d.Inbox, consoleRow{"kind": "run_request", "goal": task.GoalID, "task": task.ID,
				"seq": request.Seq, "key": fmt.Sprintf("request:%s/%s:%d", task.GoalID, task.ID, request.Seq),
				"title": fmt.Sprintf(lang.Text(lang.Current(), "🔧 명령 승인 T-%d | %s"), task.Seq, task.Title), "argv": string(argv), "text": request.Reason})
		}
	}
	return nil
}

func (c *consoleControl) approveRun(ctx context.Context, data []byte, target consoleTarget) (consoleRow, int, error) {
	s := target.Store
	var input struct {
		Goal    string `json:"goal"`
		Task    string `json:"task"`
		Seq     int64  `json:"seq"`
		Approve *bool  `json:"approve"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if input.Goal == "" || input.Task == "" || input.Seq <= 0 || input.Approve == nil {
		return nil, 400, errors.New("goal, task, positive seq and approve required")
	}
	err := s.ApproveRun(ctx, graph.TaskRef{GoalID: input.Goal, ID: input.Task}, input.Seq, *input.Approve, "human")
	switch {
	case errors.Is(err, store.ErrRunRequestDecided):
		return nil, 409, err
	case errors.Is(err, store.ErrRunRequestExpired):
		return nil, 410, err
	case err != nil:
		return nil, 500, err
	}
	c.wakeEngine(target.Path, target.Wake)
	return consoleRow{"seq": input.Seq, "approve": *input.Approve}, 200, nil
}
