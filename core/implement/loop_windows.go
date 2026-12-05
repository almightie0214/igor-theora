// Package implement runs one model session against a sandbox worker.
package implement

import (
	"cmp"
	"context"
	"crypto/rand"
	_ "embed"
	"errors"

	"github.com/almightie0214/igor-theora/core/codex"
)

//go:embed contract.md
var defaultContract string

type Provider interface {
	Complete(context.Context, codex.Request) (codex.Response, error)
}

type Session struct {
	Provider                          Provider
	Executor                          Executor
	Model, Effort                     string
	Contract                          string // Empty uses the embedded Theora contract.
	AgentsMD, ClaudeMD, Goal, Handoff string

	// Both callbacks run synchronously. Their arguments are read-only.
	Record    func(Event)
	AfterTool func(call, output codex.Item) error
}

// Event contains exactly one request, response, or tool item. Err accompanies
// a provider response when Complete returned an error.
type Event struct {
	Request  *codex.Request
	Response *codex.Response
	Item     *codex.Item
	Err      error
}

type Reason string

const (
	Reported    Reason = "report"
	Canceled    Reason = "canceled"
	NoProgress  Reason = "no_progress"
	ContextFull Reason = "context_full"
	Failed      Reason = "error"
)

type Report struct {
	Status  string
	Summary string
}

type Result struct {
	Reason Reason
	Report *Report
	Usage  codex.Usage
}

const noProgressLimit = 3

// Run starts a fresh session. Start the worker with the same context so
// cancellation also interrupts an in-flight sandbox command.
func Run(ctx context.Context, s Session) (Result, error) {
	result := Result{Reason: Failed}
	if s.Provider == nil || s.Executor == nil {
		return result, errors.New("implement: provider and executor are required")
	}
	req := s.initialRequest()
	var idle int
	first := true
	for {
		if ctx.Err() != nil {
			result.Reason = Canceled
			return result, ctx.Err()
		}
		resp, reason, err := s.complete(ctx, req, &result.Usage, &first)
		if reason != "" {
			result.Reason = reason
			return result, err
		}
		idle++
		req.Items = append(req.Items, resp.Items...)
		for _, call := range resp.Items {
			if call.Kind != "function_call" {
				continue
			}
			idle = 0
			s.record(Event{Item: &call})
			if ctx.Err() != nil {
				result.Reason = Canceled
				return result, ctx.Err()
			}
			out, report, err := s.finishCall(call, resp.Status == "incomplete")
			if err != nil {
				return result, err
			}
			req.Items = append(req.Items, out)
			if ctx.Err() != nil {
				result.Reason = Canceled
				return result, ctx.Err()
			}
			if report != nil {
				result.Reason, result.Report = Reported, report
				return result, nil
			}
		}
		if idle == noProgressLimit {
			result.Reason = NoProgress
			return result, nil
		}
		if idle > 0 {
			req.Items = append(req.Items, message("작업을 계속 진행하거나 report로 결과를 남기세요."))
		}
	}
}

func (s Session) initialRequest() codex.Request {
	req := codex.Request{
		Model: s.Model, Effort: s.Effort, RunID: rand.Text(),
		CLI:          &codex.CLIContext{NoNativeTools: true},
		Instructions: cmp.Or(s.Contract, defaultContract), Tools: toolSpecs(),
	}
	for _, doc := range []struct{ name, text string }{
		{"AGENTS.md", s.AgentsMD}, {"CLAUDE.md", s.ClaudeMD},
		{"Goal", s.Goal}, {"Handoff", s.Handoff},
	} {
		if doc.text != "" {
			req.Items = append(req.Items, message("# "+doc.name+"\n"+doc.text))
		}
	}
	return req
}

func (s Session) complete(ctx context.Context, req codex.Request, usage *codex.Usage, first *bool) (codex.Response, Reason, error) {
	s.record(Event{Request: new(req)})
	resp, err := s.Provider.Complete(ctx, req)
	s.record(Event{Response: &resp, Err: err})
	for _, tried := range resp.Tried {
		addUsage(usage, tried.Usage, *first)
		*first = false
	}
	// Some providers return only Tried when every attempt failed.
	if len(resp.Tried) == 0 || err == nil || resp.Status != "" || resp.Usage != (codex.Usage{}) {
		addUsage(usage, resp.Usage, *first)
		*first = false
	}
	if ctx.Err() != nil {
		return resp, Canceled, ctx.Err()
	}
	if err == nil && resp.Status == "failed" {
		err = codex.FailedResponseError(resp)
	}
	if _, small := errors.AsType[*codex.ErrWindowTooSmall](err); small || errors.Is(err, codex.ErrContextOverflow) {
		return resp, ContextFull, nil
	}
	if err != nil {
		return resp, Failed, err
	}
	return resp, "", nil
}

func (s Session) finishCall(call codex.Item, incomplete bool) (codex.Item, *Report, error) {
	var report *Report
	text := "error: model output was truncated; retry the tool call"
	if !incomplete {
		text, report = execute(s.Executor, call)
	}
	out := codex.Item{Kind: "function_call_output", Name: call.Name, CallID: call.CallID, Output: text}
	s.record(Event{Item: &out})
	if s.AfterTool != nil {
		return out, report, s.AfterTool(call, out)
	}
	return out, report, nil
}

func message(text string) codex.Item {
	return codex.Item{Kind: "message", Role: "user", Text: text}
}

func (s Session) record(event Event) {
	if s.Record != nil {
		s.Record(event)
	}
}

func addUsage(total *codex.Usage, u codex.Usage, first bool) {
	if first {
		*total = u
		return
	}
	total.Input += u.Input
	total.Output += u.Output
	total.CachedInput += u.CachedInput
	total.CacheWrite5m += u.CacheWrite5m
	total.CacheWrite1h += u.CacheWrite1h
	total.Known.Input = total.Known.Input && u.Known.Input
	total.Known.Output = total.Known.Output && u.Known.Output
	total.Known.CachedInput = total.Known.CachedInput && u.Known.CachedInput
	total.Known.CacheWrite5m = total.Known.CacheWrite5m && u.Known.CacheWrite5m
	total.Known.CacheWrite1h = total.Known.CacheWrite1h && u.Known.CacheWrite1h
}
