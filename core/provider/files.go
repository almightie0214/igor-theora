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
	"github.com/almightie0214/igor-theora/core/lang"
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

// Each group (a company, or a provider ordering alone) keeps one array of account keys, so
// accounts of different providers in a company are tried in one order. Display names are
// keyed by immutable account ID.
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
	return orderDoc{}, lang.Errorf("%w · 계정 순서와 이름을 보존하려면 accounts.json 파일을 고치세요. 초기화하려면 파일을 지우세요", err)
}

func parseOrder(raw map[string]json.RawMessage) (orderDoc, error) {
	if raw == nil {
		return orderDoc{}, lang.Errorf("계정 순서와 이름을 담은 객체가 필요합니다")
	}
	doc := orderDoc{keys: map[string][]string{}}
	for provider, data := range raw {
		if provider == "display_names" {
			if err := json.Unmarshal(data, &doc.names); err != nil {
				return orderDoc{}, lang.Errorf("계정 이름을 읽지 못했습니다: %w", err)
			}
			if doc.names == nil {
				return orderDoc{}, lang.Errorf("display_names에 계정 이름 목록이 필요합니다")
			}
			continue
		}
		var keys []string
		if json.Unmarshal(data, &keys) != nil || keys == nil {
			return orderDoc{}, lang.Errorf("%q의 계정 키 목록이 필요합니다", provider)
		}
		if codex.GroupOf(provider) != provider {
			// A provider inside a company orders with the company; its own list is not read and the next write drops it.
			continue
		}
		seen := map[string]bool{}
		for _, key := range keys {
			if !groupKey(provider, key) || seen[key] {
				return orderDoc{}, lang.Errorf("%q의 계정 키 %q가 올바르지 않거나 중복됩니다", provider, key)
			}
			seen[key] = true
		}
		doc.keys[provider] = keys
	}
	return doc, nil
}

// groupKey reports whether key names an account of a provider in group.
func groupKey(group, key string) bool {
	members := codex.GroupMembers(group)
	if members == nil {
		_, ok := number(group, key)
		return ok
	}
	return slices.ContainsFunc(members, func(p codex.Provider) bool { _, ok := number(p.ID, key); return ok })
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
		order.sort(p.Group(), files)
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
	order.sort(p.Group(), files)
	return files, highest, nil
}

// groupAccount is an account with the provider it signs in to.
type groupAccount struct {
	provider codex.Provider
	file     accountFile
}

// groupAccounts lists the accounts of every provider in the registry that shares p's group, in the group's order.
func (list Registry) groupAccounts(dir string, p codex.Provider, order orderDoc) ([]groupAccount, error) {
	var all []groupAccount
	for _, m := range list {
		if m.Group() != p.Group() {
			continue
		}
		files, _, err := accountFiles(dir, m, order)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			all = append(all, groupAccount{m, f})
		}
	}
	rank := order.ranks(p.Group())
	slices.SortStableFunc(all, func(a, b groupAccount) int { return cmp.Compare(rank(a.file.key), rank(b.file.key)) })
	return all, nil
}

// groupKeys are the keys of a group's accounts in order.
func groupKeys(all []groupAccount) []string {
	keys := make([]string, 0, len(all))
	for _, a := range all {
		keys = append(keys, a.file.key)
	}
	return keys
}

// ranks places an account the group's order names by its position and one it does not after them all.
func (order orderDoc) ranks(group string) func(string) int {
	ranks := map[string]int{}
	for i, key := range order.keys[group] {
		ranks[key] = i + 1
	}
	end := len(order.keys[group]) + 1
	return func(key string) int { return cmp.Or(ranks[key], end) }
}

func (order orderDoc) sort(group string, files []accountFile) {
	rank := order.ranks(group)
	slices.SortFunc(files, func(a, b accountFile) int {
		return cmp.Or(cmp.Compare(rank(a.key), rank(b.key)), cmp.Compare(a.number, b.number))
	})
}

// AccountName is for diagnostics outside a list. A broken order file must not hide the original error.
func AccountName(dir, key string) string {
	order, _, _ := readOrder(dir)
	return cmp.Or(order.names[key], key)
}

var ErrInvalidOrder = lang.Errorf("이 묶음의 현재 계정을 중복 없이 모두 지정하세요")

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

// SetAccountOrder orders every account of a group: a company's providers together, or a provider ordering alone.
func (list Registry) SetAccountOrder(ctx context.Context, dir, group string, keys []string) (err error) {
	i := slices.IndexFunc(list, func(p codex.Provider) bool { return p.Group() == group })
	if i < 0 || keys == nil || list[i].Company == "" && !list[i].MultiAccount() {
		return ErrInvalidOrder
	}
	p := list[i]
	if err := fileio.EnsurePrivateDirectory(dir); err != nil {
		return err
	}
	release, err := fileio.LockFile(ctx, filepath.Join(dir, "accounts.lock"), true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	order, err := readOrderForUpdate(dir)
	if err != nil {
		return err
	}
	all, err := list.groupAccounts(dir, p, order)
	if err != nil {
		return err
	}
	remaining := make(map[string]bool, len(all))
	for _, a := range all {
		remaining[a.file.key] = true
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
	return writeOrder(dir, order)
}

// Other homes may share the same profile and ID but not the same endpoint.
func (order orderDoc) setOrder(p codex.Provider, keys []string) {
	if p.Format != "" {
		for _, prior := range order.keys[p.Group()] {
			if !slices.Contains(keys, prior) {
				keys = append(keys, prior)
			}
		}
	}
	order.keys[p.Group()] = keys
}

// appendAccount puts a newly registered account last in its group's order.
func appendAccount(dir string, p codex.Provider, order orderDoc, key string) error {
	members := Registry(codex.GroupMembers(p.Group()))
	if members == nil {
		members = Registry{p}
	}
	all, err := members.groupAccounts(dir, p, order)
	if err != nil {
		return err
	}
	// The new account's file may already be in place, listed last before it has a rank.
	keys := slices.DeleteFunc(groupKeys(all), func(k string) bool { return k == key })
	order.setOrder(p, append(keys, key))
	return nil
}

var ErrReservedName = lang.Errorf("제공자 이름과 계정 키 형식은 계정 이름으로 쓸 수 없습니다")
var ErrDuplicateName = lang.Errorf("같은 제공자의 다른 계정이 이미 쓰는 이름입니다")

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
