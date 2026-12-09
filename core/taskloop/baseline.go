package taskloop

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
)

type baseline struct {
	Base     string
	Complete bool
	Checks   []gate.CheckResult
}

type measurement struct {
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

// Only the coordinator replaces the job. Join it before changing the export checkout.
func (r *run) cancelBaseline() {
	if job := r.measuring; job != nil {
		job.cancel()
		<-job.done
		r.measuring = nil
	}
}

func (r *run) startBaseline() {
	if r.measuring != nil || r.gateConflict || (r.baseline != nil && r.baseline.Complete && r.baseline.Base == r.base) {
		return
	}
	ctx, cancel := context.WithCancel(r.ctx)
	job := &measurement{cancel: cancel, done: make(chan struct{})}
	r.measuring = job
	base, def, deps := r.base, r.definition, r.gateDeps("base 검사", "base 검사")
	deps.RecordCheck = r.recordBaseChecks(base, deps.RecordCheck)
	r.workers.Go(func() {
		defer close(job.done)
		defer cancel()
		if job.err = r.recordBaseline(&baseline{Base: base}, ""); job.err != nil {
			return
		}
		checks, err := gate.MeasureBase(ctx, base, def, deps)
		if err == nil {
			err = ctx.Err()
		} else if cause := ctx.Err(); cause != nil && !errors.Is(err, cause) {
			// A Git process killed during shutdown may report only its exit code.
			err = fmt.Errorf("%w (%w)", err, cause)
		}
		if err == nil {
			err = r.recordBaseline(&baseline{Base: base, Checks: checks, Complete: true}, "")
		}
		job.err = err
		if err != nil {
			fmt.Fprintf(r.opts.Progress, "base 검사 종료 (%s): %v\n", base, err)
		}
	})
}

// Persist failures as they arrive so a stop during a later check retains the cause.
func (r *run) recordBaseChecks(base string, record func(gate.CheckResult) error) func(gate.CheckResult) error {
	var measured []gate.CheckResult
	return func(c gate.CheckResult) error {
		if err := record(c); err != nil {
			return err
		}
		measured = append(measured, c)
		if len(c.Keys) == 0 {
			return nil
		}
		return r.recordBaseline(&baseline{Base: base, Checks: measured}, gate.BaselineNote([]gate.CheckResult{c}))
	}
}

func (r *run) recordBaseline(measured *baseline, note string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var decision *store.Decision
	if note != "" {
		d := r.newDecision("decision", "harness", "base 검사 "+measured.Base, "기준선 실패를 기록하고 Task를 계속함", note)
		decision = new(store.Decision(d))
	}
	record := r.checkoutRecord()
	record.Baseline = measured
	if err := r.opts.Store.SaveCheckout(r.task.ID, record, decision); err != nil {
		return err
	}
	r.baseline = measured
	if decision != nil {
		d := gate.Decision(*decision)
		r.decisions = append(r.decisions, d)
		r.notifyDecision(d)
		return nil
	}
	stage := "base 검사 시작"
	if measured.Complete {
		stage = "base 검사 완료"
	}
	return r.event("", "harness", "baseline", stage, "")
}

func (r *run) awaitBaseline(ctx context.Context) error {
	if job := r.measuring; job != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-job.done:
			return job.err
		}
	}
	return nil
}

// Called after measurement has finished, including during shutdown.
func (r *run) withBaselineNote(body string) string {
	if r.baseline != nil {
		if note := gate.BaselineNote(r.baseline.Checks); note != "" {
			return strings.TrimSpace(body + "\n\n" + note)
		}
	}
	return body
}
