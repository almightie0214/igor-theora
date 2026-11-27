package codegraph

import (
	"cmp"
	"context"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// parseCallsDirectives extracts ordered target patterns from //theora:calls and #theora:calls comments.
func parseCallsDirectives(comments []string) []string {
	return parseTagDirectives(comments, "theora:calls", []string{"//", "#", "/*", "*"})
}

func parseReadsDirectives(comments []string) []string {
	return parseTagDirectives(comments, "theora:reads", []string{"//"})
}

func parseTagDirectives(comments []string, tag string, prefixes []string) []string {
	var targets []string
	for _, block := range comments {
		for _, line := range strings.Split(block, "\n") {
			if rest, ok := extractTagDirective(line, tag, prefixes); ok {
				targets = append(targets, strings.Fields(rest)...)
			}
		}
	}
	return targets
}

func extractTagDirective(line, tag string, prefixes []string) (string, bool) {
	s := strings.TrimSpace(line)
	matched := false
	for _, prefix := range prefixes {
		if after, ok := strings.CutPrefix(s, prefix); ok {
			s, matched = after, true
			break
		}
	}
	if !matched {
		return "", false
	}
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "*/"))
	rest, ok := strings.CutPrefix(s, tag)
	if !ok || len(rest) == 0 || (rest[0] != ' ' && rest[0] != '\t') {
		return "", false
	}
	return rest, true
}

type edgeKey struct {
	from, to DeclID
	kind     EdgeKind
}

type langScopeKey struct {
	lang, key string
}

type graphBuilder struct {
	graph      *Graph
	edgeSeen   map[edgeKey]bool
	byLangName map[langScopeKey][]DeclID
	byLangDir  map[langScopeKey][]DeclID
}

func assembleGraph(
	ctx context.Context,
	totalFiles int,
	jsonKeys map[string]map[string]string,
	jsonHits int,
	resolver UnresolvedResolver,
	outs ...langOutput,
) (*Graph, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	b := &graphBuilder{
		graph: &Graph{
			Decls:        make(map[DeclID]Decl),
			Forward:      make(map[DeclID][]Edge),
			Reverse:      make(map[DeclID][]Edge),
			FileDecls:    make(map[string][]DeclID),
			StringRefs:   make(map[string][]DeclID),
			Stats:        Stats{Files: totalFiles, CacheHits: jsonHits},
			jsonKeys:     cloneJSONKeys(jsonKeys),
			filePatterns: make(map[DeclID][]string),
		},
		edgeSeen:   make(map[edgeKey]bool),
		byLangName: make(map[langScopeKey][]DeclID),
		byLangDir:  make(map[langScopeKey][]DeclID),
	}
	b.collectOutputs(outs)
	b.indexCallables()
	for _, out := range outs {
		for _, e := range out.Edges {
			b.addEdge(e)
		}
	}
	if err := b.resolveUnresolved(ctx, resolver, outs); err != nil {
		return nil, err
	}
	b.resolveDynamicSites(outs)
	b.finalize()
	return b.graph, nil
}

func (b *graphBuilder) collectOutputs(outs []langOutput) {
	for _, out := range outs {
		b.graph.Stats.CacheHits += out.CacheHits
		for _, d := range out.Decls {
			d.File = cleanSlashPath(d.File)
			b.graph.Decls[d.ID] = d
		}
		for key, ids := range out.StringRefs {
			if key != "" {
				b.graph.StringRefs[key] = appendUniqueIDs(b.graph.StringRefs[key], ids)
			}
		}
		for owner, pats := range out.FilePatterns {
			if owner != "" {
				b.graph.filePatterns[owner] = appendOrderedPatterns(b.graph.filePatterns[owner], pats)
			}
		}
	}
	b.graph.Stats.Decls = len(b.graph.Decls)
}

func (b *graphBuilder) indexCallables() {
	for id, d := range b.graph.Decls {
		b.graph.FileDecls[d.File] = append(b.graph.FileDecls[d.File], id)
		if !isCallableDecl(d) {
			continue
		}
		nk := langScopeKey{lang: d.Language, key: d.Name}
		b.byLangName[nk] = append(b.byLangName[nk], id)
		if isPublicDirFallbackDecl(d) {
			dk := langScopeKey{lang: d.Language, key: path.Dir(d.File)}
			b.byLangDir[dk] = append(b.byLangDir[dk], id)
		}
	}
	for k := range b.byLangName {
		slices.Sort(b.byLangName[k])
	}
	for k := range b.byLangDir {
		slices.Sort(b.byLangDir[k])
	}
}

func (b *graphBuilder) addEdge(e Edge) {
	if e.From == "" || e.To == "" || e.From == e.To {
		return
	}
	if _, ok := b.graph.Decls[e.From]; !ok {
		return
	}
	if _, ok := b.graph.Decls[e.To]; !ok {
		return
	}
	key := edgeKey{from: e.From, to: e.To, kind: e.Kind}
	if b.edgeSeen[key] {
		return
	}
	b.edgeSeen[key] = true
	b.graph.Forward[e.From] = append(b.graph.Forward[e.From], e)
	b.graph.Reverse[e.To] = append(b.graph.Reverse[e.To], e)
	if e.Kind == EdgeResolved {
		b.graph.Stats.ResolvedEdges++
	}
}

func (b *graphBuilder) resolveUnresolved(ctx context.Context, resolver UnresolvedResolver, outs []langOutput) error {
	var sites []UnresolvedSite
	for _, out := range outs {
		for _, s := range out.Unresolved {
			if _, ok := b.graph.Decls[s.From]; ok {
				sites = append(sites, b.prepareUnresolvedSite(s))
			}
		}
	}
	if len(sites) == 0 {
		return nil
	}
	var resolved map[string][]DeclID
	if resolver != nil {
		var err error
		if resolved, err = resolver.Resolve(ctx, sites); err != nil {
			return err
		}
	}
	for _, site := range sites {
		if targets := b.filterExistingDecls(resolved[site.Site], site.From); len(targets) > 0 {
			for _, to := range targets {
				b.addEdge(Edge{From: site.From, To: to, Kind: EdgeResolved, Site: site.Site})
			}
			continue
		}
		b.graph.Stats.UnresolvedSites++
		for _, cand := range site.Candidates {
			b.addEdge(Edge{From: site.From, To: cand, Kind: EdgeUnresolvedSameName, Site: site.Site})
		}
	}
	return nil
}

func (b *graphBuilder) prepareUnresolvedSite(s UnresolvedSite) UnresolvedSite {
	if s.Language == "" {
		s.Language = b.graph.Decls[s.From].Language
	}
	cands := s.Candidates
	if len(cands) == 0 {
		cands = b.byLangName[langScopeKey{lang: s.Language, key: s.Name}]
	}
	s.Candidates = b.filterExistingDecls(cands, s.From)
	return s
}

func (b *graphBuilder) filterExistingDecls(ids []DeclID, exclude DeclID) []DeclID {
	var out []DeclID
	for _, id := range ids {
		if id != "" && id != exclude {
			if _, ok := b.graph.Decls[id]; ok {
				out = append(out, id)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (b *graphBuilder) resolveDynamicSites(outs []langOutput) {
	declaredSite := make(map[DeclID]string)
	for _, out := range outs {
		for _, ds := range out.DynamicSites {
			owner, ok := b.graph.Decls[ds.From]
			if !ok {
				continue
			}
			if declared := mergeOrderedPatterns(owner.DynamicTargets, ds.Declared); len(declared) > 0 {
				owner.DynamicTargets = declared
				b.graph.Decls[ds.From] = owner
				if _, seen := declaredSite[ds.From]; !seen {
					declaredSite[ds.From] = ds.Site
				}
				continue
			}
			owner.UndeclaredDynamic = true
			b.graph.Decls[ds.From] = owner
			b.graph.Stats.UndeclaredDynamicSites++
			b.linkMinimalFallbacks(owner, ds)
		}
	}
	for id, d := range b.graph.Decls {
		if len(d.DynamicTargets) > 0 {
			b.linkDeclaredTargets(d, d.DynamicTargets, declaredSite[id])
		}
	}
}

func (b *graphBuilder) linkDeclaredTargets(owner Decl, patterns []string, site string) {
	for _, target := range matchDynamicTargets(owner, patterns, b.graph.Decls) {
		b.addEdge(Edge{From: owner.ID, To: target, Kind: EdgeDynamicDeclared, Site: site})
	}
}

func (b *graphBuilder) linkMinimalFallbacks(owner Decl, ds dynamicSite) {
	fallbacks := b.filterExistingDecls(ds.Fallbacks, owner.ID)
	if !ds.FallbacksResolved && len(fallbacks) == 0 {
		fallbacks = b.filterExistingDecls(b.byLangDir[langScopeKey{lang: owner.Language, key: path.Dir(owner.File)}], owner.ID)
	}
	for _, to := range fallbacks {
		b.addEdge(Edge{From: owner.ID, To: to, Kind: EdgeDynamicMinimal, Site: ds.Site})
	}
}

func (b *graphBuilder) finalize() {
	cmpEdge := func(a, b Edge) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Site, b.Site))
	}
	for id := range b.graph.Forward {
		slices.SortFunc(b.graph.Forward[id], cmpEdge)
	}
	for id := range b.graph.Reverse {
		slices.SortFunc(b.graph.Reverse[id], cmpEdge)
	}
	for f := range b.graph.FileDecls {
		slices.Sort(b.graph.FileDecls[f])
	}
	for k := range b.graph.StringRefs {
		slices.Sort(b.graph.StringRefs[k])
	}
}

func matchDynamicTargets(owner Decl, patterns []string, decls map[DeclID]Decl) []DeclID {
	var matched []DeclID
	for id, d := range decls {
		if id != owner.ID && evalDynamicPatternList(owner, patterns, d) {
			matched = append(matched, id)
		}
	}
	slices.Sort(matched)
	return matched
}

func evalDynamicPatternList(owner Decl, patterns []string, d Decl) bool {
	hasActive, hasPositive := inspectPatternList(patterns)
	if !hasActive {
		return false
	}
	if !hasPositive && !isDynamicTargetDecl(d) {
		return false
	}
	return evalOrderedPatterns(patterns, func(body string) bool {
		return declMatchesDynamicPattern(owner, body, d)
	})
}

func declMatchesDynamicPattern(owner Decl, pat string, d Decl) bool {
	if string(d.ID) == pat {
		return true
	}
	if filePat, rest, ok := strings.Cut(pat, "#"); ok {
		return matchHashDynamicTarget(filePat, rest, d)
	}
	if filePat, qualPat, ok := strings.Cut(pat, ":"); ok {
		return matchSlashGlob(filePat, d.File) && matchQualPattern(qualPat, d)
	}
	if isPathDynamicPattern(pat) {
		return isDynamicTargetDecl(d) && matchSlashGlob(pat, d.File)
	}
	return sameLocalModule(owner, d) && isDynamicTargetDecl(d) && matchQualPattern(pat, d)
}

func matchHashDynamicTarget(filePat, rest string, d Decl) bool {
	kindPat, qualPat, ok := strings.Cut(rest, ":")
	if !ok {
		return false
	}
	okKind, err := path.Match(kindPat, string(d.Kind))
	return err == nil && okKind && matchSlashGlob(filePat, d.File) && matchQualPattern(qualPat, d)
}

func isPathDynamicPattern(pat string) bool {
	return strings.ContainsAny(pat, "/{") || strings.Contains(pat, "**") || classifySourceFile(pat) != ""
}

func sameLocalModule(owner, candidate Decl) bool {
	if owner.Language != candidate.Language {
		return false
	}
	if owner.Language == "go" {
		return path.Dir(owner.File) == path.Dir(candidate.File)
	}
	return owner.File == candidate.File
}

// isDynamicTargetDecl selects runtime/callable targets for explicit theora:calls path or local patterns,
// including module initializers, runtime vars, and runtime classes while excluding pure types and tests.
func isDynamicTargetDecl(d Decl) bool {
	switch d.Kind {
	case DeclFunc, DeclMethod, DeclInit:
		return true
	case DeclVar, DeclType:
		return d.BodyHash != ""
	default:
		return false
	}
}

func matchQualPattern(qualPat string, d Decl) bool {
	if ok, err := path.Match(qualPat, declQualName(d)); err == nil && ok {
		return true
	}
	if !strings.Contains(qualPat, ".") {
		ok, err := path.Match(qualPat, d.Name)
		return err == nil && ok
	}
	return false
}

func declQualName(d Decl) string {
	if _, afterHash, ok := strings.Cut(string(d.ID), "#"); ok {
		if _, qn, ok := strings.Cut(afterHash, ":"); ok && qn != "" {
			return qn
		}
	}
	if d.Receiver != "" {
		return d.Receiver + "." + d.Name
	}
	return d.Name
}

func isCallableDecl(d Decl) bool {
	return d.Kind == DeclFunc || d.Kind == DeclMethod
}

func isGoExportedIdent(name string) bool {
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}

func isPublicDirFallbackDecl(d Decl) bool {
	if d.Language == "go" {
		return isGoExportedIdent(d.Name) && (d.Receiver == "" || isGoExportedIdent(d.Receiver))
	}
	return d.Language != "python" || (d.Name != "" && !strings.HasPrefix(d.Name, "_") && !strings.HasPrefix(d.Receiver, "_"))
}

// ChangedDecls computes declarations impacted between baseGraph and candGraph for changedFiles.
func ChangedDecls(baseGraph, candGraph *Graph, changedFiles []string) []DeclID {
	if baseGraph == nil && candGraph == nil {
		return nil
	}
	base, cand := nonNilGraph(baseGraph), nonNilGraph(candGraph)
	changedSet := normalizeFileSet(changedFiles)
	affected := make(map[DeclID]bool)
	implicitFiles := make(map[string]bool)

	collectChangedBodies(base, cand, changedSet, affected, implicitFiles)
	collectChangedJSONRefs(base, cand, changedSet, affected, implicitFiles)
	patternFiles := changedSet
	if len(patternFiles) == 0 {
		patternFiles = implicitFiles
	}
	collectChangedFilePatterns(base, cand, patternFiles, affected)

	out := make([]DeclID, 0, len(affected))
	for id := range affected {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func collectChangedBodies(base, cand *Graph, changedSet map[string]bool, affected map[DeclID]bool, implicitFiles map[string]bool) {
	candidates := make(map[DeclID]bool)
	for _, g := range []*Graph{base, cand} {
		for id, d := range g.Decls {
			if len(changedSet) == 0 || changedSet[cleanSlashPath(d.File)] {
				candidates[id] = true
			}
		}
	}
	for id := range candidates {
		bd, inBase := base.Decls[id]
		cd, inCand := cand.Decls[id]
		if bd.BodyHash == cd.BodyHash {
			continue
		}
		affected[id] = true
		if inBase {
			implicitFiles[cleanSlashPath(bd.File)] = true
		}
		if inCand {
			implicitFiles[cleanSlashPath(cd.File)] = true
		}
		if inBase {
			addLostSurvivingCallers(base, cand, id, !inCand, affected)
		}
	}
}

func addLostSurvivingCallers(base, cand *Graph, target DeclID, deleted bool, affected map[DeclID]bool) {
	if len(base.Reverse[target]) == 0 {
		return
	}
	var kept map[DeclID]bool
	if !deleted && len(cand.Reverse[target]) > 0 {
		kept = make(map[DeclID]bool, len(cand.Reverse[target]))
		for _, edge := range cand.Reverse[target] {
			kept[edge.From] = true
		}
	}
	for _, edge := range base.Reverse[target] {
		if _, alive := cand.Decls[edge.From]; alive && (deleted || !kept[edge.From]) {
			affected[edge.From] = true
		}
	}
}

func collectChangedJSONRefs(base, cand *Graph, changedSet map[string]bool, affected map[DeclID]bool, implicitFiles map[string]bool) {
	jsonFiles := make(map[string]bool)
	for _, g := range []*Graph{base, cand} {
		for f := range g.jsonKeys {
			if nf := cleanSlashPath(f); len(changedSet) == 0 || changedSet[nf] {
				jsonFiles[nf] = true
			}
		}
	}
	for jf := range jsonFiles {
		changedKeys := diffStringMapKeys(base.jsonKeys[jf], cand.jsonKeys[jf])
		if len(changedKeys) > 0 {
			implicitFiles[jf] = true
		}
		for _, k := range changedKeys {
			for _, id := range cand.StringRefs[k] {
				affected[id] = true
			}
			for _, id := range base.StringRefs[k] {
				if _, alive := cand.Decls[id]; alive {
					affected[id] = true
				}
			}
		}
	}
}

func diffStringMapKeys(a, b map[string]string) []string {
	var changed []string
	for k, va := range a {
		if b[k] != va {
			changed = append(changed, k)
		}
	}
	for k, vb := range b {
		if _, inA := a[k]; !inA && vb != "" {
			changed = append(changed, k)
		}
	}
	return changed
}

func collectChangedFilePatterns(base, cand *Graph, changedFiles map[string]bool, affected map[DeclID]bool) {
	if len(changedFiles) == 0 {
		return
	}
	for owner, pats := range cand.filePatterns {
		if anyFileMatches(pats, changedFiles) {
			affected[owner] = true
		}
	}
	for owner, pats := range base.filePatterns {
		if _, alive := cand.Decls[owner]; alive && anyFileMatches(pats, changedFiles) {
			affected[owner] = true
		}
	}
}

func anyFileMatches(patterns []string, files map[string]bool) bool {
	for f := range files {
		if matchSlashGlobList(patterns, f) {
			return true
		}
	}
	return false
}

// Reachable performs reverse BFS from seeds over g.Reverse, returning all visited declarations.
func Reachable(g *Graph, seeds []DeclID) map[DeclID]bool {
	visited := make(map[DeclID]bool)
	if g == nil || len(seeds) == 0 {
		return visited
	}
	queue := make([]DeclID, 0, len(seeds))
	for _, seed := range seeds {
		if seed != "" && !visited[seed] {
			visited[seed] = true
			queue = append(queue, seed)
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, edge := range g.Reverse[cur] {
			if edge.From != "" && !visited[edge.From] {
				visited[edge.From] = true
				queue = append(queue, edge.From)
			}
		}
	}
	return visited
}

func nonNilGraph(g *Graph) *Graph {
	if g == nil {
		return &Graph{}
	}
	return g
}

func normalizeFileSet(files []string) map[string]bool {
	if len(files) == 0 {
		return nil
	}
	set := make(map[string]bool, len(files))
	for _, f := range files {
		if cleaned := cleanSlashPath(f); cleaned != "" && cleaned != "." {
			set[cleaned] = true
		}
	}
	return set
}

func cloneJSONKeys(src map[string]map[string]string) map[string]map[string]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]map[string]string, len(src))
	for f, keys := range src {
		dst[cleanSlashPath(f)] = maps.Clone(keys)
	}
	return dst
}

func appendUniqueIDs(base, extra []DeclID) []DeclID {
	out := base
	for _, id := range extra {
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func appendOrderedPatterns(base, extra []string) []string {
	out := append([]string(nil), base...)
	for _, item := range extra {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func mergeOrderedPatterns(base, extra []string) []string {
	if len(extra) == 0 {
		return appendOrderedPatterns(nil, base)
	}
	if len(base) == 0 {
		return appendOrderedPatterns(nil, extra)
	}
	normBase := appendOrderedPatterns(nil, base)
	normExtra := appendOrderedPatterns(nil, extra)
	if slices.Equal(normBase, normExtra) {
		return normBase
	}
	return append(normBase, normExtra...)
}

func joinIndexed(n int, sep string, fn func(int) string) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = fn(i)
	}
	return strings.Join(parts, sep)
}
