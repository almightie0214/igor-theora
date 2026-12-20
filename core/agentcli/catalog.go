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
	"regexp"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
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
	exit, err := sandbox.StartManaged(ctx, p, limit, nil)
	if err != nil {
		return err
	}
	x := <-exit
	return errors.Join(x.Err, x.Cleanup)
}

func (cmd Command) Login(ctx context.Context, out io.Writer) error {
	if cmd.Provider.ID == "agy" {
		if _, err := cmd.Status(ctx); err == nil {
			return nil
		}
	}
	args := []string{"login"}
	if cmd.Provider.ID == "claude-cli" {
		args = []string{"auth", "login"}
	}
	if err := cmd.run(ctx, out, args...); err != nil {
		return fmt.Errorf("%s 로그인 실패: %w", cmd.Provider.ID, err)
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
		var status struct{ LoggedIn *bool }
		if json.Unmarshal(out.Bytes(), &status) == nil && status.LoggedIn != nil && !*status.LoggedIn {
			return "", errors.New("Claude Code 로그인이 필요합니다")
		}
		return "", nil
	}
	if cmd.Provider.ID == "agy" {
		return "", cmd.run(ctx, nil, "login", "--status")
	}
	return "", cmd.inspect(ctx, func(_ *client, _ initialization, _ string) error { return nil })
}
func (cmd Command) Logout(ctx context.Context) error {
	if cmd.Provider.ID == "agy" {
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

var geminiID = regexp.MustCompile(`\bgemini-[a-z0-9][a-z0-9.-]*`)

func (cmd Command) Models(ctx context.Context) (map[string]codex.Model, error) {
	list := map[string]codex.Model{}
	if cmd.Provider.ID == "codex-cli" {
		err := cmd.codexServer(ctx, 0, func(c *client) error { return c.codexModels(list) })
		return list, err
	}
	if cmd.Provider.ID == "claude-cli" {
		for _, alias := range cmd.Provider.Models {
			list[alias] = codex.Model{}
		}
		return list, nil
	}
	if cmd.Provider.ID == "agy" {
		var b bytes.Buffer
		if err := cmd.run(ctx, &b, "models"); err != nil {
			return nil, err
		}
		var opts []modelOption
		if json.Unmarshal(b.Bytes(), &opts) == nil {
			addOptions(list, opts)
		} else {
			for _, name := range geminiID.FindAllString(b.String(), -1) {
				list[name] = codex.Model{}
			}
		}
		if len(list) > 0 {
			return list, nil
		}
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
		addOptions(list, info.Models.AvailableModels)
		var levels []string
		for _, o := range info.ConfigOptions {
			if o.ID == info.option("model") {
				addOptions(list, o.Options)
			} else if o.ID == info.option("thought_level") {
				for _, level := range o.Options {
					levels = append(levels, level.Value)
				}
			}
		}
		if len(list) == 0 {
			list["default"] = codex.Model{}
		}
		for name, m := range list {
			if m.Efforts == nil {
				m.Efforts = levels
				list[name] = m
			}
		}
		return nil
	})
	return list, err
}
func (cmd Command) inspect(ctx context.Context, fn func(*client, initialization, string) error) (err error) {
	dir, err := os.MkdirTemp("", "theora-acp-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, fileio.RemoveAll(dir)) }()
	return cmd.connect(ctx, dir, 0, func(c *client) error {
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
	var walk func(string, any)
	walk = func(label string, value any) {
		switch v := value.(type) {
		case []any:
			for _, x := range v {
				walk(label, x)
			}
		case object:
			readWindow(&q, label, v)
			for k, x := range v {
				walk(k, x)
			}
		}
	}
	walk("", doc)
	if q.Credits == "" && len(q.Windows) == 0 {
		return q, codex.ErrQuotaFormat
	}
	return q, nil
}

func readWindow(q *codex.Quota, label string, v object) {
	var w codex.QuotaWindow
	var known bool
	for k, x := range v {
		key := strings.ToLower(strings.ReplaceAll(k, "_", ""))
		n, num := x.(float64)
		s, _ := x.(string)
		switch key {
		case "label", "name", "window", "period":
			if s != "" {
				w.Label = s
			}
		case "remainingpercent", "remainingpercentage":
			if num {
				w.UsedPercent = 100 - n
				known = true
			}
		case "remainingfraction":
			if num {
				w.UsedPercent = 100 - 100*n
				known = true
			}
		case "usedpercent", "usedpercentage":
			if num {
				w.UsedPercent = n
				known = true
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
		w.Label = cmp.Or(w.Label, label, "구독")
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
