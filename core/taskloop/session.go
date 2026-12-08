package taskloop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

func (r *run) event(piece, role, kind, summary, path string) error {
	return r.opts.Store.Event(r.task.ID, r.round, piece, role, kind, strings.Join(strings.Fields(summary), " "), path)
}
func (r *run) gateSession(ctx context.Context, role string, s session.Session) (session.Result, error) {
	s.Provider = r.opts.roles.Reviewer
	if role == "gate-init" {
		s.Provider = r.opts.roles.Implementer
	}
	return r.readSession(ctx, nil, s)
}

func (r *run) readSession(ctx context.Context, p *piece, s session.Session) (session.Result, error) {
	brief := s.Brief
	for {
		res, err := r.session(ctx, p, s, nil, store.Checkpoint{})
		if err != nil || res.Reason != session.ContextFull {
			return res, err
		}
		r.mu.Lock()
		s.Brief = brief + "\n\n# Handoff\n" + r.handoffTextLocked()
		r.mu.Unlock()
	}
}
func (r *run) session(ctx context.Context, p *piece, s session.Session, report *pieceReport, checkpoint store.Checkpoint) (session.Result, error) {
	var piece string
	if p != nil {
		piece = p.ID
	}
	var err error
	if checkpoint.ID == 0 {
		checkpoint, err = r.opts.Store.StartSession(r.task.ID, piece, s.Role, r.dir)
	} else {
		s.Resume = true
		err = r.opts.Store.ReopenSession(checkpoint.ID)
	}
	s.Transcript = checkpoint.Path
	if err != nil {
		r.abort(err)
		return session.Result{}, err
	}
	s.Compact, s.Tools.Stall = r.opts.compact, r.opts.stall
	var finishDelivery func(bool) error
	if s.Role == "orchestrator" {
		s.BeforeReceive = func() ([]session.Message, error) {
			rows, finish, err := r.opts.Store.BeginDelivery(ctx, r.task.ID)
			finishDelivery = finish
			var inbox []session.Message
			for _, row := range rows {
				inbox = append(inbox, session.Message{From: "human", Text: row.Body})
			}
			return inbox, err
		}
	}
	s.Provider = usageProvider{Provider: s.Provider, run: r, piece: p, role: s.Role, sessionID: checkpoint.ID}
	var recordErr error
	backgrounds := map[uint64]int{}
	s.Record = func(e session.Event) {
		if recordErr != nil {
			return
		}
		if finishDelivery != nil && e.Request != nil && !e.Memo {
			recordErr = finishDelivery(true)
			finishDelivery = nil
			if recordErr != nil {
				r.abort(recordErr)
				return
			}
		}
		recordErr = r.recordEvent(piece, s.Role, checkpoint.Path, e)
		if recordErr != nil {
			r.abort(recordErr)
			return
		}
		if e.Request != nil && !e.Memo && s.Role == "orchestrator" {
			recordErr = r.specReceived()
			if recordErr != nil {
				r.abort(recordErr)
				return
			}
		}
		if report != nil && e.Work != nil && e.Work.Command != "" {
			report.command(e.Work, backgrounds)
			recordErr = r.opts.Store.PieceCommands(r.task.ID, piece, report.Commands)
			if recordErr != nil {
				r.abort(recordErr)
			}
		}
	}
	if s.Role == "implementer" && piece != "" {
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
	if finishDelivery != nil {
		err = errors.Join(err, finishDelivery(false))
	}
	if report != nil {
		report.Tokens += res.Usage.Input + res.Usage.Output
	}
	endErr := r.opts.Store.EndSession(checkpoint.ID, string(res.Reason))
	if endErr != nil {
		r.abort(endErr)
	}
	return res, errors.Join(err, recordErr, endErr)
}

func (r *run) specReceived() error {
	if r.previous == nil || r.notice == "" {
		return nil
	}
	r.notice = ""
	return r.opts.Store.SpecNotified(r.task.ID)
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
	if e.MCP != nil {
		return r.recordMCP(piece, role, path, *e.MCP)
	}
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
	if e.Work != nil && e.Work.Command != "" {
		return r.stalled(strings.TrimSpace(piece+" "+role), e.Work.Command, e.Work.Stopped)
	}
	return nil
}

// Capture the round at the provider call, including retries made by a background memo.
type usageProvider struct {
	session.Provider
	run       *run
	piece     *piece
	role      string
	sessionID int64
}

func (p usageProvider) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	var round int
	var pieceID string
	if p.piece != nil {
		round, pieceID = p.piece.Round, p.piece.ID
	} else {
		p.run.mu.Lock()
		round = p.run.round
		p.run.mu.Unlock()
	}
	resp, err := p.Provider.Complete(ctx, req)
	if writeErr := p.record(round, pieceID, resp, err); writeErr != nil {
		p.run.abort(writeErr)
		return resp, errors.Join(err, writeErr)
	}
	return resp, err
}

func (p usageProvider) record(round int, piece string, resp codex.Response, err error) error {
	write := func(provider, model, account string, u codex.Usage) error {
		return p.run.opts.Store.Usage(p.run.task.ID, round, piece, p.role, p.sessionID, provider, model, account, u)
	}
	for _, t := range resp.Tried {
		if err := write(t.Provider, t.Model, t.Account, t.Usage); err != nil {
			return err
		}
	}
	if err != nil && resp.Status == "" && len(resp.Items) == 0 && resp.Usage == (codex.Usage{}) {
		return nil
	}
	return write(resp.Provider, resp.Model, resp.Account, resp.Usage)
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
			return e.Item.Kind, e.Work.Command + " (" + sandbox.Outcome(*e.Work.Exit, e.Work.Stopped) + ")"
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

// stalled records the worker stopping a command that made no progress, so the
// cause shows in the decisions and the progress output, not only in a log.
func (r *run) stalled(who, command, stopped string) error {
	if stopped != "stalled" {
		return nil
	}
	return r.decide("decision", "harness", who+" 명령이 진전 없음", "명령을 멈춤: "+command,
		fmt.Sprintf("%s %s 동안 출력과 입출력이 늘지 않음", sandbox.StopText(stopped), cmp.Or(r.opts.stall, sandbox.DefaultStall)))
}
