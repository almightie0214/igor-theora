package agentcli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

func (cmd Command) run(ctx context.Context, out io.Writer, args ...string) error {
	p := cmd.command("", args...)
	p.Stdout = out
	limit := 30 * time.Second
	if args[len(args)-1] == "login" {
		limit = sandbox.DefaultStall
		p.Stderr = out
		if out == os.Stderr {
			p.Stdin = os.Stdin
		}
	}
	exit, err := sandbox.StartManaged(ctx, p, limit, nil, 0)
	if err != nil {
		return err
	}
	x := <-exit
	return errors.Join(x.Err, x.Cleanup)
}

func (cmd Command) Login(ctx context.Context, out io.Writer) error {
	args := []string{"login"}
	if cmd.Provider.ID == "claude-cli" {
		args = []string{"auth", "login"}
	}
	if err := cmd.run(ctx, out, args...); err != nil {
		return lang.Errorf("%s 로그인 실패: %w", cmd.Provider.ID, err)
	}
	_, err := cmd.Status(ctx)
	return err
}
func (cmd Command) Status(ctx context.Context) (string, error) {
	if cmd.Provider.ID == "codex-cli" {
		if err := cmd.run(ctx, nil, "login", "status"); err != nil {
			return "", fmt.Errorf("codex login status: %w", err)
		}
		var email string
		err := cmd.codexServer(ctx, 0, func(c *client) (err error) {
			email, err = c.codexAccount()
			return err
		})
		return email, err
	}
	if cmd.Provider.ID == "claude-cli" {
		var out bytes.Buffer
		if err := cmd.run(ctx, &out, "auth", "status"); err != nil {
			return "", err
		}
		var status struct {
			LoggedIn *bool
			Email    string
		}
		if json.Unmarshal(out.Bytes(), &status) == nil {
			if status.LoggedIn != nil && !*status.LoggedIn {
				return "", lang.Errorf("Claude Code 로그인이 필요합니다")
			}
			return strings.TrimSpace(status.Email), nil
		}
		return "", nil
	}
	if cmd.Provider.ID == "agy" {
		var out bytes.Buffer
		if err := cmd.run(ctx, &out, "login", "--status"); err != nil {
			return "", err
		}
		return statusEmail(out.String()), nil
	}
	if cmd.Provider.ID == "muse-cli" {
		// Opening a session tells that Muse is signed in; initialize alone does not.
		return "", cmd.inspect(ctx, func(c *client, _ initialization, dir string) error {
			var info sessionInfo
			return c.call("session/new", object{"cwd": dir, "mcpServers": []object{}}, &info)
		})
	}
	return "", cmd.inspect(ctx, func(_ *client, _ initialization, _ string) error { return nil })
}

func statusEmail(text string) string {
	for _, field := range strings.Fields(text) {
		token := strings.Trim(field, ".,;:()[]<>\"'")
		if at := strings.IndexByte(token, '@'); at > 0 && at < len(token)-1 {
			return token
		}
	}
	return ""
}
func (cmd Command) Logout(ctx context.Context) error {
	if cmd.Provider.ID == "agy" || cmd.Provider.ID == "muse-cli" {
		return cmd.run(ctx, nil, "logout")
	}
	return nil
}

type models struct {
	CurrentModelID  string
	AvailableModels []modelOption
}
type modelDetails struct {
	TotalContextTokens, ContextWindow int
	ReasoningEfforts                  []json.RawMessage
}
type modelOption struct {
	ModelID, ID, Value string
	modelDetails
	Meta    modelDetails `json:"_meta"`
	Options []modelOption
}

func addOptions(list map[string]codex.Model, options []modelOption) {
	for _, opt := range options {
		if len(opt.Options) > 0 {
			addOptions(list, opt.Options)
			continue
		}
		name := cmp.Or(opt.ModelID, opt.ID, opt.Value)
		if name == "" {
			continue
		}
		model := codex.Model{ProviderWindow: cmp.Or(opt.Meta.TotalContextTokens, opt.TotalContextTokens, opt.ContextWindow, opt.Meta.ContextWindow)}
		for _, raw := range append(opt.Meta.ReasoningEfforts, opt.ReasoningEfforts...) {
			var v string
			if json.Unmarshal(raw, &v) != nil {
				var o struct{ ID, Value string }
				json.Unmarshal(raw, &o)
				v = cmp.Or(o.Value, o.ID)
			}
			if v != "" {
				model.Efforts = append(model.Efforts, v)
			}
		}
		list[name] = model
	}
}

func (cmd Command) Models(ctx context.Context) (map[string]codex.Model, error) {
	list := map[string]codex.Model{}
	if cmd.Provider.ID == "codex-cli" {
		err := cmd.codexServer(ctx, 0, func(c *client) error { return c.codexModels(list) })
		return list, err
	}
	if cmd.Provider.ID == "claude-cli" {
		// Each alias takes a Claude Code start of about two seconds; ask for all at once.
		ids := make([]string, len(cmd.Provider.Models))
		errs := make([]error, len(ids))
		var wg sync.WaitGroup
		for i, alias := range cmd.Provider.Models {
			wg.Go(func() { ids[i], errs[i] = cmd.claudeModel(ctx, alias) })
		}
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			return list, err
		}
		for _, id := range ids {
			list[id] = codex.Model{}
		}
		return list, nil
	}
	err := cmd.inspect(ctx, func(c *client, init initialization, dir string) error {
		addOptions(list, init.Meta.ModelState.AvailableModels)
		if len(list) > 0 {
			return nil
		}
		var info sessionInfo
		if err := c.call("session/new", object{"cwd": dir, "mcpServers": []object{}}, &info); err != nil {
			return err
		}
		collectACPModels(list, info)
		return nil
	})
	return list, err
}

func collectACPModels(list map[string]codex.Model, info sessionInfo) {
	modelOpt, effortOpt := info.option("model"), info.option("thought_level")
	var levels []string
	for _, o := range info.ConfigOptions {
		if o.ID == modelOpt {
			addOptions(list, o.Options)
		} else if o.ID == effortOpt {
			for _, level := range o.Options {
				if level.Value != "" {
					levels = append(levels, level.Value)
				}
			}
		}
	}
	if len(list) == 0 {
		addOptions(list, info.Models.AvailableModels)
	}
	if len(list) == 0 {
		list["default"] = codex.Model{}
	}
	assignACPEfforts(list, info.Models.AvailableModels, levels)
}

// When availableModels expands <model>-<effort> variants beside configOptions, keep base
// models only and derive each model's supported efforts from those variants.
func assignACPEfforts(list map[string]codex.Model, available []modelOption, levels []string) {
	if len(levels) == 0 {
		return
	}
	perModel, expanded := modelEffortMap(list, available, levels)
	for name, m := range list {
		if m.Efforts != nil {
			continue
		}
		if expanded {
			m.Efforts = orderedEfforts(levels, perModel[name])
		} else {
			m.Efforts = levels
		}
		list[name] = m
	}
}

func modelEffortMap(list map[string]codex.Model, available []modelOption, levels []string) (map[string][]string, bool) {
	perModel := map[string][]string{}
	expanded := false
	for _, opt := range available {
		id := cmp.Or(opt.ModelID, opt.ID, opt.Value)
		for _, level := range levels {
			base, ok := strings.CutSuffix(id, "-"+level)
			if !ok || base == "" {
				continue
			}
			if _, known := list[base]; !known {
				continue
			}
			expanded = true
			if !slices.Contains(perModel[base], level) {
				perModel[base] = append(perModel[base], level)
			}
		}
	}
	return perModel, expanded
}

func orderedEfforts(levels, supported []string) []string {
	var ordered []string
	for _, level := range levels {
		if slices.Contains(supported, level) {
			ordered = append(ordered, level)
		}
	}
	return ordered
}
func (cmd Command) inspect(ctx context.Context, fn func(*client, initialization, string) error) (err error) {
	dir, err := os.MkdirTemp("", "theora-acp-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(dir)) }()
	inspection := cmd
	if cmd.Provider.ID == "muse-cli" {
		// A check opens no lasting session: empty sessions would clutter the person's Muse Code history.
		inspection.Provider.Args = append(slices.Clone(cmd.Provider.Args), "--no-session-log")
	}
	return inspection.connect(ctx, dir, 0, func(c *client) error {
		init, err := c.initialize(cmd.Provider.ID == "grok-cli")
		if err != nil {
			return err
		}
		return fn(c, init, dir)
	})
}

func (cmd Command) Quota(ctx context.Context) (codex.Quota, error) {
	var data json.RawMessage
	switch cmd.Provider.ID {
	case "claude-cli":
		return cmd.claudeQuota(ctx)
	case "codex-cli":
		var limits codexLimits
		if err := cmd.codexServer(ctx, 0, func(c *client) error {
			return c.call("account/rateLimits/read", object{}, &limits)
		}); err != nil {
			return codex.Quota{}, err
		}
		return limits.quota()
	case "agy":
		var b bytes.Buffer
		if err := cmd.run(ctx, &b, "usage", "--json"); err != nil {
			return codex.Quota{}, err
		}
		data = b.Bytes()
	case "grok-cli":
		err := cmd.inspect(ctx, func(c *client, _ initialization, _ string) error { return c.call("_x.ai/billing", object{}, &data) })
		if err != nil {
			return codex.Quota{}, err
		}
	default:
		return codex.Quota{}, codex.ErrQuotaUnsupported
	}
	return parseQuota(data)
}

func parseQuota(raw []byte) (codex.Quota, error) {
	var q codex.Quota
	var doc any
	if json.Unmarshal(raw, &doc) != nil {
		return q, codex.ErrQuotaFormat
	}
	var walk func(string, string, any)
	walk = func(group, label string, value any) {
		switch v := value.(type) {
		case []any:
			for _, x := range v {
				walk(group, label, x)
			}
		case object:
			readWindow(&q, group, label, v)
			childGroup := group
			if name, ok := v["name"].(string); ok && name != "" {
				if _, hasBuckets := v["buckets"]; hasBuckets {
					childGroup = name
				} else if _, hasWindows := v["windows"]; hasWindows {
					childGroup = name
				}
			}
			for k, x := range v {
				walk(childGroup, k, x)
			}
		}
	}
	walk("", "", doc)
	if q.Credits == "" && len(q.Windows) == 0 {
		return q, codex.ErrQuotaFormat
	}
	return q, nil
}

func windowLabel(group, fallback string, v object) string {
	fields := map[string]string{}
	for k, x := range v {
		if s, ok := x.(string); ok && s != "" {
			fields[strings.ToLower(strings.ReplaceAll(k, "_", ""))] = s
		}
	}
	chosen := cmp.Or(fields["window"], fields["period"], fields["label"], fields["name"], fallback, "구독")
	if chosen == "weekly" {
		chosen = "1주"
	}
	if group != "" && !strings.Contains(chosen, group) {
		return chosen + " · " + group
	}
	return chosen
}

func readWindow(q *codex.Quota, group, label string, v object) {
	var w codex.QuotaWindow
	var known bool
	for k, x := range v {
		key := strings.ToLower(strings.ReplaceAll(k, "_", ""))
		n, num := x.(float64)
		s, _ := x.(string)
		switch key {
		case "remainingpercent", "remainingpercentage":
			if num {
				w.UsedPercent, known = 100-n, true
			}
		case "remainingfraction":
			if num {
				w.UsedPercent, known = 100-100*n, true
			}
		case "usedpercent", "usedpercentage":
			if num {
				w.UsedPercent, known = n, true
			}
		case "resetsat", "resetat", "resettime":
			w.ResetsAt = resetTime(x)
		case "credits", "balance":
			if num || s != "" {
				q.Credits = fmt.Sprint(x)
			}
		}
	}
	if known {
		w.Label = windowLabel(group, label, v)
		q.Windows = append(q.Windows, w)
	}
}

func resetTime(x any) time.Time {
	if n, ok := x.(float64); ok {
		return time.Unix(int64(n), 0).UTC()
	}
	s, _ := x.(string)
	t, _ := time.Parse(time.RFC3339, s)
	return t
}
