package gate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	maxGoRunRegexBytes  = 16 << 10
	maxGoCaseOutputSize = 64 << 10
)

type (
	goModuleInfo struct{ modPath, modRelDir, cmdRelDir string }
	goTestBatch  struct {
		pkgs       []string
		runPattern string
	}
	goTestEvent    struct{ Action, Package, Test, ImportPath, Output, FailedBuild string }
	goPkgSelection struct {
		topNames                 []string
		subByParent              map[string][]string
		selectedTops, unselected map[string]bool
	}
	pendingGoBatch struct {
		pkgs              []string
		names, unselected map[string]bool
		regexLen          int
	}
	goJSONStream struct {
		idle  *idleWatch
		plain *cappedOutput
		coll  *goTestCollector
		buf   []byte
	}
)

func runGoTestOption(ctx context.Context, absRepo, commandDir string, opt TestOption, opts Options, step, steps int, defArgv []string) (CommandResult, error) {
	modInfo := loadGoModuleInfo(absRepo, commandDir)
	batches, err := planGoTestBatches(absRepo, commandDir, opt)
	if err != nil {
		return failedTestOptionResult(defArgv, "go", err), err
	}
	if len(batches) == 0 {
		return skippedTestResult(opts, step, steps, defArgv, "go", "no affected tests"), nil
	}
	coll := newGoTestCollector(opt, modInfo)
	combined := CommandResult{Argv: buildGoBatchArgv(opt.Args, batches[0]), DefinitionArgv: slices.Clone(defArgv), DefinitionIndex: -1, Stage: "test"}
	if opts.Observe != nil {
		opts.Observe(Progress{Step: step, Steps: steps, Argv: combined.Argv})
	}
	var lastErr error
	allBatchesRan := true
	for _, batch := range batches {
		res, bErr := runOneGoBatch(ctx, commandDir, buildGoBatchArgv(opt.Args, batch), opts, coll)
		mergeGoBatchResult(&combined, res, opts.OutputLimit)
		if bErr != nil && lastErr == nil {
			lastErr = bErr
		}
		if res.stopped || (ctx != nil && ctx.Err() != nil) || coll.sawPreError {
			allBatchesRan = false
			break
		}
	}
	if combined.stopped || (ctx != nil && ctx.Err() != nil) {
		combined.Units = coll.unfinishedUnits()
	}
	rep, sawPreError, sawDone := coll.buildReport(allBatchesRan)
	lastErr, combined.TestReport = finalizeTestReport(ctx, opt, &rep, &combined, lastErr, sawPreError, sawDone), &rep
	return combined, lastErr
}

func buildGoBatchArgv(extraArgs []string, batch goTestBatch) []string {
	argv := append([]string{"go", "test", "-json", "-timeout=0"}, extraArgs...)
	if batch.runPattern != "" {
		argv = append(argv, "-run", batch.runPattern)
	}
	return append(argv, batch.pkgs...)
}

func runOneGoBatch(ctx context.Context, commandDir string, argv []string, opts Options, coll *goTestCollector) (CommandResult, error) {
	var stream *goJSONStream
	res, err := runCommandExec(ctx, commandDir, argv, opts, nil, CommandOptions{}, "", nil, func(idle *idleWatch, plain *cappedOutput) io.Writer {
		stream = &goJSONStream{idle: idle, plain: plain, coll: coll}
		return stream
	})
	if stream != nil {
		if len(stream.buf) > 0 {
			stream.consumeLine(stream.buf)
			stream.buf = nil
		}
		res.Stdout, res.StdoutTruncated = stream.plain.data, stream.plain.truncated
	}
	return res, err
}

func mergeGoBatchResult(dst *CommandResult, src CommandResult, limit int) {
	dst.Duration += src.Duration
	if dst.ExitCode == 0 && src.ExitCode != 0 {
		dst.ExitCode = src.ExitCode
	}
	dst.executionFailed, dst.stopped = dst.executionFailed || src.executionFailed, dst.stopped || src.stopped
	if len(src.Tail) > 0 {
		dst.Tail = src.Tail
	}
	dst.Stdout, dst.StdoutTruncated = appendCapped(dst.Stdout, src.Stdout, dst.StdoutTruncated || src.StdoutTruncated, limit)
	dst.Stderr, dst.StderrTruncated = appendCapped(dst.Stderr, src.Stderr, dst.StderrTruncated || src.StderrTruncated, limit)
}

func loadGoModuleInfo(absRepo, commandDir string) goModuleInfo {
	cmdRel, _ := filepath.Rel(absRepo, commandDir)
	info := goModuleInfo{cmdRelDir: cleanRepoRel(cmdRel)}
	for cur := commandDir; ; cur = filepath.Dir(cur) {
		if data, err := os.ReadFile(filepath.Join(cur, "go.mod")); err == nil {
			if mod := parseGoModPath(data); mod != "" {
				rel, _ := filepath.Rel(absRepo, cur)
				return goModuleInfo{modPath: mod, modRelDir: cleanRepoRel(rel), cmdRelDir: info.cmdRelDir}
			}
		}
		if strings.EqualFold(cur, absRepo) || filepath.Dir(cur) == cur {
			return info
		}
	}
}

func parseGoModPath(data []byte) string {
	for line := range strings.SplitSeq(string(data), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(strings.Split(line, "//")[0]), "module "); ok {
			if fields := strings.Fields(rest); len(fields) > 0 {
				if unq, err := strconv.Unquote(fields[0]); err == nil {
					return unq
				}
				return fields[0]
			}
		}
	}
	return ""
}

func cleanRepoRel(rel string) string {
	if clean := path.Clean(strings.ReplaceAll(rel, `\`, "/")); clean != "" && clean != "." {
		return strings.TrimPrefix(clean, "./")
	}
	return "."
}

func (m goModuleInfo) repoPkgForImport(importPath string) string {
	if m.modPath == "" || importPath == m.modPath {
		if m.modPath == "" {
			return importPath
		}
		return m.modRelDir
	}
	if rest, ok := strings.CutPrefix(importPath, m.modPath+"/"); ok {
		if m.modRelDir == "." || m.modRelDir == "" {
			return rest
		}
		return path.Join(m.modRelDir, rest)
	}
	return importPath
}

func planGoTestBatches(absRepo, commandDir string, opt TestOption) ([]goTestBatch, error) {
	if !opt.All {
		return planGoSelectedBatches(absRepo, commandDir, opt)
	}
	if len(opt.Include) == 0 && len(opt.Exclude) == 0 {
		return []goTestBatch{{pkgs: []string{"./..."}}}, nil
	}
	pkgs, err := walkGoAllPackages(commandDir, opt.Include, opt.Exclude)
	if err != nil || len(pkgs) == 0 {
		return nil, err
	}
	return []goTestBatch{{pkgs: pkgs}}, nil
}

func walkGoAllPackages(root string, include, exclude []string) ([]string, error) {
	seen := make(map[string]bool)
	err := filepath.WalkDir(root, func(full string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := entry.Name()
		if entry.IsDir() {
			if full != root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "vendor" || isRegularFile(filepath.Join(full, "go.mod"))) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || !strings.HasSuffix(name, ".go") {
			return nil
		}
		if rel, err := filepath.Rel(root, full); err != nil {
			return err
		} else if slash := filepath.ToSlash(rel); matchesGateFilters(slash, include, exclude) {
			if dir := path.Dir(slash); dir == "." {
				seen["."] = true
			} else {
				seen["./"+dir] = true
			}
		}
		return nil
	})
	return slices.Sorted(maps.Keys(seen)), err
}

func isRegularFile(p string) bool { info, err := os.Stat(p); return err == nil && !info.IsDir() }

func planGoSelectedBatches(absRepo, commandDir string, opt TestOption) ([]goTestBatch, error) {
	byPkg, err := groupGoCasesByPackage(absRepo, commandDir, opt.Cases)
	if err != nil {
		return nil, err
	}
	pkgs := slices.Sorted(maps.Keys(byPkg))
	for _, p := range pkgs {
		sel := byPkg[p]
		sort.Strings(sel.topNames)
		sel.topNames = slices.Compact(sel.topNames)
		pkgDir := commandDir
		if p != "." {
			pkgDir = filepath.Join(commandDir, filepath.FromSlash(strings.TrimPrefix(p, "./")))
		}
		sel.unselected = computeUnselectedGoTests(pkgDir, sel.selectedTops)
	}
	return append(packGoTopLevelBatches(pkgs, byPkg), packGoSubtestBatches(pkgs, byPkg)...), nil
}

func groupGoCasesByPackage(absRepo, commandDir string, cases []TestCase) (map[string]*goPkgSelection, error) {
	byPkg := make(map[string]*goPkgSelection)
	for _, tc := range cases {
		pkgArg, err := goPackageArgForCase(absRepo, commandDir, tc)
		if err != nil {
			return nil, err
		}
		sel := byPkg[pkgArg]
		if sel == nil {
			sel = &goPkgSelection{subByParent: make(map[string][]string), selectedTops: make(map[string]bool)}
			byPkg[pkgArg] = sel
		}
		name := tc.Name
		if name == "" {
			_, name, _ = strings.Cut(tc.ID, "::")
		}
		if name == "" {
			continue
		}
		if idx := strings.LastIndexByte(name, '/'); idx < 0 {
			sel.selectedTops[name], sel.topNames = true, append(sel.topNames, name)
		} else {
			sel.subByParent[name[:idx]] = append(sel.subByParent[name[:idx]], name[idx+1:])
		}
	}
	return byPkg, nil
}

func goPackageArgForCase(absRepo, commandDir string, tc TestCase) (string, error) {
	repoPkg := ""
	if before, _, ok := strings.Cut(tc.ID, "::"); ok && before != "" {
		repoPkg = cleanRepoRel(before)
	} else if tc.File != "" {
		repoPkg = cleanRepoRel(path.Dir(strings.ReplaceAll(tc.File, `\`, "/")))
	}
	absPkg := absRepo
	if repoPkg != "" && repoPkg != "." {
		absPkg = filepath.Join(absRepo, filepath.FromSlash(repoPkg))
	}
	rel, err := filepath.Rel(commandDir, absPkg)
	if err != nil {
		return "", fmt.Errorf("resolve go package for %q: %w", tc.ID, err)
	}
	if clean := cleanRepoRel(rel); clean != "." {
		return "./" + clean, nil
	}
	return ".", nil
}

func computeUnselectedGoTests(pkgDir string, selectedTops map[string]bool) map[string]bool {
	entries, err := os.ReadDir(pkgDir)
	if err != nil {
		return nil
	}
	fset, unselected := token.NewFileSet(), make(map[string]bool)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		if file, err := parser.ParseFile(fset, filepath.Join(pkgDir, entry.Name()), nil, 0); err == nil {
			for _, decl := range file.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name != nil && isGoTopLevelTestName(fn.Name.Name) && !selectedTops[fn.Name.Name] {
					unselected[fn.Name.Name] = true
				}
			}
		}
	}
	return unselected
}

func isGoTopLevelTestName(name string) bool {
	if name == "TestMain" {
		return false
	}
	for _, prefix := range []string{"Test", "Fuzz", "Example"} {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			r, _ := utf8.DecodeRuneInString(rest)
			return rest == "" || !unicode.IsLower(r)
		}
	}
	return false
}

func packGoTopLevelBatches(pkgs []string, byPkg map[string]*goPkgSelection) []goTestBatch {
	var groups []*pendingGoBatch
	var batches []goTestBatch
	for _, pkg := range pkgs {
		sel := byPkg[pkg]
		if len(sel.topNames) == 0 {
			continue
		}
		if chunks := splitAnchoredNames(sel.topNames, maxGoRunRegexBytes); len(chunks) > 1 {
			for _, chunk := range chunks {
				batches = append(batches, goTestBatch{pkgs: []string{pkg}, runPattern: joinAnchored(chunk, "|")})
			}
		} else if idx := slices.IndexFunc(groups, func(g *pendingGoBatch) bool { return canMergeGoBatch(g, sel) }); idx >= 0 {
			mergeIntoGoBatch(groups[idx], pkg, sel)
		} else {
			g := &pendingGoBatch{names: make(map[string]bool), unselected: make(map[string]bool)}
			mergeIntoGoBatch(g, pkg, sel)
			groups = append(groups, g)
		}
	}
	for _, g := range groups {
		batches = append(batches, goTestBatch{pkgs: g.pkgs, runPattern: joinAnchored(slices.Sorted(maps.Keys(g.names)), "|")})
	}
	return batches
}

func canMergeGoBatch(g *pendingGoBatch, sel *goPkgSelection) bool {
	for n := range g.names {
		if sel.unselected[n] {
			return false
		}
	}
	added := 0
	for _, n := range sel.topNames {
		if g.unselected[n] {
			return false
		}
		if !g.names[n] {
			if g.regexLen+added > 0 {
				added++
			}
			added += len(anchorGoSegment(n))
		}
	}
	return g.regexLen+added <= maxGoRunRegexBytes
}

func mergeIntoGoBatch(g *pendingGoBatch, pkg string, sel *goPkgSelection) {
	g.pkgs = append(g.pkgs, pkg)
	for _, n := range sel.topNames {
		if !g.names[n] {
			if len(g.names) > 0 {
				g.regexLen++
			}
			g.names[n], g.regexLen = true, g.regexLen+len(anchorGoSegment(n))
		}
	}
	maps.Copy(g.unselected, sel.unselected)
}

func packGoSubtestBatches(pkgs []string, byPkg map[string]*goPkgSelection) []goTestBatch {
	var batches []goTestBatch
	for _, pkg := range pkgs {
		sel := byPkg[pkg]
		for _, parent := range slices.Sorted(maps.Keys(sel.subByParent)) {
			if top, _, _ := strings.Cut(parent, "/"); slices.Contains(sel.topNames, top) {
				continue
			}
			leaves := slices.Clone(sel.subByParent[parent])
			sort.Strings(leaves)
			prefix := joinAnchored(strings.Split(parent, "/"), "/") + "/"
			for _, chunk := range splitAnchoredNames(slices.Compact(leaves), max(maxGoRunRegexBytes-len(prefix), 1)) {
				batches = append(batches, goTestBatch{pkgs: []string{pkg}, runPattern: prefix + joinAnchored(chunk, "|")})
			}
		}
	}
	return batches
}

func anchorGoSegment(seg string) string {
	return `^\Q` + strings.ReplaceAll(seg, `\E`, `\E\\E\Q`) + `\E$`
}

func joinAnchored(items []string, sep string) string {
	parts := make([]string, len(items))
	for i, s := range items {
		parts[i] = anchorGoSegment(s)
	}
	return strings.Join(parts, sep)
}

func splitAnchoredNames(names []string, budget int) [][]string {
	var chunks [][]string
	var cur []string
	curLen := 0
	for _, name := range names {
		itemLen := len(anchorGoSegment(name))
		extra := itemLen
		if len(cur) > 0 {
			extra++
		}
		if len(cur) > 0 && curLen+extra > budget {
			chunks, cur, curLen = append(chunks, cur), []string{name}, itemLen
		} else {
			cur, curLen = append(cur, name), curLen+extra
		}
	}
	if len(cur) > 0 {
		chunks = append(chunks, cur)
	}
	return chunks
}

type goTestCollector struct {
	mu                                                                          sync.Mutex
	opt                                                                         TestOption
	mod                                                                         goModuleInfo
	selectedMap                                                                 map[string]TestCase
	startedPkgs, donePkgs, pkgRanTest, pkgNoTests, failLinePkg, running, passed map[string]bool
	failedByPkg                                                                 map[string]map[string]bool
	testOut                                                                     map[string]map[string]*bytes.Buffer
	sawPreError                                                                 bool
}

func newGoTestCollector(opt TestOption, mod goModuleInfo) *goTestCollector {
	selMap := make(map[string]TestCase, len(opt.Cases))
	for _, tc := range opt.Cases {
		selMap[tc.ID] = tc
	}
	return &goTestCollector{
		opt: opt, mod: mod, selectedMap: selMap,
		startedPkgs: map[string]bool{}, donePkgs: map[string]bool{}, pkgRanTest: map[string]bool{},
		pkgNoTests: map[string]bool{}, failLinePkg: map[string]bool{}, running: map[string]bool{},
		passed: map[string]bool{}, failedByPkg: map[string]map[string]bool{}, testOut: map[string]map[string]*bytes.Buffer{},
	}
}

func (s *goJSONStream) Write(data []byte) (int, error) {
	s.idle.activity(data)
	s.buf = append(s.buf, data...)
	for idx := bytes.IndexByte(s.buf, '\n'); idx >= 0; idx = bytes.IndexByte(s.buf, '\n') {
		s.consumeLine(s.buf[:idx])
		s.buf = s.buf[idx+1:]
	}
	return len(data), nil
}

func (s *goJSONStream) consumeLine(raw []byte) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return
	}
	var ev goTestEvent
	if trimmed[0] != '{' || json.Unmarshal(trimmed, &ev) != nil || ev.Action == "" {
		_, _ = s.plain.Write(append(slices.Clone(raw), '\n'))
		return
	}
	if extra := s.coll.record(ev); ev.Output != "" || extra != "" {
		_, _ = s.plain.Write([]byte(ev.Output + extra))
	}
}

func (c *goTestCollector) record(ev goTestEvent) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.recordOutput(ev)
	switch ev.Action {
	case "build-fail":
		c.sawPreError = true
	case "start":
		if ev.Package != "" {
			c.startedPkgs[ev.Package] = true
		}
	case "run":
		if ev.Package != "" && ev.Test != "" {
			c.pkgRanTest[ev.Package], c.running[c.mod.repoPkgForImport(ev.Package)+"::"+ev.Test] = true, true
		}
	case "pass", "skip":
		c.recordPassOrSkip(ev)
	case "fail":
		return c.recordFail(ev)
	}
	return ""
}

func (c *goTestCollector) recordOutput(ev goTestEvent) {
	if ev.Output == "" || ev.Package == "" {
		return
	}
	if strings.HasPrefix(ev.Output, "FAIL\t") {
		c.failLinePkg[ev.Package] = true
	} else if ev.Test == "" && nonFailingPackageLine(ev.Output) && strings.HasSuffix(strings.TrimSpace(ev.Output), "[no tests to run]") {
		c.pkgNoTests[ev.Package] = true
	}
	if ev.Test != "" {
		c.appendTestOutput(ev.Package, ev.Test, ev.Output)
	}
}

func (c *goTestCollector) appendTestOutput(pkg, testName, text string) {
	if c.testOut[pkg] == nil {
		c.testOut[pkg] = make(map[string]*bytes.Buffer)
	}
	buf := c.testOut[pkg][testName]
	if buf == nil {
		buf = &bytes.Buffer{}
		c.testOut[pkg][testName] = buf
	}
	if remain := maxGoCaseOutputSize - buf.Len(); remain > 0 {
		buf.WriteString(text[:min(len(text), remain)])
	}
}

func (c *goTestCollector) recordPassOrSkip(ev goTestEvent) {
	if ev.Package == "" {
		return
	}
	if ev.Test == "" {
		if ev.Action == "skip" || c.pkgRanTest[ev.Package] || c.pkgNoTests[ev.Package] {
			c.donePkgs[ev.Package] = true
		}
		return
	}
	id := c.mod.repoPkgForImport(ev.Package) + "::" + ev.Test
	c.pkgRanTest[ev.Package] = true
	delete(c.running, id)
	if (c.opt.All && !strings.Contains(ev.Test, "/")) || (!c.opt.All && c.selectedMap[id].ID != "") {
		c.passed[id] = true
	}
}

func (c *goTestCollector) recordFail(ev goTestEvent) string {
	if ev.Package == "" {
		return ""
	}
	if ev.Test != "" {
		c.pkgRanTest[ev.Package] = true
		delete(c.running, c.mod.repoPkgForImport(ev.Package)+"::"+ev.Test)
		if c.failedByPkg[ev.Package] == nil {
			c.failedByPkg[ev.Package] = make(map[string]bool)
		}
		c.failedByPkg[ev.Package][ev.Test] = true
		return ""
	}
	c.donePkgs[ev.Package] = true
	if ev.FailedBuild == "" && len(c.failedByPkg[ev.Package]) > 0 {
		return ""
	}
	c.sawPreError = true
	if c.failLinePkg[ev.Package] {
		return ""
	}
	c.failLinePkg[ev.Package] = true
	if ev.FailedBuild != "" {
		return fmt.Sprintf("FAIL\t%s [build failed]\n", ev.Package)
	}
	return fmt.Sprintf("FAIL\t%s\n", ev.Package)
}

func (c *goTestCollector) unfinishedUnits() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Sorted(maps.Keys(c.running))
}

func (c *goTestCollector) buildReport(allBatchesRan bool) (TestReport, bool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	rep := TestReport{Runner: "go", Passed: slices.Sorted(maps.Keys(c.passed))}
	if !c.opt.All {
		rep.Selected = selectedIDs(c.opt.Cases)
	}
	for _, pkg := range slices.Sorted(maps.Keys(c.failedByPkg)) {
		c.appendLeafFailures(pkg, &rep)
	}
	allPkgsDone := allBatchesRan && len(c.running) == 0 && !slices.ContainsFunc(slices.Collect(maps.Keys(c.startedPkgs)), func(p string) bool { return !c.donePkgs[p] })
	return rep, c.sawPreError, allPkgsDone
}

func (c *goTestCollector) appendLeafFailures(pkg string, rep *TestReport) {
	names, repoPkg := slices.Sorted(maps.Keys(c.failedByPkg[pkg])), c.mod.repoPkgForImport(pkg)
	for _, name := range names {
		if i, _ := slices.BinarySearch(names, name+"/"); i < len(names) && strings.HasPrefix(names[i], name+"/") {
			continue
		}
		id, file := c.resolveGoFailureTarget(repoPkg, name)
		excerpt := ""
		if buf := c.testOut[pkg][name]; buf != nil {
			excerpt = formatFailureExcerpt(strings.Split(buf.String(), "\n"))
		}
		rep.Failed = append(rep.Failed, TestFailure{ID: id, File: file, Package: pkg, Test: name, Excerpt: excerpt})
	}
}

func (c *goTestCollector) resolveGoFailureTarget(repoPkg, testName string) (string, string) {
	for cur := testName; !c.opt.All && cur != ""; {
		if tc, ok := c.selectedMap[repoPkg+"::"+cur]; ok {
			return tc.ID, tc.File
		}
		if idx := strings.LastIndexByte(cur, '/'); idx >= 0 {
			cur = cur[:idx]
		} else {
			break
		}
	}
	top, _, _ := strings.Cut(testName, "/")
	return repoPkg + "::" + top, ""
}
