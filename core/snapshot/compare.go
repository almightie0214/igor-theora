package snapshot

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
)

type FileCount struct {
	Path    string `json:"path"`
	Added   *int   `json:"added"`
	Deleted *int   `json:"deleted"`
}
type Comparison struct {
	Files     []FileCount `json:"files,omitempty"`
	Patch     string      `json:"patch,omitempty"`
	Truncated bool        `json:"truncated"`
}

// Compare reads an existing internal repository after the run workspace has been removed.
func Compare(ctx context.Context, dir, from, to, file string) (Comparison, error) {
	var result Comparison
	if err := checkID(from); err != nil {
		return result, err
	}
	if err := checkID(to); err != nil {
		return result, err
	}
	if _, err := os.Stat(filepath.Join(dir, "snapshot-empty-config")); err != nil {
		return result, err
	}
	git, err := gitops.Executable()
	if err != nil {
		return result, err
	}
	r := Repo{dir: dir, git: git}
	r.setEnv()
	args := []string{"--literal-pathspecs", "diff-tree", "-r", "--no-commit-id", "--no-renames", "--no-ext-diff", "--no-textconv", from + "^{tree}", to + "^{tree}"}
	if file != "" {
		if !filepath.IsLocal(file) || file == "." || filepath.ToSlash(filepath.Clean(file)) != file {
			return result, errors.New("올바르지 않은 파일 경로")
		}
		out := patchBuffer{limit: 256 << 10}
		err := r.run(ctx, &out, append(args, "-p", "--", file)...)
		result.Patch, result.Truncated = out.buf.String(), out.truncated
		return result, err
	}
	out, err := r.output(ctx, append(args, "--numstat", "-z", "--")...)
	if err != nil {
		return result, err
	}
	result.Files, err = parseCounts(out)
	return result, err
}
func parseCounts(out []byte) ([]FileCount, error) {
	files := []FileCount{}
	for row := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if row == "" {
			continue
		}
		fields := strings.SplitN(row, "\t", 3)
		if len(fields) != 3 {
			return nil, errors.New("diff 파일 통계 형식 오류")
		}
		f := FileCount{Path: fields[2]}
		if fields[0] != "-" {
			a, err := strconv.Atoi(fields[0])
			if err != nil {
				return nil, err
			}
			d, err := strconv.Atoi(fields[1])
			if err != nil {
				return nil, err
			}
			f.Added, f.Deleted = &a, &d
		}
		files = append(files, f)
	}
	return files, nil
}
