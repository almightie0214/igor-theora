package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func statusOutput(ctx context.Context, s *store.Store, args []string, out io.Writer, project ...string) error {
	if len(args) > 0 {
		id, err := resolveGoalArg(ctx, s, args[0])
		if err != nil {
			return err
		}
		args = []string{id}
	}
	goals, err := s.Goals(ctx)
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "NO\tID\tSTATUS\tATTEMPT\tSTAGE\tBLOCKED_REASON\tMERGED_COMMIT")
	found := len(args) == 0
	for _, goal := range goals {
		if len(args) > 0 && goal.ID != args[0] {
			continue
		}
		found = true
		tasks, err := s.Tasks(ctx, goal.ID)
		if err != nil {
			return err
		}
		note := "-"
		if goalIssueWait(goal) {
			note = "issue 없음 — 대기"
		}
		fmt.Fprintf(table, "G-%d\t%s\t%s\t-\t-\t%s\t-\n", goal.Seq, goal.ID, graph.GoalDisplay(tasks, goal.LandedCommit != ""), note)
		for _, task := range tasks {
			if err := taskRow(ctx, s, task, table); err != nil {
				return err
			}
		}
	}
	if !found {
		return fmt.Errorf("goal %q not found", args[0])
	}
	if err := table.Flush(); err != nil {
		return err
	}
	if err := landingOutput(ctx, s, args, out); err != nil {
		return err
	}
	return maestroOutput(ctx, s, args, out, project...)
}

type releaseView struct {
	PR               int    `json:"pr"`
	URL              string `json:"url"`
	MergedCommit     string `json:"merged_commit"`
	FixGoal          string `json:"fix_goal"`
	HeadMoved        bool   `json:"head_moved"`
	FixLimit         bool   `json:"fix_limit"`
	NothingToRelease bool   `json:"nothing_to_release"`
}

func releaseOutput(ctx context.Context, s *store.Store, out io.Writer) error {
	run, err := s.LatestReleaseRun(ctx)
	if errors.Is(err, store.ErrRunNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	view, steps, err := releaseRunView(ctx, s, run)
	if err != nil {
		return err
	}
	number := ""
	if view.PR > 0 {
		number = "#" + strconv.Itoa(view.PR)
	}
	at := run.FinishedAt
	if run.Status == "running" {
		at = run.StartedAt
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\nRELEASE\nPR %s %s  %s  %s\n", number, view.URL, releaseLabel(run, view, steps), at.Format(time.RFC3339))
	if view.FixGoal != "" {
		tasks, err := s.Tasks(ctx, view.FixGoal)
		if err != nil {
			return err
		}
		if status := graph.GoalStatus(tasks); status != "done" {
			fmt.Fprintf(&b, "fix goal %s  %s\n", view.FixGoal, status)
		}
	}
	_, err = io.WriteString(out, b.String())
	return err
}

func releaseRunView(ctx context.Context, s *store.Store, run store.Run) (releaseView, []string, error) {
	var view releaseView
	if run.Result != "" {
		if err := json.Unmarshal([]byte(run.Result), &view); err != nil {
			return releaseView{}, nil, fmt.Errorf("read release run %d result: %w", run.ID, err)
		}
	}
	events, err := s.Events(ctx, run.ID)
	if err != nil {
		return releaseView{}, nil, err
	}
	if view.PR == 0 {
		view.PR, view.URL = releasePRFromEvents(events)
	}
	return view, releaseStepNotes(events), nil
}

func releaseStepNotes(events []store.Event) []string {
	steps := []string{}
	seen := map[string]bool{}
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			Step string `json:"release_step"`
		}
		if json.Unmarshal([]byte(event.Payload), &note) != nil || note.Step == "" || seen[note.Step] {
			continue
		}
		seen[note.Step] = true
		steps = append(steps, note.Step)
	}
	return steps
}

func releaseCurrentStep(steps []string) string {
	if len(steps) == 0 {
		return ""
	}
	return steps[len(steps)-1]
}

func releaseLabel(run store.Run, view releaseView, steps []string) string {
	label := releaseOutcome(run, view)
	if run.Status != "running" {
		return label
	}
	if step := releaseCurrentStep(steps); step != "" {
		return label + " " + step
	}
	return label
}

func releaseOutcome(run store.Run, view releaseView) string {
	switch {
	case run.Status == "running":
		return "running"
	case run.Failure != "":
		return string(run.Failure)
	case view.MergedCommit != "":
		commit := view.MergedCommit
		if len(commit) > 12 {
			commit = commit[:12]
		}
		return "merged " + commit
	case view.FixGoal != "":
		return "fix goal " + view.FixGoal
	case view.HeadMoved:
		return "head_moved"
	case view.FixLimit:
		return "fix_limit"
	case view.NothingToRelease:
		return "nothing_to_release"
	default:
		return run.Status
	}
}

// PR identity is in command events before the engine closes the release run.
func releasePRFromEvents(events []store.Event) (int, string) {
	for _, event := range events {
		if event.Kind != "tool_result" {
			continue
		}
		var command struct {
			Argv     []string `json:"argv"`
			ExitCode int      `json:"exit_code"`
			Stdout   string   `json:"stdout"`
		}
		if json.Unmarshal([]byte(event.Payload), &command) != nil || command.ExitCode != 0 || len(command.Argv) < 3 {
			continue
		}
		if command.Argv[1] != "pr" {
			continue
		}
		n, link := releasePRIdentity(command.Argv[2], command.Stdout)
		if n > 0 && link != "" {
			return n, link
		}
	}
	return 0, ""
}

func releasePRIdentity(action, text string) (int, string) {
	switch action {
	case "list":
		var prs []struct {
			Number int    `json:"number"`
			URL    string `json:"url"`
		}
		if json.Unmarshal([]byte(text), &prs) == nil && len(prs) > 0 {
			return prs[0].Number, prs[0].URL
		}
	case "create":
		link := strings.TrimSpace(text)
		u, err := url.Parse(link)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return 0, ""
		}
		parts := strings.Split(strings.TrimRight(u.Path, "/"), "/")
		if len(parts) >= 3 && parts[len(parts)-2] == "pull" {
			n, err := strconv.Atoi(parts[len(parts)-1])
			if err == nil {
				return n, link
			}
		}
	}
	return 0, ""
}

func maestroOutput(ctx context.Context, s *store.Store, args []string, out io.Writer, project ...string) error {
	goal := ""
	if len(args) > 0 {
		goal = args[0]
	}
	notices, err := s.MaestroNotices(ctx, goal)
	if err != nil {
		return err
	}
	// Decisions are exposed in the console inbox and Telegram; the text status
	// contract still lists only replies, escalations and outstanding limits.
	visible := notices[:0]
	for _, notice := range notices {
		if notice.Action == "answer" {
			notice.Action = ""
		}
		if notice.Action != "" || notice.Limit {
			visible = append(visible, notice)
		}
	}
	notices = visible
	lines := ""
	if len(project) > 0 {
		lines, err = stateLines(ctx, project[0])
	}
	if err != nil || len(notices) == 0 && lines == "" {
		return err
	}
	var b strings.Builder
	b.WriteString("\nMAESTRO\n")
	b.WriteString(lines)
	for _, notice := range notices {
		if notice.Action != "" {
			line := strings.SplitN(strings.ReplaceAll(notice.Text, "\r", "\n"), "\n", 2)[0]
			fmt.Fprintf(&b, "%s/%s  %s: %s\n", notice.Task.GoalID, notice.Task.ID, notice.Action, line)
		}
		if notice.Limit {
			fmt.Fprintf(&b, "%s/%s  limit reached\n", notice.Task.GoalID, notice.Task.ID)
		}
	}
	_, err = io.WriteString(out, b.String())
	return err
}

func usageOutput(ctx context.Context, s *store.Store, args []string, out io.Writer, project string) error {
	goal := ""
	if len(args) > 0 {
		id, err := resolveGoalArg(ctx, s, args[0])
		if err != nil {
			return err
		}
		goal = id
	}
	rows, err := s.Usage(ctx, goal)
	if err != nil {
		return err
	}
	judge := projectJudge(project)
	view, err := judgeView(ctx, s, judge, project, time.Now())
	if err != nil {
		return err
	}
	jev, err := s.JudgeUsageBy(ctx, goal)
	if err != nil {
		return err
	}
	// The Jev column and table appear only once judge is configured or used.
	cell := func(input int64) string { return "" }
	if view != nil {
		cell = func(input int64) string { return "\t" + judgeCostText(judge.Cost(input)) }
	}
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintf(table, "ID\tRUNS\tFAILED\tINPUT\tCACHED\tOUTPUT%s\n", map[bool]string{true: "\tJEV(EST)"}[view != nil])
	total := store.UsageRow{ID: "TOTAL"}
	var jevTotal int64
	for _, row := range rows {
		fmt.Fprintf(table, "%s\t%d\t%d\t%d\t%d\t%d%s\n", row.ID, row.Runs, row.Failed, row.Input, row.Cached, row.Output, cell(jev[row.ID].InputTokens))
		total.Runs += row.Runs
		total.Failed += row.Failed
		total.Input += row.Input
		total.Cached += row.Cached
		total.Output += row.Output
		jevTotal += jev[row.ID].InputTokens
	}
	fmt.Fprintf(table, "%s\t%d\t%d\t%d\t%d\t%d%s\n", total.ID, total.Runs, total.Failed, total.Input, total.Cached, total.Output, cell(jevTotal))
	if err := table.Flush(); err != nil || view == nil {
		return err
	}
	return judgeUsageOutput(out, view)
}

func taskRow(ctx context.Context, s *store.Store, task graph.Task, out io.Writer) error {
	runs, err := s.OpenRuns(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID})
	if err != nil {
		return err
	}
	stage := "-"
	if len(runs) > 0 {
		stage = runs[len(runs)-1].Stage
	}
	reason := task.BlockedReason
	if task.Status == graph.Pending {
		reason, err = taskWaits(ctx, s, task)
		if err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(out, "T-%d\t%s/%s\t%s\t%d\t%s\t%s\t%s\n", task.Seq, task.GoalID, task.ID, task.Status, task.Attempt, stage, displayCell(reason), displayCell(task.MergedCommit))
	return err
}

func taskWaits(ctx context.Context, s *store.Store, task graph.Task) (string, error) {
	edges, err := s.Edges(ctx, task.GoalID)
	if err != nil {
		return "", err
	}
	var waiting []string
	for _, edge := range edges {
		if edge.GoalID != task.GoalID || edge.To != task.ID {
			continue
		}
		dep, err := s.Task(ctx, graph.TaskRef{GoalID: edge.SourceGoal(), ID: edge.From})
		if err != nil {
			return "", err
		}
		if dep.Status != graph.Done {
			name := dep.ID
			if dep.GoalID != task.GoalID {
				name = dep.GoalID + "/" + name
			}
			waiting = append(waiting, name)
		}
	}
	if len(waiting) == 0 {
		return "", nil
	}
	return "waits " + strings.Join(waiting, ", "), nil
}

func displayCell(value string) string {
	if value == "" {
		return "-"
	}
	return fmt.Sprintf("%q", value)
}

func runLabel(run store.Run) string {
	label := fmt.Sprintf("%s/%s/a%d/%s", run.GoalID, run.TaskID, run.Attempt, run.Stage)
	if run.Round > 0 {
		label += fmt.Sprintf("-r%d", run.Round)
	}
	return label
}

type logEntry struct {
	run store.Run
	store.Event
}

func logOutput(ctx context.Context, s *store.Store, a arguments, out io.Writer) (int, error) {
	ref, err := resolveTaskArg(ctx, s, a.values[0])
	if err != nil {
		return 2, err
	}
	if _, err := s.Task(ctx, ref); err != nil {
		return 1, err
	}
	var attempt *int
	if a.attempt != 0 {
		attempt = &a.attempt
	}
	runs, err := s.Runs(ctx, ref, attempt)
	if err != nil {
		return 1, err
	}
	var entries []logEntry
	for _, run := range runs {
		if a.run != 0 && run.ID != a.run {
			continue
		}
		events, err := s.Events(ctx, run.ID)
		if err == nil && !a.raw {
			events, err = engine.RunRequestEvents(events)
		}
		if err != nil {
			return 1, err
		}
		if len(events) == 0 {
			events = []store.Event{{At: run.StartedAt}}
		}
		for _, event := range events {
			entries = append(entries, logEntry{run: run, Event: event})
		}
	}
	if a.run != 0 && len(entries) == 0 {
		return 1, fmt.Errorf("run %d not found for selected task and attempt", a.run)
	}
	err = writeLog(entries, a.raw, out)
	return resultCode(err), err
}

func writeLog(entries []logEntry, raw bool, out io.Writer) error {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].At.Equal(entries[j].At) {
			return entries[i].Seq < entries[j].Seq
		}
		return entries[i].At.Before(entries[j].At)
	})
	var lastRun int64
	requests := make(map[int64][]json.RawMessage)
	for _, event := range entries {
		if event.run.ID != lastRun {
			if _, err := fmt.Fprintf(out, "run %d %s [%s]\n", event.run.ID, runLabel(event.run), event.run.Status); err != nil {
				return err
			}
			lastRun = event.run.ID
		}
		if event.Seq == 0 {
			continue
		}
		line := event.Payload
		if !raw {
			if event.Kind == "model_request" {
				line = compactRequest(line, event.run.ID, requests)
			}
			line = responseTargetPrefix(event.Event) + line
			line = fmt.Sprintf("%s %s %s", event.At.UTC().Format(time.RFC3339), event.Kind, line)
		}
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	return nil
}

// Track items by run, not by the last printed header: events can interleave.
func compactRequest(payload string, runID int64, requests map[int64][]json.RawMessage) string {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(payload), &fields); err != nil {
		return payload
	}
	var instructions string
	var items []json.RawMessage
	if fields["Instructions"] == nil || fields["Items"] == nil {
		return payload
	}
	if json.Unmarshal(fields["Instructions"], &instructions) != nil || json.Unmarshal(fields["Items"], &items) != nil {
		return payload
	}
	previous, seen := requests[runID]
	requests[runID] = items
	if !seen {
		return payload
	}
	// Only items after the shared prefix are new; a rewritten earlier item
	// (elided tool output) is shown again from that point.
	shared := 0
	for shared < len(previous) && shared < len(items) && bytes.Equal(previous[shared], items[shared]) {
		shared++
	}
	fields["Items"], _ = json.Marshal(items[shared:])
	delete(fields, "Instructions")
	data, _ := json.Marshal(fields)
	return fmt.Sprintf("instructions: same as first request (%d chars) %s", utf8.RuneCountInString(instructions), data)
}
