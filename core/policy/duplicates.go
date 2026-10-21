package policy

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Duplicate is one set of functions whose normalized bodies are identical.
// Lines is the smallest member body, braces included.
type Duplicate struct {
	Lines     int
	Functions []string
}

// duplicateBodyLines is the smallest body, braces included, worth comparing.
const duplicateBodyLines = 6

type duplicateFunction struct {
	path  string
	name  string
	lines int
	line  int
}

func (f duplicateFunction) label() string {
	return f.path + ":" + strconv.Itoa(f.line) + " " + f.name
}

// Duplicates groups non-test functions whose bodies differ only in identifier
// names and literal values. Parse failures are errors, never a zero measurement.
func Duplicates(root string) ([]Duplicate, error) {
	groups := map[string][]duplicateFunction{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != root && skippedDirectory(entry.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		return addDuplicates(root, path, groups)
	})
	if err != nil {
		return nil, err
	}
	var found []Duplicate
	for _, functions := range groups {
		if len(functions) > 1 {
			found = append(found, duplicateGroup(functions))
		}
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].Lines != found[j].Lines {
			return found[i].Lines > found[j].Lines
		}
		return found[i].Functions[0] < found[j].Functions[0]
	})
	return found, nil
}

func skippedDirectory(name string) bool {
	return strings.HasPrefix(name, ".") || name == "vendor" || name == "testdata" || name == "node_modules"
}

func addDuplicates(root, path string, groups map[string][]duplicateFunction) error {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, path, nil, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return err
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		lines := physicalLine(set, fn.Body.Rbrace) - physicalLine(set, fn.Body.Lbrace) + 1
		if lines < duplicateBodyLines {
			continue
		}
		function := duplicateFunction{path: filepath.ToSlash(relative), name: functionName(fn), lines: lines, line: physicalLine(set, fn.Pos())}
		body := bodyShape(fn.Body)
		groups[body] = append(groups[body], function)
	}
	return nil
}

// physicalLine ignores //line directives so line numbers and body lengths
// describe the file that was read.
func physicalLine(set *token.FileSet, pos token.Pos) int {
	return set.PositionFor(pos, false).Line
}

// duplicateGroup keeps the smallest member body and lists members in path then
// source order, so the same tree always gives the same group.
func duplicateGroup(functions []duplicateFunction) Duplicate {
	sort.Slice(functions, func(i, j int) bool {
		if functions[i].path != functions[j].path {
			return functions[i].path < functions[j].path
		}
		return functions[i].line < functions[j].line
	})
	group := Duplicate{Lines: functions[0].lines}
	for _, function := range functions {
		group.Functions = append(group.Functions, function.label())
		if function.lines < group.Lines {
			group.Lines = function.lines
		}
	}
	return group
}

// functionName names a method after its receiver type: T.name.
func functionName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	return receiverName(fn.Recv.List[0].Type) + "." + fn.Name.Name
}

func receiverName(expr ast.Expr) string {
	switch name := expr.(type) {
	case *ast.StarExpr:
		return receiverName(name.X)
	case *ast.IndexExpr:
		return receiverName(name.X)
	case *ast.IndexListExpr:
		return receiverName(name.X)
	case *ast.Ident:
		return name.Name
	}
	return ""
}

// bodyShape keeps node kinds in order plus selector names, and drops every
// identifier name and literal value. An identifier still contributes its node
// kind, so bodies that differ in argument or operand count stay apart.
func bodyShape(body *ast.BlockStmt) string {
	var shape strings.Builder
	ast.Inspect(body, func(node ast.Node) bool {
		switch node := node.(type) {
		case nil:
		case *ast.Ident:
			shape.WriteString("ident;")
		case *ast.SelectorExpr:
			shape.WriteString("sel:" + node.Sel.Name + ";")
		default:
			fmt.Fprintf(&shape, "%T;", node)
		}
		return true
	})
	return shape.String()
}
