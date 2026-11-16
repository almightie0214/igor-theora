package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

func setAuthFileTime(t *testing.T, provider string, stamp time.Time) {
	dir, err := config.SecretsDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, provider+"-auth.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}
