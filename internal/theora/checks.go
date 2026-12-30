package theora

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/speech"
)

// check is one thing that Theora needs. Value is what there is, and Problem why the person should mend it.
type check struct {
	Name    string `json:"name"`
	title   string
	Value   string `json:"value,omitempty"`
	Problem string `json:"problem,omitempty"`
	// Mend is what the Windows app can do for the sandbox: register or profile.
	Mend string   `json:"mend,omitempty"`
	err  error    // what Problem says, when an error is the problem
	more []error  // what else the report says
	own  []string // names of the person, which the report hides
}

func (a *consoleAPI) stateRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"GET /api/checks":                 func(r *http.Request) (any, error) { return a.checks(r.Context()), nil },
		"GET /api/report":                 a.report,
		"GET /api/space/{part}":           a.space,
		"POST /api/settings/reveal":       a.revealSettings,
		"GET /api/settings/moved":         a.exportSettings,
		"POST /api/settings/moved/look":   a.lookAtSettings,
		"POST /api/settings/moved":        a.whenReady(a.importSettings),
		"POST /api/settings/moved/return": a.whenReady(a.returnSettings),
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}

func (a *consoleAPI) revealSettings(r *http.Request) (any, error) {
	if err := a.onThisPC(r); err != nil {
		return nil, err
	}
	return okResult(openFolder(filepath.Join(a.home, "config")))
}

// checks looks at everything at once. Nothing is connected or started for it but the programs that tell their version.
func (a *consoleAPI) checks(ctx context.Context) []check {
	list := []check{
		{Name: "theora", title: "Theora"}, {Name: "files", title: lang.Say("설정 파일")}, {Name: "sandbox", title: lang.Say("샌드박스")}, {Name: "git", title: "Git"}, {Name: "node", title: "Node.js"},
		{Name: "accounts", title: lang.Say("계정")}, {Name: "mcp", title: "MCP"}, {Name: "voice", title: lang.Say("음성 서버")}, {Name: "space", title: lang.Say("여유 공간")},
	}
	look := []func(context.Context, *check) error{a.checkTheora, a.checkFiles, checkSandbox, checkGit, checkNode, a.checkAccounts, a.checkMCP, a.checkVoice, a.checkSpace}
	var group sync.WaitGroup
	for i := range list {
		group.Go(func() {
			if err := look[i](ctx, &list[i]); err != nil {
				list[i].Problem, list[i].err = err.Error(), err
			}
		})
	}
	group.Wait()
	return list
}

func (a *consoleAPI) checkTheora(_ context.Context, c *check) error {
	c.Value = ownVersion()
	return nil
}

func (a *consoleAPI) checkFiles(_ context.Context, c *check) error {
	files, unread := a.unreadSettings()
	c.Value = lang.Say("%d개", files)
	names := make([]string, len(unread))
	for i, f := range unread {
		names[i], c.more = f.Name, append(c.more, f.err)
	}
	if len(names) > 0 {
		c.Problem = lang.Say("%s · 읽지 못함", strings.Join(names, ", "))
	}
	return nil
}

func checkSandbox(ctx context.Context, c *check) error {
	version, err := sandbox.Check(ctx)
	if version != "" {
		c.Value = "srt " + version
	}
	if broken, ok := errors.AsType[*sandbox.Broken](err); ok {
		c.Mend = broken.Mend
	}
	return err
}

var versionNumber = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)+`)

func programVersion(ctx context.Context, exe string) (string, error) {
	cmd := gitops.Command(ctx, exe, "--version")
	cmd.Dir = os.TempDir() // outside of any repository
	out, err := cmd.Output()
	return versionNumber.FindString(string(out)), err
}

func checkGit(ctx context.Context, c *check) error {
	exe, err := gitops.Executable()
	if err == nil {
		c.Value, err = programVersion(ctx, exe)
	}
	return err
}

func checkNode(ctx context.Context, c *check) (err error) {
	c.Value, err = programVersion(ctx, sandbox.NodePath())
	return err
}

// noList leaves the reason to the report. The files of settings have a line of their own, and what the line opens tells it too.
func (c *check) noList(err error) error {
	c.more = append(c.more, err)
	return lang.Errorf("목록을 읽지 못함")
}

func (a *consoleAPI) checkAccounts(ctx context.Context, c *check) error {
	list, err := consoleAccounts(ctx, a.home, a.profile, a.db)
	if err != nil {
		return c.noList(err)
	}
	n, broken := 0, []string{}
	for _, account := range list.Accounts {
		if account.Account != "" {
			n++
		}
		name := account.Provider
		for _, p := range list.Providers {
			if p.ID == account.Provider {
				name = p.Name
			}
		}
		if own := cmp.Or(account.Name, account.Email); own != "" {
			name += " " + own
			c.own = append(c.own, own)
		}
		switch {
		case account.AuthError != "" && strings.HasPrefix(account.Provider, "acp:"):
			broken, c.more = append(broken, name+" "+lang.Say("연결 실패")), append(c.more, account.err)
		case account.AuthError != "":
			broken, c.more = append(broken, lang.Say("%s 인증 파일 오류", name)), append(c.more, account.err)
		case !account.LoggedIn || account.Rejection != nil:
			broken = append(broken, lang.Say("%s 로그인 필요", name))
			if account.Rejection != nil && account.Rejection.Status != 0 {
				c.more = append(c.more, lang.Errorf("HTTP %d", account.Rejection.Status))
			}
		}
	}
	c.Value = lang.Say("%d개", n)
	c.Problem = strings.Join(broken, ", ")
	return nil
}

// checkMCP tells of the last connection to each server that is on.
func (a *consoleAPI) checkMCP(_ context.Context, c *check) error {
	list := a.readMCP()
	if list.Error != "" {
		return c.noList(list.err)
	}
	n, broken := 0, []string{}
	for _, row := range list.Servers {
		if !row.On {
			continue
		}
		n++
		if words := map[string]string{"fail": lang.Say("연결 실패"), "err": lang.Say("쓸 수 없는 항목"), "login": lang.Say("로그인 필요"), "token": lang.Say("토큰 필요"), "relogin": lang.Say("다시 로그인 필요")}[row.State]; words != "" {
			broken = append(broken, row.Name+" "+words)
			if row.err != nil {
				c.more = append(c.more, lang.Errorf("%s: %w", ownName(row.Name), row.err))
			}
		}
	}
	c.Value = lang.Say("%d개", n)
	c.Problem = strings.Join(broken, ", ")
	return nil
}

func (a *consoleAPI) checkVoice(ctx context.Context, c *check) error {
	console, err := config.ReadConsole(a.home)
	if err != nil {
		return nil
	}
	if !customVoice(console.Voice) {
		return a.checkManagedVoice(console, c)
	}
	if strings.TrimSpace(console.Voice.URL) == "" {
		c.Value = lang.Say("설정 안 함")
		return nil
	}
	if !speech.IsLoopback(console.Voice.URL) {
		c.Value = lang.Say("설정됨")
		return nil
	}
	if err := speech.Probe(ctx, console.Voice.URL); err != nil {
		return err
	}
	c.Value = lang.Say("연결됨")
	return nil
}

func (a *consoleAPI) checkSpace(_ context.Context, c *check) error {
	free, err := fileio.FreeSpace(a.home)
	if err != nil {
		return err
	}
	size := fmt.Sprintf("%.1fGB", float64(free)/(1<<30))
	if free >= 10<<30 {
		size = fmt.Sprintf("%dGB", free>>30)
	}
	c.Value = size
	if free < lowSpace {
		c.Problem = size
	}
	return nil
}
