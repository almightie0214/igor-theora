package provider

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Line is the family of a model, and whether the company has a later one of it or keeps the model out of its own lists.
type Line struct {
	Family string
	Older  bool
}

var versionWord = regexp.MustCompile(`^v?[0-9]+(\.[0-9]+)*$`)

// named reads what the name of a model tells: claude-opus-5-6 is of claude-opus at 5.6, and gpt-6-astra-2026-09-01 of
// gpt-astra at 6 as it was on that day.
func named(model string) (family string, version, day []int) {
	at := strings.LastIndexByte(model, '/') + 1
	var words []string
	open := true // The first numbers are the version, until one that is too long for it.
	for word := range strings.SplitSeq(strings.ToLower(model[at:]), "-") {
		if !versionWord.MatchString(word) {
			if word != "latest" { // another name for the same model
				words = append(words, word)
			}
			open = open && version == nil
			continue
		}
		open = open && (len(word) < 4 || strings.Contains(word, "."))
		for part := range strings.SplitSeq(strings.TrimPrefix(word, "v"), ".") {
			if n, _ := strconv.Atoi(part); open {
				version = append(version, n)
			} else {
				day = append(day, n)
			}
		}
	}
	return model[:at] + strings.Join(words, "-"), version, day
}

// later tells whether a comes after b in one family. The version in the name tells it, then the name without a day, and then the
// day that it came out.
func later(models map[string]codex.Model, a, b string) bool {
	_, va, da := named(a)
	_, vb, db := named(b)
	if order := slices.Compare(va, vb); order != 0 {
		return order > 0
	}
	if (da == nil) != (db == nil) {
		return da == nil
	}
	return cmp.Or(slices.Compare(da, db), cmp.Compare(models[a].Released, models[b].Released), cmp.Compare(len(b), len(a)), strings.Compare(b, a)) > 0
}

// Lines sorts the models of one company, by ID, into families. One that cannot be used yet puts none behind it that can.
func Lines(models map[string]codex.Model, usable map[string]bool) map[string]Line {
	lines, latest := map[string]Line{}, map[string]string{}
	names := slices.Sorted(maps.Keys(models))
	for _, model := range names {
		family, _, _ := named(model)
		family = cmp.Or(models[model].Line, family)
		lines[model] = Line{Family: family}
		if models[model].Hidden {
			continue
		}
		if best, ok := latest[family]; !ok || usable[model] && !usable[best] || usable[model] == usable[best] && later(models, model, best) {
			latest[family] = model
		}
	}
	for _, model := range names {
		family := lines[model].Family
		lines[model] = Line{family, models[model].Hidden || later(models, latest[family], model)}
	}
	return lines
}

// sized gives each model whose list tells no context size the one that is known of its family, or that the person wrote down
// for the address.
func sized(p codex.Provider, listed map[string]codex.Model) map[string]codex.Model {
	for name, info := range listed {
		if info.ProviderWindow == 0 {
			family, _, _ := named(name)
			info.ProviderWindow = cmp.Or(p.Windows[family], p.Windows[""])
			listed[name] = info
		}
	}
	return listed
}

// related tells whether two names mean one family: a list may say opus where the name of the model has claude-opus.
func related(a, b string) bool {
	return a != "" && b != "" && (a == b || strings.HasSuffix(a, "-"+b) || strings.HasSuffix(b, "-"+a))
}

// families are those that the best model of a company and its quick one are in. No list tells this but that of Codex, which
// ranks its models. Versions come and go under them.
var families = map[string]struct{ main, quick string }{
	"anthropic": {"opus", "haiku"},
	"openai":    {"astra", "luna"},
	"google":    {"carbon", "helium"},
	"xai":       {"grok", "grok-fast"},
	"meta":      {"muse-spark", "muse-ember"},
}

// Company is what Theora picks of a company that has an account.
type Company struct {
	ID string
	// Main does the work, Quick reads, and Judge, the quick one over a direct API, judges. They are empty while the company lists
	// no model that can.
	Main, Quick, Judge config.Target
}

// Auto has the companies with an account, in the order they are tried.
type Auto []Company

// Auto works out what the companies offer now. Of it only what Settle writes into the lists of the roles is used.
func (registry Registry) Auto(ctx context.Context, home, dir string, states StateStore) (Auto, error) {
	pick, companies, err := registry.companies(home, dir, states)
	if err != nil {
		return nil, err
	}
	var auto Auto
	for _, of := range companies {
		c, err := pick.company(ctx, of)
		if err != nil {
			return nil, err
		}
		auto = append(auto, c)
	}
	return auto, nil
}

// signedIn is a company with those of its providers that have an account, in the order they are tried.
type signedIn struct {
	group     string
	providers []codex.Provider
}

func (registry Registry) companies(home, dir string, states StateStore) (picking, []signedIn, error) {
	settings, err1 := config.ReadAuto(home)
	off, err2 := config.ReadUnusedModels(home)
	on, err3 := config.ReadOlderModels(home)
	accounts, _, err4 := registry.Accounts(dir)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		return picking{}, nil, err
	}
	var companies []signedIn
	for _, a := range accounts {
		p, ok := registry.Find(a.Provider)
		if !ok || a.AuthError != nil || p.JudgeOnly {
			continue
		}
		at := slices.IndexFunc(companies, func(c signedIn) bool { return c.group == p.Group() })
		if at < 0 {
			at, companies = len(companies), append(companies, signedIn{group: p.Group()})
		}
		if own := &companies[at]; !slices.ContainsFunc(own.providers, func(o codex.Provider) bool { return o.ID == p.ID }) {
			own.providers = append(own.providers, p)
		}
	}
	rank := func(group string) int {
		if at := slices.Index(settings.Order, group); at >= 0 {
			return at
		}
		return len(settings.Order)
	}
	slices.SortStableFunc(companies, func(a, b signedIn) int { return cmp.Compare(rank(a.group), rank(b.group)) })
	return picking{states, settings.Main, off, on}, companies, nil
}

// Join registers an account, and puts its company behind those that came before.
func Join(home, dir string, register func() error) error {
	registry, err := Providers(home)
	if err != nil {
		registry = codex.Providers // Keeping the order tells what is wrong with the settings.
	}
	before, _, err := registry.Accounts(dir)
	if err != nil {
		return err
	}
	if err := register(); err != nil {
		return err
	}
	after, _, err := registry.Accounts(dir)
	if err == nil {
		err = config.ChangeModels(home, func(_ *config.Roles, auto *config.Auto) error {
			for _, a := range slices.Concat(before, after) {
				if p, ok := registry.Find(a.Provider); ok && !p.JudgeOnly && !slices.Contains(auto.Order, p.Group()) {
					auto.Order = append(auto.Order, p.Group())
				}
			}
			return nil
		})
	}
	if err != nil {
		return lang.Errorf("계정은 등록했지만 쓰는 순서를 저장하지 못했습니다: %w", err)
	}
	return nil
}

// Settle writes the models that Theora picks into the lists of the roles: into one that was never settled, and into one that is
// still as Theora wrote it. Each company with an account has one model there, in the order that the companies are tried. What is
// written stays until the person changes it, whatever version comes later.
func (registry Registry) Settle(ctx context.Context, home, dir string, states StateStore) error {
	auto, err := registry.Auto(ctx, home, dir, states)
	if err != nil {
		return err
	}
	accounts, _, err := registry.Accounts(dir)
	if err != nil {
		return err
	}
	picks, signed := map[string][]config.Target{}, map[string]bool{}
	for _, a := range accounts {
		p, ok := registry.Find(a.Provider)
		if !ok {
			continue
		}
		signed[registry.seat(p.ID)] = true
		if p.JudgeOnly && a.AuthError == nil && !slices.ContainsFunc(picks["judge"], func(t config.Target) bool { return t.Provider == p.ID }) {
			picks["judge"] = append(picks["judge"], config.Target{Provider: p.ID, Model: p.Models[0]})
		}
	}
	for _, c := range auto {
		for role, pick := range map[string]config.Target{"orchestrator": c.Main, "implementer": c.Main, "reviewer": c.Main, "reader": c.Quick, "judge": c.Judge} {
			if pick.Model != "" {
				picks[role] = append(picks[role], pick)
			}
		}
	}
	return config.ChangeModels(home, func(roles *config.Roles, saved *config.Auto) error {
		for role, list := range roles.All() {
			was := saved.Filled[role]
			if list == nil {
				was = nil // What is left to Theora anew has the versions of now.
			} else if !saved.Wrote(role, list) {
				continue
			}
			next := registry.seated(picks[role], was, signed)
			if list == nil && len(next) == 0 {
				continue
			}
			if saved.Filled == nil {
				saved.Filled = map[string][]config.Target{}
			}
			*roles.List(role), saved.Filled[role] = next, next
		}
		return nil
	})
}

// seat is what has one model in a list that Theora writes: a company, or a provider that only judges.
func (registry Registry) seat(provider string) string {
	p, _ := registry.Find(provider)
	if p.JudgeOnly {
		return "judge " + p.ID
	}
	return p.Group()
}

// seated gives each seat that has a pick the model that was written for it already or, without one, the pick. A seat whose
// account cannot be read now, or that lists no model, keeps its own behind them.
func (registry Registry) seated(picks, was []config.Target, signed map[string]bool) []config.Target {
	of := func(list []config.Target, seat string) int {
		return slices.IndexFunc(list, func(t config.Target) bool { return registry.seat(t.Provider) == seat })
	}
	next := []config.Target{}
	for _, pick := range picks {
		if at := of(was, registry.seat(pick.Provider)); at >= 0 {
			pick = was[at]
		}
		next = append(next, pick)
	}
	for _, t := range was {
		if seat := registry.seat(t.Provider); signed[seat] && of(next, seat) < 0 {
			next = append(next, t)
		}
	}
	return next
}

// picking is what the person settled of the models that Theora picks from.
type picking struct {
	states  StateStore
	main    map[string]string // the family of the main model, by company, of a person who chose it in v0.7.0
	off, on []config.ModelName
}

// offer is what the signed-in providers of a company list, as far as the list of used models has it on.
type offer struct {
	models map[string]codex.Model
	from   map[string][]codex.Provider // those that can answer with it, in the order they are tried
	lines  map[string]Line
	// known and all are of every model of the lists, also of one that is not on.
	known map[string]codex.Model
	all   map[string]Line
}

func (s picking) offer(ctx context.Context, providers []codex.Provider) (offer, error) {
	lists, known, usable := make([]map[string]codex.Model, len(providers)), map[string]codex.Model{}, map[string]bool{}
	for i, p := range providers {
		models, err := s.states.LoadModels(ctx, p)
		if err != nil {
			return offer{}, err
		}
		lists[i] = models
		for name, info := range models {
			if !info.ManualOnly {
				known[name] = Merged(known[name], info)
				usable[name] = usable[name] || Usable(p, info)
			}
		}
	}
	o := offer{models: map[string]codex.Model{}, from: map[string][]codex.Provider{}, known: known, all: Lines(known, usable)}
	for i, p := range providers {
		for name, info := range lists[i] {
			entry := config.ModelName{Provider: p.ID, Model: name}
			on := slices.Contains(s.on, entry) || !o.all[name].Older && !slices.Contains(s.off, entry)
			if !on || info.ManualOnly || !Usable(p, info) {
				continue
			}
			info = known[name]
			info.Hidden = false
			o.models[name], o.from[name] = info, append(o.from[name], p)
		}
	}
	// Where an earlier version is on and not the latest one, it is the latest of these.
	o.lines = Lines(o.models, usable)
	return o, nil
}

// target is an offered model as the list of a role has it, with the level that it takes nearest to effort, by way of a provider
// if that one lists it too.
func (o offer) target(name, effort, by string) config.Target {
	from := o.from[name]
	p := from[max(0, slices.IndexFunc(from, func(p codex.Provider) bool { return p.ID == by }))]
	return config.Target{Provider: p.ID, Model: name, Effort: EffortNear(o.models[name].Efforts, effort, codex.IsCLI(p.ID) || p.Format != "")}
}

// after is the later version of a model that is offered, and empty where there is none.
func (o offer) after(model string) string {
	family, _, _ := named(model)
	if line, listed := o.all[model]; listed {
		family = line.Family
	}
	for name, line := range o.lines {
		if !line.Older && related(line.Family, family) && later(o.known, name, model) {
			return name
		}
	}
	return ""
}

// company picks the models of a company among the latest ones that it offers.
func (s picking) company(ctx context.Context, of signedIn) (Company, error) {
	c := Company{ID: of.group}
	o, err := s.offer(ctx, of.providers)
	if err != nil {
		return c, err
	}
	if main, quick := s.best(of.group, o); main != "" {
		c.Main, c.Quick = o.target(main, "high", ""), o.target(quick, "high", "")
	}
	if o, err = s.offer(ctx, direct(of.providers)); err != nil {
		return c, err
	}
	if _, quick := s.best(of.group, o); quick != "" {
		c.Judge = o.target(quick, "low", "") // The work stands still until it has answered.
	}
	return c, nil
}

// direct leaves out the command-line agents, which answer with a whole turn and cannot judge.
func direct(providers []codex.Provider) []codex.Provider {
	return slices.DeleteFunc(slices.Clone(providers), func(p codex.Provider) bool { return p.Transport() == "cli" })
}

// best names the model that does the work of a company, and its quick one.
func (s picking) best(group string, o offer) (main, quick string) {
	known := families[group]
	names := slices.DeleteFunc(slices.Collect(maps.Keys(o.models)), func(name string) bool { return o.lines[name].Older })
	if len(names) == 0 {
		return "", ""
	}
	// What the person chose, what the provider puts first, what Theora knows of the company, and then the newest.
	slices.SortFunc(names, func(a, b string) int {
		other := func(family string, name string) int {
			if related(o.lines[name].Family, family) {
				return 0
			}
			return 1
		}
		ranked := func(name string) int { return cmp.Or(o.models[name].Rank, 1<<30) }
		return cmp.Or(cmp.Compare(other(s.main[group], a), other(s.main[group], b)), cmp.Compare(ranked(a), ranked(b)), cmp.Compare(other(known.main, a), other(known.main, b)),
			cmp.Compare(o.models[b].Released, o.models[a].Released), strings.Compare(a, b))
	})
	main, quick = names[0], names[0]
	for _, name := range names {
		if related(o.lines[name].Family, known.quick) {
			quick = name
		}
	}
	return main, quick
}

// versions has what each company offers now, to tell which models of the lists have a later version.
type versions struct {
	registry      Registry
	whole, direct map[string]offer
}

func (registry Registry) versions(ctx context.Context, home, dir string, states StateStore) (versions, error) {
	v := versions{registry, map[string]offer{}, map[string]offer{}}
	pick, companies, err := registry.companies(home, dir, states)
	if err != nil {
		return v, err
	}
	for _, of := range companies {
		if v.whole[of.group], err = pick.offer(ctx, of.providers); err != nil {
			return v, err
		}
		if v.direct[of.group], err = pick.offer(ctx, direct(of.providers)); err != nil {
			return v, err
		}
	}
	return v, nil
}

// after is the later version of a model in the list of a role, as that list would have it.
func (v versions) after(role string, t config.Target) (config.Target, bool) {
	p, ok := v.registry.Find(t.Provider)
	o := v.whole[p.Group()]
	if role == "judge" {
		o = v.direct[p.Group()]
	}
	if !ok || p.JudgeOnly {
		return t, false
	}
	name := o.after(t.Model)
	if name == "" {
		return t, false
	}
	next := o.target(name, t.Effort, t.Provider)
	tiers := o.models[name].ServiceTiers
	if by, _ := v.registry.Find(next.Provider); by.SupportsServiceTier() && (tiers == nil || slices.Contains(tiers, t.ServiceTier)) {
		next.ServiceTier = t.ServiceTier
	}
	next.Thresholds = t.Thresholds
	return next, true
}

// Newer is a model in the lists of the roles that its company has a later version of.
type Newer struct {
	config.ModelName
	To    string   `json:"to"`
	Roles []string `json:"roles"`
}

func (registry Registry) Newer(ctx context.Context, home, dir string, states StateStore, roles config.Roles) ([]Newer, error) {
	v, err := registry.versions(ctx, home, dir, states)
	if err != nil {
		return nil, err
	}
	newer := []Newer{}
	for role, list := range roles.All() {
		for _, t := range list {
			next, ok := v.after(role, t)
			if !ok {
				continue
			}
			name := config.ModelName{Provider: t.Provider, Model: t.Model}
			at := slices.IndexFunc(newer, func(n Newer) bool { return n.ModelName == name })
			if at < 0 {
				at, newer = len(newer), append(newer, Newer{ModelName: name, To: next.Model})
			}
			newer[at].Roles = append(newer[at].Roles, role)
		}
	}
	return newer, nil
}

// Renew puts the later version of a model in its place, in every list of the roles that has it.
func (registry Registry) Renew(ctx context.Context, home, dir string, states StateStore, model config.ModelName) error {
	v, err := registry.versions(ctx, home, dir, states)
	if err != nil {
		return err
	}
	return config.ChangeModels(home, func(roles *config.Roles, saved *config.Auto) error {
		for role, list := range roles.All() {
			next := v.renewed(role, list, model)
			if saved.Wrote(role, list) { // A list that Theora wrote stays one.
				saved.Filled[role] = next
			}
			*roles.List(role) = next
		}
		return nil
	})
}

func (v versions) renewed(role string, list []config.Target, model config.ModelName) []config.Target {
	if list == nil {
		return nil
	}
	next := make([]config.Target, 0, len(list))
	for _, t := range list {
		if t.Provider == model.Provider && t.Model == model.Model {
			t, _ = v.after(role, t)
		}
		if !slices.ContainsFunc(next, func(o config.Target) bool { return o.Provider == t.Provider && o.Model == t.Model }) {
			next = append(next, t)
		}
	}
	return next
}

// Usable tells whether a conversation can have a model that a list gives. Of a direct API it needs the context size.
func Usable(p codex.Provider, info codex.Model) bool {
	return info.Window > 0 || p.Transport() == "cli"
}

// Merged has all that two lists of a company tell of one model.
func Merged(a, b codex.Model) codex.Model {
	if a.Efforts == nil {
		a.Efforts = b.Efforts
	}
	a.Line, a.Released, a.Rank, a.Hidden = cmp.Or(a.Line, b.Line), cmp.Or(a.Released, b.Released), cmp.Or(a.Rank, b.Rank), a.Hidden || b.Hidden
	return a
}

// EffortNear is the level that a model takes in the place of the wanted one. silent: one that does not tell its levels
// may be asked without any.
func EffortNear(efforts []string, want string, silent bool) string {
	switch {
	case efforts == nil && silent, efforts != nil && len(efforts) == 0:
		return ""
	case efforts == nil || slices.Contains(efforts, want):
		return want
	case slices.Contains(efforts, "medium"):
		return "medium"
	}
	return efforts[0]
}
