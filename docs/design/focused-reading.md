# 작업 수명과 비교 조회의 책임을 정리한다 (focused-reading)

엔진의 백그라운드 작업 수명과 콘솔의 비교 조회를 책임별로 모아, 기존 동작을 유지하면서 읽고 수정해야 할 범위와 반복 조회를 줄인다.

## 0. 결과

- 요청: 구조 검토 카드 두 건(`cmd_theora_lines` 10,248줄·10,000 단계·T-408, `core/engine` 12,070줄·12,000 단계·T-375)을 함께 검토한다. 숫자는 전달받은 착륙 당시 값이며 현재 tree의 재측정값이 아니다.
- 사용자 결정: 장애 대응이 아닌 예방적 정리다. 안정성과 수정·검증 효율을 우선하며, 큰 파일과 흩어진 책임 때문에 `read_file`로 여러 곳을 읽는 부담도 낮춘다. 줄 수에 맞춘 억지 분할은 하지 않는다. 실행 효율은 확인된 중복 작업 제거로 한정한다. 결과·확인 기준 제시 후 2026-10-14 초안 작성을 승인받았다.
- 관측 가능한 결과: `cmd/theora`와 `core/engine`에서 선정한 정리 대상은 기존 사용자 동작과 저장 결과를 유지하면서, 한 책임의 정상·실패 흐름을 좁고 명확한 코드 범위에서 읽고 수정할 수 있게 한다.
- 이번 범위: 엔진의 기존 일곱 백그라운드 작업의 기계적 시작·완료 전달·수집·종료 대기, 비교의 순수 집계·상세·목록 조회다. 목록은 상세 보고서와 원 Task 표시를 만들지 않고 요청마다 장부를 한 번만 읽는다.
- 확인: 정상·오류·취소·동시 실행·reset의 영속 상태 회귀, 완료 결과 한 번 수집과 오류 순서, 비교 JSON 동등성과 장부 호출 수, 대표 질문별 전후 읽기 범위를 검사한다. 줄 수는 보조 증거이며 책임의 국소성이 판정 기준이다.
- 근거는 main `307ae6fc2594`까지의 코드 읽기다. 테스트·gate·성능 측정은 실행하지 않았다. 속도·토큰 절감과 전체 파일의 구조 개선을 달성했다고 주장하지 않는다.

## 1. 부족한 것

1-1. **공유 작업 수명의 소유권과 수집 규칙이 흩어져 있다.** `maestroJob`은 `core/engine/maestro.go:19-25`에 있지만 일곱 작업이 공유한다(`core/engine/types.go:196-205`). 같은 비차단 수집이 반복된다(`core/engine/brief.go:68-78`, `designer.go:75-85`, `retro.go:149-159`, `maestro.go:188-198`, `curator.go:170-180`, `goal_review.go:182-192`). cardSync 수집은 scheduler 안에 있다(`core/engine/scheduler.go:258-287`). 기존 전체 취소→잠금 해제→대기→마지막 tick과 채널 결과 유지 규칙은 재사용한다(`core/engine/scheduler.go:351-409`).

1-2. **시작 규칙이 일곱 번 적혀 있다.** 취소 context·완료 채널·슬롯·goroutine·결과 전송·wake가 반복된다(`core/engine/brief.go:57-64`, `designer.go:64-71`, `retro.go:91-95`, `maestro.go:161-168`, `curator.go:68-75`, `goal_review.go:105-112`, `retro_cards.go:108-111`). 하지만 설계 턴 연결 실패의 run 종료(`core/engine/designer_stop.go:38-49`), 회고 trigger 기록과 요청 소비(`core/engine/retro.go:76-89`), 브리핑 실패 종류별 요청 처리(`core/engine/brief.go:96-119`)는 역할 정책으로 남겨야 한다.

1-3. **비교 파일에 다른 변경 이유가 섞여 있다.** `cmd/theora/console_compare.go`는 API 분기(:26-42), 목록(:44-65), 순수 요약·룰(:68-143), 상세·원 Task 표시(:145-262), 후보 검색(:265-328), 등록(:330-391)을 함께 가진다. 도구가 보인 391개 물리 행은 하드 상한 위반의 증거가 아니다. 분리 근거는 집계 변경을 읽을 때 DB·등록·후보 검색까지 따라가는 책임 혼합이다. Task 메타·arm·상태·쌍 집계는 순수 읽기 모델로 재사용할 수 있다(:185-232).

1-4. **목록이 상세를 만들며 장부를 반복 조회한다.** 목록은 Goal마다 상세 함수를 호출한다(`cmd/theora/console_compare.go:44-62`). 상세는 장부를 읽고 Goal만 거른다(:145-162). 목록에 없는 원 Task 제목·번호도 조회한다(:203-210,235-253). 장부는 전체 비예약 Task/run을 읽는 read-only transaction이고 끝에 실행 시작 시각으로 기간을 거른다(`core/store/attempt_ledger.go:75-108,112-143`). 반복 호출을 줄일 근거는 있으나 실행 시간·SQL 횟수의 측정값은 없다. 실행 분할·finished·토큰 계산은 기존 장부를 재사용한다.

1-5. **값 회귀 검사는 있으나 책임 경계·중복 작업 검사가 부족하다.** 비교 테스트는 목록 값·정렬과 상세의 실행·요약·404를 확인한다(`cmd/theora/console_compare_test.go:146-235`). 엔진에는 설계 취소의 비간섭·DB 상태(`core/engine/designer_stop_test.go:25-85`), 브리핑 답·실패·reset(`core/engine/brief_test.go:181-268`), Maestro 종료의 run·Task·worktree 검사(`core/engine/maestro_admission_test.go:142-170`)가 있다. 유지할 검사이며 실행했다고 주장하지 않는다. 공유 수명 배선·장부 호출 수·읽기 범위 전후 증거가 추가로 필요하다.

## 2. 엔진 작업 수명을 한곳에 둔다

### 2.1 소유권·수집·종료 대기

- 같은 패키지의 `background_jobs.go`에 `maestroJob`을 내부 타입 `backgroundJob`으로 옮겨 이름을 바꾼다. 필드·mutex 의미와 Engine의 일곱 포인터 슬롯은 유지한다. 새 registry·슬롯·상태 저장소는 없다.
- `collectBackground(slot **backgroundJob) error`는 nil/진행 중이면 슬롯을 유지하고 nil을 반환한다. 완료 채널에서 받으면 성공·오류 모두 슬롯을 nil로 만든 후 받은 오류를 그대로 반환한다. 한 번만 소비하고 채널은 닫지 않는다.
- 여섯 역할별 collect는 제거하고 forwarding 함수로 남기지 않는다. `collectCompleted`는 attempt 수집 뒤 brief → designer → cardSync → retro → maestro → goalReview → curator 순으로 공유 함수를 부른다. 첫 오류에서 중단하며 뒤 슬롯은 그대로 둔다.
- `waitReads`는 `waitBackground`로 이름을 바꿔 같은 파일로 옮긴다. nil 건너뛰기, 받은 완료 값을 채널에 되돌리기, 기존 deadline 오류를 유지한다. 기다림이 슬롯 해제나 오류 소비가 되어서는 안 된다.
- `scheduler.stop`의 전체 cancel→`e.mu` 해제→build/attempt/백그라운드 대기→마지막 tick, 기존 Clock의 30초 timeout과 오류 결합은 그대로다. 재빌드 `waitingRuns`의 대상·잠금도 타입 이름만 맞춘다.
- Tick이 `e.mu` 아래 슬롯 생성·수집을 소유한다(`core/engine/scheduler.go:16-34`). goroutine은 슬롯을 지우거나 작업을 새로 시작하지 않는다. 설계 턴만 취소하는 `stopDesigner`도 그대로다.

### 2.2 시작·완료 전달

- `Engine.startBackground(ctx context.Context, slot **backgroundJob, j *backgroundJob, work func(context.Context) error)`를 같은 파일에 둔다. 기존 일곱 시작 지점 전용 내부 함수다. j는 실행 전 메타 객체이며 mutex를 값으로 복사하지 않는다.
- 호출자가 기존 admission·run 생성·턴 연결·trigger 기록을 마친 뒤 부른다. 빈 슬롯이라는 기존 시작 조건이 전제다. 함수에 별도 admission·재시도·오류 무시를 넣지 않는다.
- 자식 취소 context와 버퍼 1인 완료 채널을 만들고 메타와 슬롯을 모두 지정한 뒤 goroutine을 시작한다. 기존 `defer cancel()` → `j.done <- work(workCtx)` → `e.Wake()`를 유지한다. 즉시 끝나도 슬롯과 식별자는 이미 있어야 한다.
- 각 호출부는 `runBrief`, `runDesigner`, `runRetro`, `runMaestroMode`, `runCurator`, `runGoalReview`, `syncCards`를 전달한다. designer의 chatID·turnID, 각 runID, cardSync의 runID 0을 유지한다. spec/settings/batch는 기존처럼 goroutine 전에 만든 snapshot을 전달한다.
- 실패 분류·인증 정지·DB 기록·run 종료·worktree 정리·카드 발행은 각 역할 실행 함수에 남긴다. 시작 전 실패는 기존 호출자가 정리/반환하며 공유 함수는 실행 오류를 변환하지 않는다. 개별 취소는 다른 작업을 끊지 않는다.
- 보통 attempt의 `job`과 build의 `buildJob`은 다른 결과·전이를 가지므로 합치지 않는다. 동시 작업 수와 goroutine 수는 늘지 않는다.

## 3. 비교의 집계와 조회를 나눈다

### 3.1 순수 읽기 모델과 상세 보고서

- 같은 `cmd/theora` 패키지 안에서 나눈다. `console_compare.go`에는 경로 분기·후보 검색·등록을 남긴다. `compare_projection.go`에는 기존 `compareSummary`, `compareNumber`, `compareSummaries`, `compareRule`과 Task 메타의 순수 집계를 둔다. `console_compare_report.go`에는 상세 조회·원 Task 표시를 둔다. 원 구현은 이동 후 삭제한다.
- `indexCompareTasks([]graph.Task)`는 내부 `compareTaskIndex`를 반환한다. 내용은 이름순 arm 정보, 상태별 수, 번호순 pair 그룹(원 source와 Task·디코드한 메타)이다. ready는 pending으로 세고 메타 없는 Task도 전체 상태 수에 포함한다. 반복 arm은 기존 순회의 마지막 정보, 같은 pair의 source는 첫 값을 쓴다. 등록 검증을 복제하지 않는다.
- 잘못된 메타 JSON은 오류다. 기존 상세가 source를 해석하던 것과 같은 pair별 source에 대해 `taskReference` 문법 검사를 공유 집계에서 한다. 새 필수 필드·범위 검증은 추가하지 않는다. 순수 집계는 store·HTTP·시간 조회를 호출하지 않는다.
- 상세의 Goal·생성 시각·Tasks·기간 장부 조회, 현재 attempt의 마지막 Execution 선택은 유지한다. 공유 index로 arm·상태·pair를 구성하고 원 Task 제목·번호 조회와 `compareCell`은 상세에서만 수행한다. 원 Task 없음은 id 표시, 다른 조회 오류는 기존 반환이다. 요약은 끝난 실행 전체, pair 칸은 현재 실행이라는 계약을 유지한다.
- JSON 필드·null/빈 배열·정렬·rounding·룰·404를 바꾸지 않는다. 후보 검색·등록·화면은 수정하지 않는다.

### 3.2 목록 전용 조회

- `consoleCompareList`를 `console_compare_list.go`로 옮기고 상세 호출을 없앤다. 같은 파일의 비공개 소비자 인터페이스 `compareListReader`는 기존 store와 같은 `Goals`, `GoalCreatedAt`, `Tasks`, `AttemptLedger` 네 메서드만 가진다. production은 기존 `*store.Store`를 사용한다. 이 좁은 경계는 실제 store를 감싼 테스트에서 호출 수·오류를 관측하기 위해 필요하며 새 DB 구현·공개 API가 아니다.
- 흐름: Goals → 기존 접두사로 비교 Goal 선택 → 각 생성 시각·Tasks·index → 가장 이른 생성 시각부터 기존 요청 now까지 장부 한 번 → Goal별 목록 구성 → 생성 시각 내림차순 stable 정렬. 비교가 없으면 `compares: []`, 장부 호출 0번이다.
- 장부를 Goal별로 한 번 묶고 각 Goal의 `created_at <= FirstRun <= now`인 행만 요약에 넣는다. 전체 최소 시각만으로 개별 하한을 대체하지 않는다. 생성 시각이 now보다 뒤면 기존 기간 오류 의미를 유지한다. 다른 Goal 행은 섞지 않으며 finished·실행 분할은 장부 값 그대로다.
- 목록은 index의 arm·상태·pair 수와 기존 요약의 arm/n/passed만 사용한다. 상세 pair 셀·룰·원 Task 제목/번호를 만들거나 조회하지 않는다. 상세의 장식용 조회 실패를 목록에도 일부러 유발하지 않는다. 잘못된 메타/source 문법과 실제 수행한 조회의 실패는 숨기지 않는다.
- 어느 조회든 실패하거나 context가 취소되면 부분 목록을 성공으로 내보내지 않는다. 요청당 장부는 최대 한 번, 재시도는 없다. 기존 API 오류 코드 변환을 사용한다.
- now와 장부는 요청 안에서만 공유한다. 요청 사이 캐시가 없고 다음 요청은 최신 상태를 읽는다. 현재 Goals·Tasks·장부 전체를 묶는 snapshot 계약은 없으므로 새 transaction/잠금이나 완전한 동시 snapshot을 약속하지 않는다.

## 4. 검증과 정본 연결

### 4.1 행동 검사

- 엔진 단위: nil/진행/완료/오류 슬롯, 수집 순서와 한 번 소비, 대기 후 결과 유지, 취소된 대기, 즉시 완료의 슬롯·메타 공개 순서, 성공·실패·취소의 결과와 wake를 채널 handshake와 가짜 Clock으로 검사한다. sleep에 의존하지 않는다.
- AST로 기존 일곱 시작 함수가 공유 시작 경계를 사용하고 자체 goroutine/완료 채널 생성이 남지 않았는지 검사한다. attempt/build는 제외한다. 이 검사는 아래 영속 상태 회귀를 대신하지 않는다.
- 유지할 회귀: `TestDesignTurnCancel`(설계만 중단·다른 작업 running·run interrupted·정리), `TestDesignRunsClosedAtStart`(이전 run interrupted·새 답과 연결), `TestBriefRunReplyAnswers`·`TestBriefRunFailureWritesError`·`TestBriefRunsClosedAtStart`(답·run id·실패/미완료·reset), `TestMaestroShutdown`(run interrupted·Task blocked·worktree 없음), `TestRetroWritesCardFiles`(카드 파일·재시작 중복 방지), `TestRetroSyncDoesNotBlockTick`(gh 대기 중 tick·종료 취소), `TestCuratorResetClosesDoneTaskRun` 및 기존 Goal review 테스트. 단언을 완화하거나 삭제하지 않는다.
- 비교는 기존 `TestConsoleCompareList`·`TestConsoleCompareReport`를 유지한다. 순수 집계에는 빈 값·ready·진행/끝난 실행·복수 arm/pair·잘못된 JSON/source를 넣는다. 실제 임시 SQLite store를 감싼 reader로 비교 0/1/여러 개에 장부 호출 0/1/1과 상세/원 Task 조회 없음을 확인한다. 기간 경계·조회 오류·취소·다음 요청의 최신 상태도 검사한다.
- 운영 데이터·실제 provider·네트워크는 쓰지 않는다. 새 엔진 검사는 기존 가짜 Git·scripted provider·가짜 Clock을 쓴다. 기존 실제 Git 경계 검사를 늘리지 않는다. gate와 독립 리뷰는 별도 필수 조건이다.

### 4.2 읽기 범위의 확인

Task 제출에 아래 질문별 전후 함수 목록·파일:행 구간·중복 제거한 물리 행 수를 기록한다. 이는 `read_file` 범위이며 policy logical lines와 구별한다. 변경 전도 필요한 함수 구간만 세고, 파일 전체 읽기를 가정해 개선을 부풀리지 않는다. 변하지 않는 store·agent 내부 계약은 양쪽에서 동일하게 제외하고 제외 목록을 적는다.

1. **백그라운드 완료 전달·수집을 바꾸려면 어디를 읽는가?** 기준선은 §1-1·1-2의 일곱 시작, 여섯 collect, scheduler 수집·대기, 타입 선언이다. 변경 뒤 기계적 규칙은 `background_jobs.go`, 순서는 scheduler, 역할별 차이는 시작 함수 인자로 읽혀야 한다. 역할의 DB 결과를 이해하려면 해당 실행 함수가 여전히 필요한 것은 정상이며 숨기지 않는다.
2. **비교 목록의 arm/n/passed 집계를 바꾸려면 어디를 읽는가?** 기준선은 목록에서 상세·Task 집계·source 조회·요약으로 이어지는 현재 경로다(`cmd/theora/console_compare.go:44-262`). 변경 뒤 목록과 순수 projection만으로 구성 규칙을 이해하고 상세 원 Task 표시·등록·후보 검색을 읽거나 수정할 필요가 없어야 한다.

판정은 임의 목표 줄 수가 아니다. 규칙 복제와 무관한 읽기·수정 의존이 제거되고 호출을 직접 따라갈 수 있어야 한다. 숫자가 줄어도 forwarding 연쇄나 숨은 역할 정책이 늘면 실패다. 파일 수 증가만으로 실패시키지도 않는다. 수치와 행동 검사를 함께 독립 리뷰에 제공한다.

### 4.3 정본과 기존 Goal

- DESIGN §4.5(`docs/core/design/04-execution.md`)에 이 설계 §2의 내부 수명 소유권 참조를 더한다. 상태 전이·30초 종료 상한·§4.6 reset은 그대로다.
- `docs/design/retro.md` §4-1의 현재 worker 타입은 `backgroundJob` 및 이 설계 §2 참조로 갱신한다. 과거 측정표와 끝난 Task 이력은 다시 쓰지 않는다.
- DESIGN §17.11-5(`docs/core/design/17-11-console.md`) 비교 목록에 이 설계 §3의 내부 조회 경계 참조를 더한다. 외부 JSON·화면 계약은 `compare-console` 그대로다.
- `docs/design/compare-console.md` §2-3의 마지막 목록 설명(Goal마다 장부 한 번)을 §3.2로 대체하고 집계 배치 참조를 갱신한다. 과거 Task는 유지한다. 기존 §3의 200ms 운영 목표를 이 Goal의 측정 사실이나 완료 조건으로 인용하지 않는다.
- DESIGN §2 import·패키지 방향과 §3 예산·규칙은 변경하지 않는다. 새 상한·표·패키지는 없다.
- 진행 중 `chat-input-stability`는 화면 route/composer 수명을 소유한다(`docs/design/chat-input-stability.md:28-35`). 이 Goal은 JS·설계 HTTP·store를 고치지 않는다. §17.11 문서의 touches는 겹칠 수 있지만 기능상 선행 의존은 없다.

## 5. 하지 않는 것

- 두 디렉터리의 모든 대형 파일 정리, 단계 이하로 줄 수 낮추기, 구조 카드 강제 소거.
- 새 패키지·범용 실행기·registry·역할별 정책 callback 모음, admission/reset/실패 정책 통합, attempt/build 통합.
- 스케줄 순서·동시성 한도·재빌드 대상·종료 상한·Task 전이·역할별 DB/worktree 정책 변경.
- 비교 SQL·새 인덱스·캐시·전체 snapshot transaction, 후보 검색 최적화·페이지 변경·새 UI·문구·등록 변경. 주변 집계 결함을 발견해도 범위를 몰래 넓히지 않는다.
- 설계 채팅 DOM·IME·첫 전송 및 다른 화면 JS 정리. `chat-input-stability`를 재구현하지 않는다.
- 실행하지 않은 검사 PASS와 응답 시간·토큰 절감 추정치. §1의 부족한 것은 아래 Task가 모두 담당하고 위 주변 문제는 남긴다.

## 6. Task

1. **`background-collect` — 작업 수집과 종료 대기를 한곳에 모은다** (약 260줄, 이동·호출부·테스트 포함) — §0–1·2.1·4–5. 부족한 것: 1-1, 1-5. 완료 조건 테스트: `TestBackgroundCollect`(nil/진행 슬롯 유지, 성공/오류 시 해제와 동일 오류 한 번 반환), `TestBackgroundCollectOrder`(기존 일곱 슬롯 순서, 첫 오류 뒤 미수집), `TestBackgroundWait`(nil·대기 후 결과 유지·취소 시 pending 유지와 deadline 오류). 기존 설계 취소·Maestro 종료·재빌드 대기 단언을 유지하고 §4.2의 수집·대기 전후 읽기 범위를 제출한다. 변경 허용 경로: `core/engine/background_jobs.go`, `core/engine/background_jobs_test.go`, `core/engine/types.go`, `core/engine/maestro.go`, `core/engine/brief.go`, `core/engine/designer.go`, `core/engine/retro.go`, `core/engine/curator.go`, `core/engine/goal_review.go`, `core/engine/retro_cards.go`, `core/engine/scheduler.go`, `core/engine/rebuild.go`, `core/engine/designer_test.go`, `core/engine/designer_stop_test.go`, `core/engine/maestro_trigger_test.go`, `core/engine/rebuild_boundary_test.go`, `docs/core/design/04-execution.md`, `docs/design/retro.md`. touches: `core/engine/background_jobs.go`, `core/engine/types.go`, `core/engine/maestro.go`, `core/engine/brief.go`, `core/engine/designer.go`, `core/engine/retro.go`, `core/engine/curator.go`, `core/engine/goal_review.go`, `core/engine/retro_cards.go`, `core/engine/scheduler.go`, `core/engine/rebuild.go`, `docs/core/design/04-execution.md`, `docs/design/retro.md`. deps: 없음.

   brief — 왜: 같은 완료·대기 규칙이 역할 파일마다 흩어져 수정 범위가 넓다. 무엇을: 공유 타입·한 번 수집·결과를 유지하는 종료 대기를 한 파일이 소유한다. 어떻게: 기존 슬롯·mutex·채널을 유지하고 역할별 collect를 제거하며 시작부는 타입 이름만 맞춘다.

2. **`background-start` — 작업 시작과 완료 전달을 한곳에 모은다** (약 280줄, 호출부·테스트 포함) — §0–2·4–5. 부족한 것: 1-2, 1-5. 완료 조건 테스트: `TestBackgroundStart`(즉시 완료 전 슬롯·run/turn 메타 지정, 성공/오류 한 번 전달·wake·자식 context 정리), `TestBackgroundStartCancel`(개별 취소 비간섭·취소 오류 불변), `TestBackgroundStartWiring`(일곱 시작 함수의 공유 호출과 자체 goroutine/완료 채널 제거를 AST로 확인). §4.1의 영속 상태 회귀로 답·run 연결·미완료 요청·reset·카드 파일·worktree 결과를 확인하고 §4.2의 시작부터 수집까지 읽기 범위를 제출한다. 변경 허용 경로: `core/engine/background_jobs.go`, `core/engine/background_start_test.go`, `core/engine/brief.go`, `core/engine/designer.go`, `core/engine/retro.go`, `core/engine/maestro.go`, `core/engine/curator.go`, `core/engine/goal_review.go`, `core/engine/retro_cards.go`. touches: `core/engine/background_jobs.go`, `core/engine/brief.go`, `core/engine/designer.go`, `core/engine/retro.go`, `core/engine/maestro.go`, `core/engine/curator.go`, `core/engine/goal_review.go`, `core/engine/retro_cards.go`. deps: `background-collect`.

   brief — 왜: 동일한 시작·완료 전달 규칙의 복제로 취소 경계를 읽고 수정하는 비용이 커진다. 무엇을: 기존 일곱 작업이 같은 슬롯 공개·실행·완료 전달 규칙을 사용한다. 어떻게: 앞 Task의 작업 타입에 좁은 시작 함수를 더하고 역할별 admission·DB 기록·실행 함수는 유지한다.

3. **`compare-projection` — 비교 집계와 상세 조회를 책임별로 나눈다** (약 300줄, 기존 코드 이동 포함) — §0–1·3.1·4–5; 기존 `docs/design/compare-console.md` §2-3·§4 `compare-api`. 부족한 것: 1-3, 1-5. 완료 조건 테스트: `TestCompareProjection`(빈 배열·상태 수, ready→pending, arm/pair 정렬·중복 메타 선택, 미완료 제외·끝난 실패 포함·null/반올림, 잘못된 JSON/source 오류). 기존 `TestConsoleCompareList`·`TestConsoleCompareReport`로 값·현재 실행·원 Task 표시·404를 유지한다. 목록 호출 수 개선은 다음 Task다. 변경 허용 경로: `cmd/theora/console_compare.go`, `cmd/theora/compare_projection.go`, `cmd/theora/console_compare_report.go`, `cmd/theora/compare_projection_test.go`. touches: `cmd/theora/console_compare.go`, `cmd/theora/compare_projection.go`, `cmd/theora/console_compare_report.go`. deps: 없음.

   brief — 왜: 집계와 상세 조회·등록이 섞여 무관한 책임까지 읽어야 한다. 무엇을: 순수 Task index·요약과 상세 조회의 소유 파일을 나누고 집계 규칙을 하나로 둔다. 어떻게: 기존 함수를 이동하고 재사용할 순수 index를 만들며 상세의 원 Task 조회는 유지한다.

4. **`compare-list` — 비교 목록을 한 번의 장부 조회로 만든다** (약 290줄, 조회·테스트·문서 포함) — §0–1·3–5; 기존 `docs/design/compare-console.md` §2-1·2-3·§4 `compare-api`. 부족한 것: 1-4, 1-5. 완료 조건 테스트: `TestCompareListSingleLedger`(임시 store를 감싼 reader로 비교 0/1/여러 개의 장부 0/1/1회·최소 시각·동일 now·상세/원 Task 조회 없음), `TestCompareListValues`(모든 기존 필드·정렬·빈 배열과 상세 요약 투영이 고정 기대값과 일치), `TestCompareListWindow`(Goal별 생성 전 행·다른 Goal·미완료 제외, 양끝 포함·미래 생성 오류), `TestCompareListErrors`(네 조회 오류·context 취소에 부분 성공·재시도 없음), `TestCompareListRefresh`(실제 Task/run 변경이 다음 요청에 반영됨). 기존 보고서·등록·후보 검사를 유지한다. §4.2 읽기 범위·호출 수를 제출하고 §4.3 비교 정본 참조를 갱신한다. 변경 허용 경로: `cmd/theora/console_compare.go`, `cmd/theora/console_compare_list.go`, `cmd/theora/console_compare_list_test.go`, `docs/core/design/17-11-console.md`, `docs/design/compare-console.md`. touches: `cmd/theora/console_compare.go`, `cmd/theora/console_compare_list.go`, `docs/core/design/17-11-console.md`, `docs/design/compare-console.md`. deps: `compare-projection`.

   brief — 왜: 목록이 상세를 만들며 장부와 원 Task 표시를 반복 조회한다. 무엇을: 목록에 필요한 값만 한 번 읽은 장부에서 만들고 최신 상태·오류 계약을 유지한다. 어떻게: 기존 store의 네 읽기 메서드와 앞 Task의 순수 index·요약을 사용하고 상세 호출·요청 간 캐시를 두지 않는다.
