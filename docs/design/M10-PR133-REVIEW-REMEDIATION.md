# M10 — PR 133 리뷰 보완과 M5 마감 준비

> 상태: 편성 완료 · 13개 Task 미완료. 2026-09-08 사용자 지시에 따라 **M4 → M10 → M5 잔여 마감 → M6 → M7 → M8 → M9** 순서로 배치한다.
>
> M10은 이미 구현된 M5의 보완 작업이다. M5 source를 만들기 전의 선행 개발 단계라는 뜻이 아니며, 기존 M1–M5 Task ID와 완료 기록은 유지한다.

GitHub: [M10 milestone](https://github.com/almightie0214/igor-theora/milestone/10) · [상위 이슈 #134](https://github.com/almightie0214/igor-theora/issues/134) · Task 이슈 #135–#147. 계획 문서는 PR #133에서 함께 추적한다.

## 근거와 범위

- 원본: [PR #133](https://github.com/almightie0214/igor-theora/pull/133), [finding 목록](m5-review-findings.md). 기존 post-T25 리뷰 base/head와 재현 관찰은 그 문서에 보존한다.
- 구현 시작 기준: main `655e57227ad6aa0e086f7cae1f4f8da307da3c2b` 이상. 독립 세션은 배정 시점 exact base/head와 변경 경로를 인계한다.
- 정식 12건 + 로컬 정책 1건 중 **loop-F03은 완료**다. 새 미완료 Task로 재등록하지 않는다. 나머지 12건을 T01–T12에 일대일 대응하고 T13을 결합 검증·마감 인계로 둔다.
- [승인된 1계정·1Task T39 live](m5-t39-live-acceptance.md)는 PASS다. M5는 45/46개 개별 완료이고 T39의 남은 작업은 리뷰 보완과 coordinator 마감이다.
- 현재 계획은 Task 등록과 의존성 정리다. 제품 수정 완료·AR 재시작·추가 OAuth 실호출을 뜻하지 않는다. 실제 unknown 운영 상태는 [원 owner 인계](../handoff/UNSETTLED-OPERATIONS.md)에 남긴다.

## Task 대응과 선행 조건

| Task | Issue | 원 finding | 작업 | 직접 선행 |
| --- | --- | --- | --- | --- |
| [M10-T01](#m10-t01) | [#135](https://github.com/almightie0214/igor-theora/issues/135) | codec-F01 | 응답 JSON의 typed/raw 해석 일치와 panic 방지 | 없음 |
| [M10-T02](#m10-t02) | [#136](https://github.com/almightie0214/igor-theora/issues/136) | codec-F02 | 명시적으로 모순된 응답 message role 거부 | M10-T01 |
| [M10-T03](#m10-t03) | [#137](https://github.com/almightie0214/igor-theora/issues/137) | codec-F03 | 다른 wire conformance의 종료 관측과 Tool 이름 검증 | M10-T02 |
| [M10-T04](#m10-t04) | [#138](https://github.com/almightie0214/igor-theora/issues/138) | context-F01 | Flow input excerpt를 보호된 user 자료로 전달 | 없음 |
| [M10-T05](#m10-t05) | [#139](https://github.com/almightie0214/igor-theora/issues/139) | loop-F01 | 정산된 wall budget 종료의 durable terminal 보존 | 없음 |
| [M10-T06](#m10-t06) | [#140](https://github.com/almightie0214/igor-theora/issues/140) | loop-F02 | zero-step successor의 이전 checkpoint 계승 | M10-T05 |
| [M10-T07](#m10-t07) | [#141](https://github.com/almightie0214/igor-theora/issues/141) | context-F02 | context park 복구의 budget outcome 보존 | M10-T04, M10-T06 |
| [M10-T08](#m10-t08) | [#142](https://github.com/almightie0214/igor-theora/issues/142) | acquisition-F01 | 현재 production OAuth begin 운영 안내 정정 | 없음 |
| [M10-T09](#m10-t09) | [#143](https://github.com/almightie0214/igor-theora/issues/143) | milestone-F01 | M5 마감과 M6 진행의 현재 조율 계약 동기화 | 없음 |
| [M10-T10](#m10-t10) | [#144](https://github.com/almightie0214/igor-theora/issues/144) | milestone-F02 | T46와 OAuth 지원 문서를 현재 단일 계약으로 정리 | M10-T08, M10-T12 |
| [M10-T11](#m10-t11) | [#145](https://github.com/almightie0214/igor-theora/issues/145) | milestone-F03 | 사람용 next와 실제 큐 순서의 일치 확인 | M10-T09 |
| [M10-T12](#m10-t12) | [#146](https://github.com/almightie0214/igor-theora/issues/146) | LOCAL-POL01 | 내부 요청 discriminator의 불필요한 revision 제거 | 없음 |
| [M10-T13](#m10-t13) | [#147](https://github.com/almightie0214/igor-theora/issues/147) | 통합 검증 | 수정 delta 독립 검증과 M5 마감 인계 | M10-T01–M10-T12 모두 |

선행 없음은 위 공통 baseline이 준비됐음을 전제로 한다. T01→T02는 terminal mirror 공유, T02→T03은 codec fixture와 최종 의미 비교, T05→T06→T07은 finishNativeLoop와 budget/checkpoint 복구 계약 공유 때문에 직렬화한다. T07은 T04의 최초·재개 context도 함께 소비한다. T10은 운영 안내 T08과 현재 discriminator T12를 반영한다.

위 표는 ID 대응표다. 순차 relay의 큐 표시 순서는 **T01–T09 → T12 → T10 → T11 → T13**으로 선행을 먼저 배치한다. ID 숫자로 다시 정렬하지 않는다.

## 병렬 세션 배정

| 독립 작업 묶음 | 묶음 안 순서 | 주된 수정 경계 |
| --- | --- | --- |
| A: 응답 codec | T01 → T02 → T03 | terminal/decode와 conformance fixture |
| B: budget·checkpoint 복구 | T05 → T06 → T07 | native loop, budget, active context recovery |
| C: 입력 권한 | T04 | protected context 구성과 wire projection |
| D: 계정 요청 계약 | T12 | account lifecycle/operator discriminator |
| E: OAuth 문서 | T08 → T10 (T12 통합 후) | OAuth 운영·지원 계약 문서 |
| F: 조율 문서 | T09 → T11 | 공통 실행 계약·큐·현재 포인터 |
| 최종 인계 | T01–T12 완료 → T13 → M5-T39 | 수정 결합 검증·M5 coordinator 마감 |

A/B/C/D와 준비된 문서 작업은 별도 worktree·세션에서 병렬 수행할 수 있다. 실제 동시 세션 수는 실행 환경의 예산·자원에 맞추며 모두를 한 번에 시작할 필요는 없다. 같은 묶음 안 Task를 동시에 수정하지 않는다. T07/T10은 표의 추가 선행 통합을 기다린다.

- 조율자가 Task ID·exact base·허용 변경 경로·선행 evidence를 세션마다 고정한다. source 작업자는 관련 문서도 갱신하되 공용 큐/STATUS/finding 체크는 조율자가 반영한다. T09/T11은 큐 편성·파생 상태 문서 자체가 산출물인 예외이며 완료 체크를 스스로 전진시키지 않는다.
- 공유 파일이나 계약의 새 겹침이 발견되면 해당 작업의 순서를 조정한다. 파일 목록이 다르다는 사실만으로 의미상 독립을 가정하지 않는다.
- ready 결과부터 통합하되 target ref별 후보 준비·review/gate·게시를 직렬화한다. base가 전진하면 최신 head와 후보를 다시 만들고 변경된 결합 범위를 검증한다. 전체 묶음 완료를 기다리는 일괄 merge는 필요 없다.
- 기존 relay는 첫 미완료 한 건을 선택한다. 이 문서만으로 병렬 scheduler가 생기지 않는다. 병렬 의뢰는 조율 세션이 수행하고 동일 Task를 relay와 중복 실행하지 않는다. 외부 watcher는 재활성화하지 않는다.
- 위 병렬 의뢰는 개발 harness 운영 방식이다. M6 제품의 scheduler나 B7 이후 staffing 구현을 M10에 추가하지 않는다.

## 공통 완료 계약

각 수정 Task는 원 finding과 현재 source를 대조하고 최소 수정, 관련 회귀, 구조 budget, exact base/head/tree, 남은 위험을 인계한다. 원 재현 PASS는 결함 재현 성공이지 수정 검증 PASS가 아니다. 문서 Task는 source 대조·링크·상태 일치로 확인하며 의미 없는 테스트를 추가하지 않는다.

독립 Reviewer pass와 fresh 구조 gate, reviewed tree identity, non-force integration, target ref confirmation을 admission 근거로 남긴다. Pro 수정 검증은 **해당 수정 delta와 finding**으로 한정해 개별 후보 또는 정확히 고정한 결합 후보에 수행한다. 이미 검증한 변경을 새 material delta 없이 반복하지 않는다. T13은 기존 결과를 결합하고 새 결합 변경만 추가 검증한다. loop-F03의 사용자 지시상 추가 Pro 리뷰 면제는 그대로 보존한다.

Production 구조 hard 상한은 파일 600 / 함수 100 logical lines, CC 15 / nesting 4다. 권장 파일 400 / 함수 60을 넘으면 책임 분리 또는 구체적 유지 근거를 남긴다. Studio·Flow·Crew·Bridge 소유 경계, 단일 현재 계약, count-unbounded와 자연어 progress guidance를 유지한다. 예산·취소·미정산 경계 완화, compatibility/migration·새 owner/framework 추가는 범위 밖이다.

## Task별 인계

### M10-T01

**응답 JSON의 typed/raw 해석 일치와 panic 방지**

- 원 finding: codec-F01. 직접 선행: 없음.
- 수정 경계: `codex_terminal_mirror.go::compareTerminalText`, `codex_terminal.go::checkCompletedOutput`. 파일명만 있는 경로는 `internal/studio/` 기준이다.
- 재현/확인: message content 키를 CONTENT로 바꾼 done/aggregate 입력에서 배열 bounds panic이 재현됐다.
- 완료 조건: key/presence 해석을 일치시키고 raw 배열 오류·길이를 검증한다. 정상 compact terminal을 유지하고 malformed 입력은 panic이나 성공 결과 없이 오류로 반환한다. 두 재현과 정상 terminal 회귀를 확인한다.

### M10-T02

**명시적으로 모순된 응답 message role 거부**

- 원 finding: codec-F02. 직접 선행: M10-T01.
- 수정 경계: `codex_decode.go::codexItem`, `finishItem`, `codex_terminal_mirror.go`. 파일명만 있는 경로는 `internal/studio/` 기준이다.
- 재현/확인: add/done/aggregate의 user·tool·system 9개 변형이 common assistant와 성공 terminal로 수락됐다.
- 완료 조건: 모든 message 경계에서 명시적 반대 role을 거부한다. 허용된 role 생략과 명시적 assistant는 유지한다. T01의 malformed JSON 거부와 함께 9개 변형을 검증한다.

### M10-T03

**다른 wire conformance의 종료 관측과 Tool 이름 검증**

- 원 finding: codec-F03. 직접 선행: M10-T02.
- 수정 경계: `invocation_conformance_test.go::fixtureMeaning.anthropic`, `codex_codec_test.go::assertCodexOtherConformance`. 파일명만 있는 경로는 `internal/studio/` 기준이다.
- 재현/확인: message_stop 제거와 native Tool 이름 변경이 기존 의미 비교를 통과했다.
- 완료 조건: 실제로 관측한 종료 상태와 Tool 이름으로 공통 의미를 구성하고 두 변형을 잡는 음성 검증을 추가한다. 정상 서로 다른 wire 의미 비교를 유지한다. Production Anthropic adapter는 범위 밖이다.

### M10-T04

**Flow input excerpt를 보호된 user 자료로 전달**

- 원 finding: context-F01. 직접 선행: 없음.
- 수정 경계: `continuation.go::composeProtected`, `encoded_context.go::projectProtectedInvocation`. 파일명만 있는 경로는 `internal/studio/` 기준이다.
- 재현/확인: 정상 digest의 TaskMaterial.Inputs marker가 최초·축소 재개 instructions에 들어가고 user content에는 없었다.
- 완료 조건: 실제 지시와 외부 입력의 권한을 분리한다. excerpt와 binding/digest/source/exact-open은 보호된 user-role 자료로 보존한다. 최초·축소 재개 실제 native wire에서 이를 확인하고 multiline Goal·Task·input 및 assertContextSource coverage 메모를 대조한다. 기존 Tool 권한과 private scope를 유지한다.

### M10-T05

**정산된 wall budget 종료의 durable terminal 보존**

- 원 finding: loop-F01. 직접 선행: 없음.
- 수정 경계: `native_agent.go::runNativeTurns`, `finishNativeLoop`, `native_budget.go::nativeBudgetStop`. 파일명만 있는 경로는 `internal/studio/` 기준이다.
- 재현/확인: wall 1112ms/allowance 1000ms이고 미정산 항목이 없어도 interrupted와 terminal 부재로 successor가 차단됐다.
- 완료 조건: 자체 wall 만료와 caller 취소·미정산을 구분한다. 모든 원 effect가 정산됐을 때만 budget_exhausted/time_limit과 checkpoint를 durable하게 저장하고 승인된 successor를 허용한다. caller 취소와 unknown usage/effect/settlement control은 fence를 유지한다. reopen과 loop-F03의 계속 실행 계약을 보존한다.

### M10-T06

**zero-step successor의 이전 checkpoint 계승**

- 원 finding: loop-F02. 직접 선행: M10-T05.
- 수정 경계: `native_agent.go::finishNativeLoop`의 `budget.Checkpoint` / `CheckpointRun`. 파일명만 있는 경로는 `internal/studio/` 기준이다.
- 재현/확인: A의 step 1 checkpoint가 dispatch 0·progress row 0인 B의 빈 값으로 대체되고 C에 계승됐다.
- 완료 조건: 현재 Run에 새 durable work checkpoint가 있을 때만 이전 값을 교체한다. A→무작업 B→승인된 C와 reopen에서 원 checkpoint 및 originating Run을 보존한다. 새 checkpoint가 있는 대조군과 T05 budget terminal을 함께 검증한다.

### M10-T07

**context park 복구의 budget outcome 보존**

- 원 finding: context-F02. 직접 선행: M10-T04, M10-T06.
- 수정 경계: `native_context_park.go::parkNativeContext`, `native_context_recovery.go::CompleteContextPark`, `codex_preparation_recovery.go::contextParkTerminalMatches`. 파일명만 있는 경로는 `internal/studio/` 기준이다.
- 재현/확인: HTTP·읽기 뒤 overflow 정산 실패와 reopen/정산/복구를 거치면 budget_exhausted/time_limit이 context_capacity_exceeded로 바뀌었다.
- 완료 조건: 독립 결정된 budget outcome과 checkpoint signal을 보존하고 반복 복구 matcher를 일치시킨다. 비소진 control은 capacity 종료를 유지한다. 원 예약·meter·Tool history와 unknown fence, active park 재복구 및 T04의 protected user input을 함께 확인한다.

### M10-T08

**현재 production OAuth begin 운영 안내 정정**

- 원 finding: acquisition-F01. 직접 선행: 없음.
- 수정 경계: `docs/operator-account-commands.md`와 현재 Windows constructor/Begin.
- 재현/확인: 문서는 begin이 무조건 503이라고 하지만 현재 production은 일회성 ID·URL handoff를 제공한다.
- 완료 조건: 현재 login→token 검증 순서와 지원/실패 경계를 source에 맞춘다. 동작하는 로그인 경로를 막거나 추가 로그인·실호출을 수행하지 않는다. 문서 수정은 source 대조와 링크 검사로 검증한다.

### M10-T09

**M5 마감과 M6 진행의 현재 조율 계약 동기화**

- 원 finding: milestone-F01. 직접 선행: 없음.
- 수정 경계: `docs/design/B3-B7-IMPLEMENTATION-PLAN.md`, `docs/design/M6-B5-PARALLEL-DEVELOPER-LOOP.md`, `docs/design/M5-B4-STUDIO-RUNTIME.md` 및 연결된 현행 인계.
- 재현/확인: M6 필수 읽기 경로에 폐기된 재승인 요구와 이전 전체 리뷰 범위가 남았다.
- 완료 조건: M4→M10→M5 잔여 마감→M6–M9 순서, 완료된 post-T25 리뷰 및 남은 수정 delta 국소 검증, coordinator 마감과 이미 승인된 후속 진행으로 맞춘다. review/gate/tree/non-force/target-ref는 유지한다. 이번 편성에서 반영된 부분은 재작성하지 않고 남은 모순과 상위 이슈까지 대조한다.

### M10-T10

**T46와 OAuth 지원 문서를 현재 단일 계약으로 정리**

- 원 finding: milestone-F02. 직접 선행: M10-T08, M10-T12.
- 수정 경계: `docs/design/M5-STUDIO-OAUTH-REMEDIATION.md`, `docs/design/M5-OAUTH-PRODUCTION-PREREQUISITES.md`, 관련 catalog/grant 문서.
- 재현/확인: 옛 profile/policy ID·percentage 선택·private replay 거부가 explicit reserve·positive wall·protected private reference와 충돌한다.
- 완료 조건: 현재 source 기준으로 opt-in/private 거부·제거된 ContextPolicy 및 관련 V1/V2 안내를 정리한다. local estimate와 remote token/output/currency 보장을 구분하고 private decoded contribution unknown을 보존한다. T12 discriminator와 fixture/문서의 정합성도 확인한다. 호환 경로를 새로 만들지 않는다.

### M10-T11

**사람용 next와 실제 큐 순서의 일치 확인**

- 원 finding: milestone-F03. 직접 선행: M10-T09.
- 수정 경계: `docs/handoff/CURRENT_STATE.md::다음 작업 (next)`, `docs/handoff/TASKS.md`, `docs/handoff/STATUS.md`.
- 재현/확인: 사람용 next가 완료된 T44를 가리켰다. 원 리뷰 당시 첫 미완료는 T39였다.
- 완료 조건: 최신 사용자 지시에 따른 첫 미완료 M10 Task와 next를 맞추고 M10 뒤 T39의 남은 마감으로 연결한다. 이번 편성의 포인터 변경은 유지하고 완료 체크·live PASS·AR 성공 receipt를 조작하지 않는다. 등록 후 큐 진행으로 첫 미완료가 바뀌면 그 실제 값을 사용한다.

### M10-T12

**내부 요청 discriminator의 불필요한 revision 제거**

- 원 finding: LOCAL-POL01. 직접 선행: 없음.
- 수정 경계: `internal/studio/account_lifecycle.go`, `operator_accounts.go` 및 직접 관련 fixture/문서. 파일명만 있는 경로는 `internal/studio/` 기준이다.
- 재현/확인: account-lifecycle-v1과 operator-account-v1 Kind가 저장·replay 비교 bytes에 포함된다.
- 완료 조건: 현재 discriminator와 fixture/문서를 함께 정리한다. 동일 CommandID의 새 bytes와 과거 요청 간 replay 충돌 영향을 명시한다. fallback·dual read/write·자동 변환·실데이터 초기화·hold 해제는 추가하지 않는다. 기존 JournalSchemaVersion=2를 신규 revision 추가로 오인하지 않는다.

### M10-T13

**수정 delta 독립 검증과 M5 마감 인계**

- 원 finding: 통합 검증. 직접 선행: M10-T01–M10-T12 모두.
- 수정 경계: M10 수정 후보와 `docs/design/m5-review-findings.md`, T39 acceptance, M5 완료 조건.
- 재현/확인: 개별 수정만으로 M5 연결부와 전체 마감 근거를 대신할 수 없다.
- 완료 조건: 남은 12개 항목의 변경/검증/판정/통합 commit 대응표와 최종 exact-tree fresh 구조 gate를 남긴다. 기존 리뷰에 수정 delta와 관련 finding만 추가 Pro 국소 검증한다. route→grant→dispatch→Tool/context/budget→Bridge→Flow 연결과 완료 조건 누락을 확인한다. 미해결 blocker가 없고 reviewed tree identity·non-force 게시·target ref를 확인하면 coordinator에 M5-T39 마감을 인계한다. T39와 M5 상위 이슈의 실제 마감은 그 소유자가 별도로 기록한다. 기존 290파일 전체 리뷰·완료된 live·loop-F03 추가 리뷰를 반복하지 않는다.


## 마감

M10-T13 완료 뒤 M5-T39의 남은 coordinator 마감을 기록한다. M5 상위 이슈·milestone은 그 전까지 open이다. M10 완료만으로 M5를 자동 성공 처리하지 않는다. 마감 조건을 충족하면 기존 승인에 따라 추가 마감 재승인 없이 M6–M9를 순서대로 진행한다.
