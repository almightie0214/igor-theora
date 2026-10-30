package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/config"
)

func consoleAssistantRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/settings/chat", method: http.MethodGet, shell: true},
		{path: "/api/assistant/avatar", method: http.MethodGet, fetchSite: true, serve: func(w http.ResponseWriter, r *http.Request, target consoleTarget, _ *consoleControl) {
			consoleAssistantAvatar(w, r, target.Path)
		}},
	}
}

func consoleAssistantWriteRoutes() []consoleRoute {
	body := consoleRouteBody{media: "application/json", limit: 64 * 1024}
	return []consoleRoute{
		consolePostRoute("/settings/assistant", true, false, body, (*consoleControl).assistantSettings),
		consolePostRoute("/settings/assistant/rule", true, false, body, (*consoleControl).assistantSettings),
		consolePostRoute("/settings/assistant/avatar", true, false, consoleRouteBody{media: "raw", limit: 1024 * 1024}, (*consoleControl).assistantSettings),
		consolePostRoute("/settings/assistant/avatar/delete", true, false, body, (*consoleControl).assistantSettings),
	}
}

func (c *consoleControl) assistantSettings(ctx context.Context, route string, data []byte, target consoleTarget) (consoleRow, int, error) {
	s := target.Store
	c.mu.Lock()
	defer c.mu.Unlock()
	if route == "/settings/assistant/avatar" || route == "/settings/assistant/avatar/delete" {
		return c.assistantAvatarSet(route, data)
	}
	path := settingsPath()
	warnings := []consoleRow{}
	var err error
	var revision *string
	previous := ""
	if route == "/settings/assistant/rule" {
		var input struct {
			Op       string               `json:"op"`
			Rule     config.AssistantRule `json:"rule"`
			Revision *string              `json:"revision"`
		}
		if err = decodeConsole(data, &input); err == nil {
			revision = input.Revision
			if revision != nil {
				previous = *revision
			}
			switch input.Op {
			case "add":
				err = config.AddAssistantRule(path, input.Rule, revision)
			case "delete":
				err = config.DeleteAssistantRule(path, input.Rule, revision)
			default:
				err = fmt.Errorf("op must be add or delete")
			}
		}
	} else {
		var input struct {
			Name      string   `json:"name"`
			Mode      string   `json:"mode"`
			Folders   []string `json:"folders"`
			Threshold float64  `json:"detect_threshold"`
			Revision  *string  `json:"revision"`
		}
		if err := decodeConsole(data, &input); err != nil {
			return nil, 400, err
		}
		if err := consoleChatFolders(input.Folders); err != nil {
			return nil, 400, err
		}
		chats, peers, readErr := consoleLabelChats(ctx, s, c.home, target.Path)
		if readErr != nil {
			return nil, 500, readErr
		}
		revision = input.Revision
		if revision != nil {
			previous = *revision
		}
		err = config.SaveAssistantSettings(path, input.Name, input.Mode, input.Folders, input.Threshold, func(old, next *config.Assistant) error {
			warnings = c.assistantLabels(consoleLabelFolders(chats, peers, old), consoleLabelFolders(chats, peers, next))
			return nil
		}, revision)
	}
	if err != nil {
		if err == config.ErrConfigChanged {
			return nil, 409, err
		}
		return nil, 400, err
	}
	c.wakeEngine(c.home, target.Wake)
	row := consoleRow{"saved": true, "warnings": warnings}
	if revision != nil {
		row["previous_revision"], row["revision"] = previous, *revision
	}
	return row, 200, nil
}

func (c *consoleControl) assistantAvatarSet(route string, data []byte) (consoleRow, int, error) {
	path := filepath.Join(c.home, ".theora", "data", "assistant-avatar")
	if route == "/settings/assistant/avatar/delete" {
		if err := decodeConsole(data, &struct{}{}); err != nil {
			return nil, 400, err
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return nil, 500, err
		}
		return consoleRow{"saved": true}, 200, nil
	}
	switch http.DetectContentType(data) {
	case "image/png", "image/jpeg", "image/webp":
	default:
		return nil, 400, fmt.Errorf("expected PNG, JPEG or WebP")
	}
	file, err := os.CreateTemp(filepath.Dir(path), "assistant-avatar-*")
	if err != nil {
		return nil, 500, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		return nil, 500, err
	}
	if err := file.Close(); err != nil {
		return nil, 500, err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return nil, 500, err
	}
	return consoleRow{"saved": true}, 200, nil
}

func consoleAssistantAvatar(w http.ResponseWriter, r *http.Request, project string) {
	data, err := os.ReadFile(filepath.Join(project, ".theora", "data", "assistant-avatar"))
	if os.IsNotExist(err) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		consoleJSON(w, nil, err, 500)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}
