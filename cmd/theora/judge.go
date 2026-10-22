package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

// Retried once on any non-401 failure, so a withdrawn preview degrades instead of failing open (§12.9).
const judgeFallback = "jev-latest"

func judgeSettings(j *config.Judge) *config.Judge {
	if j == nil {
		return &config.Judge{Provider: "typesafe", Model: "jev-preview"}
	}
	return j
}

// Off or keyless fails open per call, so startup is not blocked (§12.9).
func runJudge(cfg config.Config) engine.Judge {
	return liveJudge{project: cfg.Project.Path, settings: judgeSettings(cfg.Judge)}
}

// Reads the toggle and key on every call, so a settings change applies without a restart (§12.9).
type liveJudge struct {
	project  string
	settings *config.Judge
}

// One key read, so the activity check and the request share a snapshot (§12.9).
func (j liveJudge) client() (codex.Judge, bool) {
	key := readJudgeKey(j.project)
	ok := judgeEnabled(j.project) && (key != "" || j.settings.URL != "")
	return codex.Judge{Model: j.settings.Model, URL: j.settings.URL, Key: key}, ok
}

func (j liveJudge) Ready() bool { _, ok := j.client(); return ok }

func (j liveJudge) Revision() string { return keyRevision(readJudgeKey(j.project)) }

// keyRevision names a key without exposing it.
func keyRevision(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// A 401 stops the key this request used, not one saved meanwhile (§12.9).
type keyedJudgeError struct {
	err      error
	revision string
}

func (e keyedJudgeError) Error() string       { return e.err.Error() }
func (e keyedJudgeError) Unwrap() error       { return e.err }
func (e keyedJudgeError) KeyRevision() string { return e.revision }

func keyedErr(c codex.Judge, err error) error {
	if err == nil {
		return nil
	}
	return keyedJudgeError{err: err, revision: keyRevision(c.Key)}
}

// Rechecks at the call, so a switch after the engine's check still sends nothing.
func (j liveJudge) Nouls(ctx context.Context, state string, qs []codex.JudgeQuestion) (map[string]float64, codex.JudgeUsage, error) {
	return j.NoulsImages(ctx, state, nil, qs)
}

// Images share the toggle, key snapshot, and single jev-latest retry (§12.9).
func (j liveJudge) NoulsImages(ctx context.Context, state any, images map[string]codex.JudgeImage, qs []codex.JudgeQuestion) (map[string]float64, codex.JudgeUsage, error) {
	c, ok := j.client()
	if !ok {
		return nil, codex.JudgeUsage{}, engine.ErrJudgeOff
	}
	answers, usage, err := c.NoulsImages(ctx, state, images, qs)
	var status *codex.JudgeStatusError
	if err != nil && c.Model != judgeFallback && ctx.Err() == nil && !(errors.As(err, &status) && status.Status == http.StatusUnauthorized) {
		c.Model = judgeFallback
		var more codex.JudgeUsage
		answers, more, err = c.NoulsImages(ctx, state, images, qs)
		usage.Requests += more.Requests
		usage.InputTokens += more.InputTokens
	}
	return answers, usage, keyedErr(c, err)
}

// A judge.url server may be active with no key.
func judgeActive(project string, j *config.Judge) bool {
	return judgeEnabled(project) && (readJudgeKey(project) != "" || j.URL != "")
}

// A missing or unreadable judge.json is on.
func judgeEnabled(project string) bool {
	data, err := os.ReadFile(settingsFileIn(project, "judge.json"))
	var toggle struct {
		Enabled *bool `json:"enabled"`
	}
	if err != nil || json.Unmarshal(data, &toggle) != nil || toggle.Enabled == nil {
		return true
	}
	return *toggle.Enabled
}

func readJudgeKey(project string) string {
	data, err := os.ReadFile(settingsFileIn(project, "typesafe-auth.json"))
	var auth struct {
		Key string `json:"api_key"`
	}
	if err != nil || json.Unmarshal(data, &auth) != nil || strings.TrimSpace(auth.Key) == "" {
		return ""
	}
	return auth.Key
}
