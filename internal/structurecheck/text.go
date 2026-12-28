package structurecheck

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Text for the person is written in Korean, and every language table under core/lang translates it.
// The checks here find a sentence that would reach the person untranslated.
const FailureText FailureKind = "text"

const (
	textTables = "core/lang/"
	textFile   = "text.json"
	screenRoot = "web"
)

// In these packages every Korean string is for the person. Elsewhere it may be for the model, so only errors count.
var personPackages = []string{"internal/theora/", "cmd/theora-app/", "installer/windows/"}

var (
	korean    = regexp.MustCompile(`[가-힣]`)
	sayCall   = regexp.MustCompile(`\bsay(?:With)?\(\s*('(?:[^'\\\n]|\\.)*')?`)
	regexText = regexp.MustCompile(`/(?:[^/\\\n]|\\.)*[가-힣](?:[^/\\\n]|\\.)*/`)
	webName   = regexp.MustCompile(`\{\w+\}`)
	goVerb    = regexp.MustCompile(`%(?:\[(\d+)\])?[-+# 0-9.]*([a-zA-Z%])`)
)

// use is the first place a sentence is written.
type use struct {
	path     string
	position Position
	web      bool
}

type textCheck struct {
	uses     map[string]use
	failures []SourceFailure
}

func isScreenSource(name string) bool {
	base := path.Base(name)
	return path.Dir(name) == screenRoot && (strings.HasSuffix(base, ".ts") || strings.HasSuffix(base, ".tsx")) &&
		!strings.Contains(base, ".test.") && !strings.Contains(base, ".config.") && base != "console-bundle.ts" && base != "console_fixture.ts"
}

func isTextTable(name string) bool {
	return strings.HasPrefix(name, textTables) && path.Base(name) == textFile
}

func textFailures(parsed []ParsedSource, texts []Source) []SourceFailure {
	c := &textCheck{uses: map[string]use{}}
	for _, source := range parsed {
		if source.File != nil && !source.Source.Test {
			c.goSource(source)
		}
	}
	for _, source := range texts {
		if isScreenSource(source.Path) {
			c.screenSource(source)
		}
	}
	for _, source := range texts {
		if isTextTable(source.Path) {
			c.table(source)
		}
	}
	return c.failures
}

func (c *textCheck) fail(name string, at Position, message string) {
	c.failures = append(c.failures, SourceFailure{Kind: FailureText, Path: name, Position: at, Message: message})
}

func (c *textCheck) used(sentence, name string, at Position, web bool) {
	if _, seen := c.uses[sentence]; !seen {
		c.uses[sentence] = use{name, at, web}
	}
}

func (c *textCheck) goSource(source ParsedSource) {
	name := source.Source.Path
	person := slices.ContainsFunc(personPackages, func(p string) bool { return strings.HasPrefix(name, p) })
	translated := map[ast.Expr]bool{}
	ast.Inspect(source.File, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.CallExpr:
			if len(n.Args) > 0 && c.goCall(name, physicalPosition(source.FileSet, n.Pos()), n) {
				translated[n.Args[0]] = true
			}
		case *ast.BasicLit:
			if sentence, ok := stringLiteral(n); person && ok && !translated[n] && korean.MatchString(sentence) {
				c.fail(name, physicalPosition(source.FileSet, n.Pos()), "Korean outside lang: "+sentence)
			}
		}
		return true
	})
}

// goCall reports whether the call's first argument is a sentence it has judged.
func (c *textCheck) goCall(name string, at Position, call *ast.CallExpr) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	called := selector.Sel.Name
	if owner, ok := selector.X.(*ast.Ident); ok && called != "Say" {
		called = owner.Name + "." + called
	}
	sentence, literal := stringLiteral(call.Args[0])
	switch called {
	case "lang.Errorf", "lang.Textf", "Say":
		for _, arg := range call.Args[1:] {
			if text := koreanValue(arg); text != "" {
				c.fail(name, at, "translate Korean argument with lang.Textf: "+text)
			}
		}
		if literal {
			c.used(sentence, name, at, false)
		} else if name != textTables+"tables.go" {
			c.fail(name, at, "a translated sentence must be a string literal")
		}
		return true
	case "fmt.Errorf", "errors.New":
		if korean.MatchString(sentence) {
			c.fail(name, at, "write a Korean error with lang.Errorf: "+sentence)
		}
		return true
	}
	return false
}

// A nested call translates its own arguments. Only inspect strings and concatenation here.
func koreanValue(e ast.Expr) string {
	e = ast.Unparen(e)
	if sum, ok := e.(*ast.BinaryExpr); ok && sum.Op == token.ADD {
		if s := koreanValue(sum.X); s != "" {
			return s
		}
		return koreanValue(sum.Y)
	}
	if s, ok := stringLiteral(e); ok && korean.MatchString(s) {
		return s
	}
	return ""
}

func stringLiteral(e ast.Expr) (string, bool) {
	literal, ok := e.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return "", false
	}
	text, err := strconv.Unquote(literal.Value)
	return text, err == nil
}

func (c *textCheck) screenSource(source Source) {
	text := string(source.Bytes)
	position := func(offset int) Position {
		return Position{Line: 1 + strings.Count(text[:offset], "\n"), Column: offset - strings.LastIndex(text[:offset], "\n")}
	}
	rest := []byte(text)
	for _, m := range sayCall.FindAllStringSubmatchIndex(text, -1) {
		if m[2] < 0 {
			if path.Base(source.Path) != "text.ts" {
				c.fail(source.Path, position(m[0]), "a translated sentence must be a string literal in single quotes")
			}
			continue
		}
		quoted := strings.ReplaceAll(strings.ReplaceAll(text[m[2]+1:m[3]-1], `\'`, `'`), `"`, `\"`)
		sentence, err := strconv.Unquote(`"` + quoted + `"`)
		if err != nil {
			c.fail(source.Path, position(m[0]), "unreadable string")
		}
		c.used(sentence, source.Path, position(m[0]), true)
		for i := m[2]; i < m[3]; i++ {
			rest[i] = ' '
		}
	}
	// A record's own Korean is read with a regular expression.
	left := regexText.ReplaceAllStringFunc(string(rest), func(s string) string { return strings.Repeat(" ", len(s)) })
	line := 0
	for _, m := range korean.FindAllStringIndex(left, -1) {
		if at := position(m[0]); at.Line != line {
			line = at.Line
			c.fail(source.Path, at, "Korean outside say()")
		}
	}
}

func (c *textCheck) table(source Source) {
	var table map[string]json.RawMessage
	start := Position{Line: 1, Column: 1}
	if err := json.Unmarshal(source.Bytes, &table); err != nil {
		c.fail(source.Path, start, err.Error())
		return
	}
	for _, sentence := range slices.Sorted(maps.Keys(c.uses)) {
		if _, ok := table[sentence]; !ok && korean.MatchString(sentence) {
			at := c.uses[sentence]
			c.fail(at.path, at.position, fmt.Sprintf("no %s translation: %s", path.Base(path.Dir(source.Path)), sentence))
		}
	}
	for _, sentence := range slices.Sorted(maps.Keys(table)) {
		at, ok := c.uses[sentence]
		if !ok {
			c.fail(source.Path, start, "nothing says "+sentence)
			continue
		}
		for _, form := range forms(table[sentence]) {
			if form == "" || slots(form, at.web) != slots(sentence, at.web) {
				c.fail(source.Path, start, "values differ: "+sentence)
			}
		}
	}
}

func forms(entry json.RawMessage) []string {
	var one string
	if json.Unmarshal(entry, &one) == nil {
		return []string{one}
	}
	var both struct{ One, Other string }
	json.Unmarshal(entry, &both)
	return []string{both.One, both.Other}
}

// slots names the values a sentence takes, in an order a translation may change.
func slots(sentence string, web bool) string {
	if web {
		names := webName.FindAllString(sentence, -1)
		slices.Sort(names)
		return strings.Join(slices.Compact(names), " ")
	}
	var verbs []string
	next := 1
	for _, m := range goVerb.FindAllStringSubmatch(sentence, -1) {
		if m[2] == "%" {
			continue
		}
		if m[1] != "" {
			next, _ = strconv.Atoi(m[1])
		}
		verbs = append(verbs, fmt.Sprintf("%03d%s", next, m[2]))
		next++
	}
	slices.Sort(verbs)
	return strings.Join(slices.Compact(verbs), " ")
}
