package conversation

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// A canvas belongs to its conversation: canvas/<file> and canvas/board.json in the
// conversation folder, archived and deleted with the transcript.
const (
	canvasDir   = "canvas"
	canvasBoard = "canvas/board.json"
	canvasLimit = 4 << 20
	// A frame stays large enough to be taken hold of, and within reach of the others.
	frameLeastW, frameLeastH, boardEdge = 120, 80, 100000
)

// Frame is one screen on the board. Name is what people and the assistant call it; File is
// the name Theora made for its content, <stem>.<html|svg|png>, unique on the board. Width is
// what the assistant says the screen is made for.
type Frame struct {
	Name  string  `json:"name"`
	File  string  `json:"file"`
	Width float64 `json:"width,omitempty"`
	Place
}

// Place is where a person has a frame lie on the board and how large they made it, in pixels.
// Only the console knows how much room the content takes, so what nobody chose is left out
// and the console lays the frame out in the size of its content.
type Place struct {
	X *float64 `json:"x,omitempty"`
	Y *float64 `json:"y,omitempty"`
	W float64  `json:"w,omitempty"`
	H float64  `json:"h,omitempty"`
}

// CanvasFrame is a frame as the console draws it: markup for html and svg, a data URL for
// png, or why its content could not be read.
type CanvasFrame struct {
	Frame
	Kind  string `json:"kind"`
	HTML  string `json:"html,omitempty"`
	Image string `json:"image,omitempty"`
	Error string `json:"error,omitempty"`
}

// Rev counts the board's changes so a console view knows when to read it again.
type board struct {
	Rev    int     `json:"rev"`
	Frames []Frame `json:"frames"`
}

// frameName is the name a frame is known by: any text without control characters.
func frameName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 120 || strings.ContainsFunc(name, unicode.IsControl) {
		return "", lang.Errorf("캔버스 화면 이름은 120자 이하의 한 줄 글이어야 함: %q", name)
	}
	return name, nil
}

// fileStem makes a file name from a frame's name: runs of space and of characters a file
// name cannot hold become '-'. Frames whose names make the same stem get -2, -3, ...
func fileStem(frames []Frame, name string) string {
	s := strings.Join(strings.FieldsFunc(name, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(`<>:"/\|?*`, r)
	}), "-")
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	s = strings.Trim(s, ". -")
	base, _, _ := strings.Cut(strings.ToUpper(s), ".")
	if base == "" || slices.Contains([]string{"CON", "PRN", "AUX", "NUL"}, base) ||
		len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9' {
		s = lang.Say("화면-%s", s)
	}
	// Windows and macOS folders do not tell names apart by case.
	taken := func(c string) bool {
		return slices.ContainsFunc(frames, func(f Frame) bool { return strings.EqualFold(strings.TrimSuffix(f.File, filepath.Ext(f.File)), c) })
	}
	stem := s
	for n := 2; taken(stem); n++ {
		stem = fmt.Sprintf("%s-%d", s, n)
	}
	return stem
}

func kindOf(file string) string {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".html", ".htm":
		return "html"
	case ".svg":
		return "svg"
	case ".png":
		return "png"
	}
	return ""
}

func readBoard(root *os.Root) (board, error) {
	var b board
	data, err := root.ReadFile(canvasBoard)
	if errors.Is(err, fs.ErrNotExist) {
		return b, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &b)
	}
	return b, err
}

func writeBoard(root *os.Root, b *board) error {
	b.Rev++
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return fileio.WriteFile(filepath.Join(root.Name(), filepath.FromSlash(canvasBoard)), data, 0600)
}

// canvasState is the board's frame count and revision for the conversation view.
func canvasState(dir string) (CanvasState, error) {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return CanvasState{}, nil
	}
	if err != nil {
		return CanvasState{}, err
	}
	defer root.Close()
	b, err := readBoard(root)
	return CanvasState{Frames: len(b.Frames), Rev: b.Rev}, err
}

// withBoard runs fn on the conversation's folder and board, one canvas change of that conversation at a time.
func (e *Engine) withBoard(id string, fn func(c store.Conversation, root *os.Root, b *board) error) error {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	mu, _ := e.canvasLocks.LoadOrStore(id, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()
	root, err := os.OpenRoot(c.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	b, err := readBoard(root)
	if err != nil {
		return err
	}
	return fn(c, root, &b)
}

// frameIndex finds a frame by name; putting, removing, commenting and saving all name frames this way.
func frameIndex(b *board, name string) int {
	return slices.IndexFunc(b.Frames, func(f Frame) bool { return f.Name == name })
}

// Canvas reads the board with every frame's content. A frame whose file cannot be read
// carries the reason, and the others still come.
func (e *Engine) Canvas(id string) ([]CanvasFrame, error) {
	out := []CanvasFrame{}
	return out, e.withBoard(id, func(_ store.Conversation, root *os.Root, b *board) error {
		for _, f := range b.Frames {
			frame := CanvasFrame{Frame: f, Kind: kindOf(f.File)}
			data, err := root.ReadFile(canvasDir + "/" + f.File)
			switch {
			case err != nil:
				frame.Error = lang.Say("화면 파일을 읽지 못함: %w", err)
			case frame.Kind == "png":
				frame.Image = "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
			default:
				frame.HTML = string(data)
			}
			out = append(out, frame)
		}
		return nil
	})
}

// PutCanvas adds a frame, or replaces the content of the frame with the same name in place.
// A frame whose kind changes gets a new file and its old file is removed. Without a width
// (0) a frame keeps the one it has.
func (e *Engine) PutCanvas(id, name, kind string, data []byte, width float64) (string, error) {
	name, err := frameName(name)
	if err != nil {
		return "", err
	}
	if len(data) > canvasLimit {
		return "", lang.Errorf("캔버스 화면은 4MiB 이하여야 함")
	}
	if width != 0 && (width < frameLeastW || width > boardEdge) {
		return "", lang.Errorf("캔버스 화면을 둘 수 없는 자리나 크기임")
	}
	if kind == "png" && !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return "", lang.Errorf("PNG 파일이 아님")
	}
	var path string
	return path, e.withBoard(id, func(c store.Conversation, root *os.Root, b *board) error {
		if err := root.MkdirAll(canvasDir, 0700); err != nil {
			return err
		}
		old := ""
		i := frameIndex(b, name)
		if i < 0 {
			b.Frames = append(b.Frames, Frame{Name: name, File: fileStem(b.Frames, name) + "." + kind})
			i = len(b.Frames) - 1
		} else if f := &b.Frames[i]; kindOf(f.File) != kind {
			old, f.File = f.File, strings.TrimSuffix(f.File, filepath.Ext(f.File))+"."+kind
		}
		if width != 0 {
			b.Frames[i].Width = width
		}
		path = filepath.Join(c.Dir, canvasDir, b.Frames[i].File)
		if err := fileio.WriteFile(path, data, 0600); err != nil {
			return err
		}
		if err := writeBoard(root, b); err != nil {
			return err
		}
		if old == "" {
			return nil
		}
		if err := root.Remove(canvasDir + "/" + old); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return lang.Errorf("옛 화면 파일 %s을 지우지 못함: %w", old, err)
		}
		return nil
	})
}

// fits tells whether a frame can have the place: a spot, and a size unless it follows the content.
func (p Place) fits() bool {
	return p.X != nil && p.Y != nil && max(math.Abs(*p.X), math.Abs(*p.Y), p.W, p.H) <= boardEdge &&
		(p.W == 0 || p.W >= frameLeastW) && (p.H == 0 || p.H >= frameLeastH)
}

// PlaceFrames puts frames where the person sees them after moving or resizing one, which may
// have pushed others aside. Every frame has a place of its own, so this holds whatever else
// happened to the board meanwhile; a frame the assistant removed meanwhile needs none.
func (e *Engine) PlaceFrames(id string, places map[string]Place) error {
	for _, at := range places {
		if !at.fits() {
			return lang.Errorf("캔버스 화면을 둘 수 없는 자리나 크기임")
		}
	}
	err := e.withBoard(id, func(_ store.Conversation, root *os.Root, b *board) error {
		for name, at := range places {
			if i := frameIndex(b, name); i >= 0 {
				b.Frames[i].Place = at
			}
		}
		return writeBoard(root, b)
	})
	if err == nil && e.CanvasChanged != nil {
		e.CanvasChanged(id)
	}
	return err
}

// RemoveCanvas drops a frame and its file.
func (e *Engine) RemoveCanvas(id, name string) error {
	name = strings.TrimSpace(name)
	return e.withBoard(id, func(_ store.Conversation, root *os.Root, b *board) error {
		i := frameIndex(b, name)
		if i < 0 {
			return lang.Errorf("캔버스에 %q 화면이 없음", name)
		}
		file := b.Frames[i].File
		b.Frames = slices.Delete(b.Frames, i, i+1)
		if err := writeBoard(root, b); err != nil {
			return err
		}
		if err := root.Remove(canvasDir + "/" + file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	})
}

// CanvasSave is what SaveCanvas did: the copies it wrote, and the project files that were
// already there and were left as they are because overwriting was not chosen.
type CanvasSave struct {
	Saved    []string `json:"saved"`
	Existing []string `json:"existing"`
}

// SaveCanvas copies frames (all when names is empty) into a folder of the project, opened
// through the project root so no link leads a write outside it. The copies are the person's
// files: Theora never removes them, and replaces one only when overwrite is set.
func (e *Engine) SaveCanvas(id, folder string, names []string, overwrite bool) (CanvasSave, error) {
	out := CanvasSave{Saved: []string{}, Existing: []string{}}
	rel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(folder)))
	if !filepath.IsLocal(rel) {
		return out, lang.Errorf("프로젝트 안 폴더여야 함: %q", folder)
	}
	err := e.withBoard(id, func(c store.Conversation, root *os.Root, b *board) error {
		project, err := os.OpenRoot(c.Folder)
		if err != nil {
			return err
		}
		defer project.Close()
		if err := project.MkdirAll(rel, 0755); err != nil {
			return err
		}
		chosen := 0
		for _, f := range b.Frames {
			if len(names) > 0 && !slices.Contains(names, f.Name) {
				continue
			}
			chosen++
			data, err := root.ReadFile(canvasDir + "/" + f.File)
			if err != nil {
				return err
			}
			target := filepath.Join(rel, f.File)
			written, err := writeProjectFile(project, target, data, overwrite)
			if err != nil {
				return err
			}
			if !written {
				out.Existing = append(out.Existing, filepath.Join(c.Folder, target))
				continue
			}
			out.Saved = append(out.Saved, filepath.Join(c.Folder, target))
		}
		if chosen == 0 {
			return lang.Errorf("저장할 캔버스 화면이 없음")
		}
		return nil
	})
	if err != nil && len(out.Saved) > 0 {
		err = lang.Errorf("%w (이미 저장함: %s)", err, strings.Join(out.Saved, ", "))
	}
	return out, err
}

// writeProjectFile writes data at name inside the project. Without overwrite an existing
// file is left alone and written is false; a new file is created in place and removed again
// if writing it fails. Overwriting writes a temporary file beside name and renames it over
// name, so only the folder entry changes: a hard link to a file elsewhere is replaced, not
// written through, and a failed write leaves the person's file whole. The temporary file is
// removed on any failure; an error names it when that removal fails too.
func writeProjectFile(project *os.Root, name string, data []byte, overwrite bool) (written bool, err error) {
	target := name
	if overwrite {
		target = filepath.Join(filepath.Dir(name), "."+filepath.Base(name)+"."+rand.Text()[:8]+".tmp")
	}
	f, err := project.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if !overwrite && errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil && overwrite {
		err = project.Rename(target, name)
	}
	if err != nil {
		if removeErr := project.Remove(target); removeErr != nil {
			err = lang.Errorf("%w; 쓰다 만 %s을 지우지 못함: %v", err, target, removeErr)
		}
	}
	return err == nil, err
}

// canvasSource reads the content canvas_put names by path: an html, svg or png file. The
// path is resolved as the permission check resolved it.
func canvasSource(project, profile, path string) (string, []byte, error) {
	path = permission.Absolute(project, profile, path)
	kind := kindOf(path)
	if kind == "" {
		return "", nil, lang.Errorf("html·svg·png 파일만 넣을 수 있음")
	}
	f, _, err := fileio.OpenRegular(path)
	if err != nil {
		return "", nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, canvasLimit+1))
	return kind, data, err
}

// Visual reads a show_visual drawing of the conversation by its event id, from the call's
// arguments in the transcript.
func (e *Engine) Visual(ctx context.Context, id string, event int64) (Visual, error) {
	path, step, err := e.step(id, event)
	if err != nil {
		return Visual{}, err
	}
	if step.Visual == "" {
		return Visual{}, errNoVisual
	}
	item, err := session.ReadItemAt(ctx, path, step.Call)
	if err != nil {
		return Visual{}, err
	}
	v := Visual{ID: event}
	return v, json.Unmarshal([]byte(item.Arguments), &v)
}

var errNoVisual = lang.Errorf("이 대화에 그런 그림이 없음: %w", fs.ErrNotExist)

// PutVisual places a drawing of the chat on the canvas under its title, replacing a frame of
// that name, and notes in the conversation that the person did it.
func (e *Engine) PutVisual(ctx context.Context, id string, event int64) error {
	v, err := e.Visual(ctx, id, event)
	if err != nil {
		return err
	}
	if _, err := e.PutCanvas(id, v.Title, "html", []byte(v.HTML), 0); err != nil {
		return err
	}
	return e.notice(id, lang.Say("사람이 그림 %q을 캔버스에 넣음", strings.TrimSpace(v.Title)), nil)
}
