package main

import (
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

func projectBranch(r *http.Request) (any, error) {
	dir := r.URL.Query().Get("repo")
	if !filepath.IsAbs(dir) {
		return nil, &apiError{400, "프로젝트 절대 경로가 필요함"}
	}
	exe, err := gitops.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(r.Context(), exe, "symbolic-ref", "--quiet", "--short", "HEAD")
	cmd.Dir = dir
	cmd.Env = slices.DeleteFunc(os.Environ(), func(s string) bool { return strings.HasPrefix(strings.ToUpper(s), "GIT_") })
	out, err := cmd.Output()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
			return nil, clientError(err)
		}
	}
	return map[string]string{"branch": strings.TrimSpace(string(out))}, nil
}
