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

// 인증은 gh가 맡고, Repo는 PR 호출을 Git 게시 대상에 고정한다.
type GitHub struct {
	ProjectPath string
	Executable  string
	Repo        string
}

func (h GitHub) Repository() string { return h.Repo }

func (h GitHub) run(ctx context.Context, args ...string) (CommandResult, bool, error) {
	if args[1] != "list" && args[1] != "create" {
		n, err := strconv.Atoi(args[2])
		if err != nil || n <= 0 {
			return CommandResult{ExitCode: -1}, false, fmt.Errorf("%s number must be positive", args[0])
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
			return CommandResult{ExitCode: -1}, false, err
		}
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = h.ProjectPath
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
	result, truncated, err := runCommand(ctx, cmd, outputLimit/2, "gh "+strings.Join(args[:2], " "))
	if err == nil && truncated && !(args[0] == "run" && args[1] == "view") {
		err = errors.New("gh output exceeded capture limit")
	}
	return result, truncated, err
}

func (h GitHub) CreateIssue(ctx context.Context, title, bodyFile string) (int, string, []CommandResult, error) {
	r, _, err := h.run(ctx, "issue", "create", "--title", title, "--body-file", bodyFile)
	records := []CommandResult{r}
	if err != nil {
		return 0, "", records, err
	}
	n, link, err := createdNumber(r.Stdout, "issues")
	return n, link, records, err
}

func (h GitHub) EditIssue(ctx context.Context, n int, bodyFile string) ([]CommandResult, error) {
	r, _, err := h.run(ctx, "issue", "edit", strconv.Itoa(n), "--body-file", bodyFile)
	return []CommandResult{r}, err
}

func (h GitHub) CommentIssue(ctx context.Context, n int, bodyFile string) ([]CommandResult, error) {
	r, _, err := h.run(ctx, "issue", "comment", strconv.Itoa(n), "--body-file", bodyFile)
	return []CommandResult{r}, err
}

func (h GitHub) CloseIssue(ctx context.Context, n int, comment string) ([]CommandResult, error) {
	args := []string{"issue", "close", strconv.Itoa(n)}
	if comment != "" {
		args = append(args, "--comment", comment)
	}
	r, _, err := h.run(ctx, args...)
	return []CommandResult{r}, err
}

type Pull struct {
	Number            int
	URL               string
	State             string
	HeadRefOid        string
	MergeCommit       *struct{ OID string }
	MergeStateStatus  string
	AutoMergeRequest  *struct{}
	IsCrossRepository bool
}

type PullCheck struct {
	Name, Bucket, Link string
}

const pullListLimit = 100

func pullBranches(base, head string) error {
	if strings.HasPrefix(base, "-") || strings.HasPrefix(head, "-") {
		return errors.New("PR branch starts with an option")
	}
	return nil
}

func (h GitHub) PullsForBranch(ctx context.Context, base, head string) ([]Pull, bool, []CommandResult, error) {
	if err := pullBranches(base, head); err != nil {
		return nil, false, nil, err
	}
	r, _, err := h.run(ctx, "pr", "list", "--base", base, "--head", head, "--state", "all", "--limit", strconv.Itoa(pullListLimit), "--json", "number,url,state,headRefOid,mergeCommit,mergeStateStatus,autoMergeRequest,isCrossRepository")
	if err != nil {
		return nil, false, []CommandResult{r}, err
	}
	pulls, incomplete, err := pullList(r.Stdout)
	return pulls, incomplete, []CommandResult{r}, err
}

func pullList(output string) ([]Pull, bool, error) {
	var pulls []Pull
	err := json.Unmarshal([]byte(output), &pulls)
	return pulls, len(pulls) >= pullListLimit, err
}

func (h GitHub) CreatePull(ctx context.Context, base, head, title, bodyFile string) (int, string, []CommandResult, error) {
	if err := pullBranches(base, head); err != nil {
		return 0, "", nil, err
	}
	if !strings.HasPrefix(head, "theora/") {
		return 0, "", nil, errors.New("PR head must start with theora/")
	}
	r, _, err := h.run(ctx, "pr", "create", "--base", base, "--head", head, "--title", title, "--body-file", bodyFile)
	records := []CommandResult{r}
	if err != nil {
		return 0, "", records, err
	}
	n, link, err := createdNumber(r.Stdout, "pull")
	return n, link, records, err
}

func (h GitHub) AutoMerge(ctx context.Context, n int, head string) ([]CommandResult, error) {
	if err := pullBranches("", head); err != nil {
		return nil, err
	}
	r, _, err := h.run(ctx, "pr", "merge", strconv.Itoa(n), "--auto", "--merge", "--match-head-commit", head)
	return []CommandResult{r}, err
}

func (h GitHub) DisableAutoMerge(ctx context.Context, n int) ([]CommandResult, error) {
	r, _, err := h.run(ctx, "pr", "merge", strconv.Itoa(n), "--disable-auto")
	return []CommandResult{r}, err
}

func (h GitHub) MergePull(ctx context.Context, n int, head string) ([]CommandResult, error) {
	if err := pullBranches("", head); err != nil {
		return nil, err
	}
	r, _, err := h.run(ctx, "pr", "merge", strconv.Itoa(n), "--merge", "--match-head-commit", head)
	return []CommandResult{r}, err
}

func (h GitHub) RequiredChecks(ctx context.Context, n int) ([]PullCheck, []CommandResult, error) {
	r, truncated, err := h.run(ctx, "pr", "checks", strconv.Itoa(n), "--required", "--json", "name,bucket,link")
	checks, err := pullChecks(r, truncated, err)
	return checks, []CommandResult{r}, err
}

func pullChecks(r CommandResult, truncated bool, err error) ([]PullCheck, error) {
	// gh는 JSON을 출력해도 검사 대기를 양수 exit code로 보고할 수 있다.
	if err != nil && (r.ExitCode <= 0 || truncated || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		return nil, err
	}
	var checks []PullCheck
	if decodeErr := json.Unmarshal([]byte(r.Stdout), &checks); decodeErr != nil {
		return nil, fmt.Errorf("gh pr checks JSON: %w", decodeErr)
	}
	return checks, nil
}

func (h GitHub) FailedLog(ctx context.Context, id int) (string, bool, []CommandResult, error) {
	r, truncated, err := h.run(ctx, "run", "view", strconv.Itoa(id), "--log-failed")
	return r.Stdout, truncated, []CommandResult{r}, err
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
