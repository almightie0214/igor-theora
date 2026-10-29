package config

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func checkGoBuildRoot(t *testing.T, root, other, second string) {
	executable := filepath.Join(t.TempDir(), "go.exe")
	toolchain := filepath.Join(t.TempDir(), "selected toolchain")
	env := []string{"GOENV=off", "GOTOOLCHAIN=auto", "PATH=chosen", "GOROOT=original"}
	for _, test := range []struct {
		name, dir, work string
		argv            []string
	}{
		{"build", root, root, []string{executable, "build", "./..."}},
		{"test C", other, root, []string{executable, "-C", root, "test", "./..."}},
		{"command C", root, second, []string{executable, "run", "-C=" + second, "./cmd/theora"}},
		{"list compile", root, root, []string{executable, "list", "-export", "./..."}},
		{"foreign", other, "", []string{executable, "test", "./..."}},
		{"noncompiling", root, "", []string{executable, "list", "./..."}},
		{"nonGo", root, "", []string{"node", "test"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			called := false
			got, err := GoBuildRoot(test.dir, test.argv, env, func(dir string, argv, received []string) (string, error) {
				called = true
				if dir != test.work || !reflect.DeepEqual(argv, []string{executable, "env", "GOROOT"}) || !reflect.DeepEqual(received, env) {
					t.Errorf("lookup changed command/cwd/environment: %s %q %q", dir, argv, received)
					return "", errors.New("wrong lookup")
				}
				return toolchain + "\r\n", nil
			})
			want := toolchain
			if test.work == "" {
				want = ""
			}
			if err != nil || got != want || called != (test.work != "") {
				t.Fatalf("root=%q err=%v lookup=%t", got, err, called)
			}
		})
	}
	for _, output := range []string{"", "\n", "relative\n", toolchain + "\nextra\n", toolchain + "\x00"} {
		_, err := GoBuildRoot(root, []string{executable, "test", "./..."}, env, func(string, []string, []string) (string, error) { return output, nil })
		if err == nil {
			t.Errorf("invalid toolchain root accepted: %q", output)
		}
	}
	_, err := GoBuildRoot(root, []string{executable, "test", "./..."}, env, func(string, []string, []string) (string, error) { return "", context.Canceled })
	if !errors.Is(err, context.Canceled) {
		t.Fatal("lookup lost cancellation", err)
	}
}
