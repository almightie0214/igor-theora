package permission

import (
	"strings"
)

type shellPart struct{ action, target string }

const missingRedirect = "리다이렉트 대상을 판정할 수 없음"

const unjudgedAdvice = "판정할 수 없는 명령은 '모두 자동' 모드에서는 샌드박스에서 돌고(쓰기는 작업 저장소만, 네트워크 없음, 사용자 프로필에 설치한 프로그램과 설정 없음, 다른 저장소의 git 거부), 다른 모드에서는 사람에게 묻는다."

func shellParts(line string) ([]shellPart, string) {
	if reason := shellSyntax(line); reason != "" {
		return nil, reason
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
		if strings.IndexByte(separators, line[0]) >= 0 {
			flush()
			line = line[1:]
			continue
		}
		switch line[0] {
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
	case nullDevice(path):
		return shellPart{}, rest, ""
	default:
		return shellPart{action, path}, rest, ""
	}
}

type shellCommand struct{ word, args string }

func isRunner(name string) bool {
	switch name {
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
