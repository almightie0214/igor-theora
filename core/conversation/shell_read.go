package conversation

import (
	"github.com/almightie0214/igor-theora/core/lang"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const shellPathChars = `\pL\pN_./:\-`
const shEscape = `\\[` + shellPathChars + `\\ \t]`
const shQuotes = `'[` + shellPathChars + `\\ \t]*'|"(?:[` + shellPathChars + ` \t]|` + shEscape + `)*"`
const shWord = `(?:[` + shellPathChars + `]+|` + shQuotes + `|` + shEscape + `)+`
const cmdWord = `(?:[` + shellPathChars + `\\]+|"[` + shellPathChars + `\\ \t]*")+`

var (
	shReadParts  = regexp.MustCompile(`[ \t]*(?:cat|(cd))[ \t]+(` + shWord + `(?:[ \t]+` + shWord + `)*)[ \t]*(&&|;|$)`)
	cmdReadParts = regexp.MustCompile(`[ \t]*(?i:type|(cd)(?:[ \t]+/d)?)[ \t]+(` + cmdWord + `(?:[ \t]+` + cmdWord + `)*)[ \t]*(&&?|$)`)
	shReadWords  = regexp.MustCompile(shWord)
	cmdReadWords = regexp.MustCompile(cmdWord)
	shReadQuoted = regexp.MustCompile(shQuotes + `|` + shEscape)
)

type shellReadPart struct {
	paths           []string
	cd, conditional bool
}

func shellReadParts(line, shell string) []shellReadPart {
	clauses, words, windows := shReadParts, shReadWords, shell == "cmd.exe"
	if windows {
		clauses, words = cmdReadParts, cmdReadWords
	}
	var parts []shellReadPart
	end, conditional := 0, false
	for _, span := range clauses.FindAllStringSubmatchIndex(line, -1) {
		if span[0] != end {
			return nil
		}
		cd := span[2] >= 0
		paths := words.FindAllString(line[span[4]:span[5]], -1)
		if cd && len(paths) != 1 {
			return nil
		}
		for i, word := range paths {
			path := shellReadWord(word, windows)
			if path == "" || path[0] == '-' || windows && strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//") {
				return nil
			}
			paths[i] = path
		}
		parts = append(parts, shellReadPart{paths, cd, conditional})
		end, conditional = span[1], line[span[6]:span[7]] == "&&"
	}
	if strings.Trim(line[end:], " \t") != "" || conditional {
		return nil
	}
	return parts
}

func shellReadWord(word string, windows bool) string {
	if windows {
		return strings.ReplaceAll(word, `"`, "")
	}
	return shReadQuoted.ReplaceAllStringFunc(word, func(part string) string {
		switch part[0] {
		case '"':
			return strings.ReplaceAll(part[1:len(part)-1], `\\`, `\`)
		case '\'':
			return part[1 : len(part)-1]
		default:
			return part[1:]
		}
	})
}

func shellReadPath(dir, path string) string {
	if filepath.IsAbs(path) || filepath.VolumeName(path) != "" {
		return path
	}
	if os.IsPathSeparator(path[0]) {
		return filepath.VolumeName(dir) + path
	}
	// Let read resolve symlinks before processing "..".
	return strings.TrimRight(dir, string(filepath.Separator)) + string(filepath.Separator) + path
}

func readShell(line, shell, dir string, read func(string) (string, bool, error)) (string, error) {
	parts := shellReadParts(line, shell)
	if parts == nil {
		return "", nil
	}
	outputs := []string{lang.Say("`read` 도구로 읽음. 다음부터 `read` 도구를 직접 사용하세요.")}
	failed := false
	for _, p := range parts {
		if p.conditional && failed {
			continue
		}
		failed = false
		if p.cd {
			dir = shellReadPath(dir, p.paths[0])
			continue
		}
		for _, name := range p.paths {
			out, denied, err := read(shellReadPath(dir, name))
			if err != nil {
				return "", err
			}
			outputs = append(outputs, out)
			failed = failed || denied
		}
	}
	return strings.Join(outputs, "\n"), nil
}
