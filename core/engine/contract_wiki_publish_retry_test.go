package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type wikiJudgmentGit struct {
	Git
	method string
	err    error
	cancel context.CancelFunc
	calls  int
}

func (g *wikiJudgmentGit) fail(method string) error {
	if method != g.method {
		return nil
	}
	g.calls++
	if g.cancel != nil {
		g.cancel()
	}
	return g.err
}

func (g *wikiJudgmentGit) RemoteHead(ctx context.Context, remote, branch string) (string, error) {
	if err := g.fail("RemoteHead"); err != nil {
		return "", err
	}
	return g.Git.RemoteHead(ctx, remote, branch)
}

func (g *wikiJudgmentGit) WikiHistory(ctx context.Context, head string) (map[string]bool, string, error) {
	if err := g.fail("WikiHistory"); err != nil {
		return nil, "", err
	}
	return g.Git.WikiHistory(ctx, head)
}

func (g *wikiJudgmentGit) ReleaseWiki(ctx context.Context, run int64) error {
	if err := g.fail("ReleaseWiki"); err != nil {
		return err
	}
	return g.Git.ReleaseWiki(ctx, run)
}

func wikiPublishJudgmentFailure(t *testing.T) {
	for _, method := range []string{"RemoteHead", "WikiHistory", "Events", "ReleaseWiki"} {
		t.Run(method, parallelFixtureBubble(func(t *testing.T) {
			f, run := newWikiPublish(t)
			if method == "Events" {
				designOK(t, f.db.AppendEvent(f.ctx, run.ID, "note", `{"wiki_commit":123}`, f.clock.Now()))
			}
			if method == "ReleaseWiki" {
				designOK(t, f.db.AppendEvent(f.ctx, run.ID, "note", `{"wiki_dropped":true}`, f.clock.Now()))
			}
			g := &wikiJudgmentGit{Git: f.git, method: method, err: errors.New("wiki read failed")}
			f.e.deps.Git = g
			// checkRebuild follows syncDocuments; reaching its initialization proves Tick continued.
			f.e.buildChecked = false
			f.tick()
			if !f.e.buildChecked || f.e.wiki != nil || f.e.wikiIdle.head != "" {
				t.Fatal("위키 판정 실패가 뒤 작업을 막거나 성공으로 기억됨")
			}
			warnings := strings.Count(f.log.String(), `"msg":"wiki publication failed"`)
			if warnings != 1 {
				t.Fatal("게시 판정 오류 경고 누락", f.log.String())
			}
			calls, history := g.calls, len(f.calls("WikiHistory"))
			f.clock.advance(time.Minute - time.Nanosecond)
			f.tick()
			if g.calls != calls || len(f.calls("WikiHistory")) != history || strings.Count(f.log.String(), `"msg":"wiki publication failed"`) != warnings {
				t.Fatal("retry 전에 판정 읽기 또는 경고 반복")
			}
			g.err = nil
			executionSQL(t, f, `DELETE FROM events WHERE payload='{"wiki_commit":123}' OR payload='{"wiki_dropped":true}'`)
			f.clock.advance(time.Nanosecond)
			f.tick()
			wikiFinish(t, f)
			wikiPublishMain(t, f)
			if strings.Count(f.log.String(), `"msg":"wiki publication failed"`) != warnings {
				t.Fatal("성공한 retry가 실패로 기록됨")
			}
		}))
	}
}

func wikiPublishJudgmentCancel(t *testing.T) {
	for _, method := range []string{"RemoteHead", "WikiHistory", "ReleaseWiki"} {
		t.Run(method, parallelFixtureBubble(func(t *testing.T) {
			f, run := newWikiPublish(t)
			if method == "ReleaseWiki" {
				designOK(t, f.db.AppendEvent(f.ctx, run.ID, "note", `{"wiki_dropped":true}`, f.clock.Now()))
			}
			ctx, cancel := context.WithCancel(f.ctx)
			defer cancel()
			g := &wikiJudgmentGit{Git: f.git, method: method, err: errors.New("read cancelled"), cancel: cancel}
			f.e.deps.Git = g
			if err := f.e.startWiki(ctx); !errors.Is(err, context.Canceled) {
				t.Fatal("게시 판정 취소 소실", err)
			}
			if g.calls != 1 || !f.e.retryReady("wiki") || f.e.wiki != nil || strings.Contains(f.log.String(), `"msg":"wiki publication failed"`) {
				t.Fatal("취소된 판정이 실패로 재시도되거나 새 job을 시작함")
			}
		}))
	}
}
