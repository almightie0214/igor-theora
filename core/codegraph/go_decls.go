package codegraph

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/build"
	"go/printer"
	"go/scanner"
	"go/token"
	"go/types"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type parsedGoFile struct {
	sf        sourceFile
	astFile   *ast.File
	pkgName   string
	isTest    bool
	parseErr  bool
	matchHost bool
}

type goDeclItem struct {
	decl         Decl
	nodes        []ast.Node
	isInitEffect bool
}

type goFileDecls struct {
	items        []goDeclItem
	stringRefs   map[string][]DeclID
	filePatterns map[DeclID][]string
	varOrder     []DeclID
}

func matchesBuildContext(sf sourceFile) bool {
	ctx := build.Default
	ctx.OpenFile = func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(sf.Bytes)), nil }
	ok, err := ctx.MatchFile(path.Dir(sf.RelPath), path.Base(sf.RelPath))
	return err == nil && ok
}

func firstValidPkgName(groups ...[]parsedGoFile) string {
	for _, g := range groups {
		for _, pf := range g {
			if !pf.parseErr && pf.pkgName != "" {
				return pf.pkgName
			}
		}
	}
	return ""
}

func splitTestFiles(tests []parsedGoFile, mainPkgName string) (internal, external []parsedGoFile) {
	for _, pf := range tests {
		if !pf.parseErr && strings.HasSuffix(pf.pkgName, "_test") && pf.pkgName != mainPkgName {
			external = append(external, pf)
		} else {
			internal = append(internal, pf)
		}
	}
	return internal, external
}

func partitionSubPkgFiles(files []parsedGoFile) (primary, fallback, syntaxErr []parsedGoFile) {
	hasHostMatch := slices.ContainsFunc(files, func(pf parsedGoFile) bool { return !pf.parseErr && pf.matchHost })
	for _, pf := range files {
		if pf.parseErr {
			syntaxErr = append(syntaxErr, pf)
		} else if !hasHostMatch || pf.matchHost {
			primary = append(primary, pf)
		} else {
			fallback = append(fallback, pf)
		}
	}
	return primary, fallback, syntaxErr
}

func extractASTs(files []parsedGoFile) []*ast.File {
	asts := make([]*ast.File, len(files))
	for i, pf := range files {
		asts[i] = pf.astFile
	}
	return asts
}

func newGoDecl(id DeclID, file string, kind DeclKind, name, bodyHash, sigHash string) Decl {
	return Decl{ID: id, File: file, Language: "go", Kind: kind, Name: name, BodyHash: bodyHash, SigHash: sigHash}
}

func extractGoFileDecls(pkgDir string, pf parsedGoFile, info *types.Info) goFileDecls {
	out := goFileDecls{stringRefs: make(map[string][]DeclID), filePatterns: make(map[DeclID][]string)}
	initCount, blankVarCount := 0, 0
	var testIDs, allIDs []DeclID
	for _, decl := range pf.astFile.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			extractFuncDeclItem(pf, d, &initCount, &out, &testIDs, &allIDs)
		case *ast.GenDecl:
			extractGenDeclItems(pkgDir, pf, d, info, &blankVarCount, &out, &allIDs)
		}
	}
	extractGoFileInit(pf, &out, &allIDs)
	if pf.isTest {
		applyFileLevelReads(pf.astFile, testIDs, allIDs, out.filePatterns)
	}
	return out
}

func extractGoFileInit(pf parsedGoFile, out *goFileDecls, allIDs *[]DeclID) {
	var entries []string
	for _, spec := range pf.astFile.Imports {
		if p, err := strconv.Unquote(spec.Path.Value); err == nil && p != "" {
			alias := ""
			if spec.Name != nil {
				alias = spec.Name.Name
			}
			entries = append(entries, "imp:"+alias+":"+p)
		}
	}
	slices.Sort(entries)
	if len(out.varOrder) >= 2 {
		for _, id := range out.varOrder {
			entries = append(entries, "var:"+string(id))
		}
	}
	if len(entries) == 0 {
		return
	}
	h := sha256Hex([]byte(strings.Join(entries, "\n")))
	d := newGoDecl(DeclID(pf.sf.RelPath+"#init:file"), pf.sf.RelPath, DeclInit, "file", h, h)
	out.items = append(out.items, goDeclItem{decl: d, isInitEffect: true})
	*allIDs = append(*allIDs, d.ID)
}

func extractFuncDeclItem(pf parsedGoFile, fn *ast.FuncDecl, initCount *int, out *goFileDecls, testIDs, allIDs *[]DeclID) {
	item, ok := buildFuncDeclItem(pf, fn, initCount)
	if !ok {
		return
	}
	comments := collectScopedComments(pf.astFile, fn.Doc, fn.Pos(), fn.End())
	item.decl.DynamicTargets = parseCallsDirectives(comments)
	out.items = append(out.items, item)
	*allIDs = append(*allIDs, item.decl.ID)
	if item.decl.Kind == DeclTest {
		*testIDs = append(*testIDs, item.decl.ID)
	}
	if pf.isTest {
		if reads := parseReadsDirectives(comments); len(reads) > 0 {
			out.filePatterns[item.decl.ID] = appendOrderedPatterns(out.filePatterns[item.decl.ID], reads)
		}
	}
	collectNodeStringRefs(fn, item.decl.ID, out.stringRefs)
}

func buildFuncDeclItem(pf parsedGoFile, fn *ast.FuncDecl, initCount *int) (goDeclItem, bool) {
	name := fn.Name.Name
	if name == "_" {
		return goDeclItem{}, false
	}
	sigHash, bodyHash := hashGoNode(fn.Type), hashGoNode(fn)
	if fn.Recv == nil && name == "init" {
		*initCount++
		qual := "init"
		if *initCount > 1 {
			qual = fmt.Sprintf("init.%d", *initCount)
		}
		d := newGoDecl(DeclID(pf.sf.RelPath+"#init:"+qual), pf.sf.RelPath, DeclInit, "init", bodyHash, sigHash)
		return goDeclItem{decl: d, nodes: []ast.Node{fn}, isInitEffect: true}, true
	}
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		recv := extractReceiverTypeName(fn.Recv)
		d := newGoDecl(DeclID(fmt.Sprintf("%s#method:%s.%s", pf.sf.RelPath, recv, name)), pf.sf.RelPath, DeclMethod, name, bodyHash, sigHash)
		d.Receiver = recv
		return goDeclItem{decl: d, nodes: []ast.Node{fn}}, true
	}
	if pf.isTest && isGoTestFunc(fn) {
		d := newGoDecl(DeclID(pf.sf.RelPath+"#test:"+name), pf.sf.RelPath, DeclTest, name, bodyHash, sigHash)
		d.Runner, d.TestCase = "go", name
		return goDeclItem{decl: d, nodes: []ast.Node{fn}}, true
	}
	d := newGoDecl(DeclID(pf.sf.RelPath+"#func:"+name), pf.sf.RelPath, DeclFunc, name, bodyHash, sigHash)
	return goDeclItem{decl: d, nodes: []ast.Node{fn}}, true
}

func extractGenDeclItems(pkgDir string, pf parsedGoFile, gd *ast.GenDecl, info *types.Info, blankVarCount *int, out *goFileDecls, allIDs *[]DeclID) {
	if gd.Tok == token.IMPORT {
		return
	}
	var prevConstType ast.Expr
	var prevConstVals []ast.Expr
	for _, spec := range gd.Specs {
		switch s := spec.(type) {
		case *ast.TypeSpec:
			extractTypeSpecItem(pf, gd, s, info, out, allIDs)
		case *ast.ValueSpec:
			effType, effVals := resolveEffectiveValueSpec(gd.Tok, s, &prevConstType, &prevConstVals)
			extractValueSpecItems(pkgDir, pf, gd, s, effType, effVals, info, blankVarCount, out, allIDs)
		}
	}
}

func resolveEffectiveValueSpec(tok token.Token, vs *ast.ValueSpec, prevType *ast.Expr, prevVals *[]ast.Expr) (ast.Expr, []ast.Expr) {
	if tok != token.CONST || len(vs.Values) > 0 {
		if tok == token.CONST {
			*prevType, *prevVals = vs.Type, vs.Values
		}
		return vs.Type, vs.Values
	}
	return *prevType, *prevVals
}

func extractTypeSpecItem(pf parsedGoFile, gd *ast.GenDecl, ts *ast.TypeSpec, info *types.Info, out *goFileDecls, allIDs *[]DeclID) {
	if ts.Name == nil || ts.Name.Name == "_" {
		return
	}
	sigHash := hashGoNode(ts)
	bodyHash := sigHash
	if isPureGoInterface(ts, info) {
		bodyHash = ""
	}
	d := newGoDecl(DeclID(pf.sf.RelPath+"#type:"+ts.Name.Name), pf.sf.RelPath, DeclType, ts.Name.Name, bodyHash, sigHash)
	d.DynamicTargets = parseCallsDirectives(collectScopedComments(pf.astFile, specDocComment(gd, ts.Doc), ts.Pos(), ts.End()))
	out.items = append(out.items, goDeclItem{decl: d, nodes: []ast.Node{ts}})
	*allIDs = append(*allIDs, d.ID)
}

func isPureGoInterface(ts *ast.TypeSpec, info *types.Info) bool {
	if info != nil {
		if obj := info.Defs[ts.Name]; obj != nil && obj.Type() != nil {
			return types.IsInterface(obj.Type())
		}
	}
	_, ok := ast.Unparen(ts.Type).(*ast.InterfaceType)
	return ok
}

func extractValueSpecItems(pkgDir string, pf parsedGoFile, gd *ast.GenDecl, vs *ast.ValueSpec, effType ast.Expr, effVals []ast.Expr, info *types.Info, blankVarCount *int, out *goFileDecls, allIDs *[]DeclID) {
	doc := specDocComment(gd, vs.Doc)
	embedSpecs, embedPatterns := extractEmbedDirectives(pkgDir, doc)
	calls := parseCallsDirectives(collectScopedComments(pf.astFile, doc, vs.Pos(), vs.End()))
	for i, ident := range vs.Names {
		valExpr, multiSlot := valueExprForIndex(i, len(vs.Names), effVals)
		impure := gd.Tok == token.VAR && exprHasInitSideEffect(valExpr, info)
		nodes := valueEntryNodes(effType, valExpr)
		if ident.Name == "_" {
			appendBlankInitVar(pf, effType, valExpr, multiSlot, nodes, impure, calls, blankVarCount, out, allIDs)
			continue
		}
		var obj types.Object
		if info != nil {
			obj = info.Defs[ident]
		}
		d := newGoDecl(DeclID(pf.sf.RelPath+"#var:"+ident.Name), pf.sf.RelPath, DeclVar, ident.Name, hashValueSpecEntry(ident.Name, effType, valExpr, multiSlot, obj, embedSpecs), hashValueSpecSig(ident.Name, effType, obj))
		d.DynamicTargets = calls
		out.items = append(out.items, goDeclItem{decl: d, nodes: nodes, isInitEffect: impure})
		*allIDs = append(*allIDs, d.ID)
		if gd.Tok == token.VAR && valExpr != nil {
			out.varOrder = append(out.varOrder, d.ID)
		}
		if len(embedPatterns) > 0 {
			out.filePatterns[d.ID] = appendOrderedPatterns(out.filePatterns[d.ID], embedPatterns)
		}
		collectNodeStringRefs(valExpr, d.ID, out.stringRefs)
	}
}

func valueExprForIndex(i, nameCount int, vals []ast.Expr) (ast.Expr, int) {
	if i < len(vals) {
		return vals[i], -1
	}
	if len(vals) == 1 && nameCount > 1 {
		return vals[0], i
	}
	return nil, -1
}

func valueEntryNodes(typ, val ast.Expr) []ast.Node {
	var nodes []ast.Node
	for _, e := range []ast.Expr{typ, val} {
		if e != nil {
			nodes = append(nodes, e)
		}
	}
	return nodes
}

func appendBlankInitVar(pf parsedGoFile, effType, valExpr ast.Expr, multiSlot int, nodes []ast.Node, impure bool, calls []string, blankVarCount *int, out *goFileDecls, allIDs *[]DeclID) {
	if !impure {
		return
	}
	*blankVarCount++
	id := DeclID(fmt.Sprintf("%s#init:var.%d", pf.sf.RelPath, *blankVarCount))
	h := hashValueSpecEntry("_", effType, valExpr, multiSlot, nil, nil)
	d := newGoDecl(id, pf.sf.RelPath, DeclInit, "_", h, h)
	d.DynamicTargets = calls
	out.items = append(out.items, goDeclItem{decl: d, nodes: nodes, isInitEffect: true})
	out.varOrder = append(out.varOrder, id)
	*allIDs = append(*allIDs, id)
	collectNodeStringRefs(valExpr, id, out.stringRefs)
}

func hashValueSpecEntry(name string, typ, val ast.Expr, multiSlot int, obj types.Object, embeds []string) string {
	parts := [][]byte{[]byte(name)}
	if typ != nil {
		parts = append(parts, []byte(hashGoNode(typ)))
	}
	if val != nil {
		parts = append(parts, []byte(hashGoNode(val)))
	}
	if multiSlot >= 0 {
		parts = append(parts, []byte(fmt.Sprintf("slot:%d", multiSlot)))
	}
	if c, ok := obj.(*types.Const); ok && c.Val() != nil {
		parts = append(parts, []byte("const:"+c.Val().ExactString()))
	}
	for _, pat := range embeds {
		parts = append(parts, []byte("embed:"+pat))
	}
	return sha256Hex(parts...)
}

func hashValueSpecSig(name string, typ ast.Expr, obj types.Object) string {
	if typ != nil {
		return sha256Hex([]byte(name), []byte(hashGoNode(typ)))
	}
	if obj != nil && obj.Type() != nil {
		return sha256Hex([]byte(name), []byte(normalizeGoType(obj.Type())))
	}
	return sha256Hex([]byte(name))
}

func specDocComment(gd *ast.GenDecl, specDoc *ast.CommentGroup) *ast.CommentGroup {
	if specDoc == nil && len(gd.Specs) == 1 {
		return gd.Doc
	}
	return specDoc
}

func exprHasInitSideEffect(expr ast.Expr, info *types.Info) bool {
	if expr == nil {
		return false
	}
	impure := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if impure || n == nil {
			return false
		}
		switch node := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.UnaryExpr:
			if node.Op == token.ARROW {
				impure = true
				return false
			}
		case *ast.CallExpr:
			if isSideEffectCall(node, info) {
				impure = true
				return false
			}
		}
		return true
	})
	return impure
}

func isSideEffectCall(call *ast.CallExpr, info *types.Info) bool {
	if info == nil {
		return true
	}
	if tv, ok := info.Types[call.Fun]; ok && tv.IsType() {
		return false
	}
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
		if b, ok := info.Uses[id].(*types.Builtin); ok {
			switch b.Name() {
			case "len", "cap", "new", "make", "complex", "real", "imag", "min", "max":
				return false
			}
		}
	}
	return true
}

func isGoTestFunc(fn *ast.FuncDecl) bool {
	if fn.Recv != nil || fn.Name == nil || fn.Type == nil || fn.Name.Name == "TestMain" {
		return false
	}
	name := fn.Name.Name
	if isGoTestPrefix(name, "Test") {
		return fn.Type.Results.NumFields() == 0 && hasSingleTestingParam(fn.Type.Params, "T")
	}
	if isGoTestPrefix(name, "Fuzz") {
		return fn.Type.Results.NumFields() == 0 && hasSingleTestingParam(fn.Type.Params, "F")
	}
	return isGoTestPrefix(name, "Example") && fn.Type.Params.NumFields() == 0 && fn.Type.Results.NumFields() == 0
}

func isGoTestSig(name string, sig *types.Signature) bool {
	if sig == nil || name == "TestMain" || (sig.Results() != nil && sig.Results().Len() > 0) {
		return false
	}
	params := sig.Params()
	if isGoTestPrefix(name, "Example") {
		return params == nil || params.Len() == 0
	}
	if params == nil || params.Len() != 1 {
		return false
	}
	named := unwrapNamedType(params.At(0).Type())
	if named == nil || named.Obj() == nil {
		return false
	}
	return (isGoTestPrefix(name, "Test") && named.Obj().Name() == "T") || (isGoTestPrefix(name, "Fuzz") && named.Obj().Name() == "F")
}

func isGoTestPrefix(name, prefix string) bool {
	if !strings.HasPrefix(name, prefix) {
		return false
	}
	if len(name) == len(prefix) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(name[len(prefix):])
	return !unicode.IsLower(r)
}

func hasSingleTestingParam(params *ast.FieldList, typeName string) bool {
	if params == nil || params.NumFields() != 1 {
		return false
	}
	star, ok := ast.Unparen(params.List[0].Type).(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := ast.Unparen(star.X).(*ast.SelectorExpr)
	return ok && sel.Sel.Name == typeName
}

func extractReceiverTypeName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	expr := ast.Unparen(recv.List[0].Type)
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = ast.Unparen(star.X)
	}
	switch t := expr.(type) {
	case *ast.IndexExpr:
		expr = t.X
	case *ast.IndexListExpr:
		expr = t.X
	}
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// hashGoNode prints an AST node with an empty FileSet (discarding original whitespace/lines)
// and hashes its comment-free token stream via go/scanner.
func hashGoNode(node any) string {
	if node == nil {
		return ""
	}
	var buf bytes.Buffer
	if err := printer.Fprint(&buf, token.NewFileSet(), node); err != nil {
		return ""
	}
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), buf.Len())
	var s scanner.Scanner
	s.Init(file, buf.Bytes(), nil, 0)
	var parts [][]byte
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok != token.COMMENT {
			parts = append(parts, []byte(tok.String()), []byte(lit))
		}
	}
	return sha256Hex(parts...)
}

func collectScopedComments(file *ast.File, doc *ast.CommentGroup, start, end token.Pos) []string {
	var out []string
	seen := make(map[*ast.CommentGroup]bool)
	appendGroup := func(cg *ast.CommentGroup) {
		if cg == nil || seen[cg] {
			return
		}
		seen[cg] = true
		for _, c := range cg.List {
			out = append(out, c.Text)
		}
	}
	appendGroup(doc)
	for _, cg := range file.Comments {
		if cg.Pos() >= start && cg.End() <= end {
			appendGroup(cg)
		}
	}
	return out
}

type posRange struct{ start, end token.Pos }

func applyFileLevelReads(file *ast.File, testIDs, allIDs []DeclID, dst map[DeclID][]string) {
	ranges := collectDeclRanges(file)
	var rawComments []string
	for _, cg := range file.Comments {
		if !slices.ContainsFunc(ranges, func(r posRange) bool { return cg.Pos() >= r.start && cg.End() <= r.end }) {
			for _, c := range cg.List {
				rawComments = append(rawComments, c.Text)
			}
		}
	}
	reads := parseReadsDirectives(rawComments)
	if len(reads) == 0 {
		return
	}
	targets := testIDs
	if len(targets) == 0 {
		targets = allIDs
	}
	for _, id := range targets {
		dst[id] = appendOrderedPatterns(dst[id], reads)
	}
}

func collectDeclRanges(file *ast.File) []posRange {
	ranges := make([]posRange, 0, len(file.Decls))
	for _, decl := range file.Decls {
		start := decl.Pos()
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Doc != nil && d.Doc.Pos() < start {
				start = d.Doc.Pos()
			}
		case *ast.GenDecl:
			if d.Doc != nil && d.Doc.Pos() < start {
				start = d.Doc.Pos()
			}
		}
		ranges = append(ranges, posRange{start: start, end: decl.End()})
	}
	return ranges
}

func extractEmbedDirectives(pkgDir string, cg *ast.CommentGroup) (specs, patterns []string) {
	if cg == nil {
		return nil, nil
	}
	for _, c := range cg.List {
		rest, ok := strings.CutPrefix(c.Text, "//go:embed")
		if !ok || len(rest) == 0 || (rest[0] != ' ' && rest[0] != '\t') {
			continue
		}
		for _, tok := range splitEmbedArgs(rest) {
			if spec, pats := expandGoEmbedToken(pkgDir, tok); spec != "" {
				specs, patterns = append(specs, spec), append(patterns, pats...)
			}
		}
	}
	return specs, patterns
}

func splitEmbedArgs(rest string) []string {
	var args []string
	for s := strings.TrimSpace(rest); s != ""; {
		if s[0] == '"' || s[0] == '`' {
			q, err := strconv.QuotedPrefix(s)
			if err != nil {
				break
			}
			if unq, err := strconv.Unquote(q); err == nil && unq != "" {
				args = append(args, unq)
			}
			s = strings.TrimSpace(s[len(q):])
			continue
		}
		i := strings.IndexAny(s, " \t")
		if i < 0 {
			return append(args, s)
		}
		args = append(args, s[:i])
		s = strings.TrimSpace(s[i+1:])
	}
	return args
}

func expandGoEmbedToken(pkgDir, raw string) (string, []string) {
	trimmed, all := strings.CutPrefix(strings.TrimSpace(raw), "all:")
	pat := cleanSlashPath(trimmed)
	if pat == "" {
		return "", nil
	}
	spec := pat
	if all {
		spec = "all:" + pat
	}
	if pat == "." {
		return spec, []string{path.Join(pkgDir, "**")}
	}
	pat = path.Join(pkgDir, pat)
	return spec, []string{pat, pat + "/**"}
}

func collectNodeStringRefs(node ast.Node, owner DeclID, dst map[string][]DeclID) {
	if node == nil {
		return
	}
	ast.Inspect(node, func(n ast.Node) bool {
		switch cur := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.Field:
			if cur.Type != nil {
				collectNodeStringRefs(cur.Type, owner, dst)
			}
			return false
		case *ast.BasicLit:
			if cur.Kind == token.STRING {
				if val, err := strconv.Unquote(cur.Value); err == nil && len(val) > 0 && len(val) <= 256 && !strings.ContainsAny(val, "\n\r") {
					dst[val] = appendUniqueIDs(dst[val], []DeclID{owner})
				}
			}
			return false
		}
		return true
	})
}
