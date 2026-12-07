package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

type memo struct {
	Plan       string   `json:"plan"`
	Discarded  []string `json:"discarded"`
	Hypothesis string   `json:"hypothesis"`
	Next       string   `json:"next"`
	Keep       []int    `json:"keep"`
}

type memoJob struct {
	cut, maxID int
	ready      chan struct{}
	request    codex.Request
	attempts   []memoAttempt
	archived   *segment
	err        error
}

type memoAttempt struct {
	resp    codex.Response
	err     error
	refresh *Event
}

func (s *conversation) startMemo(ctx context.Context, cut int) *memoJob {
	req := s.request()
	job := &memoJob{cut: cut, maxID: len(s.log.ends) - 1, ready: make(chan struct{})}
	prompt := fmt.Sprintf("작업 메모를 JSON 객체 하나로 답하세요. plan은 현재 계획·할 일 목록의 상태, discarded는 버린 접근과 이유의 문자열 배열, hypothesis는 가설(미확인 내용에 '추정' 표시), next는 다음 할 일, keep은 원문을 남길 transcript 번호의 정수 배열입니다. 해당 사항이 없으면 빈 문자열 또는 빈 배열을 사용하세요. 도구는 실행하지 마세요. 꼬리 앞 %d개 항목만 다룹니다. 해당 항목 번호는 입력 순서대로 %v입니다.", cut, s.ids[:cut])
	item := message(prompt)
	s.log.add("memo_request", item, nil)
	req.Items = append(slices.Clip(req.Items), item)
	job.request = req
	s.record(Event{Request: &req, Memo: true})
	go func() {
		defer close(job.ready)
		for {
			resp, err := s.call(ctx, req)
			attempt := memoAttempt{resp: resp, err: err}
			if errors.Is(err, codex.ErrContextOverflow) && ctx.Err() == nil {
				attempt.refresh = new(s.windowEvent(ctx, resp, true))
			}
			job.attempts = append(job.attempts, attempt)
			if attempt.refresh == nil || !attempt.refresh.Window.changed(attempt.refresh.Err) {
				return
			}
		}
	}()
	return job
}

func (s *conversation) archiveReadyMemo() {
	if job := s.pending; job != nil {
		select {
		case <-job.ready:
			s.archiveJob(job)
		default:
		}
	}
}

func (s *conversation) collectPending() segment {
	job := s.pending
	if job == nil {
		return segment{}
	}
	<-job.ready
	s.pending = nil
	return s.archiveJob(job)
}

func (s *conversation) archiveJob(job *memoJob) segment {
	if job.archived != nil {
		return *job.archived
	}
	var seg segment
	for i, attempt := range job.attempts {
		if i > 0 {
			s.record(Event{Request: new(job.request), Memo: true})
		}
		s.observe(attempt.resp, attempt.err, true)
		seg, job.err = s.archiveMemo(job.maxID, attempt.resp, attempt.err)
		if event := attempt.refresh; event != nil {
			s.record(*event)
			w := event.Window
			if w.changed(event.Err) && s.pin.Provider == w.Provider && s.pin.Model == w.Model && s.window == w.Old {
				s.setWindow(w.New)
			}
		}
	}
	job.archived = &seg
	job.attempts = nil
	job.request = codex.Request{}
	return seg
}

func (s *conversation) archiveMemo(maxID int, resp codex.Response, err error) (segment, error) {
	seg := segment{MaxID: maxID}
	var text strings.Builder
	for _, item := range resp.Items {
		id := s.log.add("memo_response", item, nil)
		if item.Kind == "message" && item.Role == "assistant" {
			seg.MemoIDs = append(seg.MemoIDs, id)
			text.WriteString(item.Text)
		}
	}
	var note *memo
	if err == nil && (resp.Status != "completed" || json.Unmarshal([]byte(text.String()), &note) != nil || note == nil) {
		err = errors.New("no complete JSON memo")
	}
	if err != nil {
		seg.MemoIDs = nil
	}
	return seg, err
}

func (s *conversation) originalMemo(seg segment) (*memo, error) {
	if len(seg.MemoIDs) == 0 {
		return nil, nil
	}
	var text strings.Builder
	for _, id := range seg.MemoIDs {
		e, err := s.log.get(id)
		if err != nil {
			return nil, err
		}
		var item codex.Item
		if err := json.Unmarshal(e.Item, &item); err != nil {
			return nil, err
		}
		text.WriteString(item.Text)
	}
	var note memo
	if err := json.Unmarshal([]byte(text.String()), &note); err != nil {
		return nil, err
	}
	return &note, nil
}
