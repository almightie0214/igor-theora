package conversation

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
)

// Only a person's answer is a prohibition. A rule or an automatic judgment
// is evaluated again against the actual inputs, scope and recent attempts.
type decline struct {
	reason string
	later  bool
	choice judge.Choice
}

// Match what the person declined, regardless of the caller or transport.
// A refusal never grants access, even if the path has since changed.
func (l *live) declineKey(p Pending) string {
	switch p.Action {
	case "read", "write":
		return p.Action + ":" + fileio.NormalizedPath(permission.Absolute(l.c.Folder, l.Profile, p.Target))
	case "shell":
		return fingerprint(p.Action, fileio.NormalizedPath(p.Dir), strings.TrimSpace(p.Target), p.Stdin, p.Env)
	case "mcp", "web", "theora", browserTool, computerTool:
		if p.Kind != "permission" {
			l.describe(&p)
		}
		return fingerprint(p.Action, p.Tool, p.Target, p.Request, p.Summary)
	}
	return ""
}

// Read the latest denial per operation. Invalidate the index on
// delivery or a card answer, not on assistant messages or tool results.
func (l *live) recentDeclines() (map[string]decline, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.declines != nil {
		return l.declines, nil
	}
	rows, err := l.Store.PermissionDeclines(l.c.ID)
	if err != nil {
		return nil, err
	}
	found := make(map[string]decline)
	for _, row := range rows {
		var card Pending
		var answer Answer
		if err := json.Unmarshal(row.Card, &card); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(row.Data, &answer); err != nil {
			return nil, err
		}
		key := l.declineKey(card)
		if _, seen := found[key]; !seen && key != "" {
			found[key] = decline{answer.Reason, row.LaterInput, declinedChoice(card, answer)}
		}
	}
	l.declines = found
	return found, nil
}

// A later message is not itself consent. The shared intent judge can tell
// whether the person has since asked for this operation. Even then all the
// ordinary permission checks, including mandatory questions, still apply.
func (l *live) priorDecline(ctx context.Context, p *Pending, effect string) (string, error) {
	previous, err := l.recentDeclines()
	if err != nil || len(previous) == 0 {
		return "", err
	}
	d, found := previous[l.declineKey(*p)]
	if !found {
		return "", nil
	}
	if d.later {
		// Use the existing review when one is due. It has the actual scope,
		// backups and risks that an intent-only question would miss.
		p.declined = &d.choice
		if effect == "judge" {
			return "", nil
		}
		args, _ := json.Marshal(map[string]string{"target": p.Target, "dir": p.Dir})
		tool := p.Tool
		if p.Action == "mcp" {
			tool, args = p.Target, json.RawMessage(p.arguments)
		}
		call, err := l.requestedCall(ctx, tool, args)
		if err != nil {
			return "", err
		}
		call.Conversation = p.withDecline(call.Conversation)
		r := l.actionJudge(p.under != nil).ReviewExternal(ctx, call)
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if r.Effect == "allow" {
			return "", nil
		}
		if r.Model == "" {
			if effect != "ask" {
				p.fixed, p.why = true, r.Reason
			}
			return "", nil
		}
		if r.Effect == "deny" && p.under != nil {
			l.recordRuling(*p, r)
		}
	}
	return humanDenial(d.reason), nil
}

func (p Pending) withDecline(words []judge.Word) []judge.Word {
	choice := p.declined
	if choice == nil {
		return words
	}
	for _, word := range words {
		if word.Declined == choice.Declined && word.Reason == choice.Reason {
			return words
		}
	}
	return append([]judge.Word{{Role: "human", Choice: *choice}}, words...)
}

func humanDenial(reason string) string {
	if reason != "" {
		return "error: " + lang.Say("사람이 거부함: %s", reason)
	}
	return "error: " + lang.Say("사람이 거부함")
}
