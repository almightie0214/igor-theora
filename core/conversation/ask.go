package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/store"
)

type Pending struct {
	Scope     string            `json:"scope,omitempty"`
	Kind      string            `json:"kind"`
	Questions []Question        `json:"questions,omitempty"`
	ID        string            `json:"id"`
	Action    string            `json:"action"`
	Target    string            `json:"target"`
	Rule      *permission.Rule  `json:"rule"`
	Tool      string            `json:"tool"`
	Name      string            `json:"name,omitempty"`
	Keep      string            `json:"keep,omitempty"`    // how long it can be allowed: conversation or always
	Request   string            `json:"request,omitempty"` // what makes it the same when it comes again: of a shell command all that it was given, who runs it and where it may write, of a push its address and branch
	Summary   string            `json:"summary"`
	Reason    string            `json:"reason,omitempty"`
	Stdin     string            `json:"stdin,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Dir       string            `json:"dir,omitempty"`
	Tasks     []Registration    `json:"tasks,omitempty"`
	Schedule  *Schedule         `json:"schedule,omitempty"`    // to make, of the Task of Tasks if there is one
	Words     []int             `json:"human_words,omitempty"` // that the Tasks rest on, which counts them as registered
	// Change is what a file tool would do, and Judge the scores that led to the question. Only the open card shows them.
	Change *linediff.Change `json:"change,omitempty"`
	Judge  *judge.Ruling    `json:"judge,omitempty"`
	Plain  *Plain           `json:"plain,omitempty"`
	Ease   bool             `json:"ease,omitzero"` // the person may have the conversation stop asking of commands and files
	Call   int64            `json:"call,omitzero"` // where the transcript has the plan
	// arguments is the model's call and why is the reason to ask; ask turns them into Name, Summary and Reason.
	declined  *judge.Choice // The last matching refusal, including one outside the recent conversation.
	arguments string
	agent     codex.Provider // the agent CLI that runs the call by itself, if one does
	why       error
	does      string // what the call does, where its target alone does not say it
	about     string // the Task that it is for
	asks      string // the same as a question, where it acts in a page, a program or another conversation
	fixed     bool   // the person answers this one each time
	at        places // what it may change that is kept right before it does, so far as Theora can
	still     bool   // the judge is sure that it changes nothing, so it does not wait for a backup of its own
	whole     bool   // the project is backed up, whatever a command changes there
	free      bool   // no sandbox holds the command
	creates   bool   // one does, to making new files in a folder without a repository
	place     string // the real path of a file to write
	beyond    bool   // which lies outside the folder of the conversation
	unkept    bool   // that failed, so nothing brings it back
	writes    bool   // the model says that the command has to change files
	once      bool   // no leave for longer covers it
	change    func(context.Context) *linediff.Change
	attached  []store.WordFile // files for the answer, which wait with the drafts until the question closes
	under     *bounds          // of the call at work: what the person answers, they answer under the bounds of then
}
type Answer struct {
	Controls json.RawMessage             `json:"controls,omitempty"`
	Answers  map[string][]string         `json:"answers,omitempty"`
	Files    map[string][]store.WordFile `json:"files,omitempty"` // by question, attached before with AttachToAsk
	Decision string                      `json:"decision"`
	Skip     []int                       `json:"skip,omitempty"` // the Tasks of the card that the person took out
	Reason   string                      `json:"reason,omitempty"`
	Rule     *permission.Rule            `json:"rule,omitempty"`
	Mode     string                      `json:"mode,omitempty"`     // to begin the plan in
	Comments []Comment                   `json:"comments,omitempty"` // on the plan
}

var errWords = lang.Errorf("사람이 허락하지 않고 말을 보냄. 바로 뒤의 사람 말을 읽는다.")

type askResult struct {
	text string
	err  error
}

func (l *live) ask(ctx context.Context, p *Pending) (string, error) {
	if l.alone() {
		return "", errAlone
	}
	// Network requests from background commands share the conversation's one card.
	select {
	case l.askSlot <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-l.askSlot }()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	ans := make(chan askResult, 1)
	summary, status := p.Summary, lang.Say("답 기다림")
	record := *p
	var deed *judge.Deed
	if p.Kind == "permission" {
		l.describe(p)
		p.Keep = p.keeping()
		summary, status = lang.Say("%s · 허락 묻기", p.Name), lang.Say("허락 기다림")
		record = *p
		record.Judge = nil
		deed = l.fill(ctx, p)
	}
	l.mu.Lock()
	err := l.Store.ConversationEvent(l.c.ID, "ask", p.Kind, summary, record)
	if err == nil {
		l.pending, l.answer = p, ans
		l.pausedAt = time.Now()
		l.status("asking", status)
	}
	l.mu.Unlock()
	if err != nil {
		return "", err
	}
	if deed != nil {
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		l.wg.Go(func() { l.explain(ctx, p.ID, *deed) })
	}
	select {
	case reply := <-ans:
		return reply.text, reply.err
	case <-ctx.Done():
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.pending == nil {
			reply := <-ans
			return reply.text, reply.err
		}
		err := l.Store.ConversationEvent(l.c.ID, "answer", p.Kind, lang.Say("물음 취소"), map[string]string{"id": p.ID, "decision": "canceled"})
		l.closeAsk()
		return "", errors.Join(ctx.Err(), err)
	}
}

// The caller holds the engine lock while storing the word and waking the session.
func (e *Engine) closeAskWithWords(id string, seq int) error {
	l := e.active[id]
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.pending == nil {
		return nil
	}
	reply := askResult{err: errWords}
	switch l.pending.Kind {
	case "question":
		reply = askResult{text: lang.Say("사람이 고르지 않고 말을 보냄. 바로 뒤의 사람 말을 답으로 읽는다.")}
	case "plan":
		reply = askResult{text: lang.Say("사람이 계획을 승인하지 않고 말을 보냄. 바로 뒤의 사람 말대로 계획을 고쳐 plan으로 다시 낸다.")}
	}
	return l.finishAsk("words", map[string]any{"seq": seq}, reply)
}

// The caller holds the live session lock. A committed answer wins a concurrent cancellation.
func (l *live) finishAsk(decision string, data map[string]any, reply askResult) error {
	p := l.pending
	data["id"], data["decision"] = p.ID, decision
	// A permission answer's record names the ask; the screen adds the decision.
	text := p.said()
	if p.Kind == "question" {
		text = lang.Say("%s 답 %s", p.Tool, decision)
	}
	if p.Plain != nil && p.Plain.Failed == "" {
		data["asked"] = p.Plain.Ask
	}
	if err := l.Store.ConversationEvent(l.c.ID, "answer", p.Kind, text, data); err != nil {
		return err
	}
	l.declines = nil
	asked := l.answer
	l.closeAsk()
	asked <- reply
	return nil
}

// closeAsk forgets the open ask and the files attached for its answer, and the conversation goes on as it was: at work, or
// resting when a background command had asked. The caller holds the live session lock.
func (l *live) closeAsk() {
	l.dropDraftFiles(filepath.Join(l.c.Dir, draftFolder), store.HumanWord{Files: l.pending.attached})
	l.pending, l.answer = nil, nil
	l.resumeWork()
	if l.idle {
		l.status("idle", lang.Say("기다림"))
		select {
		case l.wake <- struct{}{}: // Words whose time came may have waited for the answer.
		default:
		}
	} else {
		l.status("working", lang.Say("일하는 중"))
	}
}

func (e *Engine) Reply(id, pid string, a Answer) error {
	e.mu.Lock()
	l := e.active[id]
	e.mu.Unlock()
	if l == nil {
		return lang.Errorf("기다리는 물음이 없음")
	}
	after, err := l.answerAsk(pid, a)
	if after != nil {
		after()
	}
	return err
}

// answerAsk returns what there is to do once the lock is off.
func (l *live) answerAsk(pid string, a Answer) (after func(), err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.pending
	if p == nil || p.ID != pid {
		return nil, lang.Errorf("기다리는 물음이 없음")
	}
	switch p.Kind {
	case "question":
		return nil, l.answerQuestion(p, a)
	case "plan":
		return l.answerPlan(p, a)
	}
	return nil, l.answerPermission(p, a)
}

func (l *live) answerPermission(p *Pending, a Answer) error {
	var output string
	switch a.Decision {
	case "allow_once":
		if err := p.approveTasks(a); err != nil {
			return err
		}
	case "deny":
		output = humanDenial(a.Reason)
	case keepConversation, "rule":
		if err := l.allowLonger(p, &a); err != nil {
			return err
		}
	default:
		return lang.Errorf("알 수 없는 권한 답")
	}
	if p.under != nil {
		*p.under = l.boundsLocked()
	}
	return l.finishAsk(a.Decision, map[string]any{"reason": a.Reason, "rule": a.Rule}, askResult{text: output})
}
