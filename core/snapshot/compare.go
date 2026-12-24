package snapshot

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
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

func comparisonRepo(dir string) (*Repo, error) {
	if _, err := os.Stat(filepath.Join(dir, "snapshot-empty-config")); err != nil {
		return nil, err
	}
	git, err := gitops.Executable()
	if err != nil {
		return nil, err
	}
	r := &Repo{dir: dir, git: git}
	r.setEnv(gitops.EmptyTree(""))
	return r, nil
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
	r, err := comparisonRepo(dir)
	if err != nil {
		return result, err
	}
	args := []string{"--literal-pathspecs", "diff-tree", "-r", "--no-commit-id", "--no-renames", "--no-ext-diff", "--no-textconv", from + "^{tree}", to + "^{tree}"}
	if file != "" {
		if !filepath.IsLocal(file) || file == "." || filepath.ToSlash(filepath.Clean(file)) != file {
			return result, lang.Errorf("올바르지 않은 파일 경로")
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

type Range struct{ From, To string }

// ChangedPaths compares each pair of snapshots in one Git process, preserving input order.
func ChangedPaths(ctx context.Context, dir string, ranges []Range) ([][]string, error) {
	if len(ranges) == 0 {
		return nil, nil
	}
	var input strings.Builder
	for _, span := range ranges {
		if err := checkID(span.From); err != nil {
			return nil, err
		}
		if err := checkID(span.To); err != nil {
			return nil, err
		}
		// diff-tree reads a commit followed by its comparison parent on stdin.
		input.WriteString(span.To + " " + span.From + "\n")
	}
	r, err := comparisonRepo(dir)
	if err != nil {
		return nil, err
	}
	args := []string{"diff-tree", "--stdin", "--always", "-r", "--no-renames", "--no-ext-diff", "--no-textconv", "--name-status", "-z"}
	cmd := r.command(ctx, args...)
	cmd.Stdin = strings.NewReader(input.String())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, gitops.CommandError(args, err, stderr.Bytes())
	}
	return parseChangedPaths(string(out), ranges)
}

func parseChangedPaths(out string, ranges []Range) ([][]string, error) {
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	paths := make([][]string, len(ranges))
	for i, span := range ranges {
		if len(fields) == 0 || fields[0] != span.To {
			return nil, errors.New("snapshot diff is missing its commit header")
		}
		fields = fields[1:]
		// --always emits a header even for identical trees. With renames
		// disabled, each one-letter status is followed by exactly one pathname.
		for len(fields) >= 2 && len(fields[0]) == 1 {
			paths[i] = append(paths[i], fields[1])
			fields = fields[2:]
		}
	}
	if len(fields) != 0 {
		return nil, errors.New("unexpected snapshot diff output")
	}
	return paths, nil
}

func parseCounts(out []byte) ([]FileCount, error) {
	files := []FileCount{}
	for row := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if row == "" {
			continue
		}
		fields := strings.SplitN(row, "\t", 3)
		if len(fields) != 3 {
			return nil, lang.Errorf("diff 파일 통계 형식 오류")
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
