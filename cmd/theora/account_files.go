package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
)

type accountOrderDoc map[string][]string

type accountOrderCache struct {
	stamp time.Time
	order accountOrderDoc
}

func accountNumberFromFile(provider, file, suffix string) (string, int, bool) {
	if provider == "" || strings.ContainsAny(provider, `/\\`) || strings.Contains(provider, "-") {
		return "", 0, false
	}
	if filepath.Base(file) != file || strings.ContainsAny(file, `/\\`) {
		return "", 0, false
	}
	base := file
	prefix := provider + "-auth"
	if !strings.HasPrefix(base, prefix) || !strings.HasSuffix(base, suffix) {
		return "", 0, false
	}
	middle := strings.TrimSuffix(strings.TrimPrefix(base, prefix), suffix)
	if middle == "" {
		return provider, 1, true
	}
	return numberedAccount(provider, middle)
}

func numberedAccount(provider, middle string) (string, int, bool) {
	if !strings.HasPrefix(middle, "-") {
		return "", 0, false
	}
	digits := strings.TrimPrefix(middle, "-")
	if digits == "" || digits[0] == '0' {
		return "", 0, false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return "", 0, false
		}
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n < 2 {
		return "", 0, false
	}
	return provider + "-" + digits, n, true
}

func parseAccountOrder(data []byte) (accountOrderDoc, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
		return nil, fmt.Errorf("invalid accounts order document")
	}
	order := make(accountOrderDoc, len(raw))
	for provider, value := range raw {
		var keys []string
		if err := json.Unmarshal(value, &keys); err != nil || keys == nil {
			return nil, fmt.Errorf("invalid account order for %s", provider)
		}
		seen := make(map[string]bool, len(keys))
		for _, key := range keys {
			if _, _, ok := accountNumberFromKey(provider, key); !ok || seen[key] {
				return nil, fmt.Errorf("invalid account key in order for %s", provider)
			}
			seen[key] = true
		}
		order[provider] = keys
	}
	return order, nil
}

func accountNumberFromKey(provider, key string) (string, int, bool) {
	if key == provider {
		return provider, 1, true
	}
	if !strings.HasPrefix(key, provider+"-") || strings.ContainsAny(key, `/\\`) {
		return "", 0, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(key, provider+"-"))
	if err != nil || n < 2 || strconv.Itoa(n) != strings.TrimPrefix(key, provider+"-") {
		return "", 0, false
	}
	return key, n, true
}

func accountFiles(dir, provider string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	type item struct {
		key string
		num int
	}
	items := make([]item, 0)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		key, number, ok := accountNumberFromFile(provider, entry.Name(), ".json")
		if ok {
			items = append(items, item{key, number})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].num < items[j].num })
	keys := make([]string, len(items))
	for i := range items {
		keys[i] = items[i].key
	}
	return keys
}

func usedAccountNumbers(dir, provider string) []int {
	entries, _ := os.ReadDir(dir)
	used := make([]int, 0)
	for _, entry := range entries {
		if _, n, ok := accountNumberFromFile(provider, entry.Name(), ".used"); ok {
			used = append(used, n)
		}
	}
	sort.Ints(used)
	return used
}

func orderAccounts(keys []string, doc accountOrderDoc, provider string) []string {
	ordered := make([]string, 0, len(keys))
	present := make(map[string]bool, len(keys))
	for _, key := range keys {
		present[key] = true
	}
	seen := make(map[string]bool, len(keys))
	for _, key := range doc[provider] {
		if present[key] && !seen[key] {
			ordered = append(ordered, key)
			seen[key] = true
		}
	}
	for _, key := range keys {
		if !seen[key] {
			ordered = append(ordered, key)
			seen[key] = true
		}
	}
	return ordered
}

func readAccountOrder(dir, provider string, logger *slog.Logger) []string {
	data, err := fileio.ReadFile(filepath.Join(dir, "accounts.json"))
	if os.IsNotExist(err) {
		return accountFiles(dir, provider)
	}
	if err != nil {
		warnAccountOrder(logger, err)
		return accountFiles(dir, provider)
	}
	doc, err := parseAccountOrder(data)
	if err != nil {
		warnAccountOrder(logger, err)
		return accountFiles(dir, provider)
	}
	return orderAccounts(accountFiles(dir, provider), doc, provider)
}

func readAccountOrderIfChanged(dir, provider string, cache *accountOrderCache, logger *slog.Logger) []string {
	path := filepath.Join(dir, "accounts.json")
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		cache.stamp = time.Time{}
		cache.order = nil
		return accountFiles(dir, provider)
	}
	if err != nil {
		warnAccountOrder(logger, err)
		return accountFiles(dir, provider)
	}
	if !info.ModTime().Equal(cache.stamp) {
		data, readErr := fileio.ReadFile(path)
		if readErr != nil {
			warnAccountOrder(logger, readErr)
			cache.order = nil
		} else {
			doc, parseErr := parseAccountOrder(data)
			if parseErr != nil {
				warnAccountOrder(logger, parseErr)
				cache.order = nil
			} else {
				cache.order = doc
			}
		}
		cache.stamp = info.ModTime()
	}
	return orderAccounts(accountFiles(dir, provider), cache.order, provider)
}

func warnAccountOrder(logger *slog.Logger, err error) {
	if logger != nil {
		logger.Warn("invalid account order; using file order", "error", err)
	}
}
