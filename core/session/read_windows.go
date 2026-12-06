package session

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	_ "golang.org/x/image/webp"
)

var imageFormats = map[string]string{".jpg": "jpeg", ".jpeg": "jpeg", ".png": "png", ".gif": "gif", ".webp": "webp"}

func (s *conversation) read(path string) (string, *Report) {
	format := imageFormats[strings.ToLower(filepath.Ext(path))]
	var limit int64
	if format != "" {
		limit = 5 << 20
	}
	data, err := s.Tools.Executor.ReadFile(path, limit)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	s.work = &WorkFact{Action: "read", Path: path}
	if format == "" {
		return string(data), nil
	}
	if int64(len(data)) > limit {
		return "error: image exceeds 5 MiB", nil
	}
	cfg, actual, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || actual != format {
		return fmt.Sprintf("error: invalid %s image", format), nil
	}
	if cfg.Width > 2000 || cfg.Height > 2000 {
		return "error: image dimensions exceed 2000 pixels", nil
	}
	item := message(path)
	item.Images = []codex.Image{{Mime: "image/" + format, Data: data}}
	s.images = append(s.images, item)
	return path, nil
}
