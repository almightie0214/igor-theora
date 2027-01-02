package theora

import (
	"context"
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
	mux.HandleFunc("GET /api/projects/github", a.jsonHandler(a.gitHubOverview))
	mux.HandleFunc("POST /api/projects/pull-request", a.jsonHandler(a.writePull(createPull)))
	mux.HandleFunc("POST /api/projects/pull-request/finish", a.jsonHandler(a.writePull(finishPull)))
	mux.HandleFunc("POST /api/projects/pull-request/merge", a.jsonHandler(a.writePull(mergePull)))
	mux.HandleFunc("GET /api/pull-requests", a.jsonHandler(a.pullMarks))
	mux.HandleFunc("POST /api/conversations/{id}/pull-request/words", a.jsonHandler(a.look(a.pullWords)))
}

// pullState is the pull request of the branch that a folder is on, as the console last read it.
type pullState struct {
	// Repository is where it is, such as almond-lab/demo-kit, empty for one that is at no GitHub.
	Repository string `json:"repository,omitempty"`
	Place      string `json:"place,omitempty"` // that origin leads to, with the GitHub that it is at
	// Off is that GitHub, such as github.com, while no server for it is on.
	Off  string       `json:"off,omitempty"`
	Pull *github.Pull `json:"pull,omitempty"`
	At   time.Time    `json:"at,omitzero"` // when it was read
	// Branch is the one it is of, and Against what this computer calls the one it goes into.
	Branch  string `json:"branch,omitempty"`
	Against string `json:"against,omitempty"`
	// Failed is why the last try to read it went wrong. What was read before then stays.
	Failed *github.Failure `json:"failed,omitempty"`
	// Refused is why GitHub did not do what the person just asked for.
	Refused *github.Failure `json:"refused,omitempty"`
	// New is what one can be made of, where there is none and the branch has something for it.
	New *conversation.PullStart `json:"new,omitempty"`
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

// pullAt gives the pull request of the branch that a folder is on, read anew when it was read longer ago than age or something
// changed since. Before that write changes something at GitHub, if it is there. It gives the number of the pull request.
func (a *consoleAPI) pullAt(ctx context.Context, dir string, age time.Duration, write func(conversation.Origin, github.Repository) (int, error)) (state pullState, err error) {
	o, err := conversation.AtOrigin(ctx, dir)
	if err != nil {
		return state, clientError(err)
	}
	h := a.hostedAt(o.Place)
	if h == nil || o.Branch == "" {
		return state, nil
	}
	p := a.pullOf(o.Place + "\n" + o.Branch)
	p.mu.Lock()
	defer p.mu.Unlock()
	defer func() {
		if err == nil && state.Pull == nil && state.Failed == nil {
			state.New, err = a.conversations.PullStart(ctx, dir, o)
		}
	}()
	p.Repository, p.Place, p.Branch = h.Owner+"/"+h.Name, o.Place, o.Branch
	if h.server == "" {
		return pullState{Repository: p.Repository, Place: p.Place, Branch: p.Branch, Off: h.host}, nil
	}
	if p.commit != o.Commit {
		if p.commit != "" {
			p.moved = time.Now()
		}
		p.commit, p.tried = o.Commit, time.Time{}
	}
	if p.server != h.server {
		p.server, p.tried = h.server, time.Time{}
	}
	var refused *github.Failure
	number := 0
	if write != nil {
		number, err = write(o, h.Repository)
		if refused, _ = errors.AsType[*github.Failure](err); err != nil && refused == nil {
			return state, err
		}
		// It may have been done all the same.
		p.moved, p.tried = time.Now(), time.Time{}
	}
	if o.Commit == "" { // Nothing of the branch is there.
		p.Pull, p.Failed = nil, nil
	} else if time.Since(p.tried) >= age {
		if err := p.read(ctx, h.Repository, o, number); err != nil {
			return state, err
		}
	}
	if p.Pull != nil {
		p.Against = o.Named(p.Pull.Base)
	}
	state = p.now()
	state.Refused = refused
	return state, nil
}

// read asks GitHub for the pull request, by its number where that is known.
func (p *pullRead) read(ctx context.Context, repo github.Repository, o conversation.Origin, number int) (err error) {
	pull := p.Pull
	if number > 0 {
		pull, err = repo.Read(ctx, number)
	} else {
		pull, err = repo.Of(ctx, o.Branch, o.Commit)
	}
	p.tried = time.Now()
	p.Failed, _ = errors.AsType[*github.Failure](err)
	if err != nil && p.Failed == nil {
		p.tried = time.Time{}
		return err
	}
	if err == nil {
		p.Pull, p.At = pull, p.tried
	}
	return nil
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
	return a.pullAt(r.Context(), dir, time.Duration(seconds)*time.Second, nil)
}

// pullWish is what a person pressed: all that changes something at GitHub goes through here.
type pullWish struct {
	Repo  string `json:"repo"`
	Place string `json:"place"`
	github.Wish
	Number int    `json:"number"`
	Commit string `json:"commit"` // the last one that the person saw of it
	How    string `json:"how"`
}

// writePull does it, to the end also when the screen that asked for it is gone.
func (a *consoleAPI) writePull(write func(context.Context, pullWish, conversation.Origin, github.Repository) (int, error)) endpoint {
	return func(r *http.Request) (any, error) {
		var w pullWish
		if err := decode(r, &w, 512<<10); err != nil {
			return nil, err
		}
		ctx := context.WithoutCancel(r.Context())
		return a.pullAt(ctx, w.Repo, 0, func(o conversation.Origin, repo github.Repository) (int, error) {
			if err := conversation.SamePlace(w.Place, o.Place); err != nil {
				return 0, movedError(err)
			}
			return write(ctx, w, o, repo)
		})
	}
}

func createPull(ctx context.Context, w pullWish, o conversation.Origin, repo github.Repository) (int, error) {
	if w.Branch != o.Branch {
		return 0, movedError(conversation.ErrStale)
	}
	return repo.Create(ctx, w.Wish)
}

func finishPull(ctx context.Context, w pullWish, _ conversation.Origin, repo github.Repository) (int, error) {
	return w.Number, repo.Finish(ctx, w.Number)
}

func mergePull(ctx context.Context, w pullWish, _ conversation.Origin, repo github.Repository) (int, error) {
	return w.Number, repo.Merge(ctx, w.Number, w.Commit, w.How)
}

func (a *consoleAPI) pullWords(r *http.Request) (any, error) {
	var b struct {
		Base string `json:"base"`
	}
	if err := decode(r, &b, 1<<10); err != nil {
		return nil, err
	}
	title, body, err := a.conversations.PullWords(r.Context(), r.PathValue("id"), b.Base)
	return map[string]string{"title": title, "body": body}, clientError(err)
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
