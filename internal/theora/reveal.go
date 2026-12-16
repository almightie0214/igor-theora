package theora

import (
	"net/http"
	"os/exec"

	"github.com/almightie0214/igor-theora/core/fileio"
)

func (a *consoleAPI) filePath(r *http.Request) (any, error) {
	path, err := a.conversations.FilePath(r.PathValue("id"), r.URL.Query().Get("path"))
	return map[string]string{"path": path}, clientError(err)
}

func (a *consoleAPI) revealFile(r *http.Request) (any, error) {
	if r.Host != a.addr {
		return nil, &apiError{403, "원격에서는 탐색기를 열 수 없음"}
	}
	var body struct{ Path string }
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	var path string
	_, err := a.look(func(r *http.Request) (any, error) {
		var err error
		path, err = a.conversations.FilePath(r.PathValue("id"), body.Path)
		if err != nil {
			return nil, clientError(err)
		}
		f, _, err := fileio.OpenRegular(path)
		if err != nil {
			return nil, clientError(err)
		}
		return nil, f.Close()
	})(r)
	if err != nil {
		return nil, err
	}
	return okResult(openForUser(revealCommand(path), a.inApp))
}

// User applications outlive the console, unlike workers and their tools.
func openForUser(cmd *exec.Cmd, inApp bool) error {
	if inApp {
		detachUserProgram(cmd)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
