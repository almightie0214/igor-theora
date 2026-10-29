package config

import (
	"fmt"
	"path/filepath"
	"strings"
)

type goBuildInput struct {
	command, start int
	work, root     string
	inherited      []string
}

func selectGoBuild(dir string, argv, env []string) (input goBuildInput, err error) {
	input.command, input.start, input.work, err = goBuildCommand(dir, argv)
	if err != nil || input.command == 0 {
		return input, err
	}
	command := argv[input.command]
	if command != "list" && !goCompiles(command, nil) {
		return input, nil
	}
	root, err := goModuleRoot(input.work)
	if err != nil || root == "" {
		return input, err
	}
	input.inherited, err = goInheritedArgs(env)
	if err != nil {
		return input, err
	}
	if goCompiles(command, append(append([]string(nil), input.inherited...), argv[input.start:]...)) {
		input.root = root
	}
	return input, nil
}

// GoBuildRoot uses the selected command's toolchain, not the parent's compiler path.
// The caller owns execution so cancellation and injected executors remain unchanged.
func GoBuildRoot(dir string, argv, env []string, lookup func(string, []string, []string) (string, error)) (string, error) {
	input, err := selectGoBuild(dir, argv, env)
	if err != nil || input.root == "" {
		return "", err
	}
	output, err := lookup(input.work, []string{argv[0], "env", "GOROOT"}, env)
	if err != nil {
		return "", fmt.Errorf("read Go toolchain root: %w", err)
	}
	root := strings.TrimSuffix(strings.TrimSuffix(output, "\n"), "\r")
	if strings.TrimSpace(root) == "" || strings.ContainsAny(root, "\r\n\x00") || !filepath.IsAbs(root) {
		return "", fmt.Errorf("Go toolchain root must be one nonempty absolute path")
	}
	return root, nil
}
