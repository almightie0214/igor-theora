package main

import (
	"net/http"

	"github.com/almightie0214/igor-theora/core/fileio"
)

func (a *consoleAPI) revealFile(r *http.Request) (any, error) {
	if r.Host != a.addr {
		return nil, &apiError{403, "원격에서는 탐색기를 열 수 없음"}
	}
	var body struct{ Path string }
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	path, err := a.conversations.FilePath(r.PathValue("id"), body.Path)
	if err != nil {
		return nil, clientError(err)
	}
	f, _, err := fileio.OpenRegular(path)
	if err != nil {
		return nil, clientError(err)
	}
	defer f.Close()
	return okResult(reveal(path))
}
