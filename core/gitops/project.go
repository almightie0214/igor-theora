package gitops

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

// Command keeps Git's console hidden when launched by a GUI process.
func Command(ctx context.Context, exe string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, exe, args...)
	hideWindow(cmd)
	return cmd
}

// ProjectCommand runs Git in a user's repository as the user's own Git would:
// with the user's environment, global, included and repository configuration
// and safe.directory list. Only variables that would point Git at another
// repository, index or object store are dropped; a caller may add its own.
// Git never recurses into a submodule here: its Git folder and settings are
// the model's to write. Status still checks a submodule for dirty files unless
// its call says --ignore-submodules, and fetch and push say so themselves,
// because a .gitmodules entry overrides the configuration for them.
func ProjectCommand(ctx context.Context, repo string, args ...string) (*exec.Cmd, error) {
	exe, err := Executable()
	if err != nil {
		return nil, err
	}
	// Some calls write the project's files into Task folders deeper than the project.
	cmd := Command(ctx, exe, append([]string{"-c", LongPaths, "-c", "submodule.recurse=false"}, args...)...)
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

// BatchFormat makes cat-file --batch also print the tree mode of an object
// named by path.
const BatchFormat = "--batch=%(objectname) %(objecttype) %(objectsize) %(objectmode)"

// Object is one cat-file --batch answer. ID is empty when the name was not found.
type Object struct {
	ID, Type, Mode string
	Data           []byte
}

// ReadObjects asks one `cat-file BatchFormat` process (cmd) for objects in
// turn: next returns the name to ask after the answers so far, or false to stop.
func ReadObjects(cmd *exec.Cmd, next func([]Object) (string, bool)) ([]Object, error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var objects []Object
	read := bufio.NewReader(out)
	for err == nil {
		name, ok := next(objects)
		if !ok {
			break
		}
		var object Object
		if _, err = fmt.Fprintln(in, name); err == nil {
			object, err = readObject(read)
			objects = append(objects, object)
		}
	}
	in.Close()
	_, _ = io.Copy(io.Discard, read)
	if waitErr := cmd.Wait(); waitErr != nil {
		return nil, CommandError(cmd.Args[1:], waitErr, stderr.Bytes())
	}
	return objects, err
}

func readObject(r *bufio.Reader) (Object, error) {
	header, err := r.ReadString('\n')
	if err != nil {
		return Object{}, err
	}
	header = strings.TrimSuffix(header, "\n")
	if strings.HasSuffix(header, " missing") || strings.HasSuffix(header, " ambiguous") {
		return Object{}, nil
	}
	fields := strings.Split(header, " ")
	if len(fields) != 4 {
		return Object{}, fmt.Errorf("git cat-file: unexpected answer %q", header)
	}
	size, err := strconv.Atoi(fields[2])
	if err != nil {
		return Object{}, fmt.Errorf("git cat-file: unexpected answer %q", header)
	}
	data := make([]byte, size+1) // the content and a newline
	if _, err := io.ReadFull(r, data); err != nil {
		return Object{}, err
	}
	return Object{ID: fields[0], Type: fields[1], Mode: fields[3], Data: data[:size]}, nil
}
