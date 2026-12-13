package sandbox

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// Keep the verified directory open. Callers must create children through
// this root, not by resolving the same name a second time.
func OpenStateParent(home, parent string, create bool) (*os.Root, error) {
	record := filepath.Join(home, "data", "sandbox-parent.id")
	root, err := openStateParent(parent, record, create)
	if err != nil {
		return nil, fmt.Errorf("워커 상태 부모 %s · 기록 %s: %w", parent, record, err)
	}
	return root, nil
}

func openStateParent(parent, record string, create bool) (*os.Root, error) {
	expected, err := fileio.ReadFile(record)
	first := create && errors.Is(err, os.ErrNotExist)
	if err != nil && !first {
		return nil, err
	}
	base, err := os.OpenRoot(filepath.Dir(parent))
	if err != nil {
		return nil, err
	}
	defer base.Close()
	name := filepath.Base(parent)
	_, err = base.Lstat(name)
	missing := create && errors.Is(err, os.ErrNotExist)
	if missing {
		// EEXIST here is a lost race. Never register the winner's directory.
		if err = base.Mkdir(name, 0700); errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("만들기 직전에 폴더가 이미 있었음: %w", err)
		}
	}
	if err != nil {
		return nil, err
	}
	root, err := base.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	id, err := checkedParentID(root)
	if err == nil {
		err = registerParent(record, id, expected, first, missing)
	}
	if err != nil {
		return nil, errors.Join(err, root.Close())
	}
	return root, nil
}

func registerParent(record, id string, expected []byte, first, created bool) error {
	if first {
		won, err := fileio.WriteNewFile(record, []byte(id), 0600)
		if err != nil || won {
			return err
		}
		expected, err = fileio.ReadFile(record)
		if err != nil {
			return err
		}
	} else if created {
		// Only our own exclusive creation can replace a stale identity.
		return fileio.WriteFile(record, []byte(id), 0600)
	}
	if id != string(expected) {
		return errors.New("처음 기록한 폴더와 다름. 기존 폴더와 임시 경로를 확인하세요")
	}
	return nil
}

func checkedParentID(root *os.Root) (string, error) {
	file, err := root.Open(".")
	if err != nil {
		return "", err
	}
	defer file.Close()
	if err := VerifyStatePath(root); err != nil {
		return "", err
	}
	id, err := stateParentID(file)
	if err != nil {
		return "", fmt.Errorf("소유자·권한·식별자 확인 실패: %w", err)
	}
	return id, nil
}

// Recheck the name that the runtime will receive against the held directory.
func VerifyStatePath(root *os.Root) error {
	info, err := root.Stat(".")
	if err != nil {
		return err
	}
	named, err := os.Lstat(root.Name())
	if err != nil {
		return err
	}
	if named.Mode().Type() != os.ModeDir || !os.SameFile(info, named) {
		return fmt.Errorf("확인 중 워커 상태 폴더가 바뀜: %s", root.Name())
	}
	return nil
}
