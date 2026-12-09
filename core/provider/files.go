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
	key, path string
	number    int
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

type orderDoc map[string][]string

func readOrder(dir string) (orderDoc, string, error) {
	path := filepath.Join(dir, "accounts.json")
	var doc orderDoc
	_, err := fileio.ReadJSON(path, &doc, false)
	if errors.Is(err, os.ErrNotExist) {
		return orderDoc{}, "", nil
	}
	if _, ok := errors.AsType[*os.PathError](err); ok {
		return nil, "", err
	}
	if err != nil {
		return orderDoc{}, err.Error(), nil
	}
	if doc == nil {
		return orderDoc{}, path + ": expected an account order object", nil
	}
	for provider, keys := range doc {
		if keys == nil {
			return orderDoc{}, fmt.Sprintf("%s: expected an account list for %q", path, provider), nil
		}
		seen := map[string]bool{}
		for _, key := range keys {
			if _, ok := number(provider, key); !ok || seen[key] {
				return orderDoc{}, fmt.Sprintf("%s: invalid or duplicate account %q for %q", path, key, provider), nil
			}
			seen[key] = true
		}
	}
	return doc, "", nil
}

func writeOrder(dir string, order orderDoc) error {
	data, err := json.Marshal(order)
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
			files = append(files, accountFile{provider + suffix(n), filepath.Join(dir, name), n})
		}
	}
	ranks := map[string]int{}
	for i, key := range order[provider] {
		ranks[key] = i + 1
	}
	slices.SortFunc(files, func(a, b accountFile) int {
		end := len(order[provider]) + 1
		return cmp.Or(cmp.Compare(cmp.Or(ranks[a.key], end), cmp.Or(ranks[b.key], end)), cmp.Compare(a.number, b.number))
	})
	return files, highest, nil
}

var ErrInvalidOrder = errors.New("이 provider의 현재 계정을 중복 없이 모두 지정하세요")

func SetAccountOrder(ctx context.Context, dir, provider string, keys []string) (err error) {
	if _, ok := codex.ProviderByID(provider); !ok || keys == nil {
		return ErrInvalidOrder
	}
	if err := fileio.EnsurePrivateDirectory(dir); err != nil {
		return err
	}
	release, err := codex.LockFile(ctx, filepath.Join(dir, "accounts.lock"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	order, _, err := readOrder(dir)
	if err != nil {
		return err
	}
	files, _, err := accountFiles(dir, provider, order)
	if err != nil {
		return err
	}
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
	order[provider] = keys
	return writeOrder(dir, order)
}
