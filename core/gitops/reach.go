package gitops

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// On Windows a path may lead to another computer. Git goes there as soon as it opens or only comes across a repository
// that names one, as the person: that computer then learns who asks and what the path says. So a model must not choose it.
// A command that Git runs on such a repository would do it whatever its options are, and does not start.

// barred is why Git is not started at all on a repository, not even to read it.
type barred struct{ error }

func (e barred) Unwrap() error { return e.error }

func leadsAway(file, path string) error {
	return barred{lang.Errorf("모델이 쓸 수 있던 파일 %s이 다른 컴퓨터의 폴더를 가리켜 Git을 부르지 않았습니다(%s). Git은 그 파일을 읽기만 해도 사용자의 계정으로 그 컴퓨터에 접속합니다. 살펴보고 그 파일을 지우거나 고치세요", file, path)}
}

// checkReach looks at what Git opens with the repository itself.
func (p *places) checkReach(ctx context.Context) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	var errs []error // Each is looked at: where one cannot be read, a command that only reads starts anyway.
	for _, found := range p.all {
		for _, file := range found.settings {
			errs = append(errs, p.checkOpened(ctx, file, 0))
		}
		objects, err := p.kept.follow(&place{}, found.common, "objects")
		if err == nil {
			err = p.checkLent(objects, 0)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

var openedWord = regexp.MustCompile(`(?i)include|worktree`)

// checkOpened looks at the settings that Git follows while it reads them. It reads each file by itself.
func (p *places) checkOpened(ctx context.Context, file string, depth int) error {
	text, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	own := p.own(file)
	if own && !includeWord.Match(text) || !openedWord.Match(text) || depth > 10 { // Git goes no deeper.
		return nil
	}
	out, err := p.git(ctx, "--git-dir="+os.DevNull, "config", "--file", file, "--no-includes", "--list", "-z")
	if err != nil {
		return err
	}
	var errs []error
	for line := range strings.SplitSeq(out, "\x00") {
		key, value, _ := strings.Cut(line, "\n")
		includes := setting{key: key}.includes()
		if !includes && (own || key != "core.worktree") {
			continue
		}
		to, err := p.leads(file, filepath.Dir(file), value)
		if err == nil && includes && to != "" {
			err = p.checkOpened(ctx, to, depth+1)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// leads gives where a path in a file of Git's leads from a folder, empty for nowhere on this computer.
func (p *places) leads(file, dir, path string) (string, error) {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, rest)
	}
	if fileio.Remote(dir, path) {
		if !p.own(file) {
			return "", leadsAway(file, path)
		}
		return "", nil
	}
	to, err := p.kept.follow(&place{}, dir, path)
	if errors.Is(err, fs.ErrNotExist) { // Git leaves out one that is not there.
		err = nil
	}
	return to, err
}

// checkLent looks at the stores that one borrows objects from, and at those that these borrow from.
func (p *places) checkLent(objects string, depth int) error {
	file, err := p.kept.follow(&place{}, objects, "info/alternates")
	if errors.Is(err, fs.ErrNotExist) || depth > 5 { // Git goes no deeper.
		return nil
	}
	if err != nil {
		return err
	}
	text, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var errs []error
	for line := range strings.Lines(string(text)) {
		path := strings.TrimSuffix(line, "\n")
		if strings.HasPrefix(path, `"`) {
			quoted, err := strconv.QuotedPrefix(path)
			if err == nil {
				quoted, err = strconv.Unquote(quoted)
			}
			if path = quoted; err != nil && !p.own(file) { // Only Git knows where it leads.
				errs = append(errs, leadsAway(file, line))
			}
		}
		if path == "" || line[0] == '#' {
			continue
		}
		to, err := p.leads(file, objects, path)
		if err == nil && to != "" {
			err = p.checkLent(to, depth+1)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// checkLinked looks at the links between the repository and its other checkouts, which Git follows to tell whether one is
// gone.
func (p *places) checkLinked() error {
	for _, found := range p.all {
		folder := filepath.Join(found.common, "worktrees")
		linked, _ := os.ReadDir(folder)
		for _, checkout := range linked {
			file, err := p.kept.follow(&place{}, filepath.Join(folder, checkout.Name()), "gitdir")
			if err == nil {
				file, err = p.kept.named(&place{}, filepath.Dir(file), file)
			}
			if err == nil {
				_, err = p.kept.named(&place{}, filepath.Dir(file), file)
			}
			if _, is := errors.AsType[barred](err); is { // Else it is gone, or its folder is.
				return err
			}
		}
	}
	return nil
}

// checkFolder looks at the other repositories in the folder. To know what they are, Git opens each that it comes across.
func (p *places) checkFolder(ctx context.Context) error {
	root, err := realPath(cmp.Or(p.work, p.top))
	if err != nil || runtime.GOOS != "windows" || !p.kept.opened(root) {
		return nil
	}
	inner, err := Inside(ctx, root, func(dir, name string) (string, error) {
		to, err := p.kept.follow(&place{}, dir, name)
		if err == nil && !p.kept.opened(to) {
			to = ""
		}
		return to, err
	})
	errs := []error{err}
	for _, dir := range inner {
		found := place{}
		folder, err := p.kept.gitFolder(&found, dir, ".git")
		if err == nil {
			err = p.kept.read(&found, folder)
		}
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err != nil { // What else Theora cannot read, Git cannot read either.
		if _, is := errors.AsType[barred](err); is {
			return err
		}
	}
	return ctx.Err()
}

// opened tells whether a model could write in a folder, or somewhere in it.
func (k keptFiles) opened(folder string) bool {
	name, _ := diskName(folder)
	for open := range k {
		if within(open, name) || within(name, open) {
			return true
		}
	}
	return false
}

// Inside lists the folders in another that have a Git folder or a link to one. It costs less than the status of the same
// folder. Git for Windows goes through junctions, and so does this when follow says where one leads, empty for nowhere.
func Inside(ctx context.Context, root string, follow func(dir, name string) (string, error)) ([]string, error) {
	w := walker{root: root, follow: follow, been: map[string]bool{}, room: make(chan struct{}, 7)}
	w.walk(ctx, root)
	w.all.Wait()
	return w.found, errors.Join(append(w.errs, ctx.Err())...)
}

type walker struct {
	root   string
	follow func(dir, name string) (string, error)
	room   chan struct{} // for those that walk beside the first
	all    sync.WaitGroup
	mu     sync.Mutex // guards the rest
	been   map[string]bool
	found  []string
	errs   []error
}

func (w *walker) failed(err error) {
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		w.mu.Lock()
		w.errs = append(w.errs, err)
		w.mu.Unlock()
	}
}

func (w *walker) walk(ctx context.Context, dir string) {
	entries, err := os.ReadDir(dir)
	w.failed(err)
	for _, d := range entries {
		if ctx.Err() != nil {
			return
		}
		path := filepath.Join(dir, d.Name())
		switch {
		case strings.EqualFold(d.Name(), ".git"):
			if dir != w.root {
				w.mu.Lock()
				w.found = append(w.found, dir)
				w.mu.Unlock()
			}
			continue
		case !d.IsDir():
			if path = w.through(dir, d); path == "" {
				continue
			}
		}
		select {
		case w.room <- struct{}{}:
			w.all.Go(func() {
				w.walk(ctx, path)
				<-w.room
			})
		default:
			w.walk(ctx, path)
		}
	}
}

// through gives where a junction leads that is to be walked too, empty for none.
func (w *walker) through(dir string, d fs.DirEntry) string {
	if w.follow == nil || d.Type().IsRegular() {
		return ""
	}
	is, err := fileio.IsJunction(dir, d)
	if err != nil || !is {
		w.failed(err)
		return ""
	}
	to, err := w.follow(dir, d.Name())
	if w.failed(err); err != nil || to == "" || within(w.root, to) && !strings.Contains(to, string(filepath.Separator)+".git") {
		return ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.been[to] {
		return ""
	}
	w.been[to] = true
	return to
}
