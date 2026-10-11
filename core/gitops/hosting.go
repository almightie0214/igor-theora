package gitops

import (
	"context"
	"encoding/json"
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

func (h GitHub) OpenPR(ctx context.Context, base, head string) (int, string, bool, bool, []CommandResult, error) {
	r, err := h.run(ctx, "pr", "list", "--base", base, "--head", head, "--state", "open", "--json", "number,url,isDraft")
	records := []CommandResult{r}
	if err != nil {
		return 0, "", false, false, records, err
	}
	var prs []struct {
		Number  int    `json:"number"`
		URL     string `json:"url"`
		IsDraft bool   `json:"isDraft"`
	}
	if err := json.Unmarshal([]byte(r.Stdout), &prs); err != nil {
		return 0, "", false, false, records, fmt.Errorf("decode gh pr list: %w", err)
	}
	if len(prs) == 0 {
		return 0, "", false, false, records, nil
	}
	pr := prs[0]
	if pr.Number <= 0 || pr.URL == "" {
		return 0, "", false, false, records, errors.New("gh pr list lacks number or url")
	}
	return pr.Number, pr.URL, pr.IsDraft, true, records, nil
}

func (h GitHub) CreatePR(ctx context.Context, base, head, title, bodyFile string) (int, string, []CommandResult, error) {
	r, err := h.run(ctx, "pr", "create", "--draft", "--base", base, "--head", head, "--title", title, "--body-file", bodyFile)
	records := []CommandResult{r}
	if err != nil {
		return 0, "", records, err
	}
	n, link, err := createdNumber(r.Stdout, "pull")
	return n, link, records, err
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

func (h GitHub) CommentPR(ctx context.Context, n int, bodyFile string) ([]CommandResult, error) {
	r, err := h.run(ctx, "pr", "comment", strconv.Itoa(n), "--body-file", bodyFile)
	return []CommandResult{r}, err
}

func (h GitHub) PRHead(ctx context.Context, n int) (string, []CommandResult, error) {
	r, err := h.run(ctx, "pr", "view", strconv.Itoa(n), "--json", "headRefOid")
	records := []CommandResult{r}
	if err != nil {
		return "", records, err
	}
	var pr struct {
		Head string `json:"headRefOid"`
	}
	if err := json.Unmarshal([]byte(r.Stdout), &pr); err != nil {
		return "", records, fmt.Errorf("decode gh PR head: %w", err)
	}
	if err := commitID(pr.Head); err != nil {
		return "", records, fmt.Errorf("gh PR head: %w", err)
	}
	return pr.Head, records, nil
}

func (h GitHub) PRState(ctx context.Context, n int) (string, []CommandResult, error) {
	r, err := h.run(ctx, "pr", "view", strconv.Itoa(n), "--json", "state")
	records := []CommandResult{r}
	if err != nil {
		return "", records, err
	}
	var pr struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal([]byte(r.Stdout), &pr); err != nil {
		return "", records, fmt.Errorf("decode gh PR state: %w", err)
	}
	switch pr.State {
	case "OPEN", "CLOSED", "MERGED":
		return pr.State, records, nil
	default:
		return "", records, errors.New("gh PR state is invalid")
	}
}

func (h GitHub) ReadyPR(ctx context.Context, n int) ([]CommandResult, error) {
	r, err := h.run(ctx, "pr", "ready", strconv.Itoa(n))
	return []CommandResult{r}, err
}

// MergePR returns both command records, including a failed merge or view.
func (h GitHub) MergePR(ctx context.Context, n int, head string) (string, []CommandResult, error) {
	if len(head) != 40 {
		return "", nil, errors.New("expected a 40-character commit object id")
	}
	if err := commitID(head); err != nil {
		return "", nil, err
	}
	r, err := h.run(ctx, "pr", "merge", strconv.Itoa(n), "--merge", "--match-head-commit", head)
	records := []CommandResult{r}
	if err != nil {
		return "", records, err
	}
	r, err = h.run(ctx, "pr", "view", strconv.Itoa(n), "--json", "mergeCommit")
	records = append(records, r)
	if err != nil {
		return "", records, err
	}
	var pr struct {
		MergeCommit struct {
			OID string `json:"oid"`
		} `json:"mergeCommit"`
	}
	if err := json.Unmarshal([]byte(r.Stdout), &pr); err != nil {
		return "", records, fmt.Errorf("decode gh PR merge commit: %w", err)
	}
	if err := commitID(pr.MergeCommit.OID); err != nil {
		return "", records, fmt.Errorf("gh PR merge commit: %w", err)
	}
	return pr.MergeCommit.OID, records, nil
}
