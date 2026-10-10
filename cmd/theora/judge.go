package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

// judgeSettings is the theora.json judge, or Jev by default when the key is absent (§17.43).
func judgeSettings(j *config.Judge) *config.Judge {
	if j == nil {
		return &config.Judge{Provider: "typesafe", Model: "jev-latest"}
	}
	return j
}

// runJudge never blocks startup: a judge that is off or has no key fails open per call.
func runJudge(cfg config.Config) engine.Judge {
	return liveJudge{project: cfg.Project.Path, settings: judgeSettings(cfg.Judge)}
}

// liveJudge reads the console toggle and key on every call, so a change in the
// settings screen applies to the running engine (§17.43).
type liveJudge struct {
	project  string
	settings *config.Judge
}

func (j liveJudge) client() codex.Judge {
	return codex.Judge{Model: j.settings.Model, URL: j.settings.URL, Key: readJudgeKey(j.project)}
}

func (j liveJudge) Ready() bool { return judgeActive(j.project, j.settings) }

func (j liveJudge) Revision() string {
	sum := sha256.Sum256([]byte(readJudgeKey(j.project)))
	return hex.EncodeToString(sum[:])
}

// Nouls and Choice check the toggle and key again at the call, so a switch
// between the engine's check and the request still sends nothing.
func (j liveJudge) Nouls(ctx context.Context, state string, qs []codex.JudgeQuestion) (map[string]float64, codex.JudgeUsage, error) {
	if !j.Ready() {
		return nil, codex.JudgeUsage{}, engine.ErrJudgeOff
	}
	return j.client().Nouls(ctx, state, qs)
}

func (j liveJudge) Choice(ctx context.Context, state string, q codex.JudgeChoice) (string, float64, codex.JudgeUsage, error) {
	if !j.Ready() {
		return "", 0, codex.JudgeUsage{}, engine.ErrJudgeOff
	}
	return j.client().Choice(ctx, state, q)
}

// judgeActive is the toggle on and a key, or a judge.url server that may need none.
func judgeActive(project string, j *config.Judge) bool {
	return judgeEnabled(project) && (readJudgeKey(project) != "" || j.URL != "")
}

// judgeEnabled reads judge.json {"enabled": bool}; a missing or unreadable file is on.
func judgeEnabled(project string) bool {
	data, err := os.ReadFile(filepath.Join(project, ".theora", "config", "judge.json"))
	var toggle struct {
		Enabled *bool `json:"enabled"`
	}
	if err != nil || json.Unmarshal(data, &toggle) != nil || toggle.Enabled == nil {
		return true
	}
	return *toggle.Enabled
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
