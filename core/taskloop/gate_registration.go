package taskloop

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

func gateInstructions() string {
	return lang.Say(`프로젝트 계약의 빌드·검사 명령으로 theora.gate.json을 작성한다. 계약에 검사 명령이 없거나 모자라면 사람과 정한다. 틀은 {"prepare": [], "checks": [{"run": "", "paths": []}]} 이다.
prepare에는 깨끗한 폴더에서 의존성을 설치하는 명령을 넣는다. checks의 run은 검사 명령이다. 모두 %s에서 저장소 루트를 현재 폴더로 실행한다.
검사 명령에 고정 시간 제한을 두지 않는다. 도구에 기본 시간 제한이 있으면 끈다(예: go test -timeout=0). 하네스는 출력과 자원 입출력 모두에 진전이 없을 때만 검사를 중단한다.
검사 폴더는 base(또는 후보)의 내보낼 파일과 그 커밋 하나를 가진 git 저장소다. git 저장소를 새로 만들거나 VCS 기록을 끄는 명령을 넣지 않는다.
gate는 바뀐 곳만 검사한다. paths가 없는 검사는 판정마다 늘 돈다. 여기에는 몇 분 안에 끝나는 저장소 전체 확인(빌드·컴파일·타입 검사·린트)만 넣고, 전체 테스트 묶음을 paths 없이 넣지 않는다.
테스트는 영역별로 나눠 각각 검사로 만들고, paths에 그 검사가 확인하는 소스와 테스트의 경로(저장소 루트 기준 폴더나 파일, / 구분)를 적는다. 바뀐 파일이 paths의 경로 아래에 있을 때만 그 검사가 돈다.
여러 영역이 쓰는 공용 코드는 그것을 쓰는 영역 검사들의 paths에도 넣는다. 모든 소스 경로가 어느 검사의 paths에 들어가게 한다. 저장소 전체가 몇 분 안에 테스트되면 paths에 "."를 적는다.
paths의 경로는 base에 실제로 있어야 한다.
검사를 직접 돌려 확인하지 않아도 된다. 등록하면 써라가 깨끗한 사본에서 준비 명령과 검사 명령을 모두 돌려 확인하고, 통과하지 않으면 까닭을 알린다.`, sandbox.ShellName)
}

type Registration struct {
	ContractName string
	Contract     gitops.Object
	Commit       string
	repo         string
	location     string
	gate         gitops.Object
}

// Resolve the branch once per preview or approval. Read the gate and the
// first regular contract in the requested order from that exact commit.
func (g Task) ReadRegistration(ctx context.Context, preview int, contracts ...string) (Registration, error) {
	var reg Registration
	location := lang.Say("base %s", g.Base)
	cmd, err := gitops.ProjectCommand(ctx, g.Repo, "cat-file", gitops.BatchFormat)
	if err != nil {
		return reg, err
	}
	found, err := gitops.ReadObjects(cmd, func(asked []gitops.Object) (string, int) {
		if len(asked) == 0 {
			return "refs/heads/" + g.Base + "^{commit}", 0
		}
		if asked[0].ID == "" {
			return "", 0
		}
		if len(asked) == 1 {
			return asked[0].ID + ":" + gate.Filename, -1
		}
		files := asked[2:]
		n := len(files)
		if n > 0 {
			if file := files[n-1]; file.Mode == "100644" || file.Mode == "100755" {
				reg.ContractName, reg.Contract = contracts[n-1], file
				return "", 0
			}
		}
		if n == len(contracts) {
			return "", 0
		}
		return asked[0].ID + ":" + contracts[n], preview
	})
	if err != nil {
		return reg, lang.Errorf("%s 확인 실패: %w", location, err)
	}
	if found[0].ID == "" {
		return reg, lang.Errorf("%s 확인 실패: 브랜치가 없음", location)
	}
	reg.repo, reg.location, reg.Commit, reg.gate = g.Repo, location, found[0].ID, found[1]
	return reg, g.checkExclusions(ctx, reg.Commit)
}

// Check paths only after the caller has accepted the contract. A changed
// contract invalidates the approval before any gate diagnostic applies.
func (r Registration) GateText(ctx context.Context) (string, error) {
	if r.gate.Mode != "100644" && r.gate.Mode != "100755" {
		return "", missingGateInstructions(r.location, lang.Say("base에 커밋한 뒤"))
	}
	data := r.gate.Data
	paths, err := registrationGatePaths(data)
	if err != nil {
		return "", err
	}
	if len(paths) > 0 {
		cmd, err := gitops.ProjectCommand(ctx, r.repo, "ls-tree", "-rtz", "--full-tree", "--name-only", r.Commit)
		if err != nil {
			return "", err
		}
		out, err := cmd.Output()
		if err != nil {
			return "", lang.Errorf("%s의 검사 경로 조회 실패: %w", r.location, err)
		}
		for path := range strings.SplitSeq(string(out), "\x00") {
			delete(paths, path)
		}
		if len(paths) != 0 {
			return "", lang.Errorf("%s에 검사 경로 %q 없음 (%s의 paths)", r.location, slices.Sorted(maps.Keys(paths))[0], gate.Filename)
		}
	}
	return string(data), nil
}

func (g Task) ReadFolderGate() (string, error) {
	root, err := os.OpenRoot(g.Repo)
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := root.Lstat(gate.Filename)
	if errors.Is(err, os.ErrNotExist) {
		return "", missingGateInstructions(lang.Say("폴더 루트"), lang.Say("폴더 루트에 작성한 뒤"))
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", lang.Errorf("폴더 루트의 %s 파일은 일반 파일이어야 함", gate.Filename)
	}
	data, err := root.ReadFile(gate.Filename)
	if err != nil {
		return "", err
	}
	paths, err := registrationGatePaths(data)
	if err != nil {
		return "", err
	}
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		_, err := root.Lstat(filepath.FromSlash(path))
		if errors.Is(err, os.ErrNotExist) {
			return "", lang.Errorf("폴더 루트에 검사 경로 %q 없음 (%s의 paths)", path, gate.Filename)
		}
		if err != nil {
			return "", lang.Errorf("검사 경로 %q 조회 실패: %w", path, err)
		}
	}
	return string(data), nil
}

func registrationGatePaths(data []byte) (map[string]struct{}, error) {
	definition, err := gate.ParseDefinition(gate.Filename, data)
	if err != nil {
		return nil, lang.Errorf("검사 정의 형식 오류: %w", err)
	}
	paths := map[string]struct{}{}
	for _, check := range definition.Checks {
		for _, path := range check.Paths {
			if path != "." {
				paths[path] = struct{}{}
			}
		}
	}
	return paths, nil
}

func missingGateInstructions(location, action string) error {
	return lang.Errorf("%s에 검사 정의 파일 %s 없음. %s 다시 등록.\n%s", location, gate.Filename, action, gateInstructions())
}
