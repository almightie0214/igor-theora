package conversation

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

var extensions = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

// An attached file is stored under the extension of its kind: a PDF and a notebook
// as they came, any other text as UTF-8.
const pdfExt, textExt, notebookExt = ".pdf", ".txt", ".ipynb"

const (
	imageFolder, fileFolder = "images", "files"
	maxAttachment           = 10 << 20
	// A text file goes into the model's input whole.
	maxFileText = 256 << 10
)

// prepareWord checks the attachments and names where each is stored. It sets each
// file's kind and leaves in its data what is stored.
func prepareWord(text string, images []codex.Image, files []codex.File) (store.HumanWord, error) {
	w := store.HumanWord{Body: text, Images: []string{}, Files: []store.WordFile{}}
	if strings.TrimSpace(text) == "" && len(images) == 0 && len(files) == 0 {
		return w, errors.New("메시지가 비어 있음")
	}
	for _, img := range images {
		ext := extensions[img.Mime]
		if len(img.Data) > maxAttachment || ext == "" || http.DetectContentType(img.Data) != img.Mime {
			return w, errors.New("이미지는 파일마다 10MiB 이하의 PNG·JPEG·GIF·WebP여야 함")
		}
		w.Images = append(w.Images, rand.Text()+ext)
	}
	for i := range files {
		ext, err := fileKind(&files[i])
		if err != nil {
			return w, err
		}
		w.Files = append(w.Files, store.WordFile{Name: files[i].Name, Stored: rand.Text() + ext})
	}
	return w, nil
}

// fileKind decides by content how an attached file is kept and returns its extension.
func fileKind(f *codex.File) (string, error) {
	f.Name = fileName(f.Name)
	if len(f.Data) == 0 {
		return "", fmt.Errorf("%s: 빈 파일은 붙일 수 없음", f.Name)
	}
	if len(f.Data) > maxAttachment {
		return "", fmt.Errorf("%s: 파일은 10MiB까지 붙일 수 있음", f.Name)
	}
	if bytes.HasPrefix(f.Data, []byte("%PDF-")) {
		f.Mime = codex.MimePDF
		return pdfExt, nil
	}
	text, ok := decodeText(f.Data)
	if !ok {
		return "", fmt.Errorf("%s: PDF도 텍스트(UTF-8·UTF-16)도 아니어서 붙일 수 없음", f.Name)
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
		return "", fmt.Errorf("%s: 텍스트는 256KiB까지 붙일 수 있음. 더 큰 파일은 프로젝트 폴더에 두고 경로를 말하면 대화 도우미가 읽음", f.Name)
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

// pdfReadable refuses a PDF that the conversation's provider would not receive.
func pdfReadable(provider string, files []codex.File) error {
	if codex.ReadsPDF(provider) {
		return nil
	}
	for _, f := range files {
		if f.Mime == codex.MimePDF {
			p, _ := codex.ProviderByID(provider)
			return fmt.Errorf("%s: %s 연결은 PDF를 받지 못함. 모델을 바꾸거나 PDF를 빼고 보내야 함", f.Name, cmp.Or(p.Name, provider))
		}
	}
	return nil
}

// saveWord writes a word's attachments into the conversation folder, which it creates.
func saveWord(dir string, w store.HumanWord, images []codex.Image, files []codex.File) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if len(images) == 0 && len(files) == 0 {
		return nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	write := func(folder, name string, data []byte) error {
		if err := root.MkdirAll(folder, 0700); err != nil {
			return err
		}
		return root.WriteFile(filepath.Join(folder, name), data, 0600)
	}
	for i, name := range w.Images {
		if err = write(imageFolder, name, images[i].Data); err != nil {
			break
		}
	}
	for i, f := range w.Files {
		if err != nil {
			break
		}
		err = write(fileFolder, f.Stored, files[i].Data)
	}
	if err != nil {
		return errors.Join(err, discardWord(dir, w))
	}
	return nil
}

// discardWord removes the attachments of a word that was not recorded.
func discardWord(dir string, w store.HumanWord) error {
	if len(w.Images) == 0 && len(w.Files) == 0 {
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
	remove := func(folder, name string) {
		if rm := root.Remove(filepath.Join(folder, name)); rm != nil && !errors.Is(rm, os.ErrNotExist) {
			err = errors.Join(err, rm)
		}
	}
	for _, name := range w.Images {
		remove(imageFolder, name)
	}
	for _, f := range w.Files {
		remove(fileFolder, f.Stored)
	}
	return err
}

// readAttached reads one stored attachment by the name it was given when the word was prepared.
func readAttached(dir, folder, name string) ([]byte, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name {
		return nil, os.ErrNotExist
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(filepath.Join(folder, name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxAttachment+1))
	if err == nil && len(data) > maxAttachment {
		err = fmt.Errorf("지원하지 않는 첨부: %s", name)
	}
	return data, err
}

func readImage(dir, name string) (codex.Image, error) {
	data, err := readAttached(dir, imageFolder, name)
	if err != nil {
		return codex.Image{}, err
	}
	mime := http.DetectContentType(data)
	if ext := extensions[mime]; ext == "" || ext != filepath.Ext(name) {
		return codex.Image{}, fmt.Errorf("지원하지 않는 이미지: %s", name)
	}
	return codex.Image{Mime: mime, Data: data}, nil
}

// readFile reads a stored file as the person attached it, with the type a browser shows it as.
func readFile(dir, name string) (mime string, data []byte, err error) {
	switch filepath.Ext(name) {
	case pdfExt:
		mime = codex.MimePDF
	case textExt, notebookExt:
		mime = codex.MimeText + "; charset=utf-8"
	default:
		return "", nil, os.ErrNotExist
	}
	data, err = readAttached(dir, fileFolder, name)
	return mime, data, err
}

// wordFile reads a word's file as the assistant receives it. A notebook arrives as
// its cells in words, together with the pictures its outputs hold.
func wordFile(dir string, f store.WordFile) (codex.File, []codex.Image, error) {
	mime, data, err := readFile(dir, f.Stored)
	if err != nil {
		return codex.File{}, nil, err
	}
	file := codex.File{Name: f.Name, Mime: codex.MimeText, Data: data}
	switch filepath.Ext(f.Stored) {
	case pdfExt:
		file.Mime = mime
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
