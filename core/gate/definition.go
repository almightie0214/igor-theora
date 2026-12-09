package gate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

const Filename = "theora.gate.json"

type Definition struct {
	Prepare []string `json:"prepare"`
	Checks  []Check  `json:"checks"`
}

// Check runs on every candidate when Paths is empty. Otherwise it runs only
// when a changed file is at or below one of its repository-relative paths.
type Check struct {
	Run   string   `json:"run"`
	Paths []string `json:"paths,omitempty"`
}

func ParseDefinition(name string, data []byte) (Definition, error) {
	d := Definition{Prepare: []string{}}
	if err := fileio.DecodeJSON(name, data, &d, true); err != nil {
		return d, err
	}
	if d.Prepare == nil {
		return d, fmt.Errorf("%s: prepare must be an array", name)
	}
	// The gate's top-level keys are case-sensitive. Go matches struct tags folded.
	for key := range fileio.JSONMemberOffsets(data) {
		if key != "checks" && key != "prepare" {
			return d, fmt.Errorf("%s: unknown gate field %q", name, key)
		}
		if key == "checks" && d.Checks == nil {
			return d, fmt.Errorf("%s: checks must be an array", name)
		}
	}
	for i := range d.Checks {
		for j, p := range d.Checks[i].Paths {
			if p = strings.ReplaceAll(strings.TrimSpace(p), `\`, "/"); p != "" {
				p = path.Clean(p)
			}
			d.Checks[i].Paths[j] = p
		}
	}
	if err := d.validate(); err != nil {
		return d, fmt.Errorf("%s: %w", name, err)
	}
	return d, nil
}

func (d Definition) validate() error {
	if len(d.Checks) == 0 {
		return errors.New("gate requires at least one check")
	}
	for _, cmd := range d.commands() {
		if strings.TrimSpace(cmd) == "" {
			return errors.New("empty gate command")
		}
	}
	for _, c := range d.Checks {
		for _, p := range c.Paths {
			if p == "" || p == ".." || strings.HasPrefix(p, "../") || path.IsAbs(p) || strings.Contains(p, ":") {
				return fmt.Errorf("check path %q must be relative to the repository root", p)
			}
		}
	}
	return nil
}

func (d Definition) commands() []string {
	commands := slices.Clone(d.Prepare)
	for _, c := range d.Checks {
		commands = append(commands, c.Run)
	}
	return commands
}

// plan keeps the checks without paths and those covering a changed file,
// under either name of a rename. The rest are skipped.
func (d Definition) plan(changes []snapshot.Change) (run []CheckResult, skipped []string) {
	run = d.preparePlan()
	for _, c := range d.Checks {
		if len(c.Paths) == 0 || slices.ContainsFunc(changes, func(ch snapshot.Change) bool {
			return c.covers(ch.Path) || (ch.OldPath != "" && c.covers(ch.OldPath))
		}) {
			run = append(run, CheckResult{Stage: "checks", Command: c.Run})
		} else {
			skipped = append(skipped, c.Run)
		}
	}
	return run, skipped
}

func (d Definition) preparePlan() (run []CheckResult) {
	for _, cmd := range d.Prepare {
		run = append(run, CheckResult{Stage: "prepare", Command: cmd})
	}
	return run
}

// covers matches whole path segments. Git paths are compared case-insensitively
// because a definition written on Windows may differ in case from the tree.
func (c Check) covers(name string) bool {
	name = strings.ToLower(name)
	for _, p := range c.Paths {
		p = strings.ToLower(p)
		if p == "." || name == p || strings.HasPrefix(name, p+"/") {
			return true
		}
	}
	return false
}

func (d Definition) scoped(name string) bool {
	return slices.ContainsFunc(d.Checks, func(c Check) bool { return c.covers(name) })
}

// missingPaths lists check paths absent from a materialized tree.
func (d Definition) missingPaths(dir string) []string {
	var missing []string
	for _, c := range d.Checks {
		for _, p := range c.Paths {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(p))); err != nil && !slices.Contains(missing, p) {
				missing = append(missing, p)
			}
		}
	}
	return missing
}

const initContract = `읽기 전용 도구로 저장소를 조사해 theora.gate.json을 작성한다. 틀은 {"prepare": [], "checks": [{"run": "", "paths": []}]} 이다.
prepare에는 깨끗한 폴더에서 의존성을 설치하는 명령을 넣는다. checks의 run은 검사 명령이다. 모두 ` + sandbox.ShellName + `에서 저장소 루트를 현재 폴더로 실행한다.
검사 명령에 고정 시간 제한을 두지 않는다. 도구에 기본 시간 제한이 있으면 끈다(예: go test -timeout=0). 하네스는 출력과 자원 입출력 모두에 진전이 없을 때만 검사를 중단한다.
검사 폴더는 base(또는 후보)의 내보낼 파일과 그 커밋 하나를 가진 git 저장소다. git 저장소를 새로 만들거나 VCS 기록을 끄는 명령을 넣지 않는다.
gate는 바뀐 곳만 검사한다. paths가 없는 검사는 판정마다 늘 돈다. 여기에는 몇 분 안에 끝나는 저장소 전체 확인(빌드·컴파일·타입 검사·린트)만 넣고, 전체 테스트 묶음을 paths 없이 넣지 않는다.
테스트는 영역별로 나눠 각각 검사로 만들고, paths에 그 검사가 확인하는 소스와 테스트의 경로(저장소 루트 기준 폴더나 파일, / 구분)를 적는다. 바뀐 파일이 paths의 경로 아래에 있을 때만 그 검사가 돈다.
여러 영역이 쓰는 공용 코드는 그것을 쓰는 영역 검사들의 paths에도 넣는다. 모든 소스 경로가 어느 검사의 paths에 들어가게 한다. 저장소 전체가 몇 분 안에 테스트되면 paths에 "."를 적는다.
paths의 경로는 base에 실제로 있어야 한다.
report status를 done으로 하고 summary에는 채운 JSON 객체 하나만 적는다.`

// Generate retries rejected proposals in fresh read-only sessions. Operational
// errors return immediately. Each proposal must prepare a clean copy of the base.
func Generate(ctx context.Context, work, base string, d Deps) (Definition, error) {
	const task = "저장소의 내보내기 검사 정의를 작성한다."
	brief := task
	var previous string
	for {
		res, err := d.readSession(ctx, work, "gate-init", session.Session{Contract: initContract, Brief: brief})
		if err != nil {
			return Definition{}, err
		}
		def, key, reason, err := proposal(ctx, res, base, d)
		if err != nil || reason == "" {
			return def, err
		}
		if key == previous {
			return def, fmt.Errorf("gate initialization made no progress: %s", reason)
		}
		previous = key
		brief = task + "\n\n# Handoff\n" + reason
	}
}

func proposal(ctx context.Context, res session.Result, base string, d Deps) (Definition, string, string, error) {
	defer d.EnterCheck("")()
	if res.Report == nil || res.Report.Status != "done" {
		why := fmt.Sprintf("no gate definition (%s)", res.Reason)
		if res.Report != nil {
			why += ": " + res.Report.Status + " " + res.Report.Summary
		}
		return Definition{}, why, why, nil
	}
	def, err := ParseDefinition("gate-init report.summary", []byte(res.Report.Summary))
	if err != nil {
		return def, err.Error(), err.Error(), nil
	}
	var v Verdict
	err = d.withSnapshot(ctx, base, base, func(dir string) error {
		if missing := def.missingPaths(dir); len(missing) > 0 {
			v.Reason = "check paths not in base: " + strings.Join(missing, ", ")
			return nil
		}
		if len(def.Prepare) == 0 {
			return nil
		}
		return d.check(ctx, dir, def.preparePlan(), judgeCandidate, &v)
	})
	handoff := v.Reason
	if handoff != "" && len(v.Checks) > 0 {
		handoff += "\n" + v.Checks[len(v.Checks)-1].Tail
	}
	return def, v.Reason, handoff, err
}
