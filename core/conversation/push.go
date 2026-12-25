package conversation

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

const (
	pushStall = 5 * time.Minute // without a byte read or written by Git or the hooks
	// theirs is where Git keeps what it knows of the branches of origin.
	theirs = "refs/remotes/origin/"
)

// Outgoing is what a push of the branch in use would send, as far as this computer knows what origin has.
type Outgoing struct {
	Place  string `json:"place"` // as a person names it, such as github.com/almond-lab/demo-kit
	Branch string `json:"branch"`
	New    bool   `json:"new,omitempty"` // origin has no such branch
	Count  int    `json:"count"`         // of the commits
	Commit string `json:"commit"`        // the last one
	// Commits are the latest of them, only where the push itself is shown.
	Commits []Commit `json:"commits,omitempty"`
	// Unsent is why the last push of the branch did not go through. Once the person sent it in another way there is no more
	// to tell.
	Unsent *Unsent `json:"unsent,omitempty"`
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
	address, err := readProjectGit(ctx, x.top, nil, "remote", "get-url", "--push", "origin")
	if _, none := errors.AsType[*exec.ExitError](err); none {
		return nil, ctx.Err()
	}
	out.Place = gitops.Place(strings.TrimSpace(string(address)))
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
	log, err := readProjectGit(ctx, index.top, nil, append([]string{"log", "-z", "--max-count=20", "--no-show-signature", commitLines}, out.span()...)...)
	out.Commits, out.Unsent = readCommits(log), e.git.unsent(index, out.Branch)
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
	dir, err := fileio.ResolveLinks(folder)
	if err != nil {
		return projectIndex{}, err
	}
	return openIndex(dir)
}

// PushWish asks to send the branch of a folder with what the screen shows of it.
type PushWish struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	Commit string `json:"commit"`
}

// PushEnd is how a push went. When it was neither sent nor stopped, Unsent tells why.
type PushEnd struct {
	Sent    bool `json:"sent,omitempty"`
	Stopped bool `json:"stopped,omitempty"`
}

// Unsent is why the last push of a branch did not go through.
type Unsent struct {
	branch string
	// Why is one of: taken, as another commit has the name of the new branch at origin; login; hook; refused, by origin.
	// It is empty when only Said tells.
	Why  string `json:"why,omitempty"`
	Said string `json:"said"` // by Git, its hooks or origin
}

// Push sends the branch of a folder to origin, as the person's own Git would: with their login and hooks. What is committed
// meanwhile stays for the next one. It goes on when the one who asked no longer waits.
func (e *Engine) Push(ctx context.Context, wish PushWish) (PushEnd, error) {
	index, err := indexOf(wish.Repo)
	if err != nil {
		return PushEnd{}, err
	}
	var end PushEnd
	err = e.carryOut(ctx, index, wish.Repo, pushing, func(life context.Context, w *gitWork) (gitFailure, error) {
		out, err := index.now(life)
		if err == nil && (out == nil || out.Branch != wish.Branch || out.Commit != wish.Commit) {
			err = ErrStale
		}
		if errors.Is(err, ErrStale) {
			return gitFailure{}, err
		}
		var failed gitFailure
		if err != nil {
			failed.push = &Unsent{Said: e.language().Error(err)}
		} else {
			failed.push = e.pushOut(life, index, w, *out)
		}
		if life.Err() != nil {
			end = PushEnd{Stopped: true}
			return gitFailure{}, nil
		}
		if failed.push != nil {
			failed.push.branch = wish.Branch
		}
		end = PushEnd{Sent: failed.push == nil}
		return failed, nil
	})
	if err != nil {
		return PushEnd{}, err
	}
	return end, nil
}

func (e *Engine) pushOut(ctx context.Context, x projectIndex, w *gitWork, out Outgoing) *Unsent {
	address, err := gitops.PushAddress(ctx, x.top)
	if err != nil {
		return &Unsent{Said: e.language().Error(err)}
	}
	p := gitops.Push{Address: address, Commit: out.Commit, Branch: out.Branch, Asked: true}
	if out.New {
		p.Was = new("") // Another computer may have sent one of the same name.
	}
	cmd, err := p.Command(ctx, x.top)
	if err != nil {
		return &Unsent{Said: e.language().Error(err)}
	}
	cmd.Stdout, cmd.Stderr = w, w
	done, err := sandbox.StartManaged(ctx, cmd, pushStall, nil, hookTidy)
	if err != nil {
		return &Unsent{Said: e.language().Error(err)}
	}
	exit := <-done
	if err = errors.Join(exit.Err, exit.Cleanup); err == nil {
		return nil
	}
	return e.unsent(p, w.said(), err)
}

// unsent reads why Git did not send a branch.
func (e *Engine) unsent(p gitops.Push, said string, err error) *Unsent {
	refused, _, _ := p.Answer(said)
	if strings.Contains(refused, "(stale info)") {
		return &Unsent{Why: "taken", Said: p.Branch + ": " + refused}
	}
	u := &Unsent{}
	var told, remote []string
	failed, broken := false, false
	for line := range strings.SplitSeq(p.Plain(said), "\n") {
		line = strings.TrimRight(line[strings.LastIndex(line, "\r")+1:], " ") // Before that it told how far it was.
		switch words, theirs := strings.CutPrefix(line, "remote: "); {
		case needsLogin(line):
			return &Unsent{Why: "login", Said: line}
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
