package provider

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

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

func readOrder(dir string) (orderDoc, error) {
	data, err := fileio.ReadFile(filepath.Join(dir, "accounts.json"))
	if errors.Is(err, os.ErrNotExist) {
		return orderDoc{}, nil
	}
	if err != nil {
		return nil, err
	}
	var doc orderDoc
	// A malformed order falls back to numeric file order, as in the old account store.
	if json.Unmarshal(data, &doc) != nil || doc == nil {
		return orderDoc{}, nil
	}
	for provider, keys := range doc {
		if keys == nil {
			return orderDoc{}, nil
		}
		seen := map[string]bool{}
		for _, key := range keys {
			if _, ok := number(provider, key); !ok || seen[key] {
				return orderDoc{}, nil
			}
			seen[key] = true
		}
	}
	return doc, nil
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
