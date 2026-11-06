package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// pushProjectNotices reads a complete set, rather than a turn-id watermark: completion can be out of order.
func pushProjectNotices(ctx context.Context, s *store.Store, source consoleProjectSource) ([]pushNotice, error) {
	rows, err := s.DesignNotices(ctx)
	if err != nil {
		return nil, err
	}
	notices := make([]pushNotice, 0, len(rows))
	for _, row := range rows {
		notices = append(notices, pushNotice{Key: row.Key, Project: source.ID, Baseline: row.Baseline, Chat: row.ChatID, Title: row.Title, Text: row.Text})
	}
	cycles, err := pushCycleNotices(ctx, s, source)
	if err != nil {
		return nil, err
	}
	return append(notices, cycles...), nil
}

func pushSystemNotices(row consoleRow) []pushNotice {
	notice := consoleStopNotice(row)
	if notice == nil {
		return nil
	}
	return []pushNotice{{Key: notice["key"].(string)}}
}

// Publish to the in-memory outbox only after the key set is durably saved.
func (p *pushStore) recordNotices(notices []pushNotice) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.data()
	if err != nil {
		return err
	}
	var pending []pushMessage
	marked := map[string]bool{}
	for _, n := range notices {
		marked[n.Project] = d.Keys[n.Project+"\x00project"]
	}
	changed := false
	for _, n := range notices {
		key := n.Project + "\x00" + n.Key
		if d.Keys[key] {
			continue
		}
		if n.Key == "" {
			return errors.New("empty notice key")
		}
		d.Keys[key] = true
		changed = true
		if !n.Baseline {
			message := pushMessage{}
			if n.Chat > 0 && marked[n.Project] {
				message = pushChatMessage(n)
			}
			pushEnqueue(&pending, message)
		}
	}
	if !changed {
		return nil
	}
	if err := p.saveData(d); err != nil {
		return err
	}
	for _, message := range pending {
		pushEnqueue(&p.outbox, message)
	}
	return nil
}

func pushChatMessage(n pushNotice) pushMessage {
	title := pushExcerpt(n.Title)
	if title == "" {
		title = "Theora"
	}
	body := pushExcerpt(n.Text)
	if body == "" {
		body = lang.Text(lang.Current(), "Theora에 새 알림이 있습니다")
	}
	return pushMessage{
		URL:   fmt.Sprintf("/design/%d?source=%s", n.Chat, n.Project),
		Title: title, Body: body,
		Tag: fmt.Sprintf("theora:chat:%s:%d", n.Project, n.Chat),
	}
}

func pushExcerpt(text string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > 100 {
		return string(runes[:100]) + "…"
	}
	return string(runes)
}

// Replacement retains the original queue position.
func pushEnqueue(queue *[]pushMessage, message pushMessage) {
	for i, pending := range *queue {
		if pending.Tag == message.Tag {
			(*queue)[i] = message
			return
		}
	}
	*queue = append(*queue, message)
}
