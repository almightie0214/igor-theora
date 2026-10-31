package agent

import (
	"fmt"
	"path/filepath"
	"strings"
)

type ruleNotice struct {
	Rule   string `json:"rule"`
	Detail string `json:"detail"`
}

type ruleState struct {
	allowed bool
	notes   []ruleNotice
	texts   []string
	read    []string
}

func (r *ruleState) readFile(spec Spec, path string) {
	if r == nil || spec.Role != "implementer" {
		return
	}
	r.read = append(r.read, filepath.ToSlash(path))
}

// Reuse the tool's resolved path so a redirected argument cannot change the observed target.
func (r *ruleState) after(spec Spec, path, name string) {
	if r == nil || spec.Role != "implementer" || !isWrite(name) {
		return
	}
	rel := filepath.ToSlash(path)
	if !r.allowed && spec.AllowedPath != nil && !spec.AllowedPath(rel) {
		r.allowed = true
		r.notes = append(r.notes, ruleNotice{Rule: "allowed", Detail: rel})
		r.texts = append(r.texts, fmt.Sprintf("%s은 이 Task의 계획 경로 밖이다 (allowed: %s). Goal과 Task의 목적에 필요한 경로 확장은 record_decision에 경로와 이유를 기록하고 진행한다. 실제 변경과 결정은 독립 검토의 대상이다.", rel, strings.Join(spec.Allowed, ", ")))
	}
}

func (l *loop) ruleNotes() error {
	for _, note := range l.rules.notes {
		if err := l.emit(Note, map[string]any{"watch": note}); err != nil {
			return err
		}
	}
	l.rules.notes = nil
	if len(l.rules.read) > 0 {
		if err := l.emit(Note, map[string]any{"read_files": l.rules.read}); err != nil {
			return err
		}
		l.rules.read = nil
	}
	return nil
}

func (l *loop) ruleMessage() {
	if len(l.rules.texts) > 0 {
		l.message("# Direction check\n\n이 알림은 finding이 아니며 dispositions에 넣지 않는다. notes는 reviewer에게 가지 않는다. 명세의 실제 모순이 아니면 멈추지 않고 계속한다.\n\n" + strings.Join(l.rules.texts, "\n"))
		l.rules.texts = nil
	}
}
