package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

// judgeFallback is retried once when the configured model fails for any
// reason but the key (401), so a withdrawn preview degrades to the stable
// release instead of failing open (§12.9).
const judgeFallback = "jev-latest"

// judgeSettings is the theora.json judge, or Jev preview by default when the key is absent (§12.9).
func judgeSettings(j *config.Judge) *config.Judge {
	if j == nil {
		return &config.Judge{Provider: "typesafe", Model: "jev-preview"}
	}
	return j
}

// runJudge never blocks startup: a judge that is off or has no key fails open per call.
func runJudge(cfg config.Config) engine.Judge {
	return liveJudge{project: cfg.Project.Path, settings: judgeSettings(cfg.Judge)}
}

// liveJudge reads the console toggle and key on every call, so a change in the
// settings screen applies to the running engine (§12.9).
type liveJudge struct {
	project  string
	settings *config.Judge
}

// client reads the key once; ok is false when Jev is off or keyless, so the
// check and the request use the same key snapshot.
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

// keyedJudgeError carries the revision of the key a failed request was sent
// with, so a 401 stops that key and not one saved meanwhile (§12.9).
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

// Nouls checks the toggle and key again at the call, so a switch
// between the engine's check and the request still sends nothing.
func (j liveJudge) Nouls(ctx context.Context, state string, qs []codex.JudgeQuestion) (map[string]float64, codex.JudgeUsage, error) {
	return j.NoulsImages(ctx, state, nil, qs)
}

// NoulsImages sends a judging request with images under the same toggle, key
// snapshot and single jev-latest retry as Nouls (§12.9).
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
