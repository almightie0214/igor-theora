// Package implement runs one model session against a sandbox worker.
package implement

import (
	"cmp"
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

//go:embed contract.md
var defaultContract string

type Provider interface {
	Window(context.Context, string, string) (int, error)
	Complete(context.Context, codex.Request) (codex.Response, error)
}

type Session struct {
	Compact                           int
	Provider                          Provider
	Executor                          Executor
	Stall                             time.Duration
	Contract                          string // Empty uses the embedded Theora contract.
	AgentsMD, ClaudeMD, Goal, Handoff string

	// Both callbacks run synchronously. Their arguments are read-only.
	Record    func(Event)
	AfterTool func(call, output codex.Item) error
}

// Event contains one request, response, compaction, or tool item. Err accompanies
// a provider response when Complete returned an error.
type Event struct {
	Compaction *Compaction
	Request    *codex.Request
	Response   *codex.Response
	Item       *codex.Item
	Err        error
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

// Run starts a fresh session.
func Run(ctx context.Context, spec Session) (Result, error) {
	s := conversation{Session: spec}
	if s.Provider == nil || s.Executor == nil {
		return Result{Reason: Failed}, errors.New("implement: provider and executor are required")
	}
	s.Compact = cmp.Or(s.Compact, config.DefaultCompact)
	if s.Compact < 1 || s.Compact > 100 {
		return Result{Reason: Failed}, errors.New("invalid compaction percentage")
	}
	s.initial = s.initialRequest()
	return s.run(ctx)
}

func (s *conversation) run(ctx context.Context) (Result, error) {
	result := Result{Reason: Failed}
	req := s.initial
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
		compact, err := s.shouldCompact(ctx, resp)
		if err != nil {
			if ctx.Err() != nil {
				result.Reason = Canceled
			}
			return result, err
		}
		report, reason, err := s.applyResponse(ctx, &req, resp)
		if reason != "" {
			result.Report, result.Reason = report, reason
			return result, err
		}
		if compact {
			reason, err := s.compact(ctx, &req, resp.Usage.Input, &result.Usage, &first)
			if reason != "" {
				result.Reason = reason
				return result, err
			}
		}
	}
}

func (s *conversation) applyResponse(ctx context.Context, req *codex.Request, resp codex.Response) (*Report, Reason, error) {
	s.idle++
	req.Items = append(req.Items, resp.Items...)
	for _, call := range resp.Items {
		if call.Kind != "function_call" {
			continue
		}
		s.idle = 0
		s.record(Event{Item: &call})
		if ctx.Err() != nil {
			return nil, Canceled, ctx.Err()
		}
		out, report, err := s.finishCall(ctx, call, resp.Status == "incomplete")
		if err != nil {
			return nil, Failed, err
		}
		req.Items = append(req.Items, out)
		if ctx.Err() != nil {
			return nil, Canceled, ctx.Err()
		}
		if report != nil {
			return report, Reported, nil
		}
	}
	req.Items = append(req.Items, s.images...)
	s.images = nil
	if s.idle == noProgressLimit {
		return nil, NoProgress, nil
	}
	if s.idle > 0 {
		req.Items = append(req.Items, message("작업을 계속 진행하거나 report로 결과를 남기세요."))
	}
	return nil, "", nil
}

func (s Session) initialRequest() codex.Request {
	req := codex.Request{
		RunID:        rand.Text(),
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

func (s *conversation) finishCall(ctx context.Context, call codex.Item, incomplete bool) (codex.Item, *Report, error) {
	var report *Report
	text := "error: model output was truncated; retry the tool call"
	if !incomplete {
		text, report = s.execute(ctx, call)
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
