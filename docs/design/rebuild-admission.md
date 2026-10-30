# 재빌드 판정의 과거 Task별 Git 반복을 없앤다

## 0. 결과

사용자의 처음 요청은 “왜 시작을 안하지? 이상하네.”였고, 시작 뒤 “지금은 시작했는데, 엄청 오래걸렸어.”라고 알렸다. 이어 “9분이나 걸린 원인을 더 파악해봐.”, “일단 시간이 오래걸리든 짧게 걸리든 그건 수정하는게 맞아. 태스크 잡아줘”라고 요청했다.

엔진 시작·교체 뒤 첫 Task 배정 전에 재빌드 판정이 과거 완료 Task마다 Git 프로세스를 반복 실행하는 비용을 없앤다. 처리할 새 교체 시점 병합이 같은 경우 이미 바이너리에 포함된 과거 Task가 늘어도 Git 호출 수가 그 수에 비례하여 늘지 않는다. 현재 재빌드 시점·오류 처리·바이너리 의존 계약은 유지한다.

## 1. 부족한 것과 근거

- 운영 로그: 2026-10-31 02:45:13 프로젝트 참가, 02:46:00 재빌드 초기화 경고, 02:54:25 첫 prepare, 02:54:32 implement. 참가부터 prepare까지 9분 12초다. 당시 내부 구간별 계측이 없어 이 시간 전부를 한 함수에 귀속했다고 주장하지 않는다.
- 당시 실행 revision은 `4a0536132508948dc7a32aa787c53dd5ab98c16f`, 통합 head는 `a9d193f863c3cfa380c955d244d31b5753b6dbb2`다. 둘의 차이는 위키 문서이며 기존 `BuildChanged` 실제 호출 결과는 false였다.
- `core/engine/scheduler.go`의 schedule은 admit 전에 checkRebuild를 동기 호출한다. `core/engine/rebuild.go`의 checkBuildHead → unbuiltSwitch → switchCommit은 이미 바이너리에 포함된 Task까지 매번 조사한다. 현재 1,394개 일반 Task 중 1,214개가 이 순회 조건에 들어가며, 대부분 각각 두 번의 IsAncestor로 총 2,428번의 Git 실행을 만든다. 이미 처리된 이력의 크기가 배정 전 비용을 결정하는 구조가 결함의 원인이다.
- 별도 읽기 전용 재현 결과: graph 읽기 109.6198ms, 두 head의 BuildChanged는 false·34.3399ms, 동일 후보 순회는 1,214개·Git 2,428회·변경 없음·3분 16.4872658초였다(probe-output.txt). 실제 호출 수와 분 단위 비용을 확인했지만 당시 전체 9분의 구간별 귀속은 미확정이다.
- 같은 판정 함수는 일반 Tick과 호스트 CanSwitch가 공유한다. 문서만 추가된 head에서 buildTried는 바뀌지 않으며 같은 head의 Goal 완료도 다시 판정해야 하므로, head 하나만 캐시하거나 검사 간격·상한을 붙이는 해결은 부적절하다.
- 로컬 증거는 `.theora/evidence/start-delay-20261031/`의 timeline.jsonl, probe.go, probe-output.txt에 있다. 운영 DB는 읽기 전용으로 조사했다. probe는 실제 Git 구현으로 동일한 후보 순회를 따로 실행하며 운영 엔진의 전체 9분을 계측한 것은 아니다. 이 로컬 경로의 접근을 구현자 필수 검사로 요구하지 않는다.

## 2. 방법과 경계

과거 Task별 도달 가능성 조회를 반복하기 전에 판정 head에 포함되고 마지막 빌드 시도 revision에는 포함되지 않은 commit 범위를 Git에서 일괄 읽고, 기존 교체 시점 Task 후보와 교차하여 실제 미처리 후보만 판정한다. 기존 Git 소비 경계와 읽기 전용 명령 경로를 재사용하고, 필요한 실제 Git 의미 검증은 기존 gitops 소유 계약에 둔다. 동등하게 작은 방법이 있으면 위 결과와 현재 계약을 만족하는 방법을 택한다.

Goal done 또는 switch_on_merge인 비비교 Task, 판정 head 포함 관계, 마지막 시도에 미포함, 그 시도부터 해당 완료 commit까지의 BuildChanged라는 조건을 모두 유지한다. 판정 head 전체의 최종 diff만 보고 생략하면 중간 코드 변경과 되돌림 등의 경우 기존 완료 시점을 놓칠 수 있으므로 대체 판정으로 쓰지 않는다. head가 움직이지 않은 Goal review PASS, 문서 Goal 완료와 다른 Goal 중간 코드 병합의 앞뒤 순서, 갈라진 head, 실패 head skip, 재시작도 유지한다. Git 조회 실패는 기존 WARN·예약 재시도로 돌아가며 부분 결과를 성공으로 취급하지 않는다.

새 영속 표식·DB schema·설정·polling·대기 상한·무조건 성공·별도 재빌드 writer를 추가하지 않는다. 운영 DB·자격·선택 상태를 검증용으로 변경하지 않는다. 재빌드 시점 자체를 바꾸거나 전체 시작 지연의 다른 원인을 이 Task에 함께 넣지 않는다.

관련 Goal `unbounded-runs`는 실행·규모 한도 제거를 소유하고 이 Task는 재빌드 판정 비용만 소유한다. 완료된 drop-run-allowance의 §15와 미완료 jev-spending의 §15 변경을 읽고 현재 계약을 보존한다. 기능상 선행은 없으므로 새 deps를 붙이지 않으며 필요한 파일 충돌은 엔진의 기존 절차로 처리한다.

## 3. Task

### batch-switch — 재빌드 판정에서 과거 Task별 Git 반복을 없앤다

production 약 200줄 이내의 한 Task다. 읽기: 이 설계 §0–§2, DESIGN §3.2–§3.5·§9.1·§9.3·§15.3–§15.4, IMPLEMENTER-BRIEF §1–§2와 기존 Rebuild 계약. 부족한 것: §1의 배정 전 과거 이력별 외부 프로세스 반복. 위 일괄 판정으로 공통 소유 함수에서 수정해 일반 Tick·시작 후 첫 판정·호스트 CanSwitch에 함께 적용하고 DESIGN §15.4를 현재 동작과 이유로 고친다. 새 의존성이나 독립 상태 계층을 만들지 않는다.

완료 조건:

1. 이미 바이너리에 포함된 완료 Task를 1개와 1,200개로 달리해도 동일한 미처리 후보에 대한 Git 조회 수가 과거 Task 수에 비례하지 않음을 기존 Rebuild 계약의 주입 Git 호출 기록으로 확인한다. 문서 head 뒤 첫 판정과 반복 판정, 일반 Tick과 CanSwitch가 같은 결과를 내는 것을 확인한다. 벽시계 임계값이나 운영 DB 성능을 필수 검사로 삼지 않는다.
2. 미처리 코드 완료/switch_on_merge는 빌드하고, 비교 candidate·진행 중 Goal의 중간 병합·문서만인 완료는 기존 규칙대로 처리한다. 같은 head의 Goal review PASS, 문서 완료와 중간 코드 병합의 순서, 최종 tree diff가 중간 완료 시점의 diff를 대신할 수 없는 경우, 갈라진 계보·재시작·실패 head skip을 기존 Rebuild 표에서 확인한다.
3. 일괄 조회·실제 후보 판정의 오류와 취소는 기존 실패 정책을 유지한다. 조회 오류 뒤 재시도 기한 전 중복 조회·WARN이 없고, 기한 뒤 정상 재판정한다. switch_on_merge의 실행 바이너리 포함 조건은 유지한다. 실제 Git의 도달 가능성 의미를 새로 사용하면 기존 core/gitops/smoke_test.go의 소유 계약에서 한 번 검증한다.
4. 구현자가 변경 경계의 집중 검사를 직접 실행하고 원문을 남긴다. 기존 계약을 중복한 새 최상위 테스트 대신 Rebuild 계약의 식별 가능한 표 행을 보강하고 TESTS.md의 해당 설명을 갱신한다. 전체 검사는 gate가 한다. gate와 독립 리뷰 뒤 엔진이 병합한다.

allowed: core/engine/rebuild.go, core/engine/git_contract.go, core/engine/fake_git_test.go, core/engine/contract_rebuild, core/engine/contracts_test.go, core/gitops/ancestor.go, core/gitops/build.go, core/gitops/smoke_test.go, docs/core/design/15-engine.md, docs/core/TESTS.md.

touches: core/engine/rebuild.go, core/engine/fake_git_test.go, core/engine/contract_rebuild_goal_test.go, docs/core/design/15-engine.md, docs/core/TESTS.md.

deps: [].

checks: [].

brief — 이유: 이미 처리된 완료 이력마다 Git을 두 번 실행하는 순회가 첫 Task 배정과 공통 재빌드 판정을 막는다. 결과: 과거 완료 Task 수와 무관한 Git 조회로 기존 교체 시점을 정확하게 판단한다. 방법: 미처리 commit 범위를 일괄 읽어 교체 시점 후보에만 기존 빌드 변경 판정을 적용한다.
