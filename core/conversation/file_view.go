package conversation

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
)

// FileText is a file as the console shows it: its text up to a cap, or the type under
// which a browser shows the file itself.
type FileText struct {
	Path string `json:"path"`
	Text string `json:"text,omitempty"`
	// Drawn is a notebook as Markdown, with the pictures its cells made.
	Drawn     string `json:"drawn,omitempty"`
	Type      string `json:"type,omitempty"`
	Binary    bool   `json:"binary,omitzero"`
	Size      int64  `json:"size"`
	Modified  int64  `json:"modified"` // Unix milliseconds
	Truncated bool   `json:"truncated"`
	Gone      bool   `json:"gone,omitzero"`
}

const fileLimit = 512 << 10

// shownTypes are the files a browser shows without running anything in them.
var shownTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".flac": "audio/flac", ".m4a": "audio/mp4", ".ogg": "audio/ogg", ".opus": "audio/ogg",
	".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime",
	pdfExt: "application/pdf",
}

// ShownType tells the type under which a browser may show a file, empty when it may only download it.
func ShownType(path string) string { return shownTypes[strings.ToLower(filepath.Ext(path))] }

// FilePath resolves a name relative to the conversation or task project without reading the file.
func (e *Engine) FilePath(id, path string) (string, error) {
	item, err := e.Store.ArchiveItem(id)
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", lang.Errorf("경로가 필요함")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(item.Folder, path)
	}
	return filepath.Abs(path)
}

// File reads a path the console names; a relative path starts at the project. The
// console token already carries shell access, so the path is not confined to the
// project, but only a local regular file is read (fileio.OpenRegular): a share or
// device path, also behind a link, could reach another machine, and a FIFO or device
// could hold the request forever.
func (e *Engine) File(id, path string) (FileText, error) {
	var out FileText
	path, err := e.FilePath(id, path)
	if err != nil {
		return out, err
	}
	out.Path = path
	f, info, err := fileio.OpenRegular(path)
	if errors.Is(err, os.ErrNotExist) {
		out.Gone = true
		return out, nil
	}
	if err != nil {
		return out, err
	}
	defer f.Close()
	out.Size, out.Modified, out.Type = info.Size(), info.ModTime().UnixMilli(), ShownType(path)
	if out.Type != "" {
		return out, nil
	}
	notebook := strings.EqualFold(filepath.Ext(path), notebookExt)
	limit := int64(fileLimit)
	if notebook {
		limit = MaxAttachment
	}
	data, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return out, err
	}
	if notebook && out.Size <= limit {
		// One that is no notebook is shown as the text it is.
		out.Drawn, _ = drawNotebook(data)
	}
	data = data[:min(len(data), fileLimit)]
	out.Truncated = out.Size > int64(len(data))
	if linediff.Binary(data) {
		out.Binary = true
		return out, nil
	}
	if out.Truncated {
		// Cut at a line end so the last line shown is whole.
		if n := strings.LastIndexByte(string(data), '\n'); n >= 0 {
			data = data[:n+1]
		}
	}
	out.Text = strings.ToValidUTF8(string(data), string(utf8.RuneError))
	return out, nil
}
