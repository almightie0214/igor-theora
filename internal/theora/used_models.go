package theora

import (
	"cmp"
	"context"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
)

type usedModel struct {
	config.ModelName
	connection
	Isolation     string `json:"isolation"`
	ContextWindow int    `json:"context_window,omitzero"`
	Endpoint      string `json:"endpoint,omitempty"`
	// Host distinguishes custom API servers without publishing any path in the model list.
	Host string `json:"host,omitempty"`
	// Efforts is null when neither the list nor a measurement says; [] when the model takes none.
	Efforts []string `json:"efforts"`
	Tiers   []string `json:"service_tiers,omitempty"`
	Used    bool     `json:"used"`
	// Family is what the versions of the model share; Older marks one that is not the latest of it, which is off unless
	// the person turned it on or a role uses it.
	Family string   `json:"family"`
	Older  bool     `json:"older,omitzero"`
	Roles  []string `json:"roles,omitempty"`
	// JudgeOnly marks a model that only answers judgments, which conversations and the other roles cannot use.
	JudgeOnly bool `json:"judge_only,omitzero"`
	// Group is the company whose accounts all try the model in one order; GroupName names it on screen.
	Group     string `json:"group"`
	GroupName string `json:"group_name"`
	// Via is how the accounts that answer the model are reached, each way once.
	Via []connection `json:"via"`
	// Price is what the person wrote down for it.
	Price  *config.Price `json:"price,omitempty"`
	info   codex.Model
	usable bool
}

type usedCatalog struct {
	Models   []usedModel       `json:"models"`
	Problems map[string]string `json:"problems"`
	// Implementer is the first model that the work role names, which a conversation may hand work to.
	Implementer *config.ModelName `json:"implementer,omitempty"`
	// EffortCandidates are what a conversation offers for a model whose efforts nobody knows yet;
	// its first request measures them.
	EffortCandidates []string `json:"effort_candidates"`
	unused, older    []config.ModelName
	usedBy           map[config.ModelName][]string
}

type lookup int

const (
	noLookup lookup = iota
	staleLookup
	fullLookup
)

func (a *consoleAPI) usedModels(r *http.Request) (any, error) {
	return a.readUsedModels(r.Context(), staleLookup)
}

func (a *consoleAPI) refreshUsedModels(r *http.Request) (any, error) {
	jobs, err := a.usedProviders(r.Context(), &usedCatalog{}, fullLookup)
	if err != nil {
		return nil, err
	}
	for _, job := range jobs {
		select {
		case <-job.done:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	c, err := a.readUsedModels(r.Context(), noLookup)
	if err != nil {
		return nil, err
	}
	for id, job := range jobs {
		if job.err != nil {
			c.Problems[id] = errorText(job.err)
		}
	}
	return c, nil
}

func (a *consoleAPI) readUsedModels(ctx context.Context, mode lookup) (*usedCatalog, error) {
	roles, err := configuredRoles(a.home)
	if err != nil {
		return nil, err
	}
	unused, err := config.ReadUnusedModels(a.home)
	if err != nil {
		return nil, err
	}
	older, err := config.ReadOlderModels(a.home)
	if err != nil {
		return nil, err
	}
	c := &usedCatalog{Models: []usedModel{}, Problems: map[string]string{}, EffortCandidates: provider.EffortCandidates, unused: unused, older: older}
	if len(roles.Implementer) > 0 {
		c.Implementer = &config.ModelName{Provider: roles.Implementer[0].Provider, Model: roles.Implementer[0].Model}
	}
	c.usedBy = rolesUsing(roles)
	if _, err := a.usedProviders(ctx, c, mode); err != nil {
		return nil, err
	}
	c.serve()
	c.sortVersions()
	prices, _, err := config.ReadPrices(a.home)
	if err != nil {
		return nil, err
	}
	for i, m := range c.Models {
		if price, ok := prices[m.Provider+"/"+m.Model]; ok && provider.Payable(m.Provider) {
			c.Models[i].Price = &price
		}
	}
	return c, nil
}

// sortVersions marks the models that have a later version in their company, and turns on the latest ones that the person
// did not turn off.
func (c *usedCatalog) sortVersions() {
	known, usable, lines := map[string]map[string]codex.Model{}, map[string]map[string]bool{}, map[string]map[string]provider.Line{}
	for _, m := range c.Models {
		if known[m.Group] == nil {
			known[m.Group], usable[m.Group] = map[string]codex.Model{}, map[string]bool{}
		}
		known[m.Group][m.Model] = provider.Merged(known[m.Group][m.Model], m.info)
		usable[m.Group][m.Model] = usable[m.Group][m.Model] || m.usable
	}
	for group := range known {
		lines[group] = provider.Lines(known[group], usable[group])
	}
	for i := range c.Models {
		m := &c.Models[i]
		line := lines[m.Group][m.Model]
		m.Family, m.Older = line.Family, line.Older
		m.Used = len(m.Roles) > 0 || slices.Contains(c.older, m.ModelName) || !m.Older && !slices.Contains(c.unused, m.ModelName)
	}
}

// serve fills each model's Via by the rule the account order follows: a provider of the model's
// company answers it when it lists the model or takes any model ID of its company.
func (c *usedCatalog) serve() {
	anyModel := map[string][]connection{}
	for _, m := range c.Models {
		if p, _ := codex.ProviderByID(m.Provider); p.CompanyModels && !slices.Contains(anyModel[m.Group], m.connection) {
			anyModel[m.Group] = append(anyModel[m.Group], m.connection)
		}
	}
	for i := range c.Models {
		m := &c.Models[i]
		m.Via = slices.Clone(anyModel[m.Group])
		for _, o := range c.Models {
			if o.Group == m.Group && o.Model == m.Model && !slices.Contains(m.Via, o.connection) {
				m.Via = append(m.Via, o.connection)
			}
		}
	}
}

func rolesUsing(roles config.Roles) map[config.ModelName][]string {
	usedBy := map[config.ModelName][]string{}
	for role, targets := range roles.All() {
		for _, t := range targets {
			name := config.ModelName{Provider: t.Provider, Model: t.Model}
			if !slices.Contains(usedBy[name], role) {
				usedBy[name] = append(usedBy[name], role)
			}
		}
	}
	return usedBy
}

// All new selections, including defaults, must be offered by the conversation picker.
// Reading the catalog here must not start a network request or replace a working conversation's model.
func (a *consoleAPI) checkChatModel(ctx context.Context, t *config.ChatTarget) error {
	if t.Provider == "" || t.Model == "" {
		return &apiError{400, lang.Errorf("대화 모델을 고르세요")}
	}
	catalog, err := a.readUsedModels(ctx, noLookup)
	if err != nil {
		return err
	}
	return catalog.checkChat(t)
}

func (c *usedCatalog) checkChat(t *config.ChatTarget) error {
	for _, m := range c.Models {
		if m.Provider != t.Provider || m.Model != t.Model || m.JudgeOnly {
			continue
		}
		if t.Endpoint != "" && t.Endpoint != m.Endpoint {
			return &apiError{400, lang.Errorf("주소 또는 규격이 바뀌었습니다. 대화 모델을 다시 고르세요")}
		}
		t.Endpoint = m.Endpoint
		// An earlier version leaves the lists by itself, and what has it goes on with it. One that the person turned off does not.
		if !m.Used && slices.Contains(c.unused, m.ModelName) {
			return &apiError{400, lang.Errorf("사용 모델에서 뺀 모델은 대화에 쓸 수 없습니다. 설정에서 다시 선택하세요")}
		}
		if err := m.checkTier(t.ServiceTier); err != nil || m.Transport == "cli" {
			return err
		}
		if m.ContextWindow <= 0 {
			return &apiError{400, lang.Errorf("컨텍스트 크기를 모르는 모델은 대화에 쓸 수 없습니다")}
		}
		return m.checkEffort(t.Effort)
	}
	return &apiError{400, lang.Errorf("사용 모델 목록에 없어 대화에 쓸 수 없습니다. 제공자 로그인과 모델 목록을 확인하세요")}
}

// row is a model of the lists, and nil for one that no list has.
func (c *usedCatalog) row(t config.Target) *usedModel {
	if at := slices.IndexFunc(c.Models, func(m usedModel) bool { return m.Provider == t.Provider && m.Model == t.Model }); at >= 0 {
		return &c.Models[at]
	}
	return nil
}

// at is the model as a conversation has it, with the level that it takes nearest to effort.
func (m usedModel) at(effort string) config.ChatTarget {
	return config.ChatTarget{Target: config.Target{Provider: m.Provider, Model: m.Model, Effort: provider.EffortNear(m.Efforts, effort, m.Transport == "cli" || m.Endpoint != "")}, Endpoint: m.Endpoint}
}

func (m usedModel) checkTier(tier string) error {
	if tier == "" {
		return nil
	}
	p, _ := codex.ProviderByID(m.Provider)
	if !p.SupportsServiceTier() || tier != "default" && m.Tiers != nil && !slices.Contains(m.Tiers, tier) {
		return &apiError{400, lang.Errorf("선택한 모델이 지원하지 않는 서비스 등급입니다")}
	}
	return nil
}

func (m usedModel) checkEffort(effort string) error {
	if m.Efforts != nil && len(m.Efforts) == 0 {
		if effort != "" {
			return &apiError{400, lang.Errorf("선택한 모델은 추론 수준을 받지 않습니다")}
		}
		return nil
	}
	optional := m.Efforts == nil && strings.HasPrefix(m.Provider, "custom:") || slices.Contains(m.Efforts, "")
	if effort == "" && !optional {
		return &apiError{400, lang.Errorf("대화 모델의 추론 수준을 고르세요")}
	}
	return nil
}
func (c *usedCatalog) listed(name config.ModelName) bool {
	return slices.ContainsFunc(c.Models, func(m usedModel) bool { return m.ModelName == name })
}

// usedProviders reads each provider once unless a full refresh will read it after the jobs finish.
// staleLookup starts a lookup for a provider not looked up in this run, past six hours,
// or whose accounts changed since; fullLookup starts one for every provider.
func (a *consoleAPI) usedProviders(ctx context.Context, c *usedCatalog, mode lookup) (map[string]*catalogJob, error) {
	dir, err := config.SecretsDir(a.profile)
	if err != nil {
		return nil, err
	}
	a.catalogMu.Lock()
	defer a.catalogMu.Unlock()
	registry, err := provider.Providers(a.home)
	if err != nil {
		return nil, err
	}
	accounts, _, err := registry.Accounts(dir)
	if err != nil {
		return nil, err
	}
	byProvider := make(map[string][]provider.AccountInfo)
	for _, account := range accounts {
		byProvider[account.Provider] = append(byProvider[account.Provider], account)
	}
	jobs := map[string]*catalogJob{}
	for _, id := range slices.Sorted(maps.Keys(byProvider)) {
		group := byProvider[id]
		if !slices.ContainsFunc(group, func(account provider.AccountInfo) bool { return account.AuthError == nil }) {
			continue
		}
		p, ok := registry.Find(id)
		if !ok {
			continue
		}
		if mode == fullLookup {
			jobs[id] = a.startCatalog(dir, p, true)
			continue
		}
		snapshot, err := provider.ReadCatalog(ctx, a.db, p, group)
		if err != nil {
			return nil, err
		}
		c.note(p, snapshot)
		if mode == staleLookup && snapshot.Stale {
			jobs[id] = a.startCatalog(dir, p, false)
		}
	}
	return jobs, nil
}

func (c *usedCatalog) note(p codex.Provider, snapshot provider.CatalogSnapshot) {
	id, endpoint := p.ID, p.EndpointKey()
	var host string
	if p.BaseURL != "" {
		if u, err := url.Parse(p.BaseURL); err == nil {
			host = u.Host
		}
	}
	if snapshot.Problem != nil {
		c.Problems[id] = errorText(snapshot.Problem)
	}
	for _, model := range slices.Sorted(maps.Keys(snapshot.Models)) {
		info := snapshot.Models[model]
		if info.ManualOnly {
			continue
		}
		name := config.ModelName{Provider: id, Model: model}
		roles := c.usedBy[name]
		if !p.SupportsServiceTier() {
			info.ServiceTiers = nil
		}
		c.Models = append(c.Models, usedModel{ModelName: name, connection: connectionOf(p), Isolation: p.Isolation(), ContextWindow: info.Window, Endpoint: endpoint, Host: host,
			Efforts: info.Efforts, Tiers: info.ServiceTiers, Roles: roles, JudgeOnly: p.JudgeOnly, Group: p.Group(), GroupName: cmp.Or(codex.Companies[p.Company], p.Name), info: info, usable: provider.Usable(p, info)})
	}
}

func (a *consoleAPI) saveUsedModels(r *http.Request) (any, error) {
	var body struct {
		Models []config.ModelName `json:"models"`
		Used   *bool              `json:"used"`
	}
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	if len(body.Models) == 0 || body.Used == nil {
		return nil, &apiError{400, lang.Errorf("모델 목록과 사용 여부가 필요합니다")}
	}
	a.rolesMu.Lock()
	defer a.rolesMu.Unlock()
	c, err := a.readUsedModels(r.Context(), noLookup)
	if err != nil {
		return nil, err
	}
	changed, err := c.chosen(body.Models, *body.Used)
	if err != nil {
		return nil, err
	}
	// A latest version is on and an earlier one off, so only what is otherwise is written down.
	unused, earlier := c.kept(c.unused, changed), c.kept(c.older, changed)
	for _, name := range changed {
		at := slices.IndexFunc(c.Models, func(m usedModel) bool { return m.ModelName == name })
		if *body.Used && c.Models[at].Older {
			earlier = append(earlier, name)
		} else if !*body.Used { // Also of an earlier one, which a conversation may have used last.
			unused = append(unused, name)
		}
	}
	if err := config.SaveUnusedModels(a.home, unused); err != nil {
		return nil, err
	}
	if err := config.SaveOlderModels(a.home, earlier); err != nil {
		return nil, err
	}
	return okResult(a.accountsChanged())
}

// chosen are the models that a person turns on or off, each once. Those that a role uses stay on.
func (c *usedCatalog) chosen(models []config.ModelName, on bool) ([]config.ModelName, error) {
	changed := []config.ModelName{}
	for _, name := range models {
		if !c.listed(name) {
			return nil, &apiError{400, lang.Errorf("사용 모델 후보가 아닙니다")}
		}
		if !on && len(c.usedBy[name]) > 0 {
			return nil, &apiError{400, lang.Errorf("역할이 쓰는 모델이라 끌 수 없습니다. 역할에서 빼야 끌 수 있습니다")}
		}
		if !slices.Contains(changed, name) {
			changed = append(changed, name)
		}
	}
	return changed, nil
}

// kept is a list of models without changed. An entry goes only when its provider
// lists models without it; a provider signed out, unreadable or not yet listed keeps its entries.
func (c *usedCatalog) kept(list, changed []config.ModelName) []config.ModelName {
	kept := []config.ModelName{}
	for _, name := range list {
		listing := slices.ContainsFunc(c.Models, func(m usedModel) bool { return m.Provider == name.Provider })
		if !slices.Contains(changed, name) && (c.listed(name) || !listing) {
			kept = append(kept, name)
		}
	}
	return kept
}
