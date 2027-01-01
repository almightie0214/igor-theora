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

// Lines sorts the models of one company, by ID, into families. The version in the name tells the later one, then the name
// without a day, and then the day that it came out. One that cannot be used yet puts none behind it that can.
func Lines(models map[string]codex.Model, usable map[string]bool) map[string]Line {
	later := func(a, b string) bool {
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
	lines, latest := map[string]Line{}, map[string]string{}
	names := slices.Sorted(maps.Keys(models))
	for _, model := range names {
		family, _, _ := named(model)
		family = cmp.Or(models[model].Line, family)
		lines[model] = Line{Family: family}
		if models[model].Hidden {
			continue
		}
		if best, ok := latest[family]; !ok || usable[model] && !usable[best] || usable[model] == usable[best] && later(model, best) {
			latest[family] = model
		}
	}
	for _, model := range names {
		family := lines[model].Family
		lines[model] = Line{family, models[model].Hidden || later(latest[family], model)}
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

// Company is what Theora picks by itself of a company that has an account.
type Company struct {
	ID string
	// Main does the work, and Quick reads and judges. Both are empty while the company lists no model that can be used.
	Main, Quick config.Target
	// Talk is the effort that a conversation begins with on the main model, and Endpoint binds it to the address of a custom one.
	Talk, Endpoint string
	// Models are those that the main one can be chosen from, the one that is now first, with the family of each.
	Models   []config.Target
	Families []string
}

// Auto has the companies with an account, in the order they are tried.
type Auto struct {
	Companies []Company
	Pass      bool // the next company takes over a conversation once the limits of the first are used up
}

// Auto works out what the companies offer. Nothing of it is kept, so a new account and a new version are in it at once.
func (registry Registry) Auto(ctx context.Context, home, dir string, states StateStore) (Auto, error) {
	settings, err1 := config.ReadAuto(home)
	off, err2 := config.ReadUnusedModels(home)
	on, err3 := config.ReadOlderModels(home)
	accounts, _, err4 := registry.Accounts(dir)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		return Auto{}, err
	}
	signedIn := map[string][]codex.Provider{}
	var order []string
	for _, a := range accounts {
		p, ok := registry.Find(a.Provider)
		if !ok || a.AuthError != nil || p.JudgeOnly {
			continue
		}
		if signedIn[p.Group()] == nil {
			order = append(order, p.Group())
		}
		if !slices.ContainsFunc(signedIn[p.Group()], func(o codex.Provider) bool { return o.ID == p.ID }) {
			signedIn[p.Group()] = append(signedIn[p.Group()], p)
		}
	}
	rank := func(group string) int {
		if at := slices.Index(settings.Order, group); at >= 0 {
			return at
		}
		return len(settings.Order)
	}
	slices.SortStableFunc(order, func(a, b string) int { return cmp.Compare(rank(a), rank(b)) })
	auto := Auto{Companies: []Company{}, Pass: settings.Pass}
	pick := picking{states, settings.Main, off, on}
	for _, group := range order {
		c, err := pick.company(ctx, group, signedIn[group])
		if err != nil {
			return Auto{}, err
		}
		auto.Companies = append(auto.Companies, c)
	}
	return auto, nil
}

// Join registers an account, and puts its company behind those that came before. A person who had no account lets the next
// company take over from the start, for they see it on the screen; for one who had some nothing changes by itself.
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
		err = config.ChangeAuto(home, func(auto *config.Auto) error {
			for _, a := range slices.Concat(before, after) {
				if p, ok := registry.Find(a.Provider); ok && !p.JudgeOnly && !slices.Contains(auto.Order, p.Group()) {
					auto.Order = append(auto.Order, p.Group())
				}
			}
			auto.Pass = auto.Pass || len(before) == 0
			return nil
		})
	}
	if err != nil {
		return lang.Errorf("계정은 등록했지만 쓰는 순서를 저장하지 못했습니다: %w", err)
	}
	return nil
}

// quick is the quick model of a company, empty where it has none.
func (a Auto) quick(group string) config.Target {
	if at := slices.IndexFunc(a.Companies, func(c Company) bool { return c.ID == group }); at >= 0 {
		return a.Companies[at].Quick
	}
	return config.Target{}
}

// picking is what the person settled of the models that Theora picks from.
type picking struct {
	states  StateStore
	main    map[string]string // the family of the main model, by company
	off, on []config.ModelName
}

// offer is what the signed-in providers of a company list, as far as the list of used models has it on.
type offer struct {
	models map[string]codex.Model
	from   map[string]codex.Provider // the first account of the company that can answer with it
	lines  map[string]Line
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
	lines, o := Lines(known, usable), offer{models: map[string]codex.Model{}, from: map[string]codex.Provider{}}
	for i, p := range providers {
		for name, info := range lists[i] {
			entry := config.ModelName{Provider: p.ID, Model: name}
			on := slices.Contains(s.on, entry) || !lines[name].Older && !slices.Contains(s.off, entry)
			if _, taken := o.from[name]; on && !taken && !info.ManualOnly && Usable(p, info) {
				info = known[name]
				info.Hidden = false
				o.from[name], o.models[name] = p, info
			}
		}
	}
	// Where an earlier version is on and not the latest one, it is the latest of these.
	o.lines = Lines(o.models, usable)
	return o, nil
}

// company chooses the main and the quick model of a company among the latest ones that it offers.
func (s picking) company(ctx context.Context, group string, providers []codex.Provider) (Company, error) {
	o, err := s.offer(ctx, providers)
	if err != nil {
		return Company{}, err
	}
	all, from, lines, best := o.models, o.from, o.lines, families[group]
	names := slices.DeleteFunc(slices.Collect(maps.Keys(all)), func(name string) bool { return lines[name].Older })
	// What the person chose, what the provider puts first, what Theora knows of the company, and then the newest.
	slices.SortFunc(names, func(a, b string) int {
		other := func(family string, name string) int {
			if related(lines[name].Family, family) {
				return 0
			}
			return 1
		}
		ranked := func(name string) int { return cmp.Or(all[name].Rank, 1<<30) }
		return cmp.Or(cmp.Compare(other(s.main[group], a), other(s.main[group], b)), cmp.Compare(ranked(a), ranked(b)), cmp.Compare(other(best.main, a), other(best.main, b)),
			cmp.Compare(all[b].Released, all[a].Released), strings.Compare(a, b))
	})
	c := Company{ID: group}
	target := func(name, effort string) config.Target {
		p := from[name]
		return config.Target{Provider: p.ID, Model: name, Effort: EffortNear(all[name].Efforts, effort, codex.IsCLI(p.ID) || p.Format != "")}
	}
	for _, name := range names {
		c.Models, c.Families = append(c.Models, target(name, "high")), append(c.Families, lines[name].Family)
	}
	if len(names) > 0 {
		c.Main, c.Quick = c.Models[0], c.Models[0]
		c.Talk, c.Endpoint = target(names[0], "medium").Effort, from[names[0]].EndpointKey()
	}
	for i, family := range c.Families {
		if related(family, best.quick) {
			c.Quick = c.Models[i]
		}
	}
	return c, nil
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

// Fill gives the roles that the person left open the models of the companies, in their order. Who judges is settled by the
// model at work instead, and nobody takes a conversation over unless the person lets the next company.
func (a Auto) Fill(roles config.Roles) config.Roles {
	var mains, quicks []config.Target
	for _, c := range a.Companies {
		if c.Main.Model != "" {
			mains, quicks = append(mains, c.Main), append(quicks, c.Quick)
		}
	}
	open := func(role *[]config.Target, models []config.Target) {
		if len(*role) == 0 {
			*role = slices.Clone(models)
		}
	}
	open(&roles.Orchestrator, mains)
	open(&roles.Implementer, mains)
	open(&roles.Reviewer, mains)
	open(&roles.Reader, quicks)
	if a.Pass {
		open(&roles.Assistant, mains)
	}
	return roles
}
