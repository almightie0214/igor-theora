# 독립 기능의 수정 파일을 나눈다 (feature-owned-files)

독립적인 기능 변경은 기능 소유 파일에서 끝나고, 중앙 선언·경로 목록을 함께 수정하느라 발생하는 Task 대기가 줄어든다.

> 초안 revision 6, 2026-10-29. 재측정 head `0a1d59dbe7ccedc2af9b283048fed4c5718f8096`. revision 2의 독립 검토 지적(§3.3 분모 설명, §6 콘솔 Task 순차 비용, Task 8·9의 최상위 Test 금지, Task 6–10 brief 구체화)을 반영했다. revision 4는 revision 3의 범위를 유지하고 §6의 충돌 부재 단정을 해당 Task끼리의 동시 편집 회피로 정정했다. revision 5는 사용자의 등록·전환 진행 요청에 따라 §4의 실재 독립 확인 쌍과 등록 전 경로 판정을 고정했다. Task의 결과·범위·의존·검증 강도는 revision 4와 같다. 등록과 전환은 현재 대화에서 별도로 승인되었으며 revision 6은 자동시작 OFF의 CLI 대기등록과 경로별 실행 대기를 구분했다. §5의 운영조건을 확인해 수행한다. 등록 전 독립 설계 검토와 현행 main/카드 재대조 결과는 운영 증거에 남긴다.

## 0. 결과

사용자의 처음 요청은 “서로 다른 방향의 태스크가 같은 파일을 고치기 위해서 대기하는걸 없애고 싶다”이다. 개선 작업 중 구조 정리를 먼저 넣고, 착륙한 구조에서 touches를 재계산한 뒤 작업을 이어가는 방향과 “먼저 설계초안”을 쓰는 범위를 합의했다. 파일 크기 감소와 패키지 분할은 목표가 아니다.

### 결과와 범위

- R1. Agent의 캐시 관측·한도·Task 입력·검토 자료, Engine의 한도·역할·Git·의존 주입 선언은 변경 이유별 파일을 가진다. 공개 API와 공통 Spec/Result/Deps/Engine 계약은 유지한다.
- R2. 기존 콘솔 기능군 안에서 endpoint를 추가·수정할 때 그 기능의 경로·정책·실행기 선언을 수정하면 된다. 중앙의 경로 존재·메서드·Fetch-Site·출처 허용·dispatch 목록을 별도로 갱신하지 않는다.
- R3. 현재 endpoint, 요청·응답·저장 형식, 오류 순서, 인증/출처/본문 경계, 설정 저장, 실행 상태와 잠금 소유는 유지한다. 새 기능·패키지·dependency·표·역할·설정은 추가하지 않는다.
- R4. 현재 실행분과 worktree를 보존한다. 분할과 경로 갱신이 끝나기 전에 옛 작업 범위를 새 범위처럼 좁혀 스케줄하지 않는다.
- R5. 개선은 동일한 일반 Task 집합의 독립 쌍에 대해 분할 전후의 실제 수정 경로 전체를 대조해 보고한다. 공통 허브 이름 삭제, Task 자연 완료, 의존 edge 추가를 성과로 세지 않는다.

이번 첫 Goal은 위 선언 파일들과 콘솔 서버 경로/기능 실행기 경계를 다룬다. R2의 중앙 목록 제거는 서버 production 코드 안의 경로·정책·dispatch 목록을 뜻한다. DESIGN §18.11의 endpoint 문서 표와 uicheck 화면 목록을 자동화하는 것은 후속 범위다. `stages.go`, `scheduler.go`, Spec의 전면 중첩화, Engine의 전체 상태 묶기와 문서 분할은 §6의 후속 후보로 둔다.

### 완료 확인

1. §7의 기존 동작 테스트와 새 경로 연결 하위 사례가 각 후보 gate에서 통과하고 독립 리뷰 PASS를 받아야 한다. 전체 검사는 gate가 한다. 현재 gate는 build, vet, affected Go tests, structurecheck, uicheck를 포함한다.
2. 서로 다른 두 기존 기능군의 endpoint를 연결하는 테스트가 공통 목록 수정 없이 실제 HTTP handler까지 도달한다. 정상 요청의 결과뿐 아니라 거부된 요청의 쓰기 없음도 검사한다. 테스트용 기능은 제품 endpoint로 등록하지 않는다.
3. 등록 시 고정할 실제 일반 Task 쌍 중 최소 한 쌍은 기존 공통 파일 때문에 발생하던 경로 겹침이 사라지고, 공유 설정·의존·슬롯을 바꾸지 않은 `graph.Startable` 판정에서 함께 선택 가능한 것을 확인한다. 세부 표에는 다른 공통 파일 때문에 남는 쌍도 모두 남긴다. 재산정 후 그런 쌍이 하나도 없으면 이 Goal의 대기 감소 완료 조건은 미충족이며 “파일 정리 완료”로 대신 보고하지 않는다.
4. 모든 Task와 엔진이 덧붙인 goal-review가 통합 head에서 done인 뒤, §5의 영향 카드 갱신·재개와 결과 기록까지 운영자가 확인한다. 코드 Goal done과 운영 전환 완료는 따로 보고한다.
5. 착륙 뒤 운영자가 별도 임시 프로젝트 두 개·임시 홈·테스트 포트에서 보드/상세/설정/설계 대화/사용량의 읽기와 쓰기를 확인한다. UI를 바꾸는 Goal은 아니지만 HTTP refactor 회귀 확인을 위해 1440px·390px에서 대표 화면과 출처 선택·오류를 관찰한다. UI 표준·UI/UX 원칙의 현행 외형과 동작을 유지하고 운영 계정이나 DB를 테스트 자료로 쓰지 않는다. 관찰 원문·화면·사용 revision은 `.theora/evidence/feature-owned-files/`에 남긴다. 이 수동 관찰은 리뷰 전 필수 check가 아니다.

설계 시점에 위 검사들을 실행했다고 주장하지 않는다. Task `checks`는 모두 `[]`다. 등록 전에 필수 argv를 추가하려면 현재 main에서 같은 argv의 exit 0과 attempt/candidate gate에서 실행 가능한 조건을 먼저 확인한다.

## 1. 부족한 것과 확인한 근거

1-1. `core/agent/types.go:37–74`은 Limits와 기본값/검증, `:205` 부근은 TaskInput·Decision·검토 결과 선언, `:386`은 캐시 판정을 가진다. 실제 동작 소유 파일은 `core/agent/task_input.go`, `decision.go`, `cache_refresh.go:18`에 이미 있다. 캐시 송신 worker와 캐시 관측은 서로 다른 변경 이유이므로 합치지 않는다.
1-2. `core/engine/types.go:54`의 Git, `:156`의 Role/Roles, `:163`의 Limits, `:190`의 Deps가 같은 파일에 있다. 현재 카드에서는 한도 제거·역할 제거·Git의 budget 계약 제거·Task 대화 주입이 각각 이 파일을 요청한다. 다만 Deps나 Engine 자체를 함께 바꾸는 수요는 실제 공유 계약이므로 이동만으로 없어지지 않는다.
1-3. `cmd/theora/console_api.go:55`, `:95`, `:273`, `:309`는 전체 경로·shell·Fetch-Site·조회 dispatch를 각각 소유하며, 같은 파일 `:385` 이후에는 Goal/Task/Done/Usage 행을 만든다. `console_project_detail.go:32`의 상세 출처 판정도 중앙 경로 지식이다.
1-4. `cmd/theora/console_write.go:98`, `:141`, `:196`, `:407`은 쓰기 경로·Fetch-Site·action·configuration 목록을 따로 둔다. 같은 파일에 프로젝트·설정·Goal 쓰기 구현도 있다. `ui.go:124`의 메서드, `console_project_detail.go:110`의 대상 허용도 함께 연결해야 한다.
1-5. `cmd/theora/ui.go:49`의 Host/Funnel→POST Origin→메서드→경로→특수 소유 요청 순서, `:103`의 JSON/text 오류 선택, `console_push.go:31`의 Push/live settings와 `push_origin.go:18`의 추가 origin 경계는 재사용한다. 경로만 registry에 옮기고 이 목록들을 남기면 R2를 만족하지 못한다.
1-6. `core/graph/ready.go:65`의 Startable은 `:110`의 TouchesBlock을 통해 공유 경로를 제외하고 `:137`의 TouchesOverlap으로 상대 경로 포함 관계를 판정한다. 파일을 나눠도 Task의 디렉터리 touches나 공통 테스트 경로가 남으면 대기는 남는다. `docs/code-structure-policy.md:71`의 변경 이유별 소유와 `docs/design/console-feature-split.md:3`의 기능 등록 전례를 재사용한다.
1-7. `docs/core/design/11-config.md:70,218`은 shared_paths의 다음 admission 적용과 열린 run의 snapshot을 정하고, `04-execution.md` §4.5·`:384`는 자리 판단마다 현재 그래프·선택·목록으로 재계산한다고 정한다. touches 변경은 이후 admission에 반영되지만 실행 중 packet을 소급 교체하지 않는다. `core/engine/task_stop.go:17`의 stop은 실제 취소이므로 자연 완료 대기에 사용하면 안 된다. `core/graph/execution.go:16`의 start는 미완료 선행도 선택한다.
1-8. `core/store/goal_update.go:432`·`:465`의 Goal review 경로 재계산은 새 Task 추가 때만 일어난다. 기존 Task의 경로만 바꾸는 전환에서는 미완료 goal-review를 별도 갱신해야 한다. `core/engine/goal_review.go:41`의 최초 Goal review는 일반 admission과 다른 경로라 구현 Task의 대기 지표에서 분리해야 한다.
1-9. `core/policy/tests_test.go:69`의 `contractTest`는 `*testing.T` 인자 하나를 받는 모든 최상위 `Test*`를 `docs/core/TESTS.md`의 계약 이름과 1:1로 대조한다. 새 최상위 테스트를 만드는 Task만 TESTS.md를 고치고, 나머지 Task는 기존 최상위 테스트 안의 `t.Run` 하위 사례만 더한다.

근거의 line은 조사 시점의 위치다. 구현·등록 전에 선언 이름과 현행 source를 다시 대조한다. 코드·발행 설계가 실제 정책의 정본이며 과거 문서의 줄 수·경로를 현재 측정값으로 쓰지 않는다.

## 2. 선언과 기능 실행기의 소유

KTD1. 같은 package 안에서 기존 선언과 구현을 옮긴다. exported 이름·필드·method·JSON·오류를 바꾸지 않으므로 caller의 API 변환이 필요 없다. 단순 이동에는 위치만 검사하는 테스트를 추가하지 않는다. §7의 기존 동작 검증을 사용한다.

| 현재 교차점 | 이번 소유 위치 | 남는 공유 계약 |
| --- | --- | --- |
| agent 캐시 관측 | `core/agent/cache_observation.go` | 본 요청·refresh의 같은 관측 함수 사용 |
| agent 한도·입력·결정·검토 선언 | `limits.go`, 기존 `task_input.go`·`decision.go`, `review.go` | Spec/Result에 새 필드를 넣는 변경 |
| engine Git·역할·한도·주입 | `git_contract.go`, `roles.go`, `limits.go`, `deps.go` | 같은 Git/Deps/Engine 계약을 바꾸는 변경 |
| Goal/Task/Done/Usage 행 구성 | `cmd/theora/console_goal.go`, `console_task.go`, `console_done.go`, 새 `console_usage.go` | snapshot 조립과 같은 기능 내부 자료 구조 |
| 프로젝트·설정·Goal 쓰기 | `console_project_write.go`, 기존 `console_roles.go`·`console_cache.go`, `console_limits.go`, `console_goal_write.go` | 공통 transport·JSON decode와 실제 같은 설정 계약 |

Engine의 mutex·job·worker 상태와 Spec 전체 구조는 이번에 옮기지 않는다. API·잠금·copy 경계가 달라지는 중첩 구조체 도입은 현재 큐의 선언 이동 효과와 별개다. 단순히 파일 하나를 또 다른 거대 types 파일로 바꾸지 않는다.

## 3. 콘솔 경로의 단일 기능 소유

KTD2. `cmd/theora/console_routes.go`는 비공개 경로 계약과 고정 기능 합성만 소유한다. 기존 기능 파일이 자기 endpoint의 주소 문법, 허용 메서드, 오류 응답 방식, 추가 Fetch-Site 검사, 명시 출처 허용, 본문 방식/상한과 실행기를 함께 제공한다. 기능군 연결은 한 합성 지점에서 하며 요청 동안 변경하지 않는다. `init`, 전역 가변 등록, plugin loader, 새 router dependency는 사용하지 않는다.

기능군은 shell/static, Task·Goal·완료·사용량, 프로젝트, 설계 대화, 계정/provider/quota, 역할·모델·한도·캐시 등 설정, 비교, 실행/프로세스, Push이다. 설정도 역할·모델·한도·캐시의 기존 파일이 세부 선언을 소유한다. 모든 설정 endpoint를 새 중앙 settings 목록으로 몰지 않는다. 기존 기능군 내부 endpoint 추가는 그 기능의 선언/구현/테스트만 고친다. 새로운 기능군을 처음 연결할 때 합성 목록 한 곳을 고치는 것은 실제 통합 경계로 남긴다.

이 계약은 정확한 주소와 현재의 동적 주소 파서를 재사용한다. 알려진 prefix 아래 모든 하위 경로를 허용하지 않는다. 같은 주소/메서드의 중복 소유는 거부하며 기능 순서의 우연한 우선순위로 해결하지 않는다. exact 주소는 합성 시 중복을 확인한다. 동적 주소 파서는 기존처럼 형식 검증을 하고 서로 다른 기능군에 동시에 매칭되는 요청은 실행기 호출 전에 거부한다. 중복·잘못된 동적 주소의 검사 방식은 §7의 실제 요청 테스트로 확인한다. 범용 정규식 라우터나 새 URL 정규화/redirect는 도입하지 않는다.

공통 transport는 Host/Funnel과 POST Origin, 기본 헤더 및 응답 수명을 계속 소유한다. 경로 계약의 순수 조회는 가능하지만 거부의 우선순위를 바꾸지 않는다. 모르는 경로도 기존 메서드 판정 순서에 따라 GET 404와 POST 405 등이 구분되는 현재 결과를 보존한다. `/settings/roles`는 GET·POST 합성, `/usage`는 Accept에 따른 shell/text 및 `Vary: Accept`를 유지한다. form·JSON·이미지 원문·SSE·stream·execution 명령 응답·Push의 별도 origin은 각 기존 실행기에서 처리한다.

KTD3. 조회 전환과 쓰기 전환을 나눠 각 착륙 시 서버를 동작시킨다. 조회 Task가 공통 계약과 동일 주소의 메서드 합성을 먼저 제공하고, 쓰기 Task가 이를 소비해 나머지 중앙 목록을 제거한다. 중간 상태에서도 현행 쓰기 동작은 유지한다. 최종 상태에 이중 경로 목록·fallback·이전 계약 선택 비트를 남기지 않는다. 기능 구현 추출은 이 연결이 사용할 기존 함수 계약을 제공한다. 파일 충돌만을 이유로 Task deps를 만들지 않는다.

HTTP 동작과 외형은 바꾸지 않는다. 경로 소유·조립 설명은 DESIGN §18.1–§18.3에, 기존 보안 경계의 소비 관계는 §13.3에 현재형으로 반영한다. UI 디자인 표준과 UI/UX 원칙은 기존 화면을 유지할 기준으로만 인용한다.

### 3.1 기능군·메서드·최종 소유 파일 대조표

아래 표는 revision 6의 한 번의 이전 설계/대조 자료이며 별도 runtime 등록 정본이 아니다. 같은 기능군 안의 주소·메서드·Fetch-Site·출처·본문·실행기는 최종 소유 파일에서 함께 선언한다. shell 페이지 주소는 해당 기능이 소유하고 공용 shell renderer는 `console_asset.go`가 제공한다. 동적 `{...}` 표기는 기존 parser의 문법을 가리키며 새 정규식/일괄 prefix 허용을 뜻하지 않는다. 기능 내부 자료 검증은 남겨도 되지만 중앙에서 같은 주소 정책을 다시 나열하지 않는다. 표의 소유 파일은 현행 구현 함수의 위치와 대조했다(`credits`→`console_order.go`, `shownModels`→`console_shown.go`, `retroRun`·`retroSettings`→`console_retro.go`, `judge*`→`console_judge.go`, `inboxDismiss`→`console_inbox.go`, `goalStop`→`goal_stop.go`, `language`→`console_write.go`에서 새 `console_language.go`로).

| 기능군 | 최종 소유 파일 | GET 주소/문법 | POST 주소 | 선언/연결 Task |
|---|---|---|---|---|
| assets | `cmd/theora/console_asset.go` | `/visual` · `/static/console.css` · `/static/console.js` · `/static/design.js` · `/static/elk-license.txt` · `/static/elk.bundled.js` · `/static/execution.js` · `/static/graph.js` · `/static/lang.js` · `/static/pipette.svg` · `/static/push-worker.js` · `/static/table.js` · `/static/theme.js` · `/static/views.js` | — | 8 |
| assistant-settings | `cmd/theora/console_assistant_settings.go` | `/api/assistant/avatar` · `/settings/chat` | `/settings/assistant` · `/settings/assistant/avatar` · `/settings/assistant/avatar/delete` · `/settings/assistant/rule` | 8; 9 선언 → 10 연결 |
| cache | `cmd/theora/console_cache.go` | `/api/settings/cache` | `/settings/cache` | 8; 9 선언 → 10 연결 |
| compare | `cmd/theora/console_compare.go` | `/api/compare` · `/api/compare/candidates` · `/compare` · `/compare/report/{goal}` · `/api/compare/report/{goal}` | `/compare/add` | 8; 9 선언 → 10 연결 |
| design | `cmd/theora/console_design.go` | `/api/design` · `/design` · `/design/{chat}` · `/api/design/{chat}` · `/api/design/attachment/{attachment}` | `/design/choice/answer` · `/design/choice/close` · `/design/compact` · `/design/decide` · `/design/delete` · `/design/forward` · `/design/model` · `/design/read` · `/design/register` · `/design/reset` · `/design/scope` · `/design/send` · `/design/stop` · `/design/undo` | 8; 9 선언 → 10 연결 |
| design-queue | `cmd/theora/console_design_delivery.go` | — | `/design/queue/cancel` · `/design/queue/edit` · `/design/queue/hold` · `/design/queue/now` | 9 선언 → 10 연결 |
| design-stream | `cmd/theora/console_design_stream.go` | `/api/design/stream/{chat}` | — | 8 |
| done | `cmd/theora/console_done.go` | `/api/done` · `/done` | — | 7 |
| events | `cmd/theora/console_events.go` | `/events` | — | 8 |
| execution | `cmd/theora/console_execution.go` | `/run` · `/settings/execution` | `/execution` · `/execution/priority` | 8; 9 선언 → 10 연결 |
| goal | `cmd/theora/console_goal.go` | `/api/goal/{goal}` | `/goal/close` · `/goal/revert` | 7; 9 선언 → 10 연결 |
| goal-write | `cmd/theora/console_goal_write.go` | — | `/goal/add` | 9 선언 → 10 연결 |
| inbox | `cmd/theora/console_inbox.go` | — | `/inbox/dismiss` | 9 선언 → 10 연결 |
| judge | `cmd/theora/console_judge.go` | — | `/judge/delete` · `/judge/enabled` · `/judge/key` · `/judge/settings` | 9 선언 → 10 연결 |
| language | `cmd/theora/console_language.go` | — | `/settings/language` | 9 선언 → 10 연결 |
| lifecycle | `cmd/theora/console_lifecycle.go` | — | `/engine/start` · `/engine/stop` · `/engine/wake` · `/quota/refresh` · `/ui/restart` · `/ui/stop` | 9 선언 → 10 연결 |
| limits | `cmd/theora/console_limits.go` | — | `/settings/limits` | 9 선언 → 10 연결 |
| log | `cmd/theora/console_log.go` | `/api/log/{goal}/{task}` · `/log/{goal}/{task}` | — | 8 |
| manifest | `cmd/theora/console_manifest.go` | `/manifest.webmanifest` · `/push-worker.js` · `/icon-16.png` · `/icon-20.png` · `/icon-24.png` · `/icon-30.png` · `/icon-32.png` · `/icon-36.png` · `/icon-40.png` · `/icon-48.png` · `/icon-64.png` · `/icon-180.png` · `/icon-192.png` · `/icon-256.png` · `/icon-512.png` | — | 8 |
| mcp | `cmd/theora/console_mcp.go` | `/api/mcp` · `/settings/mcp` | `/mcp/add` · `/mcp/delete` | 8; 9 선언 → 10 연결 |
| model-measure | `cmd/theora/console_model_measure.go` | — | `/settings/models/measure` | 9 선언 → 10 연결 |
| provider-credits | `cmd/theora/console_order.go` | — | `/provider/credits` | 9 선언 → 10 연결 |
| project-projection | `cmd/theora/console_project_data.go` | `/api/project-board` · `/api/project-done` · `/api/projects` | — | 8 |
| project-write | `cmd/theora/console_project_write.go` | — | `/project/add` · `/project/path` · `/project/prefix` · `/project/remove` · `/project/rename` | 9 선언 → 10 연결 |
| projects | `cmd/theora/console_projects.go` | `/api/project/inspect` · `/projects` | — | 8 |
| provider | `cmd/theora/console_provider.go` | `/settings/accounts` | `/provider/connect` · `/provider/disconnect` · `/provider/key` · `/provider/order` · `/provider/portal` | 8; 9 선언 → 10 연결 |
| push | `cmd/theora/console_push.go` | `/api/notices` · `/api/push` · `/settings/notify` | `/settings/push/subscribe` · `/settings/push/test` · `/settings/push/unsubscribe` | 8; 9 선언 → 10 연결 |
| retro | `cmd/theora/console_retro.go` | — | `/retro/run` · `/settings/retro` | 9 선언 → 10 연결 |
| roles | `cmd/theora/console_roles.go` | `/settings/roles` | `/settings/roles` | 8; 9 선언 → 10 연결 |
| quota | `cmd/theora/console_settings.go` | `/api/quotas` | — | 8 |
| settings-live | `cmd/theora/console_settings_http.go` | `/api/settings` · `/api/settings/models` · `/settings` · `/settings/theme` | — | 8 |
| models-shown | `cmd/theora/console_shown.go` | — | `/settings/models` | 9 선언 → 10 연결 |
| snapshot | `cmd/theora/console_snapshot.go` | `/api/snapshot` | — | 7 |
| status | `cmd/theora/console_status.go` | `/status` · `/status/{selector}` | — | 8 |
| task | `cmd/theora/console_task.go` | `/` · `/tasks` · `/task/{goal}/{task}` · `/api/task/{goal}/{task}` | `/task/answer` · `/task/grant` · `/task/retry` · `/task/tell` | 7; 9 선언 → 10 연결 |
| usage | `cmd/theora/console_usage.go` | `/usage` · `/usage-view` · `/usage/{selector}` | — | 7 |
| goal-stop | `cmd/theora/goal_stop.go` | — | `/run/goal` | 9 선언 → 10 연결 |
| project-folder | `cmd/theora/project_folders.go` | `/api/project/folders` | `/project/folder` | 8; 9 선언 → 10 연결 |
| usage-analysis | `cmd/theora/usage_api.go` | `/api/usage` | — | 7 |

`console_design_delivery.go`는 네 queue POST의 소유이므로 조회 Task에 넣지 않는다. MCP·assistant 설정·roles·provider·execution·Push처럼 GET/POST가 함께 있는 파일은 표에 따라 두 전환 단계에 모두 포함한다. `console_shown.go`, `console_model_measure.go`, `console_retro.go`, `console_inbox.go`, `goal_stop.go`, `console_order.go`, `project_folders.go`도 중앙 목록에서 누락하지 않는다. `consoleDesignAttachment`는 현행 `console_design.go` 안에 있으므로 별도 attachment 파일을 만들지 않는다. raw `/log/{goal}/{task}`의 현행 구현 `consoleProjectRawLog`는 `console_project_detail.go:80`에 있으며 Task 8이 `console_log.go`의 handler로 옮긴다.

### 3.2 중간 tree와 단일 소유 유지

원래 순서를 읽기/쓰기 두 번의 큰 연결로 묶지 않고 다음으로 고정한다. 표의 각 Task는 기존 서버가 동작하는 상태로 끝난다.

| Task | 해당 단계의 결과 | 그때 남는 목록 |
|---|---|---|
| 6 read-entry-owners | assets/언어 renderer, 주소 helper, 검사 API, raw log parser·실행 상태 자료를 기존 이름으로 소유 파일에 옮긴다 | 현행 주소·메서드·dispatch는 그대로 |
| 7 read-route-contract | 고정 계약/합성과 core GET 12종을 연결하고 raw usage 본문도 `console_usage.go`로 옮긴다 | 미전환 GET 68종과 현행 POST 69종만 종전 경로 |
| 8 read-routes | 나머지 GET 68종 및 남은 raw status/log/run 실행을 최종 기능 소유로 연결하고 읽기 중앙 목록을 제거한다 | 현행 POST 69종만 종전 목록 |
| 9 write-route-declarations | POST 69종의 기능별 정책·본문/form 필드·실행기를 준비하고 남은 language/form 동작 소유를 추출한다 | POST 진입은 종전 경로를 유지 |
| 10 write-routes | 준비된 쓰기 선언으로 원자 연결하고 write/form/출처/본문의 중앙 경로 목록을 제거한다 | 기능 합성 목록과 경로를 모르는 공통 transport만 남음 |

계약은 처음부터 GET/POST 메서드 합성, 응답 형식, 민감 읽기/쓰기의 Fetch-Site, 대상 project 허용, JSON/form/raw/SSE/stream/특수 execution·Push 실행, 본문 상한과 form 필드의 현행 차이를 담는다. 스키마를 매 단계 새로 바꾸는 chain은 만들지 않는다. exact 주소 중복은 (주소, 메서드) 기준으로 검사하고 `/settings/roles`의 GET/POST는 하나의 기능 소유로 합성한다. `/usage`는 하나의 GET이며 Accept에 따른 shell/text와 Vary를 유지한다.

중간에 종전 목록을 남기는 것은 아직 전환하지 않은 주소/메서드에만 허용한다. 전환한 주소는 종전 분기에서 제거하고 같은 요청의 실행기·보안 정책이 두 군데에서 결정되지 않게 한다. 이전한 기능군의 잘못된 하위 주소가 종전 broad prefix로 우회하지 않는지도 검사한다. 조회 전환 중에도 `/settings/roles`의 Allow `GET, POST`와 기존 쓰기가 유지되며, 나중에 합성할 POST가 있다는 이유로 GET만 허용하도록 좁히지 않는다. 최종 tree에는 dual catalog·fallback·선택 비트를 남기지 않는다.

공통 순서는 Host/Funnel → POST Origin → 메서드/Allow → 알려진 경로 → 기존 ownedRequest 우선 처리 → 출처 Store → 본문/실행기다. 순수 metadata 조회를 앞에서 하더라도 거부 순서를 바꾸지 않는다. 특히 live `/api/settings`·`/api/settings/models`는 `c.settings`와 control 수명을 유지하고 오래된 `consoleListedAPI` fallback으로 보내지 않는다. `/run`은 `uiRunState`와 `Theora-Execution-Control`/`Theora-Binary` 헤더, Push는 추가 Origin과 전용 JSON 오류, SSE/stream은 signals·context·Store 수명을 유지한다. form의 `uiWriteFields`도 기능별 본문 계약을 소비하게 바꾸며 중복/알 수 없는 필드 거부를 유지한다. 일반 JSON의 중복 키/null 수용을 일괄 강화하지 않는다.

### 3.3 재측정 분모

head `0a1d59dbe`에서 정확 주소 109개(아이콘/static 제외), 동적 주소 문법 13종, 아이콘 13개, `/static/` 주소 13개다. 아이콘 13개는 `cmd/theora/app_icon.go:16`의 `appIconSizes`(16·20·24·30·32·36·40·48·64·180·192·256·512)와 같고 `consoleAppIconSize`가 그 목록으로 판정한다. `/static/` 주소 13개 중 `lang.js`는 현재 언어로 만드는 동적 leaf 모듈이고, 나머지 12개는 embedded FS의 묶음 디렉터리 4개(`console.css.d`·`console.js.d`·`design.js.d`·`views.js.d`)와 파일 8개에 대응한다. `index.html`·`visual.html`은 shell이며 `/static/` 주소가 아니다. 따라서 유한 자산까지 펼친 catalog 항목은 148개이고, `/settings/roles`의 두 메서드 때문에 메서드/항목 쌍은 149개(GET 80, POST 69)다. 동적 ID별 요청 수는 무한하므로 endpoint 개수처럼 합산하지 않는다. 정적 자산은 embedded FS의 기존 이름/존재 판정을 유지하며 26개 주소를 새 production 중앙 배열로 만들지 않는다.

api/write/ui/detail/push 5파일의 slash literal 줄은 109줄이며 `push_origin.go`까지 포함하면 110줄이다. 6파일의 서로 다른 slash literal은 123종이고 `/api/`, `/settings/`, `/settings/push/`, `/static/` 네 제어 prefix를 제외하면 검토의 119를 재현한다. 이 값에는 동적 prefix가 남아 있으므로 실제 지원 주소 개수와 구분한다. 구현 분기만 있고 진입 경계를 통과하지 못하는 `/ui/update`는 지원 목록에서 제외했다. 전체 주소/소유/메서드와 출처 해시는 `.theora/evidence/structure-audit/revision2/endpoint-inventory.json`에 있다.

## 4. 측정 기준과 완료 판정

### 현재 관측

읽기 전용 DB snapshot은 `.theora/evidence/structure-audit/feature-owned-files-baseline.json`에 있다. 시각은 2026-10-29 02:08:13 +09:00, head는 `7a7e93af7ad55df95d53a9a7ca844d4bf29a3523`이다. 미완료 비예약 Task 54개 중 8개는 goal-review다. 그 8개를 제외한 일반 Task 46개에는 선행 경로가 서로 없는 쌍이 520개 있다. 이것은 현재 즉시 실행 가능한 쌍 수가 아니다.

| 파일 | 일반 Task 수 | 이 파일을 함께 선언한 독립 일반 Task 쌍 |
| --- | ---: | ---: |
| `core/engine/types.go` | 11 | 16 |
| `cmd/theora/console_api.go` | 5 | 8 |
| `core/agent/types.go` | 7 | 3 |
| `core/engine/scheduler.go` | 6 | 5 |
| `cmd/theora/console_snapshot.go` | 2 | 1 |
| `cmd/theora/console_write.go` | 1 | 0 |

각 행의 쌍은 중복될 수 있어 합산하지 않는다. 표는 기존 정확 파일 선언의 분석이며 디렉터리 포함·다른 공통 수정 경로를 포함한 실제 스케줄 판정과 같지 않다. 최초 goal-review의 union touches를 포함한 기존 732쌍은 주지표에서 제외한다. 현재 write 허브의 독립 쌍은 0이지만 GET/POST 공통 주소와 단일 정책 계약을 완결하고 향후 같은 중앙 병목을 되만들지 않기 위해 조회와 쓰기의 연결을 함께 설계한다.

### 이동 규모 재측정

측정 head는 `0a1d59dbe`다. 선언/함수의 시작 토큰부터 닫는 괄호까지의 물리 줄을 합했고 붙은 doc comment를 포함했다. 선언 사이 빈 줄·목적지 import/header·새 배선은 별도로 센다. 구조 gate의 logical line 수 또는 구현 후 diff 실측이 아니다. 독립 검토가 같은 심볼 집합을 다른 스크립트로 다시 쟀을 때 Task 2는 77, Task 3은 154, Task 6은 207로 아래와 같은 범위였다.

| Task | 명시 이동 블록+doc 실측 | 목적지 package/import/구분 포함 추정 | 해석 |
|---|---:|---:|---|
| 1 cache-observation | 170 | 198 | 연속 구간 `types.go:332–518`은 187줄; 사이 빈 줄을 포함한 다른 분모 |
| 2 agent-declarations | 81 | 100 | 지정한 11선언/함수만 이동; 이동하지 않는 `Digest`·`Submit`·`Adjacent`·`RunError`를 포함한 130은 다른 집합 |
| 3 engine-declarations | 154 | 191 | `validateLimits`는 `types.go:415–439`; `line_budget.go`는 이동 범위 아님 |
| 4 read-owners | 205 | 252 | usage-analysis/usage-api 착륙본 `4e06335d9`에서 재측정 |
| 5 write-owners | 248 | 298 | 새 기능·분기 없음; 임계 근처이므로 구현 시 실제 import/변경 규모 재확인 |
| 6 read-entry-owners | 함수 202 + embed/검사 선언 4 | 약 244 | `uiRead` 32줄·`uiTableOutput` 6줄은 옮기지 않고 7/8에서 기능 실행으로 전환 |

새 경로 계약을 아직 구현하지 않았으므로 Task 7–10의 새 코드 줄 수를 실측이라고 쓰지 않는다. 아래는 구현자에게 배정하는 계획 범위다. 7은 공통 계약/선택/중복 검사 약 160 + core 선언/실행 연결 약 60 + 기존 경계 소비 연결 약 50, 8은 나머지 GET 선언/기존 parser 연결 약 100 + raw handler 전환 약 60 + 기존 읽기 소비 연결 약 80, 9는 POST 선언/정책/form 필드 약 130 + language/form 소유 추출 약 80 + 연결 정리 약 50, 10은 쓰기/메서드/출처/form 공통 소비로의 전환 약 180 + 단일 합성/정리 약 80을 목표로 각각 약 270/240/260/260 production 줄 이내다. 이 구성별 수는 미구현 추정이며 삭제할 종전 함수 블록의 크기와 섞지 않는다.

기존 수정 대상의 원문 함수 범위는 `.theora/evidence/structure-audit/revision2/move-measurements.json`의 central_route_footprint에 있다. Task 5가 새 배선까지 흡수해 커지면 프로젝트 추출(목적지 약 147)과 설정/Goal 추출(약 151)로 먼저 나눈다. Task 6은 새 raw handler를 같은 Task에 넣으면 약 302–322로 커질 수 있어 그 본문 전환을 7/8로 명시적으로 옮겼다. 전체 심볼·범위·소스 해시는 같은 디렉터리의 move-measurements.json 및 read-entry-measurement.json에 있다.

### 같은 집합으로 재산정

운영자는 전환 직전 일반 구현 Task를 기준 집합으로 고정한다. 최초 읽기 전용 goal-review는 별도 표로, findings 수정 attempt에 들어간 goal-review는 일반 수정 Task로 집계한다. 전후 공통으로 미완료인 Task 집합에 같은 deps 그래프를 적용하고, 의존 경로가 있는 쌍을 빼며, 실제 유효 shared_paths와 디렉터리 포함 규칙을 적용한다. production뿐 아니라 실제 수정할 테스트·fixture·설계 경로도 함께 비교한다.

새 touches는 옛 파일명을 지우는 방식으로 만들지 않는다. 각 Task spec의 변경 이유를 착륙 코드의 선언·행 구성·경로 소유 위치에 대응시켜 전체 수정 목록을 작성한다. 새로 등록된 Task, 자연 완료된 Task, deps가 달라진 Task는 별도 표로 보고한다. 감소 쌍 수와 남는 충돌 파일, 실제 dispatch 대기 시간은 서로 다른 수치다. 이전 모델의 9,657쌍·58%는 과거 Goal 248개 전체 touches의 분석이며 본 Goal의 목표값으로 사용하지 않는다.

등록 전 고정 확인 쌍은 `unbounded-runs/plain-merge` ↔ `unbounded-runs/jev-spending`이다. 두 Task의 실제 spec과 전체 1,580개 edge를 전이 추적해 상호 선행이 없음을 확인했고 둘 다 pending이다. 현재 공유 제품 수정 파일은 `core/engine/types.go` 하나다. plain-merge의 `Git.CommitBudget` 삭제는 이 Goal의 engine-declarations 뒤 `git_contract.go`를 수정하며, jev-spending의 Engine 감사 상태·판정 기록은 기존 types.go/judge_usage.go에 남는다. 기존 merge/fake/Git/GoalRevert와 judge/config/CLI/uicheck 검증 파일을 포함해 전체 필요 쓰기 경로를 대조했고, 중앙 contracts_test.go의 기존 case 이름 및 공통 fixture는 읽기 재사용하므로 두 Task가 함께 수정할 필요가 없다. 테스트/문서까지 대조한 분할 후 비공유 경로 교집합은 0이다. 당시 유효 shared_paths는 `docs/`이며 실제 경로 목록·원문 카드·의존 edge·hash는 `.theora/evidence/feature-owned-files/fixed-independent-pair.json`에 고정했다.

같은 원문에서 전체 예정 쓰기 경로를 실제 `graph.Startable`에 넣은 경로 판정은 분할 전 1개, 분할 후 2개 선택 가능으로 exit 0이었다(`pair-check-result.json`). 이는 각자의 선행이 완료되어 두 Task가 ready 후보가 되었을 때의 파일 충돌 판정이며 지금 즉시 ready·실제 동시 dispatch 또는 아직 존재하지 않는 최종 diff의 검증을 뜻하지 않는다. 두 Task의 원래 선택은 OFF라 이 증거를 이유로 임의로 시작하지 않는다. 착륙 후 실제 코드·필요 수정 경로 전체·유효 shared_paths·동일 deps로 다시 대조하며, 새 공유 쓰기가 필요하면 숨기지 않고 R5 완료 여부를 다시 판정한다.

예전 예시는 고정 쌍으로 사용하지 않는다. 특히 `drop-run-allowance`↔`drop-role-setting`은 config/config.go·engine/stages.go·cmd/theora/run.go가 남고, `plain-merge`↔`chat-dispatch`는 다른 공유 파일과 실행 진행이 남는다. `post-question`↔`plain-merge`도 간접 선행 경로가 있어 독립이 아니다. 자연 완료나 의존 변경을 개선 성과로 세지 않는다.

## 5. 진행 중 작업의 전환

이 절은 사용자의 등록·전환 진행 요청에 따라 운영자가 수행한다. 등록과 구현 Task 시작은 분리한다. 현재처럼 자동시작이 OFF이고 다른 운영자의 실행 제어 변경이 없는 것을 재확인한 경우, 독립 설계 리뷰 PASS·R5 확인 쌍 고정·현행 source 대조를 마친 CLI `goal add`로 먼저 대기등록할 수 있다. CLI 등록 transaction은 그때의 auto_start를 읽으며 generation CAS는 없으므로, 등록 직후 generation/auto_start와 새 Task·goal-review 전체의 selected=0 및 미실행 상태를 재조회한다. 사전 읽기만으로 동시 auto ON 변경까지 막았다고 주장하지 않는다. 대화 등록은 자동시작과 무관하게 선택하므로 이 대기등록 절차에 사용하지 않는다. 전역 자동시작 설정은 임의로 바꾸지 않는다.

대기등록은 구현/리뷰/Task 실행을 보류한다는 뜻이다. 엔진은 선택과 무관하게 승인된 설계를 docs/design에 발행할 수 있으며 이는 Task 구현 시작과 다르다. 자동시작이 ON이거나 등록 직후 미선택을 확인할 수 없는 경우에는 대기등록이라고 보고하지 않고 실행 범위를 먼저 확인한다. 새 Goal의 예상 밖 선택이 관측되면 그 Goal의 착수만 보류하고 기존 실행 작업은 취소하지 않는다. 어떤 구조 Task도 시작하기 전에는 사전 gate exit 0, 그 Task와 겹치는 기존 running의 자연 완료, 영향 대기 작업 보류 및 새 유입 여부를 확인한다. 다른 경로의 구조 Task까지 전체 작업 완료를 기다리게 하지 않는다.

1. **재조회와 기록.** 현행 head·선택·generation·진행 stage·Task 카드·deps·현재 작업 경로를 다시 읽고 `.theora/evidence/feature-owned-files/`에 보관한다. 분할이 만지는 production·테스트·문서와 겹치는 미완료 Task 및 재개 시 필요한 선행 closure를 확인한다. 당시 running에는 `usage-analysis/usage-api`의 `console_api.go` 편집과 `advisor/input-cutover`의 `scheduler.go` 편집이 있었다. 앞선 대화의 “running과 후보가 겹치지 않는다”는 관측은 더 이상 전제로 쓰지 않는다.
2. **겹치는 신규 착수 보류.** 영향받는 pending/ready/paused Task의 선택만 해제한다. 자연 완료시킬 running에는 stop을 보내지 않는다. 관련 없는 작업은 계속 둔다. read-owners에는 실제 선행 usage-analysis/usage-api를 deps로 넣지만, 그 한 선행만으로 다른 영향 Task의 보류까지 대체하지 않는다. start가 미완료 선행도 선택하므로 선행 closure의 원래 착수 의도를 다시 확인한다. 해당 구조 Task의 경로와 겹치는 running이 자연 완료했고 새로 시작/등록된 영향 작업이 없는 것을 다시 확인한 뒤 그 구조 Task를 시작한다. 경로가 다른 선언 Task를 먼저 실행할 수 있다. 오래 막힌 running의 취소·자료 포기는 별도의 사용자 결정이며 구조 정리의 자동 조치가 아니다.
3. **새 작업의 재유입 확인.** 전환 중 새 Task·선행 선택·동시 운영 명령은 재조회 대상이다. 이 계획은 새 자동시작 차단 장치를 제품에 추가하지 않는다. 운영자는 영향 Task만 보류하고 전환 직전에 다시 대조한다. 전체 엔진 종료나 자동시작 전역 변경을 기본 절차로 쓰지 않는다.
4. **엔진을 통한 착륙.** §7의 Task마다 gate·독립 리뷰·엔진 병합을 거친다. 사람은 통합 브랜치에 직접 commit/push/merge하지 않는다. 각 중간 tree도 빌드·가동 가능해야 한다. 이번 변화는 source 조직과 동일 동작의 내부 연결이므로 기본 switch_on_merge는 false다. 새 실행 동작에 의존하는 후속이 생기면 별도 근거로 다시 설계하며 임의로 플래그를 켜지 않는다.
5. **전체 경로 갱신.** 최종 분할 head를 확인한 뒤 현행 Goal 카드를 다시 읽어 영향받는 미완료 Task와 필요한 선행의 touches·allowed·spec 경로/줄 참조를 patch한다. checks가 옛 파일에 의존하면 현재 계약과 실제 argv를 대조하고 필요한 것만 갱신한다. Task 결과·의존 의미·검증 강도는 바꾸지 않는다. 경로만 바뀐 것이라면 승인된 Goal 결과를 다시 작성하거나 Goal 설계의 기록을 과거 사실과 다르게 덮어쓰지 않는다. 미완료 goal-review의 touches/allowed는 일반 Task의 최종 경로에서 명시적으로 다시 만든다. 새 Task 추가 때만 자동 재계산되는 동작에 기대지 않는다.
6. **부분 갱신 상태에서 재개하지 않기.** Goal별 갱신은 transaction이지만 여러 Goal에 걸친 갱신은 하나의 transaction이 아니다. 영향 Task는 모든 patch와 재조회가 끝날 때까지 보류한다. 실패한 patch는 원인을 고치고 다시 읽어 대조하며, DB 직접 수정·Task 재등록·worktree 삭제로 우회하지 않는다. 완료 Task는 수정하지 않는다.
7. **선행까지 확인 후 재개.** start가 미완료 선행 closure를 고른다는 점을 적용한다. 원래 선택과 새 closure의 차이를 계산하고, 원래 미선택인 추가 선행은 자동으로 복원했다고 간주하지 않는다. 그 선행의 경로 갱신과 착수 의도가 확인된 범위만 재개한다. 이미 진행한 paused attempt는 자료를 유지하고 엔진의 기존 재진입·충돌 round로 새 main을 반영한다.
8. **증거와 완료.** 원래 선택/보류/재개 목록, patch 전후 카드, 사용 head, 경로 대응 표, 독립 쌍 재산정과 R5의 판정, gate 원문 및 수동 관찰을 기록한다. Goal done이어도 이 전환 확인이 남으면 전체 작업 완료라고 보고하지 않는다.

## 6. 제외와 남는 한계

- `stages.go`·`scheduler.go`·`console_snapshot.go` 전체 분해, `main.go` CLI flag 등록 방식, `run.go` provider/hosting 정리는 후속 후보다. 현재 다른 Goal이 바꾸는 정책을 이 Goal에서 먼저 구현하지 않는다.
- Spec·Result·Deps의 전면 재설계, Engine 전체 상태 embedding, 좁은 Git 인터페이스 분할은 하지 않는다. 같은 공유 계약을 바꾸는 Task 사이의 대기는 남는다. 실제 신규 필드 수요와 남은 겹침이 반복될 때 기능별로 다시 설계한다.
- TESTS.md와 설계 장 분할은 후속이다. 문서 공유 설정에 따른 스케줄 대기와 실제 병합 충돌은 구분해 측정한다. 이 Goal은 전역 shared_paths를 늘리거나 충돌 검사를 우회하지 않는다.
- 새 endpoint·화면·설정·역할·등록 자동화·스케줄 정책·상한·예외·dependency·패키지·DB 표를 추가하지 않는다. 제품에 임의의 측정용 기능을 남기지 않는다.
- 대기 0건 또는 58% 감소를 보장하지 않는다. 실제 공통 정책·슬롯·provider·선행·발행 대기는 유지한다. 경로 분리 효과가 없는 Task도 솔직하게 남긴다.
- 원래 read-routes·write-routes 두 Task는 사전 읽기 소유 추출, 핵심 조회 계약, 나머지 조회 전환, 쓰기 선언 준비, 쓰기 원자 전환으로 나눴다(§3.2, §7). 원문 이동과 기존 수정 대상은 실측했지만 새 경로 계약·배선은 미구현 추정이다. Task별 실제 production 변경이 약 300줄을 넘을 것으로 드러나면 등록/착수 전에 해당 책임 경계를 더 나눈다. 숫자를 맞추는 wrapper 연쇄나 빈 동작 Task를 만들지 않는다.
- 캐시 관측과 agent-declarations는 같은 `core/agent/types.go`를 고치므로 touches로 직렬화된다. 순서만을 위한 deps는 만들지 않으며 두 번의 head 동기화 비용은 남는다.
- **콘솔 Task 여섯(4·6·7·8·9·10)은 실질적으로 순차다.** 4 → 6 → 7은 deps이고, 8과 9는 deps가 없지만 `console_routes.go`·`ui.go`·`console_design.go` 등 열 개 넘는 파일을 공유해 touches로 직렬화되며, 10은 둘 다에 의존한다. 5도 `console_roles.go`·`console_cache.go`에서 8·9와 겹친다. 공유 touches로 해당 Task끼리의 동시 편집은 피한다. 다른 Goal의 병합이나 필요한 경로 확장 등에 따른 충돌 round 가능성은 남고, 전환 기간은 그만큼 길다. 이 일시적 비용을 착륙 후 R5 개선 수치와 섞지 않는다.
- 콘솔 전환 중에도 모든 콘솔 Task가 무조건 기다리는 것은 아니다. 유효 shared_paths를 제외한 production·테스트·문서 touches가 전환 Task와 겹치는 작업은 일시적으로 대기하고, 겹치지 않는 작업은 계속 가능하다.
- 후속 후보: `uicheck.go`의 화면 목록과 DESIGN §18.11의 endpoint 표에도 중앙 갱신이 남는다. 이번 R2의 달성 범위는 서버 코드이며 이 문서/검수 목록 제거를 달성했다고 보고하지 않는다.
- 등록 전 보류 조건: 진행 중 변경이 경로 계약이나 선언을 바꿨는데 초안·카드가 재대조되지 않았거나, R5의 확인 쌍을 고정하지 못했거나, 필수 선행/실행 경계가 달라졌으면 이 초안으로 바로 등록하지 않는다.

revision 2 측정 도중 usage-analysis/usage-api가 착륙했다. source 기준을 처음의 `558809f`에서 `4e06335d9`로 올려 endpoint와 이동 블록을 다시 측정했으며 주소/메서드 수는 바뀌지 않았다. `/api/usage`의 최종 소유는 새 `usage_api.go`, 기존 raw/text/HTML 사용량 표현과 행 projection의 소유는 `console_usage.go`로 구분한다. 외부 deps는 실제 소비 선행으로 유지하고 현재 done임을 기록한다.

## 7. Task

width: tasks 10 chain 5 start 4 review-deps 0

chain은 이 Goal 내부의 명시 deps 사슬 길이다. read-owners에는 외부 usage-analysis/usage-api도 선행한다. start는 deps 없는 Task 수이며 touches/슬롯을 적용한 동시 실행 수가 아니다.

같은 파일을 고치는 독립 선언 Task에는 순서용 deps를 만들지 않는다. 마지막 goal-review는 엔진이 추가하므로 아래 카드에 미리 넣지 않는다. 모든 checks는 `[]`이고 전체 검사는 gate가 한다. allowed에는 재사용 검증 파일을 포함할 수 있지만 touches에는 실제 새로 쓰거나 반드시 수정할 경로만 둔다. route Task의 소유 파일은 §3.1에서 메서드별로 기계적으로 뽑았고 공통 소비·문서·새 하위 테스트 경로만 명시적으로 더했다.

**최상위 테스트 규칙(1-9).** 새 최상위 `Test*`를 만드는 Task는 7(`TestConsoleRouteContract`, 계약 이름 `ConsoleRouteContract`)과 10뿐이며 그 Task만 `docs/core/TESTS.md`를 고친다. Task 8·9·4·5·6은 새 최상위 `Test*`를 만들지 않고 기존 최상위 테스트(7이 만든 `TestConsoleRouteContract` 포함) 안의 `t.Run` 하위 사례만 더한다. 이를 어기면 `TestContractList`가 gate에서 실패한다.

```mermaid
flowchart LR
  U[usage-analysis/usage-api] --> R[read-owners]
  R --> E[read-entry-owners]
  E --> C[read-route-contract]
  R --> C
  C --> G[read-routes]
  E --> G
  C --> W[write-route-declarations]
  O[write-owners] --> W
  G --> F[write-routes]
  W --> F
```

### 1. `cache-observation` — 캐시 관측을 전용 파일로 모은다

규모: 원문 이동 블록+doc 170줄 실측(연속 구간은 187); 목적지 약 198줄 추정. 읽기: 이 설계 §0–§2·§4–§6, DESIGN §3·§7.2·§7.5. 부족한 것: 1-1.

`core/agent/types.go`의 캐시 상수, CacheBasis, cacheRecord, responseRecord, cacheState와 그 판정·직렬화 함수 묶음을 새 `cache_observation.go`로 이동한다. 함수·타입 이름, 공개 범위, JSON 필드, 요청 비교와 토큰 계산을 유지한다. 본 요청과 refresh 응답은 같은 관측 함수를 계속 사용한다. `cache_refresh.go`의 송신 worker·취소·비용 정책은 옮기지 않는다.

완료 조건과 검증: 기존 TestAgentLoop와 TestUsageRecording의 캐시 관측·응답 사용량·refresh 관련 시나리오를 유지한다. 정상 응답과 refresh 응답의 관측 필드가 이동 전과 같고, compaction 뒤 prefix 판정이 변하지 않아야 한다. 순수 선언·함수 이동이므로 파일 위치만 단언하는 새 테스트는 만들지 않는다. 전체 검사는 gate가 한다.

허용 경로: `core/agent/types.go` · `core/agent/cache_observation.go` · `core/agent/contract_agent_loop_test.go` · `core/agent/usage_recording_test.go`.

touches: `core/agent/types.go` · `core/agent/cache_observation.go`.

deps: 없음. checks: `[]`. switch_on_merge: `false`.

brief — why: 캐시 관측 수정이 Task 입력·예산 선언을 고치는 Task와 types.go에서 만나지 않게 한다. what: 캐시 관측 선언과 로직이 한 파일에 모이고 기존 소비자는 같은 이름으로 호출한다. how: 같은 package 안의 기존 선언과 함수를 그대로 옮긴다.

### 2. `agent-declarations` — 에이전트 선언을 기능 파일로 옮긴다

규모: 명시한 이동 블록+doc 81줄 실측(독립 검토 재측정 77); 목적지 약 100줄 추정. 읽기: 이 설계 §0–§2·§4–§6, DESIGN §3·§7.3·§7.6·§7.7. 부족한 것: 1-1.

Limits와 limitsWithDefaults·validateLimits는 새 `core/agent/limits.go`로, TaskInput은 `task_input.go`로, Decision은 `decision.go`로 옮긴다. Disposition·PriorFinding·Finding·Cause·Review 다섯 검토 결과 선언은 새 `review.go`에 모으고 Question은 기존 `finish.go`의 종료 도구에 둔다. Spec·Result의 필드 구조와 모든 exported 이름은 유지한다. 검토 자료에 속하지 않는 실행 오류·Provider·Clock·대화 자료를 `review.go`에 넣지 않는다. 이름만 같은 기능을 합치거나 callback 묶음을 만들지 않는다.

완료 조건과 검증: 기존 TestRunLimits·TestContinuedBudget·TestDecisionRecord·TestAgentLoop를 유지한다. 이어 가기에서 0 한도가 새 예산을 만들지 않고, 결정 JSON 및 검토 결과의 소비 방식이 변하지 않아야 한다. 기존 `contract_submit_contract_test.go`의 검토·제출 검증도 유지한다. 선언 이동을 복제하는 새 테스트는 만들지 않는다. 전체 검사는 gate가 한다.

허용 경로: `core/agent/types.go` · `core/agent/limits.go` · `core/agent/task_input.go` · `core/agent/decision.go` · `core/agent/finish.go` · `core/agent/review.go` · `core/agent/contract_run_limits_test.go` · `core/agent/contract_continued_budget_test.go` · `core/agent/contract_decision_record_test.go` · `core/agent/contract_submit_contract_test.go`.

touches: `core/agent/types.go` · `core/agent/limits.go` · `core/agent/task_input.go` · `core/agent/decision.go` · `core/agent/finish.go` · `core/agent/review.go`.

deps: 없음. checks: `[]`. switch_on_merge: `false`.

brief — why: 한도·Task 입력·검토 자료의 서로 다른 변경 이유를 분리한다. what: 기존 공개 계약을 유지하면서 선언 수정 위치가 기능별로 나뉜다. how: 기존 기능 파일과 같은 package의 새 선언 파일을 사용한다.

### 3. `engine-declarations` — 엔진 계약 선언을 책임별로 나눈다

규모: 명시한 이동 블록 154줄 실측(독립 검토 재측정 154); 목적지 약 191줄 추정. 읽기: 이 설계 §0–§2·§4–§6, DESIGN §2.2·§3·§4.5·§7.1·§15.4–§15.5. 부족한 것: 1-2.

`core/engine/types.go`의 Git 인터페이스는 새 `git_contract.go`로, Role·Roles는 `roles.go`로, Limits와 validateLimits는 `limits.go`로, Deps는 `deps.go`로 이동한다. Engine 구조체와 그 잠금·필드·writer, New·공개 composite literal, 인터페이스 메서드, 설정 snapshot은 바꾸지 않는다. 새 하위 상태 객체나 Deps 하위 callback 묶음을 도입하지 않는다. 이동 대상이 현재 main에서 이미 삭제되었으면 복원하지 않고 같은 의미의 현행 선언만 대조한다.

완료 조건과 검증: 기존 TestProviderAdmission·TestJudgeAdmission·TestRetroCards·TestRebuild와 설정 재로드 계약을 유지한다. 주입·역할 해석·한도 검증·재빌드 동작이 동일하고, 기존 외부 package의 engine.Deps 및 역할/한도 literal이 변경 없이 컴파일되어야 한다. mutex가 있는 Engine을 복사하거나 새 writer를 만들지 않는다. 전체 검사는 gate가 한다.

허용 경로: `core/engine/types.go` · `core/engine/git_contract.go` · `core/engine/roles.go` · `core/engine/limits.go` · `core/engine/deps.go` · `core/engine/contracts_test.go` · `core/engine/contract_provider_errors_test.go` · `core/engine/contract_settings_reload_test.go`.

touches: `core/engine/types.go` · `core/engine/git_contract.go` · `core/engine/roles.go` · `core/engine/limits.go` · `core/engine/deps.go`.

deps: 없음. checks: `[]`. switch_on_merge: `false`.

brief — why: 현재 큐의 한도·Git·역할·주입 변경이 한 타입 파일에서 만나는 문제를 줄인다. what: 독립 계약은 독립 파일에 있고 공유 Engine/Deps 계약의 실제 결합은 명시적으로 남는다. how: 같은 package와 같은 API를 유지하는 선언 재배치만 한다.

### 4. `read-owners` — 조회 행 구성을 기능 파일로 모은다

규모: 외부 선행 착륙본 `4e06335d9`의 이동 블록+doc 205줄 실측; 목적지 약 252줄 추정. 읽기: 이 설계 §0–§4·§6, DESIGN §3·§5.2·§18.2–§18.3. 부족한 것: 1-3.

`console_api.go`의 consoleGoal은 새 `console_goal.go`로, consoleTask·consoleExecutionBefore는 새 `console_task.go`로, consoleDone은 새 `console_done.go`로 이동한다. consoleUsage·consoleUsageRows·consoleUsageRow는 새 `console_usage.go`의 사용량 행 구성 책임에 모은다. 함수 이름·입출력·쿼리 검증·출처 Store 수명·read retry는 그대로 둔다. 선행 usage-analysis/usage-api는 작성 중 done이 되었고 착륙본 `4e06335d9`를 재대조했다. `/api/usage`는 `usage_api.go`의 consoleUsageAPI를 유지하며 mode가 있으면 분석하고 없으면 기존 consoleUsage를 호출한다. 자산 조립·번역 및 snapshot 전체 재편은 이 Task에 넣지 않는다. 새 최상위 `Test*`를 만들지 않는다(1-9).

완료 조건과 검증: 기존 TestHTTPBoundary·TestComparisonViews·TestConsoleQuota 및 현재 main의 사용량 조회/필터 계약과 `TestConsoleQuota/ConsoleUsagePanelJS` 하위 테스트(기존 `console_usage_panel_test.mjs` 실행)를 유지한다. 동명 Task/Goal이 있는 두 임시 프로젝트에서 명시 출처의 행만 반환되고, 잘못된 project/query와 완료·진행 상태의 응답이 이동 전과 같아야 한다. 기존 콘솔 출처 경계 테스트의 상태 단언을 줄이지 않는다. 전체 검사는 gate가 한다.

외부 선행 usage-analysis/usage-api의 done과 `usage_api.go`·`usage_api_test.go`의 존재를 읽기 전용으로 확인했다. 기능 소유가 된 분석 구현은 그대로 두고 남은 Goal/Task/Done/Usage 행 구성만 옮긴다. 이번 Task에서 `usage_api.go`·`usage_api_test.go`는 소비/검증 자료이므로 allowed에만 두고 touches에 넣지 않는다. `/api/usage`의 선언은 뒤의 read-route-contract Task가 `usage_api.go`에 둔다. 분석 query·홈 한도 이력·다중 출처·partial/오류·read-only 계약을 보존한다. 이후 main이 또 바뀌면 등록 전 표와 범위를 다시 대조한다.

허용 경로: `cmd/theora/console_api.go` · `cmd/theora/console_goal.go` · `cmd/theora/console_task.go` · `cmd/theora/console_done.go` · `cmd/theora/console_usage.go` · `cmd/theora/contracts_test.go` · `cmd/theora/console_contract_test.go` · `cmd/theora/console_write_contract_test.go` · `cmd/theora/console_usage_panel_contract_test.go` · `cmd/theora/usage_api.go` · `cmd/theora/usage_api_test.go`.

touches: `cmd/theora/console_api.go` · `cmd/theora/console_goal.go` · `cmd/theora/console_task.go` · `cmd/theora/console_done.go` · `cmd/theora/console_usage.go`.

deps: usage-analysis/usage-api. checks: `[]`. switch_on_merge: `false`.

brief — why: Goal·Task·완료 이력·사용량의 행 변경이 중앙 API 파일에 모이지 않게 한다. what: 기능별 조회 구현이 자기 파일에 있고 현재 호출은 유지된다. how: 이미 존재하는 사용량 파일을 재사용하고 나머지 행 구성만 추출한다.

### 5. `write-owners` — 쓰기 처리를 기능 파일로 옮긴다

규모: 현행 이동 블록+doc 248줄 실측; 목적지 약 298줄 추정, 새 분기/배선 추가 없음. 읽기: 이 설계 §0–§4·§6, DESIGN §3·§10.2–§10.3·§11·§18.2. 부족한 것: 1-4.

`console_write.go`의 프로젝트 입력·오류 projection·add/remove/rename/prefix/path 작업을 새 `console_project_write.go`로 옮긴다. roles는 기존 `console_roles.go`, limits는 새 `console_limits.go`, cacheMinutes는 기존 `console_cache.go`, Goal 등록은 새 `console_goal_write.go`에 둔다. consoleControl·공통 JSON 검증·현재 dispatcher는 유지한다. 설정 저장·파일 교체·wake·출처 선택·오류 응답의 순서를 바꾸지 않는다. 이 Task는 후속 경로 연결이 소비할 기존 이름의 기능 실행기를 제공한다. 새 최상위 `Test*`를 만들지 않는다(1-9).

완료 조건과 검증: 기존 TestHTTPBoundary·TestConsoleSettings·TestConsoleAccounts·TestUILifecycle와 `console_limits_contract_test.go`를 유지한다. 임시 홈/프로젝트에서 쓰기가 원래 대상에만 반영되고, 실패한 설정·프로젝트 요청에서 이전 파일과 DB가 보존되어야 한다. 기존 fixture만 필요에 맞게 조정하며 새 영구 운영 자료를 쓰지 않는다. 전체 검사는 gate가 한다.

허용 경로: `cmd/theora/console_write.go` · `cmd/theora/console_project_write.go` · `cmd/theora/console_roles.go` · `cmd/theora/console_limits.go` · `cmd/theora/console_cache.go` · `cmd/theora/console_goal_write.go` · `cmd/theora/contracts_test.go` · `cmd/theora/console_write_contract_test.go` · `cmd/theora/console_limits_contract_test.go`.

touches: `cmd/theora/console_write.go` · `cmd/theora/console_project_write.go` · `cmd/theora/console_roles.go` · `cmd/theora/console_limits.go` · `cmd/theora/console_cache.go` · `cmd/theora/console_goal_write.go`.

deps: 없음. checks: `[]`. switch_on_merge: `false`.

brief — why: 프로젝트·역할·한도·캐시·Goal 등록의 변경 이유를 분리한다. what: 쓰기 구현을 기능 소유 파일에서 수정할 수 있다. how: 기존 메서드와 검증을 유지하고 그 구현 위치만 바꾼다.

### 6. `read-entry-owners` — 읽기 실행 자료와 자산을 소유 파일로 옮긴다

규모: 함수 202줄 및 embed/검사 선언 4줄 실측(독립 검토 재측정 207); 목적지 약 244줄 추정. 읽기: 이 설계 §0–§6, DESIGN §3·§13.3·§18.1–§18.3·§18.11·§19.10·§20.1. 부족한 것: 1-3·1-4·1-5.

`console_api.go`의 consoleFiles·`go:embed`와 consoleAsset·consoleLanguagePage·consoleLanguageModule·consoleAssetBytes·consoleJoinFiles·consoleAssetType·consoleStaticKnown·consoleAssetPresent·consoleServeStatic, consoleAcceptsHTML은 새 `console_asset.go`로 옮긴다. taskAddress는 `console_task.go`, consoleUsagePage는 `console_usage.go`, consoleProjectInspect·projectInspectAPI는 `console_projects.go`, uiLogArguments는 `console_log.go`, uiRunState는 `console_execution.go`에 둔다. 함수/변수 이름과 입출력·embed 자산·검사 오류는 유지한다. uiRead의 32줄과 uiTableOutput의 6줄, raw status/usage/log/run 새 handler는 이 Task에서 옮기지 않는다. endpoint·메서드·정책 목록 전환은 다음 Task들의 몫이며 이 Task의 종전 caller는 같은 이름을 호출한다. `console_status.go`는 Task 8에서 처음 만든다. 새 최상위 `Test*`를 만들지 않는다(1-9).

완료 조건과 검증: 순수 소유 이동이므로 위치만 단언하는 새 테스트를 만들지 않는다. 기존 TestHTTPBoundary·TestComparisonViews·TestConsoleQuota와 자산/언어/정적 파일·raw log 인자 검사를 그대로 사용한다. 잘못된 자산 이름·모르는 확장자·log query의 상태/본문이 같아야 한다. 전체 검사는 gate가 한다.

허용 경로: `cmd/theora/console_api.go` · `cmd/theora/ui.go` · `cmd/theora/console_asset.go` · `cmd/theora/console_task.go` · `cmd/theora/console_usage.go` · `cmd/theora/console_projects.go` · `cmd/theora/console_log.go` · `cmd/theora/console_execution.go` · `cmd/theora/contracts_test.go` · `cmd/theora/console_contract_test.go` · `cmd/theora/console_write_contract_test.go`.

touches: `cmd/theora/console_api.go` · `cmd/theora/ui.go` · `cmd/theora/console_asset.go` · `cmd/theora/console_task.go` · `cmd/theora/console_usage.go` · `cmd/theora/console_projects.go` · `cmd/theora/console_log.go` · `cmd/theora/console_execution.go`.

deps: read-owners. checks: `[]`. switch_on_merge: `false`.

brief — why: 자산 서빙·주소 helper·프로젝트 inspect·raw log 인자·실행 상태가 `console_api.go`·`ui.go`에 섞여 있어 경로 계약 Task가 그 둘을 통째로 잠그게 된다. what: 각 자료가 §3.1의 소유 파일로 가고 종전 caller는 같은 이름을 호출한다. how: 선언·함수를 같은 package 안에서 옮기기만 하며 endpoint 전환은 7·8에 남긴다.

### 7. `read-route-contract` — 경로 계약과 핵심 조회의 단일 소유를 세운다

규모: 새 계약/선택 약 160 + core 선언·실행 약 60 + 경계 소비 약 50 = 약 270줄 계획 추정(미구현). 읽기: 이 설계 §0–§6, DESIGN §3·§13.3·§18.1–§18.3·§18.11·§19.10·§20.1. 부족한 것: 1-3·1-4·1-5·1-9.

§3의 비공개 불변 계약과 고정 기능 합성을 만들고 Task·Goal·Done·Usage·snapshot의 GET 12종을 표에서 빠짐없이 연결한다. 공통 계약은 나머지 GET·POST의 메서드 합성·오류 형식·본문/form/출처·실행기 차이도 표현할 수 있어야 한다. uiKnownPath·consolePage·consoleResourcePath·consoleShellPath·consoleReadSite·consoleAPI/consoleCurrentAPI/consoleListedAPI/consoleResourceAPI 및 uiRead/consoleDetailPath의 해당 endpoint별 분기는 기능 선언 소비로 바꾸고 전환된 항목만 종전 목록에서 제거한다. 동적 task/goal parser, source Store 수명, generation read retry와 `/usage`의 Accept·Vary를 유지한다. raw `/usage`·`/usage/{selector}` 실행 본문도 이 Task에서 `console_usage.go`에 두고 uiRead/uiTableOutput의 usage 분기를 제거한다. 남은 raw status/log/run 분기는 Task 8까지 현행으로 둔다. 나머지 GET 68·POST 69는 그대로이며 종전 경로와 중복 실행하지 않는다. 구현 시작 전에 해당 선행이 추가한 사용량 주소도 표/범위에 반영해야 한다.

완료 조건과 검증: 기존 TestHTTPBoundary 시나리오를 먼저 보존하고 새 `console_route_contract_test.go`의 최상위 `TestConsoleRouteContract`를 만들어 TESTS.md의 `cmd/theora` 절에 계약 `ConsoleRouteContract — 기능 선언만으로 경로·메서드·정책·실행기가 결정되고 중복·잘못된 주소는 거부된다 — DESIGN §18.2`를 등록한다. 이후 Task 8·9·10은 이 최상위 테스트의 `t.Run` 하위 사례만 더한다. 두 기능(Task·Goal)의 실제 GET이 임시 프로젝트 자료를 반환하고 다른 출처에는 쓰지 않는지 확인한다. 중복 주소/메서드 거부, 동적 형식/잘못된 ID의 현행 상태, GET 404/POST 405와 Allow, Host/Funnel/Origin 선행 거부, usage 두 표현과 미전환 쓰기 유지가 필요하다. `TestConsoleQuota/ConsoleUsagePanelJS`도 유지한다. 전체 검사는 gate가 한다.

허용 경로: `cmd/theora/console_done.go` · `cmd/theora/console_goal.go` · `cmd/theora/console_snapshot.go` · `cmd/theora/console_task.go` · `cmd/theora/console_usage.go` · `cmd/theora/usage_api.go` · `cmd/theora/console_routes.go` · `cmd/theora/console_api.go` · `cmd/theora/ui.go` · `cmd/theora/console_project_detail.go` · `docs/core/design/18-console.md` · `docs/core/design/13-security.md` · `docs/core/TESTS.md` · `cmd/theora/contracts_test.go` · `cmd/theora/console_route_contract_test.go` · `cmd/theora/console_contract_test.go` · `cmd/theora/console_write_contract_test.go` · `cmd/theora/usage_api_test.go`.

touches: `cmd/theora/console_done.go` · `cmd/theora/console_goal.go` · `cmd/theora/console_snapshot.go` · `cmd/theora/console_task.go` · `cmd/theora/console_usage.go` · `cmd/theora/usage_api.go` · `cmd/theora/console_routes.go` · `cmd/theora/console_api.go` · `cmd/theora/ui.go` · `cmd/theora/console_project_detail.go` · `docs/core/design/18-console.md` · `docs/core/design/13-security.md` · `docs/core/TESTS.md` · `cmd/theora/contracts_test.go` · `cmd/theora/console_route_contract_test.go`.

deps: read-owners, read-entry-owners. checks: `[]`. switch_on_merge: `false`.

brief — why: 새 조회 endpoint마다 `uiKnownPath`·`consolePage`·`consoleReadSite`·조회 dispatcher 네 목록을 함께 고쳐야 하는 원인은 경로 계약이 기능 밖에 있기 때문이다. what: 비공개 경로 계약과 고정 합성이 생기고 Task·Goal·Done·Usage·snapshot의 GET 12종이 자기 파일의 선언으로 도달한다. how: 요청 동안 읽기 전용인 계약 값을 기능 파일이 제공하고 `console_routes.go`는 합성과 중복 검사만 한다.

### 8. `read-routes` — 나머지 조회와 raw 응답을 기능 소유로 연결한다

규모: 나머지 GET 선언/parser 약 100 + raw handler 약 60 + 기존 읽기 소비 약 80 = 약 240줄 계획 추정(미구현). 읽기: 이 설계 §0–§6, DESIGN §3·§13.3·§18.1–§18.3·§18.11·§19.10·§20.1. 부족한 것: 1-3·1-4·1-5·1-9.

§3.1의 나머지 GET 68종(유한 assets 포함)을 최종 소유 파일에 연결한다. shell은 각 기능이 주소를 소유하고 `console_asset.go` 공통 renderer를 사용한다. raw usage와 uiTableOutput의 usage 선택은 Task 7이 이미 `console_usage.go`로 옮긴다. 이 Task는 uiRead에 남은 raw status/log/run 분기 및 uiTableOutput의 status 선택을 `console_status.go`·`console_log.go`·`console_execution.go`의 handler로 옮긴다. 같은 주소를 다시 전환하거나 core usage 파일을 이 Task에서 수정하지 않는다. `/run`은 uiRunState·`Theora-Binary`·`Theora-Execution-Control` 헤더를 유지한다. events·design stream은 signals/context/출처 Store 수명, live settings는 ownedRequest와 `c.settings` 우선 실행, Push GET은 별도 Origin과 오류 JSON을 유지한다. 조회에 관한 중앙 주소·민감 GET·출처·실행기 중복 목록을 모두 제거하되 POST 목록은 Task 10 전까지 유지한다. 정적 assets는 기존 FS 존재 검사이며 새 고정 주소 배열을 만들지 않는다. **새 최상위 `Test*`를 만들지 않는다.** 하위 사례는 Task 7의 `TestConsoleRouteContract` 안의 `t.Run`으로만 더하고 TESTS.md를 고치지 않는다(1-9).

완료 조건과 검증: TestHTTPBoundary·TestConsoleDesign·TestConsoleAccounts·TestConsoleSettings·TestUILifecycle 및 기존 SSE/stream/프로젝트 자료/manifest 자산 검사를 재사용한다. 민감 GET의 Fetch-Site, live settings control state, SSE 취소/Store 닫기, raw status/usage/log/run의 본문·헤더, static/아이콘의 정상·없는 경로를 실제 요청으로 대조한다. 잘못된 동적 하위 경로가 종전 prefix로 우회하지 않아야 하며 `/settings/roles` GET+POST·Allow가 그대로여야 한다. 전체 검사는 gate가 한다.

허용 경로: `cmd/theora/console_asset.go` · `cmd/theora/console_assistant_settings.go` · `cmd/theora/console_cache.go` · `cmd/theora/console_compare.go` · `cmd/theora/console_design.go` · `cmd/theora/console_design_stream.go` · `cmd/theora/console_events.go` · `cmd/theora/console_execution.go` · `cmd/theora/console_log.go` · `cmd/theora/console_manifest.go` · `cmd/theora/console_mcp.go` · `cmd/theora/console_project_data.go` · `cmd/theora/console_projects.go` · `cmd/theora/console_provider.go` · `cmd/theora/console_push.go` · `cmd/theora/console_roles.go` · `cmd/theora/console_settings.go` · `cmd/theora/console_settings_http.go` · `cmd/theora/console_status.go` · `cmd/theora/project_folders.go` · `cmd/theora/console_routes.go` · `cmd/theora/console_api.go` · `cmd/theora/ui.go` · `cmd/theora/console_project_detail.go` · `cmd/theora/push_origin.go` · `docs/core/design/18-console.md` · `docs/core/design/13-security.md` · `cmd/theora/contracts_test.go` · `cmd/theora/console_route_contract_test.go` · `cmd/theora/console_contract_test.go` · `cmd/theora/console_write_contract_test.go`.

touches: `cmd/theora/console_asset.go` · `cmd/theora/console_assistant_settings.go` · `cmd/theora/console_cache.go` · `cmd/theora/console_compare.go` · `cmd/theora/console_design.go` · `cmd/theora/console_design_stream.go` · `cmd/theora/console_events.go` · `cmd/theora/console_execution.go` · `cmd/theora/console_log.go` · `cmd/theora/console_manifest.go` · `cmd/theora/console_mcp.go` · `cmd/theora/console_project_data.go` · `cmd/theora/console_projects.go` · `cmd/theora/console_provider.go` · `cmd/theora/console_push.go` · `cmd/theora/console_roles.go` · `cmd/theora/console_settings.go` · `cmd/theora/console_settings_http.go` · `cmd/theora/console_status.go` · `cmd/theora/project_folders.go` · `cmd/theora/console_routes.go` · `cmd/theora/console_api.go` · `cmd/theora/ui.go` · `cmd/theora/console_project_detail.go` · `cmd/theora/push_origin.go` · `docs/core/design/18-console.md` · `docs/core/design/13-security.md` · `cmd/theora/contracts_test.go` · `cmd/theora/console_route_contract_test.go`.

deps: read-route-contract, read-entry-owners. checks: `[]`. switch_on_merge: `false`.

brief — why: Task 7 뒤에도 GET 68종은 `uiKnownPath`·`consolePage`·`consoleReadSite`·`uiRead`의 raw 분기에 남아 있어 그 기능들의 조회 변경이 여전히 `console_api.go`·`ui.go`에 모인다. what: 남은 GET 전부와 raw status/log/run이 §3.1의 소유 파일 선언으로 도달하고 읽기 중앙 목록이 사라진다. how: 7이 세운 계약으로 각 기능 파일에 선언을 두고 종전 분기에서 전환한 항목을 지우며 POST 목록은 10까지 그대로 둔다.

### 9. `write-route-declarations` — 쓰기 정책과 실행기의 기능별 선언을 준비한다

규모: POST 선언/정책/form 필드 약 130 + language/form 소유 추출 약 80 + 연결 정리 약 50 = 약 260줄 계획 추정(미구현). 읽기: 이 설계 §0–§6, DESIGN §3·§13.3·§18.1–§18.3·§18.11·§19.10·§20.1. 부족한 것: 1-3·1-4·1-5·1-9.

§3.1의 POST 69종을 각 실제 소유 파일에서 선언한다. 주소·메서드·Fetch-Site·대상 project 허용·JSON 64 KiB/큰 JSON 16 MiB/avatar 1 MiB/form/특수 execution/Push body 및 실행기를 같은 기능이 소유한다. `console_design_delivery.go`의 queue 4종은 여기이며 MCP·assistant·roles의 쓰기 선언도 누락하지 않는다. 중앙 `console_write.go`의 language 구현을 새 `console_language.go`로, uiWrite의 Task/Goal별 실행 부분과 form 필드 정의를 `console_task.go`·`console_goal.go`로 기계적으로 옮겨 기존 진입이 그 실행기를 호출하게 한다. 공통 form decode·오류 projection은 공통 경계에 남겨도 되지만 최종 필드 선택은 기능 선언에 있어야 한다. Task 10 전까지 POST 진입/거부 정책은 종전 경로이며 새 선언을 이중 실행하지 않는다. 새 설정·기능·영구 wrapper 계층을 추가하지 않는다. **새 최상위 `Test*`를 만들지 않는다.** 하위 사례는 Task 7의 `TestConsoleRouteContract` 안의 `t.Run`으로만 더하고 TESTS.md를 고치지 않는다(1-9).

완료 조건과 검증: 기존 TestHTTPBoundary·TestConsoleExecution·TestConsoleSettings·TestConsoleDesign·TestConsoleAccounts·TestUILifecycle를 유지한다. 준비된 서로 다른 두 쓰기 선언을 임시 Store에서 실행해 원래 기능의 결과/부수효과와 body 계약을 확인하고, 종전 HTTP POST도 그대로 동작해야 한다. 선언 배열 길이 검사만으로 대신하지 않는다. form 필드·raw avatar·큰 JSON·strict execution·Push를 공통 JSON으로 평준화하지 않는다. 전체 검사는 gate가 한다.

허용 경로: `cmd/theora/console_assistant_settings.go` · `cmd/theora/console_cache.go` · `cmd/theora/console_compare.go` · `cmd/theora/console_design.go` · `cmd/theora/console_design_delivery.go` · `cmd/theora/console_execution.go` · `cmd/theora/console_goal.go` · `cmd/theora/console_goal_write.go` · `cmd/theora/console_inbox.go` · `cmd/theora/console_judge.go` · `cmd/theora/console_language.go` · `cmd/theora/console_lifecycle.go` · `cmd/theora/console_limits.go` · `cmd/theora/console_mcp.go` · `cmd/theora/console_model_measure.go` · `cmd/theora/console_order.go` · `cmd/theora/console_project_write.go` · `cmd/theora/console_provider.go` · `cmd/theora/console_push.go` · `cmd/theora/console_retro.go` · `cmd/theora/console_roles.go` · `cmd/theora/console_shown.go` · `cmd/theora/console_task.go` · `cmd/theora/goal_stop.go` · `cmd/theora/project_folders.go` · `cmd/theora/console_routes.go` · `cmd/theora/console_write.go` · `cmd/theora/ui.go` · `docs/core/design/18-console.md` · `docs/core/design/13-security.md` · `cmd/theora/contracts_test.go` · `cmd/theora/console_route_contract_test.go` · `cmd/theora/console_contract_test.go` · `cmd/theora/console_write_contract_test.go`.

touches: `cmd/theora/console_assistant_settings.go` · `cmd/theora/console_cache.go` · `cmd/theora/console_compare.go` · `cmd/theora/console_design.go` · `cmd/theora/console_design_delivery.go` · `cmd/theora/console_execution.go` · `cmd/theora/console_goal.go` · `cmd/theora/console_goal_write.go` · `cmd/theora/console_inbox.go` · `cmd/theora/console_judge.go` · `cmd/theora/console_language.go` · `cmd/theora/console_lifecycle.go` · `cmd/theora/console_limits.go` · `cmd/theora/console_mcp.go` · `cmd/theora/console_model_measure.go` · `cmd/theora/console_order.go` · `cmd/theora/console_project_write.go` · `cmd/theora/console_provider.go` · `cmd/theora/console_push.go` · `cmd/theora/console_retro.go` · `cmd/theora/console_roles.go` · `cmd/theora/console_shown.go` · `cmd/theora/console_task.go` · `cmd/theora/goal_stop.go` · `cmd/theora/project_folders.go` · `cmd/theora/console_routes.go` · `cmd/theora/console_write.go` · `cmd/theora/ui.go` · `docs/core/design/18-console.md` · `docs/core/design/13-security.md` · `cmd/theora/contracts_test.go` · `cmd/theora/console_route_contract_test.go`.

deps: read-route-contract, write-owners. checks: `[]`. switch_on_merge: `false`.

brief — why: POST 69종의 Fetch-Site·대상 project·본문 상한·form 필드가 `consoleWritePath`·`consoleWriteFetch`·`action`·`configuration`·`uiMethod`·`consoleTargetPath`·`uiWriteFields` 일곱 목록에 흩어져 있어 쓰기 endpoint 하나를 더하면 일곱 곳을 고친다. what: 각 POST의 정책과 실행기가 §3.1의 소유 파일 선언 하나에 모이고 종전 진입은 아직 그대로 그 실행기를 호출한다. how: 7의 계약 형식으로 기능 파일에 선언을 두고 language·form 실행 부분만 기계적으로 추출하며 진입 전환은 10에 남긴다.

### 10. `write-routes` — 중앙 쓰기와 form 목록을 제거하고 단일 계약으로 연결한다

규모: 쓰기/메서드/출처/form 소비 전환 약 180 + 합성/정리 약 80 = 약 260줄 계획 추정(미구현). 읽기: 이 설계 §0–§6, DESIGN §3·§13.3·§18.1–§18.3·§18.11·§19.10·§20.1. 부족한 것: 1-3·1-4·1-5·1-9.

준비된 기능 선언으로 실제 POST를 원자 연결하고 consoleWritePath·consoleWriteFetch·action/configuration·uiMethod·consoleTargetPath·body 상한 분기·uiWriteFields의 endpoint별 중앙 지식을 제거한다. uiRequestError·consoleBody·consoleProjectWrite·ownedRequest·pushPath 등 소비자도 같은 계약을 읽는다. 경로를 모르는 공통 transport와 고정 기능군 합성만 남긴다. 각 기능 실행기는 Task 9에서 준비한 기존 것을 쓰며 추가 forwarder를 쌓지 않는다. Host/Funnel→Origin→method/Allow→known→owned/source→body/handler 순서, unknown GET 404/POST 405, POST 실행 1회, wake/flush 순서와 프로젝트별 Store 수명을 유지한다. 최종에는 이중 목록, fallback, 이전 방식 선택 비트를 남기지 않고 기능군 endpoint 추가가 중앙 파일 수정을 요구하지 않아야 한다. 완료 확인 2의 두 기능군 연결 테스트가 새 최상위 `Test*`를 필요로 하면 그 계약을 TESTS.md에 등록한다. 그렇지 않으면 `TestConsoleRouteContract`의 `t.Run`으로 둔다(1-9).

완료 조건과 검증: TestHTTPBoundary와 route 하위 사례에서 서로 다른 두 기능의 실제 HTTP POST가 올바른 임시 홈/프로젝트에 한 번만 반영됨을 확인한다. Host/Origin/Fetch-Site, 잘못된 메서드, 출처 query, 초과 본문과 각 endpoint가 현재 거부하는 입력에서 쓰기가 없음을 확인한다. roles GET+POST·Allow, usage Accept/Vary, execution 명령 응답, Push 추가 Origin/JSON 오류, avatar 원문, form 중복/unknown 필드와 일반 JSON의 기존 null/중복 키 의미, 실패 시 이전 상태 보존을 모두 지킨다. 기존 두 기능군에 테스트용 endpoint를 조립해 공통 목록 추가 없이 HTTP handler까지 도달시킨다. 테스트용 주소는 제품 등록에 넣지 않는다. 전체 검사는 gate가 한다.

허용 경로: `cmd/theora/console_routes.go` · `cmd/theora/ui.go` · `cmd/theora/console_api.go` · `cmd/theora/console_write.go` · `cmd/theora/console_project_detail.go` · `cmd/theora/console_push.go` · `cmd/theora/push_origin.go` · `docs/core/design/18-console.md` · `docs/core/design/13-security.md` · `docs/core/TESTS.md` · `cmd/theora/contracts_test.go` · `cmd/theora/console_route_contract_test.go` · `cmd/theora/console_contract_test.go` · `cmd/theora/console_write_contract_test.go`.

touches: `cmd/theora/console_routes.go` · `cmd/theora/ui.go` · `cmd/theora/console_api.go` · `cmd/theora/console_write.go` · `cmd/theora/console_project_detail.go` · `cmd/theora/console_push.go` · `cmd/theora/push_origin.go` · `docs/core/design/18-console.md` · `docs/core/design/13-security.md` · `docs/core/TESTS.md` · `cmd/theora/contracts_test.go` · `cmd/theora/console_route_contract_test.go`.

deps: read-routes, write-route-declarations. checks: `[]`. switch_on_merge: `false`.

brief — why: 9가 선언을 준비해도 진입·메서드·출처·form 판정이 중앙 일곱 목록에 남아 있는 동안은 쓰기 endpoint 추가가 여전히 `console_write.go`·`ui.go`·`console_project_detail.go`를 요구한다. what: 쓰기 진입이 기능 선언 하나로 결정되고 중앙 쓰기·메서드·출처·form 목록이 사라져 R2가 서버 코드 범위에서 성립한다. how: 공통 transport가 계약을 읽어 거부 순서를 그대로 지키며 한 번에 전환하고 이중 목록·fallback을 남기지 않는다.
