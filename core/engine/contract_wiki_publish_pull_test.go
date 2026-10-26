package engine

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

type wikiPublishHost struct {
	*pullHost
	f      *fixture
	merges []string
}

func (h *wikiPublishHost) CreatePull(ctx context.Context, base, branch, title, bodyFile string) (int, string, []gitops.CommandResult, error) {
	body, err := os.ReadFile(bodyFile)
	if err != nil || !strings.HasPrefix(branch, "theora/wiki/") || !strings.HasPrefix(title, "Wiki ") || len(body) == 0 {
		return 0, "", nil, fmt.Errorf("위키 PR 대상/제목/본문 오류: %s %s: %v", branch, title, err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.created++
	head, err := h.git.RemoteBranchHead(ctx, "fixture", branch)
	pr := gitops.Pull{Number: h.created, URL: fmt.Sprintf("https://github.com/test/repo/pull/%d", h.created), State: "OPEN", HeadRefOid: head, MergeStateStatus: "BLOCKED"}
	h.pulls[base+":"+branch] = append(h.pulls[base+":"+branch], pr)
	return pr.Number, pr.URL, nil, err
}

func (h *wikiPublishHost) PullsForBranch(ctx context.Context, base, branch string) ([]gitops.Pull, bool, []gitops.CommandResult, error) {
	prs, incomplete, records, err := h.pullHost.PullsForBranch(ctx, base, branch)
	return prs, incomplete || len(prs) >= 100, records, err
}

func (h *wikiPublishHost) MergePull(ctx context.Context, n int, head string) ([]gitops.CommandResult, error) {
	h.mu.Lock()
	branch := ""
	for key, prs := range h.pulls {
		for _, pr := range prs {
			if pr.Number == n && pr.State == "OPEN" {
				_, branch, _ = strings.Cut(key, ":")
			}
		}
	}
	h.mu.Unlock()
	actual, err := h.git.RemoteBranchHead(ctx, "fixture", branch)
	if err != nil || actual != head || branch == "" {
		return nil, fmt.Errorf("위키 병합 head 불일치: %s/%s: %v", head, actual, err)
	}
	h.merges = append(h.merges, head)
	landPull(h.f, h.pullHost, branch, h.f.publishedHead(), head, false)
	return nil, nil
}

func newWikiPublishPull(t *testing.T) (*fixture, store.Run, *wikiPublishHost) {
	f, run := newWikiPublish(t)
	h := &wikiPublishHost{pullHost: &pullHost{git: f.git, repo: "github.com/test/repo", pulls: map[string][]gitops.Pull{}}, f: f}
	f.deps.Pulls = h
	f.e = New(f.deps)
	return f, run, h
}

func wikiPublishBranch(run store.Run) string { return fmt.Sprintf("theora/wiki/%d", run.ID) }

func wikiPublishPull(t *testing.T, f *fixture, h *wikiPublishHost, run store.Run) gitops.Pull {
	prs, _, _, err := h.PullsForBranch(f.ctx, "main", wikiPublishBranch(run))
	if err != nil || len(prs) != 1 {
		t.Fatalf("run별 위키 PR 없음: %v %v", prs, err)
	}
	return prs[0]
}

func wikiPublishState(h *wikiPublishHost, run store.Run, state string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pulls["main:"+wikiPublishBranch(run)][0].MergeStateStatus = state
}

func wikiPublishWaiting(t *testing.T) {
	t.Parallel()
	f, run, h := newWikiPublishPull(t)
	count, runs := f.provider.requestCount(), wikiRuns(t, f)
	f.tick()
	first := wikiPublishPull(t, f, h, run).HeadRefOid
	picks := len(f.calls("CherryPickWiki"))
	for i := 0; i < 3; i++ {
		f.tick()
		f.clock.advance(time.Minute)
		f.tick()
		f.e = New(f.deps)
		f.tick()
		wikiPublishUnchanged(t, f, count, runs)
		wikiPublishHeld(t, f, run.ID, true)
	}
	if h.created != 1 || len(h.merges) != 0 || len(h.autos) != 0 || len(f.calls("CherryPickWiki")) != picks || wikiPublishPull(t, f, h, run).HeadRefOid != first || f.publishedHead() != f.base {
		t.Fatal("열린 PR 대기 중 재생성/병합/모델 호출")
	}
	wikiPublishState(h, run, "CLEAN")
	f.clock.advance(time.Minute)
	f.tick()
	if len(h.merges) != 1 || h.merges[0] != first {
		t.Fatal("CLEAN PR head를 병합하지 않음", h.merges)
	}
	f.e = New(f.deps)
	f.tick()
	wikiPublishMain(t, f)
	wikiPublishUnchanged(t, f, count, runs)
}

func wikiPublishStates(t *testing.T) {
	for _, state := range []string{"BEHIND", "DIRTY", "HAS_HOOKS"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			f, run, h := newWikiPublishPull(t)
			f.tick()
			first := wikiPublishPull(t, f, h, run).HeadRefOid
			moved := f.commit(map[string]string{"outside.txt": "main advanced\n"})
			f.moveMain(moved)
			wikiPublishState(h, run, state)
			f.clock.advance(time.Minute)
			f.tick()
			next := wikiPublishPull(t, f, h, run).HeadRefOid
			refresh := state == "BEHIND" || state == "DIRTY"
			if (next != first) != refresh || len(h.merges) != 0 || h.created != 1 {
				t.Fatal("PR 상태별 갱신/병합 규칙 위반", state, first, next, h.merges)
			}
			if refresh {
				oldIncluded, err := f.git.IsAncestor(f.ctx, first, next)
				mainIncluded, mainErr := f.git.IsAncestor(f.ctx, moved, next)
				if err != nil || mainErr != nil || !oldIncluded || !mainIncluded || f.fileAt(next, "outside.txt") != "main advanced\n" {
					t.Fatal("새 main과 앞 PR head의 후손으로 갱신하지 않음", err, mainErr)
				}
			}
		})
	}
}

func wikiPublishHistory(t *testing.T) {
	t.Parallel()
	f, run, h := newWikiPublishPull(t)
	for i := 0; i < 125; i++ {
		pr := gitops.Pull{Number: 1000 + i, State: "CLOSED", HeadRefOid: f.base}
		branch := fmt.Sprintf("theora/wiki/%d", run.ID+1000+int64(i))
		h.pulls["main:"+branch] = []gitops.Pull{pr}
		h.pulls["main:theora/wiki"] = append(h.pulls["main:theora/wiki"], pr)
	}
	f.tick()
	pr := wikiPublishPull(t, f, h, run)
	if pr.State != "OPEN" || h.created != 1 {
		t.Fatal("다른 run의 100개 넘는 종료 PR이 새 게시를 막음", pr, h.created)
	}
	wikiPublishState(h, run, "CLEAN")
	f.clock.advance(time.Minute)
	f.tick()
	f.clock.advance(time.Minute)
	f.tick()
	wikiPublishMain(t, f)
}
