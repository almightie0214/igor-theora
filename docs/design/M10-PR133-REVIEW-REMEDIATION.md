# M10 — PR 133 리뷰 보완과 M5 마감 준비

> 검토·게시·마감 근거는 [M10-T13 인계](../handoff/M10-T13-REVIEW.md), 개발 상태는 [상위 Issue #134](https://github.com/almightie0214/igor-theora/issues/134), 다음 Task는 [실행 큐](../handoff/TASKS.md)를 따른다. 아래 Task별 조건과 과거 배정 순서는 유지한다.
>
> M10은 이미 구현된 M5의 보완 작업이다. M5 source를 만들기 전의 선행 개발 단계라는 뜻이 아니며, 기존 M1–M5 Task ID와 완료 기록은 유지한다.

GitHub: [상위 이슈 #134](https://github.com/almightie0214/igor-theora/issues/134) · Task 이슈 #135–#147. 계획 문서는 PR #133에서 함께 추적한다. GitHub milestone의 생성·배정·동기화는 중단하며 설계 단계 M10의 범위와 수용 조건은 유지한다.

## 근거와 범위

- 원본: [PR #133](https://github.com/almightie0214/igor-theora/pull/133), [finding 목록](m5-review-findings.md). 기존 post-T25 리뷰 base/head와 재현 관찰은 그 문서에 보존한다.
- 구현 시작 기준: main `655e57227ad6aa0e086f7cae1f4f8da307da3c2b` 이상. 독립 세션은 배정 시점 exact base/head와 변경 경로를 인계한다.
- 편성 당시 정식12건+로컬 정책1건 중 loop-F03은 이미 완료였으며 나머지12건을 T01–T12에 일대일 대응했다. T13에서 전체13건과 연결부를 검토하고 마감했다. 완료된 Task를 다시 등록하지 않는다.
- [승인된1계정·1Task T39 live](m5-t39-live-acceptance.md)는 PASS다. 편성 당시 M5는45/46개 완료였으며, 이후 리뷰 보완·T13 admission과 coordinator의 T39 마감을 마쳤다.
- Task 등록·의존성 정리 자체가 제품 수정 완료·AR 재시작·추가 OAuth 실호출을 뜻하지는 않는다. 현재 완료 판정은 상단의 검토·게시 인계를 따른다. 실제 unknown 운영 상태는 [원 owner 인계](../handoff/UNSETTLED-OPERATIONS.md)에 남긴다.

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
| [M10-T13](#m10-t13) | [#147](https://github.com/almightie0214/igor-theora/issues/147) | 통합 검증 | 전체 보완의 최종 통합 리뷰와 M5 마감 인계 | M10-T01–M10-T12 모두 |

선행 없음은 위 공통 baseline이 준비됐음을 전제로 한다. T01→T02는 terminal mirror 공유, T02→T03은 codec fixture와 최종 의미 비교, T05→T06→T07은 finishNativeLoop와 budget/checkpoint 복구 계약 공유 때문에 직렬화한다. T07은 T04의 최초·재개 context도 함께 소비한다. T10은 운영 안내 T08과 현재 discriminator T12를 반영한다.

위 표는 ID 대응표다. 실제 큐는 아래 병렬 wave 순서로 배치하며 ID 숫자로 다시 정렬하지 않는다.

## 병렬 세션 배정

실제 Auto Relay의 `queue/parse.rs`와 `wave.rs::next_wave`를 기준으로 큐를 편성한다. `{solo}`는 단독 wave이고, `{touches: ...}`는 서로 겹치지 않는 수정 경로를 선언한다. 실행기는 첫 미완료부터 연속된 서로소 prefix를 동시성 한도까지 선택하며 첫 경로 충돌에서 wave를 닫는다. 자연어 `직접 선행`을 DAG로 해석하지 않으므로 **큐 순서와 실제 write-set 겹침**이 선행 실행을 보장해야 한다.

| 실행 순서 | Task | 실제 큐 표기와 경계 |
| --- | --- | --- |
| 병렬 후보 1 | T01 · T04 · T05 · T12 · T08 | 각각 `{touches: ...}`, 서로소 수정 경로 |
| 단독 조율 | T09 | `{solo}`, 공용 실행·인계 계약 동기화 |
| 병렬 후보 2 | T02 · T06 · T10 | 각각 `{touches: ...}`, 앞 묶음에서 선행 완료 |
| 병렬 후보 3 | T03 · T07 | 각각 `{touches: ...}`, codec fixture 및 runtime 경로 겹침으로 앞 선행과 같은 wave에 들어가지 않음 |
| 단독 포인터 | T11 | `{solo}`, 실제 큐·현재 상태 일치 확인 |
| 단독 마감 | T13 | `{solo}`, 모든 수정의 결합 검증·M5-T39 인계 |

큐 표시 순서는 **T01 → T04 → T05 → T12 → T08 → T09 → T02 → T06 → T10 → T03 → T07 → T11 → T13**이다. 표는 동시성 한도가 충분할 때의 묶음이며, 작은 한도에서는 더 작은 wave로 나뉜다. 한도가 1이면 같은 큐를 순차 실행한다. Task ID는 바꾸지 않는다.

### 수정 경로 계약

구체적 production·test·문서 경로는 [큐](../handoff/TASKS.md)의 `{touches: ...}`가 정본이다. 병렬 작업은 그 범위 안에서 수정하며 관련 새 회귀는 `internal/studio/m10_tNN*_test.go`, 새 지식은 `docs/inbox/m10-tNN-*.md`로 Task별 경로를 쓴다. 문서 Task는 테스트를 추가하지 않는다. 공용 test helper를 임의로 수정하거나 모든 Task에 `internal/studio/*`·`docs/*`를 선언해 병렬성을 없애지 않는다.

- T01/T02/T03의 codec fixture, T05/T06/T07의 native loop·budget은 실제 공유 수정 경로여서 wave를 분리한다. 가짜 lock 파일이나 사용하지 않을 경로로 의존성을 표현하지 않는다.
- T04의 context 구성과 T07의 복구, T12의 discriminator와 T10의 지원 설명도 선행 관계를 유지한다. T09의 단독 wave가 첫 묶음과 후속 묶음의 경계를 닫는다.
- 선언 밖 파일 변경이 필요하면 조율자가 실제 수정 범위·선행·큐를 다시 맞춘 뒤 배정한다. 선언 밖 변경을 숨기거나 충돌 검사만 우회하지 않는다.
- 공용 TASKS/STATUS/CURRENT_STATE/COORDINATION, M10 설계와 finding 체크는 조율자가 반영한다. T09/T11은 해당 문서 자체가 산출물인 단독 작업이며 자기 완료 체크·AR 성공 receipt를 만들지 않는다.
- Auto Relay는 선택된 wave의 멤버를 별도 worktree에서 실행하고 그 wave의 결과를 통합한다. 별도 직접 세션 의뢰를 사용하면 조율자가 같은 경로·선행을 지키고 ready 후보의 target ref 통합을 직렬화한다. 두 실행 방식을 동일 Task에 중복 사용하지 않는다.
- 실제 실행은 재개 시점의 relay 동시성·예산 설정을 따른다. 이 변경은 큐의 병렬 배정을 가능하게 하며 AR·watcher를 시작하거나 M6 제품 scheduler·B7 이후 staffing을 구현하지 않는다.

## 공통 완료 계약

각 수정 Task는 원 finding과 현재 source를 대조하고 최소 수정, 관련 회귀, 구조 budget, exact base/head/tree, 남은 위험을 인계한다. 원 재현 PASS는 결함 재현 성공이지 수정 검증 PASS가 아니다. 문서 Task는 source 대조·링크·상태 일치로 확인하며 의미 없는 테스트를 추가하지 않는다.

독립 Reviewer pass와 fresh 구조 gate, reviewed tree identity, non-force integration, target ref confirmation을 admission 근거로 남긴다. Pro 수정 검증은 **해당 수정 delta와 finding**으로 한정해 개별 후보 또는 정확히 고정한 결합 후보에 수행한다. 이미 검증한 변경을 새 material delta 없이 반복하지 않는다. T13은 새 변경 유무와 관계없이 loop-F03과 나머지 12건을 모두 포함한 최종 통합 후보의 독립 Pro 리뷰를 수행한다. 각 수정의 개별 검증 근거는 재사용하되 연결부와 M5 완료 조건의 누락은 최종 상태에서 확인한다. loop-F03의 당시 개별 추가 리뷰 생략은 이 최종 리뷰의 제외 근거가 아니다.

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

**전체 보완의 최종 통합 리뷰와 M5 마감 인계**

- 원 finding: 통합 검증. 직접 선행: M10-T01–M10-T12 모두.
- 실행 담당: coordinator가 최종 Pro 리뷰·admission·게시·target ref 확인과 마감 인계를 수행한다. Worker에 준비 작업을 맡기면 산출물은 대응표·관련 회귀·검증 근거이며, worker의 준비 완료를 T13 전체 완료로 기록하지 않는다. 외부 리뷰와 게시를 금지한 일반 worker에게 이 최종 단계를 배정하지 않는다.
- 수정 경계: M10 수정 후보와 `docs/design/m5-review-findings.md`, T39 acceptance, M5 완료 조건.
- 재현/확인: 개별 수정만으로 M5 연결부와 전체 마감 근거를 대신할 수 없다.
- 완료 조건: **loop-F03을 포함한 전체 13건의 보완**을 최종 exact commit/tree에서 독립 Pro로 통합 리뷰한다. 각 항목의 수정 commit·현재 source·완료 조건·기존 검증·최종 리뷰 판정을 대응표에 남긴다. 이미 완료된 수정이나 새 delta가 없는 항목도 최종 연결부·완료 조건 확인에서 제외하지 않는다.
- 리뷰 입력: loop-F03의 통합 commit 655e572, M10-T01–T12 수정 delta·관련 finding, 최종 후보의 관련 호출/소비 경로, 기존 post-T25 전체 리뷰와 검증 근거, M5 완료 조건. 과거 290파일 전체 diff를 다시 리뷰하는 대신 모든 보완과 그 연결부를 빠짐없이 다룬다.
- 결합 확인: route→grant→dispatch→Tool/context/budget→Bridge→Flow 연결과 완료 조건 누락을 확인한다. loop-F03의 자연어 guidance 전달·Tool 결과 순서·user role·instructions/Tool 권한·무진전 시 계속 실행이 context 구성/재개, wall budget/terminal, checkpoint 계승, 취소·unknown effect 정산 수정과 함께 유지되는지도 확인한다. 필요한 결합 회귀를 수행하고 기존 live PASS는 재사용한다.
- 마감 인계: 전체 13건의 최종 통합 리뷰 PASS, 미해결 blocker 0, 최종 exact-tree fresh 구조 gate, reviewed tree identity·non-force 게시·target ref를 확인한 뒤 coordinator에 M5-T39 마감을 인계한다. T39와 M5 상위 이슈의 실제 마감은 그 소유자가 별도로 기록한다. 개별 수정 PASS만으로 최종 리뷰를 대신하지 않는다. 완료된 OAuth 실호출과 기존 290파일 전체 리뷰는 반복하지 않는다.


## 마감

M10-T13 완료 뒤 M5-T39의 남은 coordinator 마감을 기록한다. M5 상위 이슈·milestone은 그 전까지 open이다. M10 완료만으로 M5를 자동 성공 처리하지 않는다. 마감 조건을 충족하면 기존 승인에 따라 추가 마감 재승인 없이 M6–M9를 순서대로 진행한다.
