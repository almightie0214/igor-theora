package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/graph"
)

const (
	lessonsFile          = "theora.lessons.md" // The old curator Goal is replaced in lessons-curate.
	lessonsMaxRunes      = 12000
	lessonsPairsMaxRunes = 8000
)

type lessonsNote struct {
	Given *lessonsGiven `json:"lessons_given"`
	Text  string        `json:"lessons_text"`
}
type lessonsGiven struct {
	Digest string   `json:"digest"`
	Pairs  []string `json:"pairs"`
}

func (e *Engine) lessonsDir() string {
	return filepath.Join(e.deps.ProjectPath, ".theora", "lessons")
}

// The prepare note retains the exact instructions across rounds and resets,
// even when another Task appends pairs or the local digest changes.
func (e *Engine) readLessons(ctx context.Context, a *attemptState, _ string) string {
	text, found, err := e.lessonSnapshot(ctx, a)
	if err != nil {
		e.lessonsWarn(a, err.Error())
		return ""
	}
	if found {
		return text
	}
	body, through := e.localDigest(a)
	pairs, err := e.lessonPairs()
	if err != nil {
		e.lessonsWarn(a, err.Error())
	}
	ids := selectLessons(a.task, pairs)
	if len(ids) > 0 {
		body += "\n\n# Lessons from the same files\n\n"
		for _, id := range ids {
			body += pairs[id].text
		}
	}
	body = strings.TrimSpace(body)
	if a.stage == "prepare" && a.runID != 0 {
		note := lessonsNote{Given: &lessonsGiven{Digest: through, Pairs: ids}, Text: body}
		if err := e.writeNote(ctx, a.runID, note); err != nil {
			e.lessonsWarn(a, err.Error())
		}
	}
	return body
}

func (e *Engine) lessonSnapshot(ctx context.Context, a *attemptState) (string, bool, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return "", false, err
	}
	for _, run := range runs {
		if run.Stage != "prepare" {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return "", false, err
		}
		for _, event := range events {
			var note lessonsNote
			if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Given != nil {
				return note.Text, true, nil
			}
		}
	}
	return "", false, nil
}

func (e *Engine) lessonsWarn(a *attemptState, reason string) {
	e.deps.Logger.Warn("lessons skipped", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", a.stage, "reason", reason)
}

func (e *Engine) localDigest(a *attemptState) (string, string) {
	data, err := os.ReadFile(filepath.Join(e.lessonsDir(), "digest.md"))
	if err != nil {
		e.lessonsWarn(a, "digest read failed: "+err.Error())
		return "", ""
	}
	body, reason := parseDigest(string(data))
	if reason != "" {
		e.lessonsWarn(a, reason)
		return "", ""
	}
	first, _, _ := strings.Cut(string(data), "\n")
	through := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSuffix(first, "\r"), "<!-- theora-lessons through="), " -->")
	return body, through
}

// The existing curator still consumes run.index until lessons-curate replaces it.
func parseLessons(text string) (string, string) {
	return parseLessonsFormat(text, `^<!-- theora-lessons through=[0-9]+\.[0-9]+ -->$`)
}

func parseDigest(text string) (string, string) {
	return parseLessonsFormat(text, `^<!-- theora-lessons through=[0-9]+ -->$`)
}

func parseLessonsFormat(text, header string) (string, string) {
	if !utf8.ValidString(text) {
		return "", "not valid UTF-8"
	}
	if utf8.RuneCountInString(text) > lessonsMaxRunes {
		return "", "exceeds 12000 runes"
	}
	first, body, _ := strings.Cut(text, "\n")
	if !regexp.MustCompile(header).MatchString(strings.TrimSuffix(first, "\r")) {
		return "", "first line has an invalid lessons through marker"
	}
	return strings.TrimSpace(body), ""
}

type lessonPair struct {
	text, file string
	order      int
}

// selectLessons is the sole selection rule: newest recorded pairs whose file
// is within a touches prefix, with a separate 8,000-rune budget.
func selectLessons(task graph.Task, pairs map[string]lessonPair) []string {
	ids := orderedLessons(pairs)
	chosen := []string{}
	size := 0
	for _, id := range ids {
		pair := pairs[id]
		if !lessonTouches(task.Touches, pair.file) {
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

func (e *Engine) lessonPairs() (map[string]lessonPair, error) {
	pairs := map[string]lessonPair{}
	entries, err := os.ReadDir(e.lessonsDir())
	if errors.Is(err, os.ErrNotExist) {
		return pairs, nil
	}
	if err != nil {
		return pairs, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") || regexp.MustCompile(`^digest(-[0-9]+)?\.md$`).MatchString(entry.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(e.lessonsDir(), entry.Name()))
		if err != nil {
			return nil, err
		}
		for _, block := range strings.Split("\n"+string(data), "\n## L")[1:] {
			id, _, _ := strings.Cut(block, "\n")
			text := "## L" + strings.TrimRight(block, "\n") + "\n\n"
			_, tail, _ := strings.Cut(text, "\n- file: ")
			file, _, _ := strings.Cut(tail, "\n")
			if at := strings.LastIndex(file, ":"); at >= 0 {
				file = file[:at]
			}
			pairs["L"+id] = lessonPair{text: text, file: file}
		}
	}
	data, err := os.ReadFile(filepath.Join(e.lessonsDir(), "log"))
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
