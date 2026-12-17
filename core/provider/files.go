package provider

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
)

type accountFile struct {
	key, path, name string
	number          int
}

func suffix(n int) string {
	if n == 1 {
		return ""
	}
	return "-" + strconv.Itoa(n)
}

func number(base, name string) (int, bool) {
	if base == name {
		return 1, true
	}
	digits, ok := strings.CutPrefix(name, base+"-")
	n, err := strconv.Atoi(digits)
	return n, ok && err == nil && n >= 2 && digits == strconv.Itoa(n)
}

// Provider arrays keep their order. Display names are keyed by immutable account ID.
type orderDoc struct {
	keys  map[string][]string
	names map[string]string
}

func readOrder(dir string) (orderDoc, string, error) {
	path := filepath.Join(dir, "accounts.json")
	var raw map[string]json.RawMessage
	_, err := fileio.ReadJSON(path, &raw, false)
	empty := orderDoc{keys: map[string][]string{}}
	if errors.Is(err, os.ErrNotExist) {
		return empty, "", nil
	}
	if _, ok := errors.AsType[*os.PathError](err); ok {
		return orderDoc{}, "", err
	}
	if err != nil {
		return empty, err.Error(), nil
	}
	if raw == nil {
		return empty, path + ": expected an account order object", nil
	}
	doc := orderDoc{keys: map[string][]string{}}
	for provider, data := range raw {
		if provider == "display_names" {
			if err := json.Unmarshal(data, &doc.names); err != nil {
				return empty, path + ": " + err.Error(), nil
			}
			continue
		}
		var keys []string
		if json.Unmarshal(data, &keys) != nil || keys == nil {
			return empty, fmt.Sprintf("%s: expected an account list for %q", path, provider), nil
		}
		seen := map[string]bool{}
		for _, key := range keys {
			if _, ok := number(provider, key); !ok || seen[key] {
				return empty, fmt.Sprintf("%s: invalid or duplicate account %q for %q", path, key, provider), nil
			}
			seen[key] = true
		}
		doc.keys[provider] = keys
	}
	return doc, "", nil
}

func writeOrder(dir string, order orderDoc) error {
	doc := map[string]any{}
	for id, keys := range order.keys {
		doc[id] = keys
	}
	if len(order.names) > 0 {
		doc["display_names"] = order.names
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return fileio.WriteFile(filepath.Join(dir, "accounts.json"), append(data, '\n'), 0600)
}

// A used marker reserves its number even if the credential has been removed.
func accountFiles(dir, provider string, order orderDoc) ([]accountFile, int, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	highest := 0
	var files []accountFile
	for _, entry := range entries {
		name := entry.Name()
		ext := filepath.Ext(name)
		if entry.IsDir() || (ext != ".json" && ext != ".used") {
			continue
		}
		n, ok := number(provider+"-auth", strings.TrimSuffix(name, ext))
		if !ok {
			continue
		}
		highest = max(highest, n)
		if ext == ".json" {
			key := provider + suffix(n)
			files = append(files, accountFile{key: key, path: filepath.Join(dir, name), name: order.names[key], number: n})
		}
	}
	ranks := map[string]int{}
	for i, key := range order.keys[provider] {
		ranks[key] = i + 1
	}
	slices.SortFunc(files, func(a, b accountFile) int {
		end := len(order.keys[provider]) + 1
		return cmp.Or(cmp.Compare(cmp.Or(ranks[a.key], end), cmp.Or(ranks[b.key], end)), cmp.Compare(a.number, b.number))
	})
	return files, highest, nil
}

// AccountName is for diagnostics outside a list. A broken order file must not hide the original error.
func AccountName(dir, key string) string {
	order, _, _ := readOrder(dir)
	return cmp.Or(order.names[key], key)
}

var ErrInvalidOrder = errors.New("이 provider의 현재 계정을 중복 없이 모두 지정하세요")

func editAccounts(ctx context.Context, dir, provider string, edit func(*orderDoc, []accountFile) error) (err error) {
	release, err := codex.LockFile(ctx, filepath.Join(dir, "accounts.lock"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	order, warning, err := readOrder(dir)
	if err != nil {
		return err
	}
	if warning != "" {
		return errors.New(warning)
	}
	files, _, err := accountFiles(dir, provider, order)
	if err != nil {
		return err
	}
	if err := edit(&order, files); err != nil {
		return err
	}
	return writeOrder(dir, order)
}

func SetAccountOrder(ctx context.Context, dir, provider string, keys []string) error {
	if _, ok := codex.ProviderByID(provider); !ok || keys == nil {
		return ErrInvalidOrder
	}
	if err := fileio.EnsurePrivateDirectory(dir); err != nil {
		return err
	}
	return editAccounts(ctx, dir, provider, func(order *orderDoc, files []accountFile) error {
		remaining := make(map[string]bool, len(files))
		for _, file := range files {
			remaining[file.key] = true
		}
		for _, key := range keys {
			if !remaining[key] {
				return ErrInvalidOrder
			}
			delete(remaining, key)
		}
		if len(remaining) != 0 {
			return ErrInvalidOrder
		}
		order.keys[provider] = keys
		return nil
	})
}

var ErrDuplicateName = errors.New("같은 제공자의 다른 계정이 이미 쓰는 이름입니다")

func RenameAccount(ctx context.Context, dir, provider, key, name string) error {
	if _, ok := codex.ProviderByID(provider); !ok {
		return ErrNoAccount
	}
	name = strings.TrimSpace(name)
	return editAccounts(ctx, dir, provider, func(order *orderDoc, files []accountFile) error {
		if !slices.ContainsFunc(files, func(f accountFile) bool { return f.key == key }) {
			return ErrNoAccount
		}

		for _, f := range files {
			if f.key != key && (f.key == name || cmp.Or(f.name, f.key) == cmp.Or(name, key)) {
				return ErrDuplicateName
			}
		}
		if name == "" || name == key {
			delete(order.names, key)
		} else {
			if order.names == nil {
				order.names = map[string]string{}
			}
			order.names[key] = name
		}
		return nil
	})
}
