package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
)

func main() {
	if err := run(".", os.Stdin, os.Stdout, listGoPackages); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(root string, input io.Reader, output io.Writer, list func(string) ([]byte, error)) error {
	paths, whole, err := changedPaths(input)
	if err != nil {
		return err
	}
	if whole {
		_, err = fmt.Fprintln(output, "./...")
		return err
	}
	if len(paths) == 0 {
		return nil
	}
	packages, reverse, err := loadPackages(root, list)
	if err != nil {
		return err
	}
	selected := make(map[string]bool)
	for _, changed := range paths {
		selectChangedPackages(changed, packages, selected)
	}
	addImporters(selected, reverse)
	for _, changed := range paths {
		if strings.HasSuffix(changed, ".go") {
			selected["core/policy"] = true
		}
	}
	var result []string
	for dir := range selected {
		result = append(result, "./"+dir)
	}
	sort.Strings(result)
	for _, pkg := range result {
		if _, err := fmt.Fprintln(output, pkg); err != nil {
			return err
		}
	}
	return nil
}

func changedPaths(input io.Reader) ([]string, bool, error) {
	var paths []string
	whole := false
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for scanner.Scan() {
		name := strings.TrimSuffix(scanner.Text(), "\r")
		if name == "" {
			continue
		}
		name = path.Clean(name)
		if path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") || strings.Contains(name, "\\") {
			return nil, false, fmt.Errorf("changed path must be repository-relative: %q", name)
		}
		paths = append(paths, name)
		if name == "go.mod" || name == "go.sum" || name == "theora.gate.json" || strings.HasPrefix(name, "cmd/affected/") {
			whole = true
		}
	}
	return paths, whole, scanner.Err()
}

func selectChangedPackages(changed string, packages map[string][]map[string]bool, selected map[string]bool) {
	if dir, ok := containingPackage(changed, packages); ok {
		selected[dir] = true
		// Root ownership of embedded assets must not hide explicit test readers.
		if dir != "." || path.Dir(changed) == "." || strings.HasSuffix(changed, ".go") {
			return
		}
	}
	for dir, mentions := range packages {
		if mentionsPath(changed, mentions) {
			selected[dir] = true
		}
	}
}

func containingPackage(changed string, packages map[string][]map[string]bool) (string, bool) {
	for dir := path.Dir(changed); ; dir = path.Dir(dir) {
		if _, ok := packages[dir]; ok {
			return dir, true
		}
		if dir == "." {
			return "", false
		}
	}
}

func addImporters(selected map[string]bool, reverse map[string][]string) {
	var queue []string
	for dir := range selected {
		queue = append(queue, dir)
	}
	for len(queue) > 0 {
		dir := queue[0]
		queue = queue[1:]
		for _, importer := range reverse[dir] {
			if !selected[importer] {
				selected[importer] = true
				queue = append(queue, importer)
			}
		}
	}
}
