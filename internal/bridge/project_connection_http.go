package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type projectFolderCommand struct {
	Project flow.ProjectKey
	Path    string
}
type projectFolderView struct {
	Project    flow.ProjectKey
	Name, Path string
}
type projectFolderResult struct {
	Project    flow.ProjectKey
	Name, Path string
}

func (p *projectConnections) serveHTTP(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api/local-session" {
		return false
	}
	if !p.server.handler.allowLocalRequest(w, r) {
		return true
	}
	if r.Method != http.MethodPost || r.URL.RawQuery != "" {
		return false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		http.Error(w, "command too large", 413)
		return true
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	if strings.HasPrefix(r.URL.Path, "/api/projects/") {
		p.serveFolderCommand(w, r, raw)
		return true
	}
	var scope struct{ Project flow.ProjectKey }
	if json.Unmarshal(raw, &scope) == nil {
		if h := p.handler(scope.Project); h != nil && h != p.server.handler {
			h.ServeHTTP(w, r)
			return true
		}
	}
	return false
}

func (p *projectConnections) serveFolderCommand(w http.ResponseWriter, r *http.Request, raw []byte) {
	if r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "JSON required", 415)
		return
	}
	var execute func(context.Context, []byte) (any, error)
	switch r.URL.Path {
	case "/api/projects/query":
		execute = localCommand(func(ctx context.Context, _ struct{}) (any, error) {
			records, err := p.list(ctx)
			views := []projectFolderView{}
			for _, record := range records {
				views = append(views, projectFolderView{record.Project, record.Name, record.Path})
			}
			return struct{ Projects []projectFolderView }{views}, err
		})
	case "/api/projects/open":
		execute = localCommand(func(ctx context.Context, command projectFolderCommand) (any, error) {
			if (command.Project == "") == (command.Path == "") {
				return nil, errLocalJSON
			}
			record, err := p.open(ctx, command.Path, command.Project)
			return projectFolderResult{Project: record.Project, Name: record.Name, Path: record.Path}, err
		})
	case "/api/projects/directories":
		execute = localCommand(func(ctx context.Context, command struct{ Path string }) (any, error) {
			return p.directories(ctx, command.Path)
		})
	default:
		http.Error(w, "unknown route", 404)
		return
	}
	output, err := execute(r.Context(), raw)
	if err != nil {
		localAPIError(w, err, false)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(output)
}
