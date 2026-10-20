package agent

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type ruleNotice struct {
	Rule   string   `json:"rule"`
	Detail string   `json:"detail"`
	Names  []string `json:"names,omitempty"`
}

type ruleState struct {
	allowed, deleted bool
	notes            []ruleNotice
	texts            []string
	read             []string
}

func (r *ruleState) readFile(spec Spec, path string) {
	if r == nil || spec.Role != "implementer" {
		return
	}
	r.read = append(r.read, filepath.ToSlash(path))
}

func (r *ruleState) before(spec Spec, root *os.Root, path, name string) map[string]bool {
	if r == nil || spec.Role != "implementer" || !isWrite(name) || r.deleted || !strings.HasSuffix(path, "_test.go") {
		return nil
	}
	return ruleDeclarations(spec, root, path, true)
}

// after observes only successful file writes, using exactly the root and resolved
// path used by the tool. It does not resolve the original argument a second time.
func (r *ruleState) after(spec Spec, root *os.Root, path, name string, before map[string]bool) {
	if r == nil || spec.Role != "implementer" || !isWrite(name) {
		return
	}
	rel := filepath.ToSlash(path)
	if !r.allowed && spec.AllowedPath != nil && !spec.AllowedPath(rel) {
		r.allowed = true
		r.notes = append(r.notes, ruleNotice{Rule: "allowed", Detail: rel})
		r.texts = append(r.texts, fmt.Sprintf("%s은 이 Task의 변경 허용 경로 밖이다 (허용: %s). DESIGN §3.5의 딸린 변경이면 submit의 adjacent에 file·rule(1·2a·2b)·reason을 적어라. 아니면 되돌려라. 허용 경로 안에서 풀 수 없으면 그 이유를 submit.summary에 남기고 범위를 넓히지 마라.", rel, strings.Join(spec.Allowed, ", ")))
	}
	if before == nil || r.deleted {
		return
	}
	after := map[string]bool{}
	if name != "delete_file" {
		after = ruleDeclarations(spec, root, path, false)
	}
	if after == nil {
		return
	}
	var names []string
	for name := range before {
		if !after[name] {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return
	}
	slices.Sort(names)
	r.deleted = true
	r.notes = append(r.notes, ruleNotice{Rule: "test_deleted", Detail: rel, Names: names})
	r.texts = append(r.texts, fmt.Sprintf("%s에서 %s이 사라졌다 (이름 변경 포함). TESTS.md에 있는 테스트의 삭제·개명은 Task가 명시적으로 요구할 때만 허용된다 (DESIGN §3.5·§12). 목록에 없는 테스트는 복원하지 않는다.", rel, strings.Join(names, ", ")))
}

// A nil set means an unreadable or temporarily invalid Go file, not no tests.
func ruleDeclarations(spec Spec, root *os.Root, path string, allowAbsent bool) map[string]bool {
	data, err := root.ReadFile(path)
	if allowAbsent && errors.Is(err, os.ErrNotExist) {
		return map[string]bool{}
	}
	if err != nil {
		logger := spec.Logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.Warn("rule file read failed", "run", spec.RunID, "stage", spec.Role, "rule", "test_deleted", "detail", filepath.ToSlash(path))
		return nil
	}
	file, err := parser.ParseFile(token.NewFileSet(), path, data, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	names := make(map[string]bool)
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Recv == nil && testDeclarationName(fn.Name.Name) {
			names[fn.Name.Name] = true
		}
	}
	return names
}

func testDeclarationName(name string) bool {
	return strings.HasPrefix(name, "Test") || strings.HasPrefix(name, "Benchmark") || strings.HasPrefix(name, "Fuzz")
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
		l.message("# Direction check\n\n이 알림은 finding이 아니며 dispositions에 넣지 않는다. notes는 reviewer에게 가지 않는다. 명세의 실제 모순이 아니면 멈추거나 ask_user를 부르지 않고 계속한다.\n\n" + strings.Join(l.rules.texts, "\n"))
		l.rules.texts = nil
	}
}
