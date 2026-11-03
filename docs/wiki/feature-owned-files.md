---
description: feature-owned-files Goal의 결과로 agent·engine 선언과 콘솔 행 구성·쓰기 실행기의 변경 이유별 파일 소유, 하지 않은 것, 대기 감소(R5)와 운영 전환의 확인 범위를 설명한다
---

# 독립 기능의 수정 파일을 나눈다 (feature-owned-files)

사용자의 요청은 "서로 다른 방향의 Task가 같은 파일을 고치려고 대기하는 것을 없애고 싶다"였다. 설계 정본은 `docs/design/feature-owned-files.md`다. 파일 크기 줄이기나 패키지 분할이 목표가 아니라, 독립적인 기능 변경이 **기능 소유 파일에서 끝나게** 하는 것이 결과다. 스케줄러가 touches 겹침을 보고 Task를 기다리게 하므로(`core/graph/ready.go`의 `Startable`·`TouchesBlock`·`TouchesOverlap`, [[task-lifecycle]]) 공통 허브 파일이 곧 대기 지점이다.

## 이유와 경계

- 같은 package 안에서 기존 선언과 구현을 옮겼다. exported 이름·필드·method·JSON·오류, endpoint, 요청·응답·저장 형식, 오류 순서는 그대로다(R3). 단순 이동은 위치만 단언하는 테스트를 만들지 않고 기존 동작 테스트로 검사한다는 것이 설계의 방침이다.
- 새 기능·패키지·dependency·DB 표·역할·설정은 추가하지 않았다. 대기 감소를 보장하거나 공유 계약을 바꾸는 Task 사이의 대기를 없앤다고 주장하지 않는다. `Engine`·`Spec`·`Deps`를 함께 바꾸는 변경은 실제 공유 계약이라 계속 겹친다.
- 파일 충돌만을 이유로 Task deps를 만들지 않았다(순서용 deps 없음).

## 선언 파일의 현재 소유 (core)

| 변경 이유 | 현재 위치 | 같은 파일에 남은 공유 계약 |
| --- | --- | --- |
| 캐시 관측(`CacheBasis`, `cacheState`의 판정·직렬화, `RefreshResponse`) | `core/agent/cache_observation.go` | 본 요청과 refresh가 같은 관측 함수를 쓴다. 송신 worker·취소·비용은 `cache_refresh.go`에 그대로 있다([[roles-and-agent-loop]]). |
| agent 한도 | `core/agent/limits.go`(`Limits`, `limitsWithDefaults`, `validateLimits`) | — |
| Task 입력·결정·검토 결과 | `task_input.go`(`TaskInput`), `decision.go`(`Decision`), `review.go`(`Disposition`·`PriorFinding`·`Finding`·`Cause`·`Review`), `finish.go`(`Question`) | `core/agent/types.go`는 `Spec`·`Result`·`Lane`·`Conversation`·`Digest`·`Submit`·`Adjacent`·`RunError`와 Provider·Clock·executor 등 공통 계약을 가진다. |
| engine Git 계약 | `core/engine/git_contract.go`(`Git` 인터페이스) | — |
| engine 역할 | `core/engine/roles.go`(`Role`, `Roles`) | — |
| engine 한도 | `core/engine/limits.go`(`Limits`, `validateLimits`) | — |
| engine 의존 주입 | `core/engine/deps.go`(`Deps`) | `core/engine/types.go`는 `Engine` 구조체와 잠금·job·worker 상태, `New`, `validateDeps`, `Clock`·`Hosting`·`Gate`·`Slots`·`Switch` 등을 가진다. |

`Engine`의 mutex·job·worker 상태와 `Spec` 전체 구조는 옮기지 않았다. 중첩 구조체로 바꾸면 API·잠금·copy 경계가 달라지는 별개 일이기 때문이다. 현재 `Git` 인터페이스에는 `CommitBudget`이 남아 있다(코드 확인). 설계가 고정한 R5 확인 쌍의 한쪽 Task(`unbounded-runs/plain-merge`)가 이 메서드를 지우는 계획이었으므로 그 Task는 이 코드에 아직 반영되지 않은 것으로 보이며, 이 위키는 그 Task의 상태를 확인하지 못했다.

## 콘솔 소유 (cmd/theora)

- **행 구성**: Goal은 `console_goal.go`(`consoleGoal`), Task는 `console_task.go`(`consoleTask`, `consoleExecutionBefore`), 완료 이력은 `console_done.go`, 사용량 행은 `console_usage.go`(`consoleUsage`·`consoleUsageRows`)가 소유한다. 이전의 중앙 `console_api.go`에는 선언 실행 경계와 JSON 응답 같은 공통 부분만 남았다.
- **자산·언어**: `console_asset.go`는 자산 경로 선언과 shell 응답을 소유한다. embed 자산과 언어 페이지·모듈·정적 파일 서빙 조립은 나중에 `cmd/theora/console` 패키지로 옮겨졌다([[console-asset-package]]).
- **쓰기 실행기**: 프로젝트 추가·삭제·이름·prefix·경로는 `console_project_write.go`, 설정은 `console_roles.go`·`console_limits.go`·`console_cache.go`·`console_language.go`, Goal 등록은 `console_goal_write.go`가 가진다. 공통 `console_write.go`에는 `consoleControl`, 본문 상한 읽기, JSON decode, `jsonWrite`만 남았다.
- **경로 계약**: 위 파일들이 각자 `consoleRoute`를 선언하고 `console_routes.go`가 합성한다. 자세한 구조와 요청 처리 순서는 [[console-route-contract]]에 있다.

## 확인하지 못한 것과 후속

- **R5(대기 감소)의 실제 효과**: 설계는 등록 전에 실제 일반 Task 쌍(`unbounded-runs/plain-merge` ↔ `unbounded-runs/jev-spending`)의 예정 수정 경로 전체를 실제 `graph.Startable`에 넣어 분할 전 1개·분할 후 2개 선택 가능으로 확인했다고 적고, 착륙 뒤 실제 코드·유효 `shared_paths`·같은 deps로 다시 대조하라고 요구한다. 이 위키는 그 증거 파일(`.theora/evidence/feature-owned-files/`)을 읽지 못했고 착륙 후 재대조 결과도 확인하지 못했다. 설계가 말하듯 이 판정은 ready가 된 두 Task의 파일 충돌 판정이지 실제 동시 dispatch나 대기 시간이 아니다.
- **운영 전환**(설계 §5): 영향 Task 보류·경로 갱신·재개와 임시 프로젝트·테스트 포트에서의 화면 관찰(1440px·390px)은 운영자 몫이며 이 위키는 결과를 확인하지 못했다. 코드 Goal의 done과 운영 전환 완료는 따로 본다.
- **후속 후보**(설계 §6): `stages.go`·`scheduler.go`·`console_snapshot.go` 분해, `main.go`의 CLI flag 등록, `Spec`·`Result`·`Deps` 전면 재설계, TESTS.md·설계 장 분할, DESIGN §18.11 endpoint 표와 uicheck 화면 목록의 자동화.
- 설계 시점의 파일 수·줄 수·line 번호는 조사 시점 값이며 현재 코드와 다를 수 있다. 위 표의 파일 위치는 현재 코드에서 다시 확인한 것이다.

## 교훈

이 Goal의 검토에서 나온 교훈(선언 전환 뒤 옛 분배 함수·동기화 누락, Push 경합 테스트의 조기 응답, R5 근거 전달)은 [[review-lessons]]의 "독립 기능 파일 소유 전환" 절에 있다.
