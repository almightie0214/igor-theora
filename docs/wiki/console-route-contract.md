---
description: 콘솔 HTTP 경로가 기능 파일의 consoleRoute 선언 하나로 결정되는 구조, consoleRoutes 합성·검사, 요청 처리 순서, 새 endpoint를 더하는 자리
---

# 콘솔 경로 계약 (기능 선언 단일 소유)

콘솔의 주소·메서드·정책·실행기는 중앙 목록이 아니라 **각 기능 파일의 `consoleRoute` 선언**이 정한다. 설계 결과와 범위는 [[feature-owned-files]], 정본은 `docs/core/design/18-console.md` §18.1–§18.3·§18.4와 `13-security.md`다. 서버 전체 모양은 [[console-ui]]를 본다. 아래는 모두 현재 코드(`cmd/theora/`)에서 확인한 구조다.

## 계약 타입

`console_routes.go`의 `consoleRoute`는 요청 동안 읽기 전용인 값이다.

| 필드 | 뜻 |
| --- | --- |
| `path` / `match` | 정확 주소 또는 동적 주소 parser. 둘 중 정확히 하나만 있어야 한다. |
| `method` | `GET` 또는 `POST`만 허용한다. |
| `shell` | 화면 주소다. 공통 renderer `consoleAsset`이 `index.html`을 낸다. 자체 창의 `consoleShellPath`도 이 값을 읽는다. |
| `detail` | 읽기 API가 `?project=` 명시 출처를 받는다(`consoleDetailAPI`). |
| `fetchSite` | `Sec-Fetch-Site`가 `same-origin`·`none`·빈 값이 아니면 403. |
| `target` / `noProject` | POST가 다른 등록 프로젝트를 쓰기 대상으로 받는지 / 엔진 명령이라 `project`를 아예 거부하는지. |
| `owned` | 실행기가 자기 추가 검사(예: Push의 Origin → Fetch-Site)를 먼저 하므로 공통 Fetch-Site 판정과 출처 Store 열기를 건너뛴다. |
| `errorReply` | 이 주소의 거부 응답 형식(JSON 등). 없으면 `http.Error` 텍스트다. |
| `body` | `consoleRouteBody{media, limit, fields}` — JSON 본문 상한, 원문(`raw`, avatar), form 필드 목록. |
| `api` / `serve` | 읽기 API 함수 또는 직접 응답하는 실행기. 둘 다 없으면 `shell`이어야 한다. |

`consolePostRoute(path, fetchSite, target, body, action)`가 일반 JSON POST 선언을 만든다(`errorReply`는 `consoleJSONError`, 실행은 `consoleControl.jsonWrite`). form POST는 `console_task.go`·`console_goal.go`가 `fields`와 함께 직접 선언하고 `consoleControl.formWrite`가 `uiWriteArguments`로 그 필드만 받는다(중복·알 수 없는 필드 거부는 이 공통 decode가 맡는다).

## 합성과 검사

`consoleRoutes()`는 고정 합성 지점이다. 기능 파일의 `console*Routes()`(읽기)와 `console*WriteRoutes()`(쓰기) 묶음을 `consoleJoinRoutes`로 이어 붙인다. `init`·전역 등록·plugin은 없고 함수는 호출 때마다 같은 값을 다시 만든다(`consoleRouteFor`·`uiRequestError`도 그렇게 호출한다).

- `consoleCheckRoutes`는 핸들러를 만들 때 한 번 돈다. 잘못된 메서드, `path`/`match` 둘 다 또는 둘 다 없음, 실행기 없음, `/`로 시작하지 않거나 `?`·`#`을 담은 정확 주소, `(주소, 메서드)` 중복을 거부한다.
- `consoleSelectRoutes`는 요청 주소에 맞는 선언을 모은다. 같은 메서드의 선언 둘이 한 주소에 매칭되면(정확 주소와 동적 parser의 겹침 포함) 오류이고, 우선순위를 두지 않는다.
- 카탈로그나 선택 오류가 있으면 요청은 Host/Origin 판정 뒤 **500 `invalid route catalog`**로 끝나고 실행기는 호출되지 않는다.
- 같은 주소의 다른 메서드는 합성된다. `/settings/roles`는 GET(shell)과 POST(`console_roles.go`)가 한 주소에서 `Allow: GET, POST`가 된다. `/usage`는 GET 하나이며 HTML `Accept`이면 shell, 아니면 CLI와 같은 텍스트를 내고 `Vary: Accept`를 보낸다(`console_usage.go`의 `consoleUsageRead`).

## 요청 처리 순서

`ui.go`의 `uiHandlerRoutes`가 순서를 고정한다.

1. 공통 헤더 설정 후 `uiRequestSource`: Host(로컬 리슨 포트의 `127.0.0.1`/`localhost` 또는 `.ts.net`)와 `Tailscale-Funnel-Request`, POST의 단일 Origin 검사. 거부는 403.
2. 카탈로그·선택 오류 → 500.
3. `uiMethod`가 매칭 선언의 메서드를 정렬해 `Allow`를 만든다. 맞는 선언이 없는 주소는 허용 메서드가 `GET`이라서 GET은 404, POST는 405(`Allow: GET`)다.
4. `consoleServeRoute`: 비-`owned` POST는 `consoleProjectWrite`(`console_project_detail.go`)가 `project` query를 한 번만 받고 다른 query는 거부하며, `noProject`면 거부, 현재 프로젝트가 아니면 `target` 선언일 때만 그 프로젝트 Store를 요청 동안 열고 반환 뒤 닫는다. 그 뒤 `route.read`로 간다.
5. `route.read`: 라우트를 요청 context에 싣고, `owned`가 아니면 `fetchSite`를 판정한 뒤 `serve` → `shell` → `api` 순으로 실행한다. `api`는 `consoleReadAPI`가 `ErrExecutionGeneration`일 때만 최대 세 번 시도한다.

`owned` 선언은 live `/api/settings`·`/api/settings/models`(`console_settings_http.go`, `consoleControl.settings` 사용), Push GET·POST(`console_push.go`, 전용 JSON 오류), `/execution`·`/execution/priority`(`console_execution.go`)다. SSE(`console_events.go`, `console_design_stream.go`)는 서버가 요청에 넘긴 signals·context를 그대로 쓴다.

## 기능군과 파일

기능군마다 자기 파일이 읽기·쓰기 선언을 함께 둔다. 이름이 비슷해 헷갈리는 소유만 적는다.

- shell·정적 자산·언어 모듈: `console_asset.go`(`consoleAssetRoutes`, `consoleAsset`, `consoleAcceptsHTML`)가 경로를 선언하고, embed된 자산과 조립(`Files`, `AssetBytes`, `ServeStatic`, `StaticKnown`, `LanguagePage`, `LanguageModule`)은 `cmd/theora/console/` 패키지가 가진다([[console-asset-package]]). 아이콘·manifest: `console_manifest.go`.
- Task·Goal·완료·사용량 읽기 행 구성과 선언: `console_task.go`, `console_goal.go`, `console_done.go`, `console_usage.go`(행 구성과 raw `/usage`), `usage_api.go`(`/api/usage`), `console_snapshot.go`. Task·Goal form 쓰기 실행기는 `console_task.go`(`taskForm`)·`console_goal.go`(`goalForm`).
- raw `/status`·`/log`·`/run`: `console_status.go`, `console_log.go`, `console_execution.go`(`uiRunState`).
- 프로젝트: 읽기 `console_projects.go`·`console_project_data.go`·`project_folders.go`, 쓰기 `console_project_write.go`·`project_folders.go`. 보드 본문 검색 GET `/api/project-search`는 새 기능군이 아니라 `consoleProjectRoutes()`의 선언이고 실행만 `console_search.go`의 `consoleSearchAPI`가 맡는다([[screen-demand-read]]).
- 설정 쓰기: `console_roles.go`, `console_limits.go`, `console_cache.go`, `console_language.go`, `console_shown.go`, `console_model_measure.go`, `console_assistant_settings.go`, `console_mcp.go`, `console_judge.go`, `console_retro.go`. 설정 읽기·테마 shell은 `console_settings_http.go`와 `console_settings.go`(quota).
- 설계 대화: `console_design.go`, 대기열 쓰기 `console_design_delivery.go`, stream `console_design_stream.go`. 비교: `console_compare.go`. 프로세스: `console_lifecycle.go`(`/engine/*`·`/ui/*`·`/quota/refresh`), `goal_stop.go`(`/run/goal`).
- 공급자·계정: `console_provider.go`, `console_order.go`(`/provider/credits`). 받은편지함: `console_inbox.go`. Push: `console_push.go`.

공통으로 남은 파일은 경로를 모르는 transport와 본문 처리다: `ui.go`(순서·Allow·form decode), `console_api.go`(선언 실행 경계·JSON 응답·`consoleReadAPI`), `console_write.go`(`consoleControl`, `consoleRouteBody.read`의 본문 상한, `decodeConsole`, `jsonWrite`), `console_project_detail.go`(출처 Store 열기). `console_compare.go`에는 선언이 `consoleCompareWriteRoutes`로 바로 연결되어 옛 분배 함수(`addConsoleGoal`)가 남아 있지 않다([[review-lessons]]).

## 새 endpoint를 더할 때

- **기존 기능군 안**: 그 기능 파일의 선언·실행기·테스트만 고친다. 중앙 경로·메서드·Fetch-Site·출처·dispatch 목록은 없다.
- **새 기능군**: 새 `console*Routes()` 함수를 만들고 `consoleRoutes()`의 합성 목록에 한 번 더한다(설계가 남긴 실제 통합 경계).
- 정적 자산은 embedded FS의 이름·존재 판정을 쓰고 새 고정 주소 배열을 만들지 않는다.
- 새 최상위 `Test*`가 필요 없으면 `console_route_contract_test.go`의 `TestConsoleRouteContract` 안에 `t.Run`을 더한다. 새 최상위 테스트는 `docs/core/TESTS.md`의 계약 이름과 1:1이어야 한다([[gate-and-quality-rules]]).

## 검증 구조

`TestConsoleRouteContract`(`cmd/theora/console_route_contract_test.go`, TESTS.md의 `ConsoleRouteContract`)의 하위 사례가 다음을 실제 HTTP 요청으로 확인한다: 서로 다른 두 기능의 테스트용 GET·POST 선언이 `consoleJoinRoutes(consoleRoutes(), …)`와 `uiHandlerRoutes`만으로 handler까지 닿고 임시 프로젝트 둘에 한 번만 반영되는지, 거부된 요청이 파일·DB를 바꾸지 않는지, 중복·잘못된 주소가 500인지, 동적 주소의 잘못된 하위 경로가 404/400인지, usage 두 표현, generation 재시도와 출처 Store 닫힘, 민감 GET의 Fetch-Site, live settings, raw status/log, Push 정책 순서, 준비된 form·큰 JSON·avatar 원문·strict execution. 테스트용 주소는 제품 `uiHandler`에서 404·405여야 한다(제품 catalog에 들어가지 않는다는 단언). 이 위키는 위 테스트를 직접 실행하지 않았고 코드만 읽었다.

## 아직 중앙에 남은 것

설계는 DESIGN §18.11의 endpoint 문서 표와 uicheck 화면 목록의 자동화를 후속으로 두었다(`docs/design/feature-owned-files.md` §0·§6). 그 표·목록이 지금 어떤 상태인지는 이 위키가 확인하지 못했다. 다시 말해 "서버 production 코드의 경로 목록 중앙 갱신이 없다"까지만 이 페이지의 주장이다.
