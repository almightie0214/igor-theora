package lang_test

import (
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"os"
	"path/filepath"
	"testing"
)

func TestLanguageInHome(t *testing.T) {
	home := testdir.Home(t)
	dir := filepath.Join(home, "config")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "language.json"), []byte("{\"language\":\"en\"}"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := lang.Current(); got != "en" {
		t.Fatal(got)
	}
}
