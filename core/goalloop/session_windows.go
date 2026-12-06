package goalloop

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/session"
)

func (r *run) event(piece, role, kind, summary, path string) error {
	return r.opts.Store.Event(r.goal.ID, r.wheel, piece, role, kind, strings.Join(strings.Fields(summary), " "), path)
}
func (r *run) gateSession(ctx context.Context, role string, s session.Session) (session.Result, error) {
	s.Provider = r.opts.Reviewer
	if role == "gate-init" {
		s.Provider = r.opts.Implementer
	}
	return r.readSession(ctx, "", s)
}

func (r *run) readSession(ctx context.Context, piece string, s session.Session) (session.Result, error) {
	brief := s.Brief
	for {
		res, err := r.session(ctx, piece, s, nil, store.Checkpoint{})
		if err != nil || res.Reason != session.ContextFull {
			return res, err
		}
		r.mu.Lock()
		s.Brief = brief + "\n\n# Handoff\n" + r.handoffTextLocked()
		r.mu.Unlock()
	}
}
func (r *run) session(ctx context.Context, piece string, s session.Session, report *pieceReport, checkpoint store.Checkpoint) (session.Result, error) {
	var err error
	if checkpoint.ID == 0 {
		checkpoint, err = r.opts.Store.StartSession(r.goal.ID, r.wheel, piece, s.Role, r.dir)
	} else {
		s.Resume = true
		err = r.opts.Store.ReopenSession(checkpoint.ID)
	}
	s.Transcript = checkpoint.Path
	if err != nil {
		r.abort(err)
		return session.Result{}, err
	}
	if s.Role == "orchestrator" {
		r.coordinatorPath = s.Transcript
	}
	s.Compact, s.Tools.Stall = r.opts.Compact, r.opts.Stall
	var recordErr error
	backgrounds := map[uint64]int{}
	s.Record = func(e session.Event) {
		if recordErr != nil {
			return
		}
		recordErr = r.recordEvent(piece, s.Role, s.Transcript, e)
		if recordErr != nil {
			r.abort(recordErr)
			return
		}
		if s.Role == "orchestrator" {
			recordErr = r.recordDelivery(e)
			if recordErr == nil && e.Request != nil && !e.Memo && r.previous != nil && r.notice != "" {
				recordErr = r.opts.Store.SpecNotified(r.goal.ID)
				r.notice = ""
			}
			if recordErr != nil {
				r.abort(recordErr)
				return
			}
		}
		if report != nil && e.Work != nil && e.Work.Command != "" {
			report.command(e.Work, backgrounds)
			recordErr = r.opts.Store.PieceCommands(r.goal.ID, piece, report.Commands)
			if recordErr != nil {
				r.abort(recordErr)
			}
		}
	}
	if s.Role == "implementer" {
		s.AfterTool = func(call, _ codex.Item) error {
			id, err := r.store.Snapshot(ctx)
			if err != nil {
				return err
			}
			err = r.event(piece, s.Role, "snapshot", call.CallID+" "+id, s.Transcript)
			if err != nil {
				r.abort(err)
			}
			return err
		}
	}
	res, err := session.Run(ctx, s)
	if report != nil {
		report.Tokens += res.Usage.Input + res.Usage.Output
	}
	endErr := r.opts.Store.EndSession(checkpoint.ID, string(res.Reason))
	if endErr != nil {
		r.abort(endErr)
	}
	return res, errors.Join(err, recordErr, endErr)
}

func (p *pieceReport) command(w *session.WorkFact, backgrounds map[uint64]int) {
	f := commandFact{Command: w.Command, Exit: w.Exit, Stopped: w.Stopped}
	if w.Background != 0 {
		if i, ok := backgrounds[w.Background]; ok {
			p.Commands[i] = f
			return
		}
		backgrounds[w.Background] = len(p.Commands)
	}
	p.Commands = append(p.Commands, f)
}

func (r *run) recordEvent(piece, role, path string, e session.Event) error {
	kind, summary := eventSummary(e)
	if e.Memo {
		kind = "memo_" + kind
	}
	if e.Err != nil {
		summary += " " + e.Err.Error()
	}
	if err := r.event(piece, role, kind, summary, path); err != nil {
		return err
	}
	resp := e.Response
	if resp == nil {
		return nil
	}
	for _, t := range resp.Tried {
		if err := r.opts.Store.Usage(r.goal.ID, r.wheel, piece, role, t.Provider, t.Model, t.Account, t.Usage.Input+t.Usage.Output); err != nil {
			return err
		}
	}
	if e.Err != nil && resp.Status == "" && len(resp.Items) == 0 && resp.Usage == (codex.Usage{}) {
		return nil
	}
	return r.opts.Store.Usage(r.goal.ID, r.wheel, piece, role, resp.Provider, resp.Model, resp.Account, resp.Usage.Input+resp.Usage.Output)
}

func eventSummary(e session.Event) (kind, summary string) {
	switch {
	case e.Request != nil:
		return "model_request", fmt.Sprintf("%d items, %d tools", len(e.Request.Items), len(e.Request.Tools))
	case e.Response != nil:
		return "model_response", fmt.Sprintf("%s/%s %s, %d items", e.Response.Provider, e.Response.Model, e.Response.Status, len(e.Response.Items))
	case e.Compaction != nil:
		return "compaction", fmt.Sprintf("%d input tokens, items %d-%d", e.Compaction.InputTokens, e.Compaction.First, e.Compaction.Last)
	case e.Window != nil:
		return "window_refresh", fmt.Sprintf("%s/%s %d -> %d", e.Window.Provider, e.Window.Model, e.Window.Old, e.Window.New)
	case e.Work != nil && e.Work.Command != "":
		if e.Work.Exit != nil {
			return e.Item.Kind, fmt.Sprintf("%s (exit %d, stopped %q)", e.Work.Command, *e.Work.Exit, e.Work.Stopped)
		}
		return e.Item.Kind, e.Work.Command
	case e.Item.Kind == "function_call_output":
		if strings.HasPrefix(e.Item.Output, "error:") {
			return e.Item.Kind, e.Item.Name + " " + e.Item.CallID + " rejected"
		}
		return e.Item.Kind, fmt.Sprintf("%s %s (%d bytes)", e.Item.Name, e.Item.CallID, len(e.Item.Output))
	default:
		return e.Item.Kind, e.Item.Name + " " + e.Item.CallID
	}
}

func (r *run) recordDelivery(e session.Event) error {
	if e.Item == nil || e.Item.Kind != "function_call_output" || e.Item.Name != "wait" || r.delivering == "" {
		return nil
	}
	err := r.opts.Store.Delivered(r.goal.ID, r.delivering)
	r.delivering = ""
	return err
}
