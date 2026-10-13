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

// Judge is the engine's classifier boundary; a nil dependency disables judging.
type Judge interface {
	Nouls(context.Context, string, []codex.JudgeQuestion) (map[string]float64, codex.JudgeUsage, error)
}

type relevantNote struct {
	Paths       []string        `json:"paths,omitempty"`
	Scores      []float64       `json:"scores,omitempty"`
	Candidates  int             `json:"candidates"`
	Named       int             `json:"named"`
	Requests    int             `json:"requests"`
	InputTokens int             `json:"input_tokens"`
	MS          int64           `json:"ms"`
	Skipped     string          `json:"skipped,omitempty"`
	Error       string          `json:"error,omitempty"`
	Selection   string          `json:"selection,omitempty"`
	Input       *judgeInputNote `json:"input,omitempty"`
}

func (e *Engine) selectRelevant(ctx context.Context, a *attemptState) error {
	a.packet.RelevantFiles = ""
	if a.round != 1 || a.conversation != nil || curatorTask(a.task.GoalID) {
		return nil
	}
	start := e.deps.Clock.Now()
	bounded, cancel := e.deps.Clock.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	note, section, err := e.rankRelevant(bounded, a)
	note.MS = e.deps.Clock.Now().Sub(start).Milliseconds()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, ErrJudgeOff) && note.Named == 0 {
		return nil
	}
	if err != nil && !errors.Is(err, ErrJudgeOff) {
		note.Error = err.Error()
		// The cap WARN is logged once per month by judgeAdmit.
		if !errors.Is(err, errJudgeCap) {
			e.deps.Logger.Warn("relevant files skipped", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", a.stage, "reason", note.Error)
		}
	}
	a.packet.RelevantFiles = section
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
	start := e.deps.Clock.Now()
	files, err := e.deps.Git.BaseTreeFiles(ctx, a.base)
	if err != nil {
		return note, "", err
	}
	candidates := relevantCandidates(files)
	note.Candidates = len(candidates)
	text := a.packet.GoalSpec + "\n" + a.task.Spec
	pick := relevantPick(candidates, text)
	note.Named, note.Skipped = pick.named, pick.skipped
	if pick.named == 0 && a.judgeInput.inputError() == nil && !e.judgeReady() {
		return note, "", ErrJudgeOff
	}
	if pick.skipped != "" {
		return note, "", nil
	}
	questions, summaries, err := e.relevantQuestions(ctx, a.base, pick.pool)
	if err != nil {
		return note, "", err
	}
	scores := map[string]float64{}
	for _, name := range pick.pool {
		scores[name] = pathBonus(name, text)
	}
	if pick.judge && len(pick.pool) <= 600 {
		var answers map[string]float64
		answers, err = e.relevantAnswers(ctx, a, questions, &note, start)
		if err == nil {
			for name, value := range answers {
				scores[name] += value
			}
		}
	}
	if err != nil && pick.named == 0 {
		return note, "", err
	}
	sortRelevant(pick.pool, scores)
	note.Paths = pick.pool[:min(pick.limit, len(pick.pool))]
	for _, name := range note.Paths {
		note.Scores = append(note.Scores, scores[name])
	}
	return note, relevantSection(note.Paths, summaries), err
}

func relevantCandidates(files []string) []string {
	candidates := []string{}
	for _, name := range files {
		if relevantCandidate(name) {
			candidates = append(candidates, name)
		}
	}
	return candidates
}

// relevantPick separates deterministic named selection from pools needing ranking.
func relevantPick(candidates []string, text string) relevantPlan {
	pick := relevantPlan{limit: 20}
	scores := map[string]float64{}
	for _, name := range candidates {
		scores[name] = pathBonus(name, text)
		if scores[name] >= 1 {
			pick.pool = append(pick.pool, name)
		}
	}
	pick.named = len(pick.pool)
	pick.judge = pick.named == 0 || pick.named > 20
	if pick.named == 0 {
		pick.pool = append([]string(nil), candidates...)
		pick.limit = 10
		if len(candidates) == 0 {
			pick.skipped = "none"
		} else if len(candidates) > 600 {
			pick.skipped = "too_many"
		}
	}
	sortRelevant(pick.pool, scores)
	return pick
}

type relevantPlan struct {
	pool    []string
	limit   int
	judge   bool
	named   int
	skipped string
}

func sortRelevant(paths []string, scores map[string]float64) {
	sort.Slice(paths, func(i, j int) bool {
		if scores[paths[i]] == scores[paths[j]] {
			return paths[i] < paths[j]
		}
		return scores[paths[i]] > scores[paths[j]]
	})
}

func (e *Engine) relevantQuestions(ctx context.Context, base string, pool []string) ([]codex.JudgeQuestion, map[string][]string, error) {
	questions := make([]codex.JudgeQuestion, 0, len(pool))
	summaries := map[string][]string{}
	for _, name := range pool {
		data, err := e.deps.Git.FileAt(ctx, base, name)
		if err != nil {
			return nil, nil, err
		}
		summaries[name] = declarationHeads(name, data)
		questions = append(questions, codex.JudgeQuestion{ID: name,
			Instructions: judgeDataInstruction + "Doing the work in this Task requires reading or changing the file below.\n" + name + "\n" + strings.Join(summaries[name], "\n"),
			True:         "The Task names this file, its package, or a function/type in it, or describes behavior this file implements",
			False:        "The Task concerns other packages or behavior; this file is unrelated"})
	}
	return questions, summaries, nil
}

func (e *Engine) relevantAnswers(ctx context.Context, a *attemptState, questions []codex.JudgeQuestion, note *relevantNote, start time.Time) (map[string]float64, error) {
	if err := e.prepareJudgeInput(ctx, a); err != nil {
		return nil, err
	}
	if a.judgeInput.err != nil {
		note.Selection = "input_error"
		return nil, a.judgeInput.err
	}
	var answers map[string]float64
	err := e.judgeCall(ctx, "relevant_files", a.task.GoalID, a.task.ID, a.runID, func(ctx context.Context) (codex.JudgeUsage, error) {
		var usage codex.JudgeUsage
		var err error
		note.Input = e.judgeCallInput(a, questions)
		answers, usage, err = e.deps.Judge.Nouls(ctx, note.Input.State, questions)
		note.Requests, note.InputTokens = usage.Requests, usage.InputTokens
		return usage, err
	})
	if ctx.Err() != nil || e.deps.Clock.Now().Sub(start) >= 60*time.Second {
		return nil, fmt.Errorf("selection exceeded 60 seconds")
	}
	if err != nil {
		return nil, err
	}
	for _, q := range questions {
		value, ok := answers[q.ID]
		if !ok || !(value >= 0 && value <= 1) {
			return nil, fmt.Errorf("judge omitted or returned invalid answer")
		}
	}
	return answers, nil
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
