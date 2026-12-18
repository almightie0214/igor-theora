package sandbox

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

type Edit struct {
	Old string `json:"old"`
	New string `json:"new"`
}

// Resolve replacements in order in memory. A failed match must leave the file intact.
func applyEdits(path string, edits []Edit) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	for n, edit := range edits {
		old := []byte(edit.Old)
		i := bytes.Index(data, old)
		if len(old) == 0 || i < 0 || bytes.Contains(data[i+1:], old) {
			return fmt.Errorf("edit %q, replacement %d: expected exactly one occurrence", path, n+1)
		}
		data = bytes.Replace(data, old, []byte(edit.New), 1)
	}
	return writeWorkerFile(path, data)
}

const sourceLimit = 32 << 10

type sourceResult struct {
	strings.Builder
	matches int
	skipped int
}

// Scan inside the worker so a query has exactly the Task's filesystem access.
func readSource(req request) (string, error) {
	var out sourceResult
	if req.Op == "lines" {
		err := out.scan(req.Path, nil, req.First, req.Last)
		return out.result(err)
	}
	if req.Pattern == "" {
		return "", errors.New("search needs a nonempty pattern")
	}
	re, err := regexp.Compile(req.Pattern)
	if err != nil {
		return "", err
	}
	if _, err = filepath.Match(req.Glob, ""); err != nil {
		return "", err
	}
	root := filepath.Clean(req.Path)
	if !filepath.IsLocal(root) {
		return "", errors.New("search path must be relative to the workspace")
	}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch strings.ToLower(entry.Name()) {
			case ".git", "node_modules", ".venv":
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if req.Glob != "" {
			if ok, _ := filepath.Match(req.Glob, entry.Name()); !ok {
				return nil
			}
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Size() > 4<<20 {
			out.skipped++
			return nil
		}
		return out.scan(path, re, 1, 0)
	})
	return out.result(err)
}

func (out *sourceResult) result(err error) (string, error) {
	if err == fs.SkipAll {
		out.WriteString("[output limit reached; narrow the query]\n")
		err = nil
	}
	if out.skipped > 0 {
		fmt.Fprintf(out, "[%d binary, oversized or long-line files skipped]\n", out.skipped)
	}
	return out.String(), err
}

func (out *sourceResult) scan(path string, pattern *regexp.Regexp, first, last int) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	scan := bufio.NewScanner(file)
	scan.Buffer(nil, 4<<20)
	for n := 1; (last == 0 || n <= last) && scan.Scan(); n++ {
		if n < first {
			continue
		}
		line := scan.Bytes()
		if !utf8.Valid(line) || bytes.IndexByte(line, 0) >= 0 {
			if pattern == nil {
				return errors.New("line range requires UTF-8 text")
			}
			out.skipped++
			return nil
		}
		if pattern != nil && !pattern.Match(line) {
			continue
		}
		if out.matches >= 200 || out.Len()+len(line)+len(path)+24 > sourceLimit {
			return fs.SkipAll
		}
		if pattern != nil {
			fmt.Fprintf(out, "%s:", filepath.ToSlash(path))
		}
		fmt.Fprintf(out, "%d:%s\n", n, line)
		out.matches++
	}
	return scan.Err()
}
