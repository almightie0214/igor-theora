package sandbox

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

var errMultipleLinks = errors.New("이름이 여럿인 파일이라 권한을 바꾸지 않음")

type deniedPath struct {
	Path, Scope, OwnerSID, TargetID string
	OwnerMapped                     *bool
}

// A response can name a descendant only within an approved, unmasked write tree.
type grantTargets map[string]string

func (targets grantTargets) admits(path, scope string) bool {
	if scope != "allowWrite" && scope != "allowCreate" {
		return false
	}
	key := normalizedRoot(path)
	allowed := false
	for root, kind := range targets {
		if !underRoot(key, root) {
			continue
		}
		switch kind {
		case "deny":
			return false
		case "cleanup":
			allowed = allowed || key == root
		default:
			allowed = allowed || kind == scope && (key == root || scope == "allowWrite")
		}
	}
	return allowed
}

func (targets grantTargets) accessError(paths []deniedPath, problems []string, fallback error) error {
	if len(paths) == 0 {
		return fallback
	}
	var failures []error
	for _, p := range paths {
		failures = append(failures, targets.failure(p))
	}
	for _, problem := range problems {
		failures = append(failures, errors.New(problem))
	}
	return errors.Join(failures...)
}

func (targets grantTargets) failure(p deniedPath) error {
	path := strings.TrimPrefix(p.Path, `\\?\`)
	if unc, ok := strings.CutPrefix(p.Path, `\\?\UNC\`); ok {
		path = `\\` + unc
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !targets.admits(path, p.Scope) {
		return fmt.Errorf("권한 변경이 거부됐지만 요청 범위와 일치하지 않음 · %s · %s", p.Scope, p.Path)
	}
	if p.TargetID == "" {
		return fmt.Errorf("권한 변경 대상의 식별자를 확인할 수 없음 · %s", path)
	}
	file, err := verifyGrantTarget(path, p.TargetID)
	if errors.Is(err, errMultipleLinks) {
		return err
	}
	if err != nil {
		return fmt.Errorf("%s · 권한 변경 대상을 확인할 수 없음: %w", path, err)
	}
	tree := !file && p.Scope == "allowWrite"
	if file && p.Scope != "allowWrite" || tree && filepath.Dir(path) == path {
		return fmt.Errorf("권한 변경 범위를 적용할 수 없음 · %s · 소유자: %s", path, p.owner())
	}
	return &AccessDenied{path: path, owner: p.owner(), id: p.TargetID, tree: tree, file: file}
}

func (p deniedPath) owner() string {
	if p.OwnerSID == "" {
		return "확인할 수 없음"
	}
	if p.OwnerMapped != nil && !*p.OwnerMapped {
		return p.OwnerSID + " (이전 Windows 설치의 계정으로 보임)"
	}
	return p.OwnerSID
}

// AccessDenied carries the identity checked by both the fork and the console.
type AccessDenied struct {
	path, owner, id string
	tree, file      bool
}

func (d *AccessDenied) File() bool { return d.file }
func (d *AccessDenied) SameTarget(other *AccessDenied) bool {
	return d.id == other.id && d.tree == other.tree && d.file == other.file
}
func (d *AccessDenied) Path() string { return d.path }
func (d *AccessDenied) Tree() bool   { return d.tree }
func (d *AccessDenied) Error() string {
	kind, scope := "폴더", "이 폴더 하나에만"
	if d.tree {
		scope = "이 폴더와 권한을 상속받는 하위 폴더·파일에"
	}
	if d.file {
		kind, scope = "파일", "이 파일 하나에만"
	}
	note := ""
	if filepath.Dir(d.path) == d.path {
		note = fmt.Sprintf(" · 이 계정은 세션이 끝나도 %s의 권한 목록을 바꿀 수 있고 이후 하위 항목에 상속될 권리도 설정할 수 있음", d.path)
	}
	return fmt.Sprintf("이 %s의 권한 목록을 바꿀 권리(권한 변경)가 없어 샌드박스가 쓸 수 없음: %s · 소유자: %s · 관리자 승인 시 %s 이 계정에 권한 변경 권리를 줌%s", kind, d.path, d.owner, scope, note)
}
