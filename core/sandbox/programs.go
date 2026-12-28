package sandbox

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

func ShellAdvice() string {
	return lang.Say("셸은 기본으로 샌드박스에서 실행한다. 네트워크는 웹 규칙과 판정을 거치며 프록시를 거치지 않는 SSH·직접 TCP 연결은 막힌다. ") + WindowsShellAdvice()
}

func WindowsShellAdvice() string {
	return lang.Say("shell, read, search, write, edit의 상대 경로는 현재 작업 폴더 기준이다. 루트에서 실행할 때는 dir를 생략하고 Windows에 없는 /app 같은 경로를 쓰지 않는다. Windows 샌드박스에서는 Schannel 기반 HTTPS를 사용할 수 없다. Python의 tempfile.TemporaryDirectory()는 워커 전용 TEMP를 사용한다. 저장소 안에서는 환경에 따라 os.mkdir(..., 0o700)이 거부될 수 있으므로 TEMP 아래에 만든다. 전용 폴더의 최상위 목록은 볼 수 없다.")
}

func (p *Policy) profilePrograms(profile string, secrets []string) (string, error) {
	protected := slices.Concat(secrets, p.Private, []string{filepath.Join(profile, ".theora")})
	blocks, err := resolvedRoots(protected)
	if err != nil {
		return "", err
	}
	writable, err := resolvedRoots(p.AllowWrite)
	if err != nil {
		return "", err
	}
	root, err := resolved(profile)
	if err != nil {
		return "", err
	}
	var skipped []string
	for _, path := range programPaths(profile) {
		real, err := filepath.EvalSymlinks(config.ToolReadDir(path))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		info, err := os.Stat(real)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			continue
		}
		name := normalizedRoot(real)
		if !underRoot(name, normalizedRoot(root)) || overlapsRoot(name, blocks) {
			skipped = append(skipped, path)
			continue
		}
		if !overlapsRoot(name, writable) && !slices.Contains(p.ReadOnly, real) {
			p.ReadOnly = append(p.ReadOnly, real)
		}
	}
	if len(skipped) > 0 {
		return lang.Say("샌드박스 읽기 허락에서 제외한 프로필 폴더: %s", strings.Join(skipped, ", ")), nil
	}
	return "", nil
}
func programPaths(profile string) []string {
	paths := filepath.SplitList(os.Getenv("PATH"))
	uv := filepath.Join(profile, ".local", "share", "uv", "python")
	if runtime.GOOS == "windows" {
		uv = filepath.Join(profile, "AppData", "Roaming", "uv", "python")
	}
	paths = append(paths, uv, os.Getenv("UV_PYTHON_INSTALL_DIR"))
	return slices.DeleteFunc(paths, func(path string) bool {
		return !filepath.IsAbs(path) || !underRoot(normalizedRoot(path), normalizedRoot(profile))
	})
}
