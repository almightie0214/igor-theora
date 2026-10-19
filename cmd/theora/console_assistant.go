package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

func assistantEnabled(project string) (bool, error) {
	cfg, err := config.Load(filepath.Join(project, ".theora", "config", "theora.json"))
	return err == nil && cfg.Assistant != nil, err
}

func assistantNav(project, name string, data []byte) ([]byte, error) {
	if name != "index.html" {
		return data, nil
	}
	cfg, err := config.Load(filepath.Join(project, ".theora", "config", "theora.json"))
	if err != nil {
		return nil, err
	}
	label := "비서"
	if cfg.Assistant != nil && cfg.Assistant.Name != "" {
		label = cfg.Assistant.Name
	}
	text, rendered := string(data), ""
	for {
		before, rest, found := strings.Cut(text, "<!--assistant-nav-->")
		rendered += before
		if !found {
			break
		}
		nav, after, _ := strings.Cut(rest, "<!--/assistant-nav-->")
		if cfg.Assistant != nil {
			nav = strings.ReplaceAll(nav, "비서", html.EscapeString(label))
			rendered += strings.ReplaceAll(nav, "data-assistant hidden", "data-assistant")
		}
		text = after
	}
	return []byte(rendered), nil
}

func consoleAssistantAPI(r *http.Request, s *store.Store, project string) (any, error, int) {
	enabled, err := assistantEnabled(project)
	if err != nil {
		return nil, err, 500
	}
	if !enabled {
		return nil, errors.New("콘솔 설정에서 비서를 켜세요"), 409
	}
	id, err := s.AssistantChat(r.Context(), time.Now())
	if err != nil {
		return nil, err, 500
	}
	detail, err, code := consoleDesignChat(r, s, id)
	if err != nil {
		return nil, err, code
	}
	for _, row := range detail["turns"].([]consoleRow) {
		if err := assistantTurnFields(r.Context(), s, project, row, time.Now()); err != nil {
			return nil, err, 500
		}
	}
	designDetailModel(detail, project)
	detail["assistant"] = true
	return detail, nil, 200
}

func assistantTurnFields(ctx context.Context, s *store.Store, project string, row consoleRow, now time.Time) error {
	run := row["run_id"].(int64)
	events, err := s.Events(ctx, run)
	if err != nil {
		return err
	}
	active, err := s.AssistantRunActive(ctx, run)
	if err != nil {
		return err
	}
	return assistantTurnNotes(events, active, now, row, project)
}

func assistantTurnNotes(events []store.Event, active bool, now time.Time, row consoleRow, project string) error {
	run := row["run_id"].(int64)
	asks, blocked := []consoleRow{}, []json.RawMessage{}
	decisions := map[int64]string{}
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			Ask      *store.AssistantAsk `json:"assistant_ask"`
			Decision *struct {
				Seq      int64  `json:"seq"`
				Decision string `json:"decision"`
			} `json:"assistant_decision"`
			Blocked json.RawMessage `json:"assistant_blocked"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			return err
		}
		if note.Ask != nil {
			asks = append(asks, consoleRow{"run": run, "request": note.Ask})
		}
		if note.Decision != nil {
			decisions[note.Decision.Seq] = note.Decision.Decision
		}
		if len(note.Blocked) > 0 {
			blocked = append(blocked, note.Blocked)
		}
	}
	for _, ask := range asks {
		request := ask["request"].(*store.AssistantAsk)
		status := decisions[request.Seq]
		if status == "" {
			status = "pending"
			if !active || !now.Before(request.At.Add(10*time.Minute)) {
				status = "expired"
			}
		}
		ask["status"] = status
	}
	row["asks"], row["blocked"] = asks, blocked
	if active || row["answer"] == "" && row["error"] == "" {
		return nil
	}
	files, err := assistantTurnFiles(project, row["id"].(int64))
	if os.IsNotExist(err) {
		return nil
	}
	row["undo"] = files
	return err
}

func assistantTurnFiles(project string, turn int64) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(project, ".theora", "assistant", "undo", strconv.FormatInt(turn, 10), "index.json"))
	if err != nil {
		return nil, err
	}
	var entries []struct{ Path string }
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	files := []string{}
	for _, entry := range entries {
		files = append(files, entry.Path)
	}
	return files, nil
}

func (c *consoleControl) assistantDecide(ctx context.Context, data []byte, s *store.Store) (consoleRow, int, error) {
	var in struct {
		Run      int64  `json:"run"`
		Seq      int64  `json:"seq"`
		Decision string `json:"decision"`
	}
	if err := decodeConsole(data, &in); err != nil {
		return nil, 400, err
	}
	if in.Run <= 0 || in.Seq <= 0 || (in.Decision != "allow" && in.Decision != "deny" && in.Decision != "always") {
		return nil, 400, errors.New("run, seq, decision을 확인하세요")
	}
	ask, err := s.DecideAssistantAsk(ctx, in.Run, in.Seq, in.Decision, "human", c.now())
	switch {
	case errors.Is(err, store.ErrAssistantAskDecided):
		return nil, 409, err
	case errors.Is(err, store.ErrAssistantAskExpired):
		return nil, 410, err
	case err != nil:
		return nil, 400, err
	}
	result := consoleRow{"decision": in.Decision}
	if in.Decision == "always" {
		rule := ask.Rule
		err := config.AddAssistantRule(filepath.Join(c.project, ".theora", "config", "theora.json"), config.AssistantRule{Kind: rule.Kind, Target: rule.Target, Outside: rule.Outside, Action: rule.Action})
		if err != nil {
			result["warning"] = fmt.Sprintf("허용했지만 규칙 저장 실패: %s", err)
		}
	}
	connectProjectWake(c.project, c.wake)
	return result, 200, nil
}

func (c *consoleControl) assistantUndo(ctx context.Context, data []byte, s *store.Store) (consoleRow, int, error) {
	var in struct {
		Turn int64 `json:"turn"`
	}
	if err := decodeConsole(data, &in); err != nil {
		return nil, 400, err
	}
	if in.Turn <= 0 {
		return nil, 400, errors.New("turn을 확인하세요")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	chat, err := s.AssistantChat(ctx, c.now())
	if err != nil {
		return nil, 500, err
	}
	_, turns, err := s.DesignChat(ctx, chat)
	if err != nil {
		return nil, 500, err
	}
	found := false
	for _, turn := range turns {
		if turn.ID == in.Turn {
			found = turn.Complete()
		}
	}
	if !found {
		return nil, 404, errors.New("되돌릴 턴이 없습니다")
	}
	files, err := assistantTurnFiles(c.project, in.Turn)
	if os.IsNotExist(err) {
		return nil, 404, errors.New("되돌릴 파일이 없습니다")
	}
	if err != nil {
		return nil, 500, err
	}
	skipped, err := engine.RestoreAssistantTurn(c.project, in.Turn)
	if err != nil {
		return nil, 500, err
	}
	restored := []string{}
	for _, file := range files {
		if !slices.Contains(skipped, file) {
			restored = append(restored, file)
		}
	}
	return consoleRow{"restored": restored, "skipped": skipped}, 200, nil
}
