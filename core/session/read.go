package session

import (
	"bytes"
	"errors"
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

func (s *conversation) read(path string) (text string, failed bool) {
	format := imageFormats[strings.ToLower(filepath.Ext(path))]
	var limit int64
	if format != "" {
		limit = maxImageBytes
	}
	data, err := s.Tools.Executor.ReadFile(path, limit)
	if err != nil {
		return "error: " + err.Error(), true
	}
	s.work = &WorkFact{Action: "read", Path: path}
	if format == "" {
		return string(data), false
	}
	if err := s.addImage(path, format, data); err != nil {
		return "error: " + err.Error(), true
	}
	return path, false
}

const maxImageBytes = 5 << 20

func (s *conversation) addImage(label, format string, data []byte) error {
	if len(data) > maxImageBytes {
		return errors.New("image exceeds 5 MiB")
	}
	cfg, actual, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || actual != format || imageFormats["."+actual] != actual {
		return fmt.Errorf("invalid %s image", format)
	}
	if cfg.Width > 2000 || cfg.Height > 2000 {
		return errors.New("image dimensions exceed 2000 pixels")
	}
	if s.toolImage == nil {
		s.toolImage = new(message(label))
	}
	s.toolImage.Images = append(s.toolImage.Images, codex.Image{Mime: "image/" + format, Data: data})
	return nil
}
