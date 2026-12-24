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
	"github.com/almightie0214/igor-theora/core/store"
)

// Undo is a change that a person took back and can bring again.
type Undo struct {
	N    int    `json:"n"`
	At   string `json:"at"`
	Path string `json:"path"`
	Line int    `json:"line,omitzero"` // where the hunk was; 0 is all of the file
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
func contentName(f turnFile) string {
	switch s := savedState(f); {
	case s.missing:
		return ""
	case f.Link != "":
		return "link " + s.id
	default:
		return s.id
	}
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

func saveUndo(dir string, u Undo, f undoFile) (int, error) {
	list, err := undoNumbers(dir)
	if err != nil {
		return 0, err
	}
	u.N = 1
	if len(list) > 0 {
		u.N = list[len(list)-1] + 1
	}
	head, err := json.Marshal(u)
	if err != nil {
		return 0, err
	}
	body, err := json.Marshal(f)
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
func (e *Engine) keepChanged(c store.Conversation, project string, files []gitEntry) (string, error) {
	var kept, lost []string
	at := undoTime()
	for _, f := range files {
		path := diskPath(project, f.Path)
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
		e.dropUndos(c)
		said = append(said, e.language().Say("훅을 멈춘 뒤 내용이 달라진 파일이 있습니다. 커밋하기 전 내용은 변경 메뉴의 ‘되돌린 것’에서 되살릴 수 있습니다.\n%s", strings.Join(kept, "\n")))
	}
	if len(lost) > 0 {
		said = append(said, e.language().Say("훅을 멈춘 뒤 내용이 달라졌고, 커밋하기 전 내용은 남기지 못한 파일이 있습니다. 확인하세요.\n%s", strings.Join(lost, "\n")))
	}
	return strings.Join(said, "\n\n"), nil
}

func undoTime() string { return time.Now().UTC().Format(time.RFC3339) }

// dropUndos keeps those of the last times.
func (e *Engine) dropUndos(c store.Conversation) {
	list, err := readUndos(c.Dir)
	times := 0
	for i, u := range list {
		if i == 0 || u.At != list[i-1].At {
			times++
		}
		if times > maxUndos {
			err = errors.Join(err, os.Remove(undoPath(c.Dir, u.N)))
		}
	}
	if err != nil {
		e.Report(lang.Textf("오래된 되돌리기 기록을 지우지 못함"), err)
	}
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

// Undo brings back a change that a person took back, unless the file changed since.
func (e *Engine) Undo(ctx context.Context, id string, n int) error {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	if err := e.bringBack(ctx, c, n); err != nil {
		return err
	}
	e.changedFiles(ctx, c)
	return nil
}

func (e *Engine) bringBack(ctx context.Context, c store.Conversation, n int) error {
	ctx = context.WithoutCancel(ctx) // as takeBack
	e.projects.Lock()
	defer e.projects.Unlock()
	data, err := fileio.ReadFile(undoPath(c.Dir, n))
	if err != nil {
		return err
	}
	head, body, _ := bytes.Cut(data, []byte("\n"))
	var u Undo
	var f undoFile
	if err := errors.Join(json.Unmarshal(head, &u), json.Unmarshal(body, &f)); err != nil {
		return err
	}
	project := projectFolder(c)
	index, git, err := e.freeIndex(project)
	if err != nil {
		return err
	}
	path, err := e.restorablePath(project, u.Path)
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
