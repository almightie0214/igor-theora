package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
	"github.com/almightie0214/igor-theora/core/sandbox"
	_ "golang.org/x/image/webp"
)

var imageFormats = map[string]string{".jpg": "jpeg", ".jpeg": "jpeg", ".png": "png", ".gif": "gif", ".webp": "webp"}

const maxImageBytes = 5 << 20

// MaxPDF is the largest PDF that a tool gives the model.
const MaxPDF = 10 << 20

// read gives a text, or the path of a picture or of pages of a PDF, which follow the output.
func (s *conversation) read(e Executor, path string, firstPage, lastPage int) (string, error) {
	text, err := s.readAny(e, path, firstPage, lastPage)
	if err != nil {
		return "", err
	}
	s.work = &WorkFact{Action: "read", Path: path}
	return text, nil
}

func (s *conversation) readAny(e Executor, path string, firstPage, lastPage int) (string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	ranged := firstPage+lastPage > 0
	if ranged || ext == ".pdf" {
		if text, ok, err := s.readPDF(e, path, firstPage, lastPage); ok || err != nil {
			return text, err
		}
		if ranged {
			return "", lang.Errorf("쪽 범위는 PDF에만 쓴다")
		}
	}
	if format := imageFormats[ext]; format != "" {
		data, err := e.ReadFile(path, maxImageBytes)
		if err != nil {
			return "", err
		}
		return path, s.addImage(path, format, data)
	}
	data, err := e.ReadFile(path, 0)
	if err != nil {
		return "", err
	}
	if fileio.IsPDF(data) {
		text, _, err := s.readPDF(e, path, 0, 0)
		return text, err
	}
	return plainText(data)
}

// readPDF has pages of a PDF follow the output, the first ones where none are named. It gives nothing for another file.
func (s *conversation) readPDF(e Executor, path string, first, last int) (text string, ok bool, err error) {
	if last > 0 && last < first {
		return "", false, lang.Errorf("end_page precedes start_page")
	}
	pages, err := e.ReadPages(path, first, last, MaxPDF)
	if err != nil || len(pages.Data) == 0 {
		return "", false, err
	}
	text, pdf := ShowPages(path, filepath.Base(path), pages)
	return text, true, s.addPDF(path, *pdf)
}

// ShowPages tells under a heading which pages of a PDF follow, and names them for the model.
func ShowPages(heading, name string, p sandbox.PDFPages) (string, *codex.File) {
	pdf := &codex.File{Name: name, Mime: codex.MimePDF, Data: p.Data}
	switch {
	case p.Total == 0: // The pages could not be told apart.
		return heading, pdf
	case p.First == 1 && p.Last == p.Total:
		return heading + "\n" + lang.Say("전체 %d쪽", p.Total), pdf
	}
	ext := filepath.Ext(name)
	pdf.Name = fmt.Sprintf("%s (%d-%d)%s", strings.TrimSuffix(name, ext), p.First, p.Last, ext)
	return heading + "\n" + lang.Say("전체 %d쪽 가운데 %d~%d쪽. 다른 쪽은 start_page와 end_page로 고른다. 한 번에 %d쪽까지다.", p.Total, p.First, p.Last, sandbox.PagesAtOnce), pdf
}

// plainText refuses what is no text, which would reach the model as broken letters. A text in an old encoding still
// passes: the model can read most of it.
func plainText(data []byte) (string, error) {
	if !linediff.Binary(data) || utf8.Valid(data) {
		return string(data), nil
	}
	if text, ok := fileio.Text(data); ok {
		return text, nil
	}
	return "", lang.Errorf("글도 이미지(PNG·JPEG·GIF·WebP)도 PDF도 아닌 파일이라 읽을 수 없음. 안의 내용이 필요하면 셸에서 맞는 프로그램으로 꺼낸다")
}

func (s *conversation) addImage(label, format string, data []byte) error {
	if len(data) > maxImageBytes {
		return lang.Errorf("image exceeds 5 MiB")
	}
	cfg, actual, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || actual != format || imageFormats["."+actual] != actual {
		return lang.Errorf("invalid %s image", format)
	}
	if cfg.Width > 2000 || cfg.Height > 2000 {
		return lang.Errorf("image dimensions exceed 2000 pixels")
	}
	m := s.mediaMessage(label)
	m.Images = append(m.Images, codex.Image{Mime: "image/" + format, Data: data})
	return nil
}

func (s *conversation) addPDF(label string, pdf codex.File) error {
	if len(pdf.Data) > MaxPDF {
		return lang.Errorf("PDF exceeds 10 MiB")
	}
	m := s.mediaMessage(label)
	m.Files = append(m.Files, pdf)
	return nil
}

// mediaMessage shows the model the pictures and PDFs that the running tool gives besides its text.
func (s *conversation) mediaMessage(label string) *codex.Item {
	if s.toolMedia == nil {
		s.toolMedia = new(message(label))
	}
	return s.toolMedia
}

// recall gives back a part of the record. The pictures and PDFs of an item follow the output as they first came, not as letters
// in it, and one that the provider refused stays away.
func (s *conversation) recall(a arguments) (string, error) {
	text, err := s.log.recall(a)
	if err != nil || a.id == 0 {
		return text, err
	}
	item, refused := s.log.stripped[int(a.id)]
	if !refused && json.Unmarshal([]byte(text), &item) != nil {
		return text, nil
	}
	pdfs := slices.DeleteFunc(slices.Clone(item.Files), func(f codex.File) bool { return !isPDF(f) })
	if len(item.Images)+len(pdfs) > 0 {
		m := s.mediaMessage(fmt.Sprintf("#%d", a.id))
		m.Images, m.Files = item.Images, pdfs
	} else if !refused {
		return text, nil
	}
	item.Images, item.Files = nil, slices.DeleteFunc(slices.Clone(item.Files), isPDF)
	data, err := json.Marshal(item)
	return string(data), err
}

// addMedia has the picture and the PDF of a harness tool follow its text.
func (s *conversation) addMedia(name string, out *ToolResult) {
	var wrong error
	if out.Picture != nil {
		wrong = s.addImage(name, "jpeg", out.Picture)
	}
	if out.PDF != nil {
		wrong = errors.Join(wrong, s.addPDF(out.PDF.Name, *out.PDF))
	}
	if wrong != nil {
		out.Text += "\nerror: " + wrong.Error()
	}
}
