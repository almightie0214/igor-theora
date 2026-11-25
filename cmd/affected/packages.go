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
	"slices"
	"strings"
)

type listedPackage struct {
	Dir                string
	ImportPath         string
	Imports            []string
	EmbedPatterns      []string
	TestEmbedPatterns  []string
	XTestEmbedPatterns []string
	Module             *struct{ Main bool }
}

type packageInfo struct {
	reads         []string
	embedPatterns []string
}

func loadPackages(root string, list func(string) ([]byte, error)) (map[string]*packageInfo, map[string][]string, error) {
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
	packages := make(map[string]*packageInfo)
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
		info, exists := packages[dir]
		if !exists {
			reads, err := testReads(pkg.Dir)
			if err != nil {
				return nil, nil, err
			}
			info = &packageInfo{reads: reads}
			packages[dir] = info
		}
		addEmbedPatterns(info, pkg)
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

func addEmbedPatterns(info *packageInfo, pkg listedPackage) {
	for _, list := range [][]string{pkg.EmbedPatterns, pkg.TestEmbedPatterns, pkg.XTestEmbedPatterns} {
		for _, pattern := range list {
			if !slices.Contains(info.embedPatterns, pattern) {
				info.embedPatterns = append(info.embedPatterns, pattern)
			}
		}
	}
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

func testReads(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var reads []string
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), "_test.go") || entry.IsDir() {
			continue
		}
		name := filepath.Join(dir, entry.Name())
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("parse test reads: %w", err)
		}
		patterns, err := fileReadDirectives(name, file)
		if err != nil {
			return nil, err
		}
		reads = append(reads, patterns...)
	}
	return reads, nil
}

func fileReadDirectives(name string, file *ast.File) ([]string, error) {
	var patterns []string
	for _, group := range file.Comments {
		for _, comment := range group.List {
			rest, ok := strings.CutPrefix(comment.Text, "//theora:reads")
			if !ok || (len(rest) > 0 && rest[0] != ' ' && rest[0] != '\t') {
				continue
			}
			fields := strings.Fields(rest)
			if len(fields) == 0 {
				return nil, fmt.Errorf("%s: empty //theora:reads directive", name)
			}
			for _, pattern := range fields {
				if err := validateReadPattern(pattern); err != nil {
					return nil, fmt.Errorf("%s: invalid //theora:reads pattern %q: %w", name, pattern, err)
				}
				patterns = append(patterns, pattern)
			}
		}
	}
	return patterns, nil
}

func validateReadPattern(pattern string) error {
	if pattern == "" || strings.Contains(pattern, "\\") || strings.HasPrefix(pattern, "/") || strings.HasSuffix(pattern, "/") {
		return fmt.Errorf("must be a repository-relative slash pattern without trailing slash")
	}
	for _, seg := range strings.Split(pattern, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("invalid segment %q", seg)
		}
		if seg == "**" {
			continue
		}
		if strings.Contains(seg, "**") {
			return fmt.Errorf("invalid segment %q: ** must occupy a whole path segment", seg)
		}
		if _, err := path.Match(seg, ""); err != nil {
			return err
		}
	}
	return nil
}

func matchesEmbedPatterns(changed string, patterns []string) bool {
	for _, raw := range patterns {
		pattern := path.Clean(strings.TrimPrefix(raw, "all:"))
		if pattern == "" || pattern == "." {
			continue
		}
		for prefix := changed; ; prefix = path.Dir(prefix) {
			if matched, err := path.Match(pattern, prefix); err == nil && matched {
				return true
			}
			if !strings.Contains(prefix, "/") {
				break
			}
		}
	}
	return false
}

func matchesReadPatterns(changed string, patterns []string) bool {
	for _, pattern := range patterns {
		if matchReadPattern(pattern, changed) {
			return true
		}
	}
	return false
}

func matchReadPattern(pattern, file string) bool {
	pat := strings.Split(pattern, "/")
	segs := strings.Split(file, "/")
	dp := make([]bool, len(segs)+1)
	dp[0] = true
	for i, p := range pat {
		dp = stepGlob(dp, p, segs, i > 0 && i == len(pat)-1)
	}
	return dp[len(segs)]
}

func stepGlob(dp []bool, token string, segs []string, requireOne bool) []bool {
	next := make([]bool, len(dp))
	if token == "**" {
		seen := false
		for j := range dp {
			if requireOne {
				if j > 0 {
					next[j] = seen
				}
				seen = seen || dp[j]
			} else {
				seen = seen || dp[j]
				next[j] = seen
			}
		}
		return next
	}
	for j, seg := range segs {
		if dp[j] {
			if matched, err := path.Match(token, seg); err == nil && matched {
				next[j+1] = true
			}
		}
	}
	return next
}
