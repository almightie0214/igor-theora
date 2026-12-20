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
	key, path, name, revision string
	number                    int
}

func suffix(n int) string {
	if n == 1 {
		return ""
	}
	return "-" + strconv.Itoa(n)
}

// Colons introduce alternate streams on Windows. Account suffixes must
// also be distinguishable from an ID ending in a number.
func authBase(id string) string { return strings.Replace(id, ":", "-", 1) + "-auth" }

func credentialBase(dir string, p codex.Provider, n int) string {
	name := authBase(p.ID) + suffix(n)
	if endpoint := p.EndpointKey(); endpoint != "" {
		name += "." + endpoint
	}
	return filepath.Join(dir, name)
}

func accountKey(id string, n int) string {
	if n > 1 && strings.HasPrefix(id, "custom:") {
		return id + "~" + strconv.Itoa(n)
	}
	return id + suffix(n)
}

func number(base, name string) (int, bool) {
	if base == name {
		return 1, true
	}
	sep := "-"
	if strings.HasPrefix(base, "custom:") {
		sep = "~"
	}
	digits, ok := strings.CutPrefix(name, base+sep)
	n, err := strconv.Atoi(digits)
	return n, ok && err == nil && n >= 2 && digits == strconv.Itoa(n)
}

// Provider arrays keep their order. Display names are keyed by immutable account ID.
type orderDoc struct {
	keys  map[string][]string
	names map[string]string
}

// A broken order can still be displayed numerically, but cannot be used as the basis for a write.
func readOrder(dir string) (orderDoc, string, error) {
	order, err := readOrderForUpdate(dir)
	if err == nil {
		return order, "", nil
	}
	if _, ok := errors.AsType[*os.PathError](err); ok {
		return orderDoc{}, "", err
	}
	return orderDoc{}, err.Error(), nil
}

func readOrderForUpdate(dir string) (orderDoc, error) {
	path := filepath.Join(dir, "accounts.json")
	var raw map[string]json.RawMessage
	_, err := fileio.ReadJSON(path, &raw, false)
	if errors.Is(err, os.ErrNotExist) {
		return orderDoc{keys: map[string][]string{}}, nil
	}
	if err == nil {
		var doc orderDoc
		doc, err = parseOrder(raw)
		if err == nil {
			return doc, nil
		}
		err = fmt.Errorf("%s: %w", path, err)
	}
	return orderDoc{}, fmt.Errorf("%w · 계정 순서와 이름을 보존하려면 accounts.json 파일을 고치세요. 초기화하려면 파일을 지우세요", err)
}

func parseOrder(raw map[string]json.RawMessage) (orderDoc, error) {
	if raw == nil {
		return orderDoc{}, errors.New("계정 순서와 이름을 담은 객체가 필요합니다")
	}
	doc := orderDoc{keys: map[string][]string{}}
	for provider, data := range raw {
		if provider == "display_names" {
			if err := json.Unmarshal(data, &doc.names); err != nil {
				return orderDoc{}, fmt.Errorf("계정 이름을 읽지 못했습니다: %w", err)
			}
			if doc.names == nil {
				return orderDoc{}, errors.New("display_names에 계정 이름 목록이 필요합니다")
			}
			continue
		}
		var keys []string
		if json.Unmarshal(data, &keys) != nil || keys == nil {
			return orderDoc{}, fmt.Errorf("%q의 계정 키 목록이 필요합니다", provider)
		}
		seen := map[string]bool{}
		for _, key := range keys {
			if _, ok := number(provider, key); !ok || seen[key] {
				return orderDoc{}, fmt.Errorf("%q의 계정 키 %q가 올바르지 않거나 중복됩니다", provider, key)
			}
			seen[key] = true
		}
		doc.keys[provider] = keys
	}
	return doc, nil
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

// Numbers stay unique across endpoints of the same ID, including after logout.
// Only the matching endpoint's credentials can be used or managed in this home.
func accountFiles(dir string, p codex.Provider, order orderDoc) ([]accountFile, int, error) {
	if p.Transport() == "cli" {
		files, highest, err := cliAccounts(dir, p, order)
		order.sort(p.ID, files)
		return files, highest, err
	}
	provider, endpoint := p.ID, p.EndpointKey()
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
		stem, owner := strings.TrimSuffix(name, ext), ""
		if endpoint != "" {
			stem, owner, _ = strings.Cut(stem, ".")
		}
		n, ok := number(authBase(provider), stem)
		if !ok {
			continue
		}
		highest = max(highest, n)
		if ext == ".json" && endpoint == owner {
			key := accountKey(provider, n)
			files = append(files, accountFile{key: key, path: filepath.Join(dir, name), name: order.names[key], number: n})
		}
	}
	order.sort(provider, files)
	return files, highest, nil
}

func (order orderDoc) sort(provider string, files []accountFile) {
	ranks := map[string]int{}
	for i, key := range order.keys[provider] {
		ranks[key] = i + 1
	}
	slices.SortFunc(files, func(a, b accountFile) int {
		end := len(order.keys[provider]) + 1
		return cmp.Or(cmp.Compare(cmp.Or(ranks[a.key], end), cmp.Or(ranks[b.key], end)), cmp.Compare(a.number, b.number))
	})
}

// AccountName is for diagnostics outside a list. A broken order file must not hide the original error.
func AccountName(dir, key string) string {
	order, _, _ := readOrder(dir)
	return cmp.Or(order.names[key], key)
}

var ErrInvalidOrder = errors.New("이 provider의 현재 계정을 중복 없이 모두 지정하세요")

func editAccounts(ctx context.Context, dir string, p codex.Provider, edit func(*orderDoc, []accountFile) error) (err error) {
	release, err := fileio.LockFile(ctx, filepath.Join(dir, "accounts.lock"), true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	order, err := readOrderForUpdate(dir)
	if err != nil {
		return err
	}
	files, _, err := accountFiles(dir, p, order)
	if err != nil {
		return err
	}
	if err := edit(&order, files); err != nil {
		return err
	}
	return writeOrder(dir, order)
}

func (list Registry) SetAccountOrder(ctx context.Context, dir, provider string, keys []string) error {
	p, ok := list.Find(provider)
	if !ok || keys == nil || !p.MultiAccount() {
		return ErrInvalidOrder
	}
	if err := fileio.EnsurePrivateDirectory(dir); err != nil {
		return err
	}
	return editAccounts(ctx, dir, p, func(order *orderDoc, files []accountFile) error {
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
		order.setOrder(p, keys)
		return nil
	})
}

// Other homes may share the same profile and ID but not the same endpoint.
func (order orderDoc) setOrder(p codex.Provider, keys []string) {
	if p.Format != "" {
		for _, prior := range order.keys[p.ID] {
			if !slices.Contains(keys, prior) {
				keys = append(keys, prior)
			}
		}
	}
	order.keys[p.ID] = keys
}

var ErrReservedName = errors.New("제공자 이름과 계정 키 형식은 계정 이름으로 쓸 수 없습니다")
var ErrDuplicateName = errors.New("같은 제공자의 다른 계정이 이미 쓰는 이름입니다")

func (list Registry) RenameAccount(ctx context.Context, dir, provider, key, name string) error {
	p, ok := list.Find(provider)
	if !ok || !p.MultiAccount() {
		return ErrNoAccount
	}
	name = strings.TrimSpace(name)
	return editAccounts(ctx, dir, p, func(order *orderDoc, files []accountFile) error {
		if !slices.ContainsFunc(files, func(f accountFile) bool { return f.key == key }) {
			return ErrNoAccount
		}

		if _, reserved := number(provider, name); reserved {
			return ErrReservedName
		}
		for _, f := range files {
			if name != "" && f.key != key && f.name == name {
				return ErrDuplicateName
			}
		}
		if name == "" {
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
