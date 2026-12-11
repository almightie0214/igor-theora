package conversation

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
)

// A canvas belongs to its conversation: canvas/<stem>.<kind> and canvas/board.json in
// the conversation folder, archived and deleted with the transcript.
const (
	canvasDir   = "canvas"
	canvasBoard = "canvas/board.json"
	canvasLimit = 4 << 20
	frameW      = 420
	frameH      = 280
)

// Frame is one screen on the board. File is <stem>.<html|svg|png>; X, Y, W, H place it.
type Frame struct {
	Name string  `json:"name"`
	File string  `json:"file"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
}

// CanvasFrame is a frame as the console draws it: markup for html and svg, a data URL for png.
type CanvasFrame struct {
	Frame
	Kind  string `json:"kind"`
	HTML  string `json:"html,omitempty"`
	Image string `json:"image,omitempty"`
}

type board struct {
	Frames []Frame `json:"frames"`
}

// stem names a frame's file: the name with runs of space joined by '-', as the project copy is named.
func stem(name string) (string, error) {
	s := strings.Join(strings.Fields(name), "-")
	bad := s == "" || utf8.RuneCountInString(s) > 80 || strings.HasPrefix(s, ".") || strings.HasSuffix(s, ".") ||
		strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) })
	base, _, _ := strings.Cut(strings.ToUpper(s), ".")
	reserved := slices.Contains([]string{"CON", "PRN", "AUX", "NUL"}, base) ||
		len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9'
	if bad || reserved {
		return "", fmt.Errorf("캔버스 이름으로 쓸 수 없음: %q", name)
	}
	return s, nil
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

func writeBoard(root *os.Root, b board) error {
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return fileio.WriteFile(filepath.Join(root.Name(), filepath.FromSlash(canvasBoard)), data, 0600)
}

// canvasFrames counts the board's frames for the conversation view.
func canvasFrames(dir string) (int, error) {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer root.Close()
	b, err := readBoard(root)
	return len(b.Frames), err
}

// withBoard runs fn on the conversation's folder and board, one canvas change at a time.
func (e *Engine) withBoard(id string, fn func(c store.Conversation, root *os.Root, b *board) error) error {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	e.canvasMu.Lock()
	defer e.canvasMu.Unlock()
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

func frameIndex(b *board, s string) int {
	return slices.IndexFunc(b.Frames, func(f Frame) bool { return strings.TrimSuffix(f.File, filepath.Ext(f.File)) == s })
}

// Canvas reads the board with every frame's content.
func (e *Engine) Canvas(id string) ([]CanvasFrame, error) {
	out := []CanvasFrame{}
	return out, e.withBoard(id, func(_ store.Conversation, root *os.Root, b *board) error {
		for _, f := range b.Frames {
			data, err := root.ReadFile(canvasDir + "/" + f.File)
			if err != nil {
				return err
			}
			frame := CanvasFrame{Frame: f, Kind: kindOf(f.File)}
			if frame.Kind == "png" {
				frame.Image = "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
			} else {
				frame.HTML = string(data)
			}
			out = append(out, frame)
		}
		return nil
	})
}

// PutCanvas adds a frame, or replaces the content of the frame with the same name in place.
func (e *Engine) PutCanvas(id, name, kind string, data []byte) (string, error) {
	s, err := stem(name)
	if err != nil {
		return "", err
	}
	if len(data) > canvasLimit {
		return "", errors.New("캔버스 화면은 4MiB 이하여야 함")
	}
	if kind == "png" && !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return "", errors.New("PNG 파일이 아님")
	}
	var path string
	return path, e.withBoard(id, func(c store.Conversation, root *os.Root, b *board) error {
		if err := root.MkdirAll(canvasDir, 0700); err != nil {
			return err
		}
		file, old := s+"."+kind, ""
		i := frameIndex(b, s)
		if i < 0 {
			x, y := freeSlot(b.Frames)
			b.Frames = append(b.Frames, Frame{X: x, Y: y, W: frameW, H: frameH})
			i = len(b.Frames) - 1
		} else if b.Frames[i].File != file {
			old = b.Frames[i].File
		}
		b.Frames[i].Name, b.Frames[i].File = strings.TrimSpace(name), file
		path = filepath.Join(c.Dir, canvasDir, file)
		if err := fileio.WriteFile(path, data, 0600); err != nil {
			return err
		}
		if err := writeBoard(root, *b); err != nil {
			return err
		}
		if old == "" {
			return nil
		}
		if err := root.Remove(canvasDir + "/" + old); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("옛 화면 파일 %s을 지우지 못함: %w", old, err)
		}
		return nil
	})
}

// freeSlot is the first cell of a two-column grid that no frame starts at.
func freeSlot(frames []Frame) (float64, float64) {
	for n := 0; ; n++ {
		x, y := float64(n%2*(frameW+60)), float64(n/2*(frameH+70))
		if !slices.ContainsFunc(frames, func(f Frame) bool { return f.X == x && f.Y == y }) {
			return x, y
		}
	}
}

// RemoveCanvas drops a frame and its file.
func (e *Engine) RemoveCanvas(id, name string) error {
	s, err := stem(name)
	if err != nil {
		return err
	}
	return e.withBoard(id, func(_ store.Conversation, root *os.Root, b *board) error {
		i := frameIndex(b, s)
		if i < 0 {
			return fmt.Errorf("캔버스에 %q 화면이 없음", name)
		}
		file := b.Frames[i].File
		b.Frames = slices.Delete(b.Frames, i, i+1)
		if err := writeBoard(root, *b); err != nil {
			return err
		}
		return root.Remove(canvasDir + "/" + file)
	})
}

// SaveCanvas copies frames (all when names is empty) into a folder of the project. The
// copies are the person's files: Theora never removes them.
func (e *Engine) SaveCanvas(id, folder string, names []string) ([]string, error) {
	rel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(folder)))
	if !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("프로젝트 안 폴더여야 함: %q", folder)
	}
	saved := []string{}
	return saved, e.withBoard(id, func(c store.Conversation, root *os.Root, b *board) error {
		dest := filepath.Join(c.Repo, rel)
		for _, f := range b.Frames {
			if len(names) > 0 && !slices.Contains(names, f.Name) {
				continue
			}
			data, err := root.ReadFile(canvasDir + "/" + f.File)
			if err == nil {
				err = os.MkdirAll(dest, 0755)
			}
			if err == nil {
				err = fileio.WriteFile(filepath.Join(dest, f.File), data, 0644)
			}
			if err != nil {
				return err
			}
			saved = append(saved, filepath.Join(dest, f.File))
		}
		if len(saved) == 0 {
			return errors.New("저장할 캔버스 화면이 없음")
		}
		return nil
	})
}

// canvasSource reads the content canvas_put names by path: an html, svg or png file.
func canvasSource(project, path string) (string, []byte, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(project, filepath.FromSlash(path))
	}
	kind := kindOf(path)
	if kind == "" {
		return "", nil, errors.New("html·svg·png 파일만 넣을 수 있음")
	}
	f, _, err := fileio.OpenRegular(path)
	if err != nil {
		return "", nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, canvasLimit+1))
	return kind, data, err
}
