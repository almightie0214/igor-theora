package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) bindDecision(spec *agent.Spec, a *attemptState, runID int64, lane bool) {
	task, round := a.task, a.round
	spec.RecordDecision = func(ctx context.Context, callID string, input agent.Decision) (string, error) {
		source, err := decisionReference(input.SourceDecision)
		if err != nil {
			return "", err
		}
		instruction, err := decisionReference(input.SourceInput)
		if err != nil {
			return "", err
		}
		d := store.Decision{RunID: runID, Goal: task.GoalID, Task: task.ID, Attempt: task.Attempt, Round: round,
			Lane: lane, CallID: callID, Situation: input.Situation, Choice: input.Choice, Reason: input.Reason, Paths: input.Paths,
			SourceDecision: source, SourceInput: instruction}
		var recorded store.Decision
		err = e.withDecisionLock(ctx, ref(task), func() error {
			var err error
			recorded, err = e.deps.Store.RecordDecision(ctx, d, e.deps.Clock.Now())
			if err != nil {
				return decisionInputError(err)
			}
			_, err = e.publishDecisions(ctx, ref(task))
			return err
		})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("D%d", recorded.Seq), nil
	}
}

func decisionReference(text string) (int64, error) {
	if text == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(text, 10, 64)
	if err != nil || id < 1 || strconv.FormatInt(id, 10) != text {
		return 0, &agent.InputError{Reason: fmt.Sprintf("invalid decision reference %q", text)}
	}
	return id, nil
}

func decisionInputError(err error) error {
	if input, ok := err.(*store.DecisionInputError); ok {
		return &agent.InputError{Reason: input.Reason}
	}
	return err
}

// The event and its complete projection share the same cross-process task lock.
func (e *Engine) withDecisionLock(ctx context.Context, ref graph.TaskRef, fn func() error) (err error) {
	dir, err := e.decisionDirectory(ref)
	if err != nil {
		return err
	}
	lock := filepath.Join(dir, ref.ID+".lock")
	if err := decisionRegular(lock); err != nil {
		return err
	}
	release, err := codex.LockFile(ctx, lock)
	if err != nil {
		return err
	}
	defer func() {
		if failure := release(); failure != nil {
			err = errors.Join(err, failure)
		}
	}()
	return fn()
}

func validArtifactPart(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, `/\`)
}

func (e *Engine) goalArtifactDirectory(kind, goalID string) (string, error) {
	if !validArtifactPart(kind) || !validArtifactPart(goalID) {
		return "", fmt.Errorf("invalid %s directory identity %q", kind, goalID)
	}
	dir := e.deps.ProjectPath
	for _, part := range []string{".theora", kind, goalID} {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			if err = os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return "", err
			}
			info, err = os.Lstat(dir)
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("invalid %s directory %s", kind, dir)
		}
	}
	return dir, nil
}

func (e *Engine) publishGoalArtifact(kind, goalID, filename, tempPattern, content string) (string, error) {
	if !validArtifactPart(filename) {
		return "", fmt.Errorf("invalid %s artifact filename %q", kind, filename)
	}
	dir, err := e.goalArtifactDirectory(kind, goalID)
	if err != nil {
		return "", err
	}
	file, err := os.CreateTemp(dir, tempPattern)
	if err != nil {
		return "", err
	}
	name := file.Name()
	defer os.Remove(name)
	_, err = file.WriteString(content)
	err = errors.Join(err, file.Close())
	if err != nil {
		return "", err
	}
	if _, err := e.goalArtifactDirectory(kind, goalID); err != nil {
		return "", err
	}
	target := filepath.Join(dir, filename)
	if err := decisionRegular(target); err != nil {
		return "", err
	}
	if err := fileio.Rename(name, target); err != nil {
		return "", err
	}
	return target, nil
}

func (e *Engine) decisionDirectory(ref graph.TaskRef) (string, error) {
	for _, id := range []string{ref.GoalID, ref.ID} {
		if !validArtifactPart(id) {
			return "", fmt.Errorf("invalid decision task identity %q", id)
		}
	}
	return e.goalArtifactDirectory("decisions", ref.GoalID)
}

func decisionRegular(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("invalid decision file %s", path)
	}
	return nil
}

func renderDecisions(items []store.Decision) string {
	var b strings.Builder
	for _, d := range items {
		author := "author"
		if d.Lane {
			author = "lane"
		}
		fmt.Fprintf(&b, "## D%d\n\nGoal: %s / Task: %s / attempt: %d / round: %d / %s run: %d / call_id: %s\n\n", d.Seq, d.Goal, d.Task, d.Attempt, d.Round, author, d.RunID, d.CallID)
		if d.SourceDecision != 0 {
			fmt.Fprintf(&b, "Source decision: D%d\n\n", d.SourceDecision)
		}
		if d.SourceInput != 0 {
			fmt.Fprintf(&b, "Source input: %d\n\n", d.SourceInput)
		}
		fmt.Fprintf(&b, "### Situation\n\n%s\n\n### Choice\n\n%s\n\n### Reason\n\n%s\n\n", d.Situation, d.Choice, d.Reason)
		if len(d.Paths) > 0 {
			fmt.Fprintf(&b, "### Paths\n\n")
			for _, path := range d.Paths {
				fmt.Fprintf(&b, "- %s\n", path)
			}
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func (e *Engine) decisionFilePath(ref graph.TaskRef) string {
	return filepath.Join(e.deps.ProjectPath, ".theora", "decisions", ref.GoalID, ref.ID+".md")
}

func (e *Engine) publishDecisions(ctx context.Context, ref graph.TaskRef) (string, error) {
	items, err := e.deps.Store.Decisions(ctx, ref)
	if err != nil || len(items) == 0 {
		return "", err
	}
	if !validArtifactPart(ref.ID) {
		return "", fmt.Errorf("invalid decision task identity %q", ref.ID)
	}
	text := renderDecisions(items)
	if _, err := e.publishGoalArtifact("decisions", ref.GoalID, ref.ID+".md", ".decision-*", text); err != nil {
		return "", err
	}
	return text, nil
}

func (e *Engine) reviewDecisions(ctx context.Context, a *attemptState) error {
	items, err := e.deps.Store.Decisions(ctx, ref(a.task))
	if err != nil {
		return err
	}
	a.packet.Decisions, a.packet.DecisionAttempt = "", a.task.Attempt
	if len(items) > 0 {
		if err := e.withDecisionLock(ctx, ref(a.task), func() error {
			var err error
			a.packet.Decisions, err = e.publishDecisions(ctx, ref(a.task))
			return err
		}); err != nil {
			return err
		}
	}
	history, err := e.advisorHistory(ctx, a)
	a.packet.Decisions += history
	return err
}

func (e *Engine) resetDecisions(ctx context.Context) error {
	tasks, err := e.deps.Store.DecisionTasks(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if err := e.withDecisionLock(ctx, task, func() error {
			_, err := e.publishDecisions(ctx, task)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}
