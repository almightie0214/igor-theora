# 경로를 지운 빌드에서도 정책 검사가 표준 패키지를 찾는다

## 0. 결과
사용자의 처음 요청은 “지금 태스크 막힌게 몇개 있더라. 확인하고 대응해줘”다. advisor/question-guidance, usage-analysis/quota-analysis, usage-analysis/usage-surface의 공통 gate 원인을 고치고 기존 기능 작업을 이어가게 한다. 기존 worktree-build-cache의 -trimpath와 링크 시점 계약 루트 주입 방향, gate 단언과 독립 리뷰를 유지한다. 운영 설정·DB·부모 프로세스를 수정하지 않는다.

## 1. 부족한 것
2026-10-29 운영 세션이 직접 실행한 `go test -trimpath ./core/policy -run TestRepositoryPolicy/(PolicyImports|PolicyNoDirectClock) -count=1`은 GOROOT 없이 exit 1이고, `GOROOT=(go env GOROOT)`를 해당 명령 프로세스에만 지정하면 동일 소스가 exit 0이다. 원문은 .theora/evidence/blocked-tasks-20261029/policy-without-goroot.txt와 policy-with-goroot.txt다. 구현자는 이 운영 경로를 읽지 않고 임시 환경에서 재현한다.

원인은 core/policy/source_contract_test.go의 build.Default.Import와 importer.Default가 초기화 때의 GOROOT에 의존하는데 -trimpath 테스트 바이너리에는 기본 GOROOT가 없다는 것이다. import 판정과 시간 상수 타입 해석이 같은 원인을 공유한다. core/gate.Environment는 GOROOT를 상속하지 않으므로 부모 환경값만 바꾸는 것은 해결이 아니다. 이전 gate 16600,16602,16619에서 fmt/context/go/parser import 오판과 constant test wallclock call 미검출이 함께 관측됐다.

## 2. 방법
정책 검사의 테스트 준비가 실제 선택된 Go 도구체인 루트를 확보하게 하는 가장 작은 수리로 한정한다. 현재 runtime/build 컨텍스트에 유효한 루트가 있으면 그대로 사용한다. -trimpath로 루트가 없는 go test 실행에서는 Go가 보장하여 테스트 PATH 맨 앞에 넣는 선택 도구체인의 GOROOT/bin에서 루트를 확인할 수 있다. 설치된 Go의 `src/cmd/go/internal/test/test.go` 문서와 `src/cmd/go/internal/base/env.go`의 AppendPATH가 이 보장을 명시한다. 임의로 PATH 전체나 고정 C: 경로를 뒤지거나 다른 도구체인으로 대체하지 않는다. 준비가 실패하면 원인을 명시해 실패한다.

같은 준비 결과가 표준 import 검사와 importer.Default의 타입 해석 양쪽에 도달해야 한다. 테스트 환경이나 기존 표준 build 컨텍스트를 일시 조정한다면 기존 값을 정리 시 복구하고 병렬 테스트와 충돌하지 않게 한다. 새 production 기능·프로세스 실행·의존 패키지·설정·환경 allowlist 확장·전역 설정 저장·우회 래퍼를 만들지 않는다. 기존 실제 프로세스 허용 파일 4개를 유지한다. 검사 단언을 약화하거나 건너뛰거나 -trimpath를 끄지 않는다.

## 3. Task
### policy-root — 정책 검사의 도구체인 준비를 바로잡는다
읽기: 이 설계 §0~§2, DESIGN §3.2~§3.4와 §6.6. production 추가 없음. core/policy/contracts_test.go와 source_contract_test.go에서 기존 TestRepositoryPolicy 준비와 두 소비 지점을 함께 고친다. 필요하면 같은 디렉터리의 test 파일을 정리한다. DESIGN §3.3~§3.4에는 정책 검사 도구체인 준비의 현재 계약을 짧게 반영한다. 기존 TestRepositoryPolicy의 표준 import 허용·잘못된 import 거부·시간 상수 검출 단언을 유지하고, 루트 누락/잘못된 준비 경계는 같은 계약의 작은 표로 다룬다. 정상 비-trimpath 검사와 GOROOT 없는 -trimpath 실행 양쪽을 실제로 확인한다. 전체 검사는 gate가 한다. 필수 checks는 []다. 후보 gate가 실제 -trimpath 명령으로 core/policy를 검사한 원문과 독립 리뷰 PASS가 필요하다.

allowed: core/policy/contracts_test.go, core/policy/source_contract_test.go, docs/core/design/03-budgets.md, docs/core/TESTS.md.
touches: core/policy/contracts_test.go, core/policy/source_contract_test.go, docs/core/design/03-budgets.md.
deps: 없음.
checks: [].

brief — 이유: -trimpath가 지운 기본 도구체인 루트를 두 정책 소비자가 가정한다. 결과: 같은 표준 import와 시간 상수를 정확히 판정한다. 방법: 기존 테스트 준비에서 선택된 도구체인을 확인하고 두 소비자에 함께 적용한다.