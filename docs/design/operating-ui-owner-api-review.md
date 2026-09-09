# 운영 UI와 owner API 연결부 독립 검토

이 문서는 M8-T24의 독립 source 검토·재현 근거다. Bridge UI가 수정 owner이며 Flow·Studio는 실제 command/receipt·이력의 정본이다. 제품 수정, 큐·handoff 갱신, Issue/PR 게시나 통합 승인을 대신하지 않는다. 범위는 [M8-T24](M8-B6-UI-OPERATIONS.md#m8-t24), 수정 명세는 [M11-T03](M11-REVIEW-FOLLOWUPS.md#m11-t03)과 [M11-T04](M11-REVIEW-FOLLOWUPS.md#m11-t04)다.

## 판정과 exact 입력

**확인된 P2 finding 2건. 무지적 PASS가 아니며 M8-T21 진입 승인을 부여하지 않는다.** 검토·지적 검증·후속 명세 인계와 수정·독립 재검토·통합은 별개다.

- 이 세션은 T08–T14 구현 세션과 별개인 `{solo}` 독립 Reviewer다. 외부 review 도구와 하위 에이전트를 사용하지 않았다.
- 구간 base: `d17d70cbc2f6ee0be2851fd5eae995a4304cf301`, tree `23f5e9581f4654211d134fa20895102a2801d7da` (M11-T02 이후/T08 직전).
- 검토 head 및 worker 시작 revision: `3b7664ee03cdc1259210794b1cccf038678fffa5`, tree `2d55a78ba9f9fe72e97c4c3cddf08866db3575b8`.
- 실제 구간: T08 → T09 → T10 → T11 → T12 → T13 → T14. `git log`와 구간 diff 경로를 확인했고 시작 worktree는 clean이었다.
- 검토 경로: `web`의 shell/intake/Graph/viewport/scope/Run/Lane view와 model·browser test, `internal/bridge`의 local API·Task/Run/message routes·execution projection, `internal/flow`의 Task list·Run detail, `internal/studio`의 Run detail·Lane inbox·loop/dispatch 저장 및 관련 focused test.
- 대조 정본: [UI 설계](../ui-design.md), [v2 reference 경계](../mockups/README.md), [T23 검토](execution-control-bridge-review.md), [실행 projection](../execution-projections.md), [현재 UI/API public 경계](../../web/README.md). v2 HTML 본문이 저장소에 없으므로 pixel-identical 판정을 하지 않는다.
- 기존 M11-T01/T02는 Flow preview policy와 Goal lifecycle finding이다. 현재 `loadScopePreviewSnapshot`은 Project policy/availability를 읽고 `scopeProgress`는 owner Goal 상태를 소비한다. 해당 focused 회귀를 재실행했다. 아래 UI message finding은 기존 두 Task와 중복되지 않는다. 기존 ID·상태·통합 결과는 변경하지 않았다.
- 원격 PR review 댓글·이전 gate 로그는 조회하지 않았다. 이번에 source의 기존 fixture를 재사용해 fresh 검증했다. 이 문서-only delta의 최종 commit/tree 및 target-ref는 relay가 기록한다. 위 tree는 **제품 검토 대상**이지 이 문서의 통합 identity가 아니다.

## 경계별 대조

| 경계 | source·검증 근거 | 이번 확인 |
| --- | --- | --- |
| Shell·theme·좁은 화면 | [mountShell](../../web/shell.js), `themes.css`, `test-shell.mjs` | 10개 theme 대비, native 키보드/focus, 320px, 상세 닫기·화면 전환 보존. Storage·가짜 성공·자동 dispatch 없음 |
| 입력·등록·목록 | [TaskController/createAPI](../../web/tasks-model.js), [mountTasks](../../web/tasks.js), [flowRoutes](../../internal/bridge/local_api_flow.go), `TestLocalAPITaskListPublishReplay` | Flow PublishCommand → durable receipt → owner 목록 재조회. 중복 입력·stale/거부·미확정 exact retry, 같은 Project 인증 갱신, 검색/접기와 scope 분리. 원본 JSON 입력은 현재 최소 입력 경계이며 신규 authoring wizard를 요구하지 않음 |
| Graph 선택·관계 | [taskGraphView](../../web/task-graph.js), `task-graph-model.js`, `test-graph-browser.mjs` | Task Edge와 내부 NodeRun 구분, 단일/복수/native 키보드 선택, 전이 선행/후속/병렬 표시. 선택 자체는 command가 아니며 source overlap 미보고를 물리 resource 대기로 위장하지 않음 |
| Viewport·전체화면 | [graphViewport](../../web/graph-viewport.js), [mountGraphFullscreen](../../web/graph-fullscreen.js), `test-viewport-browser.mjs` | 실제 SVG bounds·40 Task·두 축 scroll·zoom/100%/맞춤/선택 이동. refresh/목록/상세 후 위치, native exit·fallback·modal 우선 Esc 보존, 실행 mutation 없음 |
| Scope preview·승인·pause | [ScopeController](../../web/scope-model.js), [mountScope](../../web/scope.js), `test-scope.mjs`, `test-scope-browser.mjs` | owner closure·until/only·재사용·기존/범위 밖 Run을 그대로 소비. exact Graph/scope revision·digest 승인, stale에서 새 preview 요구. 승인 membership/초안 분리, pause/drain·resume 거부, query revision 혼합 시 stale/disabled, 불확실 응답 exact retry |
| Run·review·로그 이력 | [RunDetailController](../../web/run-detail-model.js), [mountRunDetail](../../web/run-detail.js), [runRoutes/runQueryLane](../../internal/bridge/local_api_run.go), `TestRunDetail*`, `TestLocalAPIRunDetailFence` | current LatestRun/과거 Run·retry/round 분리, 오래된 선택과 늦은 응답 fencing, C/H/M·findings/ref receipt·step 0 checkpoint·NoDispatch 표시. exact Project/Goal/NodeRun/Agent 연결, claim/private request/grant 비노출 |
| Projection·재접속 | [queryExecution](../../internal/bridge/execution_projection.go), Run 상세 refresh와 각 view refresh, `TestExecutionProjection*` | owner snapshot/cursor 재조회, partial failure를 정상 빈 상태로 해석하지 않음. 목록/scope/detail은 독립 관측이며 cross-owner atomicity나 자동 실시간 갱신을 주장하지 않음. Lane receipt 재대조 누락은 F02 |
| Lane 접수·안전 전달 | [LaneMessageController](../../web/lane-messages-model.js), [messageRoutes](../../internal/bridge/local_api_messages.go), [SubmitLaneMessage/bindLaneMessages](../../internal/studio/lane_messages.go), [saveLoop](../../internal/studio/loop_store.go) | private journal+receipt 원자 저장, same-command replay·payload 변경 거부. 빈 inbox도 invocation별 고정, 다음 invocation에만 note 전달, terminal 대기 메시지 거부, Goal/input/authority 변경은 새 admission 안내. UI 최초 거부 분류 F01과 재조회 F02는 별도 확인 |
| Local API 보안 | [LocalAPI.ServeHTTP](../../internal/bridge/local_api.go), [localAPIError](../../internal/bridge/local_api_errors.go), `TestLocalAPI*` | session·exact Origin/Host·Project·mutation fence와 strict JSON. UI bearer는 메모리 closure에만 보존. API별 scheduler·직접 table write·강제 성공/자원 회수 경로 없음 |

표는 지정된 경계의 source·focused 검증 결과이며 모든 결함의 부재 증명이 아니다. T21/T15/T16/T17의 설정 UI, T18 실제 backend 전체 UI acceptance, 최종 독립 마감과 M9 인계는 당겨 구현하거나 완료 처리하지 않았다.

## F01 — 최초의 확정적 메시지 거부를 미확정으로 잠금

- Severity: **P2**, owner: **Bridge UI**, 관련 T14. 후속: [M11-T03](M11-REVIEW-FOLLOWUPS.md#m11-t03).
- Exact source: 검토 head의 `web/lane-messages-model.js` `LaneMessageController.submit` (6–21), `web/lane-messages.js` `createLaneMessages.render` (18–22).
- `submit`은 전송 전에 `status = 'pending'`을 설정하고 모든 exception을 동일한 미확정으로 처리한다. `createAPI`가 전달한 `error.definitive`를 소비하지 않는다. `pending`이면 kind/body를 disabled로 만들고 기존 command 재확인만 허용한다.
- 대조: `web/tasks-model.js` `createAPI`는 최초 4xx(408 제외)를 definitive로 구분한다. 같은 파일의 `TaskController.send`와 `web/scope-model.js`의 `ScopeController.send`는 **이전 응답 유실이 없을 때만** 이를 rejected로 처리한다. `LocalAPI.ServeHTTP`는 mutation 권한 403을 owner 호출 전에 반환한다.
- 재현: 새 controller/아직 전송하지 않은 command에서 `createAPI`의 403 `owner_authority_denied` 응답을 받아 제출한다. 실제 browser DOM 관측은 `status: pending`, textarea `disabled: true`, 버튼 `동일 command 재확인`이다. Owner가 접수하지 않은 명령을 계속 미확정으로 표시한다.
- 영향: 사용자는 최초 요청이 거부됐다는 사실과 수정 가능한 입력 상태를 받지 못한다. 확정 거부를 해소할 수 없는 원본은 페이지 세션 동안 exact retry에 묶인다. 인증 갱신으로 해결 가능한 403도 잘못 분류된다. 실제 unauthorized write 또는 중복 전달을 재현한 것은 아니다.
- 수정은 모든 4xx를 무조건 unlock하는 방식이어서는 안 된다. 첫 응답이 유실된 뒤 retry에서 받은 401/403/409는 앞선 commit을 부정하지 않는다. 이때는 원본 target/command/body와 잠금을 계속 보존해야 한다.

## F02 — 메시지 재조회가 제출 receipt와 전달 상태를 재대조하지 않음

- Severity: **P2**, owner: **Bridge UI**, 관련 T14. 후속: [M11-T04](M11-REVIEW-FOLLOWUPS.md#m11-t04).
- Exact source: 검토 head의 `web/lane-messages-model.js` `LaneMessageController.refresh` (23–34)는 `entries/next/more`만 바꾸며 `receipt/status`는 갱신하지 않는다. `web/lane-messages.js` `render` (26–31)는 상단 상태에 이전 `model.receipt`, 목록에는 새 `entries`를 사용한다.
- Owner 대조: `bindLaneMessages`는 waiting을 `invocation_received`로, `saveLoop`는 남은 waiting을 `rejected/run_closed`로 원자 변경한다. `QueryLaneMessages`는 동일 Run/command/Sequence의 **현재** 상태를 반환한다. `TestLaneMessagesReachNextInvocationOnly`는 실제 local HTTP invocation과 reopen으로 이 전이를 검증한다. Sequence는 전달 변경 cursor가 아니다.
- 재현 A: `waiting` receipt를 받은 뒤 같은 identity의 `rejected/run_closed`를 query로 반환한다. 새로고침 후 상단은 `journal 접수 · 전달 대기`, 바로 아래 같은 command 목록은 `전달 거부 · run_closed`다. 현재 상태가 아닌 최초 receipt라고 구분하는 표기도 없다.
- 재현 B: submit 응답 유실 후 같은 command/body/kind/Run의 receipt가 query에서 발견돼도 `status`는 `pending`, textarea는 disabled로 남는다. 실제 owner 접수 evidence를 얻은 재접속 조회가 미확정을 해소하지 못한다. Exact submit retry로 복구 가능한 경로는 남아 있으므로 데이터 소실이나 영구 backend lock으로 과장하지 않는다.
- 수정은 query에서 exact command와 대상·본문·kind까지 대조하고 관측된 현재 전달 상태를 일관되게 표시해야 한다. 첫 page에 없다는 사실만으로 미접수/거부를 추정하거나 새 command를 만들면 안 된다. 오래된 in-flight page가 이미 관측한 terminal/invocation receipt를 되돌리지 않아야 한다.

## 실행한 검증과 evidence

제품 코드를 바꾸지 않는 독립 리뷰이므로 red→구현→green 대신 기존 regression과 결함 characterization을 실행했다. 아래 characterization의 PASS는 **결함이 재현됐다는 뜻**이며 수정된 기대 동작의 green이 아니다. 수정자는 M11 수용 조건대로 기대값을 먼저 red로 고정한다.

환경: `go1.26.5 windows/amd64`, Node `v24.16.0`, 설치된 Microsoft Edge headless. Linux native·live provider·remote Git 작업은 미수행이다. Gate/scratch 기준 경로 `<tmp>`는 relay 주입 `C:/work/igor-theora/.relay/worker-sessions/M8-T24-3b7664ee03cd/tmp`다.

| 실행 | 결과·로그 |
| --- | --- |
| `web`에서 `npm run build` (내부 `npm run check`, `go test .`) | exit 0, `web-build.log`; dependency 설치·dist 생성 불필요 |
| `web`에서 `npm test` (`BROWSER_PATH`=설치 Edge, `TASK_TMP`=`<tmp>`) | exit 0, `browser.log`; intake/Graph/viewport/scope/Run/Lane·키보드·320px·10 theme 회귀, screenshot 4개 |
| `go test ./internal/flow ./internal/studio ./internal/bridge -run "TestLocalAPI\|TestExecutionProjection\|TestRunDetail\|TestLaneMessage\|TestScopePreview\|TestScopeApproval\|TestScopeClaim\|TestExecutionControl\|TestProjectAdmission" -count=1` | exit 0, `owners-focused.log`; 세 package PASS, M11 선행 수정의 policy/progress HTTP regression 포함 |
| `node <tmp>/make-review-browser.mjs` 후 `node <tmp>/review-browser.mjs` | exit 0, `review-browser.log`; 현재 browser harness를 scratch에서 재사용하고 production `createAPI`/Lane model/view를 import하여 F01/F02 DOM characterization. 생성기·script는 scratch에 보존 |
| `go build -o <tmp>/structurecheck.exe ./cmd/structurecheck` 후 `<tmp>/structurecheck.exe -root .` | exit 0, `structure.json`, `structure.stderr`; `complete: true`, hard/blocking 0, soft warning 22 |

표의 `\|`는 Markdown escape다. 실제 shell 정규식은 일반 `|`를 사용한다. 최초 환경 명령은 cmd의 같은 줄 `%TASK_TMP%` 확장 때문에 로그 경로를 찾지 못했으며, 이후 주입된 literal 경로로 위 검증을 정상 수행했다. Git tree 조회도 cmd에서 caret를 보존하도록 revision을 따옴표로 감싼 결과를 사용했다.

두 산출물의 local link/anchor 37개, UTF-8/BOM 없음/newline 종단과 `git diff --check`도 PASS다 (`docs-validation.log`). 문서-only 변경으로 code/UI 수정 gate의 추가 실행 대상은 없다.

Browser는 transport fixture를 사용하고 owner integration은 Go HTTP/실제 local invocation fixture로 별도 대조했다. Browser를 실제 운영 backend 전체 실행에 연결한 end-to-end acceptance나 screenshot의 수동 pixel 검토를 수행했다고 주장하지 않는다. T18은 이 경계를 유지한다. 기존 회귀는 새 finding을 잡지 못했으므로 통과 로그를 무지적 PASS 근거로 사용하지 않는다.

## Coordinator 게시·통합 입력

- 이 문서와 T23 원 리뷰를 M8-T24 PR/Issue에서 연결한다. 원 PR/Issue 번호가 이 attempt에 제공되지 않아 외부 조회·게시를 수행하지 않았다. 게시·큐 편성·진행/완료 상태는 coordinator/AR 소유다.
- M11-T03/T04 Issue에서 해당 F01/F02와 exact base/head/tree·재현·수용 조건을 역참조하고 수정 PR을 연결한다. 번호 미게시를 완료로 간주하지 않는다.
- 수정 delta와 영향 경계의 별도 독립 재검토, focused 회귀, fresh 구조 gate, reviewed tree 일치, non-force 통합·target-ref 확인 이후에만 T21을 재개한다. 이번 리뷰 Task 자체를 미완료로 묶어 M11 실행을 차단하는 순환 의존성을 만들지 않는다.
- T18/최종 독립 마감에는 기존 T23/M11-T01/T02 근거와 이번 F01/F02 수정 evidence를 함께 제공한다. 새 설정 화면이나 Room request/mid-turn steering 구현을 이번 후속 명세에 섞지 않는다.
