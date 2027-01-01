package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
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

// places are what a call may change that the backup of its turn does not hold, as far as Theora can keep it: checkouts
// outside the folder of the conversation, and single files there or in it. A folder in no repository may hold anything and is
// not kept.
type places struct{ repositories, files []string }

func (at places) none() bool { return len(at.repositories)+len(at.files) == 0 }

// maxKeptFile is the largest single file that is copied before a command that names it: it may only read it.
const maxKeptFile = 20 << 20

// keepable tells whether a file can be kept by itself. Going back removes one that is not there yet.
func keepable(path string) bool {
	info, err := os.Lstat(path)
	return absent(err) || err == nil && (info.Mode()&os.ModeSymlink != 0 || info.Mode().IsRegular() && info.Size() <= maxKeptFile)
}

// outside is what was kept in a turn of the checkouts that its calls may change.
type outside struct {
	seq   int
	repos map[string]*outsideRepo // by the top folder
}

type outsideRepo struct {
	name   string // of the backup made before the first of these calls
	turn   snapshot.Turn
	stored map[string]snapshot.File // what was there right before the last of them
	moved  bool                     // the person knows that its branches or commits changed
}

var errUnlisted = lang.Errorf("폴더 밖에서 바뀐 파일을 변경 목록에 적지 못함")

// outsidePath is where the turn of a name has what its files outside held before, next to its backup.
func outsidePath(dir, name string) string {
	return filepath.Join(dir, "turns.git", "turns", name+".outside.json")
}

// keepName finds the next free name for a checkout outside. backups passes over it, for it is no number.
func (l *live) keepName() (string, error) {
	for n := 1; ; n++ {
		name := "b" + strconv.Itoa(n)
		if _, err := os.Lstat(turnPath(l.c.Dir, name)); errors.Is(err, os.ErrNotExist) {
			return name, nil
		} else if err != nil {
			return "", err
		}
	}
}

// keep backs up what an allowed call may change, right before it may: the project for the turn, and what that leaves out.
func (l *live) keep(ctx context.Context, p Pending) error {
	if p.still || p.Action != "write" && p.Action != "shell" {
		return nil
	}
	if err := l.backupTurn(ctx); err != nil {
		return err
	}
	at := p.at
	at.files = append(slices.Clip(at.files), l.unheld(p)...)
	return l.keepPlaces(ctx, at)
}

// unheld finds the files of the project that a call changes and the backup of its turn does not hold: in a repository those
// in the folders that Git ignores, and without one what an agent changes by itself.
func (l *live) unheld(p Pending) (files []string) {
	paths := []string{p.place}
	if p.Action == "shell" {
		paths = l.named(p.Target+"\n"+p.Stdin, p.Dir, true)
	}
	holds := func(string) bool { return p.Action == "shell" || p.agent.ID == "" } // placesOf has what a command names.
	if !l.fileTurn {
		turn, err := readTurn(l.c.Dir, backup{name: strconv.Itoa(l.backedUp)})
		if err != nil {
			return nil // The person was told that the turn has no backup.
		}
		holds = func(path string) bool { return snapshot.Covers(turn.Excludes, displayPath(l.c.Folder, path)) }
	}
	for _, path := range paths {
		if inside(folderOf(l.c), path) && !holds(path) && keepable(path) {
			files = append(files, path)
		}
	}
	return files
}

// keepPlaces keeps them for a call. What the call changed of them is written down when it has ended. An agent asks once for
// all the files that it changes, so a call may come here more than once.
func (l *live) keepPlaces(ctx context.Context, at places) error {
	if at.none() {
		return nil
	}
	seq := l.humanTurn()
	if seq <= 0 {
		return lang.Errorf("백업할 턴을 찾을 수 없음")
	}
	if l.beyond.seq != seq {
		l.beyond = outside{seq: seq, repos: map[string]*outsideRepo{}}
	}
	for _, top := range at.repositories {
		if err := l.keepRepository(ctx, top); err != nil {
			return err
		}
	}
	was, err := l.keepSingle(at.files)
	if err != nil {
		return err
	}
	if err := l.noteOutside(func(files map[string]turnFile) {
		for path, f := range was { // Should the console end meanwhile, this is all that is known.
			if old, ok := files[path]; !ok || old.Left == nil || *old.Left != contentName(f) {
				files[path] = f
			}
		}
	}); err != nil {
		return err
	}
	for _, top := range at.repositories {
		if !slices.Contains(l.step.tops, top) {
			l.step.tops = append(l.step.tops, top)
		}
	}
	if l.step.was == nil {
		l.step.was = was
	}
	maps.Copy(l.step.was, was)
	return nil
}

// keepSingle reads what single files hold. Of a project without a repository Theora's own tools write that down already, so
// the other files in it go there too.
func (l *live) keepSingle(paths []string) (was map[string]turnFile, err error) {
	was = map[string]turnFile{}
	for _, path := range paths {
		if !l.fileTurn || !inside(folderOf(l.c), path) {
			if was[path], err = captureTurnFile(path); err != nil {
				return nil, err
			}
			continue
		}
		_, saved, err := saveTurnFile(l.ownFiles(), path)
		if err != nil {
			return nil, err
		}
		if saved {
			l.step.own = append(l.step.own, path)
		}
	}
	return was, nil
}

// ownFiles is where the turn at work has what single files of the project held.
func (l *live) ownFiles() string { return fileTurnPath(l.c.Dir, strconv.Itoa(l.backedUp)) }

// settleOwn forgets the files of the project that a call left as they were.
func (l *live) settleOwn(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	files := map[string]turnFile{}
	if _, err := fileio.ReadJSON(l.ownFiles(), &files, false); err != nil {
		return err
	}
	for _, path := range paths {
		if now, err := captureTurnFile(path); err == nil && contentName(now) == contentName(files[path]) {
			delete(files, path)
		}
	}
	return writeFiles(l.ownFiles(), files)
}

// writeFiles writes down what single files held, or removes the record of none.
func writeFiles(path string, files map[string]turnFile) error {
	if len(files) == 0 {
		return os.Remove(path)
	}
	data, err := json.Marshal(files)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return fileio.WriteFile(path, data, 0600)
}

// keepRepository backs a checkout up like that of a turn, its files and refs, before the first call of the turn that may
// change it, and before the others what its files hold by then: somebody else may be at work in it.
func (l *live) keepRepository(ctx context.Context, top string) error {
	kept := l.beyond.repos[top]
	if kept == nil {
		name, err := l.keepName()
		if err != nil {
			return err
		}
		protect, err := l.protectedPaths(top)
		if err != nil {
			return err
		}
		scope, err := snapshot.ScopeOf(ctx, top, protect...)
		if err != nil {
			return err
		}
		c := l.c
		c.Folder = top
		if err := capture(ctx, c, name, scope, (*snapshot.Repo).CaptureTurn); err != nil {
			return err
		}
		kept = &outsideRepo{name: name}
		if kept.turn, err = readTurn(l.c.Dir, backup{name: name}); err != nil {
			return err
		}
		if kept.stored, err = snapshot.SavedFiles(ctx, l.turnStore(), kept.turn.Tree); err == nil {
			l.beyond.repos[top] = kept
		}
		return err
	}
	r, now, err := l.scanOutside(ctx, top, kept.name)
	if err != nil || maps.Equal(now, kept.stored) {
		return err
	}
	tree, err := r.Snapshot(ctx)
	if err != nil {
		return err
	}
	kept.stored, err = snapshot.SavedFiles(ctx, l.turnStore(), tree)
	return err
}

func (l *live) turnStore() string { return filepath.Join(l.c.Dir, "turns.git") }

func (l *live) scanOutside(ctx context.Context, top, name string) (*snapshot.Repo, map[string]snapshot.File, error) {
	protect, err := l.protectedPaths(top)
	if err != nil {
		return nil, nil, err
	}
	scope, err := snapshot.ScopeOf(ctx, top, protect...)
	if err != nil {
		return nil, nil, err
	}
	r, err := snapshot.Open(ctx, top, l.turnStore(), "refs/snapshots/"+name, scope.Excludes)
	if err != nil {
		return nil, nil, err
	}
	r.Project(slices.Values(scope.Tracked))
	cache, _ := l.stats.LoadOrStore(top, &snapshot.StatCache{})
	files, err := r.WorkFiles(ctx, cache.(*snapshot.StatCache))
	return r, files, err
}

// noteOutside changes what is written down of the turn.
func (l *live) noteOutside(change func(files map[string]turnFile)) error {
	path := outsidePath(l.c.Dir, strconv.Itoa(l.beyond.seq))
	files := map[string]turnFile{}
	if _, err := fileio.ReadJSON(path, &files, false); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	before := len(files)
	change(files)
	if before+len(files) == 0 {
		return nil
	}
	return writeFiles(path, files)
}

// settleOutside writes down what a call that has ended changed outside, so that the person sees it among the changes of the
// turn and can have it back. Of a command that goes on by itself nobody knows when it changes what: the person is told where
// the backup is.
func (l *live) settleOutside(ctx context.Context, step *Step) {
	if step.Job != 0 {
		for _, top := range step.tops {
			l.tellKept(top, "")
		}
		return
	}
	if err := l.settleOwn(step.own); err != nil {
		l.Report(errUnlisted, err)
	}
	if len(step.tops)+len(step.was) == 0 {
		return
	}
	ctx = context.WithoutCancel(ctx) // A call that was stopped may have changed some too.
	changed := map[string]turnFile{}
	for _, top := range step.tops {
		if err := l.changedIn(ctx, top, changed); err != nil {
			l.tellKept(top, errUnlisted.Error()+": "+err.Error())
		}
	}
	for path := range step.was {
		now, err := captureTurnFile(path)
		if err != nil {
			l.Report(errUnlisted, err)
			continue
		}
		f := step.was[path]
		f.Left = new(contentName(now))
		changed[path] = f
	}
	if err := l.noteOutside(func(files map[string]turnFile) { noteChanged(files, changed) }); err != nil {
		l.Report(errUnlisted, err)
	}
	for _, top := range step.tops {
		l.FilesChanged(top)
	}
}

// noteChanged adds what a call changed to what the turn changed before. What the file held before the turn stays known only
// while nobody else changed it in between: going back would take that away too.
func noteChanged(files, changed map[string]turnFile) {
	for path, f := range changed {
		old, ok := files[path]
		if *f.Left == contentName(f) { // The call left it as it was.
			if ok && old.Left == nil {
				delete(files, path)
			}
			continue
		}
		if ok && old.Left != nil && *old.Left == contentName(f) {
			old.Left = f.Left
			f = old
		}
		files[path] = f
	}
}

// changedIn adds the files of a checkout that differ from what was there right before the call.
func (l *live) changedIn(ctx context.Context, top string, changed map[string]turnFile) error {
	kept := l.beyond.repos[top]
	r, now, err := l.scanOutside(ctx, top, kept.name)
	if err != nil {
		return err
	}
	for name := range maps.Keys(kept.stored) {
		if f := kept.stored[name]; now[name] != f && !(now[name] == snapshot.File{} && r.Excluded(name)) {
			changed[filepath.Join(top, filepath.FromSlash(name))] = storedFile(f, now[name])
		}
	}
	for name, f := range now {
		if _, was := kept.stored[name]; !was {
			changed[filepath.Join(top, filepath.FromSlash(name))] = storedFile(snapshot.File{}, f)
		}
	}
	if kept.moved {
		return nil
	}
	moves, err := r.TurnMoves(ctx, kept.name, kept.turn)
	if err == nil && moves.Moved {
		kept.moved = true
		l.tellKept(top, lang.Say("%s의 브랜치나 커밋이 바뀌었습니다. 되돌리기는 파일만 되돌립니다.", top))
	}
	return err
}

// storedFile is a file by what the store holds of it, and what it was left as.
func storedFile(was, left snapshot.File) turnFile {
	name := ""
	if left.ID != "" {
		name = contentID(state{mode: left.Mode, id: left.ID})
	}
	f := turnFile{Blob: was.ID, Mode: filePerm(was.Mode), Missing: was.ID == "", Left: &name}
	if was.Mode == linkMode {
		f.Mode = os.ModeSymlink
	}
	return f
}

// tellKept says where the backup of a checkout is, when going back does not reach what changed there.
func (l *live) tellKept(top, why string) {
	name := l.beyond.repos[top].name
	line := lang.Say("실행 전 상태를 백업함: %s · 되살리기: git --git-dir=\"%s\" show \"refs/snapshots/%s:<파일>\" > \"<파일>\" · 브랜치와 커밋은 refs/turns/%s/",
		top, filepath.ToSlash(l.turnStore()), name, name)
	if why != "" {
		line = why + "\n" + line
	}
	if err := l.notice(l.c.ID, line, nil); err != nil {
		l.Report(lang.Errorf("백업한 곳을 대화에 남기지 못함"), err)
	}
}

// placesOf finds what a command names that the backup of its turn does not hold: the repository that it lies in, or the
// file. In a sandbox only the repositories can change that it may write to. whole says that the project is backed up, whatever
// the command changes there.
func (l *live) placesOf(p Pending, plan shellPlan, scope writeScope, whole bool) (at places) {
	writable := func(top string) bool {
		return plan.free() || slices.ContainsFunc(scope.Write, func(root string) bool { return fileio.NormalizedPath(root) == fileio.NormalizedPath(top) })
	}
	for _, path := range l.named(p.Target+"\n"+p.Stdin, plan.dir, !whole) {
		dir, file := path, ""
		info, err := os.Lstat(path)
		if err == nil && !info.IsDir() {
			dir, file = filepath.Dir(path), path
		}
		if slices.ContainsFunc(at.repositories, func(top string) bool { return inside(top, dir) }) {
			continue
		}
		top, err := gitTop(dir)
		switch {
		case err != nil: // It cannot be promised, and the judge hears nothing of it.
		case top != "" && !inside(top, l.c.Folder) && !inside(top, l.Profile): // One around either is not what the command is about.
			if writable(top) {
				at.repositories = append(at.repositories, top)
			}
		case file != "" && (plan.free() || !whole) && keepable(file):
			at.files = append(at.files, file)
		}
	}
	return at
}

// named finds the files and folders that a text names outside the folder of the conversation, or also in it, each by its
// real path, and for one that is not there the folder that it would be in. A name that the shell has yet to fill in stands for
// the folder before it.
func (l *live) named(text, dir string, own bool) (found []string) {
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
		if real = onDisk(real); err != nil || !own && inside(folderOf(l.c), real) || slices.Contains(found, real) {
			continue
		}
		if rules.Decide(placeOf(l.c), "full", "read", real).Effect != "deny" {
			found = append(found, real)
		}
	}
	return found
}

// onDisk spells what there is of a path as the disk does, so that a record has each file under one name.
func onDisk(path string) string {
	if real := physical(path); real != "" {
		return real
	}
	if parent := filepath.Dir(path); parent != path {
		return filepath.Join(onDisk(parent), filepath.Base(path))
	}
	return path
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
