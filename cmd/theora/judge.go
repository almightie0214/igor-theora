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
	data, err := os.ReadFile(filepath.Join(cfg.Project.Path, ".theora", "config", "typesafe-auth.json"))
	var auth struct {
		Key string `json:"api_key"`
	}
	if err == nil {
		err = json.Unmarshal(data, &auth)
	}
	if err != nil || strings.TrimSpace(auth.Key) == "" {
		if cfg.Judge.URL == "" {
			return nil, errRunJudgeKey
		}
		auth.Key = ""
	}
	return codex.Judge{Model: cfg.Judge.Model, URL: cfg.Judge.URL, Key: auth.Key}, nil
}
