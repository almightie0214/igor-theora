package conversation

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

// keeping is what was kept of places outside the project right before a call that may change them. It lies with the backups
// of the turns and goes with the conversation. A repository is backed up like that of a turn, its files
// and refs, which leaves its branch and its index alone, and any other file is copied.
type keeping struct {
	names               []string // in the store
	repositories, files []string
	lines               []string // for the person and the assistant, how to have it back
}

func copiesDir(dir, name string) string { return filepath.Join(dir, "turns.git", "copies", name) }

// keepName finds the next free name. backups passes over it, for it is no number.
func (l *live) keepName(k *keeping) (string, error) {
	for n := 1; ; n++ {
		name := "b" + strconv.Itoa(n)
		_, turn := os.Lstat(turnPath(l.c.Dir, name))
		_, copies := os.Lstat(copiesDir(l.c.Dir, name))
		if errors.Is(turn, os.ErrNotExist) && errors.Is(copies, os.ErrNotExist) {
			k.names = append(k.names, name)
			return name, nil
		}
		if err := errors.Join(turn, copies); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
}

func (l *live) keepRepository(ctx context.Context, k *keeping, top string) error {
	protect, err := l.protectedPaths(top)
	if err != nil {
		return err
	}
	scope, err := snapshot.ScopeOf(ctx, top, protect...)
	if err != nil {
		return err
	}
	name, err := l.keepName(k)
	if err != nil {
		return err
	}
	c := l.c
	c.Folder = top
	if err := capture(ctx, c, name, scope, (*snapshot.Repo).CaptureTurn); err != nil {
		return err
	}
	k.repositories = append(k.repositories, top)
	k.lines = append(k.lines, lang.Say("실행 전 상태를 백업함: %s · 되살리기: git --git-dir=\"%s\" show \"refs/snapshots/%s:<파일>\" > \"<파일>\" · 브랜치와 커밋은 refs/turns/%s/",
		top, filepath.ToSlash(filepath.Join(l.c.Dir, "turns.git")), name, name))
	return nil
}

func (l *live) keepFile(k *keeping, path string) (err error) {
	from, info, err := fileio.OpenRegular(path)
	if err != nil {
		return err
	}
	defer from.Close()
	name, err := l.keepName(k)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, fileio.RemoveAll(copiesDir(l.c.Dir, name)))
		}
	}()
	// The archive takes no name with these.
	dest := filepath.Join(copiesDir(l.c.Dir, name), strings.NewReplacer(`\`, "_", ":", "_").Replace(filepath.Base(path)))
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	to, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(to, from)
	if err = errors.Join(err, to.Close()); err == nil && n != info.Size() {
		err = lang.Errorf("복사하는 동안 파일이 바뀜: %s", path)
	}
	if err != nil {
		return err
	}
	if now, err := diskState(path); err == nil {
		l.noteRecoverable(path, now)
	}
	k.files = append(k.files, path)
	if l.memoryAt(l.c, path) == "" { // The answer tells of a memory by itself.
		k.lines = append(k.lines, lang.Say("바꾸기 전 파일을 복사해 둠: %s → %s", path, dest))
	}
	return nil
}

// keepNamed keeps what a command names outside the project: the repository that it lies in, or the file. A folder in no
// repository is not kept, for it may hold anything.
func (l *live) keepNamed(ctx context.Context, k *keeping, p Pending) error {
	var errs []error
	for _, path := range l.named(p.Target+"\n"+p.Stdin, p.Dir) {
		dir, file := path, ""
		info, err := os.Lstat(path)
		if err == nil && !info.IsDir() {
			dir, file = filepath.Dir(path), path
		}
		if slices.ContainsFunc(k.repositories, func(top string) bool { return inside(top, dir) }) {
			continue
		}
		top, err := gitTop(dir)
		switch {
		case err != nil:
			errs = append(errs, err)
		case top != "" && !inside(top, l.c.Folder) && !inside(top, l.Profile): // One around either is not what the command is about.
			errs = append(errs, l.keepRepository(ctx, k, top))
		case file != "" && info.Mode().IsRegular():
			errs = append(errs, l.keepFile(k, file))
		}
	}
	return errors.Join(errs...)
}

// named finds the files and folders outside the project that a text names, each by its real path, and for one that is not
// there the folder that it would be in. A name that the shell has yet to fill in stands for the folder before it.
func (l *live) named(text, dir string) (found []string) {
	l.settings.Lock()
	rules, err := l.loadRules()
	l.settings.Unlock()
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	for word := range strings.FieldsFuncSeq(dir+"\n"+text, func(r rune) bool { return strings.ContainsRune(" \t\r\n\"'`;|&()<>=,", r) }) {
		if seen[word] || strings.Contains(word, "://") {
			continue
		}
		seen[word] = true
		path := l.spelled(word, dir)
		if fileio.NetworkPath(path) {
			continue
		}
		real, err := fileio.ResolveLinks(path)
		for ; err != nil && errors.Is(err, os.ErrNotExist) && filepath.Dir(path) != path; real, err = fileio.ResolveLinks(path) {
			path = filepath.Dir(path)
		}
		if err != nil || inside(folderOf(l.c), real) || slices.Contains(found, real) {
			continue
		}
		if rules.Decide(placeOf(l.c), "full", "read", real).Effect != "deny" {
			found = append(found, real)
		}
	}
	return found
}

// spelled gives the path that a word of a shell command stands for.
func (l *live) spelled(word, dir string) string {
	for _, home := range []string{"~", "$HOME", "${HOME}"} {
		if rest, ok := strings.CutPrefix(word, home); ok && (rest == "" || rest[0] == '/' || rest[0] == '\\') {
			word = filepath.ToSlash(l.Profile) + rest
		}
	}
	if i := strings.IndexAny(word, "*?[$"); i >= 0 {
		word = word[:strings.LastIndexAny(word[:i], `/\`)+1]
	}
	// Git Bash names a drive so.
	if runtime.GOOS == "windows" && len(word) > 1 && word[0] == '/' && (len(word) == 2 || word[2] == '/') {
		word = word[1:2] + ":/" + strings.TrimPrefix(word[2:], "/")
	}
	if word = filepath.FromSlash(word); filepath.IsAbs(word) || fileio.NetworkPath(word) {
		return filepath.Clean(word)
	}
	return filepath.Join(dir, word)
}

func (l *live) dropKept(ctx context.Context, k *keeping) error {
	var errs []error
	for _, name := range k.names {
		errs = append(errs, dropBackup(context.WithoutCancel(ctx), l.c.Dir, name), fileio.RemoveAll(copiesDir(l.c.Dir, name)))
	}
	for _, path := range k.files {
		delete(l.recovers, fileio.NormalizedPath(path))
	}
	return errors.Join(errs...)
}

func (l *live) tellKept(k *keeping) error {
	if len(k.lines) == 0 {
		return nil
	}
	return l.notice(l.c.ID, strings.Join(k.lines, "\n"), nil)
}
