package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

const telegramAssistantInstructions = "이 메시지에 '승인', '항상' 또는 '거부'로 답장하세요"
const telegramAssistantConsole = "🔐 %s 승인 요청이 길어 콘솔에서 결정하세요"

func telegramAssistantName(project string) (string, error) {
	cfg, err := config.Load(projectConfigPath(project))
	if err != nil {
		return "", err
	}
	return config.AssistantDisplayName(cfg.Assistant), nil
}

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

func telegramAssistantMessage(t store.DesignTurn, header, footer string) telegramNotice {
	text := telegramAssistantText(t, header, footer)
	body := strings.TrimSuffix(text, footer)
	answer := t.DisplayAnswer()
	if answer == "" {
		answer = t.Error
	}
	clipped := len([]rune(header+answer+footer)) > 4000
	if clipped {
		guide := lang.Text(lang.Current(), "… 전체는 콘솔 대화 화면")
		body = strings.TrimSuffix(body, guide)
		footer = guide + footer
	}
	head := []rune(header)
	if len(head) > len([]rune(body)) {
		head = head[:len([]rune(body))]
	}
	body = strings.TrimPrefix(body, string(head))
	runes := []rune(body)
	answerSize := len([]rune(t.Answer))
	split := min(answerSize, len(runes))
	formatted := telegramMarkdown(string(runes[:split]), clipped && len(runes) < answerSize) + html.EscapeString(string(runes[split:]))
	return telegramNotice{text: text, formatted: html.EscapeString(string(head)) + formatted + html.EscapeString(footer)}
}

func telegramMarkdown(text string, clipped bool) string {
	var out strings.Builder
	for text != "" {
		before, rest, found := strings.Cut(text, "```")
		if !found {
			out.WriteString(telegramMarkdownLines(text))
			break
		}
		code, after, closed := strings.Cut(rest, "```")
		if !closed && !clipped {
			out.WriteString(telegramMarkdownLines(before) + html.EscapeString("```"+rest))
			break
		}
		out.WriteString(telegramMarkdownLines(before))
		out.WriteString("<pre>" + html.EscapeString(code) + "</pre>")
		text = after
	}
	return out.String()
}

func telegramMarkdownLines(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if hashes := len(line) - len(strings.TrimLeft(line, "#")); hashes > 0 && strings.HasPrefix(line[hashes:], " ") {
			lines[i] = "<b>" + html.EscapeString(strings.TrimPrefix(line[hashes:], " ")) + "</b>"
			continue
		}
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
			line = "• " + line[2:]
		}
		lines[i] = telegramMarkdownInline(line)
	}
	return strings.Join(lines, "\n")
}

func telegramMarkdownInline(text string) string {
	var out strings.Builder
	for len(text) > 0 {
		marker, tag := "", ""
		switch {
		case strings.HasPrefix(text, "**"):
			marker, tag = "**", "b"
		case strings.HasPrefix(text, "`"):
			marker, tag = "`", "code"
		}
		if marker != "" {
			inside, rest, found := strings.Cut(text[len(marker):], marker)
			if found {
				out.WriteString("<" + tag + ">" + html.EscapeString(inside) + "</" + tag + ">")
				text = rest
				continue
			}
		}
		if strings.HasPrefix(text, "[") {
			label, tail, found := strings.Cut(text[1:], "](")
			address, rest, closed := strings.Cut(tail, ")")
			if found && closed && telegramLinkAddress(address) {
				out.WriteString("<a href=\"" + html.EscapeString(address) + "\">" + html.EscapeString(label) + "</a>")
				text = rest
				continue
			}
		}
		runes := []rune(text)
		out.WriteString(html.EscapeString(string(runes[0])))
		text = string(runes[1:])
	}
	return out.String()
}

func telegramLinkAddress(address string) bool {
	return (strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "http://")) && strings.IndexFunc(address, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

func telegramHandoverNotice(ctx context.Context, s *store.Store, task graph.Task, closed bool, project string) ([]telegramNotice, error) {
	if closed {
		return nil, nil
	}
	keys, err := s.HandoverKeys(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID})
	if err != nil {
		return nil, err
	}
	var notices []telegramNotice
	for _, key := range keys {
		n, err := telegramHandoverResult(ctx, s, task, key, project)
		if err != nil {
			return nil, err
		}
		if n.key != "" {
			notices = append(notices, n)
		}
	}
	return notices, nil
}

func telegramHandoverResult(ctx context.Context, s *store.Store, task graph.Task, key, project string) (telegramNotice, error) {
	turn, err := s.HandoverTurn(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return telegramNotice{}, nil
	}
	if err != nil {
		return telegramNotice{}, err
	}
	told, err := s.HasTelegramMessage(ctx, fmt.Sprintf("handover-told:%d", turn.ID))
	if err != nil {
		return telegramNotice{}, err
	}
	_, runText, _ := strings.Cut(strings.TrimPrefix(key, "handover:"), ":")
	run, err := strconv.ParseInt(runText, 10, 64)
	if err != nil {
		return telegramNotice{}, err
	}
	prefix, heading := "handover-sent:", "🧭 T-%d | %s 넘김 처리\n"
	if !told {
		waiting, err := engine.TaskHandoverWaiting(ctx, s, task, run)
		if err != nil || !waiting {
			return telegramNotice{}, err
		}
		heading = "❓ T-%d | %s 넘김 처리 못 함\n"
		if !turn.Complete() {
			text, err := telegramHandoverPaused(ctx, s, turn.ChatID, project)
			if err != nil || text == "" {
				return telegramNotice{}, err
			}
			prefix = "handover-paused:"
			turn.Notice = text
		}
		if turn.DisplayAnswer() == "" || prefix == "handover-paused:" {
			reason, err := telegramHandoverReason(ctx, s, task, run)
			if err != nil {
				return telegramNotice{}, err
			}
			turn.Notice += turn.Error + "\n" + reason
		}
	}
	if !turn.Complete() {
		return telegramNotice{}, nil
	}
	n := telegramAssistantMessage(turn, fmt.Sprintf(lang.Text(lang.Current(), heading), task.Seq, task.Title), lang.Text(lang.Current(), "\n이 메시지에 답장하면 이 대화로 이어집니다"))
	n.project = project
	n.key, n.task, n.told = prefix+strings.TrimPrefix(key, "handover:"), graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, told
	return n, nil
}

func telegramHandoverPaused(ctx context.Context, s *store.Store, chat int64, project string) (string, error) {
	state, err := s.DesignInputState(ctx, chat)
	if err != nil || !state.QueuePaused {
		return "", err
	}
	name, err := telegramAssistantName(project)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(lang.Text(lang.Current(), "%s 대화가 멈췄습니다"), name), nil
}

func telegramHandoverReason(ctx context.Context, s *store.Store, task graph.Task, run int64) (string, error) {
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, nil)
	if err != nil {
		return "", err
	}
	for _, r := range runs {
		if r.ID == run {
			var result struct{ Reason string }
			err := json.Unmarshal([]byte(r.Result), &result)
			return result.Reason, err
		}
	}
	return "", nil
}

func telegramHandoverCurrent(ctx context.Context, s *store.Store, n telegramNotice) (bool, error) {
	task, err := s.Task(ctx, n.task)
	if err != nil {
		return false, err
	}
	tasks, err := s.Tasks(ctx, task.GoalID)
	if err != nil {
		return false, err
	}
	notices, err := telegramHandoverNotice(ctx, s, task, graph.GoalStatus(tasks) == "closed", n.project)
	for _, current := range notices {
		if current.key == n.key && current.told == n.told {
			return true, err
		}
	}
	return false, err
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
	name, err := telegramAssistantName(project)
	if err != nil {
		return lang.Text(code, "대화 설정을 확인하지 못했습니다"), true
	}
	if id == 0 {
		return lang.Text(code, "이 대화는 삭제되었습니다"), true
	}
	model, _, err := (&consoleControl{home: project}).designInputModel(ctx, nil, s, id)
	if errors.Is(err, sql.ErrNoRows) {
		return lang.Text(code, "이 대화는 삭제되었습니다"), true
	}
	if err != nil {
		return fmt.Sprintf(lang.Text(code, "%s 모델을 확인하지 못했습니다"), name), true
	}
	_, err = s.AcceptAssistantTelegram(ctx, m.Chat.ID, m.ID, b.clean(m.Text), model, "", nil, at, id)
	if errors.Is(err, sql.ErrNoRows) {
		return lang.Text(code, "이 대화는 삭제되었습니다"), true
	}
	if err != nil {
		return fmt.Sprintf(lang.Text(code, "%s에게 전달하지 못했습니다"), name), true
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
	name, err := telegramAssistantName(b.project)
	if err != nil {
		return lang.Text(code, "대화 설정을 확인하지 못했습니다"), true
	}
	b.chatMu.Lock()
	defer b.chatMu.Unlock()
	id, defaults, err := b.chat(ctx, s, at)
	if err != nil {
		return fmt.Sprintf(lang.Text(code, "%s에게 전달하지 못했습니다"), name), true
	}
	model, _, err := (&consoleControl{home: b.project}).designInputModel(ctx, nil, s, id)
	if err != nil {
		return fmt.Sprintf(lang.Text(code, "%s 모델을 확인하지 못했습니다"), name), true
	}
	if _, err := s.AcceptAssistantTelegram(ctx, m.Chat.ID, m.ID, b.clean(m.Text), model, defaults.Mode, defaults.Folders, at); err != nil {
		return fmt.Sprintf(lang.Text(code, "%s에게 전달하지 못했습니다"), name), true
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
	run, seq, found, lookupErr := s.TelegramAssistantAsk(ctx, m.Chat.ID, m.Reply.ID)
	if lookupErr == nil && !found {
		return "", false
	}
	name, err := telegramAssistantName(project)
	if err != nil {
		return lang.Text(code, "대화 설정을 확인하지 못했습니다"), true
	}
	if lookupErr != nil {
		return fmt.Sprintf(lang.Text(code, "%s 승인 요청 조회 실패"), name), true
	}
	state, err := s.AssistantAskState(ctx, run, seq)
	if err != nil {
		return fmt.Sprintf(lang.Text(code, "%s 승인 요청 조회 실패"), name), true
	}
	switch state {
	case "closed":
		return lang.Text(code, "만료됨"), true
	case "decided":
		return lang.Text(code, "이미 처리됨"), true
	}
	if !strings.HasPrefix(m.Reply.Text, "🔐 ") ||
		!(telegramCardText(m.Reply.Text, telegramAssistantInstructions, false) || telegramCardText(m.Reply.Text, telegramRunInstructions, false)) {
		return lang.Text(code, "콘솔에서 결정하세요"), true
	}
	decision := telegramDecision(m.Text)
	if decision == "" {
		return lang.Text(code, "끝줄의 선택지로 답장하세요"), true
	}
	return b.assistantRecordDecision(ctx, s, project, m, run, seq, decision, name), true
}

func (b *telegramBot) assistantRecordDecision(ctx context.Context, s *store.Store, project string, m *telegramMessage, run, seq int64, decision, name string) string {
	code := lang.Current()
	ask, err := s.DecideAssistantAsk(ctx, run, seq, decision, "human", time.Now())
	switch {
	case errors.Is(err, store.ErrAssistantAskDecided):
		return lang.Text(code, "이미 처리됨")
	case errors.Is(err, store.ErrAssistantAskExpired):
		return lang.Text(code, "만료됨")
	case err != nil:
		return fmt.Sprintf(lang.Text(code, "%s 승인 결정 저장 실패"), name)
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
	return fmt.Sprintf(lang.Text(code, "%s 승인 결정 기록: %s"), name, m.Text)
}

func telegramAssistantCard(a store.AssistantAsk, name string) string {
	code := lang.Current()
	kind := a.Kind
	if a.Outside {
		kind += lang.Text(code, " (샌드박스 밖)")
	}
	text := fmt.Sprintf(lang.Text(code, "🔐 %s 승인 요청"), name) + "\n" + kind + "\n"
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
		return fmt.Sprintf(lang.Text(code, telegramAssistantConsole), name)
	}
	return text
}

func telegramAssistantNotices(ctx context.Context, s *store.Store, project string, chat int64, now time.Time) ([]telegramNotice, error) {
	code := lang.Current()
	turns, err := s.AssistantTelegramTurns(ctx, chat)
	if err != nil {
		return nil, err
	}
	var notices []telegramNotice
	for _, t := range turns {
		n := telegramAssistantMessage(t, "", "")
		n.key = fmt.Sprintf("assistant-out:%d", t.ID)
		notices = append(notices, n)
	}
	asks, err := s.PendingAssistantAsks(ctx)
	if err != nil {
		return nil, err
	}
	events, err := s.AssistantBlockedEvents(ctx)
	if err != nil {
		return nil, err
	}
	if len(asks)+len(events) == 0 {
		return notices, nil
	}
	name, err := telegramAssistantName(project)
	if err != nil {
		return nil, err
	}
	for _, a := range asks {
		notices = append(notices, telegramNotice{key: fmt.Sprintf("assistant-ask:%d:%d", a.RunID, a.Seq), text: telegramAssistantCard(a, name)})
	}
	for _, e := range events {
		var note struct {
			Blocked struct{ Source string } `json:"assistant_blocked"`
		}
		if err := json.Unmarshal([]byte(e.Payload), &note); err != nil {
			return nil, err
		}
		notices = append(notices, telegramNotice{key: fmt.Sprintf("assistant-blocked:%d:%d", e.RunID, e.Seq), text: fmt.Sprintf(lang.Text(code, "⚠ %s: 주입 의심 내용을 표시해 넘겼습니다: "), name) + note.Blocked.Source})
	}
	return notices, nil
}
