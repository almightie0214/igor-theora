# B3–B7 구현 분해와 실행 계약

> 상태: M4, M10(13/13), M5/B4(46/46) 마감 완료. [최종 통합 검토·수정 검증·게시 근거](../handoff/M10-T13-REVIEW.md)를 확인하고 현재 첫 미완료 M6-T01부터 진행한다.
>
> 기준: 2026-09-08 사용자 지시. M10은 기존 M5 구현의 보완 단계이며 B 단계 번호와 기존 Task ID를 바꾸지 않는다.

## 범위와 순서

작업 지시와 인계는 한 visible behavior와 실패 경계로 나눈다. 설계 정본은 [문서 안내](../README.md), 실행 상태는 [진행 현황](../handoff/STATUS.md)을 따른다.

| 순서 | Milestone | 태스크 수 | 선행 완료 |
| --- | --- | ---: | --- |
| M4 / B3 | [Crew registry](M4-B3-CREW-REGISTRY.md) | 9 | M3 독립 마감 |
| M10 / M5 보완 | [PR 133 리뷰 보완](M10-PR133-REVIEW-REMEDIATION.md) | 13 | M4 마감 및 이미 통합된 M5 source `655e572` 이상 |
| M5 / B4 | [Studio runtime](M5-B4-STUDIO-RUNTIME.md), [OAuth 보완](M5-STUDIO-OAUTH-TASKS.md) | 46 | 기존 구현 완료 유지; 잔여 T39 마감은 M10-T13 이후 |
| M6 / B5 | [병렬 개발 실행](M6-B5-PARALLEL-DEVELOPER-LOOP.md) | 19 | M5-T39 및 coordinator의 M5 독립 마감 |
| M7 / B6 | [후보 게시·conflict 복구](M7-B6-INTEGRATION-AND-REPAIR.md) | 15 | M6-T16 및 M6 독립 마감 |
| M8 / B6-UI | [최소 운영 UI](M8-B6-UI-OPERATIONS.md) | 22 | M7 전체 Task 및 독립 마감 |
| M9 / B7 | [Self-hosting cutover](M9-B7-SELF-HOSTING-CUTOVER.md) | 5 | M8 전체 Task 및 독립 마감 |

[큐](../handoff/TASKS.md)의 표시 순서대로 실행하며 ID 숫자로 재정렬하지 않는다. 기존 완료 체크는 유지한다. M6는 T17·T18·T19 연결부 리뷰를 T05·T08·T14 뒤에 추가하며 지적사항을 해결한 뒤 다음 구간으로 진행한다. M10의 별도 세션 병렬 의뢰와 직접 선행·작업 묶음은 M10 문서를 따른다. 이 운영 방식은 M6 제품의 병렬 scheduler 구현과 구분한다.

전체 M5 post-T25 리뷰 범위는 `68eba409833dc587671c4eca721552acefba0741` → `1404b96b1f59f9d1019cf0eb1875837f70aafa13`이다. 기존290파일 전체 리뷰를 반복하지 않고 [finding](m5-review-findings.md)의 수정 delta를 Pro 국소 검증했으며 완료 근거는 [인계](../handoff/M10-T13-REVIEW.md)에 남겼다. T13에서 loop-F03 포함 전체13건 보완의 최종 통합 Pro 리뷰와 M5 연결부·완료 조건 확인을 수행했다. 이미 완료된 수정도 최종 확인에 포함했고 review/gate/tree/non-force/target-ref admission을 확인한 coordinator가 마감했다. 승인된 T39 live와 loop-F03의 완료는 유지하며 추가 마감 재승인 없이 등록된 M6–M9를 진행한다.

## Task 실행 경계

- Worker는 주입된 Task ID의 절, 이 공통 계약, 루트 [AGENTS.md](../../AGENTS.md), 해당 정본 절과 선행 handoff만 먼저 읽는다. 이전 전체 로그·모든 milestone 문서를 공통 prompt로 넣지 않는다.
- M4–M9의 `선행`은 큐 표시 순서의 최소 직전 Task이며 선형 체인의 모든 앞선 산출물을 포함한다. M6의 T17·T18·T19도 필수 선행이고 ID 숫자로 순서를 추론하지 않는다. M10은 별도 문서의 직접 선행 DAG를 따른다. 명시된 다른 단계의 material도 필요하면 public interface로 소비한다. Milestone 마지막의 전체 acceptance를 첫 Task에 당기지 않는다.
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
- M5는 첫 HTTP부터 reserve/dispatch/settle·effect reconciliation·최소 context admission을 적용한다. 전체 검색·주입/Paging은 C1/C2다.
- M6는 실제 병렬 실행과 3-way candidate의 독립 review/atomic expansion, M7은 target별 직렬 게시·Maestro conflict repair·exact ref 완료를 구현한다.
- M8은 필수 B6-UI다. 초기 생성부터 Flow publish, preview/승인부터 claim까지 scope fence, 전역 계정·역할 모델 설정과 실제 운영 화면을 연결한다.
- M9는 [사용자가 승인한 샘플 범위](M9-B7-SELF-HOSTING-CUTOVER.md#목표와-완료-경계)에 따라 기존 UI acceptance와 실제 owner API 기반 A/B/C → D → E 실행 근거로 cutover를 판정한다. 선행의 exact integration과 후속 자동 실행을 요구하며 코드 작성만으로 Task를 완료하지 않는다.
- 증원·재위임·Coordinator·staffing budget/placeholder API는 [B7 이후 확장](../agent-staffing-and-delegation.md)이다. 최신 docs와 달리 이를 B3–B7에 요구하던 기존 이슈 요약은 이번 등록에서 정합화한다.
