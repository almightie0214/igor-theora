package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func lessonFile(t *testing.T, f *fixture, name string) string {
	data, err := os.ReadFile(filepath.Join(f.dir, ".theora", "lessons", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
