# 로그 응답 행에 직전 입력 재사용률을 보인다 (cache-reuse)

## 0. 결과

**원래 요청 (사용자, 2026-10-22)**
- T-826 리뷰 run 로그 캡처를 보고: "캐시 히트가 왜 저러지?"
- 설명을 듣고: "헷갈리니까 둘을 구분했으면 좋겠는데, 내 관점에서 '캐시가 전체 입력 중 몇%이다.' 보다는 '기존 캐시를 얼마만큼 잘 재활용했다.' 가 더 궁금하기도 하고, 더 의미가 있을것 같아."

**계기 (직접 잰 관찰, 2026-10-22 T-826 리뷰 run 캡처)**
- 로그 모델 응답 행의 `(캐시 N%)`는 `CachedInput / Input`이다(`cmd/theora/console_log_summary.go:296-305`). 직전 호출 뒤에 붙은 도구 결과가 클수록 낮아진다. 캡처의 행은 모두 `직전 응답 Input / 이번 Input`과 1%p 안에서 같았다(26k 32% = 8.7k/26k, 60k 68% = 41k/60k, 121k 79% = 96k/121k). 직전 접두는 매번 다 재사용됐는데 화면은 32%·68%로 보여 캐시가 끊긴 것처럼 읽힌다.
- 엔진은 같은 run의 직전 응답 Input을 이미 알고 캐시 연속성을 판정한다(`core/agent/types.go`의 `cacheState.judge`, DESIGN §7.2). 판정 기록(`Cache`)에는 Result·GapSeconds·TTL만 있고 직전 Input은 없다.

**결과 (관찰할 상태)**
- **재사용률이 보인다.** 로그 모델 응답 행의 사용량은 `<입력> (재사용 <R>%) · 출력 <출력>`이다. R = `min(100, round(CachedInput × 100 / 직전 Input))`, 직전 Input은 그 응답의 `Cache.PrevInput`이다. 예: 입력 26,000 · 캐시 읽기 8,676 · 직전 입력 8,700 → `26k (재사용 100%) · 출력 30`.
- **재사용할 것이 없으면 비율이 없다.** `Cache`가 없거나 `Cache.PrevInput`이 0인 응답(run의 첫 응답, 직전 Input 4,096 미만, 직전과 TTL이 다른 응답, 이 Goal 착륙 전 기록)은 `<입력> · 출력 <출력>`이다. 입력 대비 캐시 비중으로 대신 채우지 않는다.
- **정확한 수치는 툴팁이다.** `usage_title`은 `입력 <Input> · 캐시 읽기 <CachedInput> · 직전 입력 <PrevInput> · 출력 <Output>`이고, 직전 입력이 없으면 그 조각을 뺀다.
- 사용량 표(Goal·역할·모델별)와 머리 합계의 `캐시 적중`(입력 대비 비중, 비용 관점)과 설계 대화의 `입력 N (캐시 M)`은 바꾸지 않는다.

**확인 방법**
- **리뷰 전 필수** (담당: Task 구현자, 환경: attempt worktree의 엔진 candidate gate)
  - 명령: `go test ./core/agent -run '^TestAgentLoop$' -count=1`, `go test ./cmd/theora -run '^TestConsoleLog$' -count=1` exit 0. designer가 2026-10-22 main 3549e2de에서 그대로 실행해 둘 다 exit 0을 확인했다.
  - 단언할 내용:
    1. `checkCacheRecord`의 판정된 경우마다 기록의 `PrevInput`이 직전 응답 Input(표의 5000)이다. 판정하지 않는 경우는 지금처럼 키가 없다.
    2. ConsoleLog에서 model_response 사용량 글자: `Cache.PrevInput 8700`·Input 26000·CachedInput 8676·Output 30 → `26k (재사용 100%) · 출력 30`, CachedInput 1000 → `26k (재사용 11%) · 출력 30`, CachedInput이 PrevInput보다 큰 경우 → `재사용 100%`, `Cache`가 없거나 `PrevInput`이 없는 경우 → `26k · 출력 30`. 툴팁 글자는 직전 입력이 있을 때와 없을 때 둘 다 확인한다.
  - 전체 검사는 gate가 한다.
- **착륙 뒤 운영 관찰** (담당: 운영자, 환경: 새 판본 콘솔): 다음 review·implement run의 로그를 열어 둘째 응답부터 `재사용 N%`가 보이고 첫 응답에는 비율이 없는지 본다.

## 1. 부족한 것

- 1-1. 캐시 판정 기록에 직전 Input이 없다(`core/agent/types.go`의 `cacheRecord`). 화면이 재사용률을 계산할 근거가 없다.
- 1-2. 로그 응답 행이 입력 대비 비중만 보인다(`cmd/theora/console_log_summary.go`의 `consoleModelFields`).
- 1-3. DESIGN §7.2(`docs/core/design/07-agent.md` 15행)의 `Cache` 형태와 §18.6(`docs/core/design/18-console.md` 129행)의 "입력·캐시 비율·출력"이 지금 동작을 적는다.

## 2. Task

**`cache-reuse` — 로그 응답 행에 직전 입력 재사용률을 보인다** — §0 전부. 부족한 것 1-1~1-3.

- `core/agent/types.go`: `cacheRecord`에 `PrevInput int \`json:"PrevInput"\``을 더하고 `judge`가 판정한 기록에 `prev.input`을 넣는다. 판정 조건·Result·저장 트리거(`core/store/cache_stats.go`는 `Cache.TTL`·`Cache.Result`만 읽는다)는 바꾸지 않는다.
- `cmd/theora/console_log_summary.go`의 `consoleModelFields`: 응답 payload에서 `Cache.PrevInput`을 함께 읽어 §0의 `usage`·`usage_title`을 만든다. 입력 줄임(`10k` 이상은 `Nk`)과 출력 서식은 지금 그대로다.
- `docs/core/design/07-agent.md` §7.2 3번: `Cache: {"Result","GapSeconds","TTL"}`를 `Cache: {"Result","GapSeconds","TTL","PrevInput"}`로 하고 "PrevInput은 직전 응답의 Input이다"를 더한다.
- `docs/core/design/18-console.md` §18.6(129행): "입력·캐시 비율·출력과 정확한 수치 툴팁"을 "입력·직전 입력 재사용률(`CachedInput / Cache.PrevInput`, 100% 상한, 판정 기록이 없으면 생략)·출력과 정확한 수치 툴팁"으로 바꾼다.
- `docs/core/TESTS.md`: AgentLoop 계약(21행)의 "남긴다" 앞에 "직전 Input과 함께"를, ConsoleLog 계약(270행)의 "토큰" 뒤에 "(직전 입력 재사용률)"을 더한다. 근거 절은 그대로다.
- 테스트: `core/agent/contract_agent_loop_test.go`의 `checkCacheRecord` 기대 기록과, 전체 기록을 비교하는 압축 경계 검사(398행 근처)의 기대 기록에 `PrevInput`을 넣는다. 압축 경계의 `PrevInput`은 압축 응답이 아니라 압축 전 본 응답의 Input이다(§0 단언 1). `cmd/theora/console_contract_test.go`의 `caseConsoleLogSummaries`에 `consoleLogEvent`의 `usage`·`usage_title`을 직접 비교하는 표를 더한다(§0 단언 2). 새 테스트 파일·새 Go 테스트 함수는 만들지 않는다.
- 변경 허용 경로: `core/agent/types.go`, `core/agent/contract_agent_loop_test.go`, `cmd/theora/console_log_summary.go`, `cmd/theora/console_contract_test.go`, `docs/core/design/07-agent.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./core/agent -run '^TestAgentLoop$' -count=1`, `go test ./cmd/theora -run '^TestConsoleLog$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §7.2 루프 3번(캐시 판정), §18.6 로그(129행), §3.3 테스트 규칙.
