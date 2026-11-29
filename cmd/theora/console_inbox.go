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
	"path/filepath"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleInboxWriteRoutes() []consoleRoute {
	return []consoleRoute{consolePostRoute("/inbox/dismiss", false, true, consoleRouteBody{media: "application/json", limit: 16 * 1024 * 1024},
		func(c *consoleControl, _ context.Context, _ string, data []byte, target consoleTarget) (consoleRow, int, error) {
			return c.inboxDismiss(data, target)
		})}
}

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

func consoleInboxOccurrence(ctx context.Context, s *store.Store, n consoleRow) (any, error) {
	if n["kind"] != "blocked" {
		return n["at"], nil
	}
	goal, _ := n["goal"].(string)
	task, _ := n["task"].(string)
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: goal, ID: task}, nil)
	if err != nil {
		return nil, err
	}
	if len(runs) == 0 {
		return int64(0), nil
	}
	return runs[len(runs)-1].ID, nil
}

func consoleInboxRead(project string) ([]string, error) {
	consoleInboxFile.Lock()
	data, err := fileio.ReadFile(consoleInboxPath(project))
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
	path := consoleInboxPath(project)
	consoleInboxFile.Lock()
	defer consoleInboxFile.Unlock()
	return writeConfigJSON(filepath.Dir(path), filepath.Base(path), keys)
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

func consoleActionInbox(ctx context.Context, s *store.Store, d *consoleData, closed map[string]bool) error {
	consoleQuestionInbox(d, closed)
	if err := consoleCycleInbox(ctx, s, d); err != nil {
		return err
	}
	code := lang.Current()
	ready, err := s.DesignReady(ctx)
	if err != nil {
		return err
	}
	for _, draft := range ready {
		id := fmt.Sprintf("%d/%s", draft.ChatID, draft.ID)
		d.Inbox = append(d.Inbox, consoleRow{
			"kind": "design_ready", "id": id, "chat": draft.ChatID, "draft": draft.ID, "revision": draft.Revision,
			"title": draft.ChatTitle, "text": fmt.Sprintf(lang.Text(code, "대화 %s에서 등록 준비가 된 설계가 있습니다."), draft.ChatTitle),
			"key": fmt.Sprintf("design-ready:%s:r%d", id, draft.Revision),
		})
	}
	asks, err := s.DesignAsks(ctx)
	if err != nil {
		return err
	}
	for _, ask := range asks {
		id := fmt.Sprintf("%d/%d", ask.ChatID, ask.TurnID)
		text := lang.Text(code, "대화 %s에서 초안 작성 여부를 묻고 있습니다.")
		if ask.Kind == "revise" {
			text = lang.Text(code, "대화 %s에서 초안 수정 여부를 묻고 있습니다.")
		}
		d.Inbox = append(d.Inbox, consoleRow{
			"kind": "design_ask", "id": id, "chat": ask.ChatID, "source_turn_id": ask.TurnID,
			"ask": ask.Kind, "title": ask.ChatTitle, "text": fmt.Sprintf(text, ask.ChatTitle),
			"key": "design-ask:" + id,
		})
	}
	stalled, err := s.DesignStalled(ctx)
	if err != nil {
		return err
	}
	for _, draft := range stalled {
		id := fmt.Sprintf("%d/%d", draft.ChatID, draft.TurnID)
		d.Inbox = append(d.Inbox, consoleRow{
			"kind": "design_stalled", "id": id, "chat": draft.ChatID, "revision": draft.Revision, "at": draft.AnsweredAt,
			"title": draft.ChatTitle,
			"text":  fmt.Sprintf(lang.Text(code, "대화 %s의 설계 검토 r%d에서 같은 지적이 두 번 연달아 해결되지 않아(%s) 자동 수정을 멈췄습니다."), draft.ChatTitle, draft.Revision, strings.Join(draft.Chains, ", ")),
			"key":   "design-stalled:" + id,
		})
	}
	return nil
}

func consoleTaskQuestions(row consoleRow, questions []store.HumanQuestion) {
	rows := []consoleRow{}
	for _, question := range questions {
		rows = append(rows, consoleRow{
			"seq": question.Seq, "run": question.RunID, "summary": question.Summary,
			"instruction": question.Instruction, "reason": question.Reason, "at": question.At,
		})
	}
	row["human_questions"] = rows
}
