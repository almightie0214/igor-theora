package theora

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/store"
)

type consoleAccount struct {
	Name      string `json:"name,omitempty"`
	AuthError string `json:"auth_error,omitempty"`
	store.AccountSnapshot
	Kind      string              `json:"kind,omitempty"`
	Email     string              `json:"email,omitempty"`
	LoggedIn  bool                `json:"logged_in"`
	Rejection *provider.Rejection `json:"rejection,omitempty"`
	err       error               // what AuthError says
}

// connection is how a provider is reached: directly or through a CLI, and whether a subscription pays for its calls.
type connection struct {
	Transport    string `json:"transport"`
	Subscription bool   `json:"subscription"`
}

func connectionOf(p codex.Provider) connection { return connection{p.Transport(), p.BySubscription()} }

type accountProvider struct {
	connection
	// Install tells how to install a program that this PC does not have.
	Install      *provider.Install `json:"install,omitempty"`
	MultiAccount bool              `json:"multi_account"`
	Isolation    string            `json:"isolation"`
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	// Group is the account order the provider shares; GroupName names it on screen.
	Group          string `json:"group"`
	GroupName      string `json:"group_name"`
	OptionalKey    bool   `json:"optional_key,omitempty"`
	Key            bool   `json:"key"`
	ServiceAccount bool   `json:"service_account"`
	JudgeOnly      bool   `json:"judge_only"`
	// ByAddress says that a new account is not offered by this name but as a custom API.
	ByAddress bool `json:"by_address,omitempty"`
}

type accountList struct {
	Login      *loginView        `json:"login,omitempty"`
	Providers  []accountProvider `json:"providers"`
	Accounts   []consoleAccount  `json:"accounts"`
	OrderError string            `json:"order_error,omitempty"`
	// Claude Console logins read the Anthropic API balance and answer no model calls.
	Consoles     []provider.ConsoleLogin `json:"consoles"`
	ConsoleError string                  `json:"console_error,omitempty"`
}

func consoleAccounts(ctx context.Context, home, profile string, db *store.Store) (*accountList, error) {
	dir, err := config.SecretsDir(profile)
	if err != nil {
		return nil, err
	}
	roles, err := configuredRoles(home)
	if err != nil {
		return nil, err
	}
	var saved []store.AccountSnapshot
	if db != nil {
		saved, err = db.Accounts()
		if err != nil {
			return nil, err
		}
	}
	registry, err := provider.Providers(home)
	if err != nil {
		return nil, err
	}
	accounts, orderError, err := registry.AccountStatus(ctx, dir)
	if err != nil {
		return nil, err
	}
	rows, err := accountRows(db, roles, accounts, saved)
	if err != nil {
		return nil, err
	}
	list := &accountList{Accounts: rows, OrderError: errorText(orderError)}
	if list.Consoles, err = provider.ConsoleLogins(dir); err != nil {
		list.ConsoleError = err.Error()
	}
	for _, p := range registry {
		install, missing := provider.InstallInfo(p)
		row := accountProvider{connection: connectionOf(p), Isolation: p.Isolation(), MultiAccount: p.MultiAccount(), ID: p.ID, Name: p.Name,
			Group: p.Group(), GroupName: cmp.Or(codex.Companies[p.Company], p.Name), OptionalKey: p.Key && !p.KeyOnly, Key: p.Key && !p.ServiceAccount, ServiceAccount: p.ServiceAccount, JudgeOnly: p.JudgeOnly, ByAddress: p.ByAddress}
		if missing {
			row.Install = &install
		}
		list.Providers = append(list.Providers, row)
	}
	return list, nil
}

func accountRows(db *store.Store, roles config.Roles, accounts []provider.AccountInfo, saved []store.AccountSnapshot) ([]consoleAccount, error) {
	snapshots := make(map[[2]string]store.AccountSnapshot, len(saved))
	for _, s := range saved {
		snapshots[[2]string{s.Provider, s.Account}] = s
	}
	seen := map[string]bool{}
	rows := []consoleAccount{}
	for _, info := range accounts {
		s := snapshots[[2]string{info.Provider, info.Key}]
		s.Provider, s.Account = info.Provider, info.Key
		if s.Windows == nil {
			s.Windows = []store.AccountWindow{}
		}
		for i := range s.Windows {
			s.Windows[i].Label = codex.WindowLabel(s.Windows[i].Label)
		}
		rejected, err := s.State.CurrentRejection(db, info.Provider, info.Key, info.Revision)
		if err != nil {
			return nil, err
		}
		rows = append(rows, consoleAccount{AccountSnapshot: s, Name: info.Name, AuthError: errorText(info.AuthError), err: info.AuthError, Kind: info.Kind, Email: info.Email, LoggedIn: info.AuthError == nil && (info.Kind != "cli" || rejected == nil), Rejection: rejected})
		seen[info.Provider] = true
	}
	for _, targets := range roles.All() {
		for _, t := range targets {
			if !seen[t.Provider] {
				rows = append(rows, consoleAccount{AccountSnapshot: store.AccountSnapshot{Provider: t.Provider, Windows: []store.AccountWindow{}}})
				seen[t.Provider] = true
			}
		}
	}
	return rows, nil
}

func accountStatus(ctx context.Context, home, profile string, db *store.Store, out io.Writer) error {
	list, err := consoleAccounts(ctx, home, profile, db)
	if err != nil {
		return err
	}
	if list.OrderError != "" {
		if _, err := fmt.Fprintln(out, list.OrderError); err != nil {
			return err
		}
	}
	for _, a := range list.Accounts {
		if _, err := fmt.Fprintln(out, a.statusLine()); err != nil {
			return err
		}
	}
	return nil
}

func (a consoleAccount) statusLine() string {
	if a.AuthError != "" {
		return cmp.Or(a.Name, a.Account) + " · " + a.AuthError
	}
	if !a.LoggedIn {
		return lang.Say("%s: 로그인 없음 · theora login %s", a.Provider, a.Provider)
	}
	parts := []string{cmp.Or(a.Name, a.Account)}
	if a.Email != "" {
		masked := "••••"
		if at := strings.LastIndexByte(a.Email, '@'); at >= 0 {
			letters := []rune(a.Email[:at])
			masked = string(letters[:min(2, len(letters))]) + masked + a.Email[at:]
		}
		parts = append(parts, masked)
	}
	for _, w := range a.Windows {
		value := lang.Say("모름")
		if w.RemainingPercent != nil {
			value = strconv.FormatFloat(*w.RemainingPercent, 'f', -1, 64) + "%"
		}
		parts = append(parts, strings.TrimSpace(w.Label+" "+value))
	}
	if a.Credits != "" {
		parts = append(parts, lang.Say("잔액 %s", a.Credits))
	}
	if r := a.Rejection; r != nil {
		label := lang.Say("거부됨")
		if r.Status > 0 {
			label += " " + strconv.Itoa(r.Status)
		}
		parts = append(parts, label)
		if r.Reason != "" {
			parts = append(parts, oneLine(r.Reason))
		}
		parts = append(parts, lang.Say("다시 로그인 필요"), "theora login "+a.Provider)
	}
	return strings.Join(parts, " · ")
}

func logoutAccount(ctx context.Context, home, profile string, db *store.Store, key string) (string, error) {
	dir, err := config.SecretsDir(profile)
	if err != nil {
		return "", err
	}
	registry, err := provider.Providers(home)
	if err != nil {
		return "", err
	}
	if db == nil {
		return registry.Logout(ctx, dir, key, nil)
	}
	return registry.Logout(ctx, dir, key, db)
}

func logoutCommand(ctx context.Context, home, profile string, db *store.Store, key string, out io.Writer) error {
	dir, err := config.SecretsDir(profile)
	if err != nil {
		return err
	}
	name := provider.AccountName(dir, key)
	id, err := logoutAccount(ctx, home, profile, db, key)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, lang.Say("%s 로그아웃함 · 다시 쓰려면 theora login %s", name, id))
	return err
}

func (a *consoleAPI) logout(r *http.Request) (any, error) {
	a.accountsMu.Lock()
	defer a.accountsMu.Unlock()
	id, err := logoutAccount(r.Context(), a.home, a.profile, a.db, r.PathValue("account"))
	if errors.Is(err, provider.ErrNoAccount) {
		return nil, &apiError{404, err}
	}
	if err == nil {
		err = a.accountsChanged()
	}
	return map[string]string{"provider": id}, err
}

// recheckInstalls rereads the system PATH so a program that the person installed since Theora started is found.
// Only this request rereads it; reading accounts keeps looking at the PATH the process has.
func (a *consoleAPI) recheckInstalls(r *http.Request) (any, error) {
	var body struct {
		Provider string
	}
	if err := decode(r, &body, 4096); err != nil {
		return nil, err
	}
	if err := config.RefreshPath(); err != nil {
		return nil, err
	}
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	p, ok := registry.Find(body.Provider)
	if !ok {
		return nil, &apiError{400, lang.Errorf("알 수 없는 제공자입니다")}
	}
	_, missing := provider.InstallInfo(p)
	return map[string]any{"provider": p.ID, "installed": !missing}, nil
}

func (a *consoleAPI) refreshAccounts(r *http.Request) (any, error) {
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	a.accountsMu.Lock()
	defer a.accountsMu.Unlock()
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	failures, err := registry.RefreshQuotas(r.Context(), dir, a.providerClient, a.db, a.settingsChanged)
	a.settingsChanged()
	texts := map[string]string{}
	for key, failure := range failures {
		texts[key] = failure.Error()
	}
	return map[string]any{"errors": texts}, err
}
