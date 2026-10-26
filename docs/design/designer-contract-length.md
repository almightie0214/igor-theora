# 설계자 계약 길이 준수

## 0. 결과와 근거
first-run-setup/roles-empty의 gate-13071-16:182–184에 TestRoleFiles/RoleContractsLengthAndContent 실패(20,195 characters; want at most 20000)가 기록됐다. 구현자의 좁은 재검사도 같은 실패였으며 후보가 core/agent와 roles/designer를 바꾸지 않았다는 diff 보고가 있다. 환경 장애나 flake로 취급하지 않는다.

## 1. 변경과 제외
roles/designer/agent.md와 theora.md의 중복 표현·군더더기만 축약한다. agent.md의 4,000–20,000 rune 및 두 파일 합계 20,000 rune 이하를 지킨다. 역할의 의미·의무·권한·사람 결정 경계·거부 조건은 유지한다. 검사 상한, 테스트 단언, gate, 설정, 도구 허용 목록, DESIGN은 바꾸지 않는다. tools.md나 skill로 규칙을 옮겨 길이 검사를 우회하지 않는다. 코드의 새 안내를 전제로 계약을 삭제하지 않는다.

## 2. Task
contract-text: DESIGN §3.2·§3.3·§12.1·§12.6, OPERATOR-BRIEF §2 및 기존 TestRoleFiles를 읽는다. 허용 경로는 roles/designer/agent.md, roles/designer/theora.md다. 완료 조건은 기존 TestRoleFiles/RoleContractsLengthAndContent의 길이·필수 내용·금지 내용 검사와 TestRoleFiles 전체가 단언 변경 없이 통과하고, 독립 리뷰가 축약 전후의 의미와 권한 보존을 확인하는 것이다. 잘못된 역할 계약 및 금지 문구의 기존 거부 단언을 유지한다. 구현자는 go test ./core/agent -run '^TestRoleFiles$' -count=1을 직접 실행하고 git diff --check로 공백 오류를 확인한다. 기존 검사는 현재 실패하는 결함 탐지 검사이므로 사전 통과 checks로 주장하지 않는다. 전체 검사·vet·gate는 엔진이 수행한다.