package conversation

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

// FileStage says that something of a file is staged: all it holds now, or less.
type FileStage struct {
	All  bool   `json:"all"`
	Blob string `json:"blob"` // another one as soon as more or less of it is
}

// NextCommit is what a commit would hold now: what is staged, or without any of it all changes of the project.
type NextCommit struct {
	Branch string `json:"branch"` // the start of the commit's id when Detached: it is on none
	// Detached says that no branch will name the commit.
	Detached bool `json:"detached,omitempty"`
	Files    int  `json:"files"`
	Staged   int  `json:"staged"`
	// Sum names what it would hold. It is another one as soon as that changes.
	Sum string `json:"sum"`
	// Apart are folders that no commit takes: each is a repository of its own.
	Apart []string `json:"apart,omitempty"`
	// Push is what is committed and not sent yet, nil without any.
	Push *Outgoing `json:"push,omitempty"`
	GitState
}

// stage is what git status tells of the next commit.
type stage struct {
	last, branch string
	detached     bool
	files        map[string]stagedFile // by their names from the top
	conflicts    []string
}

type stagedFile struct {
	indexEntry
	all bool // it is the same on the disk
}

func (x projectIndex) stage(ctx context.Context) (stage, error) {
	s := stage{files: map[string]stagedFile{}}
	out, err := readProjectGit(ctx, x.top, nil, "status", "--porcelain=v2", "--branch", "-z", "--no-renames", "--untracked-files=no", "--ignore-submodules=dirty")
	for line := range strings.SplitSeq(string(out), "\x00") {
		if name, ok := strings.CutPrefix(line, "# branch.head "); ok {
			s.branch = name
		} else if id, ok := strings.CutPrefix(line, "# branch.oid "); ok {
			s.last = id
		} else if f := strings.SplitN(line, " ", 9); f[0] == "1" && len(f) == 9 && f[1][0] != '.' {
			s.files[f[8]] = stagedFile{indexEntry{given(f[4]), given(f[7])}, f[1][1] == '.'}
		} else if f := strings.SplitN(line, " ", 11); f[0] == "u" && len(f) == 11 {
			s.conflicts = append(s.conflicts, f[10])
		}
	}
	if s.branch == "(detached)" && len(s.last) > 12 {
		s.branch, s.detached = s.last[:12], true
	}
	return s, err
}

// next tells what a commit would hold: files are the ones of the project that changed since the last.
func (s stage) next(files []ChangedFile) NextCommit {
	n := NextCommit{Branch: s.branch, Detached: s.detached, Staged: len(s.files), Files: len(files)}
	parts := []string{s.last}
	if n.Staged == 0 {
		for _, f := range files {
			parts = append(parts, f.Path, f.Sum)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s.files)) {
		parts = append(parts, name, s.files[name].Mode, s.files[name].Blob)
	}
	n.Sum = sumOf(parts...)
	return n
}

// Uncommitted lists what a project changed since its last commit, the files as they are now or as they are staged, and
// tells what the next commit would hold.
func (e *Engine) Uncommitted(ctx context.Context, id, between string) ([]ChangedFile, NextCommit, error) {
	d, err := e.difference(ctx, id, between)
	if err != nil {
		return nil, NextCommit{}, err
	}
	work := d.(*gitChanges)
	files, err := work.files(ctx)
	if err != nil {
		return nil, NextCommit{}, err
	}
	index, err := openIndex(work.dir)
	if err != nil {
		return nil, NextCommit{}, err
	}
	s, err := index.stage(ctx)
	next := s.next(files)
	next.Apart = work.apart
	if between == "staged" && next.Staged == 0 {
		next.Files = 0
	}
	for i, f := range files {
		if on, ok := s.files[index.name(f.Path)]; ok {
			files[i].Staged = &FileStage{on.all, on.Blob}
		}
	}
	next.GitState = e.git.state(index)
	if err == nil {
		if next.Push, err = index.outgoing(ctx, s); next.Push != nil {
			next.Push.Unsent = e.git.unsent(index, next.Push.Branch)
		}
	}
	return files, next, err
}

// Staging puts a file or one hunk of it into the next commit, or takes it out.
type Staging struct {
	Range string `json:"range"` // work or staged
	Path  string `json:"path"`
	Hunk  *int   `json:"hunk"` // without it all of the file
	Sum   string `json:"sum"`  // of the file, as the screen shows it
	On    bool   `json:"on"`
}

func (e *Engine) Stage(ctx context.Context, id string, s Staging) error {
	if s.Range != "work" && s.Range != "staged" {
		return lang.Errorf("커밋 안 한 변경만 스테이지에 올릴 수 있습니다")
	}
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	compared, err := e.difference(ctx, id, s.Range)
	if err != nil {
		return err
	}
	d := compared.(*gitChanges)
	index, err := openIndex(d.dir)
	if err != nil {
		return err
	}
	e.projects.Lock()
	defer e.projects.Unlock()
	if err := e.git.free(index); err != nil {
		return err
	}
	list, err := d.entries(ctx, s.Path)
	if err != nil {
		return err
	}
	if len(list) != 1 || list[0].Sum != s.Sum {
		return ErrStale
	}
	if err := s.do(ctx, d, index, list[0]); err != nil {
		return err
	}
	e.FilesChanged(c.Folder)
	return nil
}

func (s Staging) do(ctx context.Context, d *gitChanges, index projectIndex, f gitEntry) error {
	last := indexEntry{given(f.mode[0]), given(f.blob[0])}
	switch {
	case s.Hunk != nil && f.Kind == "" && f.Added != nil:
		lines, err := d.linesOf(ctx, f)
		if err != nil {
			return err
		}
		return index.putHunk(ctx, lines, last, *s.Hunk, s.On)
	case !s.On:
		return index.put(ctx, s.Path, last)
	}
	if _, err := index.entry(ctx, s.Path); errors.Is(err, errConflict) {
		if err := settled(diskPath(d.dir, s.Path)); err != nil {
			return err
		}
	}
	return index.add(ctx, f)
}

// add stages files as they are on the disk, also what is gone. Of a submodule it takes the commit in use there. git add
// would take repositories in the folder too, and run what their settings name.
func (x projectIndex) add(ctx context.Context, files ...gitEntry) error {
	var there, gone bytes.Buffer
	for _, f := range files {
		names := &there
		if f.Kind == "gone" || f.now.missing {
			names = &gone // Its folder may be a link now, which --remove does not pass.
		}
		names.WriteString(x.name(f.Path) + "\x00")
	}
	_, err := x.git(ctx, &there, "update-index", "--add", "--remove", "--replace", "-z", "--stdin")
	if err == nil {
		_, err = x.git(ctx, &gone, "update-index", "--force-remove", "-z", "--stdin")
	}
	return err
}

// settled refuses a file that still has the marks which Git leaves around both sides of a conflict.
func settled(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if bytes.HasPrefix(data, []byte("<<<<<<< ")) || bytes.Contains(data, []byte("\n<<<<<<< ")) {
		return errConflict
	}
	return err
}
