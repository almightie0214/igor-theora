package taskloop

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

var (
	// ErrPullStale says that a folder is not as the person saw it.
	ErrPullStale = lang.Errorf("그사이 바뀌었습니다")
	// ErrPulled says that the project's folder has it all.
	ErrPulled = lang.Errorf("이미 가져왔습니다")
	// ErrPullLater says that the commit of the project's folder is not the one that the pull left.
	ErrPullLater = lang.Errorf("가져온 뒤 새 커밋이 생겨 되돌릴 수 없습니다")
	// ErrPullSent says that origin has the commits of the pull on the branch that they came to.
	ErrPullSent = lang.Errorf("이미 올린 커밋이라 되돌릴 수 없습니다")
)

// PullOverlap says that both sides changed the same lines. Nothing was pulled.
type PullOverlap struct{ Paths []string }

func (e PullOverlap) Error() string { return "overlap: " + strings.Join(e.Paths, ", ") }

// Pulled is the last pull of a conversation, with what takes it back.
type Pulled struct {
	At       time.Time
	Files    int    // that changed
	Unstaged bool   `json:",omitempty"` // what was staged there overlapped, and is not staged any more
	Name     string // of the refs that keep it
	Branch   string // the full name, or HEAD for none
	Was      string `json:",omitempty"` // what sameRef named before
	Staged   string // a commit of what was staged
	Update   localUpdate
}

// pullEnd is what is written down once the project's folder holds a pull. Without Pulled it is one that was taken back.
type pullEnd struct {
	Pulled *Pulled
	Branch string
	Same   string // what sameRef is to name, empty for nothing
	Drop   string // the name of the refs that nothing needs then
}

func (p Pull) record() string { return filepath.Join(p.store(), "turns", "pull.json") }

// Last is the pull that can be taken back, nil for none.
func (p Pull) Last() (*Pulled, error) { return readRecord[Pulled](p.record()) }

func readRecord[T any](path string) (*T, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	v := new(T)
	return v, json.Unmarshal(data, v)
}

// Left tells why the last pull cannot be taken back, as far as that is seen without comparing files.
func (p Pull) Left(ctx context.Context, last *Pulled) error {
	head, branch, err := checkoutHead(ctx, p.Into)
	if err != nil {
		return err
	}
	if name, on := strings.CutPrefix(last.Branch, "refs/heads/"); on && last.Update.Commit != last.Update.Base {
		// Another branch of origin may well have them: the one of the worktree.
		sent, err := userValue(ctx, p.Into, "for-each-ref", "--contains="+last.Update.Commit, "refs/remotes/origin/"+name)
		if err != nil {
			return err
		}
		if sent != "" {
			return ErrPullSent
		}
	}
	if head != last.Update.Commit || branch != last.Branch {
		return ErrPullLater
	}
	return nil
}

// hold has nobody else change the project's folder meanwhile. What a console that stopped left half done is undone first.
func (p Pull) hold(ctx context.Context, do func(*pulling) error) (err error) {
	release, err := fileio.LockFile(ctx, p.Lock, true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	x, err := p.open(ctx, filepath.Join(p.scratch(), "now"))
	if err != nil {
		return err
	}
	if err := x.resume(ctx); err != nil {
		return lang.Errorf("앞서 가져오다 멈춘 것을 되돌리지 못함 (%s): %w", p.Into, err)
	}
	defer func() {
		if _, open := os.Lstat(x.journal()); errors.Is(open, os.ErrNotExist) {
			err = errors.Join(err, fileio.RemoveAll(x.dir), removeEmpty(p.scratch()))
		}
	}()
	if x.same, err = lastAlike(ctx, x.git, snapshot.HeadStore(p.store(), x.format)); err != nil {
		return err
	}
	return do(x)
}

// Resume undoes what a console that stopped left half done.
func (p Pull) Resume(ctx context.Context) error {
	if _, err := os.Lstat(filepath.Join(p.scratch(), "now")); errors.Is(err, os.ErrNotExist) {
		return fileio.RemoveAll(p.scratch()) // It was only looking.
	}
	return p.hold(ctx, func(*pulling) error { return nil })
}

func (x *pulling) journal() string { return localFolder{scratch: x.dir}.journal() }
func (x *pulling) next() string    { return filepath.Join(x.dir, "next.json") }

func (x *pulling) resume(ctx context.Context) error {
	p, err := readRecord[localUpdate](x.journal())
	if err != nil || p == nil {
		return err
	}
	end, err := readRecord[pullEnd](x.next())
	if err != nil {
		return err
	}
	if end == nil {
		return os.ErrNotExist
	}
	told, err := x.told(end)
	if err != nil {
		return err
	}
	if told || p.Commit != p.Base && x.into.commit == p.Commit && x.into.branch == end.Branch {
		if err := x.settle(ctx, *p); err != nil {
			return err
		}
		return os.Remove(x.journal())
	}
	name := end.Drop
	if end.Pulled != nil {
		name = end.Pulled.Name
	}
	return x.folder(ctx, name, end.Branch, io.Discard).recover(ctx)
}

// told finds whether the record says already how a pull ended.
func (x *pulling) told(end *pullEnd) (bool, error) {
	last, err := x.Last()
	if last == nil || end.Pulled == nil {
		return last == nil && end.Pulled == nil, err
	}
	return last.At.Equal(end.Pulled.At), err
}

func (x *pulling) folder(ctx context.Context, name, branch string, progress io.Writer) localFolder {
	return localFolder{git: x.git, dir: x.Into, branch: branch, objects: x.repo, store: x.store(), ref: "refs/turns/" + name + "/files", scratch: x.dir,
		allowed: func() error { return nil }, progress: progress, settle: func(u localUpdate) error { return x.settle(context.WithoutCancel(ctx), u) }}
}

// settle may run again after it stopped halfway. The record goes first: it tells that the pull is through.
func (x *pulling) settle(ctx context.Context, u localUpdate) error {
	end, err := readRecord[pullEnd](x.next())
	if err != nil {
		return err
	}
	if end.Pulled != nil {
		end.Pulled.Update = u
		changed, err := x.git.run(ctx, x.store(), nil, "diff-tree", "-r", "-z", "--no-renames", "--name-only", u.Before, u.After)
		if err != nil {
			return err
		}
		end.Pulled.Files = strings.Count(string(changed), "\x00")
		if err := errors.Join(os.MkdirAll(filepath.Dir(x.record()), 0o700), jsonFile(x.record(), end.Pulled)); err != nil {
			return err
		}
	} else if err := os.Remove(x.record()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := x.alike(ctx, end.Same); err != nil {
		return err
	}
	if end.Drop == "" {
		return nil
	}
	return snapshot.DropTurn(ctx, x.store(), end.Drop)
}

// Do pulls what the person saw: sum is that of the plan. Of hooks it hears when one of the project's own failed.
func (p Pull) Do(ctx context.Context, sum string, hooks io.Writer) (done *Pulled, err error) {
	err = p.hold(ctx, func(x *pulling) error {
		plan, j, err := x.plan(ctx)
		switch {
		case err != nil:
			return err
		case sum != "" && plan.Sum != sum:
			return ErrPullStale
		case len(j.overlap) > 0:
			return PullOverlap{j.overlap}
		case plan.Nothing():
			return ErrPulled
		}
		if err := x.bring(ctx, j, hooks); err != nil {
			return err
		}
		done, err = p.Last()
		return err
	})
	return done, err
}

func (x *pulling) bring(ctx context.Context, j joined, hooks io.Writer) (err error) {
	commit := j.commit
	if commit == "" {
		if commit, err = x.joinCommits(ctx, j.tree); err != nil {
			return err
		}
	}
	last, err := x.Last()
	if err != nil {
		return err
	}
	next := Pulled{At: time.Now().UTC(), Name: "pull-1", Branch: x.into.branch, Was: x.same}
	end := pullEnd{Pulled: &next, Branch: next.Branch}
	if last != nil {
		end.Drop = last.Name
		if last.Name == next.Name {
			next.Name = "pull-2"
		}
	}
	if err := snapshot.DropTurn(ctx, x.store(), next.Name); err != nil { // One that failed may have left something.
		return err
	}
	defer func() {
		if _, open := os.Lstat(x.journal()); err != nil && errors.Is(open, os.ErrNotExist) {
			err = errors.Join(err, snapshot.DropTurn(context.WithoutCancel(ctx), x.store(), next.Name))
		}
	}()
	f := x.folder(ctx, next.Name, next.Branch, hooks)
	_, err = f.update(ctx, x.into.commit, commit, func(work string, b folderBackup) (m mergedFolder, err error) {
		if j, err = x.join(ctx, work); err != nil {
			return m, err
		}
		if len(j.overlap) > 0 {
			return m, PullOverlap{j.overlap}
		}
		index, kept, err := f.mergeIndex(ctx, x.into.commit, commit, b)
		if err != nil {
			return m, err
		}
		if next.Staged, err = x.git.commitTree(ctx, x.repo, b.index, "Theora: 스테이지", x.into.commit); err != nil {
			return m, err
		}
		next.Unstaged, end.Same = !kept, j.from
		for name, commit := range map[string]string{"staged": next.Staged, "same": j.from} {
			if err := x.keep(ctx, x.Dir, commit, "refs/turns/"+next.Name+"/"+name); err != nil {
				return m, err
			}
		}
		return mergedFolder{files: j.files, index: index}, jsonFile(x.next(), end)
	})
	return err
}

// joinCommits makes the commit that joins those of both folders, as the person's own Git would.
func (x *pulling) joinCommits(ctx context.Context, tree string) (string, error) {
	who, err := userIdentity(ctx, x.Into)
	if err != nil {
		return "", lang.Errorf("합치는 커밋에 쓸 Git 사용자 이름과 메일을 알 수 없습니다. 터미널에서 git config로 user.name과 user.email을 정한 뒤 다시 누르세요: %w", err)
	}
	from, into := side(x.from), side(x.into)
	message := "Merge branch '" + from.Branch + "'"
	if from.Detached {
		message = "Merge commit '" + from.Branch + "'"
	}
	if !into.Detached && into.Branch != "master" {
		message += " into " + into.Branch
	}
	g := x.git
	g.env = append(slices.Clone(g.env), who...)
	commit, err := g.commitTree(ctx, x.repo, tree, message, x.into.commit, x.from.commit)
	if err != nil {
		return "", err
	}
	const ref = "refs/heads/joined"
	if _, err := x.git.run(ctx, x.repo, nil, "update-ref", ref, commit); err != nil {
		return "", err
	}
	_, err = userGit(ctx, x.Into, nil, nil, "fetch", "--quiet", gitops.UploadPack(x.git.exe), "--no-write-fetch-head", "--no-tags", "--no-recurse-submodules", "--", x.repo, ref)
	return commit, err
}

// Undo takes the last pull back. What changed since in other files stays.
func (p Pull) Undo(ctx context.Context) error {
	return p.hold(ctx, func(x *pulling) error {
		last, err := x.Last()
		if err != nil {
			return err
		}
		if last == nil {
			return lang.Errorf("되돌릴 가져오기가 없습니다")
		}
		if err := x.Left(ctx, last); err != nil {
			return err
		}
		f := x.folder(ctx, last.Name+"/undo", last.Branch, io.Discard)
		b, err := f.capture(ctx)
		if err != nil {
			return err
		}
		u := localUpdate{Dir: x.Into, Base: last.Update.Commit, Commit: last.Update.Base, Before: b.raw, Index: b.index, Excludes: b.excludes}
		tree, changed, err := b.repo.Without(ctx, b.raw, last.Update.After, last.Update.Before)
		if err != nil {
			return err
		}
		if len(changed) > 0 {
			return lang.Errorf("가져온 뒤 다시 바뀐 파일이 있어 되돌릴 수 없습니다: %s", strings.Join(changed, ", "))
		}
		if u.After, err = x.git.commitTree(ctx, x.store(), tree, "Theora: 가져오기 전의 파일"); err != nil {
			return err
		}
		if u.NewIndex, err = x.staged(ctx, last, b.index); err != nil {
			return err
		}
		if err := jsonFile(x.next(), pullEnd{Branch: last.Branch, Same: last.Was, Drop: last.Name}); err != nil {
			return err
		}
		err = f.apply(ctx, u, b.repo)
		if _, changed := errors.AsType[snapshot.Changed](err); changed {
			return ErrPullStale
		}
		return err
	})
}

// staged is the index with what the pull changed as it was staged before.
func (x *pulling) staged(ctx context.Context, last *Pulled, now string) (string, error) {
	names, err := x.names(ctx, last.Update.Base, last.Update.Commit)
	if err != nil {
		return "", err
	}
	out, err := x.git.run(ctx, x.store(), nil, "diff-tree", "-r", "-z", "--no-renames", "--name-only", last.Update.Before, last.Update.After)
	if err != nil {
		return "", err
	}
	for name := range strings.SplitSeq(string(out), "\x00") {
		names[name] = true
	}
	delete(names, "")
	return x.with(ctx, now, last.Staged, slices.Sorted(maps.Keys(names)))
}
