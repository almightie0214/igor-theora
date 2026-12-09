package conversation

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

var extensions = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

func prepareWord(text string, images []codex.Image) (store.HumanWord, error) {
	w := store.HumanWord{Body: text, Images: []string{}}
	if strings.TrimSpace(text) == "" && len(images) == 0 {
		return w, errors.New("메시지가 비어 있음")
	}
	for _, img := range images {
		ext := extensions[img.Mime]
		if len(img.Data) > 10<<20 || ext == "" || http.DetectContentType(img.Data) != img.Mime {
			return w, errors.New("이미지는 파일마다 10MiB 이하의 PNG·JPEG·GIF·WebP여야 함")
		}
		w.Images = append(w.Images, rand.Text()+ext)
	}
	return w, nil
}
func saveImages(dir string, names []string, images []codex.Image) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if len(images) == 0 {
		return nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll("images", 0700); err != nil {
		return err
	}
	for i, name := range names {
		if err := root.WriteFile(filepath.Join("images", name), images[i].Data, 0600); err != nil {
			return errors.Join(err, discardImages(dir, names[:i+1]))
		}
	}
	return nil
}
func discardImages(dir string, names []string) error {
	if len(names) == 0 {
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
	for _, name := range names {
		if rm := root.Remove(filepath.Join("images", name)); rm != nil && !errors.Is(rm, os.ErrNotExist) {
			err = errors.Join(err, rm)
		}
	}
	return err
}
func readImage(dir, name string) (codex.Image, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name {
		return codex.Image{}, os.ErrNotExist
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return codex.Image{}, err
	}
	defer root.Close()
	f, err := root.Open(filepath.Join("images", name))
	if err != nil {
		return codex.Image{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (10<<20)+1))
	if err != nil {
		return codex.Image{}, err
	}
	mime := http.DetectContentType(data)
	if ext := extensions[mime]; len(data) > 10<<20 || ext == "" || ext != filepath.Ext(name) {
		return codex.Image{}, fmt.Errorf("지원하지 않는 이미지: %s", name)
	}
	return codex.Image{Mime: mime, Data: data}, nil
}
