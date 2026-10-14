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
	if _, err := fmt.Fprintln(w, "이름\t값\trun목록"); err != nil {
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
