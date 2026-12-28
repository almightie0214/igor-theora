package conversation

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

var extensions = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

// An attached file is stored under the extension of its kind: a PDF and a notebook
// as they came, any other text as UTF-8.
const pdfExt, textExt, notebookExt = ".pdf", ".txt", ".ipynb"

const (
	imageFolder, fileFolder = "images", "files"
	// MaxAttachment is the largest file a person may attach.
	MaxAttachment = 10 << 20
	// A text file goes into the model's input whole.
	maxFileText = 256 << 10
	// A path and its lines.
	maxLooking = 4 << 10
)

// prepareWord makes a word of comments with text after them, what the person looked at and files attached before.
func prepareWord(comments []Comment, text, looking string, files []store.WordFile) (store.HumanWord, error) {
	w := store.HumanWord{Body: withComments(lang.Korean, comments, text), Looking: strings.TrimSpace(looking), Images: []string{}, Files: []store.WordFile{}}
	if slices.ContainsFunc(comments, func(c Comment) bool { return !c.Valid() }) {
		return w, lang.Errorf("댓글에는 파일과 줄 또는 캔버스 화면과 내용이 필요하고, 인용에는 고른 글이 필요함")
	}
	if len(comments) > 0 {
		var err error
		if w.Comments, err = json.Marshal(comments); err != nil {
			return w, err
		}
	}
	if strings.TrimSpace(w.Body) == "" && len(files) == 0 {
		return w, lang.Errorf("메시지가 비어 있음")
	}
	if strings.ContainsFunc(w.Looking, unicode.IsControl) || len(w.Looking) > maxLooking {
		return w, lang.Errorf("보고 있는 것은 한 줄이어야 함")
	}
	for _, f := range files {
		if strings.HasPrefix(storedMime(f.Stored), "image/") {
			w.Images = append(w.Images, f.Stored)
		} else {
			w.Files = append(w.Files, f)
		}
	}
	return w, nil
}

// storedMime is the type a stored attachment is shown as, by the extension its content gave it.
func storedMime(name string) string {
	switch ext := filepath.Ext(name); ext {
	case pdfExt:
		return codex.MimePDF
	case textExt, notebookExt:
		return codex.MimeText + "; charset=utf-8"
	default:
		for mime, image := range extensions {
			if image == ext {
				return mime
			}
		}
		return ""
	}
}

// fileKind decides by content how an attached file is kept and returns its extension.
func fileKind(f *codex.File) (string, error) {
	f.Name = fileName(f.Name)
	if len(f.Data) == 0 {
		return "", lang.Errorf("%s: 빈 파일은 붙일 수 없음", f.Name)
	}
	if len(f.Data) > MaxAttachment {
		return "", lang.Errorf("%s: 파일은 10MiB까지 붙일 수 있음", f.Name)
	}
	if ext := extensions[http.DetectContentType(f.Data)]; ext != "" {
		return ext, nil
	}
	if bytes.HasPrefix(f.Data, []byte("%PDF-")) {
		f.Mime = codex.MimePDF
		return pdfExt, nil
	}
	text, ok := decodeText(f.Data)
	if !ok {
		return "", lang.Errorf("%s: 이미지(PNG·JPEG·GIF·WebP)도 PDF도 텍스트(UTF-8·UTF-16)도 아니어서 붙일 수 없음", f.Name)
	}
	f.Mime, f.Data = codex.MimeText, []byte(text)
	ext := textExt
	if strings.EqualFold(filepath.Ext(f.Name), notebookExt) {
		// A file that only carries the notebook's name is kept as the text it is.
		if cells, _, err := renderNotebook(f.Data); err == nil {
			text, ext = cells, notebookExt
		}
	}
	if len(text) > maxFileText {
		return "", lang.Errorf("%s: 텍스트는 256KiB까지 붙일 수 있음. 더 큰 파일은 프로젝트 폴더에 두고 경로를 말하면 대화 도우미가 읽음", f.Name)
	}
	return ext, nil
}

// fileName is the name shown for an attached file: its last path element without control characters.
func fileName(name string) string {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name))
	if runes := []rune(name); len(runes) > 120 {
		name = string(runes[:120])
	}
	return cmp.Or(name, "이름 없는 파일")
}

// decodeText reads UTF-8, or UTF-16 that starts with a byte order mark, and drops the mark.
func decodeText(data []byte) (string, bool) {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		data = data[3:]
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}), bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		if len(data)%2 != 0 {
			return "", false
		}
		var order binary.ByteOrder = binary.LittleEndian
		if data[0] == 0xFE {
			order = binary.BigEndian
		}
		units := make([]uint16, 0, len(data)/2-1)
		for i := 2; i < len(data); i += 2 {
			units = append(units, order.Uint16(data[i:]))
		}
		data = []byte(string(utf16.Decode(units)))
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", false
	}
	return string(data), true
}

// saveWord copies a word's attachments from the drafts they were attached to into the conversation folder, which it creates.
// It returns the files it made. One that is there already belongs to an earlier word: two screens can hold the same draft.
func saveWord(dir string, w store.HumanWord, drafts string) (made []string, err error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if len(w.Images) == 0 && len(w.Files) == 0 {
		return nil, nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	keep := func(folder, name string) error {
		data, err := readAttached(drafts, name)
		if errors.Is(err, os.ErrNotExist) {
			return lang.Errorf("붙인 파일이 더는 없음. 다른 화면에서 보냈거나 지웠으면 빼고 다시 붙여야 함")
		}
		if err != nil {
			return err
		}
		if err := root.MkdirAll(folder, 0700); err != nil {
			return err
		}
		path := filepath.Join(folder, name)
		if _, err := root.Stat(path); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		made = append(made, path)
		return root.WriteFile(path, data, 0600)
	}
	for _, name := range w.Images {
		if err = keep(imageFolder, name); err != nil {
			break
		}
	}
	for _, f := range w.Files {
		if err != nil {
			break
		}
		err = keep(fileFolder, f.Stored)
	}
	if err != nil {
		return nil, errors.Join(err, discardWord(dir, made))
	}
	return made, nil
}

// discardWord removes the files saveWord made for a word that was not recorded.
func discardWord(dir string, made []string) error {
	if len(made) == 0 {
		return nil
	}
	root, err := os.OpenRoot(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	for _, path := range made {
		if rm := root.Remove(path); rm != nil && !errors.Is(rm, os.ErrNotExist) {
			err = errors.Join(err, rm)
		}
	}
	return err
}

// readAttached reads one attachment by the name it was stored under.
func readAttached(folder, name string) ([]byte, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name {
		return nil, os.ErrNotExist
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxAttachment+1))
	if err == nil && len(data) > MaxAttachment {
		err = lang.Errorf("지원하지 않는 첨부: %s", name)
	}
	return data, err
}

func readImage(dir, name string) (codex.Image, error) {
	data, err := readAttached(filepath.Join(dir, imageFolder), name)
	if err != nil {
		return codex.Image{}, err
	}
	mime := http.DetectContentType(data)
	if ext := extensions[mime]; ext == "" || ext != filepath.Ext(name) {
		return codex.Image{}, lang.Errorf("지원하지 않는 이미지: %s", name)
	}
	return codex.Image{Mime: mime, Data: data}, nil
}

// wordFile reads a word's file as the assistant receives it. A notebook arrives as
// its cells in words, together with the pictures its outputs hold.
func wordFile(dir string, f store.WordFile) (codex.File, []codex.Image, error) {
	data, err := readAttached(filepath.Join(dir, fileFolder), f.Stored)
	if err != nil {
		return codex.File{}, nil, err
	}
	file := codex.File{Name: f.Name, Mime: codex.MimeText, Data: data}
	switch filepath.Ext(f.Stored) {
	case pdfExt:
		file.Mime = codex.MimePDF
	case notebookExt:
		cells, pictures, err := renderNotebook(data)
		if err != nil {
			return codex.File{}, nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		file.Data = []byte(cells)
		return file, pictures, nil
	}
	return file, nil, nil
}
