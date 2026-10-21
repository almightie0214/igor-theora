package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleDesignDrafts(ctx context.Context, s *store.Store, chat int64) ([]consoleRow, error) {
	drafts, err := s.DesignDrafts(ctx, chat)
	if err != nil {
		return nil, err
	}
	ready, err := s.DesignReady(ctx)
	if err != nil {
		return nil, err
	}
	readyRevisions := map[string]int64{}
	for _, draft := range ready {
		if draft.ChatID == chat {
			readyRevisions[draft.ID] = draft.Revision
		}
	}
	rows := []consoleRow{}
	for _, draft := range drafts {
		var body any
		if err := json.Unmarshal(draft.Body, &body); err != nil {
			return nil, err
		}
		rows = append(rows, consoleRow{"id": draft.ID, "title": draft.Title, "revision": draft.Revision, "goal_id": draft.GoalID, "body": body, "ready": readyRevisions[draft.ID] == draft.Revision})
	}
	return rows, err
}

func (c *consoleControl) designChange(ctx context.Context, route string, data []byte, s *store.Store, target consoleTarget) (consoleRow, int, error) {
	var input struct {
		Chat    int64    `json:"chat"`
		Mode    string   `json:"mode"`
		Folders []string `json:"folders"`
	}
	fields := any(&struct {
		Chat *int64 `json:"chat"`
	}{&input.Chat})
	if route == "/design/scope" {
		fields = &input
	}
	if err := decodeConsole(data, fields); err != nil {
		return nil, 400, err
	}
	if input.Chat <= 0 {
		return nil, 400, fmt.Errorf("chat은 양수여야 합니다")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.telegram.chatMu.Lock()
	defer c.telegram.chatMu.Unlock()
	if route == "/design/compact" || route == "/design/reset" {
		return c.designContextChange(ctx, route, input.Chat, s, target)
	}
	if route == "/design/scope" {
		if err := config.ValidateAssistantScope(input.Mode, input.Folders); err != nil {
			return nil, 400, err
		}
		if err := consoleChatFolders(input.Folders); err != nil {
			return nil, 400, err
		}
	}
	cfg, err := config.Load(filepath.Join(c.home, ".theora", "config", "theora.json"))
	if err != nil {
		return nil, 500, err
	}
	chats, peers, err := consoleLabelChats(ctx, s, target.Home, target.Path)
	if err != nil {
		return nil, 500, err
	}
	before := consoleLabelFolders(chats, peers, cfg.Assistant)
	if route == "/design/delete" {
		err = s.DeleteDesignChat(ctx, input.Chat)
	} else {
		err = s.SetDesignChatScope(ctx, input.Chat, input.Mode, input.Folders, c.now())
	}
	if err != nil {
		return designWriteError(ctx, s, input.Chat, err)
	}
	for i, chat := range chats {
		if chat.ID != input.Chat {
			continue
		}
		chats[i].Mode, chats[i].Folders = input.Mode, input.Folders
	}
	warnings := c.assistantLabels(before, consoleLabelFolders(chats, peers, cfg.Assistant))
	c.wakeEngine(target.Path, target.Wake)
	return consoleRow{"chat": input.Chat, "warnings": warnings}, 200, nil
}

func consoleChatFolders(folders []string) error {
	for _, folder := range folders {
		info, err := os.Stat(folder)
		if err != nil || !filepath.IsAbs(folder) || !info.IsDir() {
			return fmt.Errorf("folder must be an existing absolute directory: %q", folder)
		}
	}
	return nil
}

func chatLabelFolders(chats []store.DesignChat, defaults *config.Assistant) []string {
	if defaults == nil {
		defaults = config.DefaultAssistant()
	}
	folders := []string{}
	if defaults.Mode == "sandbox" {
		folders = append(folders, defaults.Folders...)
	}
	for _, chat := range chats {
		if chat.Mode == "sandbox" {
			folders = append(folders, chat.Folders...)
		}
	}
	return folders
}

// consoleLabelChats reads the request project's chats and the chats of every
// other registered project, because the Low label is one host-wide permission:
// releasing a folder one project's chat no longer uses must keep it while any
// project still uses it. A project that cannot be read is skipped rather than
// failing the write.
func consoleLabelChats(ctx context.Context, s *store.Store, home, path string) (chats, peers []store.DesignChat, err error) {
	chats, err = s.DesignChats(ctx)
	if err != nil {
		return nil, nil, err
	}
	// Registry sources carry canonical paths while the console's own start path
	// need not (a drive letter, junction, symlink or redundant component may
	// differ), so the request's own project is identified the same way.
	identity, err := consoleProjectPath(path)
	if err != nil {
		identity = filepath.Clean(path)
	}
	for _, source := range consoleProjectSources(home).Sources {
		if source.Error != "" || source.Path == "" || source.Path == identity {
			continue
		}
		other, err := consoleProjectRead(source.Path)
		if err != nil {
			continue
		}
		own, readErr := other.DesignChats(ctx)
		if closeErr := other.Close(); readErr == nil {
			readErr = closeErr
		}
		if readErr != nil {
			continue
		}
		peers = append(peers, own...)
	}
	return chats, peers, nil
}

// consoleLabelFolders is the union of the folders one host-wide Low label must
// keep: the request project's chats plus every other registered project's.
func consoleLabelFolders(chats, peers []store.DesignChat, defaults *config.Assistant) []string {
	return append(chatLabelFolders(chats, defaults), chatLabelFolders(peers, defaults)...)
}

func (c *consoleControl) assistantLabels(old, next []string) []consoleRow {
	warnings := []consoleRow{}
	apply := func(folder, op string, change func(string) error) {
		if err := change(folder); err != nil {
			warnings = append(warnings, consoleRow{"folder": folder, "operation": op, "error": err.Error()})
		}
	}
	tmp := filepath.Join(c.home, ".theora", "assistant", "tmp")
	next = append(next, tmp)
	kept := map[string]bool{}
	for _, folder := range next {
		kept[strings.ToLower(filepath.Clean(folder))] = true
	}
	for _, folder := range old {
		key := strings.ToLower(filepath.Clean(folder))
		if !kept[key] {
			apply(folder, "unlabel", c.unlabelLow)
			kept[key] = true
		}
	}
	seen := map[string]bool{}
	for _, folder := range next {
		key := strings.ToLower(filepath.Clean(folder))
		if seen[key] {
			continue
		}
		seen[key] = true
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

func (c *consoleControl) designContextChange(ctx context.Context, route string, chat int64, s *store.Store, target consoleTarget) (consoleRow, int, error) {
	var turn int64
	var err error
	if route == "/design/compact" {
		turn, err = s.RequestDesignCompact(ctx, chat, c.now())
	} else {
		err = s.ResetDesignChat(ctx, chat, c.now())
	}
	if err != nil {
		return designWriteError(ctx, s, chat, err)
	}
	c.wakeEngine(target.Path, target.Wake)
	return consoleRow{"chat": chat, "turn": turn}, 200, nil
}
