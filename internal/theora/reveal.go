package theora

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// programFiles are the endings of the files their own program may open. Windows runs a file that is
// a program or a script when told to open it, and one with macros can run them, so the rest are only
// shown in the file manager.
var programFiles = []string{
	"png", "jpg", "jpeg", "gif", "webp", "bmp", "tif", "tiff", "heic",
	"pdf", "docx", "xlsx", "pptx", "odt", "ods", "odp", "hwp", "hwpx",
	"mp3", "wav", "flac", "m4a", "ogg", "mp4", "webm", "mov", "mkv", "avi",
}

func (a *consoleAPI) onThisPC(r *http.Request) error {
	if r.Host != a.addr {
		return &apiError{403, lang.Errorf("원격에서는 이 PC의 프로그램을 열 수 없음")}
	}
	return nil
}

func (a *consoleAPI) filePath(r *http.Request) (any, error) {
	path, err := a.conversations.FilePath(r.PathValue("id"), r.URL.Query().Get("path"))
	return map[string]string{"path": path}, clientError(err)
}

// revealFile opens a file or a folder outside the console: a folder and what cannot be opened in the
// file manager, text, and a folder that is asked for there, in the person's editor, another file in its
// own program, or its change in the one that their Git compares with. It answers which it was.
func (a *consoleAPI) revealFile(r *http.Request) (any, error) {
	if err := a.onThisPC(r); err != nil {
		return nil, err
	}
	var body struct {
		Path, As string
		Line     int
	}
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	if body.As == "compare" {
		git, args, err := a.conversations.CompareOutside(r.Context(), r.PathValue("id"), body.Path)
		if err == nil {
			err = openCommand(git, args)
		}
		return map[string]string{"as": body.As}, clientError(err)
	}
	if !slices.Contains([]string{"folder", "editor", "program"}, body.As) {
		return nil, &apiError{400, lang.Errorf("알 수 없는 여는 방법: %q", body.As)}
	}
	var path string
	folder := false
	_, err := a.look(func(r *http.Request) (any, error) {
		var err error
		path, err = a.conversations.FilePath(r.PathValue("id"), body.Path)
		if err != nil {
			return nil, clientError(err)
		}
		if folder, err = isFolder(path); errors.Is(err, os.ErrNotExist) {
			return nil, &apiError{404, lang.Errorf("없는 경로: %s", body.Path)}
		}
		if err != nil || folder {
			return nil, clientError(err)
		}
		if body.As != "editor" {
			f, _, err := fileio.OpenRegular(path)
			if err != nil {
				return nil, clientError(err)
			}
			return nil, f.Close()
		}
		file, err := a.conversations.File(r.PathValue("id"), path)
		if file.Binary || file.Type != "" {
			body.As = "folder"
		}
		return nil, clientError(err)
	})(r)
	if err != nil {
		return nil, err
	}
	switch {
	case folder && (body.As != "editor" || len(installedEditors()) == 0):
		body.As, err = "folder", openFolder(path)
	case body.As == "folder":
		err = openFileManager(path)
	case body.As == "editor":
		if folder { // An editor tells one by its last letter.
			path += "/"
		}
		err = a.openEditor(path, body.Line)
	case !slices.Contains(programFiles, strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))):
		return nil, &apiError{400, lang.Errorf("실행될 수 있어 기본 프로그램으로 열지 않음: %s", filepath.Base(path))}
	default:
		err = openProgram(path)
	}
	return map[string]string{"as": body.As}, err
}

func isFolder(path string) (bool, error) {
	real, err := fileio.ResolveLinks(path)
	if err != nil {
		return false, err
	}
	info, err := os.Lstat(real)
	return err == nil && info.IsDir(), err
}

// openEditor opens text in the editor the person chose, or else the first that this computer has.
// Without any it is the program for plain text: told only to open the file, Windows would run a script.
func (a *consoleAPI) openEditor(path string, line int) error {
	c, _ := config.ReadConsole(a.home)
	editors := installedEditors()
	if len(editors) == 0 {
		return openText(path)
	}
	i := max(0, slices.IndexFunc(editors, func(e config.Editor) bool { return e.ID == c.Editor }))
	return openAddress(editorAddress(editors[i].ID, path, line))
}

// editorAddress is the address under which an editor opens a file at a line.
func editorAddress(editor, path string, line int) string {
	path = filepath.ToSlash(path)
	if editor == "idea" {
		return "idea://open?" + url.Values{"file": {path}, "line": {strconv.Itoa(max(1, line))}}.Encode()
	}
	if line > 0 {
		path += ":" + strconv.Itoa(line)
	}
	return (&url.URL{Scheme: editor, Host: "file", Path: "/" + strings.TrimPrefix(path, "/")}).String()
}

func installedEditors() []config.Editor {
	return slices.DeleteFunc(slices.Clone(config.Editors), func(e config.Editor) bool { return !opensAddresses(e.ID) })
}
