package session

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Refused names the attachments a provider would not take. The session took them
// out of its record, so no later request carries them.
type Refused struct {
	PDFs   []string // File names, in the order they came.
	Images int
	Cause  error // The provider's rejection of the request that carried them.
}

// Line is the notice a person reads.
func (r Refused) Line() string {
	var what []string
	if len(r.PDFs) > 0 {
		what = append(what, fmt.Sprintf("PDF %s", strings.Join(r.PDFs, ", ")))
	}
	if r.Images > 0 {
		what = append(what, lang.Say("그림 %d장", r.Images))
	}
	return lang.Say("모델 제공자가 받지 않아 기록에서 뺌: %w · %s", strings.Join(what, " · "), r.Cause)
}

// refusal is the transcript form: every item before its row lost these kinds.
type refusal struct {
	PDF    bool `json:"pdf,omitzero"`
	Images bool `json:"images,omitzero"`
}

func isPDF(f codex.File) bool { return f.Mime == codex.MimePDF }

func holdsPDF(items []codex.Item) bool {
	return slices.ContainsFunc(items, func(i codex.Item) bool { return slices.ContainsFunc(i.Files, isPDF) })
}

// strip returns the item without the refused kinds. A line in their place tells
// the model what was attached and that it never arrived.
func (k refusal) strip(item codex.Item, out *Refused) codex.Item {
	if k.PDF && slices.ContainsFunc(item.Files, isPDF) {
		item.Files = slices.Clone(item.Files)
		for i, f := range item.Files {
			if isPDF(f) {
				out.PDFs = append(out.PDFs, f.Name)
				item.Files[i] = codex.File{Name: f.Name, Mime: codex.MimeText, Data: []byte(lang.Say("모델 제공자가 이 PDF를 받지 않아 내용이 전달되지 않았습니다."))}
			}
		}
	}
	if k.Images && len(item.Images) > 0 {
		out.Images += len(item.Images)
		item.Text = strings.TrimPrefix(lang.Say("%s\n[그림 %d장은 모델 제공자가 받지 않아 전달되지 않았습니다.]", item.Text, len(item.Images)), "\n")
		item.Images = nil
	}
	return item
}

func (k refusal) stripAll(items []codex.Item, out *Refused) []codex.Item {
	stripped := make([]codex.Item, len(items))
	for i, item := range items {
		stripped[i] = k.strip(item, out)
	}
	return stripped
}

// Keep only the messages changed by an attachment refusal. Their original
// wording is in the accepted request, also when compaction brings one back. The
// request ends with the first asked items of the tail. An agent's calls while it
// answered come after those.
func (s *conversation) keepStripped(k refusal, sent []codex.Item, asked int) {
	if s.log.stripped == nil {
		s.log.stripped = make(map[int]codex.Item)
	}
	for i, id := range s.ids[:asked] {
		item := s.tail[i]
		if k.Images && len(item.Images) > 0 || k.PDF && slices.ContainsFunc(item.Files, isPDF) {
			s.tail[i] = sent[len(sent)-asked+i]
			s.log.stripped[id] = s.tail[i]
		}
	}
	// The active instructions are the last items of memory, in ledger order.
	at := len(sent) - asked
	for _, d := range slices.Backward(s.compacted.Instructions) {
		if d.Status == "유효" && at > 0 {
			at--
			if item := sent[at]; len(item.Files) > 0 || k.Images {
				s.log.stripped[d.ID] = item
			}
		}
	}
}

// attachmentRefused reports a provider turning the request itself down. An
// overloaded or failing provider, a bad login and a full window are other answers.
// A full window can still come of a PDF, which omissions tells.
func attachmentRefused(err error) bool {
	var rejected *codex.ErrRequestRejected
	if !errors.As(err, &rejected) {
		return false
	}
	switch rejected.Status {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
		return true
	}
	return false
}

// omission is what a request goes without: the kinds, in the items from one of the tail on. From the first on, the
// memory ahead of the tail goes without them too.
type omission struct {
	refusal
	from int
}

// omissions are what a request its provider would not take is tried without, in turn. The PDFs that came since the last
// answer go first where older ones were taken. A request too long for the model is so by what came since, and a picture
// takes little of it.
func (s *conversation) omissions(cause error) []omission {
	pdf, newest := refusal{PDF: true}, min(s.recent, len(s.tail))
	long := errors.Is(cause, codex.ErrContextOverflow)
	var list []omission
	if holdsPDF(s.tail[newest:]) && (long || holdsPDF(s.tail[:newest]) || holdsPDF(s.memory)) {
		list = append(list, omission{pdf, newest})
	}
	if long {
		return list
	}
	return append(list, omission{refusal: pdf}, omission{refusal: refusal{Images: true}}, omission{refusal: refusal{PDF: true, Images: true}})
}

// retryWithout resends a rejected request without what omissions says. What is left
// out leaves the record only when the provider takes the request without it.
// Otherwise the record stays whole and the first rejection stands.
func (s *conversation) retryWithout(ctx context.Context, first codex.Response, firstIDs []int, cause error) (codex.Response, []int, error) {
	tail, memory := s.tail, s.memory
	for _, kinds := range s.omissions(cause) {
		out := Refused{Cause: cause}
		s.tail, s.memory = slices.Concat(tail[:kinds.from], kinds.stripAll(tail[kinds.from:], &out)), memory
		if kinds.from == 0 {
			s.memory = kinds.stripAll(memory, &out)
		}
		if (kinds.PDF && len(out.PDFs) == 0) || (kinds.Images && out.Images == 0) {
			continue
		}
		req, asked := s.modelRequest(), len(tail)
		resp, err := s.call(ctx, req, s.runCLI)
		// What an agent did while it answered stays, however it ended.
		tail = slices.Concat(tail, s.tail[asked:])
		if err == nil {
			// The row precedes the reply, so a restart reads the record as the provider took it.
			s.log.writeEntry(entry[any]{Source: "refused", Refusal: &kinds.refusal})
			s.tail = tail
			s.keepStripped(kinds.refusal, req.Items, asked)
			s.record(Event{Refused: &out})
		}
		s.observe(resp, err, false)
		ids := s.recordModel(resp, err)
		if err == nil {
			return resp, ids, nil
		}
		if !attachmentRefused(err) || ctx.Err() != nil {
			s.tail, s.memory = tail, memory
			return resp, ids, err
		}
	}
	s.tail, s.memory = tail, memory
	return first, firstIDs, cause
}
