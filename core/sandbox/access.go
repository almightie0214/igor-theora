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

type grantTarget struct {
	scope, id string
}

type grantTargets map[string]grantTarget

func volumeRoot(path string) bool {
	return filepath.IsAbs(path) && filepath.Dir(path) == path
}

func volumeGuidance(path string) error {
	return fmt.Errorf("%s 드라이브 맨 위에는 권한 변경 권리를 주지 않음 · 만들 새 폴더 자체를 작업 폴더(dir)로 지정해 다시 실행하세요.", path)
}

// A response can name a descendant only within an approved, unmasked write tree.
func (targets grantTargets) admits(path string, p deniedPath) bool {
	if p.Scope != "allowWrite" && p.Scope != "allowCreate" {
		return false
	}
	key := normalizedRoot(path)
	allowed := false
	for root, target := range targets {
		if !underRoot(key, root) {
			continue
		}
		switch target.scope {
		case "deny":
			return false
		case "cleanup":
			allowed = allowed || key == root
		case p.Scope:
			if key == root && (target.id == "" || target.id != p.TargetID) {
				return false
			}
			allowed = allowed || target.id != "" && (key == root || p.Scope == "allowWrite")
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
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !targets.admits(path, p) {
		return fmt.Errorf("권한 변경이 거부됐지만 요청 범위와 일치하지 않음 · %s · %s", p.Scope, p.Path)
	}
	if volumeRoot(path) {
		return volumeGuidance(path)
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
	if file {
		parent := filepath.Dir(path)
		if !volumeRoot(parent) && p.Scope == "allowWrite" {
			id, err := directoryID(parent)
			if err == nil && targets.admits(parent, deniedPath{Scope: p.Scope, TargetID: id}) {
				if _, err = verifyGrantTarget(parent, id); err == nil {
					return &AccessDenied{path: parent, id: id, tree: true, file: path, fileID: p.TargetID, owner: p.owner()}
				}
			}
		}
		return fmt.Errorf("%s · 파일 권한 목록을 바꿀 권리가 없어 쓸 수 없음 · 소유자: %s", path, p.owner())
	}
	return &AccessDenied{path: path, owner: p.owner(), id: p.TargetID, tree: p.Scope == "allowWrite"}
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
	file, fileID    string
	tree            bool
}

func (d *AccessDenied) SameTarget(other *AccessDenied) bool {
	return d.id == other.id && d.tree == other.tree && d.fileID == other.fileID
}
func (d *AccessDenied) Path() string { return d.path }
func (d *AccessDenied) Tree() bool   { return d.tree }
func (d *AccessDenied) Error() string {
	if d.file != "" {
		return fmt.Sprintf("%s · 파일 권한 목록을 바꿀 권리가 없어 쓸 수 없음 · 소유자: %s · 관리자 승인 시 이 파일을 담은 폴더 %s와 권한을 상속받는 하위 항목에 이 계정의 권한 변경 권리를 줌", d.file, d.owner, d.path)
	}
	scope := "이 폴더 하나에만"
	if d.tree {
		scope = "이 폴더와 권한을 상속받는 하위 폴더·파일에"
	}
	return fmt.Sprintf("이 폴더의 권한 목록을 바꿀 권리(권한 변경)가 없어 샌드박스가 쓸 수 없음: %s · 소유자: %s · 관리자 승인 시 %s 이 계정에 권한 변경 권리를 줌", d.path, d.owner, scope)
}
