package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
)

func (c *consoleControl) assistantSettings(route string, data []byte) (consoleRow, int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if route == "/settings/assistant/avatar" || route == "/settings/assistant/avatar/delete" {
		return c.assistantAvatarSet(route, data)
	}
	path := filepath.Join(c.project, ".theora", "config", "theora.json")
	warnings := []consoleRow{}
	var err error
	if route == "/settings/assistant/rule" {
		var input struct {
			Op   string               `json:"op"`
			Rule config.AssistantRule `json:"rule"`
		}
		if err = decodeConsole(data, &input); err == nil {
			switch input.Op {
			case "add":
				err = config.AddAssistantRule(path, input.Rule)
			case "delete":
				err = config.DeleteAssistantRule(path, input.Rule)
			default:
				err = fmt.Errorf("op must be add or delete")
			}
		}
	} else {
		var input struct {
			Name      string   `json:"name"`
			Enabled   *bool    `json:"enabled"`
			Mode      string   `json:"mode"`
			Folders   []string `json:"folders"`
			Threshold float64  `json:"detect_threshold"`
		}
		if err := decodeConsole(data, &input); err != nil {
			return nil, 400, err
		}
		if input.Enabled == nil {
			return nil, 400, fmt.Errorf("enabled is required")
		}
		if *input.Enabled {
			for _, folder := range input.Folders {
				info, err := os.Stat(folder)
				if err != nil || !filepath.IsAbs(folder) || !info.IsDir() {
					return nil, 400, fmt.Errorf("folder must be an existing absolute directory: %q", folder)
				}
			}
		}
		err = config.SaveAssistantSettings(path, *input.Enabled, input.Name, input.Mode, input.Folders, input.Threshold, func(old, next *config.Assistant) error {
			warnings = c.assistantLabels(old, next)
			return nil
		})
	}
	if err != nil {
		return nil, 400, err
	}
	c.wakeSettings(c.wake)
	return consoleRow{"saved": true, "warnings": warnings}, 200, nil
}

func (c *consoleControl) assistantAvatarSet(route string, data []byte) (consoleRow, int, error) {
	path := filepath.Join(c.project, ".theora", "data", "assistant-avatar")
	if route == "/settings/assistant/avatar/delete" {
		if err := decodeConsole(data, &struct{}{}); err != nil {
			return nil, 400, err
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return nil, 500, err
		}
		return consoleRow{"saved": true}, 200, nil
	}
	enabled, err := assistantEnabled(c.project)
	if err != nil {
		return nil, 500, err
	}
	if !enabled {
		return nil, 409, fmt.Errorf("assistant is disabled")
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

// Called only by SaveAssistantSettings, after publication under its write lock.
func (c *consoleControl) assistantLabels(old, next *config.Assistant) []consoleRow {
	warnings := []consoleRow{}
	apply := func(folder, op string, change func(string) error) {
		if err := change(folder); err != nil {
			warnings = append(warnings, consoleRow{"folder": folder, "operation": op, "error": err.Error()})
		}
	}
	if next == nil {
		path := filepath.Join(c.project, ".theora", "data", "assistant-avatar")
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			warnings = append(warnings, consoleRow{"operation": "delete avatar", "error": err.Error()})
		}
	}
	tmp := filepath.Join(c.project, ".theora", "assistant", "tmp")
	folders := []string{}
	if next != nil && next.Mode == "sandbox" {
		folders = append(folders, next.Folders...)
		folders = append(folders, tmp)
	}
	kept := map[string]bool{}
	for _, folder := range folders {
		kept[strings.ToLower(filepath.Clean(folder))] = true
	}
	if old != nil {
		for _, folder := range append(append([]string{}, old.Folders...), tmp) {
			if !kept[strings.ToLower(filepath.Clean(folder))] {
				apply(folder, "unlabel", c.unlabelLow)
			}
		}
	}
	for _, folder := range folders {
		if folder == tmp {
			if err := os.MkdirAll(tmp, 0700); err != nil {
				warnings = append(warnings, consoleRow{"folder": tmp, "operation": "mkdir", "error": err.Error()})
				continue
			}
		}
		apply(folder, "label", c.labelLow)
	}
	return warnings
}
