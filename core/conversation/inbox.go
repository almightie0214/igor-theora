package conversation

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/session"
)

// take takes the waiting words, or with all also those meant for after the turn. Callers hold l.mu.
func (l *live) take(all bool) ([]session.Message, error) {
	l.rewording.Lock()
	words, err := l.Store.TakeWords(l.c.ID, all, l.rewording.first(l.c.ID))
	l.rewording.Unlock()
	if err != nil {
		return nil, err
	}
	var result []session.Message
	for _, w := range words {
		m := session.Message{From: "human", Instruction: true, Text: w.Body, Seq: w.Seq}
		if w.Looking != "" {
			m.Text = strings.TrimSpace(w.Body + "\n\n[보고 있는 것] " + codeSpan(w.Looking))
		}
		if only := l.readsLocked(); only != nil {
			m.Text = strings.TrimSpace(m.Text + "\n\n" + only.mark)
		}
		for _, name := range w.Images {
			img, err := readImage(l.c.Dir, name)
			if err != nil {
				return nil, err
			}
			m.Images = append(m.Images, img)
		}
		for _, f := range w.Files {
			file, pictures, err := wordFile(l.c.Dir, f)
			if err != nil {
				return nil, err
			}
			m.Files, m.Images = append(m.Files, file), append(m.Images, pictures...)
		}
		result = append(result, m)
	}
	return result, nil
}

// feed wakes an idle session with the waiting words, or with news of its own when no word waits. During a turn words are
// taken just before each model call, so a change made while a word waits always applies.
func (l *live) feed(ctx context.Context, inbox chan<- []session.Message) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.wake:
		}
		l.mu.Lock()
		messages, err := l.due()
		if err == nil && len(messages) > 0 && !l.tidying && l.outdated() {
			err = errSessionAnew // The next session takes the words again, for the record does not hold them yet.
		}
		l.mu.Unlock()
		if err != nil {
			l.cancel(err)
			return
		}
		if len(messages) == 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case inbox <- messages:
		}
	}
}

// outdated tells that since the session opened the MCP servers the person turned on, changed or logged in to one. A card
// that waits and a command that runs in the background would go with the session, so those keep it. Callers hold l.mu.
func (l *live) outdated() bool {
	if l.opened == nil || l.pending != nil || l.exec != nil && slices.ContainsFunc(l.exec.jobs, func(j *Job) bool { return j.EndedAt.IsZero() }) {
		return false
	}
	servers, _ := config.MCPTurnedOn(l.Home, l.Profile)
	for name, s := range servers {
		if key := s.Key(); key != l.opened[name] && (s.Login == nil || s.Login.LoggedIn()) {
			return true
		}
	}
	return false
}

// due takes what puts an idle session to work: waiting words, news of its own, or the person's wish to compact.
// Callers hold l.mu.
func (l *live) due() (messages []session.Message, err error) {
	if !l.idle {
		return nil, nil
	}
	if messages, err = l.take(!l.stopped); err == nil && len(messages) == 0 {
		messages, err = l.news()
	}
	switch {
	case err != nil:
		return nil, err
	case len(messages) > 0:
		l.stopped = false
	case l.packing.asked:
		messages = []session.Message{{Compact: true, Text: l.packing.keep}}
		l.packing, l.tidying = packing{}, true
	default:
		return nil, nil
	}
	l.idle = false
	l.progress.WorkingSince = time.Now().UTC()
	if l.pending != nil {
		l.pausedAt = time.Now()
	}
	return messages, nil
}

// unfinishedTodos holds a reply open once when it would end with the to-do list unfinished: the harness cannot tell
// what is done, so the assistant settles the list. Items that truly remain stay, and the reply says why. The list of a
// question on the side is that of the other conversation.
func (l *live) unfinishedTodos() (string, error) {
	if l.c.Side {
		return "", nil
	}
	todos, err := l.Store.Todos(l.c.ID)
	if err != nil {
		return "", err
	}
	var open []string
	for _, t := range todos {
		if t.Status != "done" {
			open = append(open, "- "+t.Body+" ("+t.Status+")")
		}
	}
	if len(open) == 0 {
		return "", nil
	}
	return fmt.Sprintf("할 일 %d개가 끝나지 않은 채 응답이 끝나려 한다.\n%s\n끝난 항목은 todo 도구로 done으로 바꾼다. 아직 남은 일이면 그대로 두고 남은 이유를 사람에게 한 줄로 알린다. 앞에서 한 답을 되풀이하지 않는다.", len(open), strings.Join(open, "\n")), nil
}

func (l *live) beforeReceive() ([]session.Message, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	words, err := l.take(false)
	if err != nil {
		return nil, err
	}
	notices, err := l.notices()
	return append(words, notices...), err
}

// notices takes the harness notices the session has not received yet. Callers hold l.mu.
func (l *live) notices() ([]session.Message, error) {
	notices, err := l.Store.Notices(l.c.ID, l.noticeThrough)
	var result []session.Message
	for _, v := range notices {
		result = append(result, session.Message{From: "harness", Text: v.Text, Seq: int(v.ID)})
		l.noticeThrough = v.ID
	}
	return result, err
}

// news starts a turn without a human word: a commissioned Task has landed or stopped, so the assistant reports the
// result as soon as it is known, or the person let a blocked call pass, so the assistant goes on. Callers hold l.mu.
func (l *live) news() ([]session.Message, error) {
	due, err := l.Store.NewsAfter(l.c.ID, l.noticeThrough)
	if err != nil || !due {
		return nil, err
	}
	return l.notices()
}
