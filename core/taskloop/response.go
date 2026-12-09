package taskloop

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/session"
)

func (r *run) recordResponse(piece, role, path string, e session.Event) error {
	resp := e.Response
	data := struct {
		Status string        `json:"status"`
		Tried  []codex.Tried `json:"tried,omitempty"`
		*codex.FailureDetail
	}{Status: cmp.Or(resp.Status, "completed"), Tried: resp.Tried}
	summary := fmt.Sprintf("%s/%s %s, %d items", resp.Provider, resp.Model, data.Status, len(resp.Items))
	switch {
	case errors.Is(e.Err, context.Canceled):
		data.Status, summary = "canceled", "모델 요청 취소"
	case e.Err != nil:
		data.Status = "failed"
		data.FailureDetail = &codex.DescribeFailure(e.Err).FailureDetail
		summary = data.Meaning
	case len(resp.Tried) != 0:
		t := resp.Tried[len(resp.Tried)-1]
		summary = fmt.Sprintf("%s/%s → %s/%s · %s", t.Account, t.Model, resp.Account, resp.Model, t.Meaning)
	}
	kind := "model_response"
	if e.Memo {
		kind = "memo_" + kind
	}
	return r.opts.Store.Event(r.task.ID, r.round, piece, role, kind, summary, path, data)
}
