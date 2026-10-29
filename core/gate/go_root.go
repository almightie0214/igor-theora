package gate

import (
	"context"
	"strings"
)

func commandGoRoot(ctx context.Context, dir string, argv, env []string, resolve func(context.Context, string, []string, []string) (string, error)) ([]string, error) {
	if resolve == nil {
		return env, nil
	}
	root, err := resolve(ctx, dir, argv, env)
	if err != nil || root == "" {
		return env, err
	}
	for i, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if strings.EqualFold(name, "GOROOT") {
			env[i] = "GOROOT=" + root
			return env, nil
		}
	}
	return append(env, "GOROOT="+root), nil
}
