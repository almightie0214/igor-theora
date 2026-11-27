package engine

import (
	"cmp"
	"context"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codegraph"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

const (
	noAffectedTests = "no affected tests"
	maxPriorGates   = 32
	maxBaseGraphs   = 4
)

// TestSelection is one comparison range for choosing the cases of every gate test entry.
type TestSelection struct {
	Root, CacheDir string
	Definition     config.Gate
	Changes        []string
	All            bool
	BaseGraph      func(context.Context) (*codegraph.Graph, error) // Graph of the range start, read only when needed.
}

// SelectTests runs every case on All or a changed definition or runner config, skips without building a
// graph when nothing changed, and otherwise keeps the cases the changed declarations reach in reverse.
func SelectTests(ctx context.Context, s TestSelection) ([]gate.TestOption, error) {
	sel := &caseSelector{root: s.Root, cacheDir: s.CacheDir, definition: s.Definition, all: s.All}
	r := &selectRange{changes: s.Changes, from: s.BaseGraph}
	tests := GateOptions(s.Definition).Tests
	for i, t := range s.Definition.Tests {
		var err error
		if tests[i], err = sel.pick(ctx, tests[i], t, r, nil); err != nil {
			return nil, err
		}
	}
	return tests, nil
}

// BuildGraph builds the declaration graph of root within the definition's source scope.
func BuildGraph(ctx context.Context, root, cacheDir string, definition config.Gate, opts codegraph.BuildOptions) (*codegraph.Graph, error) {
	var spec codegraph.SourceSpec
	if definition.Sources != nil {
		spec = codegraph.SourceSpec{Roots: definition.Sources.Roots, Exclude: definition.Sources.Exclude}
	}
	return codegraph.Build(ctx, root, cacheDir, spec, opts)
}

type caseSelector struct {
	root, cacheDir string
	definition     config.Gate
	build          codegraph.BuildOptions
	all            bool
	cand           *codegraph.Graph
}

type selectRange struct {
	changes []string
	from    func(context.Context) (*codegraph.Graph, error)
	reached map[codegraph.DeclID]bool
}

type testDecl struct {
	gate.TestCase
	decl codegraph.DeclID
}

func (s *caseSelector) candidate(ctx context.Context) (*codegraph.Graph, error) {
	if s.cand == nil {
		g, err := BuildGraph(ctx, s.root, s.cacheDir, s.definition, s.build)
		if err != nil {
			return nil, err
		}
		s.cand = g
	}
	return s.cand, nil
}

func (s *caseSelector) reach(ctx context.Context, r *selectRange) (map[codegraph.DeclID]bool, error) {
	if r.reached != nil {
		return r.reached, nil
	}
	cand, err := s.candidate(ctx)
	if err != nil {
		return nil, err
	}
	from, err := r.from(ctx)
	if err != nil {
		return nil, err
	}
	r.reached = codegraph.Reachable(cand, codegraph.ChangedDecls(from, cand, r.changes))
	return r.reached, nil
}

// pick selects one entry's cases over r, adding the earlier cases that survive in the candidate graph.
func (s *caseSelector) pick(ctx context.Context, opt gate.TestOption, t config.GateTest, r *selectRange, survivors []string) (gate.TestOption, error) {
	if s.all || slices.ContainsFunc(r.changes, func(file string) bool {
		return file == "theora.gate.json" || (len(t.Config) > 0 && gate.MatchPaths(t.Config, file))
	}) {
		opt.All = true
		return opt, nil
	}
	if len(r.changes) == 0 && len(survivors) == 0 {
		opt.Skip = noAffectedTests
		return opt, nil
	}
	cand, err := s.candidate(ctx)
	if err != nil {
		return opt, err
	}
	cases := allCases(cand, t)
	picked := make(map[string]gate.TestCase)
	if len(r.changes) > 0 {
		reached, err := s.reach(ctx, r)
		if err != nil {
			return opt, err
		}
		for _, c := range cases {
			if reached[c.decl] {
				picked[c.ID] = c.TestCase
			}
		}
	}
	for _, c := range survivingCases(survivors, cases) {
		picked[c.ID] = c
	}
	if len(picked) == 0 {
		opt.Skip = noAffectedTests
		return opt, nil
	}
	for _, c := range picked {
		opt.Cases = append(opt.Cases, c)
	}
	slices.SortFunc(opt.Cases, func(a, b gate.TestCase) int { return cmp.Compare(a.ID, b.ID) })
	return opt, nil
}

// pickTests selects every test entry over the range its reuse plan names and records the range per entry.
func (s *caseSelector) pickTests(ctx context.Context, opts *gate.Options, plans []testReuse, baseRange, priorRange *selectRange) ([]gateSkipCommand, error) {
	var skips []gateSkipCommand
	for k, t := range s.definition.Tests {
		r, label := baseRange, "base..candidate"
		if plans[k].prior {
			r, label = priorRange, "prior..candidate"
		}
		var err error
		if opts.Tests[k], err = s.pick(ctx, opts.Tests[k], t, r, plans[k].survivors); err != nil {
			return nil, err
		}
		skips = append(skips, gateSkipCommand{Argv: []string{t.Runner}, Range: label, Units: len(opts.Tests[k].Cases)})
	}
	return skips, nil
}

// allCases lists the entry's test declarations; Include and Exclude are relative to Dir.
func allCases(g *codegraph.Graph, t config.GateTest) []testDecl {
	var out []testDecl
	for id, d := range g.Decls {
		if d.Kind != codegraph.DeclTest || d.Runner != t.Runner || d.TestCase == "" {
			continue
		}
		rel, ok := d.File, true
		if t.Dir != "" && t.Dir != "." {
			rel, ok = strings.CutPrefix(d.File, t.Dir+"/")
		}
		if !ok || (len(t.Include) > 0 && !gate.MatchPaths(t.Include, rel)) || (len(t.Exclude) > 0 && gate.MatchPaths(t.Exclude, rel)) {
			continue
		}
		scope := d.File
		if d.Runner == "go" {
			scope = path.Dir(d.File)
		}
		out = append(out, testDecl{TestCase: gate.TestCase{ID: scope + "::" + d.TestCase, File: d.File, Name: d.TestCase}, decl: id})
	}
	slices.SortFunc(out, func(a, b testDecl) int { return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.decl, b.decl)) })
	return out
}

// survivingCases maps earlier case IDs onto current declarations in the same file or package: the same
// case, a dynamic title pattern, or a parent case such as a Go test owning a subtest.
func survivingCases(ids []string, cases []testDecl) []gate.TestCase {
	var out []gate.TestCase
	for _, id := range ids {
		scope, name, _ := strings.Cut(id, "::")
		for _, c := range cases {
			cscope, cname, _ := strings.Cut(c.ID, "::")
			if cscope == scope && caseCovers(cname, name) {
				out = append(out, c.TestCase)
			}
		}
	}
	return out
}

func caseCovers(pattern, name string) bool {
	if pattern == name || pattern == "*" {
		return true
	}
	if expr, ok := strings.CutPrefix(pattern, "re:"); ok {
		re, err := regexp.Compile(expr)
		return err == nil && re.MatchString(name)
	}
	return strings.HasPrefix(name, pattern+"/") || strings.HasPrefix(name, pattern+" > ") || strings.HasPrefix(name, pattern+"::")
}

type testReuse struct {
	prior     bool // Select over prior..candidate instead of base..candidate.
	survivors []string
}

// planTestReuse follows the previous structured report: a completed entry reuses prior..candidate, failed
// cases rerun with it, a cut run adds every case it never verified, and a failure outside cases, an entry the
// gate never reached or a prior gate without a graph reselects base..candidate.
func planTestReuse(prior *priorGate, k int, t config.GateTest) testReuse {
	if k >= len(prior.tests) || prior.graph == nil {
		return testReuse{}
	}
	record := prior.tests[k]
	report := record.report
	switch {
	case report.PreTestError:
		return testReuse{}
	case report.Completed:
		reuse := testReuse{prior: true}
		for _, failure := range report.Failed {
			reuse.survivors = append(reuse.survivors, failure.ID)
		}
		return reuse
	}
	selected := record.selected
	if record.all {
		selected = nil
		for _, c := range allCases(prior.graph, t) {
			selected = append(selected, c.ID)
		}
	}
	reuse := testReuse{prior: true}
	for _, id := range selected {
		if !slices.Contains(report.Passed, id) {
			reuse.survivors = append(reuse.survivors, id)
		}
	}
	return reuse
}

func (e *Engine) graphBuildOptions() codegraph.BuildOptions {
	return codegraph.BuildOptions{IdleTimeout: e.settings().RunIdleTimeout, Clock: e.deps.Clock}
}

type baseGraphEntry struct {
	key   string
	graph *codegraph.Graph
}

// baseGraph checks the commit out once per process and source scope; the commit's own prepare step links its
// dependencies into the checkout only while the graph is built.
func (e *Engine) baseGraph(ctx context.Context, a *attemptState, commit string, definition config.Gate, run gate.Options) (*codegraph.Graph, error) {
	key := commit
	if s := definition.Sources; s != nil {
		key += "\x00" + strings.Join(s.Roots, "\x01") + "\x00" + strings.Join(s.Exclude, "\x01")
	}
	e.gateMu.Lock()
	for _, entry := range e.baseGraphs {
		if entry.key == key {
			e.gateMu.Unlock()
			return entry.graph, nil
		}
	}
	e.gateMu.Unlock()
	path := e.runTemp(a.runID, "gate-base")
	if path == "" {
		return nil, errors.New("gate base worktree requires a run id")
	}
	if err := e.deps.Git.AddWorktree(ctx, path, "", commit); err != nil {
		return nil, errors.Join(err, e.removeGateBase(ctx, path))
	}
	g, err := e.buildCheckout(ctx, path, commit, definition, run)
	if err = errors.Join(err, e.removeGateBase(ctx, path)); err != nil {
		return nil, err
	}
	e.gateMu.Lock()
	defer e.gateMu.Unlock()
	e.baseGraphs = append(e.baseGraphs, baseGraphEntry{key: key, graph: g})
	if len(e.baseGraphs) > maxBaseGraphs {
		e.baseGraphs = slices.Delete(e.baseGraphs, 0, len(e.baseGraphs)-maxBaseGraphs)
	}
	return g, nil
}

func (e *Engine) buildCheckout(ctx context.Context, path, commit string, definition config.Gate, run gate.Options) (g *codegraph.Graph, err error) {
	own, err := e.loadGate(ctx, commit)
	var invalid *gateDefinitionError
	if err != nil && !errors.Is(err, gitops.ErrFileNotFound) && !errors.As(err, &invalid) {
		return nil, err
	}
	if err == nil && len(own.Prepare) > 0 {
		_, cleanup, prepErr := e.deps.Gate.Prepare(ctx, path, prepareOptions(own.Prepare), run)
		if cleanup != nil {
			defer func() { err = errors.Join(err, cleanup()) }()
		}
		if prepErr != nil {
			return nil, prepErr
		}
	}
	return BuildGraph(ctx, path, e.gateCacheDir("codegraph"), definition, e.graphBuildOptions())
}

// keepPriorGate publishes the attempt's last candidate gate so a later job of the same attempt can reuse it.
func (e *Engine) keepPriorGate(a *attemptState) {
	key := taskKey{a.task.GoalID, a.task.ID}
	e.gateMu.Lock()
	defer e.gateMu.Unlock()
	if e.priorGates == nil {
		e.priorGates = make(map[taskKey]*priorGate)
	}
	if _, ok := e.priorGates[key]; !ok && len(e.priorGates) >= maxPriorGates {
		var oldest taskKey
		var seq uint64
		for k, prior := range e.priorGates {
			if seq == 0 || prior.seq < seq {
				oldest, seq = k, prior.seq
			}
		}
		delete(e.priorGates, oldest)
	}
	e.priorSeq++
	a.priorGate.seq = e.priorSeq
	e.priorGates[key] = a.priorGate
}

// claimPriorGate runs when an attempt's stages start. A new worktree drops the prior gate even when the
// attempt number stays, as after a split or a replaced resume tree; only a resumed worktree past round one
// restores it.
func (e *Engine) claimPriorGate(a *attemptState, prepare bool) {
	key := taskKey{a.task.GoalID, a.task.ID}
	e.gateMu.Lock()
	defer e.gateMu.Unlock()
	prior := e.priorGates[key]
	if prepare || (prior != nil && prior.attempt != a.task.Attempt) {
		delete(e.priorGates, key)
		if prepare {
			a.priorGate = nil
		}
		return
	}
	if prior != nil && a.round > 1 {
		a.priorGate = prior
	}
}

func (e *Engine) dropPriorGate(task graph.Task) {
	e.gateMu.Lock()
	defer e.gateMu.Unlock()
	delete(e.priorGates, taskKey{task.GoalID, task.ID})
}

// prunePriorGates forgets Tasks whose worktree can no longer continue: pending after a split, done or blocked.
func (e *Engine) prunePriorGates(ctx context.Context) error {
	e.gateMu.Lock()
	empty := len(e.priorGates) == 0
	e.gateMu.Unlock()
	if empty {
		return nil
	}
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return err
	}
	e.gateMu.Lock()
	defer e.gateMu.Unlock()
	for _, task := range tasks {
		switch task.Status {
		case graph.Pending, graph.Done, graph.Blocked:
			delete(e.priorGates, taskKey{task.GoalID, task.ID})
		}
	}
	return nil
}
