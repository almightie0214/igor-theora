// Package gate verifies a fixed export candidate in a disposable workspace.
package gate

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

type Worker interface {
	session.Executor
	Close() error
}

type Input struct {
	Base, Candidate  string
	Definition       Definition
	TaskBrief        string
	CheckConflict    string
	Decisions        []Decision
	PreviousTimes    *CheckTimes
	PreviousFindings []session.Finding
	PieceReports     string
}

type Criterion struct {
	Text   string `json:"text"`
	Verify string `json:"verify"`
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
	Network           func() json.RawMessage
	Repo              *snapshot.Repo
	Workspace, RunDir string
	Stall             time.Duration
	Start             func(ctx context.Context, dir string, readOnly bool) (Worker, string, error)
	RecordCheck       func(CheckResult) error
	EnterCheck        func(command string) func()
	Session           func(context.Context, session.Session) (session.Result, error)
}

type ReviewResult struct {
	Findings []session.Finding `json:"findings"`
	Reason   string            `json:"reason,omitempty"`
}
type Verdict struct {
	Snapshot         string
	Checks           []CheckResult
	Skipped          []string // checks whose paths no changed file is under
	Flags            []Flag
	Review           ReviewResult
	Times            CheckTimes `json:"current_check_times"`
	Pass             bool
	ConflictAccepted bool
	OwnDefinition    bool
	Reason           string
}

func Run(ctx context.Context, in Input, deps Deps) (Verdict, error) {
	if err := in.Definition.validate(); err != nil {
		return Verdict{}, err
	}
	for {
		v, err := verify(ctx, in, deps)
		if err != nil {
			return v, err
		}
		current, err := deps.Repo.Snapshot(ctx)
		if err != nil {
			return v, err
		}
		if current == in.Candidate {
			v.Pass = v.Reason == "" && v.Review.Findings != nil && len(v.Review.Findings) == 0
			v.ConflictAccepted = v.Pass && in.CheckConflict != "" && OnlyCheckFailures(v.Checks)
			return v, nil
		}
		in.Candidate = current
	}
}

func (d Deps) withSnapshot(ctx context.Context, base, id string, run func(string) error) (err error) {
	dir, err := os.MkdirTemp(d.Workspace, "gate-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(dir)) }()
	if err = d.Repo.CheckoutExport(ctx, id, dir); err != nil {
		return err
	}
	if err = d.Repo.AddLocalFiles(ctx, base, dir); err != nil {
		return err
	}
	return run(dir)
}

// VerifyDefinition runs every configured check against a clean base.
func VerifyDefinition(ctx context.Context, base string, def Definition, d Deps) error {
	d.Repo = d.Repo.ForRun()
	checks := def.preparePlan()
	for _, c := range def.Checks {
		checks = append(checks, CheckResult{Stage: "checks", Command: c.Run})
	}
	var v Verdict
	err := d.withSnapshot(ctx, base, base, func(dir string) error {
		return d.check(ctx, dir, checks, verifyBase, &v)
	})
	if v.Reason != "" {
		return errors.Join(errors.New(v.Reason), err)
	}
	return err
}

func verify(ctx context.Context, in Input, d Deps) (v Verdict, err error) {
	defer d.EnterCheck("")()
	d.Repo = d.Repo.ForRun()
	v.Snapshot = in.Candidate
	err = d.withSnapshot(ctx, in.Base, in.Candidate, func(dir string) error {
		return d.verifyCandidate(ctx, dir, in, &v)
	})
	return v, err
}

func (d Deps) verifyCandidate(ctx context.Context, dir string, in Input, v *Verdict) error {
	diff, err := d.Repo.ExportDiff(ctx, in.Base, in.Candidate)
	if err != nil {
		return err
	}
	checks, skipped := in.Definition.plan(diff.Changes)
	v.Skipped = skipped
	if err = d.check(ctx, dir, checks, judgeCandidate, v); err != nil {
		return err
	}
	v.Flags = analyze(diff, in.Definition)
	v.Times = checkTimes(v.Checks)
	if v.Reason != "" && (in.CheckConflict == "" || !OnlyCheckFailures(v.Checks)) {
		return nil
	}
	review, err := d.review(ctx, dir, in, diff.Patch, *v)
	if err != nil {
		return err
	}
	v.Review = review
	v.Reason = review.Reason
	if len(review.Findings) > 0 {
		v.Reason = fmt.Sprintf("최종 리뷰 지적 %d건", len(review.Findings))
	}
	return nil
}

// OnlyCheckFailures applies to both a fresh verdict and its saved failures.
func OnlyCheckFailures(checks []CheckResult) bool {
	failed := false
	for _, c := range checks {
		if c.Stopped != "" {
			return false
		}
		if c.Exit != 0 {
			if c.Stage != "checks" {
				return false
			}
			failed = true
		}
	}
	return failed
}

type checkPurpose int

const (
	judgeCandidate checkPurpose = iota
	verifyBase
)

// PrepareWorkspace runs only the setup commands. The caller owns the worker
// and the Task's writable cache, which must survive for the implementers.
func (d Deps) PrepareWorkspace(ctx context.Context, w Worker, cache string, def Definition) error {
	for _, check := range def.preparePlan() {
		c, err := d.runCheck(ctx, w, cache, check, false)
		if err != nil {
			return err
		}
		if c.Exit != 0 || c.Stopped != "" {
			return lang.Errorf("작업 환경 준비 실패: %s (%s)\n%s", c.Command, sandbox.Outcome(c.Exit, c.Stopped), c.Tail)
		}
	}
	return nil
}

func (d Deps) runCheck(ctx context.Context, w Worker, cache string, check CheckResult, keepOutput bool) (CheckResult, error) {
	c, err := d.command(ctx, w, cache, check, keepOutput)
	if err != nil {
		return c, err
	}
	return c, d.RecordCheck(c)
}

func (d Deps) check(ctx context.Context, dir string, checks []CheckResult, purpose checkPurpose, v *Verdict) (err error) {
	if len(checks) == 0 {
		return nil
	}
	w, cache, err := d.Start(ctx, dir, false)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, w.Close(), fileio.RemoveAll(cache)) }()
	for _, check := range checks {
		c, err := d.runCheck(ctx, w, cache, check, purpose == judgeCandidate)
		if err != nil {
			return err
		}
		switch purpose {
		case judgeCandidate:
			if len(c.Keys) > 0 {
				v.Reason = cmp.Or(v.Reason, fmt.Sprintf("%s failed: %s (%s)", c.Stage, c.Command, sandbox.Outcome(c.Exit, c.Stopped)))
			}
		case verifyBase:
			if v.Reason == "" && (c.Exit != 0 || c.Stopped != "") {
				v.Reason = fmt.Sprintf("검사 정의 확인 실패: %s (%s)\n%s", c.Command, sandbox.Outcome(c.Exit, c.Stopped), c.Tail)
			}
		}
		v.Checks = append(v.Checks, c)
		if v.Reason != "" && c.Stage == "prepare" {
			break
		}
	}
	return nil
}
