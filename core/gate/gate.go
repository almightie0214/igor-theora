// Package gate verifies a fixed export candidate in a disposable workspace.
package gate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/fileio"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

type Worker interface {
	session.Executor
	Close() error
}

type Input struct {
	Base, Candidate         string
	Definition              Definition
	Outcome                 string
	Criteria                []Criterion
	OutOfScope, Constraints []string
	Acceptance              *Acceptance
	Decisions               []Decision
	PreviousTimes           *CheckTimes
	PreviousFindings        []session.Finding
	PieceReports            string
}

type Criterion struct {
	Text   string `json:"text"`
	Verify string `json:"verify"`
}

type Acceptance struct {
	Command    string            `json:"command"`
	FileHashes map[string]string `json:"file_hashes"`
}

type Decision struct {
	Round      int    `json:"round"`
	RecordedAt string `json:"recorded_at"`
	Kind       string `json:"kind"`
	Actor      string `json:"actor"`
	Situation  string `json:"situation"`
	Choice     string `json:"choice"`
	Reason     string `json:"reason"`
}

type Deps struct {
	Repo              *snapshot.Repo
	Workspace, RunDir string
	Stall             time.Duration
	Start             func(ctx context.Context, dir, cache string, readOnly bool) (Worker, error)
	RecordCheck       func(CheckResult) error
	Session           func(context.Context, string, session.Session) (session.Result, error)
}

type ReviewResult struct {
	Findings []session.Finding `json:"findings"`
	Reason   string            `json:"reason,omitempty"`
}
type Verdict struct {
	Snapshot string
	Checks   []CheckResult
	Skipped  []string // checks whose paths no changed file is under
	Flags    []Flag
	Review   ReviewResult
	Times    CheckTimes `json:"current_check_times"`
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
			v.Pass = v.Reason == "" && v.Review.Findings != nil && len(v.Review.Findings) == 0
			return v, nil
		}
		in.Candidate = current
	}
}

func verify(ctx context.Context, in Input, d Deps, prepareOnly bool) (v Verdict, err error) {
	d.Repo = d.Repo.ForRun() // the snapshots below are listed and ignore-checked once
	v.Snapshot = in.Candidate
	dir, err := os.MkdirTemp(d.Workspace, "gate-")
	if err != nil {
		return v, err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(dir)) }()
	if err = d.Repo.Materialize(ctx, in.Candidate, dir, true); err != nil {
		return v, err
	}
	if err = d.Repo.AddLocalFiles(ctx, in.Base, dir); err != nil {
		return v, err
	}
	if prepareOnly {
		if missing := in.Definition.missingPaths(dir); len(missing) > 0 {
			v.Reason = "check paths not in base: " + strings.Join(missing, ", ")
			return v, nil
		}
		return v, d.check(ctx, dir, in, nil, true, &v)
	}
	diff, err := d.Repo.ExportDiff(ctx, in.Base, in.Candidate)
	if err != nil {
		return v, err
	}
	checks, skipped := in.Definition.selected(diff.Changes)
	v.Skipped = skipped
	if err = d.check(ctx, dir, in, checks, false, &v); err != nil {
		return v, err
	}
	def := in.Definition
	if in.Acceptance != nil {
		def.Checks = append(slices.Clone(def.Checks), Check{Run: in.Acceptance.Command})
	}
	v.Flags = analyze(diff, def)
	v.Times = checkTimes(v.Checks)
	if in.Acceptance != nil {
		flags, err := in.Acceptance.changed(ctx, d.Repo, in.Candidate)
		if err != nil {
			return v, err
		}
		v.Flags = append(v.Flags, flags...)
	}
	if v.Reason != "" {
		return v, nil
	}
	review, err := d.review(ctx, dir, in, diff.Patch, v)
	if err != nil {
		return v, err
	}
	v.Review = review
	v.Reason = review.Reason
	if len(review.Findings) > 0 {
		v.Reason = fmt.Sprintf("최종 리뷰 지적 %d건", len(review.Findings))
	}
	return v, nil
}

func (a Acceptance) changed(ctx context.Context, repo *snapshot.Repo, candidate string) ([]Flag, error) {
	paths := slices.Sorted(maps.Keys(a.FileHashes))
	hashes, err := repo.FileHashes(ctx, candidate, paths)
	if err != nil {
		return nil, err
	}
	var flags []Flag
	for _, path := range paths {
		if hashes[path] != a.FileHashes[path] {
			flags = append(flags, Flag{"acceptance", path, "pinned acceptance file removed or changed"})
		}
	}
	return flags, nil
}

func (d Deps) withWorker(ctx context.Context, dir string, readOnly bool, run func(Worker, string) error) (err error) {
	cache, err := os.MkdirTemp(d.Workspace, "cache-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(cache)) }()
	w, err := d.Start(ctx, dir, cache, readOnly)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	return run(w, cache)
}

func (d Deps) check(ctx context.Context, dir string, in Input, checks []string, prepareOnly bool, v *Verdict) error {
	var acceptance []string
	if in.Acceptance != nil {
		acceptance = []string{in.Acceptance.Command}
	}
	return d.withWorker(ctx, dir, false, func(w Worker, cache string) error {
		for _, stage := range []struct {
			name     string
			commands []string
		}{{"prepare", in.Definition.Prepare}, {"checks", checks}, {"acceptance", acceptance}} {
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
					v.Reason = cmp.Or(v.Reason, fmt.Sprintf("%s failed: %s (%s)", stage.name, cmd, sandbox.Outcome(c.Exit, c.Stopped)))
					if stage.name == "prepare" {
						return nil
					}
				}
			}
		}
		return nil
	})
}
