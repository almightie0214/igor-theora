package session

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	_ "golang.org/x/image/webp"
)

var imageFormats = map[string]string{".jpg": "jpeg", ".jpeg": "jpeg", ".png": "png", ".gif": "gif", ".webp": "webp"}

func (s *conversation) read(e Executor, path string) (string, error) {
	format := imageFormats[strings.ToLower(filepath.Ext(path))]
	var limit int64
	if format != "" {
		limit = maxImageBytes
	}
	data, err := e.ReadFile(path, limit)
	if err != nil {
		return "", err
	}
	s.work = &WorkFact{Action: "read", Path: path}
	if format == "" {
		return string(data), nil
	}
	if err := s.addImage(path, format, data); err != nil {
		return "", err
	}
	return path, nil
}

const maxImageBytes = 5 << 20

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
	if s.toolImage == nil {
		s.toolImage = new(message(label))
	}
	s.toolImage.Images = append(s.toolImage.Images, codex.Image{Mime: "image/" + format, Data: data})
	return nil
}
