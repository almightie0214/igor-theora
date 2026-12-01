package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codegraph"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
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
	Prepared       PreparedLinks     // Prepare items already linked into Root.
	Env            map[string]string // Optional gate execution environment overrides (e.g. GOFLAGS).
	Changes        []string
	All            bool
	BaseGraph      func(context.Context) (*codegraph.Graph, error) // Graph of the range start, read only when needed.
}

// SelectTests runs every case on All or a changed definition or runner config, skips without building a
// graph when nothing changed, and otherwise keeps the cases the changed declarations reach in reverse.
func SelectTests(ctx context.Context, s TestSelection) ([]gate.TestOption, error) {
	sel := &caseSelector{root: s.Root, cacheDir: s.CacheDir, definition: s.Definition, prepared: s.Prepared, env: s.Env, all: s.All}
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

// PreparedLinks names the prepare items a successful Prepare linked into a checkout and the directory holding
// their archives.
type PreparedLinks struct {
	CacheDir string
	Items    []config.GatePrepare
}

// BuildGraph builds the declaration graph of root within the definition's source scope; the prepared outputs
// linked into root are read as dependencies.
func BuildGraph(ctx context.Context, root, cacheDir string, definition config.Gate, prepared PreparedLinks, opts codegraph.BuildOptions) (*codegraph.Graph, error) {
	var spec codegraph.SourceSpec
	if definition.Sources != nil {
		spec = codegraph.SourceSpec{Roots: definition.Sources.Roots, Exclude: definition.Sources.Exclude}
	}
	dirs, err := preparedDirs(root, prepared)
	if err != nil {
		return nil, err
	}
	opts.Prepared = dirs
	return codegraph.Build(ctx, root, cacheDir, spec, opts)
}

// preparedDirs maps each declared output (or archive sub-link inside a shallow workspace overlay)
// linked into root to the archive it resolves to. Every archive link must end in its own path under
// one archive of the cache directory; directory links are never descended into.
func preparedDirs(root string, prepared PreparedLinks) ([]codegraph.PreparedDir, error) {
	if len(prepared.Items) == 0 {
		return nil, nil
	}
	cache, err := filepath.EvalSymlinks(prepared.CacheDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var dirs []codegraph.PreparedDir
	for _, item := range prepared.Items {
		for _, output := range item.Outputs {
			found, err := collectPreparedOutputDirs(root, cache, path.Clean(output))
			if err != nil {
				return nil, err
			}
			dirs = append(dirs, found...)
		}
	}
	return dirs, nil
}

func collectPreparedOutputDirs(root, cache, output string) ([]codegraph.PreparedDir, error) {
	full := filepath.Join(root, filepath.FromSlash(output))
	ok, err := fileio.IsDirLink(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if ok {
		target, err := linkTarget(full)
		if err != nil {
			return nil, err
		}
		if !archivedOutput(cache, target, output) {
			return nil, fmt.Errorf("prepare output %s links outside its archive: %s", output, target)
		}
		return []codegraph.PreparedDir{{Rel: output, Target: target}}, nil
	}
	info, err := os.Lstat(full)
	if err != nil || !info.IsDir() {
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return nil, nil
	}
	return collectOverlayPreparedDirs(cache, full, output)
}

func collectOverlayPreparedDirs(cache, dir, rel string) ([]codegraph.PreparedDir, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var dirs []codegraph.PreparedDir
	for _, entry := range entries {
		childPath, childRel := filepath.Join(dir, entry.Name()), path.Join(rel, entry.Name())
		isLink, err := fileio.IsDirLink(childPath)
		if err != nil {
			return nil, err
		}
		if isLink {
			target, err := linkTarget(childPath)
			if err != nil || !withinCache(cache, target) {
				continue
			}
			if info, statErr := os.Stat(target); statErr != nil || !info.IsDir() {
				continue
			}
			if !archivedOutput(cache, target, childRel) {
				return nil, fmt.Errorf("prepare output %s links outside its archive: %s", childRel, target)
			}
			dirs = append(dirs, codegraph.PreparedDir{Rel: childRel, Target: target})
			continue
		}
		if entry.IsDir() {
			sub, err := collectOverlayPreparedDirs(cache, childPath, childRel)
			if err != nil {
				return nil, err
			}
			dirs = append(dirs, sub...)
		}
	}
	return dirs, nil
}

func withinCache(cache, target string) bool {
	if cache == "" {
		return false
	}
	rel, err := filepath.Rel(cache, target)
	return err == nil && filepath.IsLocal(rel)
}

// archivedOutput reports whether target is <cache>/<archive>/out/<output>, compared by path segment.
func archivedOutput(cache, target, output string) bool {
	rel, err := filepath.Rel(cache, target)
	parts := strings.Split(filepath.ToSlash(rel), "/")
	return cache != "" && err == nil && filepath.IsLocal(rel) && len(parts) > 2 && parts[1] == "out" && path.Join(parts[2:]...) == path.Clean(output)
}

// linkTarget reads a directory link, a Windows junction included, and resolves the directory it names.
func linkTarget(link string) (string, error) {
	target, err := os.Readlink(link)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(link), target)
	}
	return filepath.EvalSymlinks(target)
}

type caseSelector struct {
	root, cacheDir string
	definition     config.Gate
	prepared       PreparedLinks
	env            map[string]string
	build          codegraph.BuildOptions
	all            bool
	cand           *codegraph.Graph
}

type selectRange struct {
	changes    []string
	from       func(context.Context) (*codegraph.Graph, error)
	baseGraph  *codegraph.Graph
	baseLoaded bool
	reached    map[string]map[codegraph.DeclID]bool
}

func (r *selectRange) base(ctx context.Context) (*codegraph.Graph, error) {
	if !r.baseLoaded {
		g, err := r.from(ctx)
		if err != nil {
			return nil, err
		}
		r.baseGraph, r.baseLoaded = g, true
	}
	return r.baseGraph, nil
}

type testDecl struct {
	gate.TestCase
	decl codegraph.DeclID
}

func (s *caseSelector) candidate(ctx context.Context) (*codegraph.Graph, error) {
	if s.cand == nil {
		g, err := BuildGraph(ctx, s.root, s.cacheDir, s.definition, s.prepared, s.build)
		if err != nil {
			return nil, err
		}
		s.cand = g
	}
	return s.cand, nil
}

func (s *caseSelector) reach(ctx context.Context, r *selectRange, unread []string) (map[codegraph.DeclID]bool, error) {
	files, key := matchedUnreadFiles(r.changes, unread)
	if reached, ok := r.reached[key]; ok {
		return reached, nil
	}
	cand, err := s.candidate(ctx)
	if err != nil {
		return nil, err
	}
	from, err := r.base(ctx)
	if err != nil {
		return nil, err
	}
	reached := codegraph.Reachable(cand, codegraph.ChangedDeclsUnread(from, cand, r.changes, files))
	if r.reached == nil {
		r.reached = make(map[string]map[codegraph.DeclID]bool)
	}
	r.reached[key] = reached
	return reached, nil
}

func matchedUnreadFiles(changes, patterns []string) ([]string, string) {
	if len(patterns) == 0 {
		return nil, ""
	}
	var files []string
	for _, file := range changes {
		if gate.MatchPaths(patterns, file) {
			files = append(files, strings.TrimPrefix(path.Clean(strings.ReplaceAll(file, `\`, "/")), "./"))
		}
	}
	if len(files) == 0 {
		return nil, ""
	}
	slices.Sort(files)
	files = slices.Compact(files)
	return files, strings.Join(files, "\x00")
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
	cases := allCases(s.root, s.env, cand, t)
	picked := make(map[string]gate.TestCase)
	if len(r.changes) > 0 {
		reached, err := s.reach(ctx, r, t.Unread)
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
		survivors := plans[k].survivors
		if plans[k].unverified {
			var err error
			if survivors, err = unverifiedCases(ctx, s.root, s.env, priorRange, t, plans[k].passed); err != nil {
				return nil, err
			}
		}
		var err error
		if opts.Tests[k], err = s.pick(ctx, opts.Tests[k], t, r, survivors); err != nil {
			return nil, err
		}
		skips = append(skips, gateSkipCommand{Argv: []string{t.Runner}, Range: label, Units: len(opts.Tests[k].Cases)})
	}
	return skips, nil
}

// allCases lists the entry's executable test declarations; Include and Exclude are relative to Dir.
// For Go tests with a checkout root, build constraints and executable Example rules are checked
// through gate.GoFileExecutableTests so non-executable declarations are never selected.
func allCases(root string, env map[string]string, g *codegraph.Graph, t config.GateTest) []testDecl {
	var out []testDecl
	var goExec map[string]map[string]bool
	var goErr map[string]bool
	if t.Runner == "go" && root != "" {
		goExec, goErr = make(map[string]map[string]bool), make(map[string]bool)
	}
	for id, d := range g.Decls {
		if !matchesGateTestDecl(d, t) {
			continue
		}
		if goExec != nil && !goDeclExecutable(root, d.File, d.TestCase, t.Args, env, goExec, goErr) {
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

func matchesGateTestDecl(d codegraph.Decl, t config.GateTest) bool {
	if d.Kind != codegraph.DeclTest || d.Runner != t.Runner || d.TestCase == "" {
		return false
	}
	rel, ok := d.File, true
	if t.Dir != "" && t.Dir != "." {
		rel, ok = strings.CutPrefix(d.File, t.Dir+"/")
	}
	return ok && (len(t.Include) == 0 || gate.MatchPaths(t.Include, rel)) && (len(t.Exclude) == 0 || !gate.MatchPaths(t.Exclude, rel))
}

func goDeclExecutable(root, relFile, testCase string, args []string, env map[string]string, cache map[string]map[string]bool, failed map[string]bool) bool {
	if failed[relFile] {
		return true
	}
	tests, ok := cache[relFile]
	if !ok {
		var err error
		tests, err = gate.GoFileExecutableTests(root, relFile, args, env)
		if err != nil {
			failed[relFile] = true
			return true
		}
		cache[relFile] = tests
	}
	top, _, _ := strings.Cut(testCase, "/")
	return tests[top]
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
	// A cut run of every case also reruns each case of the prior graph's entry it did not pass.
	unverified bool
	passed     []string
}

// planTestReuse follows the previous structured report: a completed entry reuses prior..candidate, failed
// cases rerun with it, a cut run adds every case it never verified, and a failure outside cases or an entry the
// gate never reached reselects base..candidate. A run of every case keeps its report even without a graph.
func planTestReuse(prior *priorGate, k int, t config.GateTest) testReuse {
	if k >= len(prior.tests) {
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
	case record.all:
		return testReuse{prior: true, unverified: true, passed: report.Passed}
	}
	reuse := testReuse{prior: true}
	for _, id := range record.selected {
		if !slices.Contains(report.Passed, id) {
			reuse.survivors = append(reuse.survivors, id)
		}
	}
	return reuse
}

// unverifiedCases lists the cases of the range start's graph that a cut run of every case did not pass.
func unverifiedCases(ctx context.Context, root string, env map[string]string, r *selectRange, t config.GateTest, passed []string) ([]string, error) {
	g, err := r.base(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, c := range allCases(root, env, g, t) {
		if !slices.Contains(passed, c.ID) {
			ids = append(ids, c.ID)
		}
	}
	return ids, nil
}

func (e *Engine) graphBuildOptions() codegraph.BuildOptions {
	return codegraph.BuildOptions{IdleTimeout: e.settings().RunIdleTimeout, Clock: e.deps.Clock}
}

type baseGraphEntry struct {
	key   string
	graph *codegraph.Graph
}

// baseGraphBuild is one checkout and graph build in progress; done closes after graph and err are set.
type baseGraphBuild struct {
	done  chan struct{}
	graph *codegraph.Graph
	err   error
}

// baseGraph checks the commit out once per process and source scope, even when several Tasks ask at once;
// the commit's own prepare step links its dependencies into the checkout only while the graph is built.
func (e *Engine) baseGraph(ctx context.Context, a *attemptState, commit string, definition config.Gate, run gate.Options) (*codegraph.Graph, error) {
	key := commit
	if s := definition.Sources; s != nil {
		key += "\x00" + strings.Join(s.Roots, "\x01") + "\x00" + strings.Join(s.Exclude, "\x01")
	}
	for {
		g, build, owner := e.claimBaseGraph(key)
		if g != nil {
			return g, nil
		}
		if owner {
			build.graph, build.err = e.checkoutGraph(ctx, a, commit, definition, run)
			e.publishBaseGraph(key, build)
			return build.graph, build.err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-build.done:
		}
		if build.err == nil {
			return build.graph, nil
		}
		// The owner failed, possibly through its own cancellation; the next claim builds again.
	}
}

// claimBaseGraph returns the cached graph, a build in progress to wait for, or a new build the caller owns.
func (e *Engine) claimBaseGraph(key string) (*codegraph.Graph, *baseGraphBuild, bool) {
	e.gates.mu.Lock()
	defer e.gates.mu.Unlock()
	for _, entry := range e.gates.baseGraphs {
		if entry.key == key {
			return entry.graph, nil, false
		}
	}
	if build, ok := e.gates.baseBuilds[key]; ok {
		return nil, build, false
	}
	if e.gates.baseBuilds == nil {
		e.gates.baseBuilds = make(map[string]*baseGraphBuild)
	}
	build := &baseGraphBuild{done: make(chan struct{})}
	e.gates.baseBuilds[key] = build
	return nil, build, true
}

func (e *Engine) publishBaseGraph(key string, build *baseGraphBuild) {
	e.gates.mu.Lock()
	delete(e.gates.baseBuilds, key)
	if build.err == nil {
		e.gates.baseGraphs = append(e.gates.baseGraphs, baseGraphEntry{key: key, graph: build.graph})
		if len(e.gates.baseGraphs) > maxBaseGraphs {
			e.gates.baseGraphs = slices.Delete(e.gates.baseGraphs, 0, len(e.gates.baseGraphs)-maxBaseGraphs)
		}
	}
	e.gates.mu.Unlock()
	close(build.done)
}

func (e *Engine) checkoutGraph(ctx context.Context, a *attemptState, commit string, definition config.Gate, run gate.Options) (*codegraph.Graph, error) {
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
	return g, nil
}

func (e *Engine) buildCheckout(ctx context.Context, path, commit string, definition config.Gate, run gate.Options) (g *codegraph.Graph, err error) {
	own, err := e.loadGate(ctx, commit)
	var invalid *gateDefinitionError
	if err != nil && !errors.Is(err, gitops.ErrFileNotFound) && !errors.As(err, &invalid) {
		return nil, err
	}
	var prepared PreparedLinks
	if err == nil && len(own.Prepare) > 0 {
		_, cleanup, prepErr := e.deps.Gate.Prepare(ctx, path, prepareOptions(own.Prepare), run)
		if cleanup != nil {
			defer func() { err = errors.Join(err, cleanup()) }()
		}
		if prepErr != nil {
			return nil, prepErr
		}
		prepared = PreparedLinks{CacheDir: run.PrepareCacheDir, Items: own.Prepare}
	}
	return BuildGraph(ctx, path, e.gateCacheDir("codegraph"), definition, prepared, e.graphBuildOptions())
}

// keepPriorGate publishes the attempt's last candidate gate so a later job of the same attempt can reuse it.
func (e *Engine) keepPriorGate(a *attemptState) {
	key := taskKey{a.task.GoalID, a.task.ID}
	e.gates.mu.Lock()
	defer e.gates.mu.Unlock()
	if e.gates.priorGates == nil {
		e.gates.priorGates = make(map[taskKey]*priorGate)
	}
	if _, ok := e.gates.priorGates[key]; !ok && len(e.gates.priorGates) >= maxPriorGates {
		var oldest taskKey
		var seq uint64
		for k, prior := range e.gates.priorGates {
			if seq == 0 || prior.seq < seq {
				oldest, seq = k, prior.seq
			}
		}
		delete(e.gates.priorGates, oldest)
	}
	e.gates.priorSeq++
	a.priorGate.seq = e.gates.priorSeq
	e.gates.priorGates[key] = a.priorGate
}

// claimPriorGate runs when an attempt's stages start. A new worktree drops the prior gate even when the
// attempt number stays, as after a split or a replaced resume tree; only a resumed worktree past round one
// restores it.
func (e *Engine) claimPriorGate(a *attemptState, prepare bool) {
	key := taskKey{a.task.GoalID, a.task.ID}
	e.gates.mu.Lock()
	defer e.gates.mu.Unlock()
	prior := e.gates.priorGates[key]
	if prepare || (prior != nil && prior.attempt != a.task.Attempt) {
		delete(e.gates.priorGates, key)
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
	e.gates.mu.Lock()
	defer e.gates.mu.Unlock()
	delete(e.gates.priorGates, taskKey{task.GoalID, task.ID})
}

// prunePriorGates forgets Tasks whose worktree can no longer continue: pending after a split, done or blocked.
func (e *Engine) prunePriorGates(ctx context.Context) error {
	e.gates.mu.Lock()
	empty := len(e.gates.priorGates) == 0
	e.gates.mu.Unlock()
	if empty {
		return nil
	}
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return err
	}
	e.gates.mu.Lock()
	defer e.gates.mu.Unlock()
	for _, task := range tasks {
		switch task.Status {
		case graph.Pending, graph.Done, graph.Blocked:
			delete(e.gates.priorGates, taskKey{task.GoalID, task.ID})
		}
	}
	return nil
}
