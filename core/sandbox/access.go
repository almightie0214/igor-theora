package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type deniedPath struct {
	Path, Scope, OwnerSID string
	OwnerMapped           *bool
}

func accessError(paths []deniedPath, fallback error) error {
	if len(paths) == 0 {
		return fallback
	}
	var denials []error
	for _, p := range paths {
		denials = append(denials, p.failure())
	}
	return errors.Join(denials...)
}

func (p deniedPath) failure() error {
	path := strings.TrimPrefix(p.Path, `\\?\`)
	if unc, ok := strings.CutPrefix(p.Path, `\\?\UNC\`); ok {
		path = `\\` + unc
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || (p.Scope != "allowCreate" && p.Scope != "allowWrite") {
		return fmt.Errorf("권한 변경 대상이 올바르지 않음 · %s · %s", p.Scope, p.Path)
	}
	tree := p.Scope == "allowWrite"
	if tree && filepath.Dir(path) == path {
		return fmt.Errorf("드라이브 전체에 권한 변경 권리를 줄 수 없음 · %s · 소유자: %s · 하위 폴더를 저장소로 사용하세요", path, p.owner())
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("권한 변경 대상이 폴더가 아님 · %s", path)
	}
	return &AccessDenied{path, p.owner(), info, tree}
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

// AccessDenied is issued only for the fork's write-DAC diagnostic.
type AccessDenied struct {
	path, owner string
	folder      os.FileInfo
	tree        bool
}

func (d *AccessDenied) Path() string { return d.path }
func (d *AccessDenied) Tree() bool   { return d.tree }
func (d *AccessDenied) Error() string {
	scope := "이 폴더 하나에만"
	if d.tree {
		scope = "이 폴더와 권한을 상속받는 하위 폴더·파일에"
	}
	return fmt.Sprintf("이 폴더의 권한 목록을 바꿀 권리(권한 변경)가 없어 샌드박스가 쓸 수 없음: %s · 소유자: %s · 관리자가 승인하면 %s 이 계정의 권한 변경을 허용함", d.path, d.owner, scope)
}
