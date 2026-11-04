package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func wikiRef() graph.TaskRef { return graph.TaskRef{GoalID: store.WikiGoal, ID: store.WikiTask} }
func (e *Engine) wikiTree() string {
	return filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "wiki")
}

type wikiNote struct {
	Goals   []string `json:"wiki_goals"`
	Commit  string   `json:"wiki_commit"`
	Dropped bool     `json:"wiki_dropped"`
}

// One admission verdict answers one head and one request set.
type wikiVerdict struct {
	head     string
	requests []string
}

// Success is only a pending publication; reachable trailers alone complete requests.
func (e *Engine) pendingWiki(ctx context.Context, completed map[string]bool) (*store.Run, error) {
	runs, err := e.deps.Store.Runs(ctx, wikiRef(), nil)
	if err != nil {
		return nil, err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Status != "succeeded" {
			continue
		}
		note, err := e.wikiNote(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		if note.Commit == "" {
			continue
		}
		if !note.Dropped && slices.ContainsFunc(note.Goals, func(goal string) bool { return !completed[goal] }) {
			return &run, nil
		}
		// DB notes cannot keep Git objects alive; release only after a terminal verdict.
		if err := e.deps.Git.ReleaseWiki(ctx, run.ID); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func (e *Engine) wikiNote(ctx context.Context, run int64) (wikiNote, error) {
	events, err := e.deps.Store.Events(ctx, run)
	var note wikiNote
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			return note, err
		}
	}
	return note, err
}

func (e *Engine) startWiki(ctx context.Context) error {
	s := e.settings()
	if e.wiki != nil || s.Roles.Librarian.Provider == "" || !e.canStart() {
		return nil
	}
	requests, err := e.deps.Store.PendingWiki(ctx)
	if err != nil || len(requests) == 0 {
		return err
	}
	base, err := e.goalHead(ctx, "")
	if err != nil {
		return err
	}
	// The same requests on the same head already reached the same verdict.
	if e.wikiIdle.head == base && slices.Equal(e.wikiIdle.requests, requests) {
		return nil
	}
	e.wikiIdle = wikiVerdict{}
	completed, lastBase, err := e.deps.Git.WikiHistory(ctx, base)
	if err != nil {
		return err
	}
	pending, err := e.pendingWiki(ctx, completed)
	if err != nil {
		return err
	}
	// A pending run is publication's transient input: dropping or publishing it changes the verdict without
	// moving the head, so only the head-and-requests verdicts below may be remembered.
	if pending != nil {
		return nil
	}
	goals := slices.DeleteFunc(slices.Clone(requests), func(goal string) bool { return completed[goal] })
	if len(goals) == 0 {
		e.wikiIdle = wikiVerdict{head: base, requests: requests}
		return nil
	}
	a := &attemptState{task: graph.Task{GoalID: store.WikiGoal, ID: store.WikiTask}, stage: "wiki", round: 1, base: base, worktree: e.wikiTree()}
	a.runID, err = e.deps.Store.StartWikiRun(ctx, store.Run{Round: 1, BaseCommit: base, Worktree: a.worktree, StartedAt: e.deps.Clock.Now()})
	if err != nil {
		return err
	}
	if err := e.writeNote(ctx, a.runID, map[string]any{"wiki_goals": goals}); err != nil {
		finalCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		return errors.Join(err, e.closeStage(finalCtx, a, err, ""))
	}
	spec := e.agentSpecWith(ctx, a, "librarian", s)
	// The started job decides publication; the next publication judgment must rerun it.
	e.wikiSynced = ""
	e.startBackground(ctx, &e.wiki, &backgroundJob{runID: a.runID}, func(workCtx context.Context) error {
		return e.runWiki(workCtx, a, spec, goals, lastBase)
	})
	return nil
}

func (e *Engine) runWiki(ctx context.Context, a *attemptState, spec agent.Spec, goals []string, lastBase string) error {
	err := e.removeTaskTree(ctx, a.worktree, "")
	if err == nil {
		err = e.deps.Git.AddWorktree(ctx, a.worktree, "", a.base)
	}
	if err == nil {
		err = e.executeWiki(ctx, a, spec, goals, lastBase)
	}
	cleanCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	err = errors.Join(err, e.removeTaskTree(cleanCtx, a.worktree, ""))
	if err != nil || ctx.Err() != nil {
		err = errors.Join(err, e.deps.Git.ReleaseWiki(cleanCtx, a.runID))
	}
	cancel()
	if ctx.Err() != nil {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: errors.Join(ctx.Err(), err)}
	}
	if err != nil && failure(err) == graph.ProviderRejected {
		e.providerMu.Lock()
		e.pauseAuth(store.WikiGoal+"/"+store.WikiTask, a.runID, "wiki", err)
		e.providerMu.Unlock()
	}
	finalCtx, finalCancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer finalCancel()
	return e.closeStage(finalCtx, a, err, "")
}

func (e *Engine) executeWiki(ctx context.Context, a *attemptState, spec agent.Spec, goals []string, lastBase string) error {
	// Compare checkout bytes on both sides, including Git's checkout filters.
	before, err := e.deps.Git.WikiWorktree(ctx, a.worktree)
	if err != nil {
		return err
	}
	spec.Packet, err = e.wikiPacket(ctx, a.base, lastBase, goals, before)
	if err != nil {
		return err
	}
	spec.CheckWiki = func() error {
		files, err := e.deps.Git.WikiWorktree(ctx, a.worktree)
		if err != nil {
			return err
		}
		return agent.ValidateWiki(before, files)
	}
	answer, err := agent.Run(ctx, spec)
	if err != nil {
		return err
	}
	if answer.Wiki == nil {
		return &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	a.result = answer.Wiki
	commit, err := e.deps.Git.CommitWiki(ctx, a.worktree, a.base, a.runID, goals)
	if err != nil {
		return err
	}
	return e.writeNote(ctx, a.runID, map[string]any{"wiki_commit": commit})
}

func (e *Engine) wikiPacket(ctx context.Context, head, lastBase string, goals []string, files map[string]gitops.WikiFile) (string, error) {
	var b strings.Builder
	mode := "갱신"
	if _, ok := files["docs/wiki/index.md"]; !ok {
		mode = "구축"
	}
	fmt.Fprintf(&b, "# Wiki\nID: wiki\n\n모드: %s\nMain: %s\n", mode, head)
	lessonBudget := 12000
	for _, id := range goals {
		goal, err := e.deps.Store.Goal(ctx, id)
		if err != nil {
			return "", err
		}
		tasks, err := e.deps.Store.Tasks(ctx, id)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "\n## Goal %s — %s\n", id, goal.Title)
		for _, task := range tasks {
			fmt.Fprintf(&b, "- %s: %s\n", task.ID, task.MergedCommit)
		}
		data, err := os.ReadFile(filepath.Join(e.lessonsDir(), id+".pairs.md"))
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		text := cutRunes(string(data), lessonBudget)
		fmt.Fprintf(&b, "\n교훈:\n%s\n", text)
		lessonBudget -= len([]rune(text))
	}
	paths, err := e.wikiChanged(ctx, head, lastBase)
	if err != nil {
		return "", err
	}
	b.WriteString("\n## 변경 경로 (docs/wiki 제외)\n")
	for _, name := range paths[:min(400, len(paths))] {
		fmt.Fprintf(&b, "- %s\n", name)
	}
	if len(paths) > 400 {
		fmt.Fprintf(&b, "총 %d개 (400개 표시)\n", len(paths))
	}
	b.WriteString("\n## 정리 목록\n")
	for _, issue := range agent.WikiIssues(files) {
		fmt.Fprintf(&b, "- %s\n", issue)
	}
	fmt.Fprintf(&b, "\n## 현재 docs/wiki/index.md\n%s", string(files["docs/wiki/index.md"].Data))
	return b.String(), nil
}

func (e *Engine) wikiChanged(ctx context.Context, head, lastBase string) ([]string, error) {
	var paths []string
	var err error
	if lastBase == "" {
		paths, err = e.deps.Git.BaseTreeFiles(ctx, head)
	} else {
		paths, err = e.deps.Git.ChangedFiles(ctx, lastBase, head)
	}
	var outside []string
	for _, name := range paths {
		if name != "docs/wiki" && !strings.HasPrefix(name, "docs/wiki/") {
			outside = append(outside, name)
		}
	}
	return outside, err
}

func (e *Engine) resetWiki(ctx context.Context) error {
	runs, err := e.deps.Store.Runs(ctx, wikiRef(), nil)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.Status == "running" {
			if err := e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, e.deps.Clock.Now()); err != nil && !errors.Is(err, store.ErrRunAlreadyFinished) {
				return err
			}
		}
		if run.Status != "succeeded" {
			if err := e.deps.Git.ReleaseWiki(ctx, run.ID); err != nil {
				return err
			}
		}
	}
	e.wikiSynced, e.wikiIdle = "", wikiVerdict{}
	return e.removeTaskTree(ctx, e.wikiTree(), "")
}
