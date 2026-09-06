# B3–B7 구현 분해와 실행 계약

> 상태: M4 마감 완료, M5-T34 및 T40까지 AR 개별 실행 완료·T41/T42 호출 identity 보완과 T35–T39 및 사용자 마감 승인 대기. M6 이후는 대기. M4=B3, M5=B4, M6=B5, M7=B6, M8=B6-UI, M9=B7.
>
> 기준: main `ff4c1058b5a00cc3e688f6a20d50f7ff53a731d2`, 2026-09-06. 설계 정본은 [문서 안내](../README.md)와 [로드맵](../bootstrap-roadmap.md)다.

## 범위와 순서

Astra medium worker가 한 태스크씩 구현할 수 있도록 **한 visible behavior와 그 실패 경계**를 기준으로 분리했다. 이 문서는 작업 지시와 인계 경계를 정하며 subsystem 설계 정본을 대체하지 않는다. Exact package/symbol은 선행 구현의 public boundary를 확인한 뒤 정한다.

| 순서 | Milestone | 태스크 수 | 선행 완료 |
| --- | --- | ---: | --- |
| M4 / B3 | [Crew registry와 immutable 역할 설정](M4-B3-CREW-REGISTRY.md) | 9 | M3-T11 및 M3/B2 독립 마감 |
| M5 / B4 | [Studio 직접 HTTP runtime과 실행 안전 경계](M5-B4-STUDIO-RUNTIME.md), [OAuth 보완 T26–T39·T40–T42](M5-STUDIO-OAUTH-TASKS.md) | 42 | M4-T09 및 M4/B3 독립 마감 |
| M6 / B5 | [병렬 개발 실행과 검토할 integration candidate](M6-B5-PARALLEL-DEVELOPER-LOOP.md) | 16 | M5-T39 및 M5/B4 전체 독립 검토·사용자 마감 승인 |
| M7 / B6 | [검증된 후보 게시와 Maestro conflict 복구](M7-B6-INTEGRATION-AND-REPAIR.md) | 15 | M6-T16 및 M6/B5 독립 마감 |
| M8 / B6-UI | [최소 운영 UI와 Flow 실행 범위](M8-B6-UI-OPERATIONS.md) | 22 | M7-T14 및 M7/B6 독립 마감 |
| M9 / B7 | [운영 UI를 사용한 self-hosting cutover](M9-B7-SELF-HOSTING-CUTOVER.md) | 5 | M8-T18 및 M8/B6-UI 독립 마감 |

M4–M9는 총 109개다. 각 milestone은 문서와 큐의 표시 순서대로 실행하며 Task ID의 숫자로 재정렬하지 않는다. M4-T09, M5-T23–T42, M7-T15와 M8-T19–T22는 기존 ID를 보존한 보완 Task다. T40은 T32 뒤 T33 앞, T41/T42는 T34 뒤 T35 앞이다. 표의 선행 milestone은 전체 독립 마감 후 다음 범위를 연다. 이 큐의 순차 개발과 B5 제품의 실제 병렬 실행은 다른 층위다.

[작업 큐](../handoff/TASKS.md)의 완료 기록과 실행 순서는 유지한다. 2026-09-06 T34 후 기준 M1–M4는 마감 완료, M5는 42개 중 35개 AR 실행 완료이며 첫 미완료는 M5-T41이다. T31 finding은 T40에서 해결·게시됐다. T33 추가 검토 finding의 보완 전에는 T33/T34를 원격 게시 완료로 보지 않는다. 사용자는 최초 계획·GitHub 정리의 origin/main 반영 후 M5 보완 실행을 승인했고 해당 계획은 게시됐다. T39 이후 전체 M5 검토 결과로 사용자에게 마감 승인을 다시 받아야 하며, 이번 지시로 M6를 자동 시작하지 않는다. 현재 상태와 GitHub 대응은 [진행 현황](../handoff/STATUS.md)을 따른다.

## Task 실행 경계

- Worker는 주입된 Task ID의 절, 이 공통 계약, 루트 [AGENTS.md](../../AGENTS.md), 해당 정본 절과 선행 handoff만 먼저 읽는다. 이전 전체 로그·모든 milestone 문서를 공통 prompt로 넣지 않는다.
- `선행`은 최소 직전 Task이며 선형 체인의 모든 앞선 산출물을 포함한다. 명시된 다른 단계의 material도 필요하면 public interface로 소비한다. Milestone 마지막의 전체 acceptance를 첫 Task에 당기지 않는다.
- Task는 주된 owner 하나의 동작을 구현한다. Composition Task는 이미 정의된 command/result를 연결하며 여러 subsystem lifecycle을 재설계하지 않는다. 검증 Task는 앞서 만든 작은 fixture를 묶고 누락 기능을 한꺼번에 구현하지 않는다.
- Storage·decision·외부 effect·presentation을 각각 이해 가능한 책임으로 유지한다. 순수 계약/판정 다음에 durable write, 이후 executor와 wiring을 연결한다. 아직 미구현 안전 경계는 **실패 폐쇄**하며 실제 dispatch/publish 경로에 조기 노출하지 않는다.
- Task의 완료 조건을 만족하는 focused regression을 실행한다. 다른 플랫폼은 native/compile-only/미수행을 구분한다. 전체 suite·CI·별도 acceptance engine을 Flow의 영구 mandatory Node로 만들지 않는다.
- 예상보다 커지면 아직 미완료인 범위를 의미 있는 보완 Task로 분리하고 새 ID를 추가한다. 기존 ID 재사용·재번호 부여·완료 체크 조작 없이 의존성과 문서/큐를 함께 맞춘다. 줄 수만 줄이는 파일 분할이나 forwarding wrapper는 허용하지 않는다.
- AR/harness 오류는 해당 Task의 코드 결함과 구분한다. 반복 preflight/context 오류가 나면 exact baseline·diff·실행한 검증·남은 작업·관련 receipt로 짧은 checkpoint를 보존한다. 같은 실패 session을 무작정 반복하거나 오류를 source 성공으로 기록하지 않는다. Harness 수정은 별도 승인된 작업이며 이번 분해가 해결했다고 주장하지 않는다.
- 관리형 Run의 미지정 `max_steps`는 count-unbounded다. 이 분해의 Task 수, Astra medium 설정 또는 AR 장애를 작은 숨은 step cap의 근거로 삼지 않는다. [Progress Lease·budget 계약](../agent-run-budget.md)을 그대로 따른다.

## Worker가 남길 인계

Task별 handoff는 다음 사실만 다음 작업에 연결한다.

1. Task ID, exact base/head/tree와 변경 경로.
2. 새 public command/result 또는 artifact의 실제 symbol·revision·digest와 소비 예시.
3. 실행한 focused 검증, structural report 경로·exit, native/compile-only 구분.
4. 보존할 invariant, 아직 활성화하지 않은 경로, checkpoint/effect 상태와 다음 Task의 남은 작업.

비밀·전체 대화·반복 로그를 prompt에 복사하지 않는다. 원본은 exact reference로 연결한다. Handoff는 완료 판정이나 relay-owned `CURRENT_STATE.md`의 대체 writer가 아니다.

## 공통 검토와 merge admission

수기 production Go는 파일 soft/hard 400/600, 함수 60/100 logical lines, cyclomatic complexity 15, nesting depth 4를 지킨다. Test 파일은 600/900이며 함수 기준은 동일하다. Soft 초과는 책임 분리 또는 구체적 유지 근거, hard 초과는 blocking이다. [구조 정책](../code-structure-policy.md)이 수치와 예외 정본이다.

각 구현 Task의 reviewed tree에서 다음 stable gate를 수행하고 stdout JSON·diagnostic stderr를 보존한다.

```text
go build -o <task-tmp>/structurecheck[.exe] ./cmd/structurecheck
<task-tmp>/structurecheck[.exe] -root .
```

Build 성공 시에만 이번 binary를 직접 실행한다. Exit 0/1/2는 통과/source-policy 위반/판정 불완료다. 독립 Reviewer pass + 구조 gate pass + reviewed tree identity + non-force integration + target ref confirmation을 충족해야 통합한다. 정식 Reviewer는 Implementer의 sub-agent가 아니다.

## 정본의 적용 시점

- M4는 Crew 설정 snapshot, M5는 Studio admission/evidence/summary와 Flow 호출 예약을 구현한다. Studio가 Flow capacity counter나 retry scheduler를 복제하지 않는다.
- M5는 첫 HTTP부터 reserve/dispatch/settle·effect reconciliation·최소 context admission을 적용한다. 전체 Paging/검색은 C1/C2다.
- M6는 실제 병렬 실행과 3-way candidate의 독립 review/atomic expansion, M7은 target별 직렬 게시·Maestro conflict repair·exact ref 완료를 구현한다.
- M8은 필수 B6-UI다. 초기 생성부터 Flow publish, preview/승인부터 claim까지 scope fence, 전역 계정·역할 모델 설정과 실제 운영 화면을 연결한다.
- M9는 실제 UI와 자기 source Task의 evidence로 cutover를 판정한다. Task D의 자동 시작이 로드맵의 최초 cutover 경계이며 코드 작성만으로 선행 Task를 완료하지 않는다.
- 증원·재위임·Coordinator·staffing budget/placeholder API는 [B7 이후 확장](../agent-staffing-and-delegation.md)이다. 최신 docs와 달리 이를 B3–B7에 요구하던 기존 이슈 요약은 이번 등록에서 정합화한다.
