package goalloop

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func (r *run) restorePieces(facts []*piece) (active []*piece, err error) {
	reviews := make(map[string]*piece, len(facts))
	for _, p := range facts {
		reviews[p.ID] = p
	}
	var pending []store.SavedPiece
	for _, row := range r.saved.Pieces {
		p := &piece{ID: row.ID, Wheel: row.Wheel, Description: row.Description, Acceptance: row.Acceptance, Start: row.Start, Status: row.Status}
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
			if !row.Delivered {
				pending = append(pending, row)
			}
		}
	}
	slices.SortFunc(pending, func(a, b store.SavedPiece) int { return cmp.Compare(a.Order, b.Order) })
	for _, row := range pending {
		ok, err := waitRecorded(row)
		if err != nil {
			return nil, err
		}
		if ok {
			if err = r.opts.Store.Delivered(r.goal.ID, row.ID); err != nil {
				return nil, err
			}
		} else {
			r.publishLocked(row.ID, jsonText(r.findLocked(row.ID)))
		}
	}
	return active, nil
}

func (r *run) restoreActive(p *piece, row store.SavedPiece) error {
	var err error
	p.Status = "running"
	if err := r.opts.Store.RestartPiece(r.goal.ID, p.ID); err != nil {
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
		p.prior.End, p.prior.Changes = r.current, diff.Changes
	}
	return nil
}

// The transcript write and SQLite acknowledgement cannot be one transaction.
// The reserved offset names exactly the output of the in-flight wait.
func waitRecorded(row store.SavedPiece) (bool, error) {
	if row.DeliveryPath == "" {
		return false, nil
	}
	f, err := os.Open(row.DeliveryPath)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if _, err = f.Seek(row.DeliveryOffset, io.SeekStart); err != nil {
		return false, err
	}
	line, err := bufio.NewReader(f).ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	if !json.Valid(line) {
		return false, nil
	}
	var entry struct {
		Source string
		Item   codex.Item
	}
	if err = json.Unmarshal(line, &entry); err != nil {
		return false, err
	}
	var report struct {
		ID     string `json:"piece"`
		Report *pieceReport
	}
	return entry.Source == "tool_output" && entry.Item.Kind == "function_call_output" && json.Unmarshal([]byte(entry.Item.Output), &report) == nil && report.ID == row.ID && report.Report != nil, nil
}
