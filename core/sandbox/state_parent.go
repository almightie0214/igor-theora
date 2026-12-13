package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// The temp tree is not trusted. Only the first successful registration in
// the protected home may establish the identity, even across concurrent Tasks.
func CheckStateParent(home, parent string, create bool) error {
	record := filepath.Join(home, "data", "sandbox-parent.id")
	expected, err := fileio.ReadFile(record)
	first := create && errors.Is(err, os.ErrNotExist)
	if err != nil && !first {
		return err
	}
	if first {
		if err := os.Mkdir(parent, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	id, err := checkedParentID(parent)
	if err != nil {
		return err
	}
	if first {
		created, err := fileio.WriteNewFile(record, []byte(id), 0600)
		if err != nil || created {
			return err
		}
		expected, err = fileio.ReadFile(record)
		if err != nil {
			return err
		}
	}
	if id != string(expected) {
		return fmt.Errorf("워커 상태 부모 폴더가 처음 기록한 폴더와 다름: %s · 기록 %s", parent, record)
	}
	return nil
}

func checkedParentID(parent string) (string, error) {
	info, err := os.Lstat(parent)
	if err != nil {
		return "", fmt.Errorf("워커 상태 부모 확인 실패: %w", err)
	}
	if info.Mode().Type() != os.ModeDir {
		return "", fmt.Errorf("워커 상태 부모가 일반 폴더가 아님: %s", parent)
	}
	f, err := os.Open(parent)
	if err != nil {
		return "", err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !opened.IsDir() || !os.SameFile(info, opened) {
		return "", fmt.Errorf("확인 중 워커 상태 부모가 바뀜: %s", parent)
	}
	id, err := stateParentID(f)
	if err != nil {
		return "", fmt.Errorf("워커 상태 부모의 소유자·권한·식별자 확인 실패: %s: %w", parent, err)
	}

	return id, nil
}
