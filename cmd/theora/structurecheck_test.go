package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStructurecheckSubcommandPropagatesExit(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module github.com/almightie0214/igor-theora\n\ngo 1.26\n")
	for _, path := range []string{"cmd/structurecheck", "internal/structurecheck"} {
		source := filepath.Join("..", "..", filepath.FromSlash(path))
		if err := os.CopyFS(filepath.Join(dir, filepath.FromSlash(path)), os.DirFS(source)); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(dir, "hard.go"), "package example\nfunc nested() {\n"+strings.Repeat("if true {\n", 5)+strings.Repeat("}\n", 5)+"}\n")
	code, out, stderr := invoke(t, dir, "structurecheck")
	if code != 1 || !strings.Contains(out, "hard.go") || !strings.Contains(out, `"hard"`) {
		t.Fatalf("hard violation: %d %s %s", code, out, stderr)
	}
	// A subsequent failed build must not execute an old checker binary.
	writeTestFile(t, filepath.Join(dir, "cmd", "structurecheck", "main.go"), "package main\ninvalid syntax\n")
	code, out, stderr = invoke(t, dir, "structurecheck")
	if code != 1 || out != "" || !strings.Contains(stderr, "syntax error") {
		t.Fatalf("build failure: %d %s %s", code, out, stderr)
	}
	entries, err := os.ReadDir(filepath.Join(dir, ".theora", "scratch"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("checker scratch leak: %v %v", entries, err)
	}
}
