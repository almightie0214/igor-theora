package config_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

func TestNoProgressLimit(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, "config"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		doc  string
		want time.Duration
	}{{"", 20 * time.Minute}, {`{"roles":{}}`, 20 * time.Minute}, {`{"no_progress_minutes":0}`, 20 * time.Minute}, {`{"no_progress_minutes":3}`, 3 * time.Minute}, {`{"no_progress_minutes":-1}`, 0}, {`{"no_progress_minutes":9223372036854775807}`, 0}} {
		if tc.doc != "" {
			if err := os.WriteFile(filepath.Join(home, "config", "theora.json"), []byte(tc.doc), 0600); err != nil {
				t.Fatal(err)
			}
		}
		got, err := config.NoProgressLimit(home, 20*time.Minute)
		if got != tc.want || (err != nil) != (tc.want == 0) {
			t.Fatalf("%q: %s, %v", tc.doc, got, err)
		}
	}
}
