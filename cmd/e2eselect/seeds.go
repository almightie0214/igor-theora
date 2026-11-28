package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codegraph"
)

type registryHost struct {
	file      string
	declID    codegraph.DeclID
	entryName string
}

var registryHosts = []registryHost{
	{file: "web/src/app/App.tsx", declID: "web/src/app/App.tsx#var:appRoutes", entryName: "route.tsx"},
	{file: "web/src/screens/settings/contract.ts", declID: "web/src/screens/settings/contract.ts#var:modules", entryName: "settings.tsx"},
	{file: "web/src/screens/detail/tabs.ts", declID: "web/src/screens/detail/tabs.ts#var:modules", entryName: "detailTab.tsx"},
}

func activeBlockedHosts(triaged triagedInput) map[registryHost]bool {
	blocked := make(map[registryHost]bool, len(registryHosts))
	for _, h := range registryHosts {
		if triaged.ModifiedSet[h.file] || triaged.DeletedSet[h.file] {
			continue
		}
		if hasDeletedPluginEntry(triaged.DeletedSet, h.entryName) {
			continue
		}
		blocked[h] = true
	}
	return blocked
}

func hasDeletedPluginEntry(deleted map[string]bool, entryName string) bool {
	suffix := "/" + entryName
	for f := range deleted {
		if strings.HasPrefix(f, "web/src/screens/") && strings.HasSuffix(f, suffix) {
			rel := strings.TrimPrefix(f, "web/src/screens/")
			if strings.Count(rel, "/") == 1 {
				return true
			}
		}
	}
	return false
}

const langTablesDeclID codegraph.DeclID = "core/lang/tables.go#var:tables"

func collectFilteredSeeds(candRoot, baseDir string, triaged triagedInput, blockedHosts map[registryHost]bool, baseGraph, candGraph *codegraph.Graph) ([]codegraph.DeclID, string, error) {
	blockedDecl := buildBlockedDeclSet(candRoot, baseDir, triaged, blockedHosts)
	seedSet := make(map[codegraph.DeclID]bool)
	for _, id := range codegraph.ChangedDecls(baseGraph, candGraph, triaged.ChangedFiles) {
		if blockedDecl[id] || isIgnoredTestFile(declFile(id, candGraph, baseGraph)) {
			continue
		}
		seedSet[id] = true
	}
	if err := addRevertedSeeds(candRoot, baseDir, triaged, blockedDecl, candGraph, seedSet); err != nil {
		return nil, "", err
	}
	orphanCSS, err := checkChangedCSSFiles(candRoot, triaged, blockedDecl, baseGraph, candGraph, seedSet)
	if err != nil || orphanCSS != "" {
		return nil, orphanCSS, err
	}
	return sortedDeclIDs(seedSet), "", nil
}

func buildBlockedDeclSet(candRoot, baseDir string, triaged triagedInput, blockedHosts map[registryHost]bool) map[codegraph.DeclID]bool {
	blockedDecl := make(map[codegraph.DeclID]bool, len(blockedHosts)+1)
	for h := range blockedHosts {
		blockedDecl[h.declID] = true
	}
	if shouldBlockLangEmbedSeed(candRoot, baseDir, triaged) {
		blockedDecl[langTablesDeclID] = true
	}
	return blockedDecl
}

// Translation JSON key edits are tracked at key granularity via StringRefs; keep
// core/lang/tables.go#var:tables when loader code, locale metadata, deletions, or
// invalid JSON affect the whole embedded dictionary.
func shouldBlockLangEmbedSeed(candRoot, baseDir string, triaged triagedInput) bool {
	if triaged.ModifiedSet["core/lang/tables.go"] || triaged.DeletedSet["core/lang/tables.go"] {
		return false
	}
	for f := range triaged.DeletedSet {
		if strings.HasPrefix(f, "core/lang/") {
			return false
		}
	}
	for f := range triaged.ModifiedSet {
		if !strings.HasPrefix(f, "core/lang/") {
			continue
		}
		if !isLangTranslationJSON(f) || !isValidJSONObjectFile(filepath.Join(candRoot, filepath.FromSlash(f)), false) {
			return false
		}
		if !isValidJSONObjectFile(filepath.Join(baseDir, filepath.FromSlash(f)), true) {
			return false
		}
	}
	return true
}

func isLangTranslationJSON(rel string) bool {
	if !strings.HasPrefix(rel, "core/lang/") || !strings.HasSuffix(strings.ToLower(rel), ".json") {
		return false
	}
	sub := strings.TrimPrefix(rel, "core/lang/")
	return strings.Count(sub, "/") == 1
}

func isValidJSONObjectFile(full string, allowMissing bool) bool {
	data, err := os.ReadFile(full)
	if err != nil {
		return allowMissing && os.IsNotExist(err)
	}
	var top any
	if err := json.Unmarshal(data, &top); err != nil {
		return false
	}
	_, ok := top.(map[string]any)
	return ok
}

func addRevertedSeeds(candRoot, baseDir string, triaged triagedInput, blockedDecl map[codegraph.DeclID]bool, candGraph *codegraph.Graph, seedSet map[codegraph.DeclID]bool) error {
	for _, f := range triaged.ChangedFiles {
		if triaged.DeletedSet[f] {
			continue
		}
		same, err := sameLogicalFile(filepath.Join(baseDir, filepath.FromSlash(f)), filepath.Join(candRoot, filepath.FromSlash(f)))
		if err != nil || !same {
			continue
		}
		if err := boostRevertedFile(candRoot, f, blockedDecl, candGraph, seedSet); err != nil {
			return err
		}
	}
	return nil
}

func boostRevertedFile(candRoot, f string, blockedDecl map[codegraph.DeclID]bool, candGraph *codegraph.Graph, seedSet map[codegraph.DeclID]bool) error {
	addFileDecls(candGraph, f, blockedDecl, seedSet)
	if strings.HasPrefix(f, "roles/") {
		addFileDecls(candGraph, "contracts.go", blockedDecl, seedSet)
	}
	if strings.HasPrefix(f, "core/lang/") && !blockedDecl[langTablesDeclID] {
		if _, ok := candGraph.Decls[langTablesDeclID]; ok {
			seedSet[langTablesDeclID] = true
		}
	}
	if strings.HasSuffix(strings.ToLower(f), ".json") {
		return boostRevertedJSON(candRoot, f, blockedDecl, candGraph, seedSet)
	}
	if strings.HasSuffix(strings.ToLower(f), ".css") && strings.HasPrefix(f, "web/src/") {
		return boostRevertedCSS(candRoot, f, blockedDecl, candGraph, seedSet)
	}
	return nil
}

func addFileDecls(g *codegraph.Graph, f string, blockedDecl map[codegraph.DeclID]bool, seedSet map[codegraph.DeclID]bool) {
	if isIgnoredTestFile(f) {
		return
	}
	for _, id := range g.FileDecls[f] {
		if !blockedDecl[id] {
			seedSet[id] = true
		}
	}
}

func boostRevertedJSON(candRoot, f string, blockedDecl map[codegraph.DeclID]bool, candGraph *codegraph.Graph, seedSet map[codegraph.DeclID]bool) error {
	data, err := os.ReadFile(filepath.Join(candRoot, filepath.FromSlash(f)))
	if err != nil {
		return err
	}
	for _, key := range extractJSONKeys(data) {
		for _, id := range candGraph.StringRefs[key] {
			if !blockedDecl[id] && !isIgnoredTestFile(declFile(id, candGraph, nil)) {
				seedSet[id] = true
			}
		}
	}
	return nil
}

func boostRevertedCSS(candRoot, f string, blockedDecl map[codegraph.DeclID]bool, candGraph *codegraph.Graph, seedSet map[codegraph.DeclID]bool) error {
	importers, err := findCSSImporters(candRoot, f)
	if err != nil {
		return err
	}
	for _, webFile := range importers {
		addFileDecls(candGraph, webFile, blockedDecl, seedSet)
	}
	return nil
}

func checkChangedCSSFiles(candRoot string, triaged triagedInput, blockedDecl map[codegraph.DeclID]bool, baseGraph, candGraph *codegraph.Graph, seedSet map[codegraph.DeclID]bool) (string, error) {
	for _, f := range triaged.ChangedFiles {
		if !strings.HasPrefix(f, "web/src/") || !strings.HasSuffix(strings.ToLower(f), ".css") {
			continue
		}
		connected, err := connectChangedCSS(candRoot, f, triaged.DeletedSet[f], blockedDecl, baseGraph, candGraph, seedSet)
		if err != nil {
			return "", err
		}
		if !connected {
			return f, nil
		}
	}
	return "", nil
}

func connectChangedCSS(candRoot, f string, deleted bool, blockedDecl map[codegraph.DeclID]bool, baseGraph, candGraph *codegraph.Graph, seedSet map[codegraph.DeclID]bool) (bool, error) {
	connected := false
	for _, id := range codegraph.ChangedDecls(baseGraph, candGraph, []string{f}) {
		if blockedDecl[id] {
			continue
		}
		file := declFile(id, candGraph, baseGraph)
		if strings.HasPrefix(file, "web/src/") && !isIgnoredTestFile(file) {
			seedSet[id] = true
			connected = true
		}
	}
	if connected || deleted {
		return connected, nil
	}
	importers, err := findCSSImporters(candRoot, f)
	if err != nil {
		return false, err
	}
	for _, webFile := range importers {
		for _, id := range candGraph.FileDecls[webFile] {
			if !blockedDecl[id] {
				seedSet[id] = true
				connected = true
			}
		}
	}
	return connected, nil
}

type webReachState struct {
	entryTarget         map[string]string
	owners              map[string][]string
	reachedTargets      map[string]bool
	directSpecs         map[string]bool
	fullReason          string
	reachedSettingsHost bool
	reachedDetailHost   bool
}

func traverseWebReachability(webSeeds []codegraph.DeclID, blockedHosts map[registryHost]bool, layout targetLayout, owners map[string][]string, candGraph *codegraph.Graph, reachedTargets map[string]bool) (string, map[string]bool) {
	st := &webReachState{
		entryTarget:         buildEntryFileTargets(layout),
		owners:              owners,
		reachedTargets:      reachedTargets,
		directSpecs:         make(map[string]bool),
		reachedSettingsHost: reachedTargets["settings"],
	}
	visited, queue := initBFS(webSeeds)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		curFile := declFile(cur, candGraph, nil)
		st.recordFile(curFile)
		for _, edge := range candGraph.Reverse[cur] {
			if edge.From == "" || visited[edge.From] {
				continue
			}
			fromFile := declFile(edge.From, candGraph, nil)
			if isIgnoredTestFile(fromFile) || isBlockedRegistryEdge(curFile, fromFile, blockedHosts) {
				continue
			}
			visited[edge.From] = true
			queue = append(queue, edge.From)
		}
	}
	st.expandHostPlugins(layout)
	return st.fullReason, st.directSpecs
}

func initBFS(seeds []codegraph.DeclID) (map[codegraph.DeclID]bool, []codegraph.DeclID) {
	visited := make(map[codegraph.DeclID]bool, len(seeds))
	queue := make([]codegraph.DeclID, 0, len(seeds))
	for _, seed := range seeds {
		if seed != "" && !visited[seed] {
			visited[seed] = true
			queue = append(queue, seed)
		}
	}
	return visited, queue
}

func (s *webReachState) recordFile(curFile string) {
	if curFile == "web/e2e/global-setup.ts" || curFile == "web/e2e/chromium.ts" {
		s.fullReason = curFile
	}
	if isE2ESpecPath(curFile) {
		if _, ok := s.owners[strings.TrimPrefix(curFile, "web/e2e/")]; ok {
			s.directSpecs[curFile] = true
		}
	}
	if target, ok := s.entryTarget[curFile]; ok {
		s.reachedTargets[target] = true
	}
	if curFile == "web/src/screens/settings/contract.ts" || curFile == "web/src/screens/settings/SettingsScreen.tsx" {
		s.reachedSettingsHost = true
		s.reachedTargets["settings"] = true
	}
	if curFile == "web/src/screens/detail/tabs.ts" || curFile == "web/src/screens/detail/TaskDetail.tsx" {
		s.reachedDetailHost = true
	}
}

func (s *webReachState) expandHostPlugins(layout targetLayout) {
	if s.reachedSettingsHost || s.reachedTargets["settings"] {
		for _, t := range layout.SettingsTargets {
			s.reachedTargets[t] = true
		}
	}
	if s.reachedDetailHost {
		for _, t := range layout.DetailTargets {
			s.reachedTargets[t] = true
		}
	}
}

func buildEntryFileTargets(layout targetLayout) map[string]string {
	out := make(map[string]string)
	for target, files := range layout.EntryFiles {
		for _, f := range files {
			out[f] = target
		}
	}
	return out
}

func isBlockedRegistryEdge(toFile, fromFile string, blockedHosts map[registryHost]bool) bool {
	for h := range blockedHosts {
		if fromFile != h.file {
			continue
		}
		if strings.HasPrefix(toFile, "web/src/screens/") && strings.HasSuffix(toFile, "/"+h.entryName) {
			rel := strings.TrimPrefix(toFile, "web/src/screens/")
			if strings.Count(rel, "/") == 1 {
				return true
			}
		}
	}
	return false
}

func lookupDecl(id codegraph.DeclID, candGraph, baseGraph *codegraph.Graph) codegraph.Decl {
	if candGraph != nil {
		if d, ok := candGraph.Decls[id]; ok {
			return d
		}
	}
	if baseGraph != nil {
		if d, ok := baseGraph.Decls[id]; ok {
			return d
		}
	}
	file, _, _ := strings.Cut(string(id), "#")
	return codegraph.Decl{ID: id, File: file}
}

func declFile(id codegraph.DeclID, candGraph, baseGraph *codegraph.Graph) string {
	return lookupDecl(id, candGraph, baseGraph).File
}

// sameLogicalFile compares raw bytes first and falls back to CRLF/LF-normalized
// text comparison when neither file contains NUL bytes, so reverts survive Git
// checkout EOL differences (e.g. core.autocrlf vs GIT_CONFIG_NOSYSTEM).
func sameLogicalFile(a, b string) (bool, error) {
	da, err := os.ReadFile(a)
	if err != nil {
		return false, err
	}
	db, err := os.ReadFile(b)
	if err != nil {
		return false, err
	}
	if bytes.Equal(da, db) {
		return true, nil
	}
	if bytes.IndexByte(da, 0) >= 0 || bytes.IndexByte(db, 0) >= 0 {
		return false, nil
	}
	return bytes.Equal(bytes.ReplaceAll(da, []byte("\r\n"), []byte("\n")), bytes.ReplaceAll(db, []byte("\r\n"), []byte("\n"))), nil
}

func extractJSONKeys(data []byte) []string {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var top any
	if err := dec.Decode(&top); err != nil {
		return nil
	}
	obj, ok := top.(map[string]any)
	if !ok {
		return nil
	}
	seen := make(map[string]bool)
	collectJSONKeyNames("", obj, seen)
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func collectJSONKeyNames(prefix string, obj map[string]any, seen map[string]bool) {
	for k, v := range obj {
		full := k
		if prefix != "" {
			full = prefix + "." + k
		}
		if nested, ok := v.(map[string]any); ok && len(nested) > 0 {
			collectJSONKeyNames(full, nested, seen)
			continue
		}
		seen[full] = true
		seen[k] = true
	}
}
