---
description: 프로젝트·홈 SQLite DB의 구조, schema.sql 적용 규칙, 도메인별 표 소유, 상태 쓰기 경로
---

# 저장소 Store

`core/store`는 SQLite 접근을 모은 패키지로 `core/graph`만 import한다. DB 형식의 정본은 `core/store/schema.sql`이고, `docs/core/DESIGN.md` §5는 목표를 적은 설명이다.

## 파일과 연결

- 프로젝트 DB는 `<project>/.theora/data/core.sqlite3`, 홈 DB는 `~/.theora/data/core.sqlite3`로 각각 파일 하나다. 한 도메인의 표를 여러 파일로 쪼개지 않는다. WAL에서는 파일 사이 트랜잭션이 원자적이지 않기 때문이다. 홈 DB는 계정 한도(`quotas`, `quota_observations`)를 가진다.
- `Open`(`core/store/store.go`)은 WAL, `foreign_keys`, `busy_timeout(5000)`, immediate 트랜잭션 연결로 열고 `schema.sql`을 한 트랜잭션에서 적용한다. `PRAGMA user_version`이 `schemaVersion`(현재 4)와 다르면 "DB 초기화 필요"로 거부한다. 빈 DB만 새로 만든다. ALTER·재구성·backfill 같은 이전 코드는 없다(호환 코드 없음 원칙, [[제품-개요]]). DB 형식을 바꾸면 `schema.sql`을 고치고 기존 DB는 바이너리 밖 일회성 스크립트로 옮기거나 초기화한다.
- 읽기 전용 연결(`mode=ro`, query_only)은 schema를 적용하지 않는다. 콘솔이 이 연결로 읽는다([[콘솔]]).
- 커밋 알림: `store.SetCommitNotifier`로 등록된 함수가 바뀐 표 이름을 모아 알린다. `cmd/theora/change_hub.go`가 받아 콘솔에 재조회 신호로 넘긴다(거짓 알림 허용).

## 표와 소유

`schema.sql`의 표는 도메인별로 사실 하나씩 소유한다.

| 도메인 | 표 |
| --- | --- |
| 카드 | `goals`, `tasks`, `task_edges`. 위키 요청·실패 횟수(`wiki_request`, `wiki_failures`)와 issue 사본 상태는 `goals` 열, 병합 리뷰 댓글 전송 상태는 `tasks` 열 |
| 실행 | `runs`, `events`, `run_control`, `task_claims`(Task의 경로 점유와 충돌 종료 attempt 번호 `restart_attempt` → [[경로-점유와-동시-실행-배제]]) |
| Task 입력·결정 | `task_inputs`(tell·답·redirect의 유일한 정본), `human_questions`, `advisor_questions`, `advisor_requests`, `decisions`, `answer_waits`, `attempt_advice` |
| 사용량 | `usage` — 모델 호출 하나에 한 행(판정·embedding은 서비스에 보낸 요청 하나에 한 행, 응답이 보고하지 않은 토큰은 NULL → [[판정-사용량-요청-단위]]). 사용량 화면·`theora usage`·회고·판정기 월 상한이 모두 이 표의 SQL로 계산한다 |
| 계정·한도(홈) | `quotas`, `quota_observations` |
| 설계 대화 | `design_chats`(`goal_id`가 Goal 대화 연결이고 Goal당 많아야 하나 → [[Goal-대화]]), `design_turns`, `design_drafts`, `design_attachments`, `chat_marks` |

- 입력의 접수와 전달은 `task_inputs`가 소유한다(`delivered_run`이 비면 전달 대기). 전달은 `AppendTaskRequest`가 모델 요청 이벤트를 쓰는 같은 트랜잭션에서 `delivered_run`을 채우며, 그 이벤트 payload에 전달한 입력 목록 `Inputs`를 남긴다. 화면이 읽는 방법은 [[Task-입력-표시]].
- 현재 실행의 run 범위와 열린 질문은 `human_questions`·`task_inputs`·`runs`를 `humanExecutionSQL`로 엮어 읽는다. 이 조립의 비용 규칙은 [[질문-실행-범위-질의]]다.
- `events`는 run의 실행 로그(`model_request`, `model_response`, `tool_call`, `tool_result`, `note`)만 담는다. 질문·답·결정 같은 도메인 상태를 events JSON에서 읽지 않는다. 그래서 각각 자기 표를 둔다.
- `runs.stage`는 `prepare`, `implement`, `capture`, `gate`, `review`, `merge`, `curate`, `goal_review`, `design`, `retro`, `design_review`, `check`, `wiki`, `grade`, `advisor` 중 하나다.
- 예약 Goal: Task가 아닌 보조 run은 음수 `seq`(`-1` 설계 대화·`-2` 회고·`-3` lane·`-4` 착륙 점검·`-5` 위키)로 `schema.sql`이 시드한 예약 Goal·Task에 매단다(`DesignGoal`, `RetroGoal`, `LanesGoal`, `CheckGoal`, `WikiGoal`; `core/store/wiki.go` 등). 사용자 번호 `G-1`·`T-1`을 잠식하지 않으며 `ReservedGoal`과 `reservedGoals`가 예약 여부를 한 곳에서 판정한다. 이 Goal에는 검토 Task가 붙지 않는다. `goals`·`tasks`의 `id`↔`seq` `CHECK`와 번호 종류별 형식은 [[번호-정본-식별자]]에 있다. 사용량(`usage`)의 `goal_id`·`task_id`는 실행에 속하지 않은 `judge` 호출에서만 `NULL`이다.
- 이전 형식(user_version 3) 프로젝트는 바이너리가 아니라 일회성 변환 도구 `scripts/convert-numeric-ids`로 옮긴다 → [[번호-정본-식별자#v3→v4 일회성 변환 도구]].
- DB 밖 파일(프로젝트 아래): `<project>/.theora/salvage/`, `<project>/.theora/outputs/`, `<project>/.theora/lessons/`, `<project>/.theora/retro/cards/`, `<project>/.theora/web/`(Task 공유 웹 사본 → [[웹-읽기-도구]]), 홈의 `accounts.state`·`projects.json`·`language.json`.

## 상태 쓰기

- Task 상태·attempt·사유·commit은 `ApplyTransition`(`core/store/tasks.go`)이 writer 잠금 아래 `graph.Transition`을 재검증해 한 번에 쓴다. 다른 컴포넌트가 `tasks`를 직접 고치지 않는다([[Task-생명주기]]).
- 실행 선택(`execution_selected`, `command_generation`)은 `core/store/execution.go`가 generation 비교로 쓴다.
- 시작 전이(ready·paused→running)는 `StartTransition`(`core/store/task_claims.go`)이 쓴다. 한 트랜잭션에서 `checkTransition`과 다른 running Task와의 경로 겹침 검사를 함께 하고 겹치면 `ErrTouchesHeld`로 아무것도 쓰지 않는다. 점유 쓰기(`ClaimPaths`)와 같은 SQLite 쓰기 직렬화 위에서 서로를 본다. `writeTaskTransition`은 Task가 done이거나 닫힐 때 그 Task의 점유를 같은 트랜잭션에서 지운다.
- Goal 등록은 한 트랜잭션이다(`AddGoal`). 갱신은 바뀐 부분만 받으며 done Task·Goal review 시작 뒤 설계·cycle을 거부한다(`goal_update.go`, `goal_update_drop.go`).
- 위키 요청은 `RequestWiki`/`ConsumeWiki`/`FailWiki`/`PendingWiki`(`core/store/wiki.go`)로 `goals`의 두 열을 갱신한다 → [[위키-파이프라인]].
- 사용량·시각은 RFC3339 UTC 문자열이다.

## 성능 예산

`Open`은 schema 적용과 버전 확인뿐이다. 화면 하나에 필요한 열·행만 읽고(한 Task를 보려고 모든 run의 events를 읽지 않는다), Goal·Task 목록 읽기는 `spec`·`design`·`brief`·`allowed`·`checks` 같은 정의를 싣지 않는다(정의는 `Goal(id)`·`Task(ref)`·`TaskSpecs`로 읽는다 → [[목록-읽기-경계]]), events insert에는 JSON 파싱 trigger나 JSON 부분 인덱스를 두지 않는다. 모델 요청 기록은 직전 요청과의 차이만 저장한다(`docs/core/DESIGN.md` §16).
