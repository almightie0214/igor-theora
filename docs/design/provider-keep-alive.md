# 캐시 유지를 provider별로 켜고 실행 설정에서 그 효과를 본다 (provider-keep-alive)

## 0. 결과

사용자 요청(2026-10-23, 실행 설정 화면을 보며):

- "코드 예산은 이제 볼 필요가 없으니 없애는게 낫겠고 max_parallel_tasks는 '최대 병렬작업 허용 설정값'으로 놓자. 압축 시작은 따로 빼서 '작업/대화 압축 타이밍' 으로 놓고 프롬프트 캐시 설정은 디자인을 다시 해야돼."
- "프롬프트 캐시에는 Keep Alive로 어떻게 하고있고, 다른 선택지에 비해 얼마나 절약하고있다 (비싸게 쓰고있다) 를 표시할 수 있으면 좋겠어."
- "토큰 환산이 아무래도 기준이 같으니 좋지. 상대적으로 토큰을 얼마나 아꼈는지 퍼센트로 표시하면 기준이 같잖아."
- "만약 60분 캐시가 안된다면 다 5분 KA로 가져가면 될것같은데."
- "5분 KA를 다른 프로바이더들에도 적용할 수 있게 수정하고, 실제로 적용할지 말지는 각 프로바이더 설정에서 ON/OFF 하기로 하자. 아까처럼 적용했을떄/안했을때의 차이를 퍼센트로 표시해주고, 최근 1주일의 캐시 끊김 횟수, 평균 재입력 토큰 수, 끊김 원인별 발생횟수를 표시하면 좋겠어."

결과:

- **캐시 유지(Keep Alive)를 provider마다 켜고 끈다.** 지금 Claude 구현자 run에만 있는 캐시 유지가 모든 provider(claude·codex·xai·coral·hive)에서 같은 방식으로 돈다. 구현자 run이 도구 실행이나 round 사이 대기로 멈춘 동안, 마지막 본 요청 시작부터 4분 30초마다 같은 앞부분을 출력 상한 16토큰으로 다시 읽는다. round 사이 대기는 지금처럼 최대 60분이다. 켜짐 여부는 provider별 설정이며, 키가 없으면 Claude만 켜져 있다. 이것이 지금 동작이다. 바꾼 값은 다음 캐시 유지 시작부터 쓴다.
- **Claude 캐시 시간은 5분 하나다.** 실측으로 Hive·xAI는 1시간 유지가 안 되고 5분과 캐시 유지 조합은 통했다. 그래서 1시간 선택지와 `cache.claude_ttl` 설정을 없애고 모든 provider를 5분과 캐시 유지 조합으로 맞춘다. Claude 요청의 cache_control ttl은 늘 `5m`이다.
- **실행 설정 탭**은 카드 세 개다.
  - `최대 병렬작업 허용 설정값`: 지금 병렬 수 입력(1–16)과 안내다. 화면에 `max_parallel_tasks` 글자를 보이지 않는다.
  - `작업/대화 압축 타이밍`: 지금 압축 시작 range bar와 안내를 별도 카드로 옮긴다. 저장은 지금처럼 두 값을 함께 보내는 `limits` 자동 저장이다.
  - `프롬프트 캐시`: provider 묶음 머리에 캐시 유지 켜기/끄기를 두고, 그 아래 모델별 행에 효과, 최근 7일 끊김 수, 평균 재입력 토큰, 끊김 원인별 횟수를 보인다.
  - 코드 예산 카드와 그 읽기 경로는 없앤다.
- **효과**는 최근 7일에 실제로 돈 캐시 유지만으로 계산한다. 입력 토큰 환산 기준으로, 캐시 유지를 했을 때의 비용이 캐시 유지가 없었을 때보다 몇 % 적은지(절약) 많은지(더 씀)를 모델별로 보인다(§2 `cache-card`의 식).
  - 기록 당시 실제로 한 일만 세므로, 지금 토글 값과 무관하다.
  - 캐시 유지가 없었다면 다시 들어갔을 토큰은 "5분이 지나면 만료된다"는 기준으로 센다. Claude는 이 기준이 정확하다. Hive·xAI는 6분까지 남은 관측이 있어 실제 절약보다 크게 나올 수 있다. 표 아래에 이 기준을 적는다.
  - 최근 7일에 캐시 유지가 돌지 않은 모델과 단가를 모르는 모델은 `—`다. 꺼진 provider에서 캐시 유지로 막을 수 있었던 끊김은 원인 칩의 `간격 5–60분`으로 본다.
- **끊김 원인**에 `압축`을 더한다. 2026-10-16~23 기록에서 `앞부분 변경`으로 센 끊김은 모두 대화 압축 직후의 첫 응답이었다(Hive 45·Coral 12·Codex 7·xAI 7건). 압축으로 대화를 일부러 다시 썼는데, 예상 못 한 앞부분 변경과 한 칸에 섞여 있었다.
- 확인:
  1. `go test ./core/agent -run '^TestAgentLoop$' -count=1` exit 0. 다음 경우가 들어 있다.
     - 켜진 provider(codex 포함)의 도구 대기 중에 캐시 유지 요청이 가고, 꺼진 provider는 가지 않는다.
     - 압축 직후 끊긴 응답이 `compaction`으로 기록된다.
     - 캐시 유지 뒤 첫 본 응답이 직전 본 요청과의 간격으로 판정되고, 캐시 유지가 살린 캐시를 읽었으면 `ka_kept_tokens`를 남긴다.
     - engine이 넘긴 직전 round 상태로 이어 간 run의 첫 본 응답이 판정된다.
     - 캐시 유지 응답의 사용량이 `ka_*` 합으로 기록된다.
     - 계정이 바뀐 뒤의 적중과 압축 뒤의 응답은 `ka_kept_tokens`를 남기지 않는다.
     - 판정하지 않는 본 응답(run의 첫 응답 등)도 비용 합을 남기고 follows는 세지 않는다.
  2. `go test ./core/engine -run '^TestTaskAttempt$/^RoundCache$' -count=1` exit 0. 다음 경우가 들어 있다.
     - round 사이 캐시 유지가 켜진 non-Claude provider에서 돌고, 꺼진 provider에서는 돌지 않는다.
     - 성공한 round 캐시 유지 뒤 다음 round의 첫 본 응답이 `ka_kept_tokens`를 남긴다.
     - 꺼진 provider도 다음 round의 첫 본 응답이 판정된다.
  3. `go test ./core/codex -run '^(TestResponsesProtocol|TestCompletionsProtocol)$' -count=1`, `go test ./core/config -run '^TestConfigWrites$' -count=1`, `go test ./core/store -run '^TestUsageQueries$' -count=1` exit 0. store 검사에는 옛 트리거가 있는 DB를 다시 열면 트리거가 바뀌고 기존 합이 남는 경우가 들어 있다.
  4. `go test ./cmd/theora -run '^(TestAccountSelection|TestConsoleSettings)$' -count=1` exit 0.
  5. 전체 검사는 gate가 한다. 화면 모양과 실제 provider의 캐시 유지 응답은 착륙 뒤 운영자가 본다.

### 관측 (2026-10-23, main 83a01866, 운영 DB 읽기 전용과 실측 프로그램)

- 실측 1(`.theora/tmp/cacheprobe2`): 새 약 1만 토큰 앞부분을 provider마다 세 개 썼다. Hive(deepseek-v4.1-flash-1017)와 xAI(grok-4.7)는 둘 다 6분 뒤 적중, 61분 뒤 끊김이었다. 4분 30초마다 다시 읽으면 63분까지 14번 중 12번 적중했다. 빗나간 2번은 바로 다음 읽기에서 다시 적중했다. Codex(gpt-6-luna)는 출력 상한 16의 Responses 요청을 받아 두 번째 요청에서 14,848/15,018 토큰을 캐시로 읽었다. Coral은 키가 없어 재지 못했다.
- 실측 2(`.theora/tmp/hiveroute`): Hive 요청에 `prompt_cache_key`나 `user`를 붙여도 72번 읽기 중 빗나감이 10번으로, 키 없음(12번)과 차이가 없었다. Hive의 원인 불명 끊김은 요청 쪽에서 줄일 수 없다.
- 지난 2일: 끊김 한 번에 다시 들어간 비캐시 입력은 평균 Hive 13.8만·Coral 12.4만·Codex 7.6만·xAI 6.8만 토큰이었다. 이것이 전체 비캐시 입력에서 차지한 몫은 Hive 37%·xAI 13%·Coral 8%·Codex 6%였다. 원인 불명 끊김은 run의 처음 세 응답에 몰렸다(처음 세 응답 대비 Codex 2.35%·Hive 6.5%·xAI 3.7%, 그 뒤는 각각 0.22%·0.75%·0.48%). 간격 중앙값은 3초였고 캐시 읽기는 정확히 0이었다.
- 단가 배수(캐시 읽기 r, 캐시 쓰기 w, 비캐시 입력 1 기준, 공개 가격표). 모델마다 다르다.
  - Claude(Anthropic 가격표): Fable 5.1 r 0.025, Opus 5.5 r 0.05, Sonnet 5.5 r 0.05, Haiku 5.5 r 0.1. 5분 쓰기 w는 모두 1.25다.
  - xAI grok-4.7: r 0.25.
  - Hive(Hive 가격표): DeepSeek-V4.1-Flash-1017 r 0.03, GLM-5.3-Flash r 0.2.
  - Codex gpt-6.1-sol: r 0.05(제3자 가격표). gpt-6-astra·gpt-6-luna는 공개 값을 찾지 못했다.
  - Coral: 쓰기를 따로 받는다고 하지만 응답에 쓰기 수가 없어 정하지 않는다.

## 1. 부족한 것

- 캐시 유지 시작 조건이 `provider == "claude"`로 고정돼 있다. agent 도구 대기 쪽(§7.2)과 engine round 쪽(§4.3-2) 두 곳이다. Responses·Chat Completions encoder는 Refresh 표시를 무시해서, 캐시 유지 요청을 출력 상한 없이 보낸다. 켜기/끄기 설정과 그 화면이 없다.
- `cache.claude_ttl`과 5분/1시간 라디오가 남아 있다.
- 캐시 판정에 압축 이유가 없다. 캐시 유지 뒤 첫 본 응답과 이어 간 run의 첫 본 응답은 판정하지 않는다. 그래서 round 캐시 유지가 이은 앞부분이 기록되지 않는다. 기록에는 끊김의 재입력 토큰, 캐시 유지 비용, 캐시 유지로 이어진 토큰이 없고, 행 키가 모델을 구분하지 않는다. 판정 트리거는 `CREATE TRIGGER IF NOT EXISTS`라 본문을 바꿔도 기존 DB에 적용되지 않는다.
- 실행 설정 탭에 코드 예산 카드가 있다. 병렬 수와 압축이 한 카드에 있다. 캐시 카드는 TTL 라디오와 기간 선택, 9열 표다.
- DESIGN §4.3-2(round 캐시 유지), §5.1·§5.4(기록 합산), §7.2(판정·도구 대기 캐시 유지), §8.2(Refresh 본문, Claude ttl), §11.3·§11.6(설정 키), §18.9·§18.11(카드·경로)이 지금 동작을 적고 있다.

## 2. Task

**`ka-providers` — 캐시 유지를 provider별 설정으로 켠다** — §0의 캐시 유지와 Claude 5분. 설정·서버·화면 토글을 이 Task에서 함께 끝내, 착륙 직후 화면이 실제 동작과 같다.

- 설정 최상위 `cache`는 `{"keep_alive": {"<provider>": true|false}}`다. provider는 알려진 id만 받고, 다른 키·값은 로드 오류다. 키가 없는 provider는 claude면 켜짐, 나머지는 꺼짐이다. `cache.claude_ttl`은 없어진 키로 다른 옛 키처럼 버린다.
  - `config.SaveKeepAlive(path, map)`은 `SaveLimits`와 같은 쓰기 잠금 안에서 `cache.keep_alive`만 통째로 바꾸고 다른 키 원문을 보존한다.
- `fileProvider.Complete`는 claude 요청·응답의 CacheTTL에 늘 `5m`를 붙인다. 다른 provider는 빈 값이다. 설정을 읽는 경로(run·비교·설정 다시 읽기)에서 claude_ttl을 쓰지 않는다.
- agent 도구 대기의 캐시 유지(§7.2)와 engine round 사이의 캐시 유지(§4.3-2)는 `provider == "claude"` 대신 "마지막 본 응답의 provider가 켜져 있는가"로 시작한다. 판단은 시작 시점의 현재 설정으로 하고, engine은 agent Spec에 현재 설정을 읽는 함수를 넘긴다. 나머지 동작(간격, round의 60분 상한, 계정 고정, 오류 처리, 기록)은 지금 그대로다. round snapshot(§4.3-2)은 provider·켜짐과 무관하게 마지막 본 응답이 있으면 늘 만든다. 설정은 `startCache`가 실제로 캐시 유지 요청을 보낼지만 정한다. snapshot은 `ka-record`가 다음 round 판정에 쓴다.
- Refresh 계정 고정(`refreshAccount`)이 claude 밖의 provider에서도 마지막 계정 하나로 보내는지 확인하고, 막는 조건이 있으면 provider와 무관하게 한다.
- Responses·Chat Completions encoder는 Refresh 요청에 출력 상한 16(`max_output_tokens`·`max_tokens`, 요청에 상한이 이미 있으면 그 값)을 넣는다. 나머지 본문은 같은 본 요청과 바이트 단위로 같다. Claude는 지금처럼 `max_tokens:1`이다.
- 콘솔:
  - `/api/settings`의 `cache`는 provider별 현재 켜짐 `{"keep_alive": {...}}`이다.
  - `/settings/cache`는 `{"keep_alive": {...}}`만 받아 `SaveKeepAlive`로 저장하고 다른 형태는 400이다. 저장 뒤 엔진을 깨운다.
  - 지금 캐시 카드의 5분/1시간 라디오를 provider별 캐시 유지 토글로 바꾼다. 토글은 Jev 켜기와 같은 `icon-btn` power 토글(`aria-pressed`, 이름 `<provider 표시 이름> Keep Alive`)이다. 저장은 다른 설정과 같은 자동 저장 큐·상태 표시·409 처리를 쓰고 본문 `{"keep_alive": …}` 전체를 보낸다. 안내 줄은 §0의 캐시 유지 설명으로 바꾼다. 표는 `cache-card`가 바꾼다.
- DESIGN을 현재 동작으로 고친다: §4.3-2 round 캐시 유지 조건, §7.2 도구 대기 캐시 유지 문단, §8.2 Request.Refresh·Claude ttl 문단과 Responses·Chat Completions 문단, §11.3·§11.6 `cache` 키와 적용 시점, §18.9 프롬프트 캐시 카드의 시간 선택 문장, §18.11 `/settings/cache`·`/api/settings` 행.
- 변경 허용 경로: `core/config/config.go`, `core/config/limits.go`, `core/config/contracts_test.go`, `core/agent/cache_refresh.go`, `core/agent/types.go`, `core/agent/contract_agent_loop_test.go`, `core/engine/cache_refresh.go`, `core/engine/types.go`, `core/engine/stages.go`, `core/engine/lanes.go`, `core/engine/contract_cache_refresh_test.go`, `core/codex/types.go`, `core/codex/completions.go`, `core/codex/contract_responses_protocol_test.go`, `core/codex/contract_completions_protocol_test.go`, `cmd/theora/account_switch.go`, `cmd/theora/run.go`, `cmd/theora/settings_reload.go`, `cmd/theora/compare.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_write.go`, `cmd/theora/console/views.js.d/42-cache.js`, `cmd/theora/console/console.js.d/56-settings-save.js`, `cmd/theora/console/console.js.d/34-settings.js`, `cmd/theora/contracts_test.go`, `cmd/theora/model_chain_contract_test.go`, `cmd/theora/console_write_contract_test.go`, `cmd/theora/console_route_settings_test.mjs`, `cmd/theora/console_account_cache_test.mjs`, `cmd/theora/console_account_setup.mjs`, `docs/core/design/04-execution.md`, `docs/core/design/07-agent.md`, `docs/core/design/08-providers.md`, `docs/core/design/11-config.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./core/config -run '^TestConfigWrites$' -count=1`, `go test ./core/agent -run '^TestAgentLoop$' -count=1`, `go test ./core/engine -run '^TestTaskAttempt$/^RoundCache$' -count=1`, `go test ./core/codex -run '^(TestResponsesProtocol|TestCompletionsProtocol)$' -count=1`, `go test ./cmd/theora -run '^(TestAccountSelection|TestConsoleSettings)$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §4.3-2 round 캐시 유지, §7.2의 캐시 판정과 도구 대기 캐시 유지, §8.2 Request.Refresh·Claude Messages·Responses·Chat Completions, §8.4 Refresh 계정 고정, §11.3·§11.6, §18.9 자동 저장과 프롬프트 캐시 카드.

**`ka-record` — 응답 비용과 캐시 유지가 살린 캐시를 모델별로 기록한다** — §0의 원인·효과에 필요한 기록. deps: `ka-providers`.

기록은 서로 독립인 세 가지다. 효과 계산이 끊김 판정에 기대지 않게 하려는 것이다.

- **비용.** 모든 본 응답(압축 요청 제외)과 모든 캐시 유지 응답이 자기 사용량을 남긴다. 판정 여부와 무관하다.
  - 본 응답: `input`·`cached`·`write`(Input·CachedInput·CacheWrite5m+CacheWrite1h).
  - 캐시 유지 응답: `ka_reads`(1)·`ka_input`·`ka_cached`·`ka_write`.
- **끊김 판정(§7.2).** 지금 규칙을 유지하고 두 곳을 바꾼다.
  - 앞부분이 다른 원인이 압축(직전 본 요청 뒤의 checkpoint 요청)이 다시 쓴 대화이면, 이유는 `prefix` 대신 `compaction`이다. 압축은 대화를 일부러 다시 쓴 것이라 예상 못 한 앞부분 변경과 원인이 다르다.
  - 직전 상태를 잇는 범위를 넓힌다. 성공한 캐시 유지 뒤의 첫 본 응답은 직전 본 요청 시작과의 간격으로 판정한다. 이어 간 run(다음 round)의 첫 본 응답은 직전 run의 마지막 본 요청과 판정한다. 이를 위해 engine은 run의 events에서 마지막 본 요청·시작 시각·응답 Input·target과, 그 뒤 마지막으로 성공한 캐시 유지 요청·target을 읽어 다음 round의 agent Spec으로 넘긴다. 캐시 유지는 도구 대기 worker가 보냈든 round worker가 보냈든 같은 run의 events에 남으므로, 보낸 쪽과 무관하게 이 한 곳에서 읽는다. round snapshot(§4.3-2)의 읽기가 이 값을 함께 만든다. 넘길 상태가 없으면 지금처럼 판정하지 않는다.
  - 끊긴 응답은 `reinput`(Input−CachedInput)을 남긴다. 판정한 응답만 follows를 센다.
- **캐시 유지가 살린 캐시.** 성공한 캐시 유지는 자기가 읽은 캐시 항목 하나를 살린다. 그 항목은 그 요청을 보낸 target(provider·model·account)과 그 요청의 앞부분(Instructions·Tools·Items)이다. 다음 본 응답이 아래 조건을 모두 만족하면 그 응답의 CachedInput을 `ka_kept_tokens`로 남긴다.
  - 같은 target으로 보냈다.
  - 요청이 마지막으로 성공한 캐시 유지 요청의 앞부분을 그대로 잇는다. Instructions·Tools가 같고 Items가 그 요청의 Items로 시작한다.
  - 직전 본 요청 시작부터 5분 이상 지났다.
  - 캐시 읽기가 0보다 크다.

  계정이 바뀌거나 압축으로 대화가 다시 쓰이면 같은 항목이 아니므로 남지 않는다. 별도 분기를 두지 않는다. 이 값은 "캐시 유지가 없었다면 5분 만료로 다시 들어갔을 앞부분"이다.
- 기록 위치는 model_response의 `Cache`이며, 정수 합 `Add`와 판정한 경우의 `Result`를 담는다. 캐시 유지 응답과 판정하지 않은 본 응답은 Result가 없다. agent 도구 대기와 engine round 두 writer는 같은 agent 함수로 기록을 만든다.
- 행 키는 `<provider>/<model>`(응답의 송신 provider·model)이다. Claude TTL은 하나뿐이라 키에서 뺀다.
- **모델 통계 행의 정의:** 비용 합 `input`을 가진 행이다. 모든 본 응답이 비용을 남기므로 이 형식의 행은 늘 `input`을 가진다. 착륙 전 기록 행은 비용이 없어 이 정의에 들지 않는다. 이 정의는 `store.CacheStats` 한 곳에 둔다. 돌려주는 행과 집계 시작 시각(이 정의에 드는 행을 가진 가장 이른 run의 시작, 없으면 null)이 모두 이 정의를 따르며, 옛 키를 따로 알아보는 분기는 두지 않는다.
- 저장 트리거는 Result 수와 `Add`의 각 키를 행 키에 더하고, Result가 없는 기록은 follows를 세지 않는다. Open은 기존 트리거 본문이 새 본문과 다르면 같은 트랜잭션에서 지우고 다시 만든다. 기존 `runs.cache` 합은 그대로 남는다. 기록은 착륙 뒤 응답부터 쌓이며, 옛 응답을 되짚어 채우지 않는다.
- `store.CacheStats`는 모델 통계 행의 행 키별 모든 합과 그 집계 시작 시각을 준다.
- 지금 캐시 표가 새 기록을 바르게 읽도록 소비자를 같은 Task에서 맞춘다. `/api/settings/cache`는 `store.CacheStats`의 행과 시작 시각을 그대로 쓰고, 행 이름은 `<provider 표시 이름> · <model>`이다. 끊김 합과 원인 열에는 `압축`을 넣는다. 표 배치와 효과는 `cache-card`가 바꾼다.
- 검사에는 다음 경우가 들어 있다.
  - 계정이 바뀐 뒤의 적중과 압축 뒤의 응답은 `ka_kept_tokens`를 남기지 않는다.
  - 판정하지 않는 본 응답도 비용을 남기고 follows는 세지 않는다.
  - 꺼진 provider도 다음 round의 첫 본 응답이 판정된다.
  - round 캐시 유지 없이 도구 대기 중 캐시 유지만 성공한 뒤(그 뒤 토글을 꺼도) 다음 round의 첫 본 응답이 같은 항목을 읽으면 `ka_kept_tokens`를 남긴다.
  - 비용 합이 없는 옛 형식 행은 `/api/settings/cache`의 행과 집계 시작 시각에 들어가지 않고, 그런 행뿐이면 시작 시각이 null이다.
- DESIGN §4.3-2(다음 round로 넘기는 상태), §5.1·§5.4(트리거·교체·합산), §7.2(판정·기록), §18.9(캐시 표의 행 이름과 원인 열)를 현재 동작으로 고친다.
- 변경 허용 경로: `core/agent/types.go`, `core/agent/loop.go`, `core/agent/cache_refresh.go`, `core/agent/contract_agent_loop_test.go`, `core/engine/cache_refresh.go`, `core/engine/stages.go`, `core/engine/types.go`, `core/engine/contract_cache_refresh_test.go`, `core/store/schema.sql`, `core/store/store.go`, `core/store/cache_stats.go`, `core/store/contract_usage_queries_test.go`, `cmd/theora/console_settings.go`, `cmd/theora/console/views.js.d/42-cache.js`, `cmd/theora/contracts_test.go`, `cmd/theora/console_route_settings_test.mjs`, `docs/core/design/04-execution.md`, `docs/core/design/05-storage.md`, `docs/core/design/07-agent.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./core/agent -run '^TestAgentLoop$' -count=1`, `go test ./core/engine -run '^TestTaskAttempt$/^RoundCache$' -count=1`, `go test ./core/store -run '^TestUsageQueries$' -count=1`, `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §4.3-2 round 캐시 유지, §5.1·§5.4의 runs.cache, §7.2 캐시 판정·도구 대기 캐시 유지, §7.6 압축과 예산 제외, §18.9 프롬프트 캐시 표.

**`cache-card` — 실행 설정 탭을 세 카드로 바꾼다** — §0의 화면. deps: `ka-providers`, `ka-record`.

- 코드 예산 카드, `/api/settings/budget`, 그 읽기·화면 코드를 지운다. 옛 `/settings/budget` 주소는 다른 모르는 설정 탭과 같이 다룬다.
- 병렬 수 카드 제목은 `최대 병렬작업 허용 설정값`이다. 입력의 접근 이름도 같은 말이고, `max_parallel_tasks` 글자를 보이지 않는다. 압축 range bar와 안내는 제목 `작업/대화 압축 타이밍`의 별도 카드로 옮긴다. 두 카드의 저장은 지금 `limits` 규칙(두 값을 함께, bar change에 저장, 드래그 중 본문 교체 금지) 그대로다.
- `/api/settings/cache`는 기간 인자 없이 최근 7일(현재 시각 −7일 이후 시작한 run)의 모델 통계 행(`ka-record`의 정의)을 준다. 인자가 있으면 400이다. 행 키별 합과 효과 %(소수 한 자리, 없으면 null)와 집계 시작 시각을 준다. 효과는 서버가 계산한다.
  - 단가 배수 표(§0 관측의 모델별 r·w, w가 없는 모델은 1)는 `cmd/theora`의 `<provider>/<model>` 상수 표 하나다. 표에 없는 모델은 null이다.
  - 응답 비용 E = (input − cached − write) + write×w + cached×r.
  - 효과 = (했을 때 − 없었을 때) / 없었을 때. 했을 때 = E(본) + E(ka), 없었을 때 = E(본) + ka_kept_tokens×(w − r).
  - 효과가 null인 경우: ka_reads가 0, 모델이 표에 없음, 분모가 0. 출력 토큰은 넣지 않는다.
- 캐시 카드: 제목 `프롬프트 캐시`, 안내 한 줄 "구현자 run이 도구 실행·리뷰 대기로 멈춘 동안 4분 30초마다 캐시를 다시 읽어 5분 캐시를 이어 갑니다(round 사이 대기는 최대 60분). 켜기·끄기는 다음 캐시 유지부터 적용됩니다.", 그리고 표.
  - 표는 공용 표 틀의 `cache` 정의다. provider마다 `tbody` 하나와 그 첫 행의 그룹 머리(provider 이름, `ka-providers`의 Keep Alive 토글)를 둔다. 그 아래 행은 모델별이다.
  - 열은 `모델 / 효과 / 끊김 / 평균 재입력 / 원인`이다.
    - 효과: `n% 절약`이나 `n% 더 씀`, null이면 `—`다.
    - 끊김: 원인 여섯 가지의 합이다.
    - 평균 재입력: reinput ÷ 끊김, 천 단위 구분 정수이며 끊김이 0이면 `—`다.
    - 원인: 0이 아닌 원인만 큰 수부터 `압축 n`·`앞부분 변경 n`·`모델·계정 변경 n`·`간격 5–60분 n`·`간격 60분 이상 n`·`원인 불명 n` 칩이다.
  - 그룹은 설정에 아는 provider 전부다. 모델 행이 없으면 그룹 안에 `최근 7일 기록 없음`을 둔다.
  - 표 아래 한 줄: `집계 시작 <시각, null이면 —> · 최근 7일 · 입력 토큰 환산(모델별 캐시 읽기·쓰기 단가 배수) · 효과는 캐시 유지가 없었다면 5분 뒤 만료됐다고 보고 셉니다`.
  - 읽기는 탭을 열 때만이고, 요청 세대 규칙(늦은 응답이 새 방문을 덮지 않음)은 지금 그대로다. 읽기 실패는 0으로 채우지 않고 오류다.
- DESIGN §18.9(실행 설정 카드 단락)와 §18.11(경로 표)을 현재 동작으로 고친다.
- 변경 허용 경로: `cmd/theora/console/views.js.d/42-cache.js`, `cmd/theora/console/views.js.d/36-compare.js`, `cmd/theora/console/views.js.d/34-accounts.js`, `cmd/theora/console/views.js.d/44-settings.js`, `cmd/theora/console/console.js.d/34-settings.js`, `cmd/theora/console/console.js.d/56-settings-save.js`, `cmd/theora/console/console.css.d/28-settings-sections.css`, `cmd/theora/console/table.js`, `cmd/theora/console_settings.go`, `cmd/theora/console_cache.go`, `cmd/theora/console_api.go`, `cmd/theora/contracts_test.go`, `cmd/theora/console_route_settings_test.mjs`, `cmd/theora/console_account_cache_test.mjs`, `cmd/theora/console_account_setup.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1`. 전체 검사는 gate가 한다. 화면 모양은 착륙 뒤 운영자가 본다.
- 읽을 DESIGN 절: §18.4 공용 표 틀, §18.9 실행 설정과 자동 저장, §18.11 경로 표.

## 3. 착륙 뒤 운영자 확인

- 엔진 재빌드 뒤 `/settings/execution`에서 xAI·Hive Keep Alive를 켜고, 그 provider로 도는 구현자 run의 log에 `캐시 갱신` 행이 생기는지 본다.
- 하루 뒤 캐시 카드의 효과·끊김·평균 재입력·원인 칩이 운영 DB 합과 맞는지 본다. 효과가 "더 씀"인 provider는 끈다. Hive·xAI의 실제 유지 시간(6~61분 사이)은 재지 않았으므로, 효과가 크게 나오면 그 점을 감안한다.
