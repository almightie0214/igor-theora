package theora

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/github"
)

// gitHubState is what the GitHub screen of a folder's project shows: the open pull requests of its repository and the
// GitHub Actions runs that are going or waiting, of every branch. The two are read apart, so one failing keeps the other.
type gitHubState struct {
	Repository string `json:"repository,omitempty"`
	Place      string `json:"place,omitempty"`
	// Off is that GitHub, such as github.com, while no server for it is on.
	Off         string               `json:"off,omitempty"`
	Pulls       []github.Pull        `json:"pulls,omitempty"`
	PullsAt     time.Time            `json:"pulls_at,omitzero"`
	PullsFailed *github.Failure      `json:"pulls_failed,omitempty"`
	Runs        []github.WorkflowRun `json:"runs,omitempty"`
	RunsAt      time.Time            `json:"runs_at,omitzero"`
	RunsFailed  *github.Failure      `json:"runs_failed,omitempty"`
	// Again is in how many seconds something new is to be expected, zero for not by itself.
	Again int `json:"again,omitempty"`
}

// repoRead is what the console knows of the GitHub screen of a repository. Who reads it holds the lock, so that the
// screens that ask at once share one reading.
type repoRead struct {
	used time.Time // guarded by gitHub.mu

	mu     sync.Mutex
	server string // tells the server that was asked from any other
	tried  time.Time
	state  gitHubState
}

// gitHubOverview is the GitHub screen of a folder's project: open pull requests and running Actions, whichever branch
// the folder is on.
func (a *consoleAPI) gitHubOverview(r *http.Request) (any, error) {
	dir, err := repoOf(r)
	if err != nil {
		return nil, err
	}
	seconds, err := strconv.Atoi(r.URL.Query().Get("age"))
	if err != nil {
		return nil, &apiError{400, err}
	}
	origin, err := conversation.OriginPlace(r.Context(), dir)
	if err != nil {
		return nil, clientError(err)
	}
	h := a.hostedAt(origin)
	if h == nil {
		return gitHubState{}, nil
	}
	place := h.Owner + "/" + h.Name
	if h.server == "" {
		return gitHubState{Repository: place, Place: origin, Off: h.host}, nil
	}
	rp := a.repoReadOf(origin)
	rp.mu.Lock()
	defer rp.mu.Unlock()
	if rp.server != h.server {
		rp.server, rp.tried, rp.state = h.server, time.Time{}, gitHubState{}
	}
	if time.Since(rp.tried) >= time.Duration(seconds)*time.Second {
		if err := rp.read(r.Context(), h); err != nil {
			return nil, clientError(err)
		}
	}
	state := rp.state
	state.Repository, state.Place = place, origin
	state.Again = rp.again()
	return state, nil
}

func (r *repoRead) read(ctx context.Context, h *hosted) error {
	var (
		group    sync.WaitGroup
		pulls    github.List
		runs     []github.WorkflowRun
		pullsErr error
		runsErr  error
	)
	group.Go(func() { pulls, pullsErr = h.Open(ctx) })
	if h.actions {
		group.Go(func() { runs, runsErr = h.Active(ctx) })
	} else {
		runsErr = &github.Failure{Why: github.Unavailable}
	}
	group.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	now := time.Now()
	if pullsErr != nil {
		f, ok := errors.AsType[*github.Failure](pullsErr)
		if !ok {
			return pullsErr
		}
		r.state.PullsFailed = toolFailure(f, "list_pull_requests")
	} else {
		r.state.PullsFailed, r.state.Pulls, r.state.PullsAt = nil, pulls.Brief(), now
	}
	if runsErr != nil {
		f, ok := errors.AsType[*github.Failure](runsErr)
		if !ok {
			return runsErr
		}
		r.state.RunsFailed = toolFailure(f, "actions_list")
	} else {
		r.state.RunsFailed, r.state.Runs, r.state.RunsAt = nil, runs, now
	}
	r.tried = now
	return nil
}

// A command server can limit its toolsets independently of the console.
func toolFailure(f *github.Failure, tool string) *github.Failure {
	if f.Why != github.Refused && f.Why != github.Offline {
		return f
	}
	said := strings.ToLower(f.Said)
	if !strings.Contains(said, tool) {
		return f
	}
	for _, hint := range []string{"not found", "unknown tool", "does not exist", "not available", "not enabled", "not supported", "unsupported"} {
		if strings.Contains(said, hint) {
			cp := *f
			cp.Why = github.Unavailable
			return &cp
		}
	}
	return f
}

// again is how soon to read again: while runs go or open pull requests are there, and when GitHub takes calls again.
func (r *repoRead) again() int {
	s := r.state
	for _, f := range []*github.Failure{s.PullsFailed, s.RunsFailed} {
		if f != nil && !f.Until.IsZero() {
			return max(1, int(time.Until(f.Until).Seconds())+1)
		}
	}
	if len(s.Runs) > 0 && s.RunsFailed == nil {
		return 30
	}
	for _, f := range []*github.Failure{s.PullsFailed, s.RunsFailed} {
		if f != nil && f.Why == github.Offline {
			return 60
		}
	}
	if s.PullsFailed == nil || s.RunsFailed == nil {
		return 300
	}
	return 0
}

func (a *consoleAPI) repoReadOf(place string) *repoRead {
	a.github.mu.Lock()
	defer a.github.mu.Unlock()
	if a.github.repos == nil {
		a.github.repos = map[string]*repoRead{}
	}
	maps.DeleteFunc(a.github.repos, func(_ string, r *repoRead) bool { return time.Since(r.used) > time.Hour })
	r := a.github.repos[place]
	if r == nil {
		r = &repoRead{}
		a.github.repos[place] = r
	}
	r.used = time.Now()
	return r
}
