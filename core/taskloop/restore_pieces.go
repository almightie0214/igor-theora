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

func (r *run) restorePieces() (active []*piece, err error) {
	received := map[string]int{}
	for _, c := range r.saved.Orchestrators {
		if err := readWaitReports(c, received); err != nil {
			return nil, fmt.Errorf("read orchestrator transcript %s: %w", c.Path, err)
		}
	}
	for _, row := range r.saved.Pieces {
		p := &piece{ID: row.ID, Rounds: row.Rounds, Description: row.Description, Start: row.Start, Status: row.Status}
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
			if generation, ok := received[p.ID]; !ok || generation < p.Report.generation() {
				r.publishLocked(p.ID, p.completion())
			}
		}
	}
	return active, nil
}

func (r *run) restoreActive(p *piece, row store.SavedPiece) error {
	if row.Report != nil {
		if err := json.Unmarshal(row.Report, &p.prior); err != nil {
			return err
		}
	}
	p.Status = "running"
	checkpoint, err := r.checkpoint(p.ID, "implementer")
	if err != nil {
		return err
	}
	p.prior.Tokens = row.Tokens
	if row.Commands != nil {
		if err = json.Unmarshal(row.Commands, &p.prior.Commands); err != nil {
			return err
		}
	}
	if checkpoint.Reason == "context_full" {
		diff, err := r.store.Diff(r.ctx, p.Start, r.current, 0)
		if err != nil {
			return err
		}
		p.prior.End, p.prior.Changes = r.current, summarize(diff.Changes)
	}
	return nil
}

func readWaitReports(c store.Checkpoint, received map[string]int) error {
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
		case "model", "agent_call", "tool_output":
			var item codex.Item
			if err := json.Unmarshal(row.Item, &item); err != nil {
				return err
			}
			collectWaitReport(row.Source, item, waits, received)
		}
	}
}

func collectWaitReport(source string, item codex.Item, waits map[string]bool, received map[string]int) {
	if item.Kind == "function_call" && (source == "model" || source == "agent_call") {
		// Tools with wait=true can deliver the same piece event as wait, and stop that of its piece.
		waits[item.CallID] = item.Name == "wait" || item.Name == "answer" || item.Name == "spawn" || item.Name == "fix" || item.Name == "stop"
	}
	if source == "tool_output" && item.Kind == "function_call_output" && waits[item.CallID] {
		var p pieceCompletion
		if json.Unmarshal([]byte(item.Output), &p) == nil && p.Status != "" && p.Status != "canceled" {
			received[p.ID] = p.Report.Review
		}
	}
}
