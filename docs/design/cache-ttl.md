# 캐시 끊김 근거를 보고 Claude 캐시 시간을 고른다 (cache-ttl)

_revision 3 (2026-10-21): r2 지적 반영 — 직전과 CacheTTL이 다른 응답은 판정하지 않는다._

_revision 2 (2026-10-21): r1 지적 반영 — 판정 대상을 직전 Input 4,096 이상으로 한정(적중도 같음), 응답에 실제 적용 TTL을 남겨 Claude 행을 TTL별로 나눔(cache-record가 cache-ttl-key 뒤), `account_switch.go` 허용, 앞부분 변경 조건 명시._

## 0. 결과

사용자 요청(2026-10-21): "설정화면의 병렬/코드예산의 이름을 적당히 바꾸고 거기에서 캐시 설정 가능하게 하자. 근거가 있어야 하니 기간별 캐시가 끊긴 횟수, 끊긴 이유도 같이 보여주면 좋겠어. 그에 따라서 5분, 60분을 정할 수 있게 되는거야. 앞으로 코덱스쪽은 캐시를 24시간 이상으로 늘린다고 했으니 그쪽은 문제가 안될것같고."

- 설정의 `병렬 수·코드 예산` 탭이 `실행 설정`(`/settings/execution`)이 된다. 카드 순서는 병렬 수 → 프롬프트 캐시 → 코드 예산이다. 옛 `/settings/budget` 주소는 다른 모르는 탭처럼 계정 화면으로 연다.
- 프롬프트 캐시 카드에서 Claude 캐시 유지 시간을 `5분`·`1시간` 중 고른다. 다른 설정처럼 자동 저장하고, 저장 뒤 다음 Claude 요청부터 그 시간을 쓴다. 설정이 없으면 지금처럼 1시간이다. 카드는 값을 고를 근거로 쓰기 단가(5분 1.25배, 1시간 2배)와 "캐시를 읽으면 유지 시간이 다시 시작되므로 다음 요청이 5분 안에 오면 둘 다 적중한다"를 한 줄로 보인다. Codex·xAI·Coral은 provider가 정하는 값이라 고르지 않는다.
- 같은 카드에 기간(`1일`·`7일`·`30일`, 기본 7일)별 캐시 연속성 표를 보인다. 행은 provider별이고 Claude는 그 응답에 실제로 적용된 캐시 시간별(`Claude 5분`·`Claude 1시간`)로 나눈다. 열: 이어진 응답, 끊김(이어진 응답 대비 %), 끊긴 이유 다섯 가지(앞부분 변경 · 모델·계정 변경 · 간격 5–60분 · 간격 60분 이상 · 원인 불명), `5–60분 간격 적중`. 표 아래에 집계 시작 시각(이 기록을 가진 가장 이른 run의 시작)과 해석 한 줄을 둔다: "`Claude 1시간` 행의 `5–60분 간격 적중`은 5분이었다면 만료됐을 응답이고, `Claude 5분` 행의 `간격 5–60분` 끊김은 1시간이었다면 만료 전이었을 응답이다."
- 기록은 이 Goal 착륙 뒤 응답부터 쌓인다. 옛 응답을 되짚어 채우지 않는다.
- 확인:
  1. `go test ./core/agent -run '^TestAgentLoop$' -count=1` exit 0. 직전 응답이 큰 접두를 가졌는데 캐시 읽기가 절반 미만인 응답이 이유별(앞부분 변경·모델·계정 변경·간격·원인 불명)로, 적중 응답이 간격 구간별로 model_response 기록에 남는 경우, 직전 Input이 4,096 미만이면 캐시 읽기가 0이고 간격이 10분이어도 판정하지 않는 경우, 응답의 CacheTTL이 기록에 남는 경우, 직전과 이번 CacheTTL이 다르면(5m→1h, 1h→5m) 판정하지 않는 경우가 들어 있다.
  2. `go test ./core/store -run '^TestUsageQueries$' -count=1` exit 0. 기록이 run별로 누적되고 기간 경계 안 run만 provider별로 합산되는 경우가 들어 있다.
  3. `go test ./core/config -run '^TestConfigWrites$' -count=1`, `go test ./core/claude -run '^TestMessagesProtocol$' -count=1` exit 0. 캐시 시간 저장이 다른 키를 보존하고 잘못된 값을 거부하는 경우, 요청의 cache_control ttl이 설정 값(빈 값은 1h)을 따르는 경우가 들어 있다. `go test ./cmd/theora -run '^TestAccountSelection$' -count=1` exit 0. fileProvider가 claude 요청·응답에 설정 TTL을 붙이고 다른 provider에는 붙이지 않는 경우가 들어 있다.
  4. `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1` exit 0. 캐시 시간 저장 경로와 기간별 표 읽기 경로가 들어 있다.
  5. 전체 검사는 gate가 한다. 화면 모양은 착륙 뒤 운영자가 본다.

### 관측 (2026-10-21, main aec3b07f, 운영 DB 읽기 전용)

- 10-14~10-21 같은 run 안에서 직전 응답 입력이 20,000 토큰 이상인데 캐시 읽기가 그 절반 미만인 응답: Claude 3,059건 중 0건. Codex 17,304건 중 346건(입력이 줄어든 압축 276건, 원인 불명 70건). xAI 959건 중 15건, Coral 6,810건 중 47건.
- 원인 불명 끊김은 1건을 빼고 모두 직전 응답과 5분 안이었다. TTL 만료가 아니라 provider 쪽 사정이다. Claude에서 5분 넘게 벌어진 뒤 적중한 응답은 1건뿐이었다. 지금 기록으로는 이 판단을 하려면 events 전체(2 GB)를 훑어야 하고, Claude의 캐시 쓰기 토큰은 입력에 합쳐져 따로 남지 않는다.

## 1. 부족한 것

- `core/claude/encode.go`의 `cacheControl()`가 `ttl:"1h"`로 고정이고 `codex.Request`에 캐시 시간이 없다. 설정 파일에 키가 없고 저장 함수·콘솔 쓰기 경로도 없다.
- `core/agent/loop.go`의 `complete`가 응답마다 직전 응답과의 캐시 연속성을 판정하지 않는다. model_response 기록에도 없다.
- store에 run별 누적과 기간별 합산이 없다. 테이블 수가 예산 상한(15)이라 새 테이블 대신 `runs`에 열을 더한다.
- 콘솔 설정 탭 이름·키가 `병렬 수·코드 예산`·`budget`이고 캐시 카드와 읽기 경로가 없다.
- DESIGN §5(schema·Open 보충·집계), §7.2(루프), §8.2(Claude 본문), §11.3·§11.6(설정 키·적용 시점), §18.9·§18.11(탭·카드·경로)이 지금 동작을 적는다.

## 2. Task

**`cache-record` — 응답마다 캐시 끊김과 이유를 run에 남긴다** — §0의 기록·기간 합산. deps: `cache-ttl-key`.

- 판정은 agent 루프의 `complete`에서 같은 run의 직전 응답이 있고 그 Input이 4,096 이상일 때만 한다. run의 첫 응답, 이어 간 run의 첫 응답, 직전 Input이 4,096 미만인 응답, 직전 응답과 CacheTTL이 다른 응답(설정을 바꾼 직후의 응답은 옛 TTL의 만료가 새 TTL 행에 섞이므로)은 판정하지 않는다(follows·끊김·적중 어느 쪽에도 세지 않는다). 간격은 직전 요청을 보낸 시각부터 이번 요청을 보낸 시각까지다(캐시 유지 시간은 요청 시작부터 잰다).
  - 끊김: 이번 CachedInput이 직전 Input의 절반 미만.
  - 끊김 이유는 이 순서로 처음 맞는 것: `prefix`(이번 요청의 Instructions가 직전 요청과 다름 || Tools가 다름 || 요청 기록의 Keep이 직전 요청 Items 수보다 작음), `target`(응답 provider·model·account 중 하나라도 직전 응답과 다름), `gap_60`(간격 60분 이상), `gap_5_60`(간격 5분 이상), `unknown`.
  - 끊김이 아니면 간격 5분 이상 60분 미만은 `hit_5_60`, 60분 이상은 `hit_60`, 나머지는 빈 Result다.
- model_response 기록에 `Cache: {"Result": "<이유 또는 hit_5_60·hit_60, 없으면 빈 문자열>", "GapSeconds": <정수>, "TTL": "<응답의 CacheTTL>"}`를 더한다. 판정하지 않은 응답(위 제외 대상, 엔진이 루프 밖에서 쓰는 응답)은 키가 없다. 다른 payload 필드와 Items 읽기는 그대로다.
- `runs`에 `cache TEXT`(NULL 기본) 열을 더하고, model_usage와 같은 방식의 events INSERT 트리거가 `Cache`가 있는 model_response마다 `{"<행 키>":{"follows":n,"<Result>":n}}`를 누적한다(빈 Result는 follows만). 행 키는 TTL이 있으면 `<provider>/<TTL>`(예 `claude/1h`), 없으면 `<provider>`다. Open의 schema 보충이 기존 DB에 열과 트리거를 더한다. 옛 events를 다시 읽어 채우지 않는다.
- `store.CacheStats(ctx, since)`: `runs.started_at >= since`이고 cache가 있는 run을 행 키별로 합산하고, cache가 있는 가장 이른 started_at을 함께 준다. events를 읽지 않는다.
- DESIGN §5 schema 블록·§5.1 보충 표·§5.4 집계에 열·트리거·합산을, §7.2에 판정 규칙을 현재 동작으로 쓴다.
- 변경 허용 경로: `core/agent/loop.go`, `core/agent/types.go`, `core/agent/contract_agent_loop_test.go`, `core/store/schema.sql`, `core/store/store.go`, `core/store/cache_stats.go`, `core/store/contract_usage_queries_test.go`, `docs/core/design/05-storage.md`, `docs/core/design/07-agent.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./core/agent -run '^TestAgentLoop$' -count=1`, `go test ./core/store -run '^TestUsageQueries$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §5 schema·§5.1·§5.4, §7.2 루프, §7.6 예산(같은 자리의 target 전환 판정).

**`cache-ttl-key` — Claude 캐시 시간을 설정에서 받는다** — §0의 설정·적용.

- 설정 최상위 선택 키 `cache: {"claude_ttl": "5m" | "1h"}`. 키·객체가 없으면 `1h`, 다른 값은 로드 오류다. `config.SaveCache(path, ttl)`는 `SaveLimits`처럼 같은 쓰기 잠금 안에서 `cache.claude_ttl`만 바꾸고 다른 키 원문을 보존한다.
- `codex.Request`와 `codex.Response`에 `CacheTTL string`을 더한다. Claude encode의 세 cache_control이 모두 요청 값을 쓰고 빈 값은 `1h`다. 한 요청 안의 TTL은 하나라 긴 TTL이 앞에 와야 한다는 규칙과 부딪히지 않는다. Codex 계열 본문은 바뀌지 않는다.
- 모든 provider 요청이 지나는 `fileProvider.Complete`(`cmd/theora/account_switch.go`)가 계정·모델을 고른 뒤 보내기 전에, 보낼 provider가 claude이면 현재 설정 값을 요청의 CacheTTL에 붙이고 성공 응답의 CacheTTL에 같은 값을 남긴다. 다른 provider는 둘 다 빈 값이다. 설정 다시 읽기가 값을 바꾸면 다음 Claude 요청부터 쓴다(열린 run도 다음 요청부터). 비교 명령처럼 설정을 한 번 읽는 경로는 시작 때 값이다.
- DESIGN §8.2 Claude 본문 문단, §11.3(키·기본·검증), §11.6(저장·적용 시점)을 고친다.
- 변경 허용 경로: `core/config/config.go`, `core/config/limits.go`, `core/config/contracts_test.go`, `core/codex/types.go`, `core/claude/encode.go`, `core/claude/contract_messages_protocol_test.go`, `cmd/theora/account_switch.go`, `cmd/theora/model_chain_contract_test.go`, `cmd/theora/contracts_test.go`, `cmd/theora/run.go`, `cmd/theora/settings_reload.go`, `cmd/theora/compare.go`, `docs/core/design/08-providers.md`, `docs/core/design/11-config.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./core/config -run '^TestConfigWrites$' -count=1`, `go test ./core/claude -run '^TestMessagesProtocol$' -count=1`, `go test ./cmd/theora -run '^TestAccountSelection$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §8.2 Claude Messages, §11.1·§11.3·§11.6, §15의 설정 다시 읽기.

**`cache-card` — 실행 설정 탭에서 캐시 시간과 근거를 본다** — §0의 화면. deps: `cache-record`, `cache-ttl-key`.

- 탭 키·주소를 `execution`·`/settings/execution`, 이름을 `실행 설정`으로 바꾸고 카드 순서를 병렬 수 → 프롬프트 캐시 → 코드 예산으로 한다. 옛 `budget` 키는 남기지 않는다.
- `/api/settings`에 `cache: {"claude_ttl": …}`를 더한다. 쓰기 `/settings/cache`는 `{"claude_ttl":"5m"|"1h"}`만 받아 `SaveCache`로 저장하고 다른 값은 400이다. 저장은 limits와 같은 자동 저장 큐·상태 표시·409 처리를 쓴다.
- 읽기 `/api/settings/cache?days=1|7|30`(다른 값은 400)은 탭을 열 때와 기간을 바꿀 때만 `store.CacheStats`를 부른다. 응답은 행 키별 follows·끊김 합·이유별 수·`hit_5_60`과 집계 시작 시각이다. 행 이름은 provider 표시 이름이고 TTL이 있으면 `5분`·`1시간`을 붙인다. 실패는 0으로 숨기지 않고 오류로 보인다. 기록이 없으면 "아직 기록이 없습니다"다.
- 카드: `5분`·`1시간` 라디오(현재 값 선택), 단가·읽기 갱신 안내 한 줄, 기간 선택, §0의 열을 가진 표, 집계 시작 시각, 해석 한 줄. 끊김 %는 follows 대비 정수 %다. 이유 이름은 앞부분 변경 · 모델·계정 변경 · 간격 5–60분 · 간격 60분 이상 · 원인 불명이다.
- DESIGN §18.9(탭 목록·`역할·병렬 수·예산·부가 설정` 절의 병렬 수·예산 항목과 새 캐시 항목)와 §18.11(경로)을 고친다.
- 변경 허용 경로: `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console_settings.go`, `cmd/theora/console_write.go`, `cmd/theora/console_api.go`, `cmd/theora/contracts_test.go`, `cmd/theora/console_write_contract_test.go`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1`. 전체 검사는 gate가 한다. 화면 모양은 착륙 뒤 운영자 확인이다.
- 읽을 DESIGN 절: §18.9의 저장과 `역할·병렬 수·예산·부가 설정`, §18.11.

## 3. 착륙 뒤 운영자 확인

- 엔진 재빌드 뒤 Claude run의 model_response에 `Cache`가 생기고 `runs.cache`가 쌓이는지 본다.
- `/settings/execution`에서 5분으로 바꾼 뒤 다음 Claude 요청 본문의 cache_control ttl이 `5m`인지 run 로그로 본다. 결정은 며칠 기록을 본 사용자가 한다.
