package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

var (
	ErrDesignChatMode    = errors.New("design chat mode must be sandbox or unrestricted")
	ErrDesignChatFolders = errors.New("design chat folders must contain distinct absolute paths")
)

// checkDesignChatScope rejects a working range the policy cannot run under.
// core/config's validateAssistant keeps the same rule for settings defaults; the
// two live in separate packages because store may not import config (DESIGN
// §2.2), so chat-console unifies them when it owns core/config.
func checkDesignChatScope(mode string, folders []string) error {
	if mode != "sandbox" && mode != "unrestricted" {
		return ErrDesignChatMode
	}
	seen := map[string]bool{}
	for _, folder := range folders {
		key := strings.ToLower(filepath.Clean(folder))
		if !filepath.IsAbs(folder) || strings.ContainsRune(folder, 0) || seen[key] {
			return fmt.Errorf("%w: %q", ErrDesignChatFolders, folder)
		}
		seen[key] = true
	}
	return nil
}

// AddDesignChat starts an empty chat with the given range, which the caller
// copies from the assistant settings defaults.
func (s *Store) AddDesignChat(ctx context.Context, mode string, folders []string, at time.Time) (int64, error) {
	if err := checkDesignChatScope(mode, folders); err != nil {
		return 0, err
	}
	stored, err := designScopeFolders(folders)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO design_chats(title,mode,folders,created_at,updated_at) VALUES('',?,?,?,?)`, mode, stored, timestamp(at), timestamp(at))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// SetDesignChatScope replaces one chat's range. A rejected range leaves the
// stored one untouched, and the caller recomputes folder labels afterwards.
func (s *Store) SetDesignChatScope(ctx context.Context, id int64, mode string, folders []string, at time.Time) (err error) {
	if err = checkDesignChatScope(mode, folders); err != nil {
		return err
	}
	stored, err := designScopeFolders(folders)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = designChatForWrite(ctx, tx, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE design_chats SET mode=?,folders=?,updated_at=? WHERE id=?`, mode, stored, timestamp(at), id); err != nil {
		return err
	}
	return tx.Commit()
}

func designScopeFolders(folders []string) (string, error) {
	if folders == nil {
		folders = []string{}
	}
	data, err := json.Marshal(folders)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
