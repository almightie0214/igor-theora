package conversation

import (
	"encoding/base64"
	"io"
	"mime"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
)

// FileText is a file as the console shows it: text up to a cap, or a raster image.
type FileText struct {
	Path      string `json:"path"`
	Text      string `json:"text,omitempty"`
	Image     string `json:"image,omitempty"`
	Binary    bool   `json:"binary,omitzero"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
}

const fileLimit = 512 << 10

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
		path = filepath.Join(item.Repo, path)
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
	if err != nil {
		return out, err
	}
	defer f.Close()
	out.Size = info.Size()
	data, err := io.ReadAll(io.LimitReader(f, fileLimit))
	if err != nil {
		return out, err
	}
	out.Truncated = out.Size > int64(len(data))
	ext := strings.ToLower(filepath.Ext(path))
	if image := map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}[ext]; image && !out.Truncated {
		out.Image = "data:" + mime.TypeByExtension(ext) + ";base64," + base64.StdEncoding.EncodeToString(data)
		return out, nil
	}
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
