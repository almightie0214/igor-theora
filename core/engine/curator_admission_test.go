package engine

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestCuratorProviderAdmission(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"unavailable", "rejected", "incomplete"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newCurator(t)
			f.deps.Roles.Curator.Provider = "xai"
			if mode == "incomplete" {
				f.deps.Roles.Curator.Fallback = []codex.Target{{Provider: "claude", Model: "curator"}}
			}
			f.e = New(f.deps)
			stamp := f.clock.Now()
			setAuthFileTime(t, f.dir, "xai", stamp)
			seedCurator(f, 20)
			before := digestText("0", "Current")
			f.write(".theora/lessons/digest.md", before)
			f.provider.set("t1/curator", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if req.Provider != "xai" {
					t.Error("wrong curator provider")
				}
				if mode == "incomplete" && n < 2 {
					return codex.Response{Status: "incomplete"}, nil
				}
				if n == 0 {
					if mode == "unavailable" {
						return codex.Response{}, codex.ErrProviderUnavailable
					}
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "Unauthorized"}
				}
				return digestReply(digestText("20", "Authenticated")), nil
			})
			checkCurator(t, f)
			waitCurator(t, f)
			wantCalls := 1
			if mode == "incomplete" {
				wantCalls = 2
			}
			wantFailure := graph.ProviderRejected
			if mode == "unavailable" {
				wantFailure = graph.ProviderUnavailable
			}
			rows := curateRuns(t, f)
			if len(rows) != 1 || rows[0].Failure != wantFailure || rows[0].Status != "failed" || lessonFile(t, f, "digest.md") != before {
				t.Fatalf("failed curate: %+v", rows)
			}
			assertCuratorPaused(t, f, wantCalls)
			if mode == "unavailable" {
				f.clock.advance(f.deps.Limits.ProviderBackoffInitial - time.Second)
				assertCuratorPaused(t, f, wantCalls)
				f.clock.advance(time.Second)
			} else {
				f.clock.advance(24 * time.Hour)
				setAuthFileTime(t, f.dir, "codex", stamp.Add(time.Hour))
				assertCuratorPaused(t, f, wantCalls)
				provider := "xai"
				if mode == "incomplete" {
					// A changed configured alternative also wakes auth admission.
					provider = "claude"
				}
				setAuthFileTime(t, f.dir, provider, stamp.Add(time.Hour))
			}
			checkCurator(t, f)
			waitCurator(t, f)
			rows = curateRuns(t, f)
			if len(rows) != 2 || rows[1].Status != "succeeded" || f.provider.count("t1/curator") != wantCalls+1 {
				t.Fatalf("admission did not restart: %+v", rows)
			}
			if lessonFile(t, f, "digest.md") != digestText("20", "Authenticated") {
				t.Fatal("digest not replaced after admission")
			}
		})
	}
}

func assertCuratorPaused(t *testing.T, f *fixture, want int) {
	for range 5 {
		f.e.Wake()
		f.tick()
	}
	if f.e.canStart() || f.provider.count("t1/curator") != want || len(curateRuns(t, f)) != 1 {
		t.Fatalf("provider pause ignored; calls=%d rows=%+v", f.provider.count("t1/curator"), curateRuns(t, f))
	}
}
