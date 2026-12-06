// Package gate verifies a fixed export candidate in a disposable workspace.
package gate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/almightie0214/igor-theora/core/implement"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

type Worker interface {
	implement.Executor
	Close() error
}

type Input struct {
	Goal, Base, Candidate string
	Definition            Definition
}

type Deps struct {
	Repo              *snapshot.Repo
	Workspace, RunDir string
	Stall             time.Duration
	Start             func(ctx context.Context, dir, cache string, readOnly bool) (Worker, error)
	RecordCheck       func(CheckResult) error
	Session           func(context.Context, string, implement.Session) (implement.Result, error)
}

type ReviewResult struct{ Status, Reason string }
type Verdict struct {
	Snapshot string
	Checks   []CheckResult
	Flags    []Flag
	Review   ReviewResult
	Pairs    PairMetrics
	Pass     bool
	Reason   string
}

func Run(ctx context.Context, in Input, deps Deps) (Verdict, error) {
	if err := in.Definition.validate(); err != nil {
		return Verdict{}, err
	}
	for {
		v, err := verify(ctx, in, deps, false)
		if err != nil {
			return v, err
		}
		current, err := deps.Repo.Snapshot(ctx)
		if err != nil {
			return v, err
		}
		if current == in.Candidate {
			v.Pass = v.Reason == "" && v.Review.Status == "done"
			return v, nil
		}
		in.Candidate = current
	}
}

func verify(ctx context.Context, in Input, d Deps, prepareOnly bool) (v Verdict, err error) {
	v.Snapshot = in.Candidate
	dir, err := os.MkdirTemp(d.Workspace, "gate-")
	if err != nil {
		return v, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	if err = d.Repo.Materialize(ctx, in.Candidate, dir, true); err != nil {
		return v, err
	}
	if err = d.Repo.AddLocalFiles(ctx, in.Base, dir); err != nil {
		return v, err
	}
	if err = d.check(ctx, dir, in.Definition, prepareOnly, &v); err != nil {
		return v, err
	}
	if prepareOnly {
		return v, nil
	}
	diff, metricPatch, err := d.Repo.ExportDiff(ctx, in.Base, in.Candidate)
	if err != nil {
		return v, err
	}
	v.Flags, v.Pairs = analyze(diff, metricPatch, in.Definition)
	if v.Reason != "" {
		return v, nil
	}
	review, err := d.review(ctx, dir, in.Goal, diff.Patch, v)
	if err != nil {
		return v, err
	}
	v.Review = review
	if review.Status != "done" {
		v.Reason = cmp.Or(review.Reason, fmt.Sprintf("reviewer status %q", review.Status))
	}
	return v, nil
}

func (d Deps) withWorker(ctx context.Context, dir string, readOnly bool, run func(Worker, string) error) (err error) {
	cache, err := os.MkdirTemp(d.Workspace, "cache-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(cache)) }()
	w, err := d.Start(ctx, dir, cache, readOnly)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	return run(w, cache)
}

func (d Deps) check(ctx context.Context, dir string, def Definition, prepareOnly bool, v *Verdict) error {
	return d.withWorker(ctx, dir, false, func(w Worker, cache string) error {
		for _, stage := range []struct {
			name     string
			commands []string
		}{{"prepare", def.Prepare}, {"checks", def.Checks}} {
			if prepareOnly && stage.name == "checks" {
				break
			}
			for _, cmd := range stage.commands {
				c, err := d.command(ctx, w, cache, stage.name, cmd)
				if err != nil {
					return err
				}
				if err := d.RecordCheck(c); err != nil {
					return err
				}
				v.Checks = append(v.Checks, c)
				if len(c.Keys) > 0 {
					v.Reason = cmp.Or(v.Reason, fmt.Sprintf("%s failed: %s (exit %d, stopped %q)", stage.name, cmd, c.Exit, c.Stopped))
					if stage.name == "prepare" {
						return nil
					}
				}
			}
		}
		return nil
	})
}
