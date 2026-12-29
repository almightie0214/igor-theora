package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"github.com/almightie0214/igor-theora/core/lang"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

type Edit struct {
	Replacement
	// Line is set only by the harness after resolving a numbered read.
	Line int
}

type Replacement struct {
	Old string `json:"old"`
	New string `json:"new"`
}

func applyEdits(path string, edits []Edit) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if data, err = Edited(path, data, edits); err != nil {
		return err
	}
	return writeWorkerFile(path, data)
}

// Edited resolves replacements in order in memory, so a failed match leaves the file at path intact.
func Edited(path string, data []byte, edits []Edit) ([]byte, error) {
	if len(edits) > 0 && edits[0].Line != 0 {
		return replaceLines(data, edits)
	}
	for n, edit := range edits {
		old := []byte(edit.Old)
		i := bytes.Index(data, old)
		if len(old) == 0 || i < 0 || bytes.Contains(data[i+1:], old) {
			return nil, lang.Errorf("edit %q, replacement %d: expected exactly one occurrence", path, n+1)
		}
		data = bytes.Replace(data, old, []byte(edit.New), 1)
	}
	return data, nil
}

// Numbered patches refer to the original lines, not the partially edited buffer.
// Append untouched spans verbatim and validate every target before writing.
func replaceLines(data []byte, edits []Edit) ([]byte, error) {
	var out bytes.Buffer
	next := 1
	for _, edit := range edits {
		if edit.Line < next {
			return nil, lang.Errorf("patch ranges must be ordered and disjoint")
		}
		for next < edit.Line {
			line, rest, ok := bytes.Cut(data, []byte("\n"))
			if !ok {
				return nil, lang.Errorf("file changed; read the lines again")
			}
			out.Write(line)
			out.WriteByte('\n')
			data = rest
			next++
		}
		var last, sep string
		for want := range strings.SplitSeq(edit.Old, "\n") {
			line, rest, lf := bytes.Cut(data, []byte("\n"))
			last = ""
			if lf {
				last = "\n"
				if bytes.HasSuffix(line, []byte("\r")) {
					last = "\r\n"
					line = line[:len(line)-1]
				}
				if sep == "" {
					sep = last
				}
			}
			if len(data) == 0 || string(line) != want {
				return nil, lang.Errorf("line %d changed; read the lines again", next)
			}
			next++
			data = rest
		}
		if edit.New != "" {
			if sep == "" {
				sep = "\n"
			}
			text := strings.ReplaceAll(edit.New, "\r\n", "\n")
			out.WriteString(strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", sep))
			out.WriteString(last)
		}
	}
	out.Write(data)
	return out.Bytes(), nil
}

const (
	sourceLimit   = 32 << 10
	readLineLimit = 600
	readByteLimit = 48 << 10
)

func readLines(req request) (string, bool, error) {
	file, err := os.Open(req.Path)
	if err != nil {
		return "", false, err
	}
	defer file.Close()
	var out strings.Builder
	scan := bufio.NewScanner(file)
	scan.Buffer(nil, 4<<20)
	for n := 1; (req.Last == 0 || n <= req.Last) && scan.Scan(); n++ {
		if n < req.First {
			continue
		}
		line := scan.Bytes()
		if !utf8.Valid(line) || bytes.IndexByte(line, 0) >= 0 {
			return "", false, lang.Errorf("line range requires UTF-8 text")
		}
		if n-req.First >= readLineLimit || out.Len()+len(line)+len(req.Path)+24 > readByteLimit {
			return out.String(), true, nil
		}
		fmt.Fprintf(&out, "%d:%s\n", n, line)
	}
	return out.String(), false, scan.Err()
}

// Search inside the worker so each query uses the Task's filesystem access.
func searchSource(req request) (*SearchResult, error) {
	var out SearchResult
	if req.Pattern == "" {
		return nil, lang.Errorf("search needs a nonempty pattern")
	}
	re, err := regexp.Compile(req.Pattern)
	if err != nil {
		return nil, err
	}
	if _, err = filepath.Match(req.Glob, ""); err != nil {
		return nil, err
	}
	root := filepath.Clean(req.Path)
	if !filepath.IsLocal(root) {
		return nil, lang.Errorf("search path must be relative to the workspace")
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
			out.Skipped++
			return nil
		}
		return out.Scan(context.Background(), path, filepath.ToSlash(path), re, req.ContextLines)
	})
	if err == fs.SkipAll {
		err = nil
	}
	return &out, err
}
