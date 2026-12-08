package taskloop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func (r *run) restorePieces(facts []*piece) (active []*piece, err error) {
	reviews := make(map[string]*piece, len(facts))
	for _, p := range facts {
		reviews[p.ID] = p
	}
	received := map[string]bool{}
	for _, c := range r.saved.Orchestrators {
		if err := readWaitReports(c, received); err != nil {
			return nil, fmt.Errorf("read orchestrator transcript %s: %w", c.Path, err)
		}
	}
	for _, row := range r.saved.Pieces {
		p := &piece{ID: row.ID, Round: row.Round, Description: row.Description, Acceptance: row.Acceptance, Start: row.Start, Status: row.Status}
		if old := reviews[p.ID]; old != nil {
			p.Reviews = old.Reviews
		}
		r.pieces = append(r.pieces, p)
		switch p.Status {
		case "running", "asking", "canceled":
			if err := r.restoreActive(p, row); err != nil {
				return nil, err
			}
			active = append(active, p)
		default:
			if err = json.Unmarshal(row.Report, &p.Report); err != nil {
				return nil, err
			}
			if !received[p.ID] {
				r.publishLocked(p.ID, jsonText(p))
			}
		}
	}
	return active, nil
}

func (r *run) restoreActive(p *piece, row store.SavedPiece) error {
	var err error
	p.Status = "running"
	if err := r.opts.Store.RestartPiece(r.task.ID, p.ID); err != nil {
		return err
	}
	p.checkpoint, err = r.checkpoint(p.ID, "implementer")
	if err != nil {
		return err
	}
	p.prior.Tokens = row.Tokens
	if row.Commands != nil {
		if err = json.Unmarshal(row.Commands, &p.prior.Commands); err != nil {
			return err
		}
	}
	if p.checkpoint.Reason == "context_full" {
		diff, err := r.store.Diff(r.ctx, p.Start, r.current, 0)
		if err != nil {
			return err
		}
		p.prior.End, p.prior.Changes = r.current, summarize(diff.Changes)
	}
	return nil
}

func readWaitReports(c store.Checkpoint, received map[string]bool) error {
	f, err := os.Open(c.Path)
	if errors.Is(err, os.ErrNotExist) && !c.Requested {
		return nil // The session row can precede the transcript file.
	}
	if err != nil {
		return err
	}
	defer f.Close()
	decoder := json.NewDecoder(f)
	waits := map[string]bool{}
	for {
		var row struct {
			Source string
			Item   json.RawMessage
		}
		err := decoder.Decode(&row)
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil // An interrupted final record is absent from replay.
		}
		if err != nil {
			return err
		}
		switch row.Source {
		case "model_response":
			clear(waits)
		case "model", "tool_output":
			var item codex.Item
			if err := json.Unmarshal(row.Item, &item); err != nil {
				return err
			}
			collectWaitReport(row.Source, item, waits, received)
		}
	}
}

func collectWaitReport(source string, item codex.Item, waits, received map[string]bool) {
	if source == "model" && item.Kind == "function_call" {
		waits[item.CallID] = item.Name == "wait"
	}
	if source == "tool_output" && item.Kind == "function_call_output" && waits[item.CallID] {
		var p piece
		if json.Unmarshal([]byte(item.Output), &p) == nil && p.Report != nil && p.Status != "canceled" {
			received[p.ID] = true
		}
	}
}
