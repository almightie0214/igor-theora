---
description: 저장소의 폴더와 core 패키지가 맡는 책임, 허용된 import 방향, 외부 의존 제한을 정리한다
---

# 저장소 지도와 의존 방향

근거는 `docs/core/design/02-dependencies.md`(§2)와 실제 디렉터리 목록이다. 문서와 코드가 다르면 코드가 맞다.

## 최상위

| 경로 | 책임 |
| --- | --- |
| `cmd/theora/console/` | 콘솔 화면 자산(HTML·JS·CSS 번들)을 embed하는 Go 패키지와 자산 조립(`AssetBytes`, `LanguageModule`, `PrepareModules`), Go 값이 필요 없는 화면 JS 시나리오 테스트. core는 `core/lang`만 import한다 ([[console-asset-package]]). |
| `cmd/theora/` | 단일 바이너리. CLI, 감독 부모·엔진 자식, 운영 콘솔(HTTP·정적 화면)의 조립. 인증과 프로젝트 명령도 여기서 연결한다. 콘솔 HTTP 경로는 `console_*.go` 기능 파일의 선언을 `console_routes.go`가 합성한다 ([[engine-process]], [[console-ui]], [[console-route-contract]]). |
| `cmd/affected/` | gate가 `{affected}` 자리에 쓰는 영향 패키지 선택기. 표준 라이브러리만 쓴다. 테스트는 gate가 직접 `go test`로 돌리며 예전 묶음 실행기 `cmd/gatetest`는 없다 ([[gate-and-quality-rules]], [[gate-reuse-and-task-checks]]). |
| `cmd/structurecheck/`, `internal/structurecheck/` | Go 구조 검사 CLI와 구현. 제품 패키지는 import하지 않고 gate가 명령으로 실행한다. |
| `contracts.go` | 루트 `theora` 패키지. `AGENTS.md`와 `roles/`를 embed한 `Contracts`. `core/config`만 import한다. |
| `roles/<role>/` | 역할 계약(`agent.md`, `theora.md`, `tools.md`, `skills/*.md`). 역할은 advisor·checker·cause·curator·designer·implementer·librarian·retro·reviewer이고 공용 도구 안내는 `roles/tools.md` ([[roles-and-agent-loop]]). 조율자 계약 폴더는 없어졌다. |
| `docs/core/` | 설계 정본(DESIGN 장 분할, TESTS, UI 표준). Goal별 설계 기록 `docs/design/`는 이제 저장소에 없다. 엔진도 등록 설계를 그 자리에 발행하지 않는다. |
| `docs/wiki/` | 이 위키([[project-wiki]]). |
| `benchmarks/swebench/` | SWE-bench 문제를 Theora로 풀고 공식 평가기로 채점하는 Python 준비 도구. README에 따르면 실제 Docker+Theora+provider 실행은 아직 검증되지 않았다. 엔진 코드는 바꾸지 않는다. |
| `theora.gate.json`, `theora.check.json` | 이 저장소의 merge gate와 착륙 확인 정의. |

## core 패키지

| 패키지 | 책임 | 자세히 |
| --- | --- | --- |
| `core/graph` | Goal·Task·edge 모델, DAG 검증, ready 계산, 순수 상태 전이. SQLite를 모른다. | [[task-lifecycle]] |
| `core/store` | SQLite open·schema·질의·쓰기 transaction. graph 타입을 저장한다. | [[storage-sqlite]] |
| `core/engine` | 스케줄러·attempt·단계 전이·통합 직렬화·재기동 초기화와 보조 역할 worker. | [[task-lifecycle]] |
| `core/agent` | tool·프롬프트·모델 루프·예산·무진전 감시·MCP 클라이언트 세션·위키 제출 검사. | [[roles-and-agent-loop]] |
| `core/codex` | 인증·OAuth·SSE·Responses/Chat Completions 프로토콜, 사용량 조회, Jev 판정 클라이언트. | [[providers-and-accounts]] |
| `core/claude` | Claude Messages 인코딩·디코딩 hook. `codex.Client` 위에서 동작한다. | [[providers-and-accounts]] |
| `core/gitops` | worktree·candidate commit·병합·통합 head 게시, hosting(gh), 위키 commit. | [[git-and-publishing]] |
| `core/gate` | 프로젝트 명령 실행, 출력 캡처, 프로세스 tree 종료. 프로젝트 언어를 모른다. | [[gate-and-quality-rules]] |
| `core/config` | 설정 로드·검증·기본값·부분 저장, 내장 계약 게시. | [[config-and-home]] |
| `core/lang` | 홈 언어 파일과 Go·콘솔 공용 번역 표(`ko`, `en`, `ja`, `zh-Hans`, `zh-Hant`). leaf 패키지. | [[config-and-home]] |
| `core/fileio` | 파일 교체(`WriteFile`)·한 번 게시(`PublishFile`)·`Rename`·교체 대상 `ReadFile`과 Windows 일시 거부의 유한 재시도. leaf 패키지. | [[file-replacement]] |
| `core/policy` | 저장소 기계 규칙 테스트와 소스 규모 관측. | [[gate-and-quality-rules]] |

패키지 수 자체의 예산 상한은 없다. 새 경계는 구조·의존 규칙과 독립 검토로 판단한다 ([[gate-and-quality-rules]]).

## import 방향

```text
cmd/theora → console, engine, config, store, graph, gitops, gate, codex, claude, policy
cmd/theora/console → lang
engine     → graph, store, gitops, gate, codex, agent, config
agent      → codex, gate, gitops
claude     → codex
store      → graph
config     → theora (루트 contracts)
config, graph, gitops, gate, codex, policy → lang
lang       → (core 내부 import 없음)
fileio     → (core 내부 import 없음, 외부는 x/sys만 가능)
```

역방향은 금지다. 모든 core 패키지와 `cmd/theora`는 `lang`과 `fileio`를 쓸 수 있으나 `graph`는 파일을 읽지 않는 표 조회만 쓴다. interface는 소비자가 정의한다(engine의 `Git`·`Gate`, agent의 `Provider`). 이유는 상태 소유자가 늘어나는 것을 막고 순수 결정 계층(`graph`)을 SQLite·Git·네트워크와 분리해 실패 정책을 실제 프로세스 없이 검사하기 위해서다.

## 외부 의존

Go 직접 의존은 `modernc.org/sqlite`, `golang.org/x/sys`, `github.com/modelcontextprotocol/go-sdk`(`core/agent`만), `github.com/wailsapp/go-webview2`(Windows 창 호스트의 loader만)의 부분집합이다. 콘솔의 정적 JS 예외는 수정하지 않은 `elkjs` 번들(`cmd/theora/console/elk.bundled.js`, 라이선스 `elk-license.txt`) 하나이고 CDN은 쓰지 않는다. 폐기된 옛 코어는 `legacy-core` 태그에만 있으며 import하지 않는다 (`docs/legacy.md`).
