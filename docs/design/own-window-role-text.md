# 설계자 역할 문서가 기존 길이 제한을 지킨다

## 결과와 근거
own-window/window-host의 gate run 13101 및 구현자의 단독 검사 보고는 designer 계약 합계 20195 > 20000 실패를 기록했다. core/agent/contract_role_files_test.go:297–311은 두 문서의 rune 합계를 검사한다. DESIGN §12.1의 기존 제한과 역할의 의미를 함께 지킨다.

## 범위
roles/designer/agent.md의 중복·장황한 표현만 축약한다. 권한·금지·거부 조건·작업 순서·필수 검사·증거 의무는 그대로다. 규칙 이동, 새 기능, 테스트·상한·설정 변경은 제외한다. 독립 리뷰에서 축약 전후 규칙을 대조한다.

## Task
contract-text는 DESIGN §12.1·§12.4·§12.6 및 §3.3을 읽는다. allowed와 touches는 roles/designer/agent.md 하나이며 deps는 없다. 기존 TestRoleFiles/RoleContractsLengthAndContent의 길이 실패가 사라지고 TestRoleFiles 전체의 내용·역할 경계 검사가 유지되어야 한다. 새 입력 처리나 외부 계약이 없으므로 새 테스트는 만들지 않는다. 구현자는 go test ./core/agent -run ^TestRoleFiles$ -count=1 및 git diff --check를 실행하고 실제 결과를 기록한다. 문서만 바꾸므로 gofmt·Go 구조 검사 대상은 없다. 전체 검사는 gate가 한다.