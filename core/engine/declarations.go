package engine

import (
	"path"
	"regexp"
	"strings"
)

var goDeclaration = regexp.MustCompile(`^\s*(package|func|type)\b`)
var namedDeclaration = regexp.MustCompile(`^\s*(pub\s+fn|package|func|type|class|def|fn|struct|interface|export(?:\s+(?:default|async))?|enum|trait|impl)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
var exportedDeclaration = regexp.MustCompile(`^\s*export(?:\s+default)?(?:\s+async)?\s+(const|let|var|function|class|interface|type|enum)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)

// declarationHeads never sends bodies or non-Go expressions to the classifier.
func declarationHeads(name string, data []byte) []string {
	heads := []string{}
	for _, line := range strings.Split(string(data), "\n") {
		head := declarationHead(name, line)
		if head == "" {
			continue
		}
		heads = append(heads, string([]rune(head)[:min(120, len([]rune(head)))]))
		if len(heads) == 12 {
			break
		}
	}
	return heads
}

func declarationHead(name, line string) string {
	if path.Ext(name) == ".go" {
		if !goDeclaration.MatchString(line) {
			return ""
		}
		end := len(line)
		for _, mark := range []string{"{", "=", "\"", "`", "//"} {
			if at := strings.Index(line, mark); at >= 0 && at < end {
				end = at
			}
		}
		return strings.TrimSpace(line[:end])
	}
	match := namedDeclaration.FindStringSubmatch(line)
	if match == nil {
		return ""
	}
	keyword := strings.Join(strings.Fields(match[1]), " ")
	if strings.HasPrefix(keyword, "export") {
		// Exported declarations include their declaration keyword plus name;
		// arbitrary export/default expressions (including calls) are discarded.
		declaration := exportedDeclaration.FindStringSubmatch(line)
		if declaration != nil {
			prefix := strings.TrimSpace(line[:strings.Index(line, declaration[1])])
			return strings.Join(strings.Fields(prefix), " ") + " " + declaration[1] + " " + declaration[2]
		}
		if keyword != "export" {
			return ""
		}
	}
	return keyword + " " + match[2]
}

func relevantCandidate(name string) bool {
	if strings.Contains(name, "_test.") || strings.Contains(name, ".test.") || strings.Contains(name, ".spec.") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		switch part {
		case "test", "tests", "__tests__", "testdata", "vendor", "node_modules", ".theora":
			return false
		}
	}
	switch path.Ext(name) {
	case ".go", ".ts", ".tsx", ".js", ".mjs", ".py", ".rs", ".java", ".kt", ".cs", ".rb", ".php", ".swift", ".c", ".h", ".cpp":
		return true
	}
	return false
}
