package incident

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestProcessStoreExclusiveLeaseAndReopen(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	first, err := OpenProcessStore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := OpenProcessStore(ctx, dir); err == nil {
		second.Close()
		first.Close()
		t.Fatal("duplicate Maestro writer")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := OpenProcessStore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestProcessStoreLiteralURICharacters(t *testing.T) {
	want := "/tmp/maestro?one#two/maestro.sqlite3"
	u, err := url.Parse(processDatabaseDSN(want))
	if err != nil || u.Path != want || u.RawQuery != "" || u.Fragment != "" {
		t.Fatal("database path became URI options", u, err)
	}
	names := []string{"literal#fragment"}
	if runtime.GOOS != "windows" {
		names = append(names, "literal?query")
	}
	for _, name := range names {
		dir := filepath.Join(t.TempDir(), name)
		s, err := OpenProcessStore(context.Background(), dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "maestro.sqlite3")); err != nil {
			t.Fatal("database outside leased directory", err)
		}
	}
}
