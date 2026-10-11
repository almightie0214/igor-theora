package gitops

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// GitHub invokes gh in the project root. Executable defaults to gh on PATH.
// Authentication and repository discovery belong to gh, not to Theora.
type GitHub struct {
	ProjectPath string
	Executable  string
}

func (h GitHub) run(ctx context.Context, args ...string) (CommandResult, error) {
	if args[1] != "list" && args[1] != "create" {
		n, err := strconv.Atoi(args[2])
		if err != nil || n <= 0 {
			return CommandResult{ExitCode: -1}, fmt.Errorf("%s number must be positive", args[0])
		}
	}
	name := h.Executable
	if name == "" {
		name = "gh"
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = h.ProjectPath
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
	result, truncated, err := runCommand(ctx, cmd, outputLimit/2, "gh "+strings.Join(args[:2], " "))
	if err == nil && truncated {
		err = errors.New("gh output exceeded capture limit")
	}
	return result, err
}

func (h GitHub) CreateIssue(ctx context.Context, title, bodyFile string) (int, string, []CommandResult, error) {
	r, err := h.run(ctx, "issue", "create", "--title", title, "--body-file", bodyFile)
	records := []CommandResult{r}
	if err != nil {
		return 0, "", records, err
	}
	n, link, err := createdNumber(r.Stdout, "issues")
	return n, link, records, err
}

func (h GitHub) EditIssue(ctx context.Context, n int, bodyFile string) ([]CommandResult, error) {
	r, err := h.run(ctx, "issue", "edit", strconv.Itoa(n), "--body-file", bodyFile)
	return []CommandResult{r}, err
}

func (h GitHub) CommentIssue(ctx context.Context, n int, bodyFile string) ([]CommandResult, error) {
	r, err := h.run(ctx, "issue", "comment", strconv.Itoa(n), "--body-file", bodyFile)
	return []CommandResult{r}, err
}

func (h GitHub) CloseIssue(ctx context.Context, n int, comment string) ([]CommandResult, error) {
	args := []string{"issue", "close", strconv.Itoa(n)}
	if comment != "" {
		args = append(args, "--comment", comment)
	}
	r, err := h.run(ctx, args...)
	return []CommandResult{r}, err
}

func createdNumber(output, kind string) (int, string, error) {
	link := strings.TrimSpace(output)
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return 0, "", fmt.Errorf("gh create %s returned an invalid URL", kind)
	}
	parts := strings.Split(strings.TrimRight(u.Path, "/"), "/")
	n, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil || n <= 0 || len(parts) < 4 || parts[len(parts)-2] != kind {
		return 0, "", fmt.Errorf("gh create URL lacks a %s number", kind)
	}
	return n, link, nil
}
