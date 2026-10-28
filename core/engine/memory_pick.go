package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

type memoryTopic struct {
	file, title, description string
}

type memoryPickNote struct {
	Given   []string           `json:"given"`
	Scores  map[string]float64 `json:"scores"`
	Outcome string             `json:"outcome"`
}

func memoryTopics(index string) []memoryTopic {
	var topics []memoryTopic
	seen := map[string]bool{}
	for _, line := range strings.Split(index, "\n") {
		line, ok := strings.CutPrefix(line, "- [")
		if !ok {
			continue
		}
		title, tail, ok := strings.Cut(line, "](")
		if !ok {
			continue
		}
		file, description, ok := strings.Cut(tail, ") — ")
		if !ok || title == "" || strings.TrimSpace(description) == "" || !memoryTopicFile(file) || seen[file] {
			continue
		}
		seen[file] = true
		topics = append(topics, memoryTopic{file, title, description})
	}
	return topics
}

func memoryTopicFile(file string) bool {
	return filepath.Base(file) == file && !strings.ContainsAny(file, `/\\`) && filepath.Ext(file) == ".md" && file != "MEMORY.md"
}

// Only the current request, including a choice's question, and the latest earlier answer still in context; never marked turns, tool results or display-only errors.
func (e *Engine) memoryState(ctx context.Context, turn store.DesignTurn, turns []store.DesignTurn) (string, error) {
	request, err := e.assistantRequest(ctx, turn)
	if err != nil {
		return "", err
	}
	prior := ""
	for _, row := range assistantContextTurns(turns, turn.ID) {
		if row.ID < turn.ID && row.Answer != "" && row.Kind != "task_question" {
			prior = row.Answer
		}
	}
	parts := []string{request, prior}
	heads := []string{"# User request\n", "\n\n# Previous answer\n"}
	limits := judgeBlockLimits(parts, 6000-utf8.RuneCountInString(strings.Join(heads, "")))
	var state strings.Builder
	for i, part := range parts {
		text, _ := boundedJudgeBlock(part, limits[i])
		state.WriteString(heads[i] + text)
	}
	return state.String(), nil
}

func (e *Engine) memoryScores(ctx context.Context, runID int64, state string, topics []memoryTopic) (map[string]float64, error) {
	questions := make([]codex.JudgeQuestion, 0, len(topics))
	for _, topic := range topics {
		questions = append(questions, codex.JudgeQuestion{ID: topic.file,
			Instructions: judgeDataInstruction + "이 주제가 지금 사용자 요청을 처리하는 데 필요한가: " + topic.description,
			True:         "필요하다", False: "필요하지 않다"})
	}
	start := e.deps.Clock.Now()
	bounded, cancel := e.deps.Clock.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var scores map[string]float64
	err := e.judgeCall(bounded, "memory", store.DesignGoal, store.DesignTask, runID, func(ctx context.Context, judge Judge, _ *config.Judge) (codex.JudgeUsage, error) {
		answers, usage, err := judge.Nouls(ctx, state, questions)
		if ctx.Err() != nil || e.deps.Clock.Now().Sub(start) >= 60*time.Second {
			return usage, fmt.Errorf("selection exceeded 60 seconds")
		}
		if err != nil {
			return usage, err
		}
		for _, question := range questions {
			p, ok := answers[question.ID]
			if !ok || !(p >= 0 && p <= 1) {
				return usage, fmt.Errorf("judge omitted or returned invalid answer")
			}
		}
		scores = make(map[string]float64, len(questions))
		for _, question := range questions {
			scores[question.ID] = answers[question.ID]
		}
		return usage, nil
	})
	return scores, err
}

func (e *Engine) pickMemory(ctx context.Context, runID int64, dir, state string, includeIndex bool) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "MEMORY.md"))
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	index := string(data)
	text := []rune(index)
	fallback := string(text[:min(8000, len(text))])
	note := memoryPickNote{Given: []string{}, Outcome: "no_topics"}
	topics := memoryTopics(index)
	body := ""
	if len(topics) > 0 {
		note.Scores, err = e.memoryScores(ctx, runID, state, topics)
		if err != nil {
			note.Outcome = "judge_error"
			if errors.Is(err, ErrJudgeOff) {
				note.Outcome = "judge_off"
			}
		} else {
			note.Outcome = "below_threshold"
			body, note.Given, err = memoryBodies(dir, topics, note.Scores)
			if err != nil {
				body, note.Given, note.Outcome = "", []string{}, "read_error"
			} else if len(note.Given) > 0 {
				note.Outcome = "ranked"
			}
		}
	}
	if err := e.writeNote(ctx, runID, map[string]any{"memory_pick": note}); err != nil {
		return "", err
	}
	if !includeIndex {
		return body, nil
	}
	if note.Outcome == "ranked" || note.Outcome == "below_threshold" {
		return index + body, nil
	}
	return fallback, nil
}

func memoryBodies(dir string, topics []memoryTopic, scores map[string]float64) (string, []string, error) {
	sort.SliceStable(topics, func(i, j int) bool { return scores[topics[i].file] > scores[topics[j].file] })
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", nil, err
	}
	defer root.Close()
	var out strings.Builder
	given := []string{}
	remaining := 12000
	for _, topic := range topics {
		if scores[topic.file] < .7 || remaining == 0 {
			continue
		}
		data, err := root.ReadFile(topic.file)
		if err != nil {
			return "", nil, err
		}
		text := []rune(string(data))
		text = text[:min(remaining, len(text))]
		fmt.Fprintf(&out, "\n\n## %s\n%s", topic.title, string(text))
		remaining -= len(text)
		given = append(given, topic.file)
	}
	return out.String(), given, nil
}
