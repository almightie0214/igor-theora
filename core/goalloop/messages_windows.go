package goalloop

import (
	"context"
	"os"
	"slices"
)

type pieceEvent struct {
	piece, text string
	report      bool
}

func (r *run) publishLocked(id, text string) {
	r.pending = append(r.pending, pieceEvent{id, text, r.findLocked(id).Report != nil})
	close(r.changed)
	r.changed = make(chan struct{})
}
func (r *run) wait(ctx context.Context, id string) toolResult {
	for {
		r.mu.Lock()
		i := slices.IndexFunc(r.pending, func(e pieceEvent) bool { return id == "" || e.piece == id })
		if i >= 0 {
			e := r.pending[i]
			if e.report {
				err := r.reserveDelivery(e.piece)
				if err != nil {
					r.mu.Unlock()
					return output("", err)
				}
				r.delivering = e.piece
			}
			text := e.text
			r.pending = slices.Delete(r.pending, i, i+1)
			r.mu.Unlock()
			return output(text, nil)
		}
		p := r.findLocked(id)
		waiting := (id == "" && r.activeLocked()) || (p != nil && p.Report == nil)
		changed := r.changed
		r.mu.Unlock()
		if !waiting {
			return reject("no pending event or active piece to wait for")
		}
		select {
		case <-ctx.Done():
			return output("", ctx.Err())
		case <-changed:
		}
	}
}

func (r *run) reserveDelivery(piece string) error {
	// Directory metadata on Windows can lag writes through an open handle.
	f, err := os.Open(r.coordinatorPath)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	return r.opts.Store.Delivering(r.goal.ID, piece, r.coordinatorPath, info.Size())
}
func (r *run) ask(ctx context.Context, p *piece, question string) toolResult {
	r.mu.Lock()
	ch := make(chan string, 1)
	p.Question, p.Status, p.reply = question, "asking", ch
	err := r.opts.Store.PieceStatus(r.goal.ID, p.ID, p.Status)
	if err == nil {
		err = r.saveLocked()
	}
	if err == nil {
		r.publishLocked(p.ID, jsonText(map[string]string{"piece": p.ID, "question": question}))
	}
	r.mu.Unlock()
	if err != nil {
		r.abort(err)
		return output("", err)
	}
	select {
	case text := <-ch:
		return output(text, nil)
	case <-ctx.Done():
		return output("", ctx.Err())
	}
}
func (r *run) answer(id, text string) toolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.findLocked(id)
	if p == nil || p.Status != "asking" {
		return reject("piece is not waiting for an answer")
	}
	if err := r.opts.Store.PieceStatus(r.goal.ID, id, "running"); err != nil {
		return output("", err)
	}
	ch := p.reply
	p.Status, p.Question, p.reply = "running", "", nil
	if err := r.saveLocked(); err != nil {
		return output("", err)
	}
	ch <- text
	return output("ok", nil)
}
