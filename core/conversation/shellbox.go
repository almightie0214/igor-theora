package conversation

import (
	"context"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

const boxed = 1 << 62 // marks a background command that runs in the sandbox

// executor runs tool calls on the host worker, except the shell commands that permit
// sends to the sandbox. A session runs its tool calls one at a time and asks permit
// before each, so the mark permit sets belongs to the call that follows.
type executor struct {
	*sandbox.Worker
	l     *live
	life  context.Context
	next  string // why the next shell command runs in the sandbox
	box   *sandbox.Worker
	dir   string
	notes map[uint64]string // background commands whose first output still owes the note
}

func boxNote(reason string) string {
	return "샌드박스에서 실행: " + reason + " · 쓰기는 저장소만, 네트워크·프로필 프로그램 없음"
}

// openBox starts the sandbox the first time a command needs it; it lasts the session.
func (x *executor) openBox() error {
	if x.box != nil {
		return nil
	}
	l := x.l
	l.settings.Lock()
	rules, err := l.loadRules()
	var denyRead, denyWrite []string
	if err == nil {
		denyRead, denyWrite, err = rules.SandboxPaths(l.c.Repo)
	}
	l.settings.Unlock()
	if err != nil {
		return err
	}
	parent := filepath.Join(l.Home, "sandbox")
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(parent, l.c.ID+"-")
	if err != nil {
		return err
	}
	env := sandbox.Env{State: filepath.Join(dir, "state"), Cache: filepath.Join(dir, "cache")}
	for _, d := range []string{env.State, env.Cache} {
		if err := os.Mkdir(d, 0700); err != nil {
			os.RemoveAll(dir)
			return err
		}
	}
	policy := sandbox.Policy{AllowWrite: []string{l.c.Repo, dir}, DenyRead: denyRead, DenyWrite: denyWrite}
	box, err := sandbox.Start(x.life, l.Worker, l.c.Repo, policy, env)
	if err != nil {
		os.RemoveAll(dir)
		return err
	}
	x.box, x.dir = box, dir
	return nil
}

// closeBox lets the sandbox unwind without holding up the session's end.
func (x *executor) closeBox() {
	if x.box == nil {
		return
	}
	box, dir := x.box, x.dir
	x.l.wg.Go(func() {
		box.Close()
		os.RemoveAll(dir)
	})
}

func (x *executor) take() string {
	reason := x.next
	x.next = ""
	return reason
}

func (x *executor) Run(ctx context.Context, c sandbox.Command) (sandbox.Result, error) {
	reason := x.take()
	if reason == "" {
		return x.Worker.Run(ctx, c)
	}
	res, err := x.box.Run(ctx, c)
	res.Note = boxNote(reason)
	return res, err
}

func (x *executor) Background(c sandbox.Command) (uint64, error) {
	reason := x.take()
	if reason == "" {
		return x.Worker.Background(c)
	}
	id, err := x.box.Background(c)
	if err != nil {
		return 0, err
	}
	x.notes[id|boxed] = reason
	return id | boxed, nil
}

func (x *executor) Output(id uint64) (sandbox.Result, bool, error) {
	if id&boxed == 0 {
		return x.Worker.Output(id)
	}
	res, done, err := x.box.Output(id &^ boxed)
	if reason, ok := x.notes[id]; ok {
		res.Note = boxNote(reason)
		delete(x.notes, id)
	}
	return res, done, err
}

func (x *executor) Stop(id uint64) error {
	if id&boxed == 0 {
		return x.Worker.Stop(id)
	}
	return x.box.Stop(id &^ boxed)
}

func (x *executor) Status(id uint64) (sandbox.Result, bool, error) {
	if id&boxed == 0 {
		return x.Worker.Status(id)
	}
	return x.box.Status(id &^ boxed)
}
