// Package github reads and changes the pull requests of a repository for a person who looks at them in the console. It calls
// the tools of GitHub's own MCP server, and no model takes part.
package github

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// Repository is one at GitHub.
type Repository struct {
	Owner, Name string
	// Ask calls a tool of the server and gives its words, or a *Failure.
	Ask func(ctx context.Context, tool string, args map[string]any) (string, error)
}

// The tools that the console calls, with MergePull. No others.
const (
	listPulls  = "list_pull_requests"
	readPull   = "pull_request_read"
	createPull = "create_pull_request"
	updatePull = "update_pull_request"
)

// Pull is a pull request as the console shows it.
type Pull struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	State  string `json:"state"` // open, draft, merged or closed
	By     string `json:"by"`
	// Branch is the one it comes from.
	Branch string `json:"branch,omitempty"`
	Base   string `json:"base"` // the branch that it goes into
	// Commit is the last one of its branch at GitHub.
	Commit  string `json:"commit"`
	Commits int    `json:"commits"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Body    string `json:"body,omitempty"`
	// Merging is how GitHub stands to merging it: clean, blocked, behind, dirty, unstable, has_hooks, draft or unknown.
	Merging string   `json:"merging,omitempty"`
	Checks  []Check  `json:"checks"`
	Reviews []Review `json:"reviews"`
	Threads []Thread `json:"threads"`
	// Unseen are those of checks and reviews that GitHub does not show, or not all of, with the token there is.
	Unseen []string `json:"unseen,omitempty"`
}

// Check is what a program found about the last commit.
type Check struct {
	Name    string `json:"name"`
	State   string `json:"state"` // ok, failed or running
	URL     string `json:"url,omitempty"`
	Seconds int    `json:"seconds,omitempty"` // how long it took
}

// Review is the last judgement of a person.
type Review struct {
	By      string `json:"by"`
	Approve bool   `json:"approve"` // otherwise changes are requested
	URL     string `json:"url,omitempty"`
}

// Thread is what was said of a line of the change and is not resolved.
type Thread struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"` // as the file is now, zero for a line that is gone
	URL  string `json:"url,omitempty"`
	Said []Said `json:"said"`
}

type Said struct {
	By   string `json:"by"`
	Text string `json:"text"`
}

// Settling tells that GitHub is still finding something out about it.
func (p *Pull) Settling() bool {
	return p.State == "open" && (p.Merging == "" || p.Merging == "unknown")
}

func (p *Pull) Running() bool {
	return (p.State == "open" || p.State == "draft") && slices.ContainsFunc(p.Checks, func(c Check) bool { return c.State == "running" })
}

// answer is a pull request as the server gives it.
type answer struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	State     string    `json:"state"`
	Draft     bool      `json:"draft"`
	Merged    bool      `json:"merged"`
	MergedAt  time.Time `json:"merged_at"`
	Merging   string    `json:"mergeable_state"`
	URL       string    `json:"html_url"`
	User      login     `json:"user"`
	Head      side      `json:"head"`
	Base      side      `json:"base"`
	Additions int       `json:"additions"`
	Deletions int       `json:"deletions"`
	Commits   int       `json:"commits"`
}
type login struct {
	Login string `json:"login"`
}
type side struct {
	Ref  string `json:"ref"`
	SHA  string `json:"sha"`
	Repo struct {
		Name string `json:"full_name"`
	} `json:"repo"`
}

// angles are what the server puts for the signs of a tag in a title.
var angles = strings.NewReplacer("&lt;", "<", "&gt;", ">")

func (a answer) pull() *Pull {
	p := &Pull{Number: a.Number, Title: angles.Replace(a.Title), URL: a.URL, State: a.State, By: a.User.Login, Branch: a.Head.Ref, Base: a.Base.Ref, Commit: a.Head.SHA,
		Commits: a.Commits, Added: a.Additions, Removed: a.Deletions, Body: a.Body, Merging: a.Merging}
	if a.Merged || !a.MergedAt.IsZero() {
		p.State = "merged"
	} else if a.State == "open" && a.Draft {
		p.State = "draft"
	}
	return p
}

// ask calls a tool and reads its answer.
func (r Repository) ask(ctx context.Context, tool string, args map[string]any, out any) error {
	all := map[string]any{"owner": r.Owner, "repo": r.Name}
	maps.Copy(all, args)
	words, err := r.Ask(ctx, tool, all)
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(words), out); err != nil {
		return &Failure{Why: Refused, Said: err.Error()}
	}
	return nil
}

// Of finds the pull request of a branch of the repository and reads it, nil for none.
func (r Repository) Of(ctx context.Context, branch, commit string) (*Pull, error) {
	list, err := r.latest(ctx, map[string]any{"head": r.Owner + ":" + branch, "perPage": 20})
	if err != nil {
		return nil, err
	}
	a := list.of(branch, commit)
	if a == nil {
		return nil, nil
	}
	return r.Read(ctx, a.Number)
}

// List is the latest pull requests of a repository, the newest first.
type List []answer

// List reads as many as GitHub gives at once.
func (r Repository) List(ctx context.Context) (List, error) {
	return r.latest(ctx, map[string]any{"perPage": perPage})
}

// Open reads every open pull request of a repository, the newest first. It has no head filter and pages through all of
// them.
func (r Repository) Open(ctx context.Context) (List, error) {
	list := List{}
	err := pages(func(page map[string]any) (int, error) {
		got, err := r.latest(ctx, map[string]any{"state": "open", "page": page["page"], "perPage": page["perPage"]})
		if err != nil {
			return 0, err
		}
		list = append(list, got...)
		return len(got), nil
	})
	return list, err
}

// Brief gives each pull request as far as a list tells of it, with none of its checks or reviews.
func (l List) Brief() []Pull {
	out := make([]Pull, 0, len(l))
	for _, a := range l {
		p := a.pull()
		p.Checks, p.Reviews, p.Threads = []Check{}, []Review{}, []Thread{}
		out = append(out, *p)
	}
	return out
}

func (r Repository) latest(ctx context.Context, which map[string]any) (list List, err error) {
	args := map[string]any{"state": "all", "sort": "created", "direction": "desc"}
	maps.Copy(args, which)
	return list, r.ask(ctx, listPulls, args, &list)
}

// Of finds the one of a branch as far as a list tells of it, nil for none.
func (l List) Of(branch, commit string) *Pull {
	a := l.of(branch, commit)
	if a == nil {
		return nil
	}
	p := a.pull()
	p.Checks, p.Reviews, p.Threads = []Check{}, []Review{}, []Thread{}
	return p
}

// of finds the open one, or else the last one that was closed or merged with the commit that the branch has at origin. After
// newer commits, or for an older branch of the same name, that is none of it.
func (l List) of(branch, commit string) *answer {
	is := func(a answer) bool {
		return a.Head.Ref == branch && strings.EqualFold(a.Head.Repo.Name, a.Base.Repo.Name) // The fork of somebody else may have such a branch too.
	}
	i := slices.IndexFunc(l, func(a answer) bool { return is(a) && a.State == "open" })
	if i < 0 {
		i = slices.IndexFunc(l, func(a answer) bool { return is(a) && a.Head.SHA == commit })
	}
	if i < 0 {
		return nil
	}
	return &l[i]
}

// Read reads all that the console shows of a pull request, at once.
func (r Repository) Read(ctx context.Context, number int) (*Pull, error) {
	var (
		a            answer
		runs, others []Check
		reviews      []Review
		threads      []Thread
		unseen       []string
		group        sync.WaitGroup
		mu           sync.Mutex
		first        error
	)
	for _, part := range []struct {
		name string // of what the rest goes without
		read func() error
	}{
		{"", func() error { return r.read(ctx, number, "get", nil, &a) }},
		{"checks", func() (err error) { runs, err = r.runs(ctx, number); return err }},
		{"checks", func() (err error) { others, err = r.statuses(ctx, number); return err }},
		{"reviews", func() (err error) { reviews, err = r.reviews(ctx, number); return err }},
		{"reviews", func() (err error) { threads, err = r.threads(ctx, number); return err }},
	} {
		group.Go(func() {
			err := part.read()
			mu.Lock()
			defer mu.Unlock()
			// The tokens that GitHub recommends reach no checks of programs in a private repository.
			if f, ok := errors.AsType[*Failure](err); ok && part.name != "" && (f.Why == NoAccess || f.Why == Refused) {
				unseen, err = append(unseen, part.name), nil
			}
			first = cmp.Or(first, err)
		})
	}
	group.Wait()
	if first != nil {
		return nil, first
	}
	p := a.pull()
	p.Checks, p.Reviews, p.Threads = append(runs, others...), reviews, threads
	slices.Sort(unseen)
	p.Unseen = slices.Compact(unseen)
	return p, nil
}

func (r Repository) read(ctx context.Context, number int, method string, more map[string]any, out any) error {
	args := map[string]any{"method": method, "pullNumber": number}
	maps.Copy(args, more)
	return r.ask(ctx, readPull, args, out)
}

const perPage = 100

// pages reads one page after the other, until one is not full. read gives how many it held.
func pages(read func(page map[string]any) (int, error)) error {
	for n := 1; ; n++ {
		held, err := read(map[string]any{"page": n, "perPage": perPage})
		if err != nil || held < perPage {
			return err
		}
	}
}

// runs are the checks of programs that work with GitHub's own checks, such as its Actions.
func (r Repository) runs(ctx context.Context, number int) ([]Check, error) {
	list := []Check{}
	return list, pages(func(page map[string]any) (int, error) {
		var got struct {
			Runs []struct {
				Name       string    `json:"name"`
				Status     string    `json:"status"`
				Conclusion string    `json:"conclusion"`
				URL        string    `json:"html_url"`
				Started    time.Time `json:"started_at"`
				Completed  time.Time `json:"completed_at"`
			} `json:"check_runs"`
		}
		err := r.read(ctx, number, "get_check_runs", page, &got)
		for _, run := range got.Runs {
			c := Check{Name: run.Name, State: "running", URL: run.URL}
			if run.Status == "completed" {
				c.State = "failed"
				if slices.Contains([]string{"success", "neutral", "skipped"}, run.Conclusion) {
					c.State = "ok"
				}
				if !run.Started.IsZero() && run.Completed.After(run.Started) {
					c.Seconds = int(run.Completed.Sub(run.Started).Seconds())
				}
			}
			list = append(list, c)
		}
		return len(got.Runs), err
	})
}

// statuses are the checks of programs that only leave their result at the commit.
func (r Repository) statuses(ctx context.Context, number int) ([]Check, error) {
	var got struct {
		Statuses []struct {
			State   string `json:"state"`
			Context string `json:"context"`
			URL     string `json:"target_url"`
		} `json:"statuses"`
	}
	err := r.read(ctx, number, "get_status", nil, &got)
	var list []Check
	for _, s := range got.Statuses {
		c := Check{Name: s.Context, State: "failed", URL: s.URL}
		switch s.State {
		case "success":
			c.State = "ok"
		case "pending":
			c.State = "running"
		}
		list = append(list, c)
	}
	return list, err
}

// reviews are the last judgement of each person, in the order they first gave one. A comment alone judges nothing.
func (r Repository) reviews(ctx context.Context, number int) ([]Review, error) {
	list := []Review{}
	err := pages(func(page map[string]any) (int, error) {
		var got []struct {
			State string `json:"state"`
			URL   string `json:"html_url"`
			User  login  `json:"user"`
		}
		err := r.read(ctx, number, "get_reviews", page, &got)
		for _, given := range got {
			i := slices.IndexFunc(list, func(v Review) bool { return v.By == given.User.Login })
			now := Review{given.User.Login, given.State == "APPROVED", given.URL}
			switch given.State {
			case "APPROVED", "CHANGES_REQUESTED":
				if i < 0 {
					list = append(list, now)
				} else {
					list[i] = now
				}
			case "DISMISSED":
				if i >= 0 {
					list = slices.Delete(list, i, i+1)
				}
			}
		}
		return len(got), err
	})
	return list, err
}

// threads are what is not resolved yet, by file and line.
func (r Repository) threads(ctx context.Context, number int) ([]Thread, error) {
	list := []Thread{}
	for page := map[string]any{"perPage": perPage}; ; {
		var got struct {
			Threads []struct {
				Resolved bool `json:"is_resolved"`
				Comments []struct {
					Body   string `json:"body"`
					Path   string `json:"path"`
					Line   int    `json:"line"`
					Author string `json:"author"`
					URL    string `json:"html_url"`
				} `json:"comments"`
			} `json:"review_threads"`
			Info struct {
				More bool   `json:"hasNextPage"`
				End  string `json:"endCursor"`
			} `json:"pageInfo"`
		}
		if err := r.read(ctx, number, "get_review_comments", page, &got); err != nil {
			return list, err
		}
		for _, given := range got.Threads {
			if given.Resolved || len(given.Comments) == 0 {
				continue
			}
			first := given.Comments[0]
			t := Thread{Path: first.Path, Line: first.Line, URL: first.URL}
			for _, c := range given.Comments {
				t.Said = append(t.Said, Said{c.Author, c.Body})
			}
			list = append(list, t)
		}
		if !got.Info.More || got.Info.End == "" {
			break
		}
		page["after"] = got.Info.End
	}
	slices.SortStableFunc(list, func(a, b Thread) int { return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line)) })
	return list, nil
}
