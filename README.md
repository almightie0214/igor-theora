# Igor Theora

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)

[English](README.en.md) · 한국어

**Agentic Software Engineering을 위한 로컬 실행 하네스.** Theora는 Hybrid Code GraphRAG로 작업 문맥을 찾고, LLM execution governance로 설계·구현·검증·병합의 책임을 분리한다.

## What & Why

단순한 코딩 에이전트 반복은 실제 저장소에서 범위 이탈, 검사 생략, 오래된 문맥(context rot), 무한 재시도, 회귀를 일으킨다. Theora는 Goal을 Task DAG로 나누고, 격리된 worktree·독립 리뷰·검사 기록·중단 조건으로 실행을 통제한다. 사람은 결과와 확인 방법을 정하고 질문에 답한다.

대상은 **임의의 Git 저장소**다. Go, TypeScript/JavaScript, Python, Rust 등 저장소의 빌드·테스트 명령을 실행하며, 하나의 호스트가 여러 프로젝트를 관리한다. 하네스의 언어 범용성과 AST 분석 지원(Go·TS/JS·Python)은 구분한다.

## Architecture & Pipeline

```mermaid
flowchart LR
    D["Design Chat<br/>읽기 전용 · 첨부 · 독립 설계 검토"] --> S["Task DAG Scheduler"]
    S --> I["Isolated Worktree<br/>Implementer"]
    I --> C["Candidate Checks<br/>2a base/candidate regression"]
    C --> R["Independent Reviewer<br/>+ cause 원인 해결 확인"]
    R --> G["Selective / Full Gate"]
    G --> M["Serialized Non-Force Merge"]
    M --> F["Final goal_review<br/>Full-suite Gate"]
    F --> W["Async Wiki Update<br/>librarian"]
```

지적·검사 실패는 수정 round로 돌아간다. `cause`는 수정됐다고 제출한 지적의 원인이 닫혔는지 구현 단계에서 확인한다. 병합과 upstream non-force push는 엔진이 프로젝트별로 직렬화한다. 구현 Task가 2개 이상인 Goal에는 마지막 `goal_review`가 추가되며, 위키 갱신은 선택적 비동기 작업이다.

## 3-Layer Context & RAG Architecture

1. **Agentic Wiki RAG — `librarian`.** `docs/wiki/index.md`와 `[[wikilink]]` 지식 그래프를 Goal 병합 뒤 점진적으로 갱신한다. `Wiki-Base`·`Wiki-Goals` Git trailers로 반영 범위를 추적한다. 위키는 탐색 지도이며 **코드가 항상 정본**이다.
2. **Hybrid Code GraphRAG.** [`core/codegraph`](core/codegraph)의 Go·TS/JS·Python 선언 단위 AST 호출·참조 그래프에서 [`relevant_graph.go`](core/engine/relevant_graph.go)가 1-hop 이웃 파일을 확장한다. [`relevant.go`](core/engine/relevant.go)·[`retrieval_rank.go`](core/engine/retrieval_rank.go)는 후보 수에 따라 `embedding` 유사도 또는 `decision`(`Judge`)의 0–1 확률 점수로 재정렬한다. 이 확률 점수의 통계적 calibration 품질은 검증되지 않았다. `Read`/`Edited`/`Unused`/`Missed`와 `graph_expanded`를 기록해 검색 선택과 사용 결과를 연결한다. 이는 Retrieval Precision/Recall을 점검하는 폐루프 telemetry이며 자동 학습이나 정답 라벨은 아니다.
3. **Multimodal Visual UI Gate.** [`uicheck`](cmd/theora/uicheck.go)와 `Judge.NoulsImages`가 Theora 콘솔 스크린샷을 질문별로 판정한다. `--calibrate`는 정상·결함 화면을 대조한다. **현재 기본 질문의 실패 차단은 모두 비활성화돼 있다.** 화면 점수·캡처가 UI 회귀 차단이나 모든 대상 앱의 시각 검증을 보장하지 않는다.

## Execution Governance & Trust Boundary

| 경계 | 현재 동작 |
| --- | --- |
| Designer | `read_file`·`list_dir`·`search`는 프로젝트 checkout 안으로 제한. `goal_show`·`project_list`와 첨부로 설계하며 임의 PC 쓰기·명령 실행은 없다. Claude CLI native tools도 비활성화한다. 초안 저장·등록은 관리된 설계 흐름이다. |
| Implementer | Theora 파일 쓰기 도구는 Task worktree 안으로 제한한다. 기본 `ReadDeny`는 `~/.theora/secrets/`, `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.codex`, `~/.claude`를 막는다. `tools.outside_read_off: true`로 밖 읽기 전체를 끈다. |
| 무진전·비용 | gate와 candidate checks 모두 `RunIdleTimeout` + 주입된 `Clock`을 사용한다. `limits.max_split_depth`(Goal 내 적용된 분할 횟수)·`limits.goal_budget_usd`(기록된 비용)는 일시정지와 받은편지함 인계 안내를 만든다. 둘 다 기본 0은 무제한이며 비용은 실시간 과금 상한이 아니다. |
| 최종 검증 | `goal_review`의 직접 PASS와 수정 경로 모두 정의된 전체 gate를 `--all` 의미로 실행한다. Task별 선택 검사의 안전망이다. gate 정의가 없으면 검사 생략이며 통과 증거가 아니다. |
| 저장 형식 | schema v5. 쓰기 Open은 v4부터 순차 이관하며 먼저 WAL을 포함한 백업을 만든다. 전체 이관은 한 트랜잭션에서 무결성·FK 검증 뒤 commit하고 실패하면 rollback한다. 더 오래되거나 더 새로운 DB는 거부한다. |

**신뢰하지 않는 저장소·스크립트를 위한 OS sandbox는 아니다.** 명령과 외부 CLI는 사용자 OS 권한으로 실행되며, 도구의 경로 제한이 그 실행 전체를 격리하지 않는다.

## Quick Start & Commands

빌드: Go 1.26+, Node.js 24+. 실행: Git 2.36+, provider 계정. Windows 예시이며 Linux/macOS에서는 `.exe`를 뺀다.

```powershell
npm --prefix web ci
npm --prefix web run build
go build -o .theora/bin/theora.exe ./cmd/theora
.theora/bin/theora.exe project add "<대상 저장소 절대 경로>" --name "<이름>"
.theora/bin/theora.exe login --provider codex
.theora/bin/theora.exe run --project "<대상 저장소 절대 경로>"
```

`project add`는 `.gitignore`·gate 초안을 만들고 해당 변경을 commit해 upstream에 게시할 수 있다. 원격이 없으면 로컬 bare 원격을 만든다. 생성된 gate를 검토한다.

콘솔 `http://127.0.0.1:7470/`에서 필수 `implementer`·`reviewer`의 provider/model/effort를 각각 설정한다. 기본 모델은 없다. 설계 대화에서 초안 → 독립 설계 검토 → 사람의 등록 요청을 거친다. `run`은 `--start` 없이 냉기동하면 실행을 선택하지 않고 기다리며, 대화 등록은 새 Task를 선택한다.

아래 명령은 빌드한 바이너리를 `theora`로 표기한다. 대상 checkout에서 실행하거나 `--project "<경로>"`를 붙인다.

| 목적 | 명령 |
| --- | --- |
| CLI 등록·시작 | `theora goal add <goal.json>` → `theora start G-1` |
| 정지·지시 | `theora stop G-1` · `theora task tell G-1/T-1 "<지시>"` |
| 확인 | `theora status G-1` · `theora log G-1/T-1` · `theora usage G-1` |
| 설계·검사·도움말 | `theora goal show G-1 --design` · `theora gate --all` · `theora help` |
| DB 관리 | `theora db backup [--out <path>]` · `theora db migrate` · `theora db restore <backup-path>` |

DB 명령은 현재 프로젝트가 기본이며 `--project <dir>` 또는 `--home`으로 대상을 고른다(동시 사용 불가). `backup`은 DB 버전을 바꾸지 않고 WAL의 commit된 내용까지 저장한다. 자동 백업 이름은 `<db>.bak-v<version>-<UTC-timestamp>`이며 기존 출력 파일은 덮어쓰지 않는다. `migrate`와 `run`의 쓰기 Open은 같은 이관 경로를 사용하고, 읽기 전용 조회는 이관 명령을 안내한다. v6 이후는 버전 상수·schema를 갱신하고 순차 이관 단계를 추가한다.

`restore` 전에는 엔진과 콘솔을 모두 종료한다. `theora stop`만으로는 프로세스가 종료되지 않는다. 복원은 검증된 백업을 준비하고 기존 DB의 안전 백업을 만든 뒤 WAL/SHM을 정리해 DB를 원자적으로 교체한다. 백업의 schema 버전을 그대로 복원하므로 v4를 복원한 뒤 다시 업그레이드하려면 `db migrate`를 실행한다. DB 백업에는 프로젝트 파일·설정·자격이 포함되지 않는다.

등록·요청 접수·닫힘은 완료가 아니다. 모든 Task의 `done`, `MERGED_COMMIT`, upstream과 실제 결과를 확인한다. JSON 형식·설정·복구는 [DESIGN](docs/core/DESIGN.md)과 [운영 브리프](docs/core/OPERATOR-BRIEF.md)에 있다.

## Verification & Benchmarks

[CI](.github/workflows/ci.yml)는 `ubuntu-latest`·`windows-latest`에서 `go build ./...`·`go vet ./...`·`structurecheck`·Go 테스트(Linux는 선택된 core 패키지 `-race` + 나머지 패키지 전체, Windows는 `go test ./...`)와 Web typecheck·lint·단위 테스트·빌드를 실행한다. 모든 Go 패키지에 `-race`를 실행하거나 실계정 UI 검증을 한다는 뜻은 아니다.

[`benchmarks/swebench/`](benchmarks/swebench/)는 데이터 준비·패치 추출·공식 평가 연결용 하네스이며 로컬 단위 검증을 갖췄다. **실제 Docker + Provider SWE-bench 실행은 별도 평가 단계로 아직 검증되지 않았다. 해결률·성능 점수는 주장하지 않는다.**

[설계](docs/core/DESIGN.md) · [운영](docs/core/OPERATOR-BRIEF.md) · [구조 정책](docs/code-structure-policy.md) · [위키](docs/wiki/index.md)
