package gitops

import (
	"fmt"
	"os"
	filepath "path/filepath"
	testing "testing"
)

// 테스트가 쓰는 경로와 사용자 Git 설정은 checkout 밖 한 루트에서 프로세스마다 한 번 정한다.
var testRootDir string

func TestMain(m *testing.M) {
	cache, err := os.UserCacheDir()
	if err != nil {
		panic(err)
	}
	// 사용자 캐시는 checkout 밖이라 사용자 전역 Git 설정과 상위 저장소를 보지 않는다.
	parent := filepath.Join(cache, "theora-gitops-test")
	if err := os.MkdirAll(parent, 0700); err != nil {
		panic(err)
	}
	root, err := os.MkdirTemp(parent, "run-")
	if err != nil {
		panic(err)
	}
	testRootDir = root
	home := filepath.Join(root, "home")
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home,
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_SYSTEM": os.DevNull,
	} {
		if err := os.Setenv(key, value); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	if err := os.RemoveAll(root); err != nil {
		fmt.Fprintln(os.Stderr, "test root cleanup:", err)
	}
	os.Exit(code)
}
