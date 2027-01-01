package conversation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

// Undo is a change that a person took back and can bring again. Without a path it is a copy of the whole project, made
// right before it was put back to the start of a turn, or before another copy was brought back.
type Undo struct {
	N    int    `json:"n"`
	At   string `json:"at"`
	Path string `json:"path,omitempty"`
	Line int    `json:"line,omitzero"` // where the hunk was; 0 is all of the file
	Turn int    `json:"turn,omitzero"` // 0 for a copy made before another came back
}

// undoFile is what a file held before a change was taken back. It follows the Undo in its file, on a line of its own,
// so that a list reads only the first.
type undoFile struct {
	File turnFile `json:"file"`
	Left string   `json:"left"` // names what the file held right after
	// Staged is what was staged of it, where that changed too, and LeftStaged what was right after.
	Staged     *indexEntry `json:"staged,omitempty"`
	LeftStaged indexEntry  `json:"left_staged,omitzero"`
}

// maxUndos is how many times a person took something back are kept of a conversation. A commit that was stopped is one of
// them, however many files it leaves.
const maxUndos = 30

// ErrChangedSinceUndo says that bringing a change back would lose a later one.
var ErrChangedSinceUndo = lang.Errorf("되돌린 뒤에 파일이 또 바뀌어 되살리지 않았습니다")

// undoPath stands with the backups of the turns: models may not write there, and they go into the archive.
func undoPath(dir string, n int) string {
	return filepath.Join(dir, "turns.git", "undo", strconv.Itoa(n)+".json")
}

// contentName tells what a file holds.
func contentName(f turnFile) string { return contentID(savedState(f)) }

func contentID(s state) string {
	switch {
	case s.missing:
		return ""
	case s.mode == linkMode:
		return "link " + s.id
	}
	return s.id
}

func undoNumbers(dir string) ([]int, error) {
	entries, err := os.ReadDir(filepath.Dir(undoPath(dir, 0)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var list []int
	for _, e := range entries {
		if n, err := strconv.Atoi(strings.TrimSuffix(e.Name(), ".json")); err == nil {
			list = append(list, n)
		}
	}
	slices.Sort(list)
	return list, err
}

func nextUndo(dir string) (int, error) {
	list, err := undoNumbers(dir)
	if len(list) == 0 {
		return 1, err
	}
	return list[len(list)-1] + 1, err
}

// saveUndo writes an undoFile, or the undoTurn of a copy, under its number or the next one.
func saveUndo(dir string, u Undo, record any) (int, error) {
	if u.N == 0 {
		var err error
		if u.N, err = nextUndo(dir); err != nil {
			return 0, err
		}
	}
	head, err := json.Marshal(u)
	if err != nil {
		return 0, err
	}
	body, err := json.Marshal(record)
	if err != nil {
		return 0, err
	}
	path := undoPath(dir, u.N)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return 0, err
	}
	return u.N, fileio.WriteFile(path, bytes.Join([][]byte{head, body}, []byte("\n")), 0600)
}

// keepChanged writes down what the person's changes were before hooks that were stopped, where these left something else:
// some put aside what is not staged while they work. It tells which.
func (e *Engine) keepChanged(ctx context.Context, c store.Conversation, folder string, files []gitEntry) (string, error) {
	var kept, lost []string
	at := undoTime()
	for _, f := range files {
		path := diskPath(folder, f.Path)
		now, err := diskState(path)
		if err != nil {
			return "", err
		}
		if now.holds(f.now) {
			continue
		}
		if !f.now.held && !f.now.missing {
			lost = append(lost, f.Path)
			continue
		}
		left, err := captureTurnFile(path)
		if err != nil {
			return "", err
		}
		was := turnFile{Data: f.now.data, Mode: filePerm(f.now.mode), Missing: f.now.missing}
		if f.now.mode == linkMode {
			was = turnFile{Link: string(f.now.data)}
		}
		if _, err := saveUndo(c.Dir, Undo{At: at, Path: f.Path}, undoFile{File: was, Left: contentName(left)}); err != nil {
			return "", err
		}
		kept = append(kept, f.Path)
	}
	var said []string
	if len(kept) > 0 {
		e.dropUndos(ctx, c)
		said = append(said, lang.Say("훅을 멈춘 뒤 내용이 달라진 파일이 있습니다. 커밋하기 전 내용은 변경 메뉴의 ‘되돌린 것’에서 되살릴 수 있습니다.\n%s", strings.Join(kept, "\n")))
	}
	if len(lost) > 0 {
		said = append(said, lang.Say("훅을 멈춘 뒤 내용이 달라졌고, 커밋하기 전 내용은 남기지 못한 파일이 있습니다. 확인하세요.\n%s", strings.Join(lost, "\n")))
	}
	return strings.Join(said, "\n\n"), nil
}

func undoTime() string { return time.Now().UTC().Format(time.RFC3339) }

// dropUndos keeps those of the last times.
func (e *Engine) dropUndos(ctx context.Context, c store.Conversation) {
	list, err := readUndos(c.Dir)
	times := 0
	for i, u := range list {
		if i == 0 || u.Path == "" || u.At != list[i-1].At {
			times++
		}
		if times <= maxUndos {
			continue
		}
		_, kept, readErr := readCopy(c.Dir, u.N)
		err = errors.Join(err, readErr, dropUndo(ctx, c.Dir, u, kept, false))
	}
	if err != nil {
		e.Report(lang.Errorf("오래된 되돌리기 기록을 지우지 못함"), err)
	}
}

// dropUndo deletes a record. A copy goes with the one that it was made before, unless it came back: the copy made then
// tells by it what changed since.
func dropUndo(ctx context.Context, dir string, u Undo, kept undoTurn, back bool) error {
	err := os.Remove(undoPath(dir, u.N))
	if u.Path != "" {
		return err
	}
	if !back {
		err = errors.Join(err, dropBackup(ctx, dir, copyName(u.N)))
	}
	for _, b := range kept.left() {
		if b.seq == 0 {
			err = errors.Join(err, dropBackup(ctx, dir, b.name))
		}
	}
	return err
}

// Undos lists what a person took back in a conversation, the last first.
func (e *Engine) Undos(id string) ([]Undo, error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return nil, err
	}
	return readUndos(c.Dir)
}

func readUndos(dir string) ([]Undo, error) {
	numbers, err := undoNumbers(dir)
	list := make([]Undo, 0, len(numbers))
	for _, n := range slices.Backward(numbers) {
		f, openErr := os.Open(undoPath(dir, n))
		if errors.Is(openErr, os.ErrNotExist) {
			continue // Another screen brought it back.
		}
		if openErr != nil {
			return nil, openErr
		}
		u := Undo{N: n}
		err = errors.Join(err, json.NewDecoder(f).Decode(&u), f.Close())
		list = append(list, u)
	}
	return list, err
}

// readUndo gives a record and what it holds: an undoFile, or an undoTurn when it has no path.
func readUndo(dir string, n int) (u Undo, body []byte, err error) {
	data, err := fileio.ReadFile(undoPath(dir, n))
	if err != nil {
		return u, nil, err
	}
	head, body, _ := bytes.Cut(data, []byte("\n"))
	return u, body, json.Unmarshal(head, &u)
}

func readCopy(dir string, n int) (u Undo, kept undoTurn, err error) {
	u, body, err := readUndo(dir, n)
	if err == nil && u.Path == "" {
		err = json.Unmarshal(body, &kept)
	}
	return u, kept, err
}

// Undo brings back what a person took back, unless it changed since. Of a copy sure brings it back all the same: what the
// project holds now is kept too.
func (e *Engine) Undo(ctx context.Context, id string, n int, sure bool) error {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	u, kept, err := readCopy(c.Dir, n)
	if err != nil {
		return err
	}
	if u.Path == "" {
		return e.bringCopyBack(ctx, c, u, kept, sure)
	}
	if err := e.bringBack(ctx, c, n); err != nil {
		return err
	}
	e.changedFiles(ctx, c)
	return nil
}

func (e *Engine) bringCopyBack(ctx context.Context, c store.Conversation, u Undo, kept undoTurn, sure bool) error {
	list, err := backupsNamed(c.Dir, copyName(u.N))
	if err != nil {
		return err
	}
	if !sure {
		since, err := e.changedSince(ctx, c, kept)
		if err != nil {
			return err
		}
		if len(since.Files) > 0 || since.Moved {
			return ErrChangedSinceUndo
		}
	}
	if len(list) == 0 {
		return os.ErrNotExist
	}
	_, err = e.goBack(ctx, c, goingTo{list: list, copy: &kept, from: u}, nil)
	return err
}

// Since is what happened to a project after it was put back.
type Since struct {
	Files []string `json:"files"`
	Moved bool     `json:"moved"` // a branch, a tag or what is checked out
}

func (e *Engine) changedSince(ctx context.Context, c store.Conversation, kept undoTurn) (since Since, err error) {
	left := kept.left()
	files, err := e.changing(ctx, c, left)
	if err != nil {
		return since, err
	}
	for _, f := range files {
		since.Files = append(since.Files, f.Path)
	}
	moves, err := e.moves(ctx, c, left)
	since.Moved = moves.Moved
	return since, err
}

// CopyBack is what bringing a copy back does besides changing the files, and what changed since it was made.
type CopyBack struct {
	Since Since          `json:"since"`
	Git   snapshot.Moves `json:"git"`
}

func (e *Engine) CopyBack(ctx context.Context, id string, n int) (out CopyBack, err error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return out, err
	}
	u, kept, err := readCopy(c.Dir, n)
	if err == nil && u.Path != "" {
		err = os.ErrNotExist
	}
	if err != nil {
		return out, err
	}
	if out.Since, err = e.changedSince(ctx, c, kept); err != nil {
		return out, err
	}
	list, err := backupsNamed(c.Dir, copyName(n))
	if err != nil {
		return out, err
	}
	out.Git, err = e.moves(ctx, c, list)
	return out, err
}

func (e *Engine) bringBack(ctx context.Context, c store.Conversation, n int) error {
	ctx = context.WithoutCancel(ctx) // as takeBack
	e.projects.Lock()
	defer e.projects.Unlock()
	u, body, err := readUndo(c.Dir, n)
	if err != nil {
		return err
	}
	var f undoFile
	if err := json.Unmarshal(body, &f); err != nil {
		return err
	}
	folder := folderOf(c)
	index, git, err := e.freeIndex(folder)
	if err != nil {
		return err
	}
	path, err := e.restorablePath(c, u.Path)
	if err != nil {
		return err
	}
	now, err := captureTurnFile(path)
	if err != nil {
		return err
	}
	if contentName(now) != f.Left {
		return ErrChangedSinceUndo
	}
	if err := f.File.restore(path); err != nil {
		return err
	}
	if f.Staged != nil && git {
		if err := index.restage(ctx, u.Path, f); err != nil {
			return lang.Errorf("파일은 되살렸고 스테이지에는 다시 올리지 못함: %w", err)
		}
	}
	return os.Remove(undoPath(c.Dir, n))
}
