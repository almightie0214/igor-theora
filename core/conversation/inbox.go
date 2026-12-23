package conversation

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/session"
)

// take takes the waiting words, or with all also those meant for after the turn.
func (l *live) take(all bool) ([]session.Message, error) {
	words, err := l.Store.TakeWords(l.c.ID, all)
	if err != nil {
		return nil, err
	}
	var result []session.Message
	for _, w := range words {
		m := session.Message{From: "human", Instruction: true, Text: w.Body, Seq: w.Seq}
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

// feed wakes an idle session with the first waiting word, or with news of its own when no word waits. The rest go with that turn's first model call. During a turn words are taken just before each model call, so a
// change made while a word waits always applies.
func (l *live) feed(ctx context.Context, inbox chan<- session.Message) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.wake:
		}
		l.mu.Lock()
		messages, err := l.due()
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
		case inbox <- messages[0]:
		}
	}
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
		l.stopped, l.taken = false, messages[1:]
	case l.packing:
		l.packing, l.tidying = false, true
		messages = []session.Message{{Compact: true}}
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
// what is done, so the assistant settles the list. Items that truly remain stay, and the reply says why.
func (l *live) unfinishedTodos() (string, error) {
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
	result := l.taken
	l.taken = nil
	l.mu.Unlock()
	now, err := l.take(false)
	if err != nil {
		return nil, err
	}
	result = append(result, now...)
	l.mu.Lock()
	defer l.mu.Unlock()
	notices, err := l.notices()
	return append(result, notices...), err
}

// notices takes the harness notices the session has not received yet. Callers hold l.mu.
func (l *live) notices() ([]session.Message, error) {
	notices, err := l.Store.Notices(l.c.ID, l.noticeThrough)
	var result []session.Message
	for _, v := range notices {
		result = append(result, session.Message{From: "harness", Text: v.Text, Seq: int(v.ID)})
		if v.Request != "" {
			l.letThrough[v.Request] = true
		}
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
	messages, err := l.notices()
	if len(l.letThrough) == 0 { // Leave for a call goes on with what the person asked for.
		l.turnTexts = []string{}
	}
	for _, m := range messages {
		l.turnTexts = append(l.turnTexts, m.Text)
	}
	return messages, err
}
