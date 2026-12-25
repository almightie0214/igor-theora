package theora

import (
	"errors"
	"maps"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/github"
)

// pullRequestRoutes are what a person sees and does of the pull request of a folder's branch.
func (a *consoleAPI) pullRequestRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/projects/pull-request", a.jsonHandler(a.pullRequest))
}

// pullState is the pull request of the branch that a folder is on, as the console last read it.
type pullState struct {
	// Repository is where it is, such as almond-lab/demo-kit, empty while no server for that GitHub is on.
	Repository string       `json:"repository,omitempty"`
	Pull       *github.Pull `json:"pull,omitempty"`
	At         time.Time    `json:"at,omitzero"` // when it was read
	// Branch is the one it is of, and Against what this computer calls the one it goes into.
	Branch  string `json:"branch,omitempty"`
	Against string `json:"against,omitempty"`
	// Failed is why the last try to read it went wrong. What was read before then stays.
	Failed *github.Failure `json:"failed,omitempty"`
	// Again is in how many seconds something new is to be expected there, zero for not by itself.
	Again int `json:"again,omitempty"`
}

// pullRead is what the console knows of the pull request of a branch. Who reads it holds the lock, so that the screens that
// ask at once share one reading.
type pullRead struct {
	used time.Time // guarded by gitHub.mu

	mu     sync.Mutex
	server string    // tells the server that was asked from any other
	commit string    // the last one of the branch at origin, as this computer knew it then
	moved  time.Time // when that changed
	tried  time.Time
	pullState
}

func (a *consoleAPI) pullRequest(r *http.Request) (any, error) {
	dir, err := repoOf(r)
	if err != nil {
		return nil, err
	}
	seconds, err := strconv.Atoi(r.URL.Query().Get("age"))
	if err != nil {
		return nil, &apiError{400, err}
	}
	o, err := conversation.AtOrigin(r.Context(), dir)
	if err != nil {
		return nil, clientError(err)
	}
	repo, server := a.repository(o.Place)
	if server == "" || o.Branch == "" {
		return pullState{}, nil
	}
	p := a.pullOf(o.Place + "\n" + o.Branch)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Repository, p.Branch = repo.Owner+"/"+repo.Name, o.Branch
	if p.commit != o.Commit {
		if p.commit != "" {
			p.moved = time.Now()
		}
		p.commit, p.tried = o.Commit, time.Time{}
	}
	if p.server != server {
		p.server, p.tried = server, time.Time{}
	}
	if o.Commit == "" { // Nothing of the branch is there.
		p.Pull, p.Failed = nil, nil
	} else if time.Since(p.tried) >= time.Duration(seconds)*time.Second {
		pull, err := repo.Of(r.Context(), o.Branch, o.Commit)
		p.tried = time.Now()
		p.Failed, _ = errors.AsType[*github.Failure](err)
		if err != nil && p.Failed == nil {
			p.tried = time.Time{}
			return nil, err
		} else if err == nil {
			p.Pull, p.At = pull, p.tried
		}
	}
	if p.Pull != nil {
		p.Against = o.Named(p.Pull.Base)
	}
	return p.now(), nil
}

// now is the state with how soon to look again: while checks run, more often while GitHub works out what has just come, and
// once it takes calls again.
func (p *pullRead) now() pullState {
	state := p.pullState
	switch {
	case state.Failed != nil && !state.Failed.Until.IsZero():
		state.Again = max(1, int(time.Until(state.Failed.Until).Seconds())+1)
	case state.Pull == nil:
	case state.Pull.Settling() || time.Since(p.moved) < time.Minute:
		state.Again = 10
	case state.Pull.Running():
		state.Again = 30
	}
	return state
}

func (a *consoleAPI) pullOf(key string) *pullRead {
	a.github.mu.Lock()
	defer a.github.mu.Unlock()
	if a.github.pulls == nil {
		a.github.pulls = map[string]*pullRead{}
	}
	maps.DeleteFunc(a.github.pulls, func(_ string, p *pullRead) bool { return time.Since(p.used) > time.Hour })
	p := a.github.pulls[key]
	if p == nil {
		p = &pullRead{}
		a.github.pulls[key] = p
	}
	p.used = time.Now()
	return p
}
