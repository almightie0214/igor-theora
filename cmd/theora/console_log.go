package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleLogRoutes() []consoleRoute {
	return []consoleRoute{
		{match: func(path string) bool { return consoleLogAddress(path, "/api/log/") }, method: http.MethodGet, api: consoleLogAPI},
		{match: func(path string) bool { return consoleLogAddress(path, "/log/") }, method: http.MethodGet, serve: func(w http.ResponseWriter, r *http.Request, target consoleTarget, _ *consoleControl) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			text, err := consoleProjectRawLog(r, target.Store, target.Path)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(text))
		}},
	}
}

func consoleLogAddress(path, prefix string) bool {
	name, ok := strings.CutPrefix(path, prefix)
	return ok && len(strings.Split(name, "/")) == 2
}

func consoleLogAPI(r *http.Request, s *store.Store, project string) (value any, err error, code int) {
	r, id, explicit, err := consoleDetailRequest(r)
	if err != nil {
		return nil, err, consoleErrorCode(err)
	}
	if explicit {
		s, err = consoleDetailStore(project, id)
		if err != nil {
			return nil, err, consoleErrorCode(err)
		}
		defer func() {
			err = errors.Join(err, s.Close())
			code = consoleErrorCode(err)
		}()
	}
	if _, detail := r.URL.Query()["event"]; detail {
		value, err = consoleLogDetail(r, s)
	} else {
		value, err = consoleLog(r, s)
	}
	return value, err, consoleErrorCode(err)
}

func consoleProjectRawLog(r *http.Request, s *store.Store, project string) (text string, err error) {
	r, id, explicit, err := consoleDetailRequest(r)
	if err != nil {
		return "", err
	}
	a, err := uiLogArguments(r)
	if err != nil {
		return "", err
	}
	if explicit {
		s, err = consoleDetailStore(project, id)
		if err != nil {
			return "", err
		}
		defer func() { err = errors.Join(err, s.Close()) }()
	}
	var output strings.Builder
	_, err = logOutput(r.Context(), s, a, &output)
	return output.String(), err
}

func uiLogArguments(r *http.Request) (arguments, error) {
	a := arguments{values: []string{strings.TrimPrefix(r.URL.Path, "/log/")}}
	if _, err := taskReference(a.values[0]); err != nil {
		return a, err
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return a, err
	}
	for key, values := range query {
		if (key != "attempt" && key != "run") || len(values) != 1 {
			return a, fmt.Errorf("invalid log parameter %q", key)
		}
		if key == "attempt" {
			a.attempt, err = strconv.Atoi(values[0])
			if err != nil || a.attempt < 1 {
				return a, errors.New("attempt must be a positive integer")
			}
		} else {
			a.run, err = strconv.ParseInt(values[0], 10, 64)
			if err != nil || a.run < 1 {
				return a, errors.New("run must be a positive integer")
			}
		}
	}
	return a, nil
}

func consoleLogArguments(r *http.Request) (arguments, int64, error) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return arguments{}, 0, consoleInvalid(err.Error())
	}
	after := int64(0)
	if values, ok := query["after"]; ok {
		after, err = strconv.ParseInt(values[0], 10, 64)
		if err != nil || after < 0 || len(values) != 1 {
			return arguments{}, 0, consoleInvalid("after must be a nonnegative integer")
		}
		query.Del("after")
	}
	copyURL := *r.URL
	copyURL.Path, copyURL.RawQuery = strings.TrimPrefix(r.URL.Path, "/api"), query.Encode()
	copyRequest := *r
	copyRequest.URL = &copyURL
	a, err := uiLogArguments(&copyRequest)
	if err != nil {
		return a, after, consoleInvalid(err.Error())
	}
	return a, after, nil
}

func consoleLog(r *http.Request, s *store.Store) ([]consoleRow, error) {
	a, after, err := consoleLogArguments(r)
	if err != nil {
		return nil, err
	}
	ref, _ := taskReference(a.values[0])
	if _, err := s.Task(r.Context(), ref); err != nil {
		return nil, err
	}
	runs, err := s.TaskLog(r.Context(), ref, a.attempt, a.run, after)
	if err != nil {
		return nil, err
	}
	if a.run != 0 && len(runs) == 0 {
		return nil, consoleInvalid("run not found for selected task and attempt")
	}
	return consoleOrderedLogRows(runs, time.Now()), nil
}

func consoleOrderedLogRows(runs []store.TaskLogRun, now time.Time) []consoleRow {
	closed, open := []consoleRow{}, []consoleRow{}
	for _, row := range consoleLogRows(runs, now) {
		if row["open"] == true {
			open = append(open, row)
			continue
		}
		closed = append(closed, row)
	}
	return append(closed, open...)
}

// Same rule as integrationGate: a gate run on the integration worktree is the merged-tree gate (§4.3-6-2).
func mergedTreeGate(run store.Run) bool {
	return run.Stage == "gate" && filepath.Base(run.Worktree) == "integration"
}

func consoleLogRows(runs []store.TaskLogRun, now time.Time) []consoleRow {
	top := []consoleRow{}
	latestMerge := map[[2]int]consoleRow{}
	for _, entry := range runs {
		run, row := entry.Run, consoleLogRow(entry, now)
		key := [2]int{run.Attempt, run.Round}
		parent, ok := latestMerge[key]
		switch {
		case run.Stage == "merge":
			latestMerge[key] = row
		case ok && mergedTreeGate(run):
			row["header"] = fmt.Sprintf("병합 tree gate · run %d [%s]", run.ID, run.Status) + gateTargetLabel(run) + gateProgressLabel(run, now) + stoppedCheckLabel(run)
			parent["gates"] = append(parent["gates"].([]consoleRow), row)
			if run.Status == "running" && !strings.HasSuffix(parent["header"].(string), mergedGateRunning) {
				parent["header"] = parent["header"].(string) + mergedGateRunning
			}
			continue
		}
		top = append(top, row)
	}
	return top
}

const mergedGateRunning = " · 병합 tree gate 중"

func consoleLogRow(entry store.TaskLogRun, now time.Time) consoleRow {
	events := []consoleRow{}
	for _, event := range entry.Events {
		events = append(events, consoleEvent(event))
	}
	run := entry.Run
	header := fmt.Sprintf("run %d %s [%s]", run.ID, runLabel(run), run.Status) + gateTargetLabel(run) + gateProgressLabel(run, now) + stoppedCheckLabel(run)
	var result struct {
		Continue json.RawMessage `json:"continue"`
	}
	if run.Failure == "merge_conflict" && json.Unmarshal([]byte(run.Result), &result) == nil && len(result.Continue) > 0 && string(result.Continue) != "null" {
		header += lang.Text(lang.Current(), " (round로 이어감)")
	}
	return consoleRow{
		"run":    run.ID,
		"header": header,
		"model":  run.Model,
		"open":   run.Status == "running",
		"events": events,
		"gates":  []consoleRow{},
	}
}

// Display-only; elapsed uses this request's time so mixed clocks do not appear.
// A review run shows its candidate checks while they run; the progress record is cleared when they end, so
// the reviewer's own work carries no elapsed label.
func gateProgressLabel(run store.Run, now time.Time) string {
	if (run.Stage != "gate" && run.Stage != "review") || run.Status != "running" {
		return ""
	}
	var progress struct {
		Step, Steps, Packages, Done, Failed int
		Command, Next                       string
		At                                  time.Time
	}
	if json.Unmarshal([]byte(run.Progress), &progress) != nil || progress.Step <= 0 || progress.Steps <= 0 || progress.Command == "" || progress.At.IsZero() {
		return ""
	}
	seconds := max(0, int(now.Sub(progress.At)/time.Second))
	code := lang.Current()
	label := fmt.Sprintf(" · %d/%d %s · %s", progress.Step, progress.Steps, progress.Command, elapsedText(code, seconds))
	if progress.Packages > 0 || progress.Done > 0 || strings.Contains(progress.Command, "{affected}") {
		if progress.Packages > 0 {
			label += fmt.Sprintf(lang.Text(code, " · 패키지 %d/%d 완료"), progress.Done, progress.Packages)
		} else {
			label += fmt.Sprintf(lang.Text(code, " · 패키지 %d개 완료"), progress.Done)
		}
		if progress.Failed > 0 {
			label += fmt.Sprintf(lang.Text(code, " (실패 %d)"), progress.Failed)
		}
		if progress.Next != "" {
			label += " · " + progress.Next + lang.Text(code, " 결과 대기")
		}
	}
	return label
}

// elapsedText is the console's one elapsed form: seconds, or minutes and seconds past a minute.
func elapsedText(code string, seconds int) string {
	if seconds >= 60 {
		return fmt.Sprintf(lang.Text(code, "%d분 %d초"), seconds/60, seconds%60)
	}
	return fmt.Sprintf(lang.Text(code, "%d초"), seconds)
}

// stoppedCheckLabel names the command, elapsed time and unfinished units recorded when a person stopped a check.
func stoppedCheckLabel(run store.Run) string {
	if run.Failure != graph.StoppedCheck {
		return ""
	}
	code := lang.Current()
	var result struct {
		Stopped *gate.StoppedCheck `json:"stopped"`
	}
	if json.Unmarshal([]byte(run.Result), &result) != nil || result.Stopped == nil || len(result.Stopped.Commands) == 0 {
		return lang.Text(code, " · 멈춤")
	}
	cmd := result.Stopped.Commands[len(result.Stopped.Commands)-1]
	label := fmt.Sprintf(lang.Text(code, " · 멈춤: %s · %s"), consoleCut(strings.Join(cmd.Argv, " "), 80), elapsedText(code, max(0, int(cmd.Seconds))))
	if len(cmd.Units) > 0 {
		label += " · " + consoleCut(strings.Join(cmd.Units, ", "), 80)
	} else if len(cmd.PendingPackages) > 0 {
		label += " · " + consoleCut(strings.Join(cmd.PendingPackages, ", "), 80)
	}
	return label
}

func responseTargetPrefix(event store.Event) string {
	if event.Kind != "model_response" {
		return ""
	}
	var target struct{ Provider, Model, Account string }
	if json.Unmarshal([]byte(event.Payload), &target) != nil || target.Provider == "" || target.Model == "" || target.Account == "" {
		return ""
	}
	return fmt.Sprintf("%s/%s@%s ", target.Provider, target.Model, target.Account)
}

func consoleCut(text string, n int) string {
	chars := []rune(text)
	if len(chars) > n {
		return string(chars[:n-1]) + "…"
	}
	return text
}
