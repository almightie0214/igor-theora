package conversation

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/session"
)

//go:embed reader.md
var readerContract string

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
			return "", errors.New("질문이 필요함")
		}
		r := reading{sources: map[string]bool{}}
		var tool session.HarnessTool
		if name == "web_search" {
			if strings.TrimSpace(a.Query) == "" {
				return "", errors.New("검색어가 필요함")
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
			p := webPage{live: l, host: host, site: domain, sources: r.sources}
			tool = harness("fetch", "같은 사이트의 글을 읽는다. offset은 글자 단위다.", map[string]any{"url": str, "offset": map[string]string{"type": "integer"}}, []string{"url"}, p.fetch)
		}
		text, err := l.readExternal(ctx, &r, string(args), tool)
		if err != nil {
			return "", fmt.Errorf("외부 자료를 읽지 못함: %w", err)
		}
		return text, nil
	})
	h.Verbatim = true
	return h
}

func (l *live) externalMCP(ctx context.Context, question, output string) (string, error) {
	r := reading{sources: map[string]bool{}}
	raw, err := json.Marshal(map[string]string{"question": question, "output": output})
	if err != nil {
		return "", err
	}
	return l.readExternal(ctx, &r, string(raw))
}

func (l *live) readExternal(ctx context.Context, r *reading, brief string, tools ...session.HarnessTool) (string, error) {
	if l.reader == nil {
		return "", errors.New("provider: roles.reader 설정 없음")
	}
	result, err := r.resultTool()
	if err != nil {
		return "", err
	}
	path, err := readerPath(l.c.Dir)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var providerErr error
	search := len(tools) > 0 && tools[0].Builtin == "web_search"
	s := session.Session{Role: "reader", Provider: l.reader, Brief: brief, Contract: readerContract, Transcript: path, Tools: session.Tools{Harness: append(tools, result)}, Record: func(e session.Event) {
		if e.Response == nil {
			return
		}
		providerErr = e.Err
		if err := l.Store.ConversationUsage(l.c.ID, "reader", *e.Response); err != nil {
			cancel(err)
		}
		if search && e.Err == nil {
			for _, item := range e.Response.Items {
				r.searchSources(item)
			}
		}
	}}
	res, err := session.Run(ctx, s)
	if cause := context.Cause(ctx); cause != nil {
		return "", cause
	}
	if err != nil {
		if providerErr != nil {
			return "", readerFailure(providerErr)
		}
		return "", err
	}
	if res.Reason != session.Reported || r.output == "" {
		return "", fmt.Errorf("%s", res.Reason)
	}
	return r.output, nil
}

// A provider rejection can quote the entire request, including external material.
func readerFailure(err error) error {
	if unsupported, ok := errors.AsType[*codex.ErrWebSearchUnsupported](err); ok {
		return unsupported
	}
	if errors.Is(err, provider.ErrAllBlocked) {
		return errors.New("모든 provider 계정이 막힘")
	}
	if errors.Is(err, codex.ErrNotLoggedIn) {
		return errors.New("사용 가능한 provider 계정이 없음")
	}
	if rejected, ok := errors.AsType[*codex.ErrRequestRejected](err); ok && rejected.Status > 0 {
		return fmt.Errorf("provider가 요청을 거부함 (HTTP %d)", rejected.Status)
	}
	return errors.New("읽는 모델 호출 실패")
}

func readerPath(dir string) (string, error) {
	dir = filepath.Join(dir, "readers")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	number := 0
	for _, entry := range entries {
		stem, ok := strings.CutSuffix(entry.Name(), ".jsonl")
		if ok {
			n, _ := strconv.Atoi(stem)
			number = max(number, n)
		}
	}
	return filepath.Join(dir, strconv.Itoa(number+1)+".jsonl"), nil
}
