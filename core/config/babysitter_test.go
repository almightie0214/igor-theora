package config

import (
	"bytes"
	"log/slog"
	"os"
	"strings"
	"testing"
)

func TestBabysitterKeyIgnored(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(previous)
	for _, value := range []string{`{"provider":"codex","model":"old","effort":"high"}`, `[{"provider":"invalid","context_tokens":-1}]`, `42`, `"obsolete"`, `{}`, `null`, `{"model":null}`} {
		logs.Reset()
		path, cfg, revision := rolesFile(t, `{"roles":{"babysitter":`+value+`}}`)
		if strings.Count(logs.String(), `"level":"WARN"`) != 1 || !strings.Contains(logs.String(), "roles.babysitter는 더 이상 쓰이지 않는다") {
			t.Fatal(logs.String())
		}
		if _, err := SaveRoles(path, cfg.Roles, revision); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(data), `"babysitter"`) {
			t.Fatal(string(data), err)
		}
		logs.Reset()
		if _, err := Load(path); err != nil || logs.Len() != 0 {
			t.Fatal(err, logs.String())
		}
	}
}
