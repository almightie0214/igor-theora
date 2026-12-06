package sandbox

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// Resolve existing junctions even when the leaf directory has yet to be made.
func resolved(path string) (string, error) {
	path = filepath.Clean(path)
	p, err := filepath.EvalSymlinks(path)
	if errors.Is(err, os.ErrNotExist) && path != filepath.Dir(path) {
		parent, err := resolved(filepath.Dir(path))
		return filepath.Join(parent, filepath.Base(path)), err
	}
	return p, err
}

func (env Env) validate(p Policy) error {
	var writable []string
	for _, root := range p.AllowWrite {
		path, err := resolved(root)
		if err != nil {
			return err
		}
		writable = append(writable, normalizedRoot(path))
	}
	for _, root := range p.ReadOnly {
		path, err := resolved(root)
		if err != nil {
			return err
		}
		path = normalizedRoot(path)
		for _, base := range writable {
			if underRoot(path, base) || underRoot(base, path) {
				return fmt.Errorf("ReadOnly path %q overlaps AllowWrite root %q", root, base)
			}
		}
	}
	for _, dir := range []string{env.State, env.Cache} {
		if !filepath.IsAbs(dir) {
			return fmt.Errorf("state and cache must be absolute: %q", dir)
		}
		path, err := resolved(dir)
		if err != nil {
			return err
		}
		path = normalizedRoot(path)
		allowed := slices.ContainsFunc(writable, func(base string) bool { return underRoot(path, base) })
		if !allowed {
			return fmt.Errorf("state or cache outside AllowWrite: %s", dir)
		}
	}
	return nil
}

func (env Env) prepare(dir string) (map[string]string, error) {
	vars := map[string]string{}
	if err := preparePaths(env.State, vars, map[string]string{
		"USERPROFILE": ".", "HOME": ".", "APPDATA": filepath.Join("AppData", "Roaming"), "LOCALAPPDATA": filepath.Join("AppData", "Local"),
		"TEMP": "temp", "TMP": "temp",
	}); err != nil {
		return nil, err
	}
	if err := preparePaths(env.Cache, vars, map[string]string{
		"GOCACHE": "go-build", "GOMODCACHE": "go-mod", "GOTMPDIR": "go-tmp", "NPM_CONFIG_CACHE": "npm", "PIP_CACHE_DIR": "pip", "CARGO_HOME": "cargo",
	}); err != nil {
		return nil, err
	}
	if err := trustDirectory(filepath.Join(env.State, ".gitconfig"), dir); err != nil {
		return nil, err
	}
	return vars, verifyEnv(vars)
}

// trustDirectory records safe.directory in the child's global Git config (HOME
// is the state folder). Go tools that clear GIT_* variables still read it.
func trustDirectory(path, dir string) error {
	entry := "[safe]\n\tdirectory = \"" + filepath.ToSlash(dir) + "\"\n"
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if strings.Contains(string(data), entry) {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(entry)
	return errors.Join(err, f.Close())
}

func systemShell() (string, error) {
	dir, err := windows.GetSystemDirectory()
	return filepath.Join(dir, "cmd.exe"), err
}

func childEnv(defaults, extra map[string]string) ([]string, error) {
	env := os.Environ()
	for key, value := range extra {
		if key == "" || strings.ContainsAny(key, "=\x00") || strings.ContainsRune(value, 0) {
			return nil, fmt.Errorf("invalid environment variable %q", key)
		}
		if _, ok := defaults[strings.ToUpper(key)]; ok {
			return nil, fmt.Errorf("worker manages environment variable %s", key)
		}
		env = append(env, key+"="+value)
	}
	for key, value := range defaults {
		env = append(env, key+"="+value)
	}
	return env, nil
}

func verifyEnv(vars map[string]string) error {
	shell, err := systemShell()
	if err != nil {
		return err
	}
	cmd := exec.Command(shell, "/d", "/u", "/c", "set")
	cmd.Env, _ = childEnv(vars, nil)
	data, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("child environment probe: %w", err)
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(data[2*i:])
	}
	actual := map[string]string{}
	for line := range strings.SplitSeq(string(utf16.Decode(units)), "\r\n") {
		k, v, _ := strings.Cut(line, "=")
		actual[strings.ToUpper(k)] = v
	}
	for key, value := range vars {
		if actual[key] != value {
			return fmt.Errorf("child environment probe failed for %s", key)
		}
	}
	return nil
}

func preparePaths(base string, vars, paths map[string]string) error {
	if err := os.MkdirAll(base, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer root.Close()
	for key, rel := range paths {
		if err := root.MkdirAll(rel, 0700); err != nil {
			return fmt.Errorf("prepare %s: %w", key, err)
		}
		vars[key] = filepath.Join(base, rel)
	}
	return nil
}
