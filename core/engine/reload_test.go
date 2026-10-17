package engine

import (
	"errors"
	"strings"
	"testing"
)

func TestReloadFetchesUpstream(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil, nil)
	base := f.base
	next := f.commit(map[string]string{"external.txt": "upstream change\n"})
	f.resetHead(base)
	f.git.(*fakeGit).moveRemote("main", next)
	r := startOwnRun(t, f)
	awaitSignal(t, r.ticks)
	ownPulse(t, f, r)
	if got := len(f.calls("Fetch")); got != 0 || f.head() != base {
		t.Fatal("ordinary wake fetched upstream", got, f.head())
	}
	// Repeated requests coalesce, and a single wake observes the fetched head.
	f.e.Reload()
	f.e.Reload()
	ownPulse(t, f, r)
	ownAwait(t, f, func() bool { return f.head() == next })
	if got := len(f.calls("Fetch")); got != 1 {
		t.Fatal("reload fetch count", got)
	}
	ownPulse(t, f, r)
	if got := len(f.calls("Fetch")); got != 1 {
		t.Fatal("reload flag was not consumed", got)
	}
}

func TestReloadFetchFailureContinuesChecks(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil, nil)
	f.tick()
	before := len(f.calls("RemoteHead"))
	f.failNext("Fetch", errors.New("fetch unavailable"))
	f.e.Reload()
	f.tick()
	if len(f.calls("RemoteHead")) <= before {
		t.Fatal("fetch failure prevented normal main checks")
	}
	if log := f.log.String(); !strings.Contains(log, `"level":"WARN"`) || !strings.Contains(log, "fetch unavailable") {
		t.Fatal("missing fetch warning", log)
	}
	f.tick()
	if len(f.calls("Fetch")) != 1 {
		t.Fatal("failed reload was not consumed")
	}
}

func TestReloadLocalMain(t *testing.T) {
	t.Parallel()
	f := localFixture(t, nil)
	f.tick()
	next := f.commit(map[string]string{"external.txt": "local change\n"})
	f.e.Reload()
	f.tick()
	if head, err := f.git.RefHead(f.ctx, f.e.localRef()); err != nil || head != next {
		t.Fatal("local main not caught up", head, err)
	}
	if len(f.calls("Fetch")) != 0 {
		t.Fatal("local reload fetched upstream")
	}
}
