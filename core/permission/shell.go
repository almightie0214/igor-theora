package permission

import (
	"path/filepath"
	"strings"
)

type shellPart struct{ action, target string }

const missingRedirect = "리다이렉트 대상을 판정할 수 없음"

func shellParts(line string) ([]shellPart, string) {
	if strings.Contains(line, "%") {
		return nil, "% 변수 펼침은 판정할 수 없음"
	}
	var parts []shellPart
	var cmd strings.Builder
	flush := func() {
		if s := strings.TrimSpace(cmd.String()); s != "" {
			parts = append(parts, shellPart{"shell", s})
		}
		cmd.Reset()
	}
	for len(line) > 0 {
		switch line[0] {
		case '&', '|', '\r', '\n':
			flush()
			line = line[1:]
		case ' ', '\t':
			cmd.WriteByte(line[0])
			line = line[1:]
		case '<', '>':
			part, rest, reason := redirect(line)
			if reason != "" {
				return nil, reason
			}
			if part.action != "" {
				parts = append(parts, part)
			}
			line = rest
		default:
			raw, rest, reason := shellToken(line)
			if reason != "" {
				return nil, reason
			}
			if len(rest) > 0 && (rest[0] == '<' || rest[0] == '>') && len(raw) == 1 && digit(raw[0]) {
				raw = ""
			}
			cmd.WriteString(raw)
			line = rest
		}
	}
	flush()
	return parts, ""
}

func digit(c byte) bool { return '0' <= c && c <= '9' }

// Return a whole token, keeping quote and escape spelling until its use is known.
func shellToken(line string) (string, string, string) {
	quoted := false
	for i := 0; i < len(line); i++ {
		if line[i] == '"' {
			quoted = !quoted
			continue
		}
		if quoted {
			continue
		}
		switch line[i] {
		case '^':
			i++
			if i == len(line) {
				return "", "", "줄 끝의 ^ 다음 글자를 판정할 수 없음"
			}
		case '(', ')':
			return "", "", "괄호 안의 명령은 판정할 수 없음"
		case ' ', '\t', '\r', '\n', '&', '|', '<', '>':
			return line[:i], line[i:], ""
		}
	}
	if quoted {
		return "", "", "큰따옴표의 짝이 맞지 않음"
	}
	return line, "", ""
}

func unescapeShell(raw string, keepQuotes bool) string {
	if !strings.ContainsAny(raw, "^\x22") {
		return raw
	}
	var out strings.Builder
	quoted := false
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '"':
			quoted = !quoted
			if !keepQuotes {
				continue
			}
		case '^':
			if !quoted && i+1 < len(raw) {
				i++
			}
		}
		out.WriteByte(raw[i])
	}
	return out.String()
}

func redirect(line string) (shellPart, string, string) {
	action, tail := "read", line[1:]
	if line[0] == '>' {
		action = "write"
		tail = strings.TrimPrefix(tail, ">")
	}
	tail = strings.TrimLeft(tail, " \t")
	if strings.HasPrefix(tail, "&") {
		if len(tail) < 2 || !digit(tail[1]) || len(tail) > 2 && !strings.ContainsRune(" \t\r\n&|<>", rune(tail[2])) {
			return shellPart{}, "", missingRedirect
		}
		return shellPart{}, tail[2:], ""
	}
	raw, rest, reason := shellToken(tail)
	if reason != "" {
		return shellPart{}, "", reason
	}
	path := unescapeShell(raw, false)
	switch {
	case path == "":
		return shellPart{}, "", missingRedirect
	case strings.EqualFold(path, "nul"):
		return shellPart{}, rest, ""
	default:
		return shellPart{action, path}, rest, ""
	}
}

type shellCommand struct{ word, args string }

func commandPrefix(line string) shellCommand {
	line = strings.TrimLeft(line, "@ \t,;=")
	quoted := false
	end := 0
	for ; end < len(line); end++ {
		if line[end] == '^' && !quoted && end+1 < len(line) {
			end++
			continue
		}
		if line[end] == '"' {
			quoted = !quoted
		} else if !quoted && strings.IndexByte(" \t,;=", line[end]) >= 0 {
			break
		}
	}
	word := strings.ReplaceAll(unescapeShell(line[:end], false), "\"", "")
	args := unescapeShell(strings.TrimLeft(line[end:], " \t,;="), true)
	return shellCommand{programName(word), strings.ToLower(strings.Join(strings.Fields(args), " "))}
}

func programName(word string) string {
	word = strings.TrimRight(strings.ToLower(word), ". ")
	ext := filepath.Ext(word)
	switch ext {
	case ".exe", ".cmd", ".bat", ".com":
		return strings.TrimSuffix(word, ext)
	}
	return word
}

func (c shellCommand) beforeSwitch() shellCommand {
	// A forward slash after an executable can start a switch. For an
	// ambiguous relative path, restrictions check both interpretations.
	first := strings.IndexByte(c.word, '/')
	if first < 0 {
		return shellCommand{}
	}
	cut := first
	if strings.ContainsAny(c.word[:first], "\\:") || strings.HasPrefix(c.word, ".") || first == 0 {
		cut = strings.LastIndexByte(c.word, '/')
	}
	// Qualified executables can also have several adjacent switches.
	start := 0
	for i := first; i >= 0; {
		part := c.word[start:i]
		if part != "" && programName(part) != strings.TrimRight(part, ". ") {
			cut = i
			break
		}
		start = i + 1
		i = strings.IndexByte(c.word[start:], '/')
		if i >= 0 {
			i += start
		}
	}
	if cut == 0 {
		return shellCommand{}
	}
	return shellCommand{programName(c.word[:cut]), strings.TrimSpace(c.word[cut:] + " " + c.args)}
}

func (c shellCommand) base() string {
	return c.word[strings.LastIndexAny(c.word, "\\/:")+1:]
}

func (c shellCommand) runner() bool {
	switch c.base() {
	case "cmd", "powershell", "pwsh", "bash", "sh", "wsl", "start", "call", "if", "for":
		return true
	}
	return false
}

func (c shellCommand) matches(pattern shellCommand, restrict bool) bool {
	if pattern.word == "" || pattern.word != c.word && !(restrict && pattern.word == c.base()) {
		return false
	}
	return pattern.args == "" || c.args == pattern.args || strings.HasPrefix(c.args, pattern.args+" ")
}
