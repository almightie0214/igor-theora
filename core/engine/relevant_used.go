package engine

import (
	"context"
	"encoding/json"
	"path"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

type relevantUsed struct {
	Read   []string `json:"read"`
	Edited []string `json:"edited"`
	Unused []string `json:"unused"`
	Missed []string `json:"missed"`
}

func relevantFromEvents(events []store.Event) *relevantNote {
	var latest *relevantNote
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var value struct {
			Relevant *relevantNote `json:"relevant_files"`
		}
		if json.Unmarshal([]byte(event.Payload), &value) == nil && value.Relevant != nil {
			latest = value.Relevant
		}
	}
	return latest
}

// relevantRecord reads the latest prepare selection for this attempt, including
// restart paths where there is no in-memory packet or classifier dependency.
func (e *Engine) relevantRecord(ctx context.Context, a *attemptState) (*relevantNote, string, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return nil, "", err
	}
	var note *relevantNote
	base := ""
	for _, run := range runs {
		if run.Stage != "prepare" {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, "", err
		}
		selected := relevantFromEvents(events)
		if selected == nil {
			continue
		}
		note, base = selected, selected.BaseCommit
		if base == "" {
			var value attemptRunResult
			if json.Unmarshal([]byte(run.Result), &value) == nil {
				base = value.BaseCommit
			}
		}
	}
	return note, base, nil
}

func (e *Engine) fillRelevant(ctx context.Context, a *attemptState) {
	if a.round != 1 || a.conversation != nil {
		return
	}
	note, base, err := e.relevantRecord(ctx, a)
	if err != nil || note == nil {
		return
	}
	section, err := e.relevantSectionAt(ctx, note, base)
	if err == nil {
		a.packet.RelevantFiles = section
	}
}

func (e *Engine) relevantSectionAt(ctx context.Context, note *relevantNote, base string) (string, error) {
	summaries := map[string][]string{}
	for _, name := range note.Paths {
		data, err := e.deps.Git.FileAt(ctx, base, name)
		if err != nil {
			return "", err
		}
		summaries[name] = declarationHeads(name, data)
	}
	return relevantSection(note.Paths, summaries), nil
}

func (e *Engine) recordRelevantUsed(ctx context.Context, a *attemptState) {
	if a.round != 1 {
		return
	}
	used, err := e.collectRelevantUsed(ctx, a)
	if err != nil {
		e.deps.Logger.Warn("relevant files usage failed", "task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", a.stage, "reason", err.Error())
		return
	}
	if used != nil {
		e.relevantNote(ctx, a, "relevant_files_used", used)
	}
}

func (e *Engine) collectRelevantUsed(ctx context.Context, a *attemptState) (*relevantUsed, error) {
	note, base, err := e.relevantRecord(ctx, a)
	if err != nil || note == nil {
		return nil, err
	}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return nil, err
	}
	read, edited := map[string]bool{}, map[string]bool{}
	var submitted []string
	for _, run := range runs {
		if run.Stage != "implement" || run.Round != 1 {
			continue
		}
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		countRelevantTools(events, read)
		for _, event := range events {
			var note struct {
				Files json.RawMessage `json:"submit_files"`
			}
			if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Files != nil {
				var files []string
				if json.Unmarshal(note.Files, &files) == nil {
					submitted = files
				}
			}
		}
	}
	for _, name := range submitted {
		edited[path.Clean(strings.ReplaceAll(name, "\\", "/"))] = true
	}
	files, err := e.deps.Git.BaseTreeFiles(ctx, base)
	if err != nil {
		return nil, err
	}
	return classifyRelevantUse(note.Paths, files, read, edited), nil
}

func classifyRelevantUse(paths, files []string, read, edited map[string]bool) *relevantUsed {
	used := &relevantUsed{Read: []string{}, Edited: []string{}, Unused: []string{}, Missed: []string{}}
	selected := map[string]bool{}
	for _, name := range paths {
		selected[name] = true
		if read[name] {
			used.Read = append(used.Read, name)
		}
		if edited[name] {
			used.Edited = append(used.Edited, name)
		}
		if !read[name] && !edited[name] {
			used.Unused = append(used.Unused, name)
		}
	}
	for _, name := range files {
		if edited[name] && !selected[name] && relevantCandidate(name) {
			used.Missed = append(used.Missed, name)
		}
	}
	sort.Strings(used.Missed)
	return used
}

func countRelevantTools(events []store.Event, read map[string]bool) {
	calls := map[string]codex.Item{}
	for _, event := range events {
		var item codex.Item
		if json.Unmarshal([]byte(event.Payload), &item) != nil {
			continue
		}
		if event.Kind == agent.ToolCall {
			calls[item.CallID] = item
			continue
		}
		if event.Kind != agent.ToolResult || strings.HasPrefix(item.Output, "tool_error:") || strings.HasPrefix(item.Output, "tool_denied:") {
			continue
		}
		call, ok := calls[item.CallID]
		if !ok {
			continue
		}
		var args struct {
			Path string `json:"path"`
		}
		if json.Unmarshal([]byte(call.Arguments), &args) != nil || args.Path == "" {
			continue
		}
		name := path.Clean(strings.ReplaceAll(args.Path, "\\", "/"))
		if call.Name == "read_file" {
			read[name] = true
		}
	}
}
