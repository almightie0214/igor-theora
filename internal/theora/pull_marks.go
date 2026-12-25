package theora

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/github"
)

// pullList is the latest pull requests of a repository. Who reads it holds the lock.
type pullList struct {
	mu     sync.Mutex
	server string // tells the server that was asked from any other
	tried  time.Time
	list   github.List // empty when it could not be read
}

// listLasts is for how long the list of conversations shows what was read of a pull request.
const listLasts = 5 * time.Minute

// pullMarks gives the pull requests of the conversations that have a branch of their own, by conversation. Those in the folder
// of a project share its branch, where the mark would not tell whose it is.
func (a *consoleAPI) pullMarks(r *http.Request) (any, error) {
	list, err := a.db.Conversations()
	if err != nil {
		return nil, err
	}
	pulls, origins := map[string]*github.Pull{}, map[string]conversation.Origin{}
	for _, c := range list {
		if c.Archived || c.Worktree == nil || c.Branch == "" {
			continue
		}
		o, ok := origins[c.Project]
		if !ok {
			// A project that cannot be read says so where it is shown.
			o, _ = conversation.AtOrigin(r.Context(), c.Project)
			origins[c.Project] = o
		}
		if pull := a.pullMark(r.Context(), o, c.Branch); pull != nil {
			pulls[c.ID] = pull
		}
		if err := r.Context().Err(); err != nil {
			return nil, err
		}
	}
	return map[string]any{"pulls": pulls}, nil
}

func (a *consoleAPI) pullMark(ctx context.Context, o conversation.Origin, branch string) *github.Pull {
	h, commit := a.hostedAt(o.Place), o.Of(branch)
	if h == nil || h.server == "" || commit == "" {
		return nil
	}
	a.github.mu.Lock()
	whole, l := a.github.pulls[o.Place+"\n"+branch], a.github.lists[o.Place]
	if l == nil {
		if a.github.lists == nil {
			a.github.lists = map[string]*pullList{}
		}
		l = &pullList{}
		a.github.lists[o.Place] = l
	}
	a.github.mu.Unlock()
	if whole != nil {
		if pull, ok := whole.mark(h.server, commit); ok {
			return pull
		}
	}
	return l.read(ctx, h).Of(branch, commit)
}

// mark gives what was just read of it, checks and all, without the words that are for where it is shown. While it is being
// read nobody waits for it.
func (p *pullRead) mark(server, commit string) (*github.Pull, bool) {
	if !p.mu.TryLock() {
		return nil, false
	}
	defer p.mu.Unlock()
	if p.server != server || p.commit != commit || p.Failed != nil || time.Since(p.At) >= listLasts {
		return nil, false
	}
	if p.Pull == nil {
		return nil, true
	}
	short := *p.Pull
	short.Body, short.Threads = "", []github.Thread{}
	return &short, true
}

// read gives the list, empty when it cannot be read: where a pull request is shown it is told why.
func (l *pullList) read(ctx context.Context, h *hosted) github.List {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.server == h.server && time.Since(l.tried) < listLasts {
		return l.list
	}
	list, err := h.List(ctx)
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		list = nil
	}
	l.server, l.tried, l.list = h.server, time.Now(), list
	return list
}
