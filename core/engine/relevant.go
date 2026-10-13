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
	BaseCommit    string             `json:"base_commit,omitempty"`
	Paths         []string           `json:"paths,omitempty"`
	Scores        []float64          `json:"scores,omitempty"`
	Candidates    int                `json:"candidates"`
	Named         int                `json:"named"`
	Requests      int                `json:"requests"`
	InputTokens   int                `json:"input_tokens"`
	MS            int64              `json:"ms"`
	Skipped       string             `json:"skipped,omitempty"`
	Error         string             `json:"error,omitempty"`
	Selection     string             `json:"selection,omitempty"`
	Input         *judgeInputNote    `json:"input,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Bonuses       map[string]float64 `json:"bonuses,omitempty"`
	Direct        []string           `json:"direct,omitempty"`
	Truncated     int                `json:"truncated,omitempty"`
}

func (e *Engine) selectRelevant(ctx context.Context, a *attemptState) error {
	a.packet.RelevantFiles = ""
	if a.round != 1 || a.conversation != nil || curatorTask(a.task.GoalID) {
		return nil
	}
	stored, base, err := e.relevantRecord(ctx, a)
	if err != nil {
		return err
	}
	if stored != nil {
		stored.BaseCommit = base
		section, err := e.relevantSectionAt(ctx, stored, base)
		if err != nil {
			return err
		}
		a.packet.RelevantFiles = section
		e.relevantNote(ctx, a, "relevant_files", stored)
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
	note := relevantNote{Selection: "judge_error", BaseCommit: a.base}
	start := e.deps.Clock.Now()
	if err := e.prepareJudgeInput(ctx, a); err != nil {
		return note, "", err
	}
	files, err := e.deps.Git.BaseTreeFiles(ctx, a.base)
	if err != nil {
		return note, "", err
	}
	candidates := relevantCandidates(files)
	note.Candidates = len(candidates)
	text := a.task.Spec
	if a.task.ID == "goal-review" {
		text = ""
	}
	pick := relevantTargets(candidates, text, a)
	note.Named, note.Skipped, note.Direct = pick.named, pick.skipped, pick.direct
	if pick.named == 0 && relevantDocuments(files, a) {
		note.Selection = "documents_only"
		return note, "", nil
	}
	if pick.skipped != "" {
		note.Selection = pick.skipped
		return note, "", nil
	}
	if pick.named == 0 && a.judgeInput.inputError() == nil && !e.judgeReady() {
		note.Selection = "judge_off"
		return note, "", ErrJudgeOff
	}
	questions, summaries, err := e.relevantQuestions(ctx, a.base, pick.pool)
	if err != nil {
		return note, "", err
	}
	scores, err := e.relevantScores(ctx, a, pick, text, questions, &note, start)
	if err != nil && pick.named == 0 {
		return note, "", err
	}
	note.Paths = relevantPaths(pick, scores, note.Probabilities)
	note.Truncated = max(0, len(pick.findings)-20)
	if len(note.Paths) == 0 {
		note.Selection = "below_threshold"
	}
	for _, name := range note.Paths {
		note.Scores = append(note.Scores, scores[name])
	}
	return note, relevantSection(note.Paths, summaries), err
}

func (e *Engine) relevantScores(ctx context.Context, a *attemptState, pick relevantPlan, text string, questions []codex.JudgeQuestion, note *relevantNote, start time.Time) (map[string]float64, error) {
	note.Bonuses = map[string]float64{}
	scores := map[string]float64{}
	for _, name := range pick.pool {
		note.Bonuses[name] = pathBonus(name, text)
		scores[name] = note.Bonuses[name]
	}
	note.Selection = "explicit"
	if !pick.judge {
		return scores, nil
	}
	if len(pick.pool) > 600 {
		note.Selection = "too_many"
		return scores, nil
	}
	answers, err := e.relevantAnswers(ctx, a, questions, note, start)
	relevantOutcome(note, err, pick.named)
	if err == nil {
		note.Probabilities = map[string]float64{}
		for _, q := range questions {
			note.Probabilities[q.ID] = answers[q.ID]
			scores[q.ID] += answers[q.ID]
		}
	}
	return scores, err
}

func relevantOutcome(note *relevantNote, err error, named int) {
	if err == nil {
		note.Selection = "discovered"
		if named > 0 {
			note.Selection = "ranked"
		}
	} else if errors.Is(err, ErrJudgeOff) {
		note.Selection = "judge_off"
	} else if note.Selection != "input_error" {
		note.Selection = "judge_error"
	}
}

// Seed only exact current targets; findings retain their source order.
func relevantTargets(candidates []string, text string, a *attemptState) relevantPlan {
	pick := relevantPick(candidates, text)
	present, direct := map[string]bool{}, map[string]bool{}
	for _, name := range candidates {
		present[name] = true
	}
	for _, finding := range a.judgeInput.findings {
		if present[finding.File] && !direct[finding.File] {
			pick.findings = append(pick.findings, finding.File)
			direct[finding.File] = true
		}
	}
	pick.direct = append([]string(nil), pick.findings...)
	if a.task.ID != "goal-review" {
		for _, name := range a.task.Touches {
			if present[name] && !direct[name] {
				pick.direct = append(pick.direct, name)
				direct[name] = true
			}
		}
	}
	if len(pick.direct) == 0 {
		return pick
	}
	pool := append([]string(nil), pick.direct...)
	for _, name := range candidates {
		if pathBonus(name, text) >= 1 && !direct[name] {
			pool = append(pool, name)
		}
	}
	pick.pool, pick.named, pick.limit = pool, len(pool), 20
	pick.judge, pick.skipped = len(pool) > 20, ""
	return pick
}

func relevantPaths(pick relevantPlan, scores, probabilities map[string]float64) []string {
	pool := []string{}
	for _, name := range pick.pool {
		if pick.named > 0 || probabilities[name] > .5 {
			pool = append(pool, name)
		}
	}
	sortRelevant(pool, scores)
	priority := map[string]int{}
	for i, name := range pick.findings {
		priority[name] = len(pick.findings) - i + 1
	}
	if probabilities == nil {
		for _, name := range pick.direct {
			if priority[name] == 0 {
				priority[name] = 1
			}
		}
	}
	sort.SliceStable(pool, func(i, j int) bool { return priority[pool[i]] > priority[pool[j]] })
	if len(pool) == 0 {
		return nil
	}
	return pool[:min(pick.limit, len(pool))]
}

func relevantDocuments(files []string, a *attemptState) bool {
	if a.judgeInput.inputError() != nil || len(a.task.Touches) == 0 || len(a.task.Allowed) == 0 {
		return false
	}
	present, directories := map[string]bool{}, map[string]bool{".": true}
	for _, name := range files {
		present[name] = true
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			directories[dir] = true
		}
	}
	for _, name := range append(append([]string{}, a.task.Touches...), a.task.Allowed...) {
		if !relevantDocumentPath(name, present, directories) {
			return false
		}
	}
	return true
}

func relevantDocumentPath(name string, present, directories map[string]bool) bool {
	if name == "" || path.IsAbs(name) || path.Clean(name) != name || strings.ContainsAny(name, "\\\\:*") || strings.HasPrefix(name, "../") || directories[name] {
		return false
	}
	switch path.Ext(name) {
	case ".md", ".txt", ".rst", ".adoc":
		return present[name] || directories[path.Dir(name)]
	}
	return false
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
	pool     []string
	limit    int
	judge    bool
	named    int
	skipped  string
	direct   []string
	findings []string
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
			Instructions: judgeDataInstruction + "To solve the current work or current findings, is it necessary to directly read or change the behavior implemented by this file?\n" + name + "\n" + strings.Join(summaries[name], "\n"),
			True:         "The behavior being implemented, called, or tested, or a current finding, has a concrete connection to this file's path or declarations",
			False:        "Only allowed scope, another Task, history, quotation, or similar words connect this file; or the supplied data does not establish a necessary connection"})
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
	if len(paths) == 0 {
		return ""
	}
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
