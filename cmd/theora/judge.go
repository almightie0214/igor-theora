package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

var errRunJudgeKey = errors.New("judge에는 .theora/config/typesafe-auth.json의 api_key가 필요하다")

func runJudge(cfg config.Config) (engine.Judge, error) {
	if cfg.Judge == nil {
		return nil, nil
	}
	key := readJudgeKey(cfg.Project.Path)
	if key == "" && cfg.Judge.URL == "" {
		return nil, errRunJudgeKey
	}
	return codex.Judge{Model: cfg.Judge.Model, URL: cfg.Judge.URL, Key: key}, nil
}

// readJudgeKey returns the api_key of typesafe-auth.json, or "" when the file
// is missing, malformed, or blank.
func readJudgeKey(project string) string {
	data, err := os.ReadFile(filepath.Join(project, ".theora", "config", "typesafe-auth.json"))
	var auth struct {
		Key string `json:"api_key"`
	}
	if err != nil || json.Unmarshal(data, &auth) != nil || strings.TrimSpace(auth.Key) == "" {
		return ""
	}
	return auth.Key
}
