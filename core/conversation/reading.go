package conversation

import (
	"context"
	"slices"

	"github.com/almightie0214/igor-theora/core/agentcli"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
)

// onlyReading is what a conversation is held to while it only reads. No more than what it names runs, so a tool added later
// does not until it is named here. A command runs when it is one that changes nothing, where nothing can be written.
type onlyReading struct {
	tools   []string
	mcp     bool          // the person is asked of each call
	refusal error         // what the assistant hears of the rest
	mark    func() string // goes with the person's words meanwhile
}

var readers = []string{"workspace_status", "conversation_read", "read", "search", "recall", "past", "web_read", "web_search", "shell", "shell_output", "task_status", "task_record", "show_visual", delegateRecordTool}

var planning = &onlyReading{append(slices.Clip(readers), "todo", "ask_human", "canvas_put", "canvas_remove", "plan"), true,
	lang.Errorf("계획 모드라 실행하지 않았다. 필요하면 계획에 적어라."), planMark}

var onSide = &onlyReading{readers, false, lang.Errorf("곁질문에서는 읽기만 한다. 실행하지 않았다."), sideMark}

// alone holds the turn that a schedule began. What would be asked of the person is refused, see ask.
var alone = &onlyReading{append(slices.Clip(readers), nothingToReport), false,
	lang.Errorf("예약이 연 차례에서는 읽기만 한다. 실행하지 않았다. 필요하면 답에 적어라."), aloneMark}

// reads is what the conversation is held to now, nil for nothing.
func (l *live) reads() *onlyReading { return l.bounds().only }

// bounds is what the person holds a conversation to: its mode, and whether it only reads.
type bounds struct {
	mode string
	only *onlyReading
}

func (l *live) bounds() bounds {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.boundsLocked()
}

func (l *live) boundsLocked() bounds { return bounds{l.modeLocked(), l.readsLocked()} }

// stillLet checks just before the call at work changes something that the person holds the conversation to no other bounds
// than those it was let run under.
func (l *live) stillLet() error {
	if l.bounds() != l.under {
		return errBoundaryChanged
	}
	return nil
}

func (l *live) readsLocked() *onlyReading {
	switch {
	case l.c.Side:
		return onSide
	case l.held != nil:
		return alone
	case l.planning:
		return planning
	}
	return nil
}

// runs tells whether a call goes on to the checks of its own. What an agent runs by itself cannot be held to anything.
func (r *onlyReading) runs(tool, action, agent string) bool {
	return agent == "" && (slices.Contains(r.tools, tool) || r.mcp && action == "mcp")
}

// permitReading lets a command run that is not known to change something, whatever the mode. It could not either way.
func (l *live) permitReading(ctx context.Context, p Pending) (string, error) {
	if p.fixed || !l.letRead(ctx, &p) {
		refusal := l.under.only.refusal.Error()
		if p.why != nil {
			refusal = lang.Say("%s 까닭: %s", refusal, p.why)
		}
		return l.step.blocked("error: "+refusal, nil)
	}
	return "", nil
}

// held asks a model through no agent that runs commands of its own.
type held struct{ session.Provider }

func (h held) Exchange(ctx context.Context, req codex.Request, run provider.RunCLI) (codex.Response, error) {
	req.ReadOnly = true
	return h.Provider.Exchange(ctx, req, run)
}

// answering keeps which agent has the turn. One that runs commands of its own cannot be held to reading in the middle.
func (l *live) answering(run provider.RunCLI) provider.RunCLI {
	if run == nil {
		return nil
	}
	return func(ctx context.Context, cmd agentcli.Command, req *codex.Request) (codex.Response, error) {
		l.mu.Lock()
		l.running = config.Target{Provider: cmd.Provider.ID, Model: req.Model, Effort: req.Effort}
		req.ReadOnly = l.readsLocked() != nil
		req.PermissionMode = string(l.mode)
		if !cmd.Provider.Held() && !req.ReadOnly {
			l.loose = cmd.Provider.Name
		}
		l.mu.Unlock()
		defer func() {
			l.mu.Lock()
			l.loose, l.running = "", config.Target{}
			l.mu.Unlock()
		}()
		return run(ctx, cmd, req)
	}
}

// NotHeldError is why a conversation cannot be held to reading now.
type NotHeldError struct{ error }

func (e NotHeldError) Unwrap() error { return e.error }

// checkHeld tells why a model cannot answer in a conversation that only reads.
func checkHeld(t config.ChatTarget) error {
	if codex.IsHeld(t.Provider) {
		return nil
	}
	name := t.Provider
	if p, ok := codex.ProviderByID(name); ok {
		name = p.Name
	}
	return NotHeldError{lang.Errorf("%s의 %s 연결은 Theora를 거치지 않고 명령을 실행할 수 있어 읽기만 하게 막을 수 없습니다", t.Model, name)}
}
