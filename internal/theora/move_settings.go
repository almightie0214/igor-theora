package theora

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
)

const movedFormat = 1

// movedSettings is the file that carries the settings to another computer. Accounts, keys, the rules of permission and the
// phones that hear of news stay where they are.
type movedSettings struct {
	Format    int                     `json:"theora_settings"`
	Console   json.RawMessage         `json:"console,omitempty"`
	Providers []config.CustomProvider `json:"custom_providers,omitempty"`
	Roles     *config.Roles           `json:"roles,omitempty"`
	Unused    []config.ModelName      `json:"unused_models"`
	Prices    config.Prices           `json:"prices,omitempty"`
	MCP       map[string]movedServer  `json:"mcp,omitempty"`
	Memory    string                  `json:"memory,omitempty"`
}

// movedConsole leaves out what holds for one computer alone: its folders and programs, and when archives go for good.
type movedConsole struct {
	config.Console
	Favorites   *int `json:"favorites,omitempty"`
	Editor      *int `json:"editor,omitempty"`
	Shell       *int `json:"shell,omitempty"`
	DeleteAfter *int `json:"delete_after,omitempty"`
}

// movedServer has its keys empty. The person writes them in the file or in the console.
type movedServer struct {
	External *bool             `json:"external,omitempty"`
	Command  []string          `json:"command,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	URL      string            `json:"url,omitempty"`
	Token    *string           `json:"token,omitempty"`
	Tools    []string          `json:"tools,omitempty"`
}

// movedLine is one thing that a file has. Settings and roles take the place of those here, and the rest is added.
type movedLine struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // console, provider, roles, price, mcp or memory
	Name string `json:"name,omitempty"`
	// Changes are the settings or the roles that would be others than now.
	Changes  []string      `json:"changes,omitempty"`
	Runs     string        `json:"runs,omitempty"` // the command or the address
	Price    *config.Price `json:"price,omitempty"`
	Size     int           `json:"size,omitempty"`
	NeedsKey bool          `json:"needs_key,omitempty"`
	Held     string        `json:"held,omitempty"` // why it does not come in
	take     func(context.Context) (back func(context.Context) error, err error)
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
	servers, invalid := config.LoadMCP(a.profile)
	if err := errors.Join(err1, err2, err3, err4, err5, invalid["mcp.json"]); err != nil {
		return nil, clientError(err)
	}
	for i := range providers.Custom {
		providers.Custom[i].Args = hideArgs(providers.Custom[i].Args)
	}
	file.Providers, file.Roles, file.Unused, file.Prices, file.Memory = providers.Custom, &roles, append([]config.ModelName{}, unused...), prices, guides[0].Text
	file.MCP = map[string]movedServer{}
	for name, s := range servers {
		moved := movedServer{External: s.External, Command: hideArgs(s.Command), Env: map[string]string{}, URL: hideKeys(s.URL, mask), Tools: s.Tools}
		for key := range s.Env {
			moved.Env[key] = ""
		}
		if s.Token != "" {
			moved.Token = new("")
		}
		file.MCP[name] = moved
	}
	return file, nil
}

var keyFlag = regexp.MustCompile(`(?i)^-.*(?:key|token|secret|password)$`)

func hideArgs(args []string) []string {
	args = slices.Clone(args)
	for i, arg := range args {
		if i > 0 && keyFlag.MatchString(args[i-1]) {
			args[i] = mask
		} else {
			args[i] = hideKeys(arg, mask)
		}
	}
	return args
}

func readMoved(text string) (file movedSettings, err error) {
	data := []byte(strings.TrimPrefix(text, "\ufeff"))
	var head struct {
		Format *int `json:"theora_settings"`
	}
	if json.Unmarshal(data, &head) != nil || head.Format == nil {
		return file, &apiError{400, lang.Errorf("Theora 설정 파일이 아닙니다")}
	}
	if *head.Format != movedFormat {
		return file, &apiError{400, lang.Errorf("이 Theora가 읽을 수 없는 설정 파일입니다 (형식 %d)", *head.Format)}
	}
	if err := fileio.DecodeJSON("theora_settings", data, &file, true); err != nil {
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
		line.Held = a.language().Error(err)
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
	next := now
	if err := into(&next); err != nil {
		return nil, err
	}
	line.Changes = changedFields(now, next)
	line.take = func(context.Context) (func(context.Context) error, error) {
		was, now, err := a.changeConsole(into)
		if err != nil {
			return nil, err
		}
		a.checkAwake()
		a.settingsChanged()
		return func(context.Context) error {
			_, _, err := a.changeConsole(func(c *config.Console) error {
				if !reflect.DeepEqual(*c, now) {
					return errMoved
				}
				*c = was
				return nil
			})
			a.checkAwake()
			a.settingsChanged()
			return err
		}, nil
	}
	return []movedLine{a.unchanged(line)}, nil
}

var errMoved = lang.Errorf("가져온 뒤에 바뀌어 되돌리지 않았습니다")

func (a *consoleAPI) unchanged(line movedLine) movedLine {
	if len(line.Changes) == 0 {
		line.Held = a.language().Say("지금과 같음")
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
		line.NeedsKey = strings.Contains(line.Runs, mask)
		if slices.ContainsFunc(have.Custom, func(own config.CustomProvider) bool { return own.ID == p.ID }) {
			line.Held = a.language().Say("이미 있음")
		}
		line.take = func(context.Context) (func(context.Context) error, error) {
			return func(context.Context) error {
				return a.changeProviders(func(all []config.CustomProvider) []config.CustomProvider {
					return slices.DeleteFunc(all, func(own config.CustomProvider) bool { return own.ID == p.ID })
				})
			}, a.changeProviders(func(all []config.CustomProvider) []config.CustomProvider { return append(all, p) })
		}
		lines = append(lines, line)
	}
	return lines, nil
}

func (a *consoleAPI) changeProviders(change func([]config.CustomProvider) []config.CustomProvider) error {
	settings, err := config.ReadProviders(a.home)
	if err != nil {
		return err
	}
	settings.Custom = change(settings.Custom)
	return a.putProviders(settings)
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
	if file.Roles == nil {
		return nil, nil
	}
	have, err1 := config.ReadProviders(a.home)
	roles, err2 := configuredRoles(a.home)
	unused, err3 := config.ReadUnusedModels(a.home)
	if err := errors.Join(err1, err2, err3); err != nil {
		return nil, clientError(err)
	}
	line := movedLine{ID: "roles", Kind: "roles", Changes: changedFields(roles, *file.Roles)}
	other := file.Unused != nil && !slices.Equal(file.Unused, unused)
	if other {
		line.Changes = append(line.Changes, "unused")
	}
	line = a.unchanged(line)
	// Those that the file brings are among them by then.
	if err := provider.WithCustom(append(have.Custom, file.Providers...)).CheckRoles(*file.Roles); err != nil {
		line.Held = a.language().Error(err)
	}
	line.take = func(ctx context.Context) (func(context.Context) error, error) {
		if err := a.putRoles(ctx, *file.Roles); err != nil {
			return nil, err
		}
		back := func(ctx context.Context) error {
			if now, err := configuredRoles(a.home); err != nil || len(changedFields(now, *file.Roles)) > 0 {
				return cmp.Or(err, errMoved)
			}
			return a.putRoles(ctx, roles)
		}
		if !other {
			return back, nil
		}
		return func(ctx context.Context) error {
			return errors.Join(back(ctx), a.putUnused(file.Unused, unused))
		}, a.putUnused(unused, file.Unused)
	}
	return []movedLine{line}, nil
}

// putUnused turns models off as they are in the list, unless another did meanwhile.
func (a *consoleAPI) putUnused(was, now []config.ModelName) error {
	a.rolesMu.Lock()
	defer a.rolesMu.Unlock()
	if saved, err := config.ReadUnusedModels(a.home); err != nil || !slices.Equal(saved, was) {
		return cmp.Or(err, errMoved)
	}
	defer a.settingsChanged()
	return config.SaveUnusedModels(a.home, append([]config.ModelName{}, now...))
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
			line.Held = a.language().Error(err)
		} else if _, taken := have[name]; taken || wrong[name] != nil {
			line.Held = a.language().Say("이미 있음")
		}
		line.take = func(context.Context) (func(context.Context) error, error) {
			return func(context.Context) error { return a.putPrice(name, nil) }, a.putPrice(name, &price)
		}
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
		line.NeedsKey = strings.Contains(line.Runs, mask) || moved.Token != nil && s.Token == "" || slices.Contains(slices.Collect(maps.Values(s.Env)), "")
		if row := a.mcpImport(name, s, nil); row.Taken {
			line.Held = a.language().Say("이미 있음")
		} else {
			line.Held = row.Problem
		}
		line.take = func(context.Context) (func(context.Context) error, error) {
			_, err := a.saveMCPEntry(name, mcpEdit{Off: true, MCPServer: s})
			a.settingsChanged()
			return func(ctx context.Context) error { return a.removeMCP(ctx, name) }, err
		}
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
		line.Held = a.language().Say("이미 있음")
	}
	line.take = func(context.Context) (func(context.Context) error, error) {
		guides, err := a.conversations.Guides("")
		if err != nil {
			return nil, err
		}
		was := guides[0]
		whole := text + "\n"
		if own := strings.TrimRight(was.Text, "\r\n"); own != "" {
			whole = own + "\n\n" + whole
		}
		now, err := a.conversations.SaveMemory("", whole, was.Hash)
		a.settingsChanged()
		return func(context.Context) error {
			_, err := a.conversations.SaveMemory("", was.Text, now.Hash)
			a.settingsChanged()
			return err
		}, err
	}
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
	a.moveBack = nil
	var failed lang.List
	for _, line := range lines {
		if line.Held != "" || !slices.Contains(body.Take, line.ID) {
			continue
		}
		back, err := line.take(r.Context())
		if err != nil {
			failed = append(failed, lang.Errorf("%s: %w", cmp.Or(line.Name, line.Kind), err))
			continue
		}
		a.moveBack = append(a.moveBack, back)
	}
	answer := map[string]any{"done": len(a.moveBack)}
	if len(failed) > 0 {
		answer["error"] = a.language().Error(failed)
	}
	return answer, nil
}

// returnSettings takes back the last import, the last line first.
func (a *consoleAPI) returnSettings(r *http.Request) (any, error) {
	a.moveMu.Lock()
	defer a.moveMu.Unlock()
	var failed lang.List
	for _, back := range slices.Backward(a.moveBack) {
		if err := back(r.Context()); err != nil {
			failed = append(failed, err)
		}
	}
	a.moveBack = nil
	if len(failed) > 0 {
		return nil, &apiError{http.StatusConflict, failed}
	}
	return okResult(nil)
}
