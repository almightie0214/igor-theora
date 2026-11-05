---
description: Theora 프로젝트 위키의 진입점. 개요, 코드 지도, 실행·저장·Git·역할·콘솔·위키 분야별 페이지로 가는 목차
---

# Theora 위키 목차

Theora는 Git 저장소의 변경 작업을 구현부터 검사·독립 리뷰·재작업·통합 브랜치 반영까지 계속 진행시키는 로컬 실행기다. 이 위키는 현재 코드와 설계의 결과·이유를 연결해 둔다. 위키는 코드보다 늦을 수 있으니 서로 다르면 코드가 맞다. 설계 정본은 `docs/core/DESIGN.md`다. Goal별 설계 문서 `docs/design/<goal>.md`는 저장소에서 지워졌으므로 페이지가 인용하는 그 경로는 git 이력에서 읽는 이름이고, 각 페이지가 설계의 결과와 이유를 현재 코드 기준으로 적는다.

## 처음 읽는다면

1. [[project-overview]] — 무엇을 하는 도구이고 Goal에서 병합까지 어떻게 흐르는가
2. [[repo-map]] — 폴더와 core 패키지 책임, import 방향
3. [[task-lifecycle]] — Task 상태, attempt의 prepare→merge, 실패 분류

## 실행과 프로세스

- [[task-lifecycle]] — 상태 전이(blocked는 Close뿐), 단계(capture → review[후보 전용 검사 포함] → gate → merge), 재시작 재개(`resumeEntry`: capture부터 다시), 스케줄러와 빈자리 배정(선점 없음), wake의 일괄 그래프 읽기
- [[fresh-attempt]] — 소진 실패를 `graph.ChooseFailure`가 횟수로 고르는 재시도(다음 모델·새 대화·새 worktree) 뒤 분할, 적용·`failure_choice` 알림, 재시작 때의 이어가기와 분할 뒤 새 prepare, reopen
- [[engine-process]] — 감독 부모/엔진 자식/UI, 초기화 순서와 실패 중단, wake, Goal 완료 때의 일괄 재빌드 판정(같은 head 반복 시 Git 0회)과 상한 없는 안전 교체 대기, 부모의 후보 바이너리 수용과 복귀·수정 Goal 없음, 지워진 실행 바이너리 revision 게이트, 설정 판본
- [[exec-control-selection]] — 실행 제어가 저장된 실행 선택 하나인 이유와 구조, 콘솔 row의 실행 상태(엔진이 살아 있고 `running`이면 병합 직후도 진행 중), 지워진 계약·mode·긴급종료, 냉기동, 엔진 준비를 `run.state` 변경 신호로 기다리는 대기, DB 판본 호환 규칙, 비교 Goal 시작·종료
- [[task-batch-execution]] — 상태별 보드 헤더의 일괄 시작·정지가 프로젝트당 `scope:tasks` 한 요청·한 transaction인 구조, Open의 native optimize, 알림 조회의 후보 먼저 고르기
- [[implementer-commands]] — 구현 명령의 허용 목록·승인 제거, 고정 거부 정책, 구현자 `go test`는 `-run` 하나의 좁은 형태만 허용하는 정책, POSIX 파일 명령(grep·cat·ls·bash 등)을 파일 도구로 안내하는 `run` 사전 응답, 무출력 한도(`tools.run_idle_timeout`), 좁힌 환경, 제거된 Task 명령 승인과 남은 비서 승인
- [[task-git-state]] — 재시작으로 열린 attempt의 Task worktree를 `resumeTree`가 한 번 판정하는 규칙(salvage 뒤 교체), `gitops.TaskState`·`Registration`, salvage 파일, 지워진 Git 의도 저널과 물려받기
- [[roles-and-agent-loop]] — 여섯 설정 역할(필수는 구현자·검토자 둘)과 advisor·cause·designer, 없어진 보고자·조율자(이력 분기 없음), 계약 조립과 Theora 저장소 규칙(`theora.md`)의 `go.mod` module 판정, 모델 루프와 증분 요청 기록(`Keep`/`Append`), `search` 도구의 worktree 기준 파일 목록, 캐시 유지 Refresh가 나가는 세 군데와 비용 상한
- [[implementation-decisions]] — 구현자의 비종료 `record_decision`과 결정 파일, 경로 승인 대신 범위 검토, 지워진 현재 실행 revision 관측
- [[agent-assets]] — 구현자 도구·스킬 후보의 격리 저장·제한된 읽기·실행, 별도 사본 없는 manifest 고정(저장 디렉터리를 검토가 직접 읽음), done 뒤 홈 게시, 관련성 기반 스킬 선택
- [[gate-and-quality-rules]] — gate·구조와 테스트 계약, 명령 테스트의 기한·정리, 대역의 `FailNow` 금지, 엔진 가짜 시계와 정책 검사 도구체인
- [[engine-test-stall]] — 엔진 fixture 테스트가 `synctest` bubble 안에서 마감 없이 돌고 막힘은 deadlock·반복은 wake+provider 활동 수 상한(1000)으로 끊는 구조, `Deps.Listen`/`DialContext` 주입점과 65536 이상 포트의 메모리 네트워크, 하지 않은 것
- [[gate-reuse-and-task-checks]] — round 순서 capture→review→gate→merge, review 단계에서 reviewer 전에 도는 후보 전용 검사(Task checks·2a 쌍)의 실패 경로·증거 연결(리뷰 결과·심판·advisor), 이전 round 통과 패키지 재사용 조건, gate의 `-count=1` 제거 영향, engine↔gitops 테스트 소유권, 재발 방지 검사
- [[gitops-test-structure]] — `core/gitops` 테스트의 TestMain 환경 격리(`testRootDir`)·한 번 만든 기준 저장소 복사(`baselineRepository`)·저장소 소유 단위 `t.Parallel`, 직렬로 남는 환경 검사, 저장소 없이 검사하는 URL 판단, checkout 밖 빈 폴더로 하는 저장소 없음 검사(`InspectProject`)
- [[worktree-build-cache]] — worktree 경로가 달라도 Go 컴파일 캐시를 공유하는 `gate.Environment`의 `GOFLAGS=-trimpath` 기본값, 자동 재빌드에만 있는 링크 시점 `BuildSourceRoot`, 지워진 `config.GoBuildArgs`와 `agent → config` 의존
- [[compare-ab]] — arm별 모델·리뷰어·도구·계약 비교와 심판

## 저장과 외부 연결

- [[storage-sqlite]] — 프로젝트 DB와 홈 DB, wake 일괄 읽기(`Graph`·`TaskSelections`), `schema.sql` 정본과 `user_version` 확인 `Open`(보충 코드 없음), 표 그룹, `chat_marks` 단일 표식 표(전달 알림 출처 포함), 지워진 입력 활성화 표식, 읽기 전용 연결과 변경 알림, `Events(kinds…)`·`ScreenRuns(ids, after)`가 쓰는 종류·행만 읽는 규칙
- [[usage-table]] — 모델 호출·판정 호출 하나가 `usage` 행 하나인 표: 열 의미, `AppendEvent`/`AddJudgeCall` 쓰기, 읽는 곳과 인덱스, 지워진 사용량 저장소, 판정기 월 상한의 프로젝트 합산
- [[domain-tables]] — 결정·advisor 질문·요청·사람 질문·Task 입력·답 대기·실패 판단이 events note 대신 각자의 표인 구조, 쓰는 곳과 읽는 곳, 아직 note로 남은 것
- [[human-question-scope]] — 사람 질문·답 대기·입력 연결이 대상 Task의 실행 계보만 읽는 Store 구조(`scopedRunsSQL`·`runTaskSQL`), `human_questions` 표 위의 소비자, plan 검증 소유와 확인하지 못한 것
- [[push-notifications]] — Telegram을 대신한 기기별 PWA Web Push: 본문 없는 빈 신호와 사건 키 집합(journal·위치 없음), UI 단일 감시(타이머 없음)와 기기별 발신, 구독·만료·취소 경계, 일반 알림만 보이는 서비스 worker, 확인하지 못한 것
- [[git-and-publishing]] — Git 실행 보호, upstream 게시, 로컬 bare origin, 위키 commit과 Tick 밖 Goal issue 사본 job·hosting 판정
- [[providers-and-accounts]] — provider와 계정, 거부된 구독 계정의 같은 key 다시 로그인(`rejected`는 자격 판에 묶임), Token Harbor(status 기반 멈춤 분류·확인 헤더), Codex API 공용 포털 잔액·조직 확인과 화면을 볼 때만 하는 한도·프로필 외부 조회, Responses 캐시 식별자, Hive Chat Completions 요청 본문과 도구 인자 JSON 객체 보장, 계정 선택, 자격 거절(`rejected`·인증 대기)과 요청 거부(`internal_error`)의 구분, 실패·대기
- [[judge-service]] — 판정 방식과 기능별 제한, `usage` 판정 행, PC Jev 월 상한(프로젝트 합산)·90% 경고·설정 저장 경계
- [[file-replacement]] — `core/fileio`가 파일 교체·한 번 게시·이름 바꾸기·교체 대상 읽기를 Windows 일시 거부(접근 거부·공유 위반)에 견디는 유한 재시도(최대 9회, 대기 합 1.91초)로 모은 구조, 호출부, 임시 파일 정리 결과 규칙, 의존 경계
- [[config-and-home]] — 홈과 프로젝트 `.theora`, 설정 병합과 기본값, 모르는 키를 거부하는 로드 오류, 역할 상속(reviewer 부모)와 지워진 역할 키, 언어
- [[first-run-and-hosting]] — 처음 사용자의 Git·계정·브랜치 안내와 gh 기본 경로, `not_github` 등 hosting 꺼진 이유
- [[mcp-and-landing-check]] — MCP 연결 범위, 이미지 증거, 착륙 확인(결과는 기록만 남기고 받은편지함·푸시·수정 Goal은 없음)

## 화면과 대화

- [[usage-analysis]] — `usage` 표 기반 응답별 사용량·두 캐시 지표, 계정 한도 이력, 필터·그래프와 해석 경계
- [[console-ui]] — 서버 경계, 번들·갱신 경로, 공통 로그의 머리·본문 폭과 스크롤, JSON 읽기 오류 출처, 엔진 상태·재시작 토스트, 아이콘
- [[screen-demand-read]] — 목록 행에서 `spec`·`touches` 분리, 보드 본문 검색을 `/api/project-search` 키 조회로 바꾼 구조(`27-board-search.js`), 공유 출처 읽기의 증분 범위(이벤트 커서, `ScreenRuns(ids, after)`의 run 헤더)·취소·합류, `events`·`usage`만 바뀌면 보드를 재사용하는 `screenReuseBoard`, 숨은 탭에서 SSE를 끊고 다시 연결하는 규칙, 표별 패널 재조회(`panelTables`)와 브라우저 읽기 합류, 설계 대화의 같은 내용 쓰기 생략(`put`), SSE 고정 5초 송신 제한 제거와 요청 수명 취소
- [[decision-view]] — 결정의 명시 원천·응답·질문 연결, 읽기 전용 API와 콘솔 목록·상세 왕복
- [[console-asset-package]] — 콘솔 화면 자산이 `cmd/theora/console` Go 패키지인 이유와 조립 함수, Go 값이 필요 없는 화면 JS 시나리오의 동시 실행 자리와 `cmd/theora`에 남은 것, git 재검사 정리, 고정 대기 주입점, `cmd/affected` 선택 규칙
- [[console-route-contract]] — HTTP 경로가 기능 파일의 `consoleRoute` 선언 하나로 정해지는 구조, `consoleRoutes()` 합성·중복 검사, 요청 처리 순서, 새 endpoint를 더할 자리
- [[console-board-and-detail]] — 다시 시작 동작, Goal별 보드의 네 칸 머리와 ID 묶음 정렬(세 상태), 동작 열·여백, 상세 머리, 우선순위 패널과 상세의 자리, 드래그 손잡이
- [[console-done-history]] — 작업 이력의 Goal 완료 표시(미완료 완료 수/전체 수, 완료 뒤 시각), 상태·시각 한 SELECT 읽기, Goal별·Task별 열 구성
- [[console-chat-thread]] — 말풍선 본문, 내용 기반 최대 85% 폭, 내 글의 첨부→본문→메타 한 말풍선 배치(사진 행·파일 행), 하단 시각 왼쪽 본문 복사 버튼(원문 선택·실패 알림·재그리기 포커스), 본문–메타 0·아래 padding 4px, 회전 아이콘 슬롯, 결정·승인 카드의 작성 프레임 폭, 답 속 표 줄바꿈, 답 위 작업 기록 줄, 시각 줄 보내기 아이콘, 대기 글 버튼·상태 아이콘, 요청별 보내기 기록, 두 줄 목록 행
- [[console-chat-composer]] — PC·비PC 공통 textarea와 중단된 편집 표면의 회수, PC 한 상자 입력부의 한 줄/본문+조작 줄 두 상태(`data-writing`)·작성 프레임·포커스 강조 예외, 프로젝트 선택기 수명, 선 아이콘 보내기/중지와 전송 자리 도넛 게이지, 입력창 위 공통 하단의 280/288 모델 설정과 오른쪽 목록(공급자 머리 띠), 모드 전환 포커스, 비PC 모델 버튼·휴대폰 패널, 스크롤 유지 규칙
- [[console-account-add]] — 계정 추가 dialog의 공급자별 구독/API 한 줄 선택과 API 키 단계(뒤로·보기·단일 제출·IME·필드 오류·출발 dialog 귀속), 계정 행의 다시 로그인 버튼·거부 사유 펼침·`seq` 기반 완료 판정
- [[console-mouse-gestures]] — PC 우클릭 그리기 편집, 열 기능과 실행 예고, 공통 인식기·입력 취소, 앱·브라우저별 로컬 저장과 새로고침 이탈 보호
- [[console-pull-refresh]] — 휴대폰 본문 맨 위 당김→현재 URL `location.reload()` 한 번, Touch Events 입력 제어기(88px·취소 조건), 언어 변경과 공유하는 `leavePage` 이탈 보호, 대화 미저장 작성값 소유(`storeCompose`·`releaseCompose`·`chatIdle`), 표시
- [[console-photo-viewer]] — 보낸·작성 중·전송 기록 사진을 화면 안 dialog로 여는 뷰어, 사진 집합 소유권, 확대·핀치·전체화면, 닫기와 정리 경계
- [[deps-graph-width]] — deps 그래프의 `width:` 줄(초안 저장·설계 검토 packet·`goal add`), 불필요한 선행을 가리는 계약 기준과 다섯째 검토 질문, `goal update`의 `drop_deps`와 같은 id 초안 등록의 deps 규칙
- [[design-chat]] — 설계 대화, 초안·리뷰·등록, 대기열·끼어들기·중지, 목록 미리보기, 일반 정책으로 돌아간 옛 넘김 대화와 비서 이름
- [[related-goals-context]] — Goal 카드의 `related_goals`(문맥이지 deps 아님)의 저장·검증·생략/`[]` 의미와 설계자·설계 검토 packet의 공용 조립(`designGoalContext`), 후보 선택 경계
- [[task-question-chat]] — 비종료 질문·답 대기와 공통 입력, 제거된 종료형 경로, 이력 판독과 받은편지함·회고 집계
- [[chat-standby]] — 채팅 시작·정지·수거를 관리 Tick과 분리한 채팅 루프(`chatMu`·`chatWake`), Task admission과의 분리, 대화별 실패 대기 `chatWait`(자격 거절만 자격 변경까지 대기, 요청 거부·반복 incomplete는 대기 없이 턴 종료), 호스트 Wake 직접 전달, 종료·교체 경계
- [[screen-terms]] — 사람에게 보이는 글의 역할 이름(화면 역할명)·"대화" 용어 규칙, 활동어 "검토"(설계 검토·Goal 최종 검토), 적용 경계와 원문으로 남는 저장 글, agent `# Language` 용어 줄

## 지식 체계와 기록

- [[project-wiki]] — 형식 규약, 사서 역할, Goal 열의 요청·실패 상태, 제출 검사, 백그라운드 게시와 `wikiIdle`, 사람 페이지 경계
- [[operator-guides]] — README·운영 브리프(다섯 절)·AGENTS.md가 맡는 일의 분리, 사람이 하는 일과 엔진이 하는 일의 구별, 현행 참조와 문구 고정 테스트 결정
- [[feature-owned-files]] — 독립 기능의 수정이 기능 소유 파일에서 끝나도록 agent·engine 선언과 콘솔 행 구성·쓰기 실행기를 나눈 결과, 하지 않은 것, 대기 감소 확인 범위
- [[review-lessons]] — 리뷰 지적에서 얻은 깨진 가정과 현재 지켜야 할 경계
- [[recent-goals]] — 최근 Goal들의 결과와 확인한 코드 위치

## 저장소 안 다른 문서

- 규칙 정본 `docs/core/DESIGN.md`(장 분할 `docs/core/design/`), 테스트 계약 `docs/core/TESTS.md`, 구조 정책 `docs/code-structure-policy.md`
- UI 기준 `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`
- 운영 절차 `docs/core/OPERATOR-BRIEF.md`, 리뷰 절차 `docs/core/REVIEW-PROTOCOL.md`, 구현 절차 `docs/core/IMPLEMENTER-BRIEF.md`
- 사용법 `README.md`, 벤치마크 준비 `benchmarks/swebench/README.md`, 옛 코어 참고 `docs/legacy.md`

사람이 직접 쓰는 페이지는 `docs/wiki/human/` 아래에 두며 현재 이 위키에는 없다.
