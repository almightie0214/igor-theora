package permission

import (
	"path/filepath"
	"strings"
)

const separators = "&|\r\n"

// ShellAdvice tells the model which command lines the rules cannot judge and what
// happens to them, so it can write lines the rules judge.
const ShellAdvice = "셸 명령은 실행 전에 권한 규칙으로 판정한다. %, 괄호, 짝이 맞지 않는 따옴표, for·if·call·start나 cmd·powershell·bash·wsl처럼 다른 명령을 실행하는 명령이 들어 있으면 판정할 수 없다. " + unjudgedAdvice + " 그러니 이런 것 없이 단순한 명령 여러 개로 나눠 쓰고, 작업 폴더는 dir 인자로 주고, 파일 내용은 read 도구로 읽는다."

func shellSyntax(line string) string {
	if strings.Contains(line, "%") {
		return "% 변수 펼침은 판정할 수 없음"
	}
	return ""
}
func nullDevice(path string) bool { return strings.EqualFold(path, "nul") }
func commandForms(line string) (shellCommand, shellCommand) {
	cmd := commandPrefix(line)
	return cmd, cmd.beforeSwitch()
}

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
	return isRunner(c.base())
}
