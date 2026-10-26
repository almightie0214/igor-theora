package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func retroDuration(value string) (time.Duration, error) {
	var duration time.Duration
	var err error
	if strings.HasSuffix(value, "d") {
		var days uint64
		days, err = strconv.ParseUint(strings.TrimSuffix(value, "d"), 10, 64)
		if err == nil && days <= uint64((1<<63-1)/(24*time.Hour)) {
			duration = time.Duration(days) * 24 * time.Hour
		}
	} else {
		duration, err = time.ParseDuration(value)
	}
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("invalid --since %q: expected a positive duration such as 7d or 36h", value)
	}
	return duration, nil
}

func retroMetricsCommand(ctx context.Context, a arguments, cfg config.Config, out io.Writer, until time.Time) (code int, err error) {
	duration, err := retroDuration(a.since)
	if err != nil {
		return 2, err
	}
	s, err := store.Open(filepath.Join(cfg.Project.Path, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return 1, err
	}
	defer func() {
		err = errors.Join(err, s.Close())
		if err != nil {
			code = 1
		}
	}()
	metrics, err := s.RetroMetrics(ctx, until.Add(-duration), until, cfg.Limits.SharedPaths)
	if err != nil {
		return 1, err
	}
	groups, err := measureDuplicates(cfg.Project.Path)
	if err != nil {
		return 1, err
	}
	for name, value := range engine.DuplicateValues(groups) {
		metrics.Values[name] = store.Metric{Value: value, Runs: []int64{}}
	}
	err = retroMetricsOutput(out, metrics, a.jsonOutput)
	return resultCode(err), err
}

func retroMetricsOutput(out io.Writer, metrics store.Metrics, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(out).Encode(metrics)
	}
	names := make([]string, 0, len(metrics.Values))
	for name := range metrics.Values {
		names = append(names, name)
	}
	slices.Sort(names)
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, lang.Text(lang.Current(), "이름\t값\trun목록")); err != nil {
		return err
	}
	for _, name := range names {
		metric := metrics.Values[name]
		if _, err := fmt.Fprintf(w, "%s\t%.2f\t%v\n", name, metric.Value, metric.Runs); err != nil {
			return err
		}
	}
	return w.Flush()
}

func retroAttemptsCommand(ctx context.Context, a arguments, cfg config.Config, out io.Writer, until time.Time) (code int, err error) {
	duration, err := retroDuration(a.since)
	if err != nil {
		return 2, err
	}
	s, err := store.Open(filepath.Join(cfg.Project.Path, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return 1, err
	}
	defer func() {
		err = errors.Join(err, s.Close())
		if err != nil {
			code = 1
		}
	}()
	rows, err := s.AttemptLedger(ctx, until.Add(-duration), until)
	if err != nil {
		return 1, err
	}
	err = retroAttemptsOutput(out, rows, a.jsonOutput, goalNumbers(cfg.Project.Path))
	return resultCode(err), err
}

func retroAttemptsOutput(out io.Writer, rows []store.AttemptRow, asJSON bool, numbers goalNumberSet) error {
	if asJSON {
		return json.NewEncoder(out).Encode(rows)
	}
	if len(rows) == 0 {
		_, err := fmt.Fprintln(out, lang.Text(lang.Current(), "해당 기간 attempt 없음"))
		return err
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, "NO\tsource\tarm\tattempt\texec\tfinished\tmodels\trounds\toutcome\tfindings\trejected\tgrade\tgrade_blocking\tgrade_lines\tgrade(unc/cached/out)\tlanes\tcause_fixed\tcause_unresolved\timpl(unc/cached/out)\treview(unc/cached/out)\timpl_min\treview_min\tgate_min\twall_min\tspec\ttouches\tallowed\tdeps"); err != nil {
		return err
	}
	for _, r := range rows {
		verdict, blocking, lines := "–", "–", "–"
		if r.GradeVerdict != "" {
			verdict, blocking = r.GradeVerdict, strconv.Itoa(r.GradeBlocking)
		}
		if r.GradeLines != nil {
			lines = strconv.Itoa(*r.GradeLines)
		}
		if _, err := fmt.Fprintf(w, "%s/T-%d\t%s\t%s\t%d\t%d\t%t\t%s\t%d\t%s\t%d\t%d\t%s\t%s\t%s\t%d/%d/%d\t%d\t%d\t%d\t%d/%d/%d\t%d/%d/%d\t%.1f\t%.1f\t%.1f\t%.1f\t%d\t%d\t%d\t%d\n",
			numbers.Label(r.GoalSeq), r.TaskSeq, r.Source, r.Arm, r.Attempt, r.Execution, r.Finished, strings.Join(r.Models, ","), r.Rounds, r.Outcome, r.Findings, r.Rejected,
			verdict, blocking, lines, r.Grade.Input-r.Grade.CachedInput, r.Grade.CachedInput, r.Grade.Output, r.Lanes, r.CauseFixed, r.CauseUnresolved,
			r.Implement.Input-r.Implement.CachedInput, r.Implement.CachedInput, r.Implement.Output,
			r.Review.Input-r.Review.CachedInput, r.Review.CachedInput, r.Review.Output,
			r.ImplementMin, r.ReviewMin, r.GateMin, r.WallMin, r.SpecChars, r.Touches, r.Allowed, r.Deps); err != nil {
			return err
		}
	}
	return w.Flush()
}
