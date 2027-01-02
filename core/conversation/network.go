package conversation

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
)

// actionJudge serves a tool call when call is set; a connection's ruling belongs to no call.
func (l *live) actionJudge(call bool) judge.Checker {
	l.Engine.mu.Lock()
	checker := l.checker
	l.Engine.mu.Unlock()
	checker.Usage = func(response codex.Response) error {
		if call {
			l.serve("judge")
		}
		return l.spend("judge", response)
	}
	return checker
}

func (l *live) serve(role string) {
	l.mu.Lock() // Specifications are looked at together.
	defer l.mu.Unlock()
	if !slices.Contains(l.step.Served, role) {
		l.step.Served = append(l.step.Served, role)
	}
}

func (x *executor) networkRule(host string) (bool, string, bool) {
	l := x.l
	l.settings.Lock()
	defer l.settings.Unlock()
	rules, err := l.loadRules()
	if err != nil {
		return false, err.Error(), true
	}
	return rules.Network(l.c.Project, host)
}

// Session-start hooks have neither a user request to review nor a permission card.
func (x *executor) hookNetwork(_ context.Context, host string, _ int, _ []string) (bool, string) {
	name, err := permission.NormalizeHost(host)
	if err != nil {
		return false, err.Error()
	}
	if allow, reason, ok := x.networkRule(name); ok {
		return allow, reason
	}
	return false, lang.Say("시작 훅의 허용 목록에 없는 호스트")
}

func (x *executor) decideNetwork(ctx context.Context, host string, port int, commands []string) (bool, string) {
	host, err := permission.NormalizeHost(host)
	if err != nil {
		return false, err.Error()
	}
	if allow, reason, ok := x.networkRule(host); ok {
		return allow, reason
	}
	l := x.l
	if kept, err := l.kept(l.c, Pending{Action: "web", Target: host}); err != nil {
		return false, err.Error()
	} else if kept != nil {
		return true, lang.Say("사람이 이 대화 동안 허용함")
	}
	allow, reason := x.network.Decide(ctx, host, port, func() (bool, string) {
		for mode := l.currentMode(); permission.Unruled(mode) == "judge"; { // With full leave only a command that changes nothing is in a sandbox.
			words, err := l.recentJudgeWords(ctx, false)
			if err != nil {
				return false, err.Error()
			}
			allow, reason := l.actionJudge(false).ConversationNetwork(ctx, words, commands, host, port)
			was := mode
			if mode = l.currentMode(); !allow || mode == was { // The person may have changed it while the judge looked.
				return allow, reason
			}
		}
		p := Pending{Kind: "permission", ID: rand.Text(), Action: "web", Tool: "network", Target: host, Summary: fmt.Sprintf("%s:%d\n%s", host, port, strings.Join(commands, "\n"))}
		out, err := l.ask(ctx, &p)
		if err != nil {
			return false, err.Error()
		}
		if out != "" {
			return false, lang.Say("사람이 거부함")
		}
		return true, lang.Say("사람이 허용함")
	})
	if override, rule, ok := x.networkRule(host); ok {
		return override, rule
	}
	return allow, reason
}

// A turn begun by a notice continues the last human turn.
func (l *live) humanTurn() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.turnSeq
}

func (l *live) reviewExternal(ctx context.Context, p *Pending, tool string, args json.RawMessage) judge.Ruling {
	call, err := l.requestedCall(ctx, tool, args)
	var r judge.Ruling
	if err != nil {
		r = judge.Ruling{Effect: "deny", Reason: lang.Errorf("허락 판단 실패: 최근 대화를 읽을 수 없음 · %w", err)}
	} else {
		call.Conversation = p.withDecline(call.Conversation)
		r = l.actionJudge(true).ReviewExternal(ctx, call)
	}
	l.recordRuling(*p, r)
	if r.Effect == "ask" {
		p.Judge, p.once = l.step.Judge, true
		p.why = errors.Join(p.why, r.Reason)
	}
	return r
}

// permitAsked decides on a call that acts outside this computer, which may not be undone. No mode lets one through: the
// person is asked, or the judge whether they asked for it and whether it is indispensable.
func (l *live) permitAsked(ctx context.Context, p Pending, args json.RawMessage) (string, error) {
	mode := l.under.mode
	d, err := l.decision(p, mode)
	if err != nil {
		return "", err
	}
	tool := p.ruled()
	if p.Action == browserTool { // Its target is where it does something.
		tool = p.Tool
	}
	blocked := func(reason string) string { return lang.Say("도구 호출 막힘: %s — %s", tool, reason) }
	denied := func() string { return blocked(lang.Say("거부 규칙 %s %s", p.Action, d.Rule.Target)) }
	if d.Effect == "deny" {
		return denied(), nil
	}
	if out, err := l.priorDecline(ctx, &p, d.Effect); out != "" || err != nil {
		return out, err
	}
	if kept, err := l.kept(l.c, p); err != nil || kept != nil {
		return "", err
	}
	if out, err := l.confirmExternal(ctx, p, args, d, tool); err != nil || out != "" {
		return out, err
	}
	d, err = l.decision(p, mode)
	if err == nil && d.Effect == "deny" {
		return denied(), nil
	}
	return "", err
}

func (l *live) confirmExternal(ctx context.Context, p Pending, args json.RawMessage, d permission.Decision, tool string) (string, error) {
	ask := p.fixed || d.Effect == "ask"
	if !ask {
		r := l.reviewExternal(ctx, &p, tool, args)
		if r.Effect == "deny" {
			return lang.Say("도구 호출 막힘: %s — %s", tool, r.Reason.Error()), nil
		}
		ask = r.Effect == "ask"
	}
	if ask {
		p.Kind, p.Rule = "permission", d.Rule
		out, err := l.ask(ctx, &p)
		if errors.Is(err, errWords) {
			return "error: " + err.Error(), nil
		}
		return out, err
	}
	return "", nil
}
