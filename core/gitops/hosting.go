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

// 인증은 gh가 맡고, Repo가 비어 있으면 gh 기본 저장소를 쓴다.
type GitHub struct {
	ProjectPath string
	Executable  string
	Repo        string
}

func (h GitHub) run(ctx context.Context, args ...string) (CommandResult, error) {
	if args[1] != "create" {
		n, err := strconv.Atoi(args[2])
		if err != nil || n <= 0 {
			return CommandResult{ExitCode: -1}, fmt.Errorf("%s number must be positive", args[0])
		}
	}
	if h.Repo != "" {
		args = append([]string{args[0], args[1], "--repo", h.Repo}, args[2:]...)
	}
	name := h.Executable
	if name == "" {
		var err error
		name, err = Executable("gh")
		if err != nil {
			return CommandResult{ExitCode: -1}, err
		}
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
	n, link, err := createdNumber(r.Stdout)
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

func createdNumber(output string) (int, string, error) {
	link := strings.TrimSpace(output)
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return 0, "", errors.New("gh create issues returned an invalid URL")
	}
	parts := strings.Split(strings.TrimRight(u.Path, "/"), "/")
	n, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil || n <= 0 || len(parts) < 4 || parts[len(parts)-2] != "issues" {
		return 0, "", errors.New("gh create URL lacks a issues number")
	}
	return n, link, nil
}
