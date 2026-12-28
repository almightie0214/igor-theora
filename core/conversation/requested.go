package conversation

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/store"
)

// Keep the user's latest words whole. Earlier words and explicit choices explain
// follow-ups but cannot stand in for the current request.
func (l *live) requestedCall(ctx context.Context, tool string, args json.RawMessage) (judge.Call, error) {
	first := l.humanTurn()
	call := judge.Call{Tool: tool, Arguments: args, Project: filepath.Base(l.c.Project)}
	request, err := l.Store.TurnWords(l.c.ID, first)
	if err != nil {
		return call, err
	}
	call.Request = store.HideKeys(request)
	rows, err := l.Store.RequestContext(l.c.ID, first)
	if err != nil {
		return call, err
	}
	for _, row := range rows {
		if row.Earlier != "" {
			// Do not retain a truncated instruction or revive a request across a missing correction.
			if utf8.RuneCountInString(row.Earlier) > 1000 {
				call.Context = nil
				continue
			}
			call.Context = append(call.Context, judge.RequestPart{Earlier: store.HideKeys(row.Earlier)})
		} else if len(row.Card) > 0 {
			parts, err := answeredParts(row)
			if err != nil {
				return call, err
			}
			call.Context = append(call.Context, parts...)
		}
	}
	if server, _, ok := strings.Cut(tool, "/"); ok {
		l.mu.Lock()
		host := l.mcp.servers[server].GitHub()
		l.mu.Unlock()
		if host != "" {
			l.githubContext(ctx, host, &call)
		}
	}
	return call, nil
}

// Only the local Git configuration identifies this repository. The arguments
// are the proposed destination, not evidence that it is the current project.
func (l *live) githubContext(ctx context.Context, host string, call *judge.Call) {
	_, branch, err := l.ProjectBranch(ctx, l.c.Folder)
	if err != nil || branch == "" {
		return
	}
	call.Branch = branch
	place, err := (projectIndex{top: l.c.Folder}).place(ctx)
	parts := strings.Split(place, "/")
	if err == nil && len(parts) == 3 && strings.EqualFold(parts[0], host) {
		call.Repository = place
	}
}

func answeredParts(row store.RequestPart) ([]judge.RequestPart, error) {
	var card Pending
	var answer Answer
	if err := json.Unmarshal(row.Card, &card); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(row.Answer, &answer); err != nil {
		return nil, err
	}
	if card.Kind == "plan" {
		return []judge.RequestPart{{ThisTurn: row.ThisTurn, Plan: store.HideKeys(card.Name)}}, nil
	}
	var parts []judge.RequestPart
	for _, q := range card.Questions {
		part := judge.RequestPart{ThisTurn: row.ThisTurn, Question: store.HideKeys(q.Question), Descriptions: map[string]string{}}
		for _, value := range answer.Answers[q.Question] {
			text := store.HideKeys(value)
			part.Answers = append(part.Answers, text)
			for _, option := range q.Options {
				if option.Label == value {
					part.Descriptions[text] = store.HideKeys(option.Description)
				}
			}
		}
		if len(part.Answers) > 0 {
			parts = append(parts, part)
		}
	}
	return parts, nil
}
