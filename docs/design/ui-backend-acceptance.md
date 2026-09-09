# 실제 backend UI acceptance evidence

이 문서는 M8-T18의 재현 가능한 검증 산출물과 B7 소비 경계를 설명한다. 실행 상태·queue·handoff 정본을 갱신하거나 독립 review/B7 cutover 완료를 선언하지 않는다. 화면 계약은 [UI acceptance](../ui-design.md#10-b6-ui와-b7-acceptance), 실행 정본은 [실행 범위](../execution-scopes.md)다.

## 검증 대상과 수정

- Base: `66d2ae02b1848e9cbdbb051322e6c0e5a3e35a9a`. Head는 worker가 만들지 않으며 최종 diff/tree identity는 relay가 고정한다.
- `internal/bridge/ui_backend_acceptance_test.go`: 기존 `harnessBundle`, `harnessClaim`, `admitDetailFixture`를 `StartLocalAPI`와 연결한다. DB seed나 UI scheduler를 추가하지 않는다.
- `web/test-backend-browser.mjs`, `web/backend-browser-driver.mjs`, `web/run-backend-acceptance.mjs`: native Edge/Chromium이 제품 `/main.js`를 로드하고 실제 authenticated fetch를 사용한다. Transport interception, 가짜 HTTP receipt, browser storage 정본을 사용하지 않는다.
- `internal/bridge/ui_shell.go`, `ui_shell_test.go`: embed된 rotation 두 module의 HTTP allowlist 누락을 수정한다. 신규 backend browser가 초기화 실패를 검출했고, `TestLocalAPIUIShell`에서 `/rotation-settings.js: 401 unauthorized` red를 확인했다. API/session/Origin/CSP 정책은 유지한다.

## 실제 backend browser 검증

`TestUIBackendAcceptance`는 세 번의 새 browser 세션에서 다음을 대조한다.

1. UI에서 실제 Flow publish를 중복 제출하고 두 Task의 목록/Graph identity와 선택 보존을 확인한다. 선택과 scope 승인은 별도 조작이다.
2. UI에서 Project concurrency, trusted-local 위험 명시 승인, rotation policy와 Task A까지 scope를 설정한다. UI에 표시된 command/receipt를 파싱해 같은 owner API 재전송 결과와 exact 비교한다. Profile scope digest는 테스트용이며 production 실행 승인으로 재사용하지 않는다.
3. 승인 뒤 테스트 host가 Flow claim과 Studio manifest admission을 수행한다. UI에서 exact NodeRun/AgentRun manifest를 조회하고 Lane note를 접수한다. Owner journal에 하나만 존재하고 replay가 같은 receipt인지 확인한다. UI pause는 durable receipt와 대조한다.
4. 테스트 executor의 `effect_unknown` 결과를 Flow settlement로 기록한다. 실제 provider 호출 성공을 만들지 않는다. 서버/owner store를 닫고 같은 data directory에서 다시 연다.
5. 새 session으로 UI에서 scope/pause/quarantined drain, 설정 revision 1, exact profile command, sequential rotation과 대기 메시지를 조회한다. 재시작 전후 Flow Run detail·Studio manifest/event·journal을 비교하며 새 claim은 `execution_paused`로 차단된다. 320px 설정 화면과 bearer DOM/storage 비노출도 확인한다.

기존 Run 성공·review·publish는 위 작은 fixture가 대신 증명하지 않는다. 메시지의 `waiting`은 원격 전달이 아니며, 실제 다음 invocation inbox 전달은 아래 기존 owner 회귀가 별도로 검증한다.

## 재사용한 경계별 evidence

| 경계 | 실제 owner 테스트 / browser evidence |
| --- | --- |
| F 완료와 G claim 경합 | `internal/flow/scope_claim_safety_test.go`: `TestScopeClaimEndpointCompletionRace` — F settlement와 다음 claim 경합, G pending·scope 제외 유지 |
| 복수 Goal 공통 capacity | `internal/flow/project_admission_test.go`: `TestProjectAdmissionAtomicSharedCapacity`, `TestProjectAdmissionPriorityAndSharedCapacity` — 동시 claim 8개 중 capacity 1의 winner 하나, stable priority/replay |
| 개별 조기 전진·통합 | 같은 파일의 `TestProjectAdmissionExactIntegrationAdvancesWithoutSiblingBarrier` — sibling barrier 없이 exact integration 뒤 전진 |
| scope 축소·unknown·restart | `internal/flow/scope_approval_safety_test.go`: `TestScopeApprovalShrinkReopenPreservesUnknownEffect`; `execution_control_safety_test.go`: `TestExecutionControlReopenPreservesQuarantine` |
| 프로필·설정·과거 Run | `TestLocalAPIProjectSettingsReceiptsAfterReconnect`, `TestLocalAPIRunDetailFence`, `TestRunDetail*`, `TestExecutionPolicy*` |
| role/account/rotation | `TestLocalAPIRoleSettingsCurrentAndValidation`, `TestRoleRouteValidation*`, `TestLocalAPIAccount*`, `TestOAuthOperations*`, `TestRotationSettingsQueryAndCAS`, `TestResourceSettingsQueryAuthority` |
| Lane 실제 invocation 경계 | `internal/studio/lane_messages_windows_test.go`: `TestLaneMessagesReachNextInvocationOnly`; `TestLaneMessageBoundaryReplay`; `TestLocalAPILaneMessages` |
| cursor/부분 조회 실패 | `TestExecutionProjection*`, Bridge execution pagination 회귀 |
| 대형 Graph·키보드·viewport | `npm test`의 `test-viewport-browser.mjs` 40 Task, 320/1440px, fullscreen/Esc·scroll/zoom 보존. 이는 transport fixture이며 실제 backend 스케줄링 증거와 구분 |
| stale·유실 응답·재전송 | 기존 scope/settings/role/account/rotation/Lane browser 및 controller 회귀. 실제 owner CAS/replay는 Go suite와 신규 backend receipt 비교로 대조 |

## 재현 명령과 결과

`BROWSER_PATH`는 설치된 Chromium/Edge executable, `TASK_TMP`는 relay의 `paths.tmp`로 설정한다. 설치할 npm dependency는 없다. `npm run test:backend`는 Go test scratch도 `TASK_TMP` 아래에 둔다. Bearer는 child stdin과 browser 메모리로만 전달하며 로그/argv/URL에 넣지 않는다.

```text
npm --prefix web run test:backend
npm --prefix web run build
npm --prefix web test
go test ./internal/flow ./internal/studio ./internal/bridge -count=1
go build -o <task-tmp>/structurecheck.exe ./cmd/structurecheck
<task-tmp>/structurecheck.exe -root .
```

이번 검증은 Windows native Edge·Go 1.26.5·Node 24.16.0에서 수행했다. 다른 OS native 실행이나 live provider 인증·secret 변경은 수행하지 않았다. Go suite의 명시적 live/환경 의존 skip은 live 검증 성공으로 계산하지 않는다. `THEORA_UI_ACCEPTANCE=1` 없이 일반 Go suite를 돌리면 신규 browser test는 명시적으로 skip되므로 별도 npm 명령의 PASS가 필요하다.

- 실제 backend browser: PASS, task scratch `backend-acceptance.log`.
- 기존 browser fixture와 4개 shell screenshot: PASS, `browser-fixtures.log`, `shell-{work,settings}-{320,1440}.png`.
- Web check/build: PASS.
- Flow/Studio/Bridge Go suite: PASS, 43 shards. Harness 보존 evidence: `C:/Users/user/AppData/Local/Temp/igor-go-5EzJvT` (plan `fb010bc22e12998a8191058307dd967a9ce1737b0af3d884329db51ba81f0c5f`). 이 위치는 harness가 자동 선택한 결과이며 worker scratch와 구분한다.
- 구조 gate: PASS, exit 0. stdout `structure.json`, stderr `structure.stderr` (empty). 신규 acceptance 함수의 복잡도 19를 receipt 대조 책임 분리로 해소했다. 기존 soft advisory는 blocking finding과 구분한다. 신규 `TestUIBackendAcceptance`의 62 logical lines는 서버 close/reopen 전후 동일 evidence 비교의 단일 수명주기를 유지하기 위한 soft 예외 근거이며 hard finding은 0이다.

Task scratch는 `C:/work/igor-theora/.relay/worker-sessions/M8-T18-66d2ae02b184/tmp`다. Screenshot은 제품 rendering evidence이지 승인 v2와 pixel-identical 대조 증거가 아니다.

## B7 소비 경계

B7은 위 명령과 exact owner receipt 비교를 재사용하되 실제 자기 source Task의 UI 설정·등록·scope 승인, 독립 review, exact candidate/ref 게시와 다음 Task 시작을 별도로 검증한다. 테스트 `test-script` executor, 임의 fixture scope digest, admission-only manifest를 production 실행 설정으로 가져가지 않는다. `ProcessApproval`의 ID/digest와 payload, Flow policy/scope revision, Crew config revision, Studio rotation snapshot을 새 Run manifest 및 실제 dispatch 권한과 다시 연결해야 한다. 본 문서는 독립 reviewer 판정, non-force 통합 또는 target-ref 확인을 대체하지 않는다.
