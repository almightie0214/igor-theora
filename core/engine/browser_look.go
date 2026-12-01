package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
)

var taskLookName = regexp.MustCompile(`^r[0-9]+-[0-9]+\.(png|jpg)$`)

func (e *Engine) taskLook(taskDir, run string) func(context.Context, agent.LookRequest) (string, codex.Image, error) {
	dir := filepath.Join(taskDir, "look")
	next := 1
	return func(ctx context.Context, args agent.LookRequest) (string, codex.Image, error) {
		if err := ctx.Err(); err != nil {
			return "", codex.Image{}, err
		}
		if args.Path != "" || args.URL != "" || (args.Image != nil) == (args.Evidence != "") {
			return "", codex.Image{}, errors.New("Task look requires browser image or evidence only")
		}
		if args.Image == nil {
			if !taskLookName.MatchString(args.Evidence) {
				return "", codex.Image{}, errors.New("invalid Task look evidence name")
			}
			data, err := fileio.ReadFile(filepath.Join(dir, args.Evidence))
			if err != nil {
				return "", codex.Image{}, err
			}
			image, err := checkImage(data, filepath.Ext(args.Evidence))
			return args.Evidence, image, err
		}
		ext := ""
		switch args.Image.Mime {
		case "image/png":
			ext = ".png"
		case "image/jpeg":
			ext = ".jpg"
		}
		image, err := checkImage(args.Image.Data, ext)
		if err != nil {
			return "", codex.Image{}, err
		}
		if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
			return "", codex.Image{}, err
		}
		name := fmt.Sprintf("r%s-%d%s", run, next, ext)
		if err := fileio.WriteFile(filepath.Join(dir, name), image.Data, 0600); err != nil {
			return "", codex.Image{}, err
		}
		next++
		return name, image, nil
	}
}

func checkImage(data []byte, ext string) (codex.Image, error) {
	mime := "image/png"
	if strings.EqualFold(ext, ".jpg") || strings.EqualFold(ext, ".jpeg") {
		mime = "image/jpeg"
	} else if !strings.EqualFold(ext, ".png") {
		return codex.Image{}, errors.New("look requires PNG or JPEG")
	}
	if err := store.CheckImage(mime, data); err != nil {
		return codex.Image{}, err
	}
	return codex.Image{Mime: mime, Data: data}, nil
}
