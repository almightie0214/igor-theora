package sandbox

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/almightie0214/igor-theora/core/fileio"
	"golang.org/x/sys/windows"
)

var profileSecrets = []string{".theora"}

func startPlatform(ctx context.Context, executable, dir string, policy Policy, env Env, index string, secrets []string) (*Worker, error) {
	return startWithPorts(ctx, func(low, high int) (*Worker, error) {
		return start(ctx, executable, dir, policy, env, index, secrets, map[string]any{"windows": map[string][]int{"proxyPortRange": {low, high}}})
	})
}

func workerCommand(executable, name string) string { return fmt.Sprintf(`"%s" %s`, executable, name) }
func validExecutable(path string) bool {
	return filepath.IsAbs(path) && !strings.ContainsAny(path, "%!\"\r\n")
}

func launcherEnv() []string { return nil }

type requestChannel struct {
	writer *os.File
	name   string
}

func (c *requestChannel) attach(_ *exec.Cmd)  {}
func (c *requestChannel) Close() error        { return c.writer.Close() }
func openInput(name string) (*os.File, error) { return os.Open(name) }
func sandboxPipeACL() (string, error) {
	computer, err := os.Hostname()
	if err != nil {
		return "", err
	}
	sid, _, _, err := windows.LookupSID("", computer+`\srt-sandbox`)
	if err != nil {
		return "", err
	}
	return "(A;;GR;;;" + sid.String() + ")", nil
}

func requestPipe(_ string, sandboxed bool) (*requestChannel, error) {
	acl := "D:P(A;;GA;;;OW)"
	if sandboxed {
		extra, err := sandboxPipeACL()
		if err != nil {
			return nil, err
		}
		acl += extra
	}
	sd, err := windows.SecurityDescriptorFromString(acl)
	if err != nil {
		return nil, err
	}
	name := `\\.\pipe\theora-` + rand.Text()
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	h, err := windows.CreateNamedPipe(path, windows.PIPE_ACCESS_OUTBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE|windows.FILE_FLAG_OVERLAPPED,
		windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 65536, 0, 0, &sa)
	if err != nil {
		return nil, err
	}
	return &requestChannel{writer: os.NewFile(uintptr(h), name), name: name}, nil
}

func checkUnreadable(paths []string, optional bool) error {
	for _, path := range paths {
		p, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return err
		}
		// Request only read-data (list-directory for a directory).
		// A denial of some unrelated generic-read right isn't enough.
		f, err := windows.CreateFile(p, windows.FILE_READ_DATA,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err == nil {
			windows.CloseHandle(f)
			return fmt.Errorf("sandbox can read protected path %s", path)
		}
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !(optional && errors.Is(err, os.ErrNotExist)) {
			return fmt.Errorf("cannot verify protected path %s: %w", path, err)
		}
	}
	return nil
}

func writeWorkerFile(path string, data []byte) error { return fileio.WriteFile(path, data, 0666) }
