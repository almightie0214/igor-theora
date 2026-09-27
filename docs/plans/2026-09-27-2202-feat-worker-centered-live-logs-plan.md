---
artifact_contract: ce-unified-plan/v1
artifact_readiness: requirements-only
product_contract_source: ce-brainstorm
execution: code
created_at: 2026-09-27
topic: worker-centered-live-run-logs
---

# Worker-centered live run logs

## Goal Capsule

- **Objective:** 사용자가 긴 실행 로그에서 실제 워커가 무엇을 조사하고 변경하고 검증하는지 실시간으로 파악한다.
- **Means:** 시간순 워커 레일과 증분 활동 묶음, 검증된 공개 Tool 요약을 사용한다.
- **Product authority:** 이 문서는 표시 동작과 공개 범위의 제품 계약이다. 기존 Studio 공개 경계와 owner 계약은 유지한다.
- **Open blockers:** 없음.

---

## Product Contract

### Summary

Task 진척 화면은 실제 Agent ID를 기준으로 시간순 로그를 구성한다. 같은 워커의 연속 읽기·검색은 제자리에서 갱신되는 하나의 활동 묶음으로 표시하고, 수정·검사·메시지와 주의가 필요한 결과는 독립 기록으로 유지한다.

### Problem Frame

현재 live log 경로는 검증된 Tool 호출에서 이름만 공개하고 대상과 의미 있는 요약을 버린다. 브라우저는 `파일 읽기`, `명령 실행`과 고정 안내만 반복하므로 사용자가 작업의 방향이나 진전을 판단하기 어렵다.

이전 화면은 파일 경로, 검색 범위와 검사 대상을 간결하게 표시했지만 raw Tool 인자와 결과를 브라우저에서 해석했다. 현재 보안 계약은 raw arguments, output과 error의 공개를 금지한다. 유용한 표시를 복구하되 Studio의 검증된 공개 projection 안에서만 의미를 만들어야 한다.

### Key Decisions

- **시간순 워커 레일을 사용한다.** (session-settled: user-directed — chosen over repeating the publisher on every activity row: the rail keeps exact worker identity visible without repeated actor labels.) Governs R1–R3.
- **연속 조사는 안정된 한 행에서 증분한다.** (session-settled: user-approved — chosen over emitting one row per Tool call: repeated reads and searches otherwise dominate the log.) Governs R4–R8.
- **공개할 수 있는 대상만 자세히 표시한다.** (session-settled: user-approved — chosen over restoring raw Tool details: more diagnostic detail can be added later if the bounded display proves insufficient.) Governs R9–R12.
- **공개 로그는 표시 전용 projection이다.** 로그 표현을 실행이나 Agent 판단의 입력으로 사용하지 않는다. Governs R14–R15.

### Actors

- **A1. 사용자:** Task 진행을 읽고 어떤 워커가 무엇을 수행 중인지 판단한다.
- **A2. 워커:** Crew가 배정한 exact Agent identity로 실행하고 공개 가능한 메시지와 Tool 활동을 남긴다.
- **A3. Studio:** 검증된 provider·Tool 사실에서 공개 관찰을 만들고 내구성 있게 기록한다.
- **A4. 로그 reader:** snapshot, replay와 live 관찰을 같은 시간순 화면으로 합성한다.

### Requirements

**워커와 표시 구조**

- R1. 각 로그 구간은 executor 역할명이 아니라 Run에 고정된 exact Agent ID를 발행 워커로 표시해야 한다.
- R2. 로그는 전체 Task의 시간순 기록을 유지하면서 워커별 레일로 출처를 구분해야 한다.
- R3. 고정된 `구현`, `검증`, `검토`, `수정`, `통합` 단계 탭과 정상 연결 안내를 로그에 표시하지 않아야 한다.

**실시간 활동 묶음**

- R4. 같은 워커의 연속 읽기·검색은 첫 호출부터 하나의 안정된 활동 묶음으로 만들고 후속 호출을 그 행에 증분해야 한다.
- R5. 열린 활동 묶음은 호출 수, 공개 대상과 `실행 중`·완료 수를 새 관찰이 올 때마다 갱신해야 한다.
- R6. 워커 변경, Agent 메시지, 파일 수정, 검사 또는 다른 비조사 행동이 도착하면 열린 조사 묶음을 확정하고 새 기록을 시작해야 한다.
- R7. 늦은 receipt는 기존 기록의 상태만 갱신해야 하며 행을 이동하거나 다시 합치지 않아야 한다.
- R8. 묶인 호출의 실패가 늦게 확인되면 묶음을 `일부 실패`로 표시하고 실패 관찰 뒤 도착하는 조사 호출부터 새 묶음을 시작해야 한다.

**공개 Tool 의미와 상태**

- R9. Studio는 strict native Tool 검증을 통과한 사실에서만 공개 action, bounded target과 summary를 만들어야 한다.
- R10. 접힌 기록은 action, 안전한 대상 또는 범위, aggregate 상태를 표시해야 한다.
- R11. 펼친 조사 묶음은 각 호출의 상대 파일 경로, 검색 범위, 검사 패키지·스크립트와 개별 상태를 표시할 수 있어야 한다.
- R12. 검색어, 전체 명령과 인자, 파일·patch 내용, stdout, stderr, 원시 오류, provider 진단과 raw Tool JSON은 public observation과 DOM에 포함하지 않아야 한다.
- R13. `pending`은 `실행 중` 또는 `결과 대기`로 중립 표시하고 `failed`와 `effect_unknown`만 텍스트·아이콘 등 비색상 단서로 구분해야 한다.

**격리와 복구**

- R14. public log journal, 활동 제목, 묶음과 표시 상태는 다음 모델 요청이나 Agent context에 자동 포함되지 않아야 한다.
- R15. 공개 로그는 Tool authority, retry·resume 판단, Flow acceptance와 완료 판정의 입력이 되지 않아야 한다.
- R16. snapshot, replay와 reconnect는 같은 observation 순서에서 동일한 워커 레일과 활동 묶음을 재구성해야 한다.
- R17. live 갱신과 늦은 receipt 중에도 열린 묶음, 첫 visible record, scroll, follow·unread와 focus를 유지해야 한다.

### Key Flows

- F1. 조사 활동의 증분 표시
  - **Trigger:** 워커의 첫 읽기 또는 검색 call이 commit된다.
  - **Actors:** A2, A3, A4
  - **Steps:** reader가 워커 레일에 활동 묶음을 만들고, 같은 워커의 후속 조사 call과 receipt를 같은 행에 반영한다.
  - **Outcome:** 사용자는 invocation 종료 전부터 조사 대상과 진행 상태를 본다.
  - **Covers:** R1, R2, R4, R5, R9, R10
- F2. 활동 경계와 늦은 결과
  - **Trigger:** 다른 워커, 메시지, 수정·검사 또는 늦은 실패 receipt가 도착한다.
  - **Actors:** A3, A4
  - **Steps:** reader는 열린 묶음을 확정하고 새 기록을 만들며, 늦은 결과는 원래 기록의 상태만 갱신한다.
  - **Outcome:** chronology와 읽기 위치를 보존하면서 실패를 숨기지 않는다.
  - **Covers:** R6–R8, R13, R17
- F3. 이력 복원
  - **Trigger:** 사용자가 Task를 다시 열거나 stream이 reconnect된다.
  - **Actors:** A1, A3, A4
  - **Steps:** snapshot과 replay를 live와 같은 reducer에 적용하고 exact Agent identity와 공개 관찰 순서로 화면을 재구성한다.
  - **Outcome:** 이전 화면과 같은 워커 레일·묶음·상태가 중복 없이 복원된다.
  - **Covers:** R1, R16, R17

### Acceptance Examples

- AE1. **Covers R1–R5.** `agent/haru`의 첫 파일 읽기 뒤 같은 워커의 검색과 추가 읽기가 오면 새 행 세 개가 아니라 `코드 조사 3건`인 한 행이 제자리에서 갱신된다.
- AE2. **Covers R6, R7.** 조사 중 파일 수정 call이 오면 조사 묶음은 확정되고 수정은 새 행이 된다. 조사 receipt가 늦게 와도 두 행의 위치는 바뀌지 않는다.
- AE3. **Covers R8, R13.** 확정된 조사 묶음의 한 호출이 나중에 실패하면 행은 이동하지 않고 `일부 실패`가 되며 다음 조사는 새 묶음에서 시작한다.
- AE4. **Covers R9–R12.** 파일 읽기는 workspace-relative path, 검색은 scope, 검사는 package 또는 script를 표시하지만 sentinel 검색어·argv·본문·stdout·stderr·오류는 observation, transport와 DOM 어디에도 나타나지 않는다.
- AE5. **Covers R14, R15.** 공개 activity title과 worker rail을 바꾸어도 다음 model request bytes, effective Tool authority, retry decision과 Flow result가 바뀌지 않는다.
- AE6. **Covers R16, R17.** live에서 만든 묶음을 snapshot과 replay로 다시 읽으면 같은 행과 상태가 나오며 펼침·focus·첫 visible record offset이 유지된다.
- AE7. **Covers R3, R13.** 정상 연결 상태와 pending call은 경고로 보이지 않고, 실패와 effect unknown만 문구와 비색상 단서로 식별된다.

### Success Criteria

- 사용자는 각 활동 묶음에서 발행 워커, 관찰 가능한 행동, 안전한 대상과 현재 결과를 확인할 수 있다.
- 반복 읽기·검색은 호출 수에 비례해 최상위 행을 늘리지 않는다.
- snapshot, replay와 live가 동일한 표시 결과를 만들고 수동 읽기 상태를 보존한다.
- 기존 public/private 경계와 Agent context 격리가 회귀하지 않는다.

### Scope Boundaries

**In scope**

- Task 진척의 public Tool projection, live reducer, worker attribution, activity grouping과 상태 표시.
- 현재 desktop 및 좁은 viewport의 chronology, expansion, anchor, follow·unread 동작.

**Deferred until observed need**

- 추가적인 공개 실패 진단, stdout·stderr의 선별 공개와 성능 수치 UI.
- 워커 필터, 검색, 별도 worker navigation과 활동 통계.

**Out of scope**

- Agent context, Tool authority, Flow lifecycle와 retry·resume 정책의 변경.
- raw provider frame, Tool arguments·output·error 또는 private continuation의 브라우저 fallback.
- 새 로그 service, broker, compatibility path, migration 또는 과거 row backfill.

### Sources

- `docs/ui-design.md` — Task 전체 chronology, public Tool 상태, stable target과 reader 상태 계약.
- `web/README.md` — action·target·result 표시와 raw Tool fallback 금지.
- `docs/plans/2026-09-25-0845-feat-live-run-log-streaming-plan.md` — Studio public projection, durable snapshot·replay·live와 context 격리 계약.
- `internal/studio/run_log_public.go` — 현재 public observation allowlist와 Tool call projection.
- `web/run-overview.js`, `web/run-progress.js`, `web/log-presentation.js` — 현재 reducer, grouping과 표시 동작.
- Git history `7b337911`, `aecb8166`, `24c2984c`, `390c3bce`, `a310b5db` — 이전 의미 있는 Tool 요약과 live-stream 전환에서의 손실 지점.

