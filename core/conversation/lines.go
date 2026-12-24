package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// asked is a row of a question, a plan or an ask for leave, or of its answer.
func (e *Engine) asked(id string, event store.Event, it Item) (Item, error) {
	it.Kind, it.Text, it.Data = event.Kind, event.Summary, event.Data
	var err error
	if event.Kind == "plan" && event.Role == "ask" {
		it.Version, err = e.planned(id, event.ID)
		if errors.Is(err, os.ErrNotExist) { // The person went back over it.
			err = nil
		}
	}
	return it, err
}

// line fills in what the session itself tells between the messages.
func (e *Engine) line(id string, event store.Event, it *Item) (err error) {
	switch event.Role {
	case "done":
		err = json.Unmarshal(event.Data, &it.Spent)
	case "rewind", "fresh":
		it.Rewound, err = e.wentBack(id, event)
	case "switch":
		err = json.Unmarshal(event.Data, &it.Switched)
	case "compact":
		it.Compacted, err = e.sizes(id, event)
	}
	return err
}

// compactedAt is the row of a compaction: how much the model took in before it, and where the transcript keeps the
// notes that took the place of the older messages.
type compactedAt struct {
	Sizes
	Offset int64 `json:"offset"`
}

func (l *live) compacted(ev session.Event) {
	var err error
	if ev.Err != nil {
		err = l.notice(l.c.ID, lang.Textf("컨텍스트를 압축하지 못함: %v", ev.Err), nil)
	} else {
		l.fills(session.ContextSize{}) // Unknown until the next answer.
		err = l.Store.ConversationEvent(l.c.ID, "compact", "turn", "", compactedAt{Sizes{From: ev.Compaction.InputTokens}, ev.Offset})
	}
	if err != nil {
		l.cancel(err)
	}
}

// Sizes are the input tokens of the requests before and after a compaction. To is unknown until the model answers. The row
// has it only in a fork, for the usage is that of the other conversation.
type Sizes struct {
	From int  `json:"from"`
	To   *int `json:"to,omitempty"`
}

func (e *Engine) sizes(id string, event store.Event) (*Sizes, error) {
	var at compactedAt
	if err := json.Unmarshal(event.Data, &at); err != nil {
		return nil, err
	}
	if at.To != nil {
		return &at.Sizes, nil
	}
	to, err := e.Store.InputAfter(id, event.RecordedAt)
	return &Sizes{at.From, to}, err
}

// Compacted reads what a compaction kept.
func (e *Engine) Compacted(ctx context.Context, id string, event int64) (session.Memo, error) {
	var at compactedAt
	path, err := e.row(id, event, "compact", &at)
	if err != nil {
		return session.Memo{}, err
	}
	return session.ReadMemoAt(ctx, path, at.Offset)
}

// Switch is a change of the account that answers, and why, when the one before could not.
type Switch struct {
	From   place  `json:"from"`
	To     place  `json:"to"`
	Kind   string `json:"kind,omitempty"` // as in codex.FailureDetail
	Window string `json:"window,omitempty"`
}

type place struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Account  string `json:"account"`
}

// switched tells that another account answered than the one that had, and why. An account that answers again once its
// limit opened leaves no reason.
func (l *live) switched(resp codex.Response) error {
	now := codex.Destination{Provider: resp.Provider, Model: resp.Model, Account: resp.Account}
	l.Engine.mu.Lock()
	before := l.answered
	l.answered = now
	l.Engine.mu.Unlock()
	left := resp.Left
	if left == nil && before.Account != "" && before != now {
		left = &codex.Left{Destination: before}
	}
	if left == nil {
		return nil
	}
	return l.Store.ConversationEvent(l.c.ID, "switch", "turn", "", Switch{place(left.Destination), place(now), left.Kind, left.Window})
}

// errConsoleOff ends the turns the console left unfinished when it stopped or died.
var errConsoleOff = lang.Errorf("콘솔이 꺼져 중단됨")

// failure is why a session ended. The console offers what to do next from it.
type failure struct {
	Kind     string                    `json:"kind,omitempty"` // as in codex.FailureDetail, or console, rewind or folder; none for the rest
	Accounts []provider.BlockedAccount `json:"accounts,omitempty"`
	Undo     int                       `json:"undo,omitzero"` // the copy that brings back files that were being put back
	Held     bool                      `json:"held,omitzero"` // other accounts were left out, for nothing may change now
	Raw      string                    `json:"raw,omitempty"` // what the provider said, when the reason is told in other words
}

// why tells in a line why a session ended, for the lists, the notices and the schedules, with what there is to do about it.
func why(language lang.Language, err error) (string, failure) {
	f, raw := failureOf(err), language.Error(err)
	if line := blockedLine(language, f.Accounts); line != "" {
		f.Raw = raw
		return line, f
	}
	return raw, f
}

// blockedLine tells what keeps the accounts from answering. What passes by itself comes first.
func blockedLine(language lang.Language, accounts []provider.BlockedAccount) string {
	var opens time.Time
	kinds := map[string]bool{}
	for _, a := range accounts {
		kinds[a.Kind] = true
		if !a.OpensAt.IsZero() && (opens.IsZero() || a.OpensAt.Before(opens)) {
			opens = a.OpensAt
		}
	}
	switch {
	case len(accounts) == 0:
		return ""
	case kinds["quota"] && opens.IsZero():
		return language.Say("계정의 한도가 찼습니다")
	case kinds["quota"]:
		layout := "15:04"
		if opens.Local().YearDay() != time.Now().YearDay() {
			layout = "01-02 15:04"
		}
		return language.Say("계정의 한도가 찼습니다 · %s에 풀림", opens.Local().Format(layout))
	case kinds["credit"]:
		return language.Say("계정의 잔액이 부족합니다")
	case kinds["access"]:
		return language.Say("이 모델을 쓸 권한이 있는 계정이 없습니다")
	}
	return language.Say("답할 수 있는 계정이 없습니다. 다시 로그인하세요")
}

func failureOf(err error) (f failure) {
	if request, ok := errors.AsType[*codex.ResponseFailure](err); ok {
		f.Kind = request.Kind
	}
	if blocked, ok := errors.AsType[*provider.Blocked](err); ok {
		f.Accounts = blocked.Accounts
	}
	f.Held = errors.Is(err, provider.ErrNoneHeld)
	if errors.Is(err, errConsoleOff) {
		f.Kind = "console"
	}
	if _, ok := errors.AsType[noFolder](err); ok {
		f.Kind = "folder"
	}
	return f
}
