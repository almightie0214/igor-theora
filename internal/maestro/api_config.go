package maestro

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
)

// APIConfig is fixed launch configuration. The watchdog does not parse domain
// settings, open owner databases, issue grants, or consume session credentials.
type APIConfig struct {
	Path        string
	Capacity    int
	Port        int
	LocalNoAuth bool
	Session     *os.File
	PeerSession *os.File
}

func ResolveAPIConfig(path string, capacity, port int, bypass bool, handle uint64) (*APIConfig, error) {
	if path == "" {
		if capacity != 0 || port != 0 || bypass || handle != 0 {
			return nil, errors.New("API options require api-config")
		}
		return nil, nil
	}
	if capacity < 1 || port < 0 || port > 65535 || bypass == (handle != 0) {
		return nil, errors.New("API requires positive capacity, valid port and either private session pipe or explicit local-no-auth")
	}
	path, err := absolutePath(path, "API configuration")
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("API configuration must be a regular file")
	}
	c := &APIConfig{Path: path, Capacity: capacity, Port: port, LocalNoAuth: bypass}
	if !bypass {
		c.Session, err = privateAPIPipe(handle)
	}
	return c, err
}

func privateAPIPipe(handle uint64) (*os.File, error) {
	fd := uintptr(handle)
	if handle == 0 || uint64(fd) != handle || fd == os.Stdin.Fd() || fd == os.Stdout.Fd() || fd == os.Stderr.Fd() {
		return nil, errors.New("separate inherited session pipe required")
	}
	f := os.NewFile(fd, "api-session-channel")
	if f == nil {
		return nil, errors.New("invalid session channel")
	}
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		f.Close()
		return nil, errors.New("session channel must be a pipe")
	}
	return f, nil
}

func configureAPIChild(command *exec.Cmd, c *APIConfig) error {
	if c == nil {
		return nil
	}
	if !c.LocalNoAuth && c.Session == nil {
		return errors.New("private API session pipe required")
	}
	command.Args = append(command.Args, "--api-config", c.Path, "--capacity", strconv.Itoa(c.Capacity), "--port", strconv.Itoa(c.Port))
	if c.LocalNoAuth {
		command.Args = append(command.Args, "--local-no-auth")
	} else {
		handle := inheritAPISession(command, c.Session)
		command.Args = append(command.Args, "--session-channel", strconv.FormatUint(uint64(handle), 10))
	}
	if c.PeerSession != nil {
		handle := inheritAPISession(command, c.PeerSession)
		command.Args = append(command.Args, "--maestro-channel", strconv.FormatUint(uint64(handle), 10))
	}
	return nil
}
