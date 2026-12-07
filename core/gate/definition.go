package gate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
)

const Filename = "theora.gate.json"

var ErrNoProgress = errors.New("gate initialization made no progress")

type Definition struct {
	Prepare []string `json:"prepare"`
	Checks  []string `json:"checks"`
}

func ParseDefinition(data []byte) (Definition, error) {
	d := Definition{Prepare: []string{}}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return d, err
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		v := fields[key]
		var dst *[]string
		switch key {
		case "checks":
			dst = &d.Checks
		case "prepare":
			dst = &d.Prepare
		default:
			return d, fmt.Errorf("unknown gate field %q", key)
		}
		if bytes.Equal(v, []byte("null")) {
			return d, fmt.Errorf("%s must be a command array", key)
		}
		if err := json.Unmarshal(v, dst); err != nil {
			return d, err
		}
	}
	return d, d.validate()
}

func (d Definition) validate() error {
	if len(d.Checks) == 0 {
		return errors.New("gate requires at least one check")
	}
	for _, cmd := range slices.Concat(d.Prepare, d.Checks) {
		if strings.TrimSpace(cmd) == "" {
			return errors.New("empty gate command")
		}
	}
	return nil
}

const initContract = `읽기 전용 도구로 저장소를 조사해 theora.gate.json을 작성한다. 틀은 {"prepare": [], "checks": []} 이다.
prepare에는 깨끗한 폴더에서 의존성을 설치하는 명령, checks에는 빌드·테스트 명령을 넣는다. 모두 ` + sandbox.ShellName + `에서 실행한다.
report status를 done으로 하고 summary에는 채운 JSON 객체 하나만 적는다.` +
	"\n하네스는 턴마다 마지막 도구 출력 끝에 사용량 줄(`usage:` 입력 토큰/창 크기, 압축 한도 대비 %, 세션 누적 토큰과 캐시 비중, 경과 시간)을 붙인다."

// Generate retries rejected proposals in fresh read-only sessions. Operational
// errors return immediately. Preparation is verified against the base snapshot.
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
			return def, fmt.Errorf("%w: %s", ErrNoProgress, reason)
		}
		previous = key
		brief = task + "\n\n# Handoff\n" + reason
	}
}

func proposal(ctx context.Context, res session.Result, base string, d Deps) (Definition, string, string, error) {
	if res.Report == nil || res.Report.Status != "done" {
		why := fmt.Sprintf("no gate definition (%s)", res.Reason)
		if res.Report != nil {
			why += ": " + res.Report.Status + " " + res.Report.Summary
		}
		return Definition{}, why, why, nil
	}
	def, err := ParseDefinition([]byte(res.Report.Summary))
	if err != nil {
		return def, err.Error(), err.Error(), nil
	}
	v, err := verify(ctx, Input{Base: base, Candidate: base, Definition: def}, d, true)
	if err != nil {
		return def, "", "", err
	}
	if v.Reason != "" {
		c := v.Checks[len(v.Checks)-1]
		return def, v.Reason, v.Reason + "\n" + c.Tail, nil
	}
	return def, "", "", nil
}
