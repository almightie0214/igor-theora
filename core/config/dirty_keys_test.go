package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigRejectsDirtyWaitKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, key := range []string{"dirty_poll_interval", "dirty_wait_limit", "Dirty_Poll_Interval", "DIRTY_WAIT_LIMIT"} {
		for _, value := range []string{`"30s"`, `"24h"`, `null`, `0`, `false`} {
			data := `{"limits":{"` + key + `":` + value + `}}`
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "limits.dirty_poll_interval·dirty_wait_limit는 지운다") {
				t.Fatalf("Load(%s): %v", data, err)
			}
		}
	}
}
