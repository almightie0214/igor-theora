package gitops

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// ProjectCommand runs Git in a user's repository as the user's own Git would:
// with the user's environment, global, included and repository configuration
// and safe.directory list. Only variables that would point Git at another
// repository, index or object store are dropped; a caller may add its own.
func ProjectCommand(ctx context.Context, repo string, args ...string) (*exec.Cmd, error) {
	exe, err := Executable()
	if err != nil {
		return nil, err
	}
	// Some calls write the project's files into Task folders deeper than the project.
	cmd := exec.CommandContext(ctx, exe, append([]string{"-c", LongPaths}, args...)...)
	cmd.Dir = repo
	cmd.Env = slices.DeleteFunc(os.Environ(), func(s string) bool {
		key, _, _ := strings.Cut(strings.ToUpper(s), "=")
		return slices.Contains([]string{"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE"}, key)
	})
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	return cmd, nil
}

func RegularTreeFile(ctx context.Context, repo, ref string, names ...string) (name, blob string, err error) {
	cmd, err := ProjectCommand(ctx, repo, append([]string{"ls-tree", "--full-tree", ref, "--"}, names...)...)
	if err != nil {
		return "", "", err
	}
	data, err := cmd.Output()
	if err != nil {
		return "", "", fmt.Errorf("%s의 파일 조회 실패: %w", ref, err)
	}
	// Git tree order puts AGENTS.md before CLAUDE.md.
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 4 && (fields[0] == "100644" || fields[0] == "100755") {
			return fields[3], fields[2], nil
		}
	}
	return "", "", nil
}
