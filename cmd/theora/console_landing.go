package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type landingView struct {
	PR           int    `json:"pr"`
	URL          string `json:"url"`
	MergedCommit string `json:"merged_commit"`
	AddedTask    string `json:"added_task"`
	Needs        string `json:"needs"`
	FixLimit     bool   `json:"fix_limit"`
}

func goalLanding(ctx context.Context, s *store.Store, g graph.Goal, tasks []graph.Task) (consoleRow, error) {
	var latest store.Run
	for _, task := range tasks {
		runs, err := s.Runs(ctx, graph.TaskRef{GoalID: g.ID, ID: task.ID}, nil)
		if err != nil {
			return nil, err
		}
		for _, run := range runs {
			if run.Stage == "land" && run.ID > latest.ID {
				latest = run
			}
		}
	}
	row := consoleRow{"state": "waiting", "step": "", "steps": []string{}, "text": "착륙 대기", "pr": g.PR, "url": ""}
	if latest.ID == 0 {
		return row, nil
	}
	view, steps, err := landingRunView(ctx, s, latest)
	if err != nil {
		return nil, err
	}
	state, text := landingOutcome(latest, view)
	row["run"], row["task"], row["state"], row["text"] = latest.ID, latest.TaskID, state, text
	row["step"], row["steps"], row["started_at"], row["finished_at"] = releaseCurrentStep(steps), steps, latest.StartedAt, latest.FinishedAt
	if latest.Status == "running" {
		row["finished_at"] = nil
	}
	row["url"] = view.URL
	if view.PR > 0 {
		row["pr"] = view.PR
	}
	return row, nil
}

func landingOutcome(run store.Run, view landingView) (string, string) {
	switch {
	case run.Status == "running":
		return "running", "착륙 중"
	case run.Status == "interrupted":
		return "interrupted", "중단됨 — 다시 착륙 대기"
	case run.Failure != "":
		return "failed", "착륙 실패 " + string(run.Failure)
	case view.MergedCommit != "":
		return "landed", "착륙 완료 " + telegramReleaseCommit(view.MergedCommit)
	case view.FixLimit:
		return "fix_limit", "수정 한도(3) 도달 — 사람 확인 필요"
	case view.AddedTask != "":
		return "task_added", "Task " + view.AddedTask + " 등록 — 끝나면 다시 착륙"
	case view.Needs != "":
		return view.Needs, view.Needs + " Task 필요"
	default:
		return run.Status, "착륙 " + run.Status
	}
}

func landingRunView(ctx context.Context, s *store.Store, run store.Run) (landingView, []string, error) {
	var view landingView
	if run.Result != "" {
		if err := json.Unmarshal([]byte(run.Result), &view); err != nil {
			return view, nil, fmt.Errorf("read land run %d result: %w", run.ID, err)
		}
	}
	events, err := s.Events(ctx, run.ID)
	if err != nil {
		return view, nil, err
	}
	// Landing keeps the PR number in its result, but the hosting query's URL
	// is recorded in command events rather than the result JSON.
	if view.URL == "" {
		n, link := releasePRFromEvents(events)
		if view.PR == 0 || view.PR == n {
			view.PR, view.URL = n, link
		}
	}
	steps := []string{}
	for _, event := range events {
		var note struct {
			Step string `json:"land_step"`
		}
		if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Step != "" {
			steps = append(steps, note.Step)
		}
	}
	return view, steps, nil
}

func landingOutput(ctx context.Context, s *store.Store, args []string, out io.Writer) error {
	goals, err := s.Goals(ctx)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, g := range goals {
		if len(args) > 0 && g.ID != args[0] {
			continue
		}
		tasks, err := s.Tasks(ctx, g.ID)
		if err != nil {
			return err
		}
		if graph.GoalDisplay(tasks, g.LandedCommit != "") != "landing" {
			continue
		}
		row, err := goalLanding(ctx, s, g, tasks)
		if err != nil {
			return err
		}
		if b.Len() == 0 {
			b.WriteString("\nLANDING\n")
		}
		fmt.Fprintf(&b, "G-%d %s  %s  %s", g.Seq, g.ID, row["text"], row["step"])
		if pr := row["pr"].(int); pr > 0 {
			fmt.Fprintf(&b, "  PR #%d", pr)
		}
		b.WriteByte('\n')
	}
	if b.Len() == 0 {
		return nil
	}
	_, err = io.WriteString(out, b.String())
	return err
}

// Links use only local Git metadata. No hosting request is made by the console.
func consoleRepoURL(ctx context.Context, project, branch string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(project, ".git")); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	data, err := consoleGitMetadata(ctx, project, "for-each-ref", "--format=%(upstream:remotename)", "refs/heads/"+branch)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("read upstream remote: %w", err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return "", nil
	}
	data, err = consoleGitMetadata(ctx, project, "config", "--local", "--get", "remote."+strings.TrimSpace(string(data))+".url")
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 && len(exit.Stderr) == 0 {
			return "", nil
		}
		return "", fmt.Errorf("read remote URL: %w", err)
	}
	return consoleHostingURL(strings.TrimSpace(string(data))), nil
}

func consoleGitMetadata(ctx context.Context, project string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = project
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	return cmd.Output()
}

func consoleHostingURL(raw string) string {
	if strings.HasPrefix(raw, "git@github.com:") {
		raw = "https://github.com/" + strings.TrimPrefix(raw, "git@github.com:")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "github.com" {
		return ""
	}
	parts := strings.Split(strings.Trim(strings.TrimSuffix(u.Path, ".git"), "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	return "https://github.com/" + strings.Join(parts, "/")
}

func consoleLandingLinks(goals []consoleRow, repo string) {
	for _, g := range goals {
		for _, kind := range []string{"pr", "issue"} {
			number := g[kind].(int)
			link := ""
			if repo != "" && number > 0 {
				segment := "pull"
				if kind == "issue" {
					segment = "issues"
				}
				link = fmt.Sprintf("%s/%s/%d", repo, segment, number)
			}
			g[kind+"_url"] = link
		}
	}
}
