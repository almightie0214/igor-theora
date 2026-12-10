package gitops

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
)

func ProjectCommand(ctx context.Context, repo string, args ...string) (*exec.Cmd, error) {
	exe, err := Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = repo
	cmd.Env = slices.DeleteFunc(os.Environ(), func(s string) bool {
		key, _, _ := strings.Cut(strings.ToUpper(s), "=")
		return strings.HasPrefix(key, "GIT_") && key != "GIT_CEILING_DIRECTORIES"
	})
	cmd.Env = append(cmd.Env, "LC_ALL=C")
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
