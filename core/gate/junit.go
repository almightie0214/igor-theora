package gate

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	vitestUnhandledClassname = "vitest unhandled errors"
	outsideTestsClassname    = "(outside tests)"
)

// JUnitOptions identifies the repository-relative JUnit XML output file and
// the directory relative to which testcase file/classname attributes resolve.
type JUnitOptions struct {
	Path string
	Root string
}

// JUnitResult preserves the raw JUnit XML collected from one command execution.
type JUnitResult struct {
	Root string
	Data []byte
	Err  error
}

// PrepareJUnit removes any stale JUnit report file before a command starts.
func PrepareJUnit(dir string, cfg *JUnitOptions) error {
	if cfg == nil || cfg.Path == "" {
		return nil
	}
	return removeJUnitFile(junitAbsPath(dir, cfg.Path))
}

// CollectJUnit reads a command's JUnit report (if produced) onto result and removes the file
// so it is never left behind in the worktree for capture.
func CollectJUnit(dir string, cfg *JUnitOptions, result *CommandResult) error {
	if cfg == nil || cfg.Path == "" {
		return nil
	}
	target := junitAbsPath(dir, cfg.Path)
	data, readErr := os.ReadFile(target)
	rmErr := removeJUnitFile(target)
	if result != nil {
		res := &JUnitResult{Root: cfg.Root}
		if readErr == nil {
			res.Data = data
		} else {
			res.Err = readErr
		}
		result.JUnit = res
	}
	return rmErr
}

func junitAbsPath(dir, rel string) string {
	return filepath.Join(dir, filepath.FromSlash(rel))
}

func removeJUnitFile(target string) error {
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove junit report %q: %w", target, err)
	}
	return nil
}

type junitTestCase struct {
	Classname string
	Name      string
	File      string
	Failed    bool
	Excerpt   string
}

func junitFailureItems(defArgv []string, res *JUnitResult) []FailureItem {
	if res == nil || res.Err != nil || len(res.Data) == 0 {
		return nil
	}
	cases, err := parseJUnitXML(res.Data)
	if err != nil || len(cases) == 0 {
		return nil
	}
	var items []FailureItem
	for _, tc := range cases {
		if !tc.Failed {
			continue
		}
		items = append(items, junitCaseItem(defArgv, res.Root, tc))
	}
	return items
}

func junitCaseItem(defArgv []string, root string, tc junitTestCase) FailureItem {
	file := resolveJUnitCaseFile(root, tc)
	key := failureKey(FailureJUnit, defArgv, []byte(file), []byte(tc.Classname), []byte(tc.Name))
	var testKey string
	if tc.Classname == vitestUnhandledClassname {
		title, _, _ := strings.Cut(tc.Name, ": ")
		testKey = failureKey(FailureJUnit, defArgv, []byte(tc.Classname), []byte(file), []byte(title))
	} else {
		testKey = failureKey(FailureJUnit, defArgv, []byte(tc.Classname), []byte(tc.Name))
	}
	return FailureItem{
		Kind:    FailureJUnit,
		Key:     key,
		LoopKey: loopFailureKey(testKey, tc.Excerpt),
		Argv:    defArgv,
		File:    file,
		Test:    tc.Name,
		TestKey: testKey,
	}
}

func resolveJUnitCaseFile(root string, tc junitTestCase) string {
	if strings.TrimSpace(tc.File) != "" {
		return joinJUnitFile(root, tc.File)
	}
	if tc.Classname == vitestUnhandledClassname || tc.Classname == outsideTestsClassname {
		return ""
	}
	return joinJUnitFile(root, tc.Classname)
}

func joinJUnitFile(root, raw string) string {
	rel := strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	if rel == "" || strings.HasPrefix(rel, "/") || (len(rel) >= 2 && rel[1] == ':') {
		return ""
	}
	relClean := path.Clean(rel)
	if relClean == "." || relClean == ".." || strings.HasPrefix(relClean, "../") {
		return ""
	}
	base := strings.Trim(strings.ReplaceAll(root, `\`, "/"), "/")
	if base == "" || base == "." {
		return relClean
	}
	return path.Clean(base + "/" + relClean)
}

type junitXMLParser struct {
	cases        []junitTestCase
	current      *junitTestCase
	depth        int
	caseDepth    int
	sawRoot      bool
	inFailure    bool
	failureParts []string
	failureBody  strings.Builder
	caseExcerpts []string
}

func (p *junitXMLParser) start(el xml.StartElement) error {
	p.depth++
	if p.depth == 1 {
		if el.Name.Local != "testsuites" && el.Name.Local != "testsuite" {
			return fmt.Errorf("unexpected junit root element %q", el.Name.Local)
		}
		p.sawRoot = true
	}
	if el.Name.Local == "testcase" && p.current == nil {
		tc := readJUnitTestCase(el.Attr)
		p.current, p.caseDepth, p.caseExcerpts = &tc, p.depth, nil
		return nil
	}
	if p.current != nil && p.depth == p.caseDepth+1 && (el.Name.Local == "failure" || el.Name.Local == "error") {
		p.current.Failed = true
		p.inFailure = true
		p.failureParts = readJUnitFailureAttrs(el.Attr)
		p.failureBody.Reset()
	}
	return nil
}

func (p *junitXMLParser) charData(data xml.CharData) {
	if p.inFailure {
		p.failureBody.Write(data)
	}
}

func (p *junitXMLParser) end() {
	if p.inFailure && p.depth == p.caseDepth+1 {
		if body := strings.TrimSpace(p.failureBody.String()); body != "" {
			p.failureParts = append(p.failureParts, body)
		}
		if len(p.failureParts) > 0 {
			p.caseExcerpts = append(p.caseExcerpts, strings.Join(p.failureParts, "\n"))
		}
		p.inFailure = false
		p.failureParts = nil
		p.failureBody.Reset()
	}
	if p.current != nil && p.depth == p.caseDepth {
		p.current.Excerpt = strings.Join(p.caseExcerpts, "\n")
		p.cases = append(p.cases, *p.current)
		p.current, p.caseDepth, p.caseExcerpts = nil, 0, nil
	}
	p.depth--
}

func parseJUnitXML(data []byte) ([]junitTestCase, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var p junitXMLParser
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if err := p.start(t); err != nil {
				return nil, err
			}
		case xml.CharData:
			p.charData(t)
		case xml.EndElement:
			p.end()
		}
	}
	if !p.sawRoot {
		return nil, fmt.Errorf("empty junit report")
	}
	return p.cases, nil
}

func readJUnitFailureAttrs(attrs []xml.Attr) []string {
	var typ, msg string
	for _, a := range attrs {
		switch a.Name.Local {
		case "type":
			typ = strings.TrimSpace(a.Value)
		case "message":
			msg = strings.TrimSpace(a.Value)
		}
	}
	var parts []string
	if typ != "" {
		parts = append(parts, typ)
	}
	if msg != "" {
		parts = append(parts, msg)
	}
	return parts
}

func readJUnitTestCase(attrs []xml.Attr) junitTestCase {
	var tc junitTestCase
	for _, a := range attrs {
		switch a.Name.Local {
		case "classname":
			tc.Classname = a.Value
		case "name":
			tc.Name = a.Value
		case "file":
			tc.File = a.Value
		}
	}
	return tc
}
