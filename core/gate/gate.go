// Package gate verifies a fixed export candidate in a disposable workspace.
package gate

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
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
	Acceptance       *Acceptance
	Decisions        []Decision
	PreviousTimes    *CheckTimes
	PreviousFindings []session.Finding
	PieceReports     string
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
			return v, nil
		}
		in.Candidate = current
	}
}

func (d Deps) withSnapshot(ctx context.Context, base, id string, run func(string) error) error {
	return d.withCheckout(ctx, base, func(dir string) error {
		return d.Repo.CheckoutExport(ctx, id, dir)
	}, run)
}

func (d Deps) withCheckout(ctx context.Context, base string, checkout, run func(string) error) (err error) {
	dir, err := os.MkdirTemp(d.Workspace, "gate-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(dir)) }()
	if err = checkout(dir); err != nil {
		return err
	}
	if err = d.Repo.AddLocalFiles(ctx, base, dir); err != nil {
		return err
	}
	return run(dir)
}

// CheckAcceptance runs the proposed tests without carrying earlier pieces'
// implementation into the checkout. Their expected failure stays in the report.
func CheckAcceptance(ctx context.Context, base, start, end, command string, def Definition, d Deps) ([]CheckResult, string, error) {
	defer d.EnterCheck("")()
	d.Repo = d.Repo.ForRun()
	checks := append(def.preparePlan(), CheckResult{Stage: "acceptance", Command: command})
	var v Verdict
	err := d.withCheckout(ctx, base, func(dir string) error {
		return d.Repo.CheckoutChanges(ctx, base, start, end, dir)
	}, func(dir string) error {
		return d.check(ctx, dir, checks, beforePin, &v)
	})
	return v.Checks, v.Reason, err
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
	if in.Acceptance != nil {
		checks = append(checks, CheckResult{Stage: "acceptance", Command: in.Acceptance.Command})
	}
	if err = d.check(ctx, dir, checks, judgeCandidate, v); err != nil {
		return err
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
			return err
		}
		v.Flags = append(v.Flags, flags...)
		for _, f := range flags {
			v.Reason = cmp.Or(v.Reason, f.Path+" · "+f.Detail)
		}
	}
	if v.Reason != "" && (in.CheckConflict == "" || !OnlyCheckFailures(v.Checks, v.Flags)) {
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
func OnlyCheckFailures(checks []CheckResult, flags []Flag) bool {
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
	return failed && !slices.ContainsFunc(flags, func(f Flag) bool { return f.Kind == "acceptance" })
}

func (a Acceptance) changed(ctx context.Context, repo *snapshot.Repo, candidate string) ([]Flag, error) {
	paths := slices.Sorted(maps.Keys(a.FileHashes))
	hashes, err := repo.FileHashes(ctx, candidate, paths)
	if err != nil {
		return nil, err
	}
	var flags []Flag
	for _, path := range paths {
		pinned, current := a.FileHashes[path], hashes[path]
		var detail string
		switch {
		case pinned == current:
			continue
		case current == "":
			detail = "후보에서 고정한 인수 테스트 파일을 지웠습니다."
		case pinned == "":
			detail = "인수 테스트 조각에서 지운 파일이 후보에 다시 생겼습니다."
		default:
			detail = "후보에서 고정한 인수 테스트 파일의 내용이 바뀌었습니다."
		}
		flags = append(flags, Flag{"acceptance", path, detail})
	}
	return flags, nil
}

type checkPurpose int

const (
	judgeCandidate checkPurpose = iota
	beforePin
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
			return fmt.Errorf("작업 환경 준비 실패: %s (%s)\n%s", c.Command, sandbox.Outcome(c.Exit, c.Stopped), c.Tail)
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
		case beforePin:
			v.Reason = c.pinFailure()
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
