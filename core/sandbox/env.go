package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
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

func overlapsRoot(path string, roots []string) bool {
	return slices.ContainsFunc(roots, func(base string) bool { return underRoot(path, base) || underRoot(base, path) })
}

func resolvedRoots(paths []string) ([]string, error) {
	var roots []string
	for _, root := range paths {
		path, err := resolved(root)
		if err != nil {
			return nil, err
		}
		roots = append(roots, normalizedRoot(path))
	}
	return roots, nil
}
func (env Env) validate(p Policy) error {
	writable, err := resolvedRoots(p.AllowWrite)
	if err != nil {
		return err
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

func (env Env) prepare() (map[string]string, error) {
	vars := map[string]string{}
	if err := preparePaths(env.State, vars, statePaths); err != nil {
		return nil, err
	}
	if err := preparePaths(env.Cache, vars, map[string]string{
		"GOCACHE": "go-build", "GOMODCACHE": "go-mod", "GOTMPDIR": "go-tmp", "NPM_CONFIG_CACHE": "npm", "PIP_CACHE_DIR": "pip", "CARGO_HOME": "cargo",
	}); err != nil {
		return nil, err
	}
	// Task folders hold project file names deeper than the project does.
	if err := os.WriteFile(filepath.Join(env.State, ".gitconfig"), []byte("[safe]\n\tdirectory = *\n[core]\n\tlongpaths = true\n"), 0600); err != nil {
		return nil, err
	}
	return vars, verifyEnv(vars)
}

func childEnv(defaults, extra map[string]string) ([]string, error) {
	env := os.Environ()
	for key, value := range extra {
		if key == "" || strings.ContainsAny(key, "=\x00") || strings.ContainsRune(value, 0) {
			return nil, fmt.Errorf("invalid environment variable %q", key)
		}
		if _, ok := defaults[envKey(key)]; ok {
			return nil, fmt.Errorf("worker manages environment variable %s", key)
		}
		env = append(env, key+"="+value)
	}
	for key, value := range defaults {
		env = append(env, key+"="+value)
	}
	return env, nil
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

func verifyEnv(vars map[string]string) error {
	actual, err := childVariables(vars)
	if err != nil {
		return err
	}
	for key, value := range vars {
		if actual[key] != value {
			return fmt.Errorf("child environment probe failed for %s", key)
		}
	}
	return nil
}

// Apply the same exclusion to conversation and Task policies. The two
// private directories of the worker itself are the only allowed exceptions.
func (p *Policy) protectState(env Env) (*os.Root, error) {
	parent, err := fileio.SandboxStateParent()
	if err != nil {
		return nil, err
	}
	reserved := normalizedRoot(parent)
	cover, external := false, false
	for _, root := range slices.Concat(p.AllowWrite, p.AllowCreate) {
		path, err := resolved(root)
		if err != nil {
			return nil, err
		}
		path = normalizedRoot(path)
		// A replaced parent can redirect the worker paths outside the
		// reserved tree. Check the original name as well as its target.
		named := normalizedRoot(root)
		if underRoot(path, reserved) || underRoot(named, reserved) {
			if path != named {
				return nil, fmt.Errorf("워커 상태 부모 %s · 기록 %s: 경로가 바뀜 %s → %s", parent, filepath.Join(env.Home, "data", "sandbox-parent.id"), root, path)
			}
			external = true
			if root != env.State && root != env.Cache {
				return nil, fmt.Errorf("워커 전용 상태 폴더에 쓰기 권한을 줄 수 없음: %s", root)
			}
		}
		if underRoot(reserved, path) {
			cover = true
		}
	}
	if !cover && !external {
		return nil, nil
	}
	root, err := OpenStateParent(env.Home, parent, !external)
	if err != nil {
		return nil, err
	}
	if cover {
		p.DenyWrite = append(p.DenyWrite, parent)
	}
	return root, nil
}
