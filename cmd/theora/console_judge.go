package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

const judgeModelsURL = "https://api.typesafe.ai/v1/models"
const googleModelsURL = "https://generativelanguage.googleapis.com/v1beta/models"

type judgeKeyService struct {
	file, endpoint, header, prefix                                string
	checkError, statusError, connectError, saveError, deleteError string
}

func (c *consoleControl) judgeService(name string) (judgeKeyService, bool) {
	services := map[string]judgeKeyService{
		"typesafe": {"typesafe-auth.json", c.judgeModels, "Authorization", "Bearer ", "TypeSafe 키 확인 실패", "TypeSafe 키 확인 실패 (HTTP %d)", "TypeSafe 연결 실패", "TypeSafe 키 저장 실패", "TypeSafe 키 삭제 실패"},
		"google":   {googleAuthFile, c.googleModels, "x-goog-api-key", "", "Google 키 확인 실패", "Google 키 확인 실패 (HTTP %d)", "Google 연결 실패", "Google 키 저장 실패", "Google 키 삭제 실패"},
	}
	if name == "" {
		name = "typesafe"
	}
	service, ok := services[name]
	return service, ok
}

func consoleJudgeWriteRoutes() []consoleRoute {
	body := consoleRouteBody{media: "application/json", limit: 64 * 1024}
	set := func(c *consoleControl, _ context.Context, path string, data []byte, _ consoleTarget) (consoleRow, int, error) {
		return c.judgeSet(path, data)
	}
	return []consoleRoute{
		consolePostRoute("/retrieval/save", false, false, body, func(c *consoleControl, _ context.Context, _ string, data []byte, target consoleTarget) (consoleRow, int, error) {
			return c.retrievalSave(data, target)
		}),
		consolePostRoute("/judge/delete", false, false, body, set),
		consolePostRoute("/judge/enabled", false, false, body, set),
		consolePostRoute("/judge/key", false, false, body, func(c *consoleControl, ctx context.Context, _ string, data []byte, _ consoleTarget) (consoleRow, int, error) {
			return c.judgeKey(ctx, data)
		}),
		consolePostRoute("/judge/cap", false, false, body, func(c *consoleControl, _ context.Context, _ string, data []byte, target consoleTarget) (consoleRow, int, error) {
			return c.judgeCap(data, target)
		}),
		consolePostRoute("/judge/settings", false, false, body, func(c *consoleControl, _ context.Context, _ string, data []byte, target consoleTarget) (consoleRow, int, error) {
			return c.judgeSave(data, target)
		}),
	}
}

func (c *consoleControl) judgeSave(data []byte, target consoleTarget) (consoleRow, int, error) {
	var input struct {
		Mode     string `json:"mode"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
		URL      string `json:"url"`
		Revision string `json:"revision"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	settings := config.Judge{Provider: "typesafe", Model: "jev-preview"}
	switch input.Mode {
	case "jev":
	case "google":
		settings.Provider, settings.Model = "google", "gemini-decision-1"
	case "local":
		if strings.TrimSpace(input.URL) == "" {
			return nil, 400, errors.New("judge.url must not be empty for local mode")
		}
		settings.Model, settings.URL = input.Model, input.URL
	case "chat":
		if input.Provider == "typesafe" || input.Provider == "google" {
			return nil, 400, errors.New("judge.provider must be a chat provider")
		}
		settings.Provider, settings.Model = input.Provider, input.Model
	default:
		return nil, 400, errors.New("judge.mode must be jev, local, chat or google")
	}
	revision, changed, err := config.SaveJudge(settingsPath(), settings, input.Revision)
	return c.judgeSaved(target, input.Revision, revision, changed, err)
}

func (c *consoleControl) judgeCap(data []byte, target consoleTarget) (consoleRow, int, error) {
	var input struct {
		Cap      json.RawMessage `json:"monthly_usd_cap"`
		Revision string          `json:"revision"`
	}
	var capUSD float64
	if decodeConsole(data, &input) != nil || len(input.Cap) > 0 && (string(input.Cap) == "null" || json.Unmarshal(input.Cap, &capUSD) != nil || math.IsNaN(capUSD) || math.IsInf(capUSD, 0) || capUSD < 0) {
		return nil, 400, errors.New(lang.Text(lang.Current(), "월 상한은 0 이상의 유한한 금액이어야 합니다."))
	}
	if len(input.Cap) == 0 {
		settings, err := consoleSettings(c.home)
		if err != nil {
			return nil, 500, err
		}
		if settings["revision"] != input.Revision {
			return nil, 409, config.ErrConfigChanged
		}
		return consoleRow{"previous_revision": input.Revision, "revision": settings["revision"], "snapshot_revision": settings["revision"], "judge": settings["judge"], "retrieval": settings["retrieval"]}, 200, nil
	}
	revision, changed, err := config.SaveJudgeCap(settingsPath(), capUSD, input.Revision)
	return c.judgeSaved(target, input.Revision, revision, changed, err)
}

func (c *consoleControl) judgeSaved(target consoleTarget, previous, revision string, changed bool, err error) (consoleRow, int, error) {
	if err != nil {
		code := 400
		if errors.Is(err, config.ErrConfigChanged) {
			code = 409
		}
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			code = 500
		}
		return nil, code, err
	}
	c.wakeEngine(c.home, target.Wake)
	if changed {
		c.signals.change(c.home, []string{"login"})
	}
	result, err := consoleSettings(c.home)
	if err != nil {
		return nil, 500, err
	}
	return consoleRow{"previous_revision": previous, "revision": revision, "snapshot_revision": result["revision"], "judge": result["judge"], "retrieval": result["retrieval"]}, 200, nil
}

func consoleJudge(settings *config.Judge, retrieval *config.Retrieval) (consoleRow, error) {
	settings = judgeSettings(settings)
	dir := secretsDir()
	mode := "chat"
	if settings.Provider == "typesafe" {
		mode = "local"
		if settings.URL == "" {
			mode = "jev"
		}
	}
	if settings.Provider == "google" {
		mode = "google"
	}
	ready, err := judgeActive(context.Background(), dir, settings)
	if err != nil {
		return nil, err
	}
	judge := liveJudge{dir: dir, settings: settings}
	unused := []string{}
	for _, purpose := range []string{"lessons", "relevant_files", "memory", "assistant_review", "assistant_detect", "uicheck"} {
		embedding := retrieval != nil && retrieval.Method == "embedding" && (purpose == "lessons" || purpose == "relevant_files" || purpose == "memory")
		if embedding || !ready || !judge.Supports(purpose) {
			unused = append(unused, purpose)
		}
	}
	return consoleRow{"mode": mode, "provider": settings.Provider, "model": settings.Model, "url": settings.URL, "monthly_usd_cap": settings.MonthlyUSDCap, "key": readJudgeKey(dir) != "", "google_key": readAPIKey(dir, googleAuthFile) != "", "enabled": judgeEnabled(), "console_url": judgeConsoleHome, "google_console_url": "https://aistudio.google.com/apikey", "ready": ready, "unused": unused}, nil
}

// Keys are verified against their own service and never reach a response or an error.
func (c *consoleControl) judgeKey(ctx context.Context, data []byte) (consoleRow, int, error) {
	language := lang.Current()
	var input struct {
		Key     string `json:"key"`
		Service string `json:"service"`
	}
	if decodeConsole(data, &input) != nil || input.Key == "" || len(input.Key) > 1024 {
		return nil, 400, errors.New(lang.Text(language, "API 키 형식 오류"))
	}
	service, ok := c.judgeService(input.Service)
	if !ok {
		return nil, 400, errors.New("unknown key service")
	}
	for _, r := range input.Key {
		if r <= ' ' || r > '~' {
			return nil, 400, errors.New(lang.Text(language, "API 키 형식 오류"))
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, service.endpoint, nil)
	if err != nil {
		return nil, 500, errors.New(lang.Text(language, service.checkError))
	}
	req.Header.Set(service.header, service.prefix+input.Key)
	// A redirect is not a key check: its 3xx is the answer, not the landing page.
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 502, errors.New(lang.Text(language, service.connectError))
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 400, fmt.Errorf(lang.Text(language, service.statusError), resp.StatusCode)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	dir := secretsDir()
	before := readAPIKey(dir, service.file)
	if writeConfigJSON(dir, service.file, map[string]string{"api_key": input.Key}) != nil {
		return nil, 500, errors.New(lang.Text(language, service.saveError))
	}
	if before != input.Key {
		c.signals.change(c.home, []string{"login"})
	}
	return consoleRow{}, 200, nil
}

// Deletes the key or writes the judge.json toggle; the running engine reads both on its next judge call (§12.9).
func (c *consoleControl) judgeSet(path string, data []byte) (consoleRow, int, error) {
	language := lang.Current()
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	var deletion struct {
		Service string `json:"service"`
	}
	if path == "/judge/delete" && decodeConsole(data, &deletion) != nil || path == "/judge/enabled" && (decodeConsole(data, &input) != nil || input.Enabled == nil) {
		return nil, 400, errors.New(lang.Text(language, "Jev 요청 형식 오류"))
	}
	service, ok := c.judgeService(deletion.Service)
	if !ok {
		return nil, 400, errors.New("unknown key service")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if path == "/judge/delete" {
		dir := secretsDir()
		before := readAPIKey(dir, service.file)
		if err := os.Remove(filepath.Join(dir, service.file)); err != nil {
			if !os.IsNotExist(err) {
				return nil, 500, errors.New(lang.Text(language, service.deleteError))
			}
		} else if before != "" {
			c.signals.change(c.home, []string{"login"})
		}
		return consoleRow{}, 200, nil
	}
	before := judgeEnabled()
	if writeConfigJSON(settingsDir(), "judge.json", map[string]bool{"enabled": *input.Enabled}) != nil {
		return nil, 500, errors.New(lang.Text(language, "Jev 설정 저장 실패"))
	}
	if before != *input.Enabled {
		c.signals.change(c.home, []string{"login"})
	}
	return consoleRow{"enabled": *input.Enabled}, 200, nil
}
