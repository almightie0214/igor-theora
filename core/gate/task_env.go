package gate

import (
	"fmt"
	"os"
)

func taskEnvironment(overrides map[string]string) ([]string, func() error, error) {
	root := overrides["TMPDIR"]
	if root == "" {
		return nil, nil, fmt.Errorf("task environment requires run temporary directory")
	}
	dir, err := os.MkdirTemp(root, "gh-")
	if err != nil {
		return nil, nil, fmt.Errorf("create gh configuration directory: %w", err)
	}
	env := Environment(overrides)
	env = append(env, "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=credential.helper", "GIT_CONFIG_VALUE_0=", "GH_CONFIG_DIR="+dir)
	return env, func() error { return os.RemoveAll(dir) }, nil
}
