package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/graph"
)

const (
	lessonsFallbackRunes = 12000
	lessonsPairsMaxRunes = 8000
)

type lessonsNote struct {
	Given *lessonsGiven `json:"lessons_given"`
	Text  string        `json:"lessons_text"`
}
type lessonsGiven struct {
	Digest       string             `json:"digest"`
	SharedDigest string             `json:"shared_digest"`
	SharedTypes  []string           `json:"shared_types"`
	Pairs        []string           `json:"pairs"`
	Types        []string           `json:"types"`
	Scores       map[string]float64 `json:"scores,omitempty"`
	Fallback     string             `json:"fallback"`
	Selection    string             `json:"selection,omitempty"`
	Error        string             `json:"error,omitempty"`
	Input        *judgeInputNote    `json:"input,omitempty"`
	Requests     int                `json:"requests"`
	InputTokens  int                `json:"input_tokens"`
	MS           int64              `json:"ms"`
}

func (e *Engine) lessonsDir() string {
	return filepath.Join(e.deps.ProjectPath, ".theora", "lessons")
}

// Notes keep role-specific instructions stable across rounds and resets.
func (e *Engine) readLessons(ctx context.Context, a *attemptState, _ string) string {
	return e.readRoleLessons(ctx, a, "implementer")
}

func (e *Engine) reviewerLessons(ctx context.Context, a *attemptState) string {
	if a.stage != "review" && a.stage != "goal_review" {
		return ""
	}
	selection := *a
	selection.judgeInput = nil
	if a.stage == "goal_review" {
		goal, err := e.deps.Store.Goal(ctx, a.task.GoalID)
		if err != nil {
			selection.judgeInput = &judgeInput{err: err}
		} else {
			selection.packet.GoalTitle = goal.Title
			selection.task.Spec = goal.Spec
			for _, merge := range a.goalMerges {
				selection.task.Spec += "\n\n" + merge.Task.Title + "\n" + merge.Task.Spec
			}
		}
	}
	if err := e.prepareJudgeInput(ctx, &selection); err != nil {
		e.lessonsWarn(a, err.Error())
		return ""
	}
	return e.readRoleLessons(ctx, &selection, "reviewer")
}

func (e *Engine) readRoleLessons(ctx context.Context, a *attemptState, role string) string {
	note, runID, err := e.lessonSnapshot(ctx, a, role)
	if err != nil {
		e.lessonsWarn(a, err.Error())
		return ""
	}
	if runID != 0 {
		if role == "reviewer" && a.runID != runID {
			e.saveLessons(ctx, a, note)
		}
		return note.Text
	}
	dir := e.lessonsDir()
	if role == "reviewer" {
		dir = filepath.Join(dir, role)
	}
	body, through := e.lessonDigest(a, dir, "digest")
	intro, types := splitLessonTypes(body)
	sharedIntro, sharedTypes, sharedThrough := e.sharedLessonTypes(a, role)
	if body == "" {
		intro = sharedIntro
	}
	types = append(types, sharedTypes...)
	given := &lessonsGiven{Digest: through, SharedDigest: sharedThrough, SharedTypes: []string{}, Types: []string{}, Selection: "none"}
	body = intro
	if body != "" || len(types) > 0 {
		body = e.pickLessons(ctx, a, role, intro, types, given)
	}
	pairs, err := lessonPairs(dir)
	if err != nil {
		e.lessonsWarn(a, err.Error())
	}
	ids := selectLessons(a.task, pairs)
	given.Pairs = ids
	if len(ids) > 0 {
		body += "\n\n# Lessons from the same files\n\n"
		for _, id := range ids {
			body += pairs[id].text
		}
	}
	body = strings.TrimSpace(body)
	if a.stage == "prepare" || role == "reviewer" {
		e.saveLessons(ctx, a, lessonsNote{Given: given, Text: body})
	}
	return body
}

func (e *Engine) saveLessons(ctx context.Context, a *attemptState, note lessonsNote) {
	if a.runID != 0 {
		if err := e.writeNote(ctx, a.runID, note); err != nil {
			e.lessonsWarn(a, err.Error())
		}
	}
}

type lessonType struct {
	id, text, when string
	count          int
}

func splitLessonTypes(body string) (string, []lessonType) {
	parts := strings.Split("\n"+body, "\n## ")
	types := []lessonType{}
	for _, block := range parts[1:] {
		heading, tail, _ := strings.Cut(block, "\n")
		id, count, _ := strings.Cut(strings.TrimSpace(heading), " (")
		n, _ := strconv.Atoi(strings.TrimSuffix(count, ")"))
		_, condition, _ := strings.Cut(tail, "- When: ")
		when, _, _ := strings.Cut(condition, "\n")
		types = append(types, lessonType{id: id, count: n, when: strings.TrimSpace(when), text: "## " + strings.TrimSpace(block)})
	}
	return strings.TrimSpace(parts[0]), types
}

func (e *Engine) pickLessons(ctx context.Context, a *attemptState, role, intro string, types []lessonType, given *lessonsGiven) string {
	start := e.deps.Clock.Now()
	defer func() { given.MS = e.deps.Clock.Now().Sub(start).Milliseconds() }()
	var err error
	if (a.stage != "prepare" && role != "reviewer") || a.runID == 0 {
		err = errors.New("not_prepare")
	} else if a.judgeInput.inputError() != nil {
		given.Selection, given.Error = "input_error", a.judgeInput.err.Error()
		err = errors.New("input_error")
	} else if len(types) > 0 {
		given.Selection = "below_threshold"
		given.Scores, err = e.lessonScores(ctx, a, types, given)
	} else if !e.judgeReady() {
		err = ErrJudgeOff
	}
	if err != nil {
		given.Fallback = err.Error()
		e.deps.Logger.Warn("lessons judge skipped", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "reason", given.Fallback)
		intro = string([]rune(intro)[:min(lessonsFallbackRunes, utf8.RuneCountInString(intro))])
	}
	sort.Slice(types, func(i, j int) bool {
		left, right := types[i], types[j]
		if given.Scores[left.id] != given.Scores[right.id] {
			return given.Scores[left.id] > given.Scores[right.id]
		}
		if left.count != right.count {
			return left.count > right.count
		}
		return left.id < right.id
	})
	for _, typ := range types {
		if err == nil && given.Scores[typ.id] < .7 {
			continue
		}
		next := strings.TrimSpace(intro + "\n\n" + typ.text)
		if err != nil && utf8.RuneCountInString(next) > lessonsFallbackRunes {
			continue
		}
		intro = next
		given.Types = append(given.Types, typ.id)
		if strings.HasPrefix(typ.id, "shared/") {
			given.SharedTypes = append(given.SharedTypes, strings.TrimPrefix(typ.id, "shared/"))
		}
	}
	lessonsOutcome(given, err)
	return intro
}

func lessonsOutcome(given *lessonsGiven, err error) {
	if err == nil {
		if len(given.Types) > 0 {
			given.Selection = "ranked"
		}
	} else if given.Selection != "input_error" {
		given.Selection, given.Error = "judge_error", err.Error()
		if errors.Is(err, ErrJudgeOff) {
			given.Selection = "judge_off"
		}
	}
}

func (e *Engine) lessonScores(ctx context.Context, a *attemptState, types []lessonType, given *lessonsGiven) (map[string]float64, error) {
	questions := make([]codex.JudgeQuestion, 0, len(types))
	for _, typ := range types {
		questions = append(questions, codex.JudgeQuestion{ID: typ.id,
			Instructions: judgeDataInstruction + "Does this When condition apply to work the current Task must directly perform or to fixing a current finding? When: " + typ.when,
			True:         "The required implementation or verification (including explicitly required regression tests) satisfies the condition, or a current finding directly concerns this failure mode; there is a work connection beyond shared filenames or terms.",
			False:        "The condition appears only in another Task, reference, history, quotation, or an allowed-path list, or the supplied data gives no evidence it applies to the current work."})
	}
	start := e.deps.Clock.Now()
	bounded, cancel := e.deps.Clock.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var answers map[string]float64
	err := e.judgeCall(bounded, "lessons", a.task.GoalID, a.task.ID, a.runID, func(ctx context.Context, judge Judge, settings *config.Judge) (codex.Usage, error) {
		var usage codex.Usage
		var err error
		given.Input = e.judgeCallInput(a, questions, settings)
		answers, usage, err = judge.Nouls(ctx, given.Input.State, questions)
		given.Requests, given.InputTokens = 1, usage.Input
		if ctx.Err() != nil || e.deps.Clock.Now().Sub(start) >= 60*time.Second {
			return usage, fmt.Errorf("selection exceeded 60 seconds")
		}
		if err != nil {
			return usage, err
		}
		for _, q := range questions {
			value, ok := answers[q.ID]
			if !ok || !(value >= 0 && value <= 1) {
				return usage, fmt.Errorf("judge omitted or returned invalid answer")
			}
		}
		return usage, nil
	})
	if err != nil {
		return nil, err
	}
	return answers, nil
}

func (e *Engine) lessonSnapshot(ctx context.Context, a *attemptState, role string) (lessonsNote, int64, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return lessonsNote{}, 0, err
	}
	stage := "prepare"
	if role == "reviewer" {
		stage = a.stage
	}
	for _, run := range runs {
		if run.Stage != stage || run.ParentRun != 0 {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return lessonsNote{}, 0, err
		}
		for _, event := range events {
			var note lessonsNote
			if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Given != nil {
				return note, run.ID, nil
			}
		}
	}
	return lessonsNote{}, 0, nil
}

func (e *Engine) lessonsWarn(a *attemptState, reason string) {
	e.deps.Logger.Warn("lessons skipped", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", a.stage, "reason", reason)
}

func (e *Engine) lessonDigest(a *attemptState, dir, source string) (string, string) {
	data, err := fileio.ReadFile(filepath.Join(dir, "digest.md"))
	if source == "shared digest" && errors.Is(err, os.ErrNotExist) {
		return "", ""
	}
	if err != nil {
		e.lessonsWarn(a, source+" read failed: "+err.Error())
		return "", ""
	}
	body, reason := parseDigest(string(data))
	if reason != "" {
		e.lessonsWarn(a, source+": "+reason)
		return "", ""
	}
	first, _, _ := strings.Cut(string(data), "\n")
	through := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSuffix(first, "\r"), "<!-- theora-lessons through="), " -->")
	return body, through
}

func parseDigest(text string) (string, string) {
	if !utf8.ValidString(text) {
		return "", "not valid UTF-8"
	}
	first, body, _ := strings.Cut(text, "\n")
	if !regexp.MustCompile(`^<!-- theora-lessons through=[0-9]+ -->$`).MatchString(strings.TrimSuffix(first, "\r")) {
		return "", "first line has an invalid lessons through marker"
	}
	return strings.TrimSpace(body), ""
}

type lessonPair struct {
	text  string
	files []string
	order int
}

// Newest recorded pairs whose file is within a touches prefix, under a separate 8,000-rune budget.
func selectLessons(task graph.Task, pairs map[string]lessonPair) []string {
	ids := orderedLessons(pairs)
	chosen := []string{}
	size := 0
	for _, id := range ids {
		pair := pairs[id]
		if !lessonTouches(task.Touches, pair.files...) {
			continue
		}
		n := utf8.RuneCountInString(pair.text)
		if size+n > lessonsPairsMaxRunes {
			break
		}
		chosen = append(chosen, id)
		size += n
	}
	return chosen
}

func parseLessonPair(block string) (string, lessonPair, error) {
	id, _, _ := strings.Cut(block, "\n")
	text := "## " + strings.TrimRight(block, "\n") + "\n\n"
	_, tail, _ := strings.Cut(text, "\n- file: ")
	file, _, _ := strings.Cut(tail, "\n")
	if at := strings.LastIndex(file, ":"); at >= 0 {
		file = file[:at]
	}
	files := []string{file}
	if _, tail, found := strings.Cut(text, "\n- files: "); found {
		line, _, _ := strings.Cut(tail, "\n")
		if err := json.Unmarshal([]byte(line), &files); err != nil {
			return "", lessonPair{}, err
		}
	}
	return id, lessonPair{text: text, files: files}, nil
}

func (e *Engine) lessonPairs() (map[string]lessonPair, error) {
	return lessonPairs(e.lessonsDir())
}

func lessonPairs(dir string) (map[string]lessonPair, error) {
	pairs := map[string]lessonPair{}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return pairs, nil
	}
	if err != nil {
		return pairs, err
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() != "pairs.md" && !strings.HasSuffix(entry.Name(), ".pairs.md") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		for _, block := range strings.Split("\n"+string(data), "\n## ")[1:] {
			id, pair, err := parseLessonPair(block)
			if err != nil {
				return nil, err
			}
			pairs[id] = pair
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "log"))
	if errors.Is(err, os.ErrNotExist) {
		return pairs, nil
	}
	if err != nil {
		return nil, err
	}
	for index, id := range strings.Fields(string(data)) {
		if pair, ok := pairs[id]; ok {
			pair.order = index + 1
			pairs[id] = pair
		}
	}
	return pairs, nil
}
