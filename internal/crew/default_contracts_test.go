package crew

import (
	"path/filepath"
	"strings"
	"testing"
)

// The normal bootstrap loader must find every shipped Role in the repository;
// a test-created contract cannot establish production supply completeness.
func TestDefaultRuntimeRoleContracts(t *testing.T) {
	var selected []RoleID
	wanted := map[RoleID]OutputContract{}
	for _, role := range DefaultRoles() {
		selected = append(selected, role.ID)
		wanted[role.ID] = role.Output
	}
	contracts, err := LoadRoleContracts(filepath.Join("..", ".."), selected)
	if err != nil {
		t.Fatal(err)
	}
	if len(contracts) != len(selected) {
		t.Fatal("missing production Role contract")
	}
	for _, c := range contracts {
		output, ok := wanted[c.Role]
		if !ok || !strings.Contains(c.Content, string(output)) {
			t.Fatal("Role output contract is absent", c.Role)
		}
		delete(wanted, c.Role)
	}
	if len(wanted) != 0 {
		t.Fatal("production Role supply incomplete", wanted)
	}
}

// Exercise shipped instructions through the production loader. This guards
// instruction delivery and its safety boundaries, not a model's judgment.
func TestDefaultReviewAndRecoveryEvidenceGuidance(t *testing.T) {
	contracts, err := LoadRoleContracts(filepath.Join("..", ".."), []RoleID{RoleReviewer, RoleConductor})
	if err != nil {
		t.Fatal(err)
	}
	wanted := map[RoleID][]string{
		RoleReviewer: {
			"외부 출처 URL에 접근할 수 없다는 이유만으로 검토를 중단하지 않는다",
			"코드·테스트 근거로 수용 조건을 판단할 수 있으면",
			"해석을 바로잡는 사용자 설명은 참고 입력",
			"실질 변경은 Flow의 승인된 요구사항 변경 채택",
			"어떤 수용 조건의 판단이 막혔는지",
			"현재 근거로 대체할 수 없는",
			"pass는 검토한 exact 입력에서 남은 actionable finding이 없을 때만",
		},
		RoleConductor: {
			"외부 출처 URL의 접근 실패만으로",
			"기존 Investigation",
			"검증된 continuation 또는 safe fresh",
			"다음 행동의 owner와 해소·재평가 조건",
			"실제 사용자 선택이 필요한 경우에만 user_decision",
			"unknown effect 해제",
			"같은 외부 효과의 맹목적인 재실행을 허용하지 않는다",
			"과거에 봉인된 stop·user_decision",
			"후속 행동은 현재 owner의 명령·재검증 경로",
		},
	}
	for _, contract := range contracts {
		for _, required := range wanted[contract.Role] {
			if !strings.Contains(contract.Content, required) {
				t.Errorf("production %s contract omitted %q", contract.Role, required)
			}
		}
		delete(wanted, contract.Role)
	}
	if len(wanted) != 0 {
		t.Fatal("production guidance Role missing", wanted)
	}
}
