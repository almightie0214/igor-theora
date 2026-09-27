package studio

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// workspaceTool uses handle-relative traversal, not a check-then-open absolute
// path. The trusted allocator must keep runtime stores, secrets and mounts out of
// this tree. Create-only writes cannot mutate pre-existing hardlink targets.
func workspaceTool(workspace string, c ToolCall) ([]byte, error) {
	if err := validateWorkspacePath(workspace, c.Path); err != nil {
		return nil, err
	}
	parts := strings.Split(c.Path, "/")
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	prefix := ""
	for _, part := range parts {
		prefix = filepath.Join(prefix, part)
		info, e := root.Lstat(prefix)
		if os.IsNotExist(e) && c.Tool == "workspace.write" {
			break
		}
		if e != nil {
			return nil, e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("symlink denied")
		}
	}
	if c.Tool == "workspace.write" {
		return createWorkspaceFile(root, c)
	}
	return readWorkspaceFile(root, c)
}

// Read the bounded regular file through the validated root, then apply the
// optional byte range advertised by the native workspace.read contract.
func readWorkspaceFile(root *os.Root, c ToolCall) ([]byte, error) {
	f, err := root.Open(c.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxToolSourceBytes {
		return nil, errors.New("source is not a bounded regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxToolSourceBytes+1))
	if len(data) > MaxToolSourceBytes {
		return nil, errors.New("source too large")
	}
	if err != nil || c.Limit == 0 {
		return data, err
	}
	if c.Offset > len(data) {
		return nil, ErrConflict
	}
	return data[c.Offset : c.Offset+min(c.Limit, len(data)-c.Offset)], nil
}

var errFileWriteUnknown = errors.New("file write effect unknown")

var errParentsCreated = errors.New("parent directories were created")

func createWorkspaceFile(root *os.Root, c ToolCall) (data []byte, err error) {
	parents, err := createWorkspaceParents(root, c.Path)
	defer func() {
		if parents && err != nil {
			err = errors.Join(errParentsCreated, err)
		}
	}()
	if err != nil {
		return nil, err
	}
	f, err := root.OpenFile(c.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	if err = finishCreatedFile(f, c.Content); err != nil {
		return nil, err
	}
	return c.Content, nil
}

type createdFileWriter interface {
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

// Once open succeeded, write/sync/close failures cannot prove no file effect.
func finishCreatedFile(f createdFileWriter, content []byte) error {
	n, writeErr := f.Write(content)
	if writeErr == nil && n != len(content) {
		writeErr = io.ErrShortWrite
	}
	syncErr := f.Sync()
	closeErr := f.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return errors.Join(errFileWriteUnknown, err)
	}
	return nil
}

// Callers validate existing path components before this sequential creation.
func createWorkspaceParents(root *os.Root, name string) (created bool, err error) {
	parts := strings.Split(filepath.ToSlash(name), "/")
	prefix := ""
	for _, part := range parts[:len(parts)-1] {
		prefix = filepath.Join(prefix, part)
		if _, err = root.Lstat(prefix); err == nil {
			continue
		}
		if !os.IsNotExist(err) {
			return created, err
		}
		if err = root.Mkdir(prefix, 0700); err != nil {
			return created, err
		}
		created = true
	}
	return created, nil
}

func validateWorkspacePath(workspace, name string) error {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return errors.New("unsupported workspace platform")
	}
	if !filepath.IsAbs(workspace) {
		return errors.New("invalid workspace path")
	}
	return validateWorkspaceRelativePath(name)
}

func validateWorkspaceRelativePath(name string) error {
	if !filepath.IsLocal(name) || strings.ContainsAny(name, ":\\") {
		return errors.New("invalid workspace path")
	}
	parts := strings.Split(name, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".git") || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return errors.New("protected workspace path")
		}
	}
	return nil
}
