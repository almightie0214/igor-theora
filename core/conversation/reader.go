package conversation

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
)

var readerContract = lang.Load("reader.md")

func webAddress(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	_, _, err = site(u)
	return u, err
}

func (l *live) webTool(name, param, description string) session.HarnessTool {
	str := map[string]string{"type": "string"}
	h := harness(name, description, map[string]any{param: str, "question": str}, []string{param, "question"}, func(ctx context.Context, args json.RawMessage) (string, error) {
		var a struct{ URL, Query, Question string }
		if err := json.Unmarshal(args, &a); err != nil {
			return "", err
		}
		if strings.TrimSpace(a.Question) == "" {
			return "", lang.Errorf("질문이 필요함")
		}
		var r reading
		var tool session.HarnessTool
		if name == "web_search" {
			if strings.TrimSpace(a.Query) == "" {
				return "", lang.Errorf("검색어가 필요함")
			}
			tool.ToolSpec.Builtin = "web_search"
		} else {
			u, err := url.Parse(a.URL)
			if err != nil {
				return "", err
			}
			host, domain, err := site(u)
			if err != nil {
				return "", err
			}
			p := webPage{live: l, host: host, site: domain, read: &r}
			defer func() { l.leftover(p.drop()) }()
			number := map[string]string{"type": "integer"}
			tool = showing("fetch", lang.Say("같은 사이트의 글이나 PDF를 읽는다. offset은 글자 단위다. PDF는 앞 20쪽과 전체 쪽수를 주며, 다른 쪽은 start_page와 end_page로 고른다. 한 번에 20쪽까지다."),
				map[string]any{"url": str, "offset": number, "start_page": number, "end_page": number}, []string{"url"}, p.fetch)
		}
		text, err := l.readExternal(ctx, &r, string(args), tool)
		if err != nil {
			return "", lang.Errorf("외부 자료를 읽지 못함: %w", err)
		}
		return text, nil
	})
	h.Verbatim, h.Leaves = true, true
	return h
}

func (l *live) externalMCP(ctx context.Context, question, output string) (string, error) {
	var r reading
	raw, err := json.Marshal(map[string]string{"question": question, "output": output})
	if err != nil {
		return "", err
	}
	return l.readExternal(ctx, &r, string(raw))
}

func (l *live) readExternal(ctx context.Context, r *reading, brief string, tools ...session.HarnessTool) (string, error) {
	if l.reader == nil {
		return "", lang.Errorf("웹 읽기 모델이 비어 있음 · 설정 → 모델에서 정해야 함")
	}
	result, err := r.resultTool()
	if err != nil {
		return "", err
	}
	reader := l.reader
	if l.reads() != nil {
		reader = held{reader}
	}
	search := len(tools) > 0 && tools[0].Builtin == "web_search"
	step := l.step
	s := session.Session{Provider: reader, Brief: brief, Contract: readerContract.Text(), Tools: session.Tools{Harness: append(tools, result)}, Record: func(e session.Event) {
		if e.Response != nil {
			step.Model = cmp.Or(e.Response.Model, step.Model)
		}
		if search && e.Response != nil && e.Err == nil {
			for _, item := range e.Response.Items {
				r.searchSources(item)
			}
		}
	}}
	err = l.runIsolated(ctx, "reader", filepath.Join(l.c.Dir, "readers"), s)
	step.Pages = r.pages()
	if err != nil {
		return "", err
	}
	return r.output, nil
}

// runIsolated runs a reader that a turn waits for.
func (l *live) runIsolated(ctx context.Context, usageRole, dir string, s session.Session) error {
	if err := l.exec.claimFolders(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	record := s.Record
	s.Record = func(e session.Event) {
		if e.Refused != nil {
			l.record(e) // The person reads what this model's provider would not take.
		}
		if e.Delta != nil && (e.Delta.Retry != nil || e.Delta.Restart) {
			l.retrying(e.Delta.Retry)
		}
		if e.Response == nil {
			return
		}
		l.leftover(e.CLICleanupError())
		l.serve(usageRole)
		if err := l.spend(usageRole, *e.Response); err != nil {
			cancel(err)
		}
		if record != nil {
			record(e)
		}
	}
	reason, err := isolated(ctx, l.Worker, dir, s)
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	if err != nil {
		return readerFailure(err)
	}
	return reported(reason)
}

// isolated keeps a reader's transcript only while it runs: it holds external text.
func isolated(ctx context.Context, worker, dir string, s session.Session) (reason session.Reason, err error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "transcript.jsonl")
	defer func() { err = errors.Join(err, session.RemoveTranscript(path)) }()
	s.Role, s.Transcript = "reader", path
	s.WorkDir, s.Worker = dir, worker
	res, err := session.Run(ctx, s)
	return res.Reason, err
}

func reported(reason session.Reason) error {
	if reason != session.Reported {
		return lang.Errorf("보고 없이 종료 (%s)", reason)
	}
	return nil
}

// A provider rejection can quote the entire request, including external material.
func readerFailure(err error) error {
	if unsupported, ok := errors.AsType[*codex.ErrWebSearchUnsupported](err); ok {
		return unsupported
	}
	if errors.Is(err, codex.ErrNotLoggedIn) {
		return lang.Errorf("사용 가능한 provider 계정이 없음")
	}
	if errors.Is(err, provider.ErrAllBlocked) {
		return lang.Errorf("모든 provider 계정이 막힘")
	}
	if rejected, ok := errors.AsType[*codex.ErrRequestRejected](err); ok && rejected.Status > 0 {
		return lang.Errorf("provider가 요청을 거부함 (HTTP %d)", rejected.Status)
	}
	return lang.Errorf("모델 호출 실패")
}
