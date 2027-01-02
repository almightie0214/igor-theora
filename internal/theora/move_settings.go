package theora

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
)

// movedFormat is that of the files written now. Those of the format before it come in too.
const movedFormat = 2

// movedSettings is the file that carries the settings to another computer. Accounts, keys, the rules of permission and the
// phones that hear of news stay where they are.
type movedSettings struct {
	Format    int                     `json:"theora_settings"`
	Console   json.RawMessage         `json:"console,omitempty"`
	Providers []config.CustomProvider `json:"custom_providers,omitempty"`
	Models    *config.Roles           `json:"models,omitempty"`
	Earlier   json.RawMessage         `json:"roles,omitempty"` // the roles as format 1 has them
	Unused    []config.ModelName      `json:"unused_models"`
	// Auto and Older are left out while the person settled nothing of them.
	Auto   *config.Companies      `json:"auto,omitempty"`
	Older  []config.ModelName     `json:"used_models,omitempty"`
	Prices config.Prices          `json:"prices,omitempty"`
	MCP    map[string]movedServer `json:"mcp,omitempty"`
	Memory string                 `json:"memory,omitempty"`
}

// movedConsole leaves out what holds for one computer alone: its folders, local speech server and programs, and when archives go for good.
type movedConsole struct {
	config.Console
	Favorites   *int `json:"favorites,omitempty"`
	Editor      *int `json:"editor,omitempty"`
	Shell       *int `json:"shell,omitempty"`
	DeleteAfter *int `json:"delete_after,omitempty"`
	Voice       *int `json:"voice,omitempty"`
}

// movedServer has its keys empty, and a mask for what else may hold one. The person writes them in the file or in the console.
type movedServer struct {
	External *bool             `json:"external,omitempty"`
	Command  []string          `json:"command,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	URL      string            `json:"url,omitempty"`
	Token    *string           `json:"token,omitempty"`
	Tools    []string          `json:"tools,omitzero"`
}

// movedLine is one thing that a file has. Settings and roles take the place of those here, and the rest is added.
type movedLine struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // console, provider, roles, price, mcp or memory
	Name string `json:"name,omitempty"`
	// Changes are the settings or the roles that would be others than now.
	Changes []string      `json:"changes,omitempty"`
	Runs    string        `json:"runs,omitempty"` // the command or the address
	Price   *config.Price `json:"price,omitempty"`
	Size    int           `json:"size,omitempty"`
	// Incomplete tells that the file left out what the person has to write in.
	Incomplete bool   `json:"incomplete,omitempty"`
	Held       string `json:"held,omitempty"` // why it does not come in
	take       []way
}

// way puts a setting in, and gives the way back.
type way func(context.Context) (back func(context.Context) error, err error)

var errMoved = lang.Errorf("그사이 바뀌어 그대로 두었습니다")

// exchange puts now in the place of was, and the way back is the same road the other way. On either, change shows the setting
// that is saved by then and saves what it is made into. One that someone changed meanwhile stays.
func exchange[T any](was, now T, change func(context.Context, func(saved *T) error) error) way {
	same := func(a, b T) bool {
		one, err1 := json.Marshal(a)
		other, err2 := json.Marshal(b)
		return err1 == nil && err2 == nil && bytes.Equal(one, other)
	}
	put := func(ctx context.Context, from, to T) error {
		return change(ctx, func(saved *T) error {
			if !same(*saved, from) {
				return errMoved
			}
			*saved = to
			return nil
		})
	}
	return func(ctx context.Context) (func(context.Context) error, error) {
		err := put(ctx, was, now)
		if in := err == nil; !in {
			if !errors.Is(err, errMoved) { // It may be saved, though it did not take effect.
				_ = change(ctx, func(saved *T) error { in = same(*saved, now); return errMoved })
			}
			if !in {
				return nil, err
			}
		}
		return func(ctx context.Context) error { return put(ctx, now, was) }, err
	}
}

func (a *consoleAPI) exportSettings(*http.Request) (any, error) {
	console, err := config.ReadConsole(a.home)
	if err != nil {
		return nil, clientError(err)
	}
	file := movedSettings{Format: movedFormat}
	if file.Console, err = json.Marshal(movedConsole{Console: console}); err != nil {
		return nil, err
	}
	providers, err1 := config.ReadProviders(a.home)
	roles, err2 := configuredRoles(a.home)
	unused, err3 := config.ReadUnusedModels(a.home)
	prices, _, err4 := config.ReadPrices(a.home)
	guides, err5 := a.conversations.Guides("")
	auto, err6 := config.ReadAuto(a.home)
	older, err7 := config.ReadOlderModels(a.home)
	servers, invalid := config.LoadMCP(a.profile)
	if err := errors.Join(err1, err2, err3, err4, err5, err6, err7, invalid["mcp.json"]); err != nil {
		return nil, clientError(err)
	}
	if len(changedFields(config.Companies{}, auto.Companies)) > 0 {
		file.Auto = &auto.Companies
	}
	file.Older = older
	for i, p := range providers.Custom {
		providers.Custom[i] = shownProvider(p, mask)
	}
	file.Providers, file.Models, file.Unused, file.Prices, file.Memory = providers.Custom, &roles, append([]config.ModelName{}, unused...), prices, guides[0].Text
	file.MCP = map[string]movedServer{}
	for name, s := range servers {
		file.MCP[name] = shownServer(s, mask)
	}
	return file, nil
}

func readMoved(text string) (file movedSettings, err error) {
	data := []byte(strings.TrimPrefix(text, "\ufeff"))
	var head struct {
		Format *int `json:"theora_settings"`
	}
	if json.Unmarshal(data, &head) != nil || head.Format == nil {
		return file, &apiError{400, lang.Errorf("Theora 설정 파일이 아닙니다")}
	}
	if *head.Format < 1 || *head.Format > movedFormat {
		return file, &apiError{400, lang.Errorf("이 Theora가 읽을 수 없는 설정 파일입니다 (형식 %d)", *head.Format)}
	}
	if err = fileio.DecodeJSON("theora_settings", data, &file, true); err == nil && file.Earlier != nil {
		var roles config.Roles
		roles, err = config.EarlierRoles(file.Earlier)
		file.Models = &roles
	}
	if err != nil {
		return file, &apiError{400, lang.Errorf("설정 파일을 가져올 수 없습니다: %w", err)}
	}
	return file, nil
}

// movedLines tells what of the file can come in, and what it would do here.
func (a *consoleAPI) movedLines(file movedSettings) ([]movedLine, error) {
	lines := []movedLine{}
	for _, part := range []func(movedSettings) ([]movedLine, error){a.movedConsole, a.movedProviders, a.movedRoles, a.movedPrices, a.movedMCP, a.movedMemory} {
		more, err := part(file)
		if err != nil {
			return nil, err
		}
		lines = append(lines, more...)
	}
	return lines, nil
}

func (a *consoleAPI) movedConsole(file movedSettings) ([]movedLine, error) {
	if file.Console == nil {
		return nil, nil
	}
	line := movedLine{ID: "console", Kind: "console"}
	now, err := config.ReadConsole(a.home)
	if err != nil {
		line.Held = err.Error()
		return []movedLine{line}, nil
	}
	into := func(c *config.Console) error {
		next := movedConsole{Console: *c}
		if err := fileio.DecodeJSON("console", file.Console, &next, true); err != nil {
			return &apiError{400, lang.Errorf("설정 파일을 가져올 수 없습니다: %w", err)}
		}
		*c = next.Console
		return nil
	}
	next := now.Clone()
	if err := into(&next); err != nil {
		return nil, err
	}
	line.Changes = changedFields(now, next)
	line.take = []way{exchange(now, next, func(_ context.Context, change func(*config.Console) error) error {
		_, _, err := a.changeConsole(change)
		a.settingsChanged()
		return err
	})}
	return []movedLine{a.unchanged(line)}, nil
}

func (a *consoleAPI) unchanged(line movedLine) movedLine {
	if len(line.Changes) == 0 {
		line.Held = lang.Say("지금과 같음")
	}
	return line
}

// changedFields names the fields of two values of one type that differ, as JSON does.
func changedFields(was, now any) (names []string) {
	read := func(v any) ([]byte, map[string]json.RawMessage) {
		data, _ := json.Marshal(v)
		var fields map[string]json.RawMessage
		json.Unmarshal(data, &fields)
		return data, fields
	}
	_, before := read(was)
	data, after := read(now)
	for name := range fileio.JSONMemberOffsets(data) {
		if string(before[name]) != string(after[name]) {
			names = append(names, name)
		}
	}
	return names
}

func (a *consoleAPI) movedProviders(file movedSettings) ([]movedLine, error) {
	if len(file.Providers) == 0 {
		return nil, nil
	}
	have, err := config.ReadProviders(a.home)
	if err != nil {
		return nil, clientError(err)
	}
	if err := (config.ProviderSettings{Custom: file.Providers}).Validate(); err != nil {
		return nil, clientError(err)
	}
	var lines []movedLine
	for _, p := range file.Providers {
		line := movedLine{ID: "provider:" + p.ID, Kind: "provider", Name: p.ID, Runs: cmp.Or(p.BaseURL, commandLine(append([]string{p.Command}, p.Args...)))}
		line.Incomplete = strings.Contains(line.Runs, mask)
		if slices.ContainsFunc(have.Custom, func(own config.CustomProvider) bool { return own.ID == p.ID }) {
			line.Held = lang.Say("이미 있음")
		}
		line.take = []way{exchange(nil, &p, func(_ context.Context, change func(**config.CustomProvider) error) error {
			return a.changeProviders(func(all *config.ProviderSettings) error {
				var saved *config.CustomProvider
				if at := slices.IndexFunc(all.Custom, func(own config.CustomProvider) bool { return own.ID == p.ID }); at >= 0 {
					own := all.Custom[at]
					saved, all.Custom = &own, slices.Delete(all.Custom, at, at+1)
				}
				err := change(&saved)
				if saved != nil {
					all.Custom = append(all.Custom, *saved)
				}
				return err
			})
		})}
		lines = append(lines, line)
	}
	return lines, nil
}

func commandLine(args []string) string {
	words := make([]string, len(args))
	for i, arg := range args {
		if words[i] = arg; arg == "" || strings.ContainsAny(arg, " \t\"") {
			words[i] = strconv.Quote(arg)
		}
	}
	return strings.Join(words, " ")
}

func (a *consoleAPI) movedRoles(file movedSettings) ([]movedLine, error) {
	if file.Models == nil {
		return nil, nil
	}
	have, err1 := config.ReadProviders(a.home)
	roles, err2 := configuredRoles(a.home)
	unused, err3 := config.ReadUnusedModels(a.home)
	older, err4 := config.ReadOlderModels(a.home)
	auto, err5 := config.ReadAuto(a.home)
	if err := errors.Join(err1, err2, err3, err4, err5); err != nil {
		return nil, clientError(err)
	}
	next := *file.Models
	for role, list := range roles.All() { // One that was never settled there stays as it is here.
		if there := next.List(role); *there == nil {
			*there = list
		}
	}
	line := movedLine{ID: "roles", Kind: "roles", Changes: changedFields(roles, next), take: []way{exchange(roles, next, a.changeRoles)}}
	if file.Unused != nil && !slices.Equal(file.Unused, unused) {
		line.Changes = append(line.Changes, "unused")
		line.take = append(line.take, exchange(unused, file.Unused, a.changeModels(config.ReadUnusedModels, config.SaveUnusedModels)))
	}
	if file.Older != nil && !slices.Equal(file.Older, older) {
		line.Changes = append(line.Changes, "used")
		line.take = append(line.take, exchange(older, file.Older, a.changeModels(config.ReadOlderModels, config.SaveOlderModels)))
	}
	if file.Auto != nil && len(changedFields(auto.Companies, *file.Auto)) > 0 {
		line.Changes = append(line.Changes, "auto")
		line.take = append(line.take, exchange(auto.Companies, *file.Auto, a.changeAuto))
	}
	line = a.unchanged(line)
	// Those that the file brings are among them by then.
	if err := provider.WithCustom(append(have.Custom, file.Providers...)).CheckRoles(next); err != nil {
		line.Held = err.Error()
	}
	return []movedLine{line}, nil
}

// changeModels is for a list of models what changeRoles is for the roles.
func (a *consoleAPI) changeModels(read func(string) ([]config.ModelName, error), save func(string, []config.ModelName) error) func(context.Context, func(*[]config.ModelName) error) error {
	return func(_ context.Context, change func(*[]config.ModelName) error) error {
		a.rolesMu.Lock()
		defer a.rolesMu.Unlock()
		list, err := read(a.home)
		if err == nil {
			err = change(&list)
		}
		if err == nil {
			err = save(a.home, append([]config.ModelName{}, list...))
		}
		if err != nil {
			return err
		}
		return a.accountsChanged()
	}
}

func (a *consoleAPI) movedPrices(file movedSettings) ([]movedLine, error) {
	have, wrong, err := config.ReadPrices(a.home)
	if err != nil {
		return nil, clientError(err)
	}
	var lines []movedLine
	for _, name := range slices.Sorted(maps.Keys(file.Prices)) {
		price := file.Prices[name]
		line := movedLine{ID: "price:" + name, Kind: "price", Name: name, Price: &price}
		if err := price.Check(name); err != nil {
			line.Held = err.Error()
		} else if _, taken := have[name]; taken || wrong[name] != nil {
			line.Held = lang.Say("이미 있음")
		}
		line.take = []way{exchange(nil, &price, func(_ context.Context, change func(**config.Price) error) error {
			return a.changePrice(name, change)
		})}
		lines = append(lines, line)
	}
	return lines, nil
}

func (a *consoleAPI) movedMCP(file movedSettings) ([]movedLine, error) {
	var lines []movedLine
	for _, name := range slices.Sorted(maps.Keys(file.MCP)) {
		moved := file.MCP[name]
		s := config.MCPServer{External: moved.External, Command: moved.Command, Env: moved.Env, URL: moved.URL, Tools: moved.Tools}
		if moved.Token != nil {
			s.Token = *moved.Token
		}
		line := movedLine{ID: "mcp:" + name, Kind: "mcp", Name: name, Runs: cmp.Or(s.URL, commandLine(s.Command))}
		line.Incomplete = strings.Contains(line.Runs, mask) || moved.Token != nil && s.Token == "" || slices.Contains(slices.Collect(maps.Values(s.Env)), "")
		if row := a.mcpImport(name, s, nil); row.Taken {
			line.Held = lang.Say("이미 있음")
		} else {
			line.Held = row.Problem
		}
		data, err := json.Marshal(s)
		if err != nil {
			return nil, err
		}
		line.take = []way{exchange(savedMCP{}, savedMCP{Server: data}, func(ctx context.Context, change func(*savedMCP) error) error {
			return a.changeMCP(ctx, name, change)
		})}
		lines = append(lines, line)
	}
	return lines, nil
}

func (a *consoleAPI) movedMemory(file movedSettings) ([]movedLine, error) {
	text := strings.TrimSpace(file.Memory)
	if text == "" {
		return nil, nil
	}
	guides, err := a.conversations.Guides("")
	if err != nil {
		return nil, clientError(err)
	}
	line := movedLine{ID: "memory", Kind: "memory", Size: utf8.RuneCountInString(text)}
	if strings.Contains(guides[0].Text, text) {
		line.Held = lang.Say("이미 있음")
	}
	was, whole := guides[0].Text, text+"\n"
	if own := strings.TrimRight(was, "\r\n"); own != "" {
		whole = own + "\n\n" + whole
	}
	line.take = []way{exchange(was, whole, func(_ context.Context, change func(*string) error) error {
		guides, err := a.conversations.Guides("")
		if err != nil {
			return err
		}
		if err := change(&guides[0].Text); err != nil {
			return err
		}
		_, err = a.conversations.SaveMemory("", guides[0].Text, guides[0].Hash)
		a.settingsChanged()
		return err
	})}
	return []movedLine{line}, nil
}

func (a *consoleAPI) lookAtSettings(r *http.Request) (any, error) {
	var body struct{ Text string }
	if err := decode(r, &body, 16<<20); err != nil {
		return nil, err
	}
	file, err := readMoved(body.Text)
	if err != nil {
		return nil, err
	}
	lines, err := a.movedLines(file)
	return map[string]any{"lines": lines}, err
}

// movedLeft is a line that did not come in or go back, and why.
type movedLeft struct {
	Kind  string `json:"kind"`
	Name  string `json:"name,omitempty"`
	Error string `json:"error"`
}

// movedImport is the last import, with the ways back in the order the settings came in.
type movedImport struct {
	id    string
	backs []movedBack
}

type movedBack struct {
	line movedLine
	back func(context.Context) error
}

// importSettings takes in the lines that the person picked. One that fails keeps none of the others out.
func (a *consoleAPI) importSettings(r *http.Request) (any, error) {
	var body struct {
		Text string
		Take []string
	}
	if err := decode(r, &body, 16<<20); err != nil {
		return nil, err
	}
	file, err := readMoved(body.Text)
	if err != nil {
		return nil, err
	}
	a.moveMu.Lock()
	defer a.moveMu.Unlock()
	lines, err := a.movedLines(file)
	if err != nil {
		return nil, err
	}
	var backs []movedBack
	done, left := 0, []movedLeft{}
	for _, line := range lines {
		if line.Held != "" || !slices.Contains(body.Take, line.ID) {
			continue
		}
		failed := len(left)
		for _, take := range line.take {
			back, err := take(r.Context())
			if err != nil {
				left = append(left, movedLeft{line.Kind, line.Name, err.Error()})
			}
			if back != nil {
				backs = append(backs, movedBack{line, back})
			}
		}
		if len(left) == failed {
			done++
		}
	}
	answer := map[string]any{"done": done, "left": left}
	if len(backs) > 0 { // One that put nothing in leaves the way back of the last that did.
		a.moved = movedImport{rand.Text(), backs}
		answer["import"] = a.moved.id
	}
	return answer, nil
}

// returnSettings takes back the import that the person sees, the last line first.
func (a *consoleAPI) returnSettings(r *http.Request) (any, error) {
	var body struct{ Import string }
	if err := decode(r, &body, 1<<10); err != nil {
		return nil, err
	}
	a.moveMu.Lock()
	defer a.moveMu.Unlock()
	if body.Import == "" || body.Import != a.moved.id {
		return nil, &apiError{http.StatusConflict, lang.Errorf("되돌릴 수 없습니다. 그 뒤에 다른 설정을 가져왔거나 콘솔을 다시 켰습니다")}
	}
	left := []movedLeft{}
	for _, b := range slices.Backward(a.moved.backs) {
		if err := b.back(r.Context()); err != nil {
			left = append(left, movedLeft{b.line.Kind, b.line.Name, err.Error()})
		}
	}
	a.moved = movedImport{}
	return map[string]any{"left": left}, nil
}
