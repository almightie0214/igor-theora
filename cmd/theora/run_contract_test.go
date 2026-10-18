package main

import (
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"os"
	"testing"
	"time"
)

func boolCount(value bool) int {
	if value {
		return 1
	}
	return 0
}

func writeProviderLogin(t *testing.T, path, name, tag string, expires, stamp time.Time) {
	data, err := json.Marshal(codex.Auth{Provider: name, AccessToken: tag + "-access", RefreshToken: tag + "-refresh", AccountID: tag + "-account", UserAgent: "claude-cli/" + tag, ExpiresAt: expires})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, string(data))
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}
