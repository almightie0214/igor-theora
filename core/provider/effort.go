package provider

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// EffortCandidates are the levels measured for a model whose catalog reports no efforts.
var EffortCandidates = []string{"low", "medium", "high", "xhigh", "max"}

// untestedEfforts lists the levels to measure before t may use its model.
// A catalog that reports efforts is never measured.
func untestedEfforts(t config.Target, info codex.Model) []string {
	if t.Effort == "" || info.Efforts != nil && info.MeasuredEfforts == nil {
		return nil
	}
	levels := slices.Clone(EffortCandidates)
	if !slices.Contains(levels, t.Effort) {
		levels = append(levels, t.Effort)
	}
	return slices.DeleteFunc(levels, func(level string) bool {
		return slices.ContainsFunc(info.MeasuredEfforts, func(m codex.MeasuredEffort) bool { return m.Effort == level })
	})
}

// checkTarget measures unknown efforts and checks the target against the model's capabilities.
func (r *Role) checkTarget(ctx context.Context, client *codex.Client, a *account, t config.Target, f accountFile) error {
	info, err := r.modelInfo(ctx, t.Provider, t.Model)
	if err != nil {
		return err
	}
	// One measurement per model and account in a process: a level it could not decide stays
	// unknown instead of costing extra requests before every call.
	key := [3]string{t.Provider, t.Model, f.key}
	if _, tried := r.accounts.measured.Load(key); !tried && len(untestedEfforts(t, info)) > 0 {
		info, err = r.effortCatalog(ctx, t, info)
		if err != nil {
			return err
		}
		if len(untestedEfforts(t, info)) == 0 {
			return checkModel(t, r.name, info)
		}
		// A failed measurement leaves the levels unknown; the request still goes out with the configured effort.
		err := r.measureEfforts(ctx, client, a, t, f)
		if ctx.Err() == nil {
			r.accounts.measured.Store(key, true)
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r.accounts.report(err)
		}
		if info, err = r.modelInfo(ctx, t.Provider, t.Model); err != nil {
			return err
		}
	}
	return checkModel(t, r.name, info)
}

// A configured window can create a model row before any catalog lookup.
func (r *Role) effortCatalog(ctx context.Context, t config.Target, info codex.Model) (codex.Model, error) {
	p, ok := r.accounts.providers.Find(t.Provider)
	if !ok || p.JudgeOnly || p.Models != nil || info.ProviderWindow != 0 || info.Efforts != nil || info.MeasuredEfforts != nil {
		return info, nil
	}
	return r.lookupModel(ctx, t.Provider, t.Model, false)
}

type probeResult struct {
	effort string
	err    error
}

// measureEfforts sends one short request per untested level and one without effort.
// A rejection only means "unsupported" once some probe succeeded on the same account,
// which shows the request itself is acceptable. Other failures leave the level untested.
func (r *Role) measureEfforts(ctx context.Context, client *codex.Client, a *account, t config.Target, f accountFile) error {
	value, _ := r.accounts.measureLocks.LoadOrStore([2]string{t.Provider, t.Model}, &sync.Mutex{})
	lock := value.(*sync.Mutex)
	lock.Lock()
	defer lock.Unlock()
	p, _ := r.accounts.providers.Find(t.Provider)
	known, err := r.accounts.states.LoadModels(ctx, p)
	if err != nil {
		return err
	}
	info := known[t.Model]
	levels := untestedEfforts(t, info)
	if len(levels) == 0 {
		return nil
	}
	results := probeEfforts(ctx, client, a, t, f, append(levels, ""))
	if err := ctx.Err(); err != nil {
		return err
	}
	if !slices.ContainsFunc(results, func(p probeResult) bool { return p.err == nil }) {
		return lang.Errorf("%s/%s effort 실측 실패: 모든 시험 요청이 실패함: %w", t.Provider, t.Model, results[len(results)-1].err)
	}
	measured, unclear := evaluateProbes(t, info, results)
	err = r.accounts.withRegisteredAccount(ctx, []accountFile{f}, func() error {
		return r.accounts.states.SaveMeasuredEfforts(ctx, p, t.Model, measured)
	})
	if err != nil {
		return err
	}
	supported := []string{}
	for _, m := range measured {
		if m.Supported {
			supported = append(supported, m.Effort)
		}
	}
	r.accounts.report(lang.Textf("%s/%s effort 실측: 지원 %w", t.Provider, t.Model, featureList(supported)))
	if len(unclear) > 0 && r.accounts.progress != nil {
		l := config.Language(r.accounts.home)
		var levels []string
		for _, p := range unclear {
			levels = append(levels, fmt.Sprintf("%s(%s)", p.effort, strings.Join(strings.Fields(l.Error(p.err)), " ")))
		}
		fmt.Fprintln(r.accounts.progress, l.Say("%s/%s effort 실측 중 판정하지 못한 수준: %s", t.Provider, t.Model, strings.Join(levels, ", ")))
	}
	return nil
}

// For built-ins the empty probe is only a control. Compatible servers may
// also support omission alongside named levels, so keep the result once.
func evaluateProbes(t config.Target, info codex.Model, results []probeResult) ([]codex.MeasuredEffort, []probeResult) {
	measured := slices.Clone(info.MeasuredEfforts)
	if !strings.HasPrefix(t.Provider, "custom:") || slices.ContainsFunc(measured, func(m codex.MeasuredEffort) bool { return m.Effort == "" }) {
		results = results[:len(results)-1]
	}
	var unclear []probeResult
	for _, p := range results {
		// Only an HTTP 4xx answer to this level counts against it; a failed stream or 5xx does not.
		e, ok := errors.AsType[*codex.ErrRequestRejected](p.err)
		rejected := ok && e.Status >= 400 && e.Status < 500
		if p.err == nil || rejected {
			measured = append(measured, codex.MeasuredEffort{Effort: p.effort, Supported: p.err == nil})
		} else {
			unclear = append(unclear, p)
		}
	}
	return measured, unclear
}

func probeEfforts(ctx context.Context, client *codex.Client, a *account, t config.Target, f accountFile, efforts []string) []probeResult {
	results := make([]probeResult, len(efforts))
	var wg sync.WaitGroup
	for i, effort := range efforts {
		wg.Go(func() {
			req := codex.Request{Destination: codex.Destination{Provider: t.Provider, Model: t.Model, Account: f.key}, Model: t.Model, Effort: effort, ServiceTier: t.ServiceTier, RunID: "effort-probe", Once: true,
				Instructions: codex.ProbeInstructions, Items: []codex.Item{{Kind: "message", Role: "user", Text: "OK"}}}
			res, err := client.Complete(ctx, req)
			if res.Status == "failed" && err == nil {
				err = codex.FailedResponseError(res)
			}
			if _, query := a.outcome(t.Model, res, err); query {
				a.recheck(ctx, client, f)
			}
			results[i] = probeResult{effort, err}
		})
	}
	wg.Wait()
	return results
}
