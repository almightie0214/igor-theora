package conversation

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/store"
)

// External calls use the same human instructions as local actions, never assistant replies.
func (l *live) requestedCall(ctx context.Context, tool string, args json.RawMessage) (judge.Call, error) {
	words, err := l.recentJudgeWords(ctx, false)
	if err != nil {
		return judge.Call{}, err
	}
	call := judge.Call{Tool: tool, Arguments: args, Project: filepath.Base(l.c.Project), Conversation: words}
	if server, _, ok := strings.Cut(tool, "/"); ok {
		l.mu.Lock()
		host := l.mcp.servers[server].GitHub()
		l.mu.Unlock()
		if host != "" {
			l.githubContext(ctx, host, &call)
		}
	}
	call.Attempts, err = l.attempts()
	return call, err
}

// attempts supplies only bounded, redacted observations, not scripts, file contents or prior model output.
func (l *live) attempts() ([]judge.Attempt, error) {
	rows, err := l.Store.RecentAttempts(l.c.ID)
	if err != nil {
		return nil, err
	}
	attempts := make([]judge.Attempt, 0, len(rows))
	for _, row := range slices.Backward(rows) {
		var s Step
		if err := json.Unmarshal(row, &s); err != nil {
			return nil, err
		}
		a := judge.Attempt{Tool: s.Name, Target: store.Line(s.Target, 180), Status: s.Status, Exit: s.Exit}
		if s.Kind == "browser" || s.Kind == "computer" {
			a.Target = store.Line(s.Site+" "+s.App+" "+s.Did, 180)
		}
		if a.Status == "" {
			a.Status = "ran"
		}
		attempts = append(attempts, a)
	}
	return attempts, nil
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

func declinedChoice(card Pending, answer Answer) judge.Choice {
	return judge.Choice{Declined: store.Line(card.Tool+" "+card.Dir+" "+card.Target+" "+card.Summary, 500), Reason: store.Line(answer.Reason, 300)}
}

// choicesOf tells what the person said to a card, for every judge that asks what they want.
func choicesOf(asked, answered json.RawMessage) ([]judge.Choice, error) {
	var card Pending
	var answer Answer
	if err := json.Unmarshal(asked, &card); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(answered, &answer); err != nil {
		return nil, err
	}
	if card.Kind == "permission" && answer.Decision == "deny" {
		return []judge.Choice{declinedChoice(card, answer)}, nil
	}
	if card.Kind == "plan" {
		return []judge.Choice{{Plan: store.HideKeys(card.Name)}}, nil
	}
	var choices []judge.Choice
	for _, q := range card.Questions {
		choice := judge.Choice{Question: store.HideKeys(q.Question), Descriptions: map[string]string{}}
		for _, value := range answer.Answers[q.Question] {
			text := store.HideKeys(value)
			choice.Answers = append(choice.Answers, text)
			for _, option := range q.Options {
				if option.Label == value {
					choice.Descriptions[text] = store.HideKeys(option.Description)
				}
			}
		}
		if len(choice.Answers) > 0 {
			choices = append(choices, choice)
		}
	}
	return choices, nil
}
