package permission

import (
	"path/filepath"
	"strings"
)

const separators = ";&|\n"
const dynamicShell = "셸에서 펼쳐지는 명령이나 경로는 판정할 수 없음"

// ShellAdvice tells the model which command lines the rules cannot judge and what
// happens to them, so it can write lines the rules judge.
const ShellAdvice = "셸 명령은 실행 전에 권한 규칙으로 판정한다. $, 백틱, \\, *, ?, [, (, ), {, }, #, !, ~, =, <<, 짝이 맞지 않는 따옴표, cd·env·export·xargs·sudo·eval·bash·sh처럼 다른 명령을 실행하는 명령이 들어 있으면 판정할 수 없다. " + unjudgedAdvice + " 그러니 이런 것 없이 단순한 명령 여러 개로 나눠 쓰고, 작업 폴더는 dir 인자로 주고, 파일 내용은 read 도구로 읽는다."

func shellSyntax(line string) string {
	if strings.ContainsAny(line, "$`\\*?[(){}#!~=\r") || strings.Contains(line, "<<") {
		return dynamicShell
	}
	return ""
}

func shellToken(line string) (string, string, string) {
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case ';', '&', '|', '\n', ' ', '\t', '<', '>':
			return line[:i], line[i:], ""
		}
	}
	if quote != 0 {
		return "", "", "따옴표의 짝이 맞지 않음"
	}
	return line, "", ""
}

// Linux callers never keep quotes; the flag exists for the Windows twin.
func unescapeShell(raw string, _ bool) string {
	var out strings.Builder
	var quote byte
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if quote == 0 && (c == '\'' || c == '"') {
			quote = c
			continue
		}
		if c == quote && quote != 0 {
			quote = 0
			continue
		}
		out.WriteByte(c)
	}
	return out.String()
}

func nullDevice(path string) bool { return path == "/dev/null" }
func commandPrefix(line string) shellCommand {
	word, rest, _ := shellToken(strings.TrimSpace(line))
	return shellCommand{unescapeShell(word, false), strings.Join(strings.Fields(unescapeShell(rest, false)), " ")}
}

func commandForms(line string) (shellCommand, shellCommand) {
	cmd := commandPrefix(line)
	return cmd, shellCommand{}
}
func (c shellCommand) base() string { return filepath.Base(c.word) }

func (c shellCommand) runner() bool {
	switch c.base() {
	case ".", "cd", "exec", "eval", "env", "command", "export", "alias", "set", "source", "then", "else", "do", "while", "until", "!", "time", "xargs", "dash", "zsh", "ksh", "su", "sudo":
		return true
	}
	return isRunner(c.base())
}
