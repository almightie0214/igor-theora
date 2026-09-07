# M5 리뷰 지적사항과 수정 체크리스트

상태: **전체13건 보완·통합 검증 완료 · M5/B4 coordinator 마감**. 최종 source `10a4762`의 [13건 대응표·Pro 검토 계보·로컬 판정·게시 근거](../handoff/M10-T13-REVIEW.md)를 따른다. 아래 원 관찰은 수정 대상의 근거이며 현재 blocker 목록이 아니다.

## M10 실행 편성

2026-09-08 사용자 지시에 따라 [M10 태스크·의존성](M10-PR133-REVIEW-REMEDIATION.md)으로 편성하고 M4 뒤·M5 앞에 배치했다. 남은 12건은 M10-T01–T12, 결합 검증·M5 마감 인계는 T13이다. loop-F03은 완료로 유지한다. 이 문서는 원 finding과 수정 근거, M10 문서는 실행 범위와 선행, 큐는 개별 완료의 정본이다. 편성 중 문서 지적 일부를 정리했더라도 아직 독립 확인되지 않은 Task의 완료 체크를 전진시키지 않는다.

## 기준과 판정

- 리뷰 범위: T25 이후 `68eba409833dc587671c4eca721552acefba0741` → `1404b96b1f59f9d1019cf0eb1875837f70aafa13`.
- 검토한 head tree: `eddebeff071e9f444e1bb2415d81eb53af172d27`.
- 2026-09-07 새 Temporary Chat의 GPT-6 Pro 독립 리뷰 10개로 290개 변경 경로를 검토하고 로컬에서 범위·지적사항을 대조했다.
- Pro 정식 finding **12건 confirmed**: high 3 / medium 8 / low 1. 별도 Codex-local 정책 항목 **1건 confirmed**. 아래 ID는 원문 단위와 finding ID의 조합이다.
- 현재 계약의 승인된 1계정·1Task [T39 live 검증](m5-t39-live-acceptance.md)은 PASS다. 이번 결함을 과거 실험 실패와 합산하거나 정상 live 결과를 실패로 바꾸지 않는다.
- 세부 로컬 근거: `.relay/m5-parallel-review/<unit>/review-raw.md`, `adjudication.md`, `acquisition.json` 및 재현 로그. 이 경로들은 실행 환경의 보존 자료이며 Git에 포함되지 않는다. 아래에는 다른 작업자도 사용할 수 있도록 재현 관찰과 수정 완료 조건을 요약했다.

## 우선 수정: high / P1

- [x] **codec-F01 — 응답 JSON의 typed/raw 해석 불일치로 panic 발생**
  - 위치: `internal/studio/codex_terminal_mirror.go::compareTerminalText`, `codex_terminal.go::checkCompletedOutput`.
  - 확인: 정상 synthetic stream에서 message의 `content` 키만 `CONTENT`로 바꾼 done/aggregate 두 경우 모두 1404-byte 입력으로 배열 bounds panic이 재현됐다. 구조체 decode와 raw map의 key 해석이 다르고 raw 배열 오류·길이를 검사하지 않는다.
  - 완료 조건: key/presence 해석을 일치시키고 raw 배열 접근을 검증한다. 정상 compact terminal은 유지하며 malformed 입력은 panic·성공 결과 없이 안전한 오류로 반환한다. 외부 운영 장애나 권한 우회를 실증한 finding은 아니다.

- [x] **context-F01 — 외부 Flow input excerpt가 상위 instructions로 들어감**
  - 위치: `internal/studio/continuation.go::composeProtected`, `encoded_context.go::projectProtectedInvocation`.
  - 확인: 정상 digest를 가진 `TaskMaterial.Inputs` marker가 최초·축소 재개 요청 모두 instructions에 있고 user content에는 없었다. 기존 Tool excerpt/checkpoint 검사는 이 InputMaterial 경로를 다루지 않았다.
  - 완료 조건: 실제 지시와 외부 입력의 권한을 분리한다. 외부 excerpt와 binding/digest/source/exact-open 정보는 보호된 user-role 자료로 유지하고 초기·재개 wire에서 확인한다. 기존 Chat의 grouping을 새 native 경로가 계승한 현재 계약의 누락이며, 과거 Chat 복원이나 기계적 Tool 권한 우회 주장이 아니다.

- [x] **loop-F01 — 정산된 wall-budget 종료도 terminal 없이 남아 후속 Run을 막음**
  - 위치: `internal/studio/native_agent.go::runNativeTurns`, `finishNativeLoop`, `native_budget.go::nativeBudgetStop`.
  - 확인: wall 1112ms / allowance 1000ms, unresolved usage/effect/settlement 모두 0인 실행이 `interrupted`, terminal 없음으로 남아 승인된 successor도 거부됐다. 미정산 control은 정상적으로 fence를 유지했다.
  - 완료 조건: 자체 wall allowance 만료와 caller 취소·미정산을 구분한다. 원 effect가 모두 정산된 경우에만 durable `budget_exhausted/time_limit`과 checkpoint를 보존하고 정상 승인 규칙 아래 successor를 허용한다. unknown 상태는 계속 차단한다.

## 실행·검증 보완: medium / P2

- [x] **codec-F02 — 명시적 반대 message role을 assistant로 재해석**
  - 위치: `internal/studio/codex_decode.go::codexItem`, `finishItem`, `codex_terminal_mirror.go`.
  - 확인: add/done/aggregate의 명시적 `user`, `tool`, `system` 9개 변형이 성공 terminal과 common `assistant` role로 수락됐다.
  - 완료 조건: 현재 허용된 role 생략과 명시적 모순을 구분해 모든 message 경계에서 검사한다. 명시적 assistant·정상 생략은 유지하고 반대 role은 거부한다.

- [x] **codec-F03 — test-only conformance가 종료 관측·Tool 이름 변화를 검출하지 못함**
  - 위치: `internal/studio/invocation_conformance_test.go::fixtureMeaning.anthropic`, `codex_codec_test.go::assertCodexOtherConformance`.
  - 확인: 임시 fixture에서 `message_stop` 제거 또는 native Tool 이름 변경 후에도 기존 conformance 검사 두 개가 같은 의미로 PASS했다.
  - 완료 조건: 관측한 종료 상태와 Tool 이름으로 공통 의미를 구성하고 두 변형을 구분하는 음성 검증을 추가한다. production Anthropic adapter를 만드는 작업이 아니다.

- [x] **context-F02 — active context-park 복구가 budget 종료 이유를 덮음**
  - 위치: `internal/studio/native_context_park.go::parkNativeContext`, `native_context_recovery.go::CompleteContextPark`, `codex_preparation_recovery.go::contextParkTerminalMatches`.
  - 확인: HTTP 1회·읽기 1회 뒤 overflow 정산 실패, reopen, 원 예약 정산과 복구를 거치면 이미 결정된 `budget_exhausted/time_limit`이 `context_capacity_exceeded`로 바뀐다. wall 1601ms / allowance 1500ms와 원 예약·meter·Tool 이력은 보존됐다.
  - 완료 조건: 독립적으로 결정된 budget outcome과 checkpoint signal을 보존하고 active park의 반복 복구 matcher도 일치시킨다. 비소진 control은 capacity 종료를 유지한다. loop-F01의 terminal 부재와 다른 경로다.

- [x] **loop-F02 — zero-step successor가 이전 work checkpoint를 빈 값으로 교체**
  - 위치: `internal/studio/native_agent.go::finishNativeLoop`의 `budget.Checkpoint` / `CheckpointRun` 갱신.
  - 확인: A의 step 1 checkpoint가 dispatch 0·progress row 0인 B에서 빈 값으로 바뀌고 C가 B의 빈 checkpoint를 계승했다. A의 원 journal과 소비·meter는 남아 있다.
  - 완료 조건: 현재 Run에 새 durable work checkpoint가 있을 때만 predecessor checkpoint를 교체한다. A→무작업 B→승인된 C 및 reopen에서 원 checkpoint와 originating Run을 검증한다.

- [x] **loop-F03 — 무진전 교정 내용을 모델에 전달하고 실행을 계속함**
  - 위치: `internal/studio/native_agent.go::runNativeTurns`, `progress.go::progressTracker`.
  - 기존 결함: 무진전 대응을 기록만 하고 실제 모델 요청에 전달하지 않았다. 당시 자동 suspend 계약과 재현 근거는 [수정 전 목록](https://github.com/almightie0214/igor-theora/blob/842be565d57fb3b8f02a74e42e489103735f7177/docs/design/m5-review-findings.md)에 보존한다.
  - 확정한 동작: 사용자 지시에 따라 checkpoint 요청→교정→중단의 단계적 종료를 제거했다. 진전이 감지되지 않은 구간에는 관찰의 한계와 구체적인 다음 행동을 자연어 `Guidance`로 기록하고, 최신 Tool 결과 뒤의 user-role 메시지로 다음 모델 요청에 전달해 같은 Run을 계속한다. 별도 checkpoint 제출을 계속 실행의 허가 조건으로 삼지 않는다. 기존 instructions·Tool 권한과 명시적 예산·사용자 취소·미정산 effect 경계는 유지한다.
  - 완료 근거: [655e572 — fix(studio): deliver progress guidance without automatic suspension](https://github.com/almightie0214/igor-theora/commit/655e57227ad6aa0e086f7cae1f4f8da307da3c2b)을 main에 non-force fast-forward하고 원격 ref를 확인했다. AGENTS·예산 정책·실행 문서·T18 완료 조건·T39 coverage도 같은 계약으로 맞췄다.
  - 검증: `go test ./internal/studio ./internal/bridge -count=1`, 교정 관련 집중 회귀, `go vet ./internal/studio ./internal/bridge` PASS. 현재 변경 소스 사본으로 fresh 구조 checker를 build·실행해 hard/blocking 0을 확인했다. 정상 진전과 반복 자료 모두 62번째 호출 완료, 실제 production wire의 교정 문구·Tool 결과 순서·instructions/Tool 보존, reopen 기록, 진전 회복, 명시적 예산과 사용자 취소를 검증했다. 자기 보고와 교정 문구 자체는 진전 generation 갱신 근거가 아니다.
  - 당시 리뷰 범위: 이 수정의 추가 Pro 리뷰와 재검사 없이 머지하라는 사용자 지시를 적용했다. 당시 추가 독립 리뷰 PASS를 주장하지 않는다. 최신 지시에 따라 T13의 최종 통합 리뷰에는 이 수정도 포함하며, 그 최종 판정은 [M10-T13 인계](../handoff/M10-T13-REVIEW.md)에 완료 근거로 보존한다.

## 문서·인계 보완

- [x] **acquisition-F01 · medium/P2 — production begin을 무조건 503으로 설명**
  - 위치: `docs/operator-account-commands.md:3`.
  - 확인: 현재 Windows constructor/Begin은 정상 일회성 ID·URL handoff를 제공한다. 문서의 무조건 unavailable 설명과 다르다.
  - 완료 조건: 문서를 현재 login/token 검증 순서에 맞춘다. 동작하는 로그인 경로를 다시 막지 않는다.

- [x] **milestone-F01 · medium/P2 — M6 필수 읽기에 폐기된 재승인·리뷰 범위가 남음**
  - 위치: `docs/design/B3-B7-IMPLEMENTATION-PLAN.md`, `M6-B5-PARALLEL-DEVELOPER-LOOP.md`, `M5-B4-STUDIO-RUNTIME.md`.
  - 확인: `TASKS → M6-T01 → common contract`가 추가 사용자 마감 승인과 이전 전체 리뷰 범위를 요구해 현재 T39/COORDINATION과 충돌한다. 최신 authority가 우선하며 새 승인 요구가 생긴 것은 아니다.
  - 완료 조건: post-T25 범위, 이미 부여된 후속 진행 승인, coordinator 소유 마감으로 동기화한다. review/gate/tree/non-force integration/target-ref 확인 요건은 유지한다.

- [x] **milestone-F02 · medium/P2 — T46 지원 설명이 폐기된 opt-in/private 거부 계약을 요구**
  - 위치: `docs/design/M5-STUDIO-OAUTH-REMEDIATION.md:225`, `M5-OAUTH-PRODUCTION-PREREQUISITES.md`의 T44–T46 구현 계약 절.
  - 확인: 옛 profile/policy ID·percentage 선택·private replay 거부가 현재 explicit reserve·positive wall·protected private reference와 충돌한다.
  - 완료 조건: 현재 단일 계약으로 정리한다. 제거된 `ContextPolicy` 및 catalog/grant 문서의 관련 V1/V2 안내도 함께 대조한다. local estimate와 remote token/output/currency 보장의 차이, private decoded contribution의 unknown은 보존한다.

- [x] **milestone-F03 · low/P3 — 사람용 next 포인터가 완료된 T44를 가리킴**
  - 위치: `docs/handoff/CURRENT_STATE.md:221`.
  - 확인: 실제 큐의 첫 미완료는 T39이고 T44–T46·T38은 완료다. 실제 relay 선택 오류가 아니라 사람용 파생 상태 불일치다.
  - 완료 조건: 포인터를 현재 큐의 첫 미완료 M10 Task로 맞추고 M10 이후 T39의 남은 review/closure로 연결한다. 원 리뷰 당시 첫 미완료는 T39였으며 현재 사용자 지시가 그 순서를 변경했다. 완료 체크·live PASS를 변경하거나 작업을 재실행하지 않는다.

## 별도 로컬 정책 항목: medium / P2

- [x] **LOCAL-POL01 — 새 내부 요청 discriminator의 불필요한 `-v1` 표기**
  - 위치: `internal/studio/account_lifecycle.go:26`, `operator_accounts.go:50`의 `account-lifecycle-v1`, `operator-account-v1`.
  - 확인: `Kind`는 실제 저장·replay 비교 bytes에 포함된다. operation 구분은 필요하지만 suffix는 현재 AGENTS의 내부 계약 revision 금지와 맞지 않는다. 버전별 실행 분기나 dual reader가 있다는 finding은 아니다.
  - 완료 조건: 현재 discriminator와 직접 관련 fixture/문서를 함께 정리한다. 동일 CommandID의 새 bytes가 과거 요청과 달라질 수 있는 replay 영향을 명시한다. 호환 fallback, 자동 변환, 실데이터 초기화·hold 해제를 추가하지 않는다. Base부터 있던 `JournalSchemaVersion=2`를 새 revision 추가로 오인하지 않는다.

## 수정 뒤 검증과 마감 범위

1. 위 체크리스트의 수정과 관련 회귀 검증을 완료하고 fresh exact-tree 구조 gate를 남긴다.
2. 남은 수정의 개별 Pro 검증은 **수정 delta와 관련 finding**으로 범위를 고정한다. loop-F03은 완료된 구현 Task로 유지하며 당시 생략한 별도 개별 리뷰를 다시 Task로 만들지 않는다. 이어지는 최종 통합 리뷰에는 아래와 같이 loop-F03도 포함한다. T01부터 또는 기존 290파일 전체를 다시 리뷰하지 않는다.
3. T13은 **loop-F03을 포함한 전체 13건**을 최종 통합 후보에서 독립 Pro로 리뷰한다. 모든 보완과 route→grant→dispatch→Tool/context/budget→Bridge→Flow 연결·M5 완료 조건을 확인하고 항목별 판정을 남긴다. loop-F03의 guidance 전달·계속 실행·권한과 context/resume·budget/terminal·checkpoint·취소/unknown 정산 간 결합도 포함한다. 새 delta가 없거나 개별 수정이 완료됐다는 이유로 최종 검토에서 제외하지 않는다. 필요한 결합 회귀를 수행한다.
4. T25 exact multiline Goal·Task·input의 native-wire assertion과 미호출 `assertContextSource`는 관련 수정 검증에서 대조할 비차단 coverage 메모다. 별도 입증되지 않은 실행 결함으로 중복 계산하지 않는다.
5. 독립 리뷰·구조 gate·reviewed tree identity·non-force integration·target-ref 확인 뒤 coordinator가 마감한다. 완료된 OAuth 실호출은 반복하지 않으며 실제 unknown 운영 상태는 원 owner 경로에 남긴다.

기존 재현 테스트의 PASS는 **결함 재현 성공**이다. 수정 후 green 검증과 구분한다. Loop 최초 복합 재현은 F03 harness assertion 오류로 전체 exit 1이었고 F01/F02 개별 재현은 PASS였다. 정상 history를 구분하도록 고친 F03의 집중 재현은 exit 0이었다. 이 기록을 production 수정의 red/green으로 취급하지 않는다.
