package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

const telegramAssistantInstructions = "이 메시지에 '승인', '항상' 또는 '거부'로 답장하세요"
const telegramAssistantConsole = "🔐 비서 승인 요청이 길어 콘솔에서 결정하세요"

func telegramAssistantText(t store.DesignTurn, header, footer string) string {
	text := t.DisplayAnswer()
	if text == "" {
		text = t.Error
	}
	text = header + text
	if len([]rune(text+footer)) > 4000 {
		footer = lang.Text(lang.Current(), "… 전체는 콘솔 대화 화면") + footer
		text = string([]rune(text)[:4000-len([]rune(footer))])
	}
	return text + footer
}

func telegramHandoverNotice(ctx context.Context, s *store.Store, task graph.Task, closed bool) ([]telegramNotice, error) {
	code := lang.Current()
	if closed {
		return nil, nil
	}
	run, err := engine.TaskHandover(ctx, s, task)
	if err != nil || run == 0 {
		return nil, err
	}
	key := fmt.Sprintf("handover:%s/%s:%d", task.GoalID, task.ID, run)
	turn, err := s.HandoverTurn(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil || !turn.Complete() {
		return nil, err
	}
	header := fmt.Sprintf(lang.Text(code, "🧭 T-%d | %s 비서 분석\n"), task.Seq, task.Title)
	footer := lang.Text(code, "\n이 메시지에 답장하면 이 대화로 이어집니다")
	text := telegramAssistantText(turn, header, footer)
	return []telegramNotice{{key: "handover-sent:" + strings.TrimPrefix(key, "handover:"), text: text, task: graph.TaskRef{GoalID: task.GoalID, ID: task.ID}}}, nil
}

func telegramHandoverCurrent(ctx context.Context, s *store.Store, n telegramNotice) (bool, error) {
	task, err := s.Task(ctx, n.task)
	if err != nil {
		return false, err
	}
	notices, err := telegramHandoverNotice(ctx, s, task, false)
	return len(notices) == 1 && notices[0].key == n.key, err
}

func (b *telegramBot) assistantChatReply(ctx context.Context, s *store.Store, project string, m *telegramMessage, at time.Time) (string, bool) {
	code := lang.Current()
	if m.Reply == nil {
		return "", false
	}
	b.chatMu.Lock()
	defer b.chatMu.Unlock()
	id, found, err := s.TelegramAssistantChat(ctx, m.Chat.ID, m.Reply.ID)
	if err != nil {
		return lang.Text(code, "대화 조회 실패"), true
	}
	if !found {
		return "", false
	}
	if id == 0 {
		return lang.Text(code, "이 대화는 삭제되었습니다"), true
	}
	model, _, err := (&consoleControl{home: project}).designInputModel(ctx, nil, s, id)
	if errors.Is(err, sql.ErrNoRows) {
		return lang.Text(code, "이 대화는 삭제되었습니다"), true
	}
	if err != nil {
		return lang.Text(code, "비서 모델을 확인하지 못했습니다"), true
	}
	_, err = s.AcceptAssistantTelegram(ctx, m.Chat.ID, m.ID, b.clean(m.Text), model, "", nil, at, id)
	if errors.Is(err, sql.ErrNoRows) {
		return lang.Text(code, "이 대화는 삭제되었습니다"), true
	}
	if err != nil {
		return lang.Text(code, "비서에게 전달하지 못했습니다"), true
	}
	connectProjectWake(project, b.wake)
	b.signals.publish(1)
	return "", true
}

func (b *telegramBot) assistantRequest(ctx context.Context, s *store.Store, m *telegramMessage, at time.Time) (string, bool) {
	code := lang.Current()
	if m.Reply != nil || (strings.HasPrefix(m.Text, "/") && m.Text != "/compact") {
		return "", false
	}
	b.chatMu.Lock()
	defer b.chatMu.Unlock()
	id, defaults, err := b.chat(ctx, s, at)
	if err != nil {
		return lang.Text(code, "비서에게 전달하지 못했습니다"), true
	}
	model, _, err := (&consoleControl{home: b.project}).designInputModel(ctx, nil, s, id)
	if err != nil {
		return lang.Text(code, "비서 모델을 확인하지 못했습니다"), true
	}
	if _, err := s.AcceptAssistantTelegram(ctx, m.Chat.ID, m.ID, b.clean(m.Text), model, defaults.Mode, defaults.Folders, at); err != nil {
		return lang.Text(code, "비서에게 전달하지 못했습니다"), true
	}
	connectProjectWake(b.project, b.wake)
	b.signals.publish(1)
	return "", true
}

// chat requires chatMu from defaults lookup through the caller's input admission.
func (b *telegramBot) chat(ctx context.Context, s *store.Store, at time.Time) (int64, *config.Assistant, error) {
	cfg, err := config.Load(projectConfigPath(b.project))
	if err != nil {
		return 0, nil, err
	}
	defaults := cfg.Assistant
	if defaults == nil {
		defaults = config.DefaultAssistant()
	}
	id, err := s.TelegramChat(ctx, defaults.Mode, defaults.Folders, at)
	return id, defaults, err
}

func (b *telegramBot) resetChat(ctx context.Context, s *store.Store, at time.Time) string {
	code := lang.Current()
	b.chatMu.Lock()
	defer b.chatMu.Unlock()
	id, _, err := b.chat(ctx, s, at)
	if err == nil {
		err = s.ResetDesignChat(ctx, id, at)
	}
	if err != nil {
		return lang.Text(code, "대화 문맥을 초기화하지 못했습니다")
	}
	connectProjectWake(b.project, b.wake)
	b.signals.publish(1)
	return lang.Text(code, "대화 문맥을 초기화했습니다")
}

func (b *telegramBot) assistantReply(ctx context.Context, s *store.Store, project string, m *telegramMessage) (string, bool) {
	code := lang.Current()
	if m.Reply == nil {
		return "", false
	}
	run, seq, found, err := s.TelegramAssistantAsk(ctx, m.Chat.ID, m.Reply.ID)
	if err != nil {
		return lang.Text(code, "비서 승인 요청 조회 실패"), true
	}
	if !found {
		return "", false
	}
	state, err := s.AssistantAskState(ctx, run, seq)
	if err != nil {
		return lang.Text(code, "비서 승인 요청 조회 실패"), true
	}
	switch state {
	case "closed":
		return lang.Text(code, "만료됨"), true
	case "decided":
		return lang.Text(code, "이미 처리됨"), true
	}
	if !telegramCardText(m.Reply.Text, "🔐 비서 승인 요청", true) ||
		!(telegramCardText(m.Reply.Text, telegramAssistantInstructions, false) || telegramCardText(m.Reply.Text, telegramRunInstructions, false)) {
		return lang.Text(code, "콘솔에서 결정하세요"), true
	}
	decision := telegramDecision(m.Text)
	if decision == "" {
		return lang.Text(code, "끝줄의 선택지로 답장하세요"), true
	}
	return b.assistantRecordDecision(ctx, s, project, m, run, seq, decision), true
}

func (b *telegramBot) assistantRecordDecision(ctx context.Context, s *store.Store, project string, m *telegramMessage, run, seq int64, decision string) string {
	code := lang.Current()
	ask, err := s.DecideAssistantAsk(ctx, run, seq, decision, "human", time.Now())
	switch {
	case errors.Is(err, store.ErrAssistantAskDecided):
		return lang.Text(code, "이미 처리됨")
	case errors.Is(err, store.ErrAssistantAskExpired):
		return lang.Text(code, "만료됨")
	case err != nil:
		return lang.Text(code, "비서 결정 저장 실패")
	}
	connectProjectWake(project, b.wake)
	b.signals.publish(1)
	if decision == "always" {
		r := ask.Rule
		err = config.AddAssistantRule(settingsPath(), config.AssistantRule{Kind: r.Kind, Target: r.Target, Outside: r.Outside, Action: r.Action})
		if err != nil {
			return lang.Text(code, "허용했지만 규칙 저장 실패")
		}
	}
	return fmt.Sprintf(lang.Text(code, "비서 %s을 기록했습니다"), m.Text)
}

func telegramAssistantCard(a store.AssistantAsk) string {
	code := lang.Current()
	kind := a.Kind
	if a.Outside {
		kind += lang.Text(code, " (샌드박스 밖)")
	}
	text := lang.Text(code, "🔐 비서 승인 요청") + "\n" + kind + "\n"
	switch a.Kind {
	case "run":
		argv, _ := json.Marshal(a.Argv)
		text += fmt.Sprintf("argv: %s\ncwd: %s", argv, a.Cwd)
	case "send":
		text += a.Tool + lang.Text(code, "\n인자: ") + a.Input
	case "write":
		op := map[string]string{"write_file": lang.Text(code, "만들기"), "edit_file": lang.Text(code, "고치기"), "delete_file": lang.Text(code, "지우기")}[a.Tool]
		if a.Tool == "write_file" && a.Exists {
			op = lang.Text(code, "덮어쓰기")
		}
		text += fmt.Sprintf(lang.Text(code, "%s\n%s\n%d 바이트"), op, a.Path, a.Bytes)
		if a.Tool == "edit_file" {
			text += "\nold: " + a.Old + "\nnew: " + a.New
		} else {
			text += "\n" + a.Preview
		}
	}
	text += lang.Text(code, "\n이유: ") + a.Reason
	instructions := telegramRunInstructions
	if a.Rule != nil {
		rule, _ := json.Marshal(a.Rule)
		text += lang.Text(code, "\n항상 허용 규칙: ") + string(rule) + lang.Text(code, "\n웹에서 내용을 받는 명령은 항상 허용하지 마세요")
		instructions = telegramAssistantInstructions
	}
	text += "\n" + lang.Text(code, instructions)
	if len([]rune(text)) > 4000 {
		return lang.Text(code, telegramAssistantConsole)
	}
	return text
}

func telegramAssistantNotices(ctx context.Context, s *store.Store, chat int64, now time.Time) ([]telegramNotice, error) {
	code := lang.Current()
	turns, err := s.AssistantTelegramTurns(ctx, chat)
	if err != nil {
		return nil, err
	}
	var notices []telegramNotice
	for _, t := range turns {
		text := telegramAssistantText(t, "", "")
		notices = append(notices, telegramNotice{key: fmt.Sprintf("assistant-out:%d", t.ID), text: text})
	}
	asks, err := s.PendingAssistantAsks(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range asks {
		notices = append(notices, telegramNotice{key: fmt.Sprintf("assistant-ask:%d:%d", a.RunID, a.Seq), text: telegramAssistantCard(a)})
	}
	events, err := s.AssistantBlockedEvents(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range events {
		var note struct {
			Blocked struct{ Source string } `json:"assistant_blocked"`
		}
		if err := json.Unmarshal([]byte(e.Payload), &note); err != nil {
			return nil, err
		}
		notices = append(notices, telegramNotice{key: fmt.Sprintf("assistant-blocked:%d:%d", e.RunID, e.Seq), text: lang.Text(code, "⚠ 비서가 주입 의심 내용을 표시해 넘겼습니다: ") + note.Blocked.Source})
	}
	return notices, nil
}
