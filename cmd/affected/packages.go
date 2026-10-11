package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

type listedPackage struct {
	Dir        string
	ImportPath string
	Imports    []string
	Module     *struct{ Main bool }
}

func loadPackages(root string, list func(string) ([]byte, error)) (map[string][]map[string]bool, map[string][]string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, nil, err
	}
	data, err := list(root)
	if err != nil {
		return nil, nil, fmt.Errorf("go list packages: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	var records []listedPackage
	byImport := make(map[string]string)
	packages := make(map[string][]map[string]bool)
	for {
		var pkg listedPackage
		if err := decoder.Decode(&pkg); err == io.EOF {
			break
		} else if err != nil {
			return nil, nil, fmt.Errorf("decode go list: %w", err)
		}
		dir, ok := localDirectory(root, pkg)
		if !ok {
			continue
		}
		byImport[pkg.ImportPath] = dir
		records = append(records, pkg)
		if _, exists := packages[dir]; exists {
			continue
		}
		mentions, err := testMentions(pkg.Dir)
		if err != nil {
			return nil, nil, err
		}
		packages[dir] = mentions
	}
	reverse := make(map[string][]string)
	for _, pkg := range records {
		for _, imported := range pkg.Imports {
			if dir, ok := byImport[imported]; ok {
				reverse[dir] = append(reverse[dir], byImport[pkg.ImportPath])
			}
		}
	}
	return packages, reverse, nil
}

func listGoPackages(root string) ([]byte, error) {
	command := exec.Command("go", "list", "-deps", "-test", "-json", "./...")
	command.Dir = root
	var stderr bytes.Buffer
	command.Stderr = &stderr
	data, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, stderr.String())
	}
	return data, nil
}

func localDirectory(root string, pkg listedPackage) (string, bool) {
	if pkg.Module == nil || !pkg.Module.Main || pkg.Dir == "" {
		return "", false
	}
	dir, err := filepath.Rel(root, pkg.Dir)
	if err != nil || dir == ".." || strings.HasPrefix(dir, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(dir), true
}

func testMentions(dir string) ([]map[string]bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var mentions []map[string]bool
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), "_test.go") || entry.IsDir() {
			continue
		}
		name := filepath.Join(dir, entry.Name())
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			return nil, fmt.Errorf("parse test mentions: %w", err)
		}
		literals := make(map[string]bool)
		ast.Inspect(file, func(node ast.Node) bool {
			if literal, ok := node.(*ast.BasicLit); ok && literal.Kind == token.STRING {
				// ParseFile has already validated the string syntax.
				value, _ := strconv.Unquote(literal.Value)
				literals[value] = true
			}
			return true
		})
		mentions = append(mentions, literals)
	}
	return mentions, nil
}

func mentionsPath(changed string, mentions []map[string]bool) bool {
	filename := path.Base(changed)
	directory := path.Dir(changed)
	for _, literals := range mentions {
		if literals[changed] || literals[filename] || mentionsDirectory(directory, literals) {
			return true
		}
		if !mentionsSegments(directory, literals) {
			continue
		}
		for literal := range literals {
			if !strings.Contains(literal, "*") {
				continue
			}
			if matched, _ := path.Match(literal, filename); matched {
				return true
			}
		}
	}
	return false
}

func mentionsDirectory(directory string, literals map[string]bool) bool {
	for directory != "." {
		if literals[directory] {
			return true
		}
		directory = path.Dir(directory)
	}
	return false
}

func mentionsSegments(directory string, literals map[string]bool) bool {
	if directory == "." {
		return true
	}
	for _, segment := range strings.Split(directory, "/") {
		if !literals[segment] {
			return false
		}
	}
	return true
}
