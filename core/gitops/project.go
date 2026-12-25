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
// and safe.directory list. What it runs of the programs that the repository
// itself names is policy's to say. Only variables that would point Git at another
// repository, index or object store are dropped; a caller may add its own.
// Git never recurses into a submodule here: its Git folder and settings are
// the model's to write. Status still checks a submodule for dirty files unless
// its call says --ignore-submodules, and fetch and push say so themselves,
// because a .gitmodules entry overrides the configuration for them.
func ProjectCommand(ctx context.Context, repo string, args ...string) (*exec.Cmd, error) {
	return repositoryCommand(ctx, repo, false, args...)
}

// repositoryCommand is ProjectCommand, or with asked for a command that a person asked for although its name does not tell.
func repositoryCommand(ctx context.Context, repo string, asked bool, args ...string) (*exec.Cmd, error) {
	places, err := findPlaces(repo)
	if err != nil {
		return nil, err
	}
	args, env, err := places.policy(ctx, asked, args)
	if err != nil {
		return nil, err
	}
	cmd, err := projectCommand(ctx, repo, args...)
	if err == nil {
		cmd.Env = append(cmd.Env, env...)
	}
	return cmd, err
}

// FolderCommand is ProjectCommand for a repository by its Git folder, with work for its checkout: it may be one that Git
// does not find from there, or one whose checkout is gone.
func FolderCommand(ctx context.Context, folder, work string, args ...string) (*exec.Cmd, error) {
	folder, err := realPath(folder)
	if err != nil {
		return nil, err
	}
	places, err := placesOf(place{}, folder)
	if err != nil {
		return nil, err
	}
	places.work = work
	args, env, err := places.policy(ctx, false, args)
	if err != nil {
		return nil, err
	}
	cmd, err := projectCommand(ctx, work, append([]string{"--git-dir=" + folder, "--work-tree=" + work}, args...)...)
	if err == nil {
		cmd.Env = append(cmd.Env, env...)
	}
	return cmd, err
}

// English has Git answer in the words that Theora reads. What it starts still reads text as UTF-8.
var English = []string{"LC_ALL=C.UTF-8", "LANGUAGE="}

// projectCommand has Git, and the SSH that it starts, fail where they would ask on a terminal: nobody would see that and
// answer. The window that the person has chosen to be asked in still asks.
func projectCommand(ctx context.Context, repo string, args ...string) (*exec.Cmd, error) {
	exe, err := Executable()
	if err != nil {
		return nil, err
	}
	// Some calls write the project's files into Task folders deeper than the project.
	cmd := Command(ctx, exe, append([]string{"-c", LongPaths}, args...)...)
	cmd.Dir = repo
	cmd.Env = slices.DeleteFunc(os.Environ(), func(s string) bool {
		key, _, _ := strings.Cut(strings.ToUpper(s), "=")
		return slices.Contains([]string{"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE"}, key)
	})
	cmd.Env = append(append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "SSH_ASKPASS_REQUIRE=force"), English...)
	if os.Getenv("SSH_ASKPASS") == "" {
		cmd.Env = append(cmd.Env, "SSH_ASKPASS=theora-has-nobody-to-ask")
	}
	return cmd, nil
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
// turn. next gives the name (empty to stop) and bytes to keep (-1 for all).
// Drain the rest even when only the ID or a preview is needed.
func ReadObjects(cmd *exec.Cmd, next func([]Object) (string, int)) ([]Object, error) {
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
		name, limit := next(objects)
		if name == "" {
			break
		}
		var object Object
		if _, err = fmt.Fprintln(in, name); err == nil {
			object, err = readObject(read, limit)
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

func readObject(r *bufio.Reader, limit int) (Object, error) {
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
	if limit < 0 || limit > size {
		limit = size
	}
	data := make([]byte, limit)
	if _, err := io.ReadFull(r, data); err != nil {
		return Object{}, err
	}
	if _, err := io.CopyN(io.Discard, r, int64(size-limit)+1); err != nil {
		return Object{}, err
	}
	return Object{ID: fields[0], Type: fields[1], Mode: fields[3], Data: data}, nil
}
