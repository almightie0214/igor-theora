package conversation

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

// theirs is where Git keeps what it knows of the branches of origin.
const theirs = "refs/remotes/origin/"

// Outgoing is what a push of the branch in use would send, as far as this computer knows what origin has.
type Outgoing struct {
	Place  string `json:"place"` // as a person names it, such as github.com/almond-lab/demo-kit
	Branch string `json:"branch"`
	New    bool   `json:"new,omitempty"` // origin has no such branch
	Count  int    `json:"count"`         // of the commits
	Commit string `json:"commit"`        // the last one
	// Commits are the latest of them, only where the push itself is shown.
	Commits []Commit `json:"commits,omitempty"`
	// Unsent is why the last push of them did not go through. Once the person sent them in another way there is no more to
	// tell.
	Unsent *Refusal `json:"unsent,omitempty"`
}

// span names the commits that only this computer has.
func (o Outgoing) span() []string {
	if o.New {
		return []string{o.Commit, "--not", "--remotes=origin"}
	}
	return []string{theirs + o.Branch + ".." + o.Commit}
}

// outgoing tells it of the branch in use. There is nothing to send from no branch, or without an origin.
func (x projectIndex) outgoing(ctx context.Context, s stage) (*Outgoing, error) {
	if s.detached || s.last == "" || s.last == "(initial)" {
		return nil, nil
	}
	refs, err := readProjectGit(ctx, x.top, nil, "for-each-ref", "--format=%(refname) %(objectname)", theirs+s.branch)
	if err != nil {
		return nil, err
	}
	out := Outgoing{Branch: s.branch, New: true, Commit: s.last}
	for line := range strings.Lines(string(refs)) { // Of a branch a/b one asks for a too.
		if at, ok := strings.CutPrefix(line, theirs+s.branch+" "); ok {
			if out.New = false; strings.TrimSpace(at) == s.last {
				return nil, nil
			}
		}
	}
	count, err := readProjectGit(ctx, x.top, nil, append([]string{"rev-list", "--count"}, out.span()...)...)
	if err != nil {
		return nil, err
	}
	if out.Count, err = strconv.Atoi(strings.TrimSpace(string(count))); err != nil || out.Count == 0 {
		return nil, err
	}
	out.Place, err = x.place(ctx, "--push")
	if _, none := errors.AsType[*exec.ExitError](err); none {
		return nil, ctx.Err()
	}
	return &out, err
}

// Outgoing tells what a push of a folder would send, and how the one before goes or went.
func (e *Engine) Outgoing(ctx context.Context, folder string) (*Outgoing, GitState, error) {
	index, err := indexOf(folder)
	if err != nil {
		return nil, GitState{}, err
	}
	out, err := index.now(ctx)
	if err != nil || out == nil {
		return nil, e.git.state(index), err
	}
	out.Commits, err = lastCommits(ctx, index.top, 20, out.span()...)
	out.Unsent = e.git.unsent(index, out)
	return out, e.git.state(index), err
}

func (x projectIndex) now(ctx context.Context) (*Outgoing, error) {
	s, err := x.stage(ctx)
	if err != nil {
		return nil, err
	}
	return x.outgoing(ctx, s)
}

// indexOf finds the repository of a folder that a screen names.
func indexOf(folder string) (projectIndex, error) {
	if !filepath.IsAbs(folder) {
		return projectIndex{}, lang.Errorf("프로젝트 절대 경로가 필요함")
	}
	dir, err := fileio.ResolveLinks(folder)
	if err != nil {
		return projectIndex{}, err
	}
	return openIndex(dir)
}

// PushWish asks to send the branch of a folder with what the screen shows of it.
type PushWish struct {
	Repo   string `json:"repo"`
	Place  string `json:"place"`
	Branch string `json:"branch"`
	Commit string `json:"commit"`
}

// PushEnd is how a push went. When it was neither sent nor stopped, Unsent tells why.
type PushEnd struct {
	Sent    bool `json:"sent,omitempty"`
	Stopped bool `json:"stopped,omitempty"`
}

// Refusal is why a push or a receive did not go through.
type Refusal struct {
	// Why is one of: taken, as another commit has the name of the new branch at origin; login; hook; refused, by origin;
	// split, as both have commits that the other has not; covered, as files here would be written over, which Said names.
	// It is empty when only Said tells.
	Why    string  `json:"why,omitempty"`
	Said   string  `json:"said,omitempty"`   // by Git, its hooks or origin
	Place  string  `json:"place,omitempty"`  // that lets nobody in without a login
	Others *Others `json:"others,omitempty"` // of a split
}

// unsentPush is a push that did not go through.
type unsentPush struct {
	branch, commit string
	why            *Refusal
}

// Push sends the branch of a folder to origin, as the person's own Git would: with their login and hooks.
func (e *Engine) Push(ctx context.Context, wish PushWish) (PushEnd, error) {
	index, err := indexOf(wish.Repo)
	if err != nil {
		return PushEnd{}, err
	}
	end, _, err := e.push(ctx, index, wish.Repo, letGo{place: wish.Place, branch: wish.Branch, commit: wish.Commit})
	return end, err
}

// letGo is what a person asked to have done at a place, or a model was let do there: a push, or with no branch a fetch. The
// push of a model goes to that address and runs none of the hooks that a model could have written.
type letGo struct{ place, branch, commit, address string }

func (l letGo) asked() bool { return l.address == "" }

// push does just that push, and none when the folder has another to do by now. What is committed meanwhile stays for the
// next one. It goes on when the person who asked no longer waits, but ends with the turn of a model.
func (e *Engine) push(ctx context.Context, x projectIndex, folder string, let letGo) (PushEnd, *Refusal, error) {
	var end PushEnd
	var why *Refusal
	err := e.carryOut(ctx, x, folder, pushing, func(life context.Context, w *gitWork) (gitFailure, error) {
		if !let.asked() {
			defer context.AfterFunc(ctx, w.stop)()
		}
		out, address, err := x.sends(life)
		if err == nil && (out == nil || out.Branch != let.branch || out.Commit != let.commit) {
			return gitFailure{}, ErrStale
		}
		if err == nil {
			if err := SamePlace(let.place, out.Place); err != nil {
				return gitFailure{}, err
			}
			if !let.asked() && let.address != address { // The same place by another way.
				return gitFailure{}, ErrMoved
			}
		}
		if err != nil {
			why = &Refusal{Said: e.language().Error(err)}
		} else {
			why = e.pushOut(life, x, w, *out, address, let.asked())
		}
		switch end = (PushEnd{Sent: why == nil}); {
		case life.Err() != nil:
			end = PushEnd{Stopped: true}
		case why != nil:
			return gitFailure{push: &unsentPush{let.branch, let.commit, why}}, nil
		}
		return gitFailure{}, nil
	})
	if err != nil {
		return PushEnd{}, nil, err
	}
	return end, why, nil
}

// sends tells what a push would send now, and to which address.
func (x projectIndex) sends(ctx context.Context) (*Outgoing, string, error) {
	out, err := x.now(ctx)
	if err != nil || out == nil {
		return nil, "", err
	}
	address, place, err := gitops.PushAddress(ctx, x.top)
	out.Place = place // Of the address that the push goes to, read once.
	return out, address, err
}

func (e *Engine) pushOut(ctx context.Context, x projectIndex, w *gitWork, out Outgoing, address string, asked bool) *Refusal {
	p := gitops.Push{Address: address, Commit: out.Commit, Branch: out.Branch, Asked: asked}
	if out.New {
		p.Was = new("") // Another computer may have sent one of the same name.
	}
	cmd, err := p.Command(ctx, x.top)
	if err != nil {
		return &Refusal{Said: e.language().Error(err)}
	}
	if err = w.run(ctx, cmd); err == nil {
		return nil
	}
	why := e.unsent(p, w.said(), err)
	if why.Why == "refused" && (strings.HasSuffix(why.Said, "(fetch first)") || strings.HasSuffix(why.Said, "(non-fast-forward)")) {
		if others := x.meet(ctx, w, out); others != nil {
			return &Refusal{Why: "split", Others: others}
		}
	}
	return why
}

// meet reads what origin has on a branch that a push was refused for, if that is where the push went.
func (x projectIndex) meet(ctx context.Context, w *gitWork, out Outgoing) *Others {
	if x.fetch(ctx, w, out.Place, out.Branch) != nil {
		return nil
	}
	if others, err := x.others(ctx, out.Branch); err == nil && others.Count > 0 {
		return others
	}
	return nil
}

// unsent reads why Git did not send a branch.
func (e *Engine) unsent(p gitops.Push, said string, err error) *Refusal {
	refused, _, _ := p.Answer(said)
	if strings.Contains(refused, "(stale info)") {
		return &Refusal{Why: "taken", Said: p.Branch + ": " + refused}
	}
	u := &Refusal{}
	var told, remote []string
	failed, broken := false, false
	for line := range strings.SplitSeq(p.Plain(said), "\n") {
		line = strings.TrimRight(line[strings.LastIndex(line, "\r")+1:], " ") // Before that it told how far it was.
		switch words, theirs := strings.CutPrefix(line, "remote: "); {
		case needsLogin(line):
			return &Refusal{Why: "login", Said: line, Place: gitops.Place(p.Address)}
		case strings.HasPrefix(line, "error: failed to push some refs to "):
			failed = true
		case strings.HasPrefix(line, "fatal: "), strings.HasPrefix(line, "send-pack: "):
			broken = true
			told = append(told, line)
		case theirs:
			remote = append(remote, words)
			told = append(told, line)
		default:
			told = append(told, line)
		}
	}
	u.Said = strings.TrimSpace(strings.Join(told, "\n"))
	switch {
	case refused != "":
		u.Why, u.Said = "refused", strings.Join(append(remote, refused), "\n")
	case failed && !broken: // Then Git says no more of a hook that refused.
		u.Why = "hook"
	case u.Said == "" || errors.Is(err, sandbox.ErrStalled):
		u.Said = strings.TrimSpace(u.Said + "\n\n" + e.language().Error(err))
	}
	return u
}

// needsLogin tells whether Git says in a line that it could not log in, or that SSH does not know the place yet.
func needsLogin(line string) bool {
	for _, start := range []string{"fatal: Authentication failed", "fatal: could not read Username", "fatal: could not read Password", "Host key verification failed."} {
		if strings.HasPrefix(line, start) {
			return true
		}
	}
	return strings.Contains(line, "Permission denied (")
}

// StopPush ends the push under way in a folder, or takes away why the last one did not go through.
func (e *Engine) StopPush(folder string) error {
	index, err := indexOf(folder)
	if err != nil {
		return err
	}
	e.stopGit(index, pushing)
	e.git.forgetPush(index)
	e.FilesChanged(folder)
	return nil
}
