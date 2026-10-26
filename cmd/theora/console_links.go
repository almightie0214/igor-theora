package main

import (
	"context"

	"errors"
	"fmt"

	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

// Local Git metadata only; the console makes no hosting request.
func consoleRepoURL(ctx context.Context, project, branch string) (string, error) {
	return consoleRepoURLFromGit(ctx, project, branch, consoleGitMetadata)
}

func consoleRepoURLFromGit(ctx context.Context, project, branch string, metadata gitMetadata) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(project, ".git")); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	data, err := metadata(ctx, project, "for-each-ref", "--format=%(upstream:remotename)", "refs/heads/"+branch)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("read upstream remote: %w", err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return "", nil
	}
	data, err = metadata(ctx, project, "config", "--local", "--get", "remote."+strings.TrimSpace(string(data))+".url")
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 && len(exit.Stderr) == 0 {
			return "", nil
		}
		return "", fmt.Errorf("read remote URL: %w", err)
	}
	return consoleHostingURL(strings.TrimSpace(string(data))), nil
}

func consoleGitMetadata(ctx context.Context, project string, args ...string) ([]byte, error) {
	path, err := gitops.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = project
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	return cmd.Output()
}

func consoleHostingURL(raw string) string {
	if strings.HasPrefix(raw, "git@github.com:") {
		raw = "https://github.com/" + strings.TrimPrefix(raw, "git@github.com:")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "github.com" {
		return ""
	}
	parts := strings.Split(strings.Trim(strings.TrimSuffix(u.Path, ".git"), "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	return "https://github.com/" + strings.Join(parts, "/")
}

func consoleIssueLinks(goals []consoleRow, repo string) {
	for _, g := range goals {
		for _, kind := range []string{"issue"} {
			number := g[kind].(int)
			link := ""
			if repo != "" && number > 0 {
				segment := "issues"
				link = fmt.Sprintf("%s/%s/%d", repo, segment, number)
			}
			g[kind+"_url"] = link
		}
	}
}
