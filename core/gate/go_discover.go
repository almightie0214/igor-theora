package gate

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/doc"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// GoFileExecutableTests returns the set of top-level Go test, fuzz, and executable example function
// names in relFile under root that `go test` with args and env (including GOFLAGS, -race, -run, and
// -skip) will actually execute on this host. Files excluded by build constraints or absent on disk
// return an empty non-nil map and nil error; malformed build constraints, syntax errors, and invalid
// -run/-skip regexes return a non-nil error so callers do not silently drop broken test files.
func GoFileExecutableTests(root, relFile string, args []string, env map[string]string) (map[string]bool, error) {
	if root == "" || relFile == "" {
		return map[string]bool{}, nil
	}
	absFile := filepath.Join(root, filepath.FromSlash(relFile))
	found, err := executableGoTestsInFile(absFile, goBuildContext(args, env))
	if err != nil {
		return nil, err
	}
	filter, err := compileGoTestFilter(args, env)
	if err != nil {
		return nil, err
	}
	return filterGoTestNames(found, filter, true), nil
}

type goBuildFlags struct {
	tags              []string
	hasTags           bool
	race, msan, asan  bool
	runVals, skipVals []string
}

func goBuildContext(args []string, env map[string]string) build.Context {
	ctxt := build.Default
	if v := env["GOOS"]; v != "" {
		ctxt.GOOS = v
	}
	if v := env["GOARCH"]; v != "" {
		ctxt.GOARCH = v
	}
	if v, ok := env["CGO_ENABLED"]; ok {
		ctxt.CgoEnabled = v == "1"
	}
	flags := parseEffectiveGoFlags(args, env)
	if flags.hasTags {
		ctxt.BuildTags = slices.Clone(flags.tags)
	}
	for _, pair := range []struct {
		on  bool
		tag string
	}{{flags.race, "race"}, {flags.msan, "msan"}, {flags.asan, "asan"}} {
		if pair.on {
			ctxt.CgoEnabled = true
			if !slices.Contains(ctxt.BuildTags, pair.tag) {
				ctxt.BuildTags = append(ctxt.BuildTags, pair.tag)
			}
		}
	}
	return ctxt
}

func parseEffectiveGoFlags(args []string, env map[string]string) goBuildFlags {
	var out goBuildFlags
	raw, ok := env["GOFLAGS"]
	if !ok {
		raw, ok = os.LookupEnv("GOFLAGS")
	}
	if ok && raw != "" {
		applyGoFlagTokens(&out, splitGoFlags(raw), false)
	}
	applyGoFlagTokens(&out, args, true)
	return out
}

func splitGoFlags(raw string) []string {
	var tokens []string
	var cur strings.Builder
	var quote byte
	inTok := false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote, inTok = ch, true
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			if inTok {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inTok = false
			}
			continue
		}
		cur.WriteByte(ch)
		inTok = true
	}
	if inTok {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func applyGoFlagTokens(out *goBuildFlags, tokens []string, allowSeparateValue bool) {
	for i := 0; i < len(tokens); i++ {
		arg := tokens[i]
		if arg == "--" {
			break
		}
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		name, val, hasEq := splitGoFlag(arg)
		switch name {
		case "tags":
			if val, ok := takeGoFlagValue(tokens, &i, val, hasEq, allowSeparateValue); ok {
				out.hasTags = true
				out.tags = strings.FieldsFunc(val, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
			}
		case "race":
			out.race = parseGoBoolFlag(val, hasEq)
		case "msan":
			out.msan = parseGoBoolFlag(val, hasEq)
		case "asan":
			out.asan = parseGoBoolFlag(val, hasEq)
		case "run":
			if val, ok := takeGoFlagValue(tokens, &i, val, hasEq, allowSeparateValue); ok {
				out.runVals = append(out.runVals, val)
			}
		case "skip":
			if val, ok := takeGoFlagValue(tokens, &i, val, hasEq, allowSeparateValue); ok {
				out.skipVals = append(out.skipVals, val)
			}
		}
	}
}

func splitGoFlag(arg string) (name, val string, hasEq bool) {
	trimmed := strings.TrimPrefix(strings.TrimPrefix(arg, "--"), "-")
	trimmed = strings.TrimPrefix(trimmed, "test.")
	if n, v, ok := strings.Cut(trimmed, "="); ok {
		return n, v, true
	}
	return trimmed, "", false
}

func takeGoFlagValue(tokens []string, idx *int, val string, hasEq, allowSeparate bool) (string, bool) {
	if hasEq {
		return val, true
	}
	if allowSeparate && *idx+1 < len(tokens) {
		*idx++
		return tokens[*idx], true
	}
	return "", false
}

func parseGoBoolFlag(val string, hasEq bool) bool {
	if !hasEq {
		return true
	}
	b, err := strconv.ParseBool(val)
	return err == nil && b
}

func executableGoTestsInFile(absFile string, ctxt build.Context) (map[string]bool, error) {
	info, err := os.Stat(absFile)
	if err != nil || info.IsDir() {
		if os.IsNotExist(err) || (err == nil && info.IsDir()) {
			return map[string]bool{}, nil
		}
		return nil, err
	}
	matched, err := ctxt.MatchFile(filepath.Dir(absFile), filepath.Base(absFile))
	if err != nil {
		return nil, err
	}
	if !matched {
		return map[string]bool{}, nil
	}
	file, err := parser.ParseFile(token.NewFileSet(), absFile, nil, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	return extractExecutableGoTests(file), nil
}

func extractExecutableGoTests(file *ast.File) map[string]bool {
	found := make(map[string]bool)
	execExamples := make(map[string]bool)
	for _, ex := range doc.Examples(file) {
		if ex.Output != "" || ex.EmptyOutput {
			execExamples["Example"+ex.Name] = true
		}
	}
	testingAliases, testingDot := goTestingImportAliases(file)
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name == nil || fn.Type == nil {
			continue
		}
		name := fn.Name.Name
		if isExecutableGoTestFunc(name, fn.Type, testingAliases, testingDot, execExamples) {
			found[name] = true
		}
	}
	return found
}

func goTestingImportAliases(file *ast.File) (map[string]bool, bool) {
	aliases := make(map[string]bool)
	dot := false
	for _, spec := range file.Imports {
		impPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil || impPath != "testing" {
			continue
		}
		if spec.Name == nil {
			aliases["testing"] = true
		} else if spec.Name.Name == "." {
			dot = true
		} else if spec.Name.Name != "_" {
			aliases[spec.Name.Name] = true
		}
	}
	return aliases, dot
}

func isExecutableGoTestFunc(name string, ft *ast.FuncType, aliases map[string]bool, dot bool, execExamples map[string]bool) bool {
	if name == "TestMain" || ft.Results.NumFields() != 0 {
		return false
	}
	if isGoTestNamePrefix(name, "Test") {
		return hasGoTestingParam(ft.Params, "T", aliases, dot)
	}
	if isGoTestNamePrefix(name, "Fuzz") {
		return hasGoTestingParam(ft.Params, "F", aliases, dot)
	}
	return execExamples[name] && ft.Params.NumFields() == 0
}

func isGoTestNamePrefix(name, prefix string) bool {
	rest, ok := strings.CutPrefix(name, prefix)
	if !ok {
		return false
	}
	if rest == "" {
		return true
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return !unicode.IsLower(r)
}

func hasGoTestingParam(params *ast.FieldList, typeName string, aliases map[string]bool, dot bool) bool {
	if params == nil || params.NumFields() != 1 {
		return false
	}
	star, ok := ast.Unparen(params.List[0].Type).(*ast.StarExpr)
	if !ok {
		return false
	}
	switch x := ast.Unparen(star.X).(type) {
	case *ast.SelectorExpr:
		id, ok := ast.Unparen(x.X).(*ast.Ident)
		return ok && x.Sel.Name == typeName && aliases[id.Name]
	case *ast.Ident:
		return dot && x.Name == typeName
	default:
		return false
	}
}

func executableGoTestsInDir(pkgDir string, ctxt build.Context) map[string]bool {
	entries, err := os.ReadDir(pkgDir)
	if err != nil {
		return nil
	}
	out := make(map[string]bool)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		if found, err := executableGoTestsInFile(filepath.Join(pkgDir, entry.Name()), ctxt); err == nil {
			maps.Copy(out, found)
		}
	}
	return out
}

func computeUnselectedGoTests(pkgDir string, selectedTops map[string]bool, ctxt build.Context, filter goTestFilter) map[string]bool {
	unselected := make(map[string]bool)
	for name := range filterGoTestNames(executableGoTestsInDir(pkgDir, ctxt), filter, false) {
		if !selectedTops[name] {
			unselected[name] = true
		}
	}
	return unselected
}

func discoverGoAllExpectedIDs(absRepo, commandDir string, batches []goTestBatch, opt TestOption, env map[string]string) []string {
	if !opt.All {
		return nil
	}
	pkgs, err := resolveGoAllBatchPackages(commandDir, batches)
	if err != nil || len(pkgs) == 0 {
		return nil
	}
	ctxt := goBuildContext(opt.Args, env)
	filter, err := compileGoTestFilter(opt.Args, env)
	if err != nil {
		return nil
	}
	var ids []string
	for _, pkgArg := range pkgs {
		pkgDir := commandDir
		if pkgArg != "." {
			pkgDir = filepath.Join(commandDir, filepath.FromSlash(strings.TrimPrefix(pkgArg, "./")))
		}
		rel, rErr := filepath.Rel(absRepo, pkgDir)
		if rErr != nil {
			continue
		}
		repoPkg := cleanRepoRel(rel)
		for name := range filterGoTestNames(executableGoTestsInDir(pkgDir, ctxt), filter, true) {
			ids = append(ids, repoPkg+"::"+name)
		}
	}
	sort.Strings(ids)
	return slices.Compact(ids)
}

func resolveGoAllBatchPackages(commandDir string, batches []goTestBatch) ([]string, error) {
	seen := make(map[string]bool)
	for _, b := range batches {
		for _, pkg := range b.pkgs {
			if pkg == "./..." {
				walked, err := walkGoAllPackages(commandDir, nil, nil)
				if err != nil {
					return nil, err
				}
				for _, w := range walked {
					seen[w] = true
				}
				continue
			}
			seen[pkg] = true
		}
	}
	return slices.Sorted(maps.Keys(seen)), nil
}

type (
	goSimpleMatch      []*regexp.Regexp
	goAlternationMatch []goSimpleMatch
	goTestFilter       struct {
		run  goAlternationMatch
		skip goAlternationMatch
	}
)

func (m goSimpleMatch) matches(elem []string) (ok, partial bool) {
	for i, s := range elem {
		if i >= len(m) {
			break
		}
		if !m[i].MatchString(s) {
			return false, false
		}
	}
	return true, len(elem) < len(m)
}

func (m goAlternationMatch) matches(elem []string) (ok, partial bool) {
	for _, alt := range m {
		if ok, partial = alt.matches(elem); ok {
			return ok, partial
		}
	}
	return false, false
}

func (f goTestFilter) allows(name string, applyRun bool) bool {
	elem := strings.Split(rewriteGoTestName(name), "/")
	if applyRun && len(f.run) > 0 {
		if ok, _ := f.run.matches(elem); !ok {
			return false
		}
	}
	if len(f.skip) > 0 {
		if skip, partial := f.skip.matches(elem); skip && !partial {
			return false
		}
	}
	return true
}

func filterGoTestNames(found map[string]bool, filter goTestFilter, applyRun bool) map[string]bool {
	if (!applyRun || len(filter.run) == 0) && len(filter.skip) == 0 {
		return found
	}
	out := make(map[string]bool, len(found))
	for name := range found {
		if filter.allows(name, applyRun) {
			out[name] = true
		}
	}
	return out
}

func compileGoTestFilter(args []string, env map[string]string) (goTestFilter, error) {
	flags := parseEffectiveGoFlags(args, env)
	var out goTestFilter
	var err error
	if len(flags.runVals) > 0 {
		pat := flags.runVals[len(flags.runVals)-1]
		if out.run, err = compileGoFlagAlternation(pat); err != nil {
			return goTestFilter{}, fmt.Errorf("invalid go test -run regexp %q: %w", pat, err)
		}
	}
	if len(flags.skipVals) > 0 {
		pat := flags.skipVals[len(flags.skipVals)-1]
		if out.skip, err = compileGoFlagAlternation(pat); err != nil {
			return goTestFilter{}, fmt.Errorf("invalid go test -skip regexp %q: %w", pat, err)
		}
	}
	return out, nil
}

func compileGoFlagAlternation(pat string) (goAlternationMatch, error) {
	if pat == "" {
		return nil, nil
	}
	alts := splitGoTestRegexp(pat)
	out := make(goAlternationMatch, len(alts))
	for i, parts := range alts {
		sm := make(goSimpleMatch, len(parts))
		for j, raw := range parts {
			re, err := regexp.Compile(rewriteGoTestName(raw))
			if err != nil {
				return nil, err
			}
			sm[j] = re
		}
		out[i] = sm
	}
	return out, nil
}

// splitGoTestRegexp mirrors Go stdlib testing.splitRegexp: top-level '|' splits alternations and
// top-level '/' splits subtest segments, respecting escapes, '[...]' character classes, and '(...)'.
func splitGoTestRegexp(s string) [][]string {
	var alts [][]string
	var cur []string
	cs, cp := 0, 0
	for i := 0; i < len(s); {
		ch := s[i]
		if ch == '\\' {
			i += 2
			continue
		}
		if updateGoRegexpDepth(ch, &cs, &cp) {
			i++
			continue
		}
		if cs == 0 && cp == 0 && (ch == '/' || ch == '|') {
			cur, s, i = append(cur, s[:i]), s[i+1:], 0
			if ch == '|' {
				alts, cur = append(alts, cur), nil
			}
			continue
		}
		i++
	}
	return append(alts, append(cur, s))
}

func updateGoRegexpDepth(ch byte, cs, cp *int) bool {
	switch ch {
	case '[':
		*cs++
	case ']':
		if *cs--; *cs < 0 {
			*cs = 0
		}
	case '(':
		if *cs == 0 {
			*cp++
		}
	case ')':
		if *cs == 0 {
			*cp--
		}
	default:
		return false
	}
	return true
}

func rewriteGoTestName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			b.WriteByte('_')
		case !strconv.IsPrint(r):
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
