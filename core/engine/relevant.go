package engine

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Judge is the engine's classifier boundary; a nil dependency disables selection.
type Judge interface {
	Nouls(context.Context, string, []codex.JudgeQuestion) (map[string]float64, codex.JudgeUsage, error)
	Choice(context.Context, string, codex.JudgeChoice) (string, float64, codex.JudgeUsage, error)
}

type relevantNote struct {
	Paths       []string  `json:"paths,omitempty"`
	Scores      []float64 `json:"scores,omitempty"`
	Candidates  int       `json:"candidates"`
	Requests    int       `json:"requests"`
	InputTokens int       `json:"input_tokens"`
	MS          int64     `json:"ms"`
	Skipped     string    `json:"skipped,omitempty"`
	Error       string    `json:"error,omitempty"`
}

func (e *Engine) selectRelevant(ctx context.Context, a *attemptState) error {
	a.packet.RelevantFiles = ""
	if !e.judgeReady() || a.round != 1 || a.conversation != nil || curatorTask(a.task.GoalID) {
		return nil
	}
	start := e.deps.Clock.Now()
	bounded, cancel := e.deps.Clock.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	note, section, err := e.rankRelevant(bounded, a)
	note.MS = e.deps.Clock.Now().Sub(start).Milliseconds()
	if bounded.Err() != nil || note.MS >= 60000 {
		err = fmt.Errorf("selection exceeded 60 seconds")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, ErrJudgeOff) {
		return nil
	}
	if err != nil {
		note = relevantNote{Error: err.Error()}
		// The cap WARN is logged once per month by judgeAdmit.
		if !errors.Is(err, errJudgeCap) {
			e.deps.Logger.Warn("relevant files skipped", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", a.stage, "reason", note.Error)
		}
	} else {
		a.packet.RelevantFiles = section
	}
	e.relevantNote(ctx, a, "relevant_files", note)
	return nil
}

func (e *Engine) relevantNote(ctx context.Context, a *attemptState, key string, value any) {
	if err := e.writeNote(ctx, a.runID, map[string]any{key: value}); err != nil {
		e.deps.Logger.Warn("relevant files note failed", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", a.stage, "reason", err.Error())
	}
}

func (e *Engine) rankRelevant(ctx context.Context, a *attemptState) (relevantNote, string, error) {
	note := relevantNote{}
	files, err := e.deps.Git.BaseTreeFiles(ctx, a.base)
	if err != nil {
		return note, "", err
	}
	candidates := []string{}
	for _, name := range files {
		if relevantCandidate(name) {
			candidates = append(candidates, name)
		}
	}
	note.Candidates = len(candidates)
	if len(candidates) == 0 {
		note.Skipped = "none"
		return note, "", nil
	}
	if len(candidates) > 600 {
		note.Skipped = "too_many"
		return note, "", nil
	}
	questions := make([]codex.JudgeQuestion, 0, len(candidates))
	summaries := map[string][]string{}
	for _, name := range candidates {
		data, err := e.deps.Git.FileAt(ctx, a.base, name)
		if err != nil {
			return note, "", err
		}
		summaries[name] = declarationHeads(name, data)
		questions = append(questions, codex.JudgeQuestion{ID: name,
			Instructions: "Doing the work in this Task requires reading or changing the file below.\n" + name + "\n" + strings.Join(summaries[name], "\n"),
			True:         "The Task names this file, its package, or a function/type in it, or describes behavior this file implements",
			False:        "The Task concerns other packages or behavior; this file is unrelated"})
	}
	text := []rune(a.task.Spec)
	var answers map[string]float64
	err = e.judgeCall(ctx, "relevant_files", a.task.GoalID, a.task.ID, a.runID, func(ctx context.Context) (codex.JudgeUsage, error) {
		var usage codex.JudgeUsage
		var err error
		answers, usage, err = e.deps.Judge.Nouls(ctx, "# Task\n"+string(text[:min(6000, len(text))]), questions)
		note.Requests, note.InputTokens = usage.Requests, usage.InputTokens
		return usage, err
	})
	if err != nil {
		return note, "", err
	}
	scores := map[string]float64{}
	for _, name := range candidates {
		value, ok := answers[name]
		if !ok || value < 0 || value > 1 {
			return note, "", fmt.Errorf("judge omitted or returned invalid answer")
		}
		scores[name] = value + pathBonus(name, a.packet.GoalSpec+"\n"+a.task.Spec)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if scores[candidates[i]] == scores[candidates[j]] {
			return candidates[i] < candidates[j]
		}
		return scores[candidates[i]] > scores[candidates[j]]
	})
	note.Paths = candidates[:min(10, len(candidates))]
	for _, name := range note.Paths {
		note.Scores = append(note.Scores, scores[name])
	}
	return note, relevantSection(note.Paths, summaries), nil
}

func pathBonus(name, text string) float64 {
	if strings.Contains(text, name) {
		return 2
	}
	if strings.Contains(text, path.Base(name)) {
		return 1
	}
	dir := path.Dir(name)
	if dir != "." && strings.Contains(text, dir+"/") {
		return .5
	}
	return 0
}

func relevantSection(paths []string, summaries map[string][]string) string {
	var b strings.Builder
	b.WriteString("Candidates ranked by a classifier from the Task text. Read before relying on them; other files may matter. The repository is the source of truth.\n")
	for _, name := range paths {
		fmt.Fprintf(&b, "\n- %s\n", name)
		for _, head := range summaries[name] {
			fmt.Fprintf(&b, "  %s\n", head)
		}
	}
	return b.String()
}
