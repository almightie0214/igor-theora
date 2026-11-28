package main

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type webDynamicPath struct {
	file     string
	prefix   string
	hasQuery bool
}

type tsTokKind int

const (
	tokOther tsTokKind = iota
	tokIdent
	tokPunct
	tokString
	tokTemplateHead
)

type tsTok struct {
	kind tsTokKind
	text string
}

var (
	reCSSImport = regexp.MustCompile(`(?i)@import\s+(?:url\(\s*)?(?:['"]([^'"]+)['"]|([^)\s;]+))`)
	reTSImport  = regexp.MustCompile(`(?:import|export)\s+(?:[^'"]*\s+from\s+)?['"]([^'"]+\.css(?:\?[^'"]*)?)['"]`)
)

func dynamicPathMatchesRoute(dp webDynamicPath, pat routePattern) bool {
	if dp.hasQuery {
		if pat.prefix {
			return dp.prefix == pat.path || strings.HasPrefix(dp.prefix, pat.path)
		}
		return dp.prefix == pat.path
	}
	if dp.prefix == pat.path {
		return true
	}
	if strings.HasSuffix(dp.prefix, "/") {
		if strings.HasPrefix(pat.path, dp.prefix) {
			return true
		}
	} else if strings.HasPrefix(pat.path, dp.prefix+"/") {
		return true
	}
	return pat.prefix && strings.HasPrefix(dp.prefix, pat.path)
}

func scanWebDynamicPaths(root string) ([]webDynamicPath, error) {
	var out []webDynamicPath
	for _, sub := range []string{"web/src", "web/e2e"} {
		base := filepath.Join(root, filepath.FromSlash(sub))
		if _, err := os.Stat(base); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(base, func(full string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if d.Name() == "node_modules" || d.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			ext := strings.ToLower(path.Ext(d.Name()))
			if ext != ".ts" && ext != ".tsx" && ext != ".js" && ext != ".jsx" {
				return nil
			}
			relOS, err := filepath.Rel(root, full)
			if err != nil {
				return err
			}
			rel := filepath.ToSlash(relOS)
			if isIgnoredTestFile(rel) {
				return nil
			}
			data, err := os.ReadFile(full)
			if err != nil {
				return err
			}
			out = append(out, extractTSDynamicPaths(rel, string(data))...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func extractTSDynamicPaths(file, src string) []webDynamicPath {
	tokens := lexTS(src)
	var out []webDynamicPath
	seen := make(map[webDynamicPath]bool)
	for i, tok := range tokens {
		var raw string
		switch tok.kind {
		case tokTemplateHead:
			raw = tok.text
		case tokString:
			if i+1 < len(tokens) && tokens[i+1].kind == tokPunct && tokens[i+1].text == "+" {
				raw = tok.text
			}
		}
		if len(raw) <= 1 || !strings.HasPrefix(raw, "/") {
			continue
		}
		if isNavOrPrefixContext(tokens[:i]) {
			continue
		}
		prefix, _, hasQuery := strings.Cut(raw, "?")
		if len(prefix) <= 1 {
			continue
		}
		item := webDynamicPath{file: file, prefix: prefix, hasQuery: hasQuery}
		if !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	return out
}

func isNavOrPrefixContext(prev []tsTok) bool {
	idx, sawParen := skipContextWrappers(prev)
	if idx < 0 {
		return false
	}
	if isHrefAssign(prev, idx) {
		return true
	}
	if !sawParen {
		return false
	}
	return isTokenIdent(prev[idx], "navigate") || isDotStartsWith(prev, idx)
}

func skipContextWrappers(prev []tsTok) (int, bool) {
	idx := len(prev) - 1
	sawParen := false
	for depth := 0; depth < 3 && idx >= 0; depth++ {
		if !isWrapperPunct(prev[idx]) {
			break
		}
		if prev[idx].text == "(" {
			sawParen = true
		}
		idx--
		if idx >= 0 && isTokenIdent(prev[idx], "projectPath") {
			idx--
		}
	}
	return idx, sawParen
}

func isWrapperPunct(tok tsTok) bool {
	return tok.kind == tokPunct && (tok.text == "(" || tok.text == "{")
}

func isTokenIdent(tok tsTok, name string) bool {
	return tok.kind == tokIdent && tok.text == name
}

func isHrefAssign(prev []tsTok, idx int) bool {
	return idx > 0 && prev[idx].kind == tokPunct && prev[idx].text == "=" && isTokenIdent(prev[idx-1], "href")
}

func isDotStartsWith(prev []tsTok, idx int) bool {
	return idx > 0 && isTokenIdent(prev[idx], "startsWith") && prev[idx-1].kind == tokPunct && prev[idx-1].text == "."
}

func lexTS(src string) []tsTok {
	var tokens []tsTok
	for i := 0; i < len(src); {
		tok, hasTok, next := nextTSToken(src, i, tokens)
		if hasTok {
			tokens = append(tokens, tok)
		}
		i = next
	}
	return tokens
}

func nextTSToken(src string, i int, tokens []tsTok) (tsTok, bool, int) {
	c := src[i]
	if isSpaceByte(c) {
		return tsTok{}, false, i + 1
	}
	if c == '/' {
		return lexSlashToken(src, i, tokens)
	}
	if c == '\'' || c == '"' {
		text, next := readQuotedString(src, i)
		return tsTok{kind: tokString, text: text}, true, next
	}
	if c == '`' {
		text, isHead, next := readTemplateToken(src, i)
		kind := tokString
		if isHead {
			kind = tokTemplateHead
		}
		return tsTok{kind: kind, text: text}, true, next
	}
	if isIdentStart(c) {
		j := i + 1
		for j < len(src) && isIdentPart(src[j]) {
			j++
		}
		return tsTok{kind: tokIdent, text: src[i:j]}, true, j
	}
	return tsTok{kind: tokPunct, text: src[i : i+1]}, true, i + 1
}

func lexSlashToken(src string, i int, tokens []tsTok) (tsTok, bool, int) {
	if i+1 < len(src) && src[i+1] == '/' {
		return tsTok{}, false, skipLineComment(src, i+2)
	}
	if i+1 < len(src) && src[i+1] == '*' {
		return tsTok{}, false, skipBlockComment(src, i+2)
	}
	if canStartRegex(tokens) {
		return tsTok{kind: tokOther, text: "/re/"}, true, skipRegexLiteral(src, i+1)
	}
	return tsTok{kind: tokPunct, text: "/"}, true, i + 1
}

func isSpaceByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

func skipLineComment(src string, i int) int {
	for i < len(src) && src[i] != '\n' {
		i++
	}
	return i
}

func skipBlockComment(src string, i int) int {
	for i+1 < len(src) {
		if src[i] == '*' && src[i+1] == '/' {
			return i + 2
		}
		i++
	}
	return len(src)
}

func canStartRegex(tokens []tsTok) bool {
	if len(tokens) == 0 {
		return true
	}
	last := tokens[len(tokens)-1]
	if last.kind == tokIdent {
		switch last.text {
		case "return", "case", "throw", "in", "of", "typeof", "void", "delete", "new", "yield", "await":
			return true
		}
		return false
	}
	if last.kind == tokPunct {
		switch last.text {
		case ")", "]", "}":
			return false
		}
		return true
	}
	return false
}

func skipRegexLiteral(src string, i int) int {
	inClass := false
	for i < len(src) {
		c := src[i]
		if c == '\\' && i+1 < len(src) {
			i += 2
			continue
		}
		if c == '\n' {
			return i
		}
		if c == '[' {
			inClass = true
		} else if c == ']' {
			inClass = false
		} else if c == '/' && !inClass {
			i++
			for i < len(src) && isIdentStart(src[i]) {
				i++
			}
			return i
		}
		i++
	}
	return i
}

func readQuotedString(src string, start int) (string, int) {
	quote := src[start]
	var b strings.Builder
	i := start + 1
	for i < len(src) {
		c := src[i]
		if c == '\\' && i+1 < len(src) {
			b.WriteByte(src[i+1])
			i += 2
			continue
		}
		if c == quote {
			return b.String(), i + 1
		}
		if c == '\n' {
			return b.String(), i
		}
		b.WriteByte(c)
		i++
	}
	return b.String(), i
}

func readTemplateToken(src string, start int) (string, bool, int) {
	var b strings.Builder
	i := start + 1
	for i < len(src) {
		c := src[i]
		if c == '\\' && i+1 < len(src) {
			b.WriteByte(src[i+1])
			i += 2
			continue
		}
		if c == '$' && i+1 < len(src) && src[i+1] == '{' {
			end := skipTemplateRemainder(src, i+2)
			return b.String(), true, end
		}
		if c == '`' {
			return b.String(), false, i + 1
		}
		b.WriteByte(c)
		i++
	}
	return b.String(), false, i
}

func skipTemplateRemainder(src string, i int) int {
	depth := 1
	for i < len(src) {
		c := src[i]
		if c == '\\' && i+1 < len(src) {
			i += 2
			continue
		}
		if c == '\'' || c == '"' {
			_, i = readQuotedString(src, i)
			continue
		}
		if c == '`' {
			if depth == 0 {
				return i + 1
			}
			_, _, i = readTemplateToken(src, i)
			continue
		}
		if depth > 0 {
			if c == '{' {
				depth++
			} else if c == '}' {
				depth--
			}
		} else if c == '$' && i+1 < len(src) && src[i+1] == '{' {
			depth = 1
			i += 2
			continue
		}
		i++
	}
	return i
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

// findCSSImporters returns sorted non-test web/src files that directly or
// transitively import targetCSS via CSS @import chains.
func findCSSImporters(root, targetCSS string) ([]string, error) {
	cssReverse := make(map[string][]string)
	tsImportsCSS := make(map[string][]string)
	srcDir := filepath.Join(root, "web", "src")
	if _, err := os.Stat(srcDir); os.IsNotExist(err) {
		return nil, nil
	}
	err := filepath.WalkDir(srcDir, func(full string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		return recordCSSFileImports(root, full, cssReverse, tsImportsCSS)
	})
	if err != nil {
		return nil, err
	}
	return collectCSSReverseImporters(targetCSS, cssReverse, tsImportsCSS), nil
}

func recordCSSFileImports(root, full string, cssReverse, tsImportsCSS map[string][]string) error {
	relOS, err := filepath.Rel(root, full)
	if err != nil {
		return err
	}
	rel := filepath.ToSlash(relOS)
	if isIgnoredTestFile(rel) {
		return nil
	}
	ext := strings.ToLower(path.Ext(rel))
	if ext != ".css" && ext != ".ts" && ext != ".tsx" && ext != ".js" && ext != ".jsx" {
		return nil
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return err
	}
	if ext == ".css" {
		for _, m := range reCSSImport.FindAllStringSubmatch(string(data), -1) {
			spec := m[1]
			if spec == "" {
				spec = m[2]
			}
			if dep := resolveRelativeCSS(rel, spec); dep != "" {
				cssReverse[dep] = append(cssReverse[dep], rel)
			}
		}
		return nil
	}
	for _, m := range reTSImport.FindAllStringSubmatch(string(data), -1) {
		spec, _, _ := strings.Cut(m[1], "?")
		if dep := resolveRelativeCSS(rel, spec); dep != "" {
			tsImportsCSS[dep] = append(tsImportsCSS[dep], rel)
		}
	}
	return nil
}

func collectCSSReverseImporters(targetCSS string, cssReverse, tsImportsCSS map[string][]string) []string {
	visitedCSS := map[string]bool{targetCSS: true}
	queue := []string{targetCSS}
	importers := make(map[string]bool)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, webFile := range tsImportsCSS[cur] {
			importers[webFile] = true
		}
		for _, parentCSS := range cssReverse[cur] {
			if !visitedCSS[parentCSS] {
				visitedCSS[parentCSS] = true
				queue = append(queue, parentCSS)
			}
		}
	}
	out := make([]string, 0, len(importers))
	for f := range importers {
		out = append(out, f)
	}
	slices.Sort(out)
	return out
}

func resolveRelativeCSS(fromFile, spec string) string {
	spec = strings.TrimSpace(spec)
	if !strings.HasPrefix(spec, ".") {
		return ""
	}
	resolved := path.Clean(path.Join(path.Dir(fromFile), spec))
	if !strings.HasPrefix(resolved, "web/src/") || !strings.HasSuffix(strings.ToLower(resolved), ".css") {
		return ""
	}
	return resolved
}
