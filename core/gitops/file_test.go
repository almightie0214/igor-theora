package gitops

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestFileAt(t *testing.T) {
	t.Parallel()
	r, dir, base := repository(t)
	ctx := context.Background()
	put(t, dir, "file", "uncommitted change\n")
	got, err := r.FileAt(ctx, base, "file")
	if err != nil || string(got) != "base\n" {
		t.Fatalf("committed file = %q, %v", got, err)
	}
	content := "\x00binary\r\nwith trailing whitespace \n"
	gate := `{"commands":[["go","test","./..."]]}` + "\n"
	put(t, dir, "nested/file with spaces", content)
	put(t, dir, "theora.gate.json", gate)
	gitTest(t, dir, "add", "-A")
	gitTest(t, dir, "commit", "-m", "add files")
	head := gitTest(t, dir, "rev-parse", "HEAD")
	t.Run("file contents", func(t *testing.T) {
		for name, want := range map[string]string{"nested/file with spaces": content, "theora.gate.json": gate} {
			got, err := r.FileAt(ctx, head, name)
			if err != nil || !bytes.Equal(got, []byte(want)) {
				t.Fatalf("FileAt(%q) = %q, %v", name, got, err)
			}
		}
	})
	t.Run("missing files", func(t *testing.T) {
		for _, name := range []string{"absent", "nested/missing", "file*", "theora.gate.json"} {
			if _, err := r.FileAt(ctx, base, name); !errors.Is(err, ErrFileNotFound) {
				t.Fatalf("missing %q at base: %v", name, err)
			}
		}
	})
	t.Run("other failures are not missing files", func(t *testing.T) {
		if _, err := r.FileAt(ctx, strings.Repeat("0", len(base)), "absent"); err == nil || errors.Is(err, ErrFileNotFound) {
			t.Fatalf("invalid commit reported as missing file: %v", err)
		}
		for _, name := range []string{"", "/file", "../file", "nested/../../file", "./file", "file\x00"} {
			if _, err := r.FileAt(ctx, base, name); err == nil || errors.Is(err, ErrFileNotFound) {
				t.Fatalf("invalid path %q: %v", name, err)
			}
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := r.FileAt(canceled, base, "absent"); !errors.Is(err, context.Canceled) || errors.Is(err, ErrFileNotFound) {
			t.Fatalf("canceled read: %v", err)
		}
	})
}
