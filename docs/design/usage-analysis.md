# 사용량을 필터·그래프와 두 캐시 지표로 분석한다 (usage-analysis)

사용량 화면에서 프로젝트·프로바이더·계정·기간·작업 조건을 조합하고, 토큰 사용·계정 한도 변화·캐시 히트·평균 캐시 재사용을 같은 조회 조건으로 분석한다.

## 0. 결과와 확인

원래 요청은 보기 좋지 않은 사용량 페이지를 개선하고, 프로바이더별·기간별 사용량과 알 수 있는 리셋 시점, 얼마나 사용하는 동안 한도가 몇 % 소모됐는지를 보는 것이다. 사용자는 시간 구간과 Goal·Task 분석을 모두 선택했고, 가능한 기록 조건을 조합하는 필터, 요약 수치 + 그래프 + 상세 표, 추가 분석 그래프와 대화에 제시한 UI 시안을 선택했다. 캐시는 최종적으로 두 지표를 함께 표시한다. 캐시 히트는 이번 입력에 포함된 캐시 읽기 비율이고, 재사용은 직전 입력 대비 캐시 읽기의 요청별 비율이다. 평균 재사용은 토큰 가중치 없이 계산 가능한 요청별 재사용률의 산술평균으로 정했다. 이는 사양 확장이며 기존 done Task의 결함 수정으로 분류하지 않는다.

완료 상태:
- 최근 7일을 기본으로 기간·프로바이더·계정과 상세 필터를 조합하고, 요약·추이·소모 분석·상세 표를 같은 조건으로 읽는다. 모델·역할·Goal·Task 등 집계 기준 변경은 필터와 별개다.
- 계정별 현재 한도와 관측 이력, 리셋 시각·남은 시간·마지막 확인·실패를 표시한다. 토큰은 선택된 Theora 기록, 한도는 해당 계정 전체임을 항상 구분한다.
- 응답별 작업·대화 로그에서 캐시 히트와 재사용을 함께 표시하고, 분석 화면에서 토큰 기준 히트와 요청 기준 평균 재사용 및 계산 가능 횟수를 구분한다.
- 예시 UI의 정보 위계를 실제 데이터에 적용한다. 시안의 예시 수치·외국어 임시 글자·inline event/style 코드는 제품에 옮기지 않는다.

검증 구분:
1. 검토 전 필수: 구현자가 각 Task 후보 worktree의 gate로 아래 Task의 계약 테스트를 검증하고, 검토자가 후보와 gate 원문을 대조한다. 임시 SQLite·고정 응답·Node DOM fixture를 사용한다. 추가 checks는 전부 []이고 전체 검사는 gate가 한다. 이 설계 대화에서는 테스트·gate·브라우저 검사를 실행하지 않았다. packet의 Base 확인 실패를 특정 main revision의 검증 성공으로 대체하지 않는다.
2. 착륙 뒤 운영 관찰: 운영 세션이 Goal done 및 새 UI 적용 뒤 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 headless Chromium/Edge로 1440×900·1024×768·390×844 × 라이트·다크를 확인한다. 사용량 추이/소모 분석, 상세 필터, 빈 자료·오류·부분 출처, 작업/대화 로그의 두 캐시 수치를 검사한다. 캡처와 조건·수치 대조 원문을 `.theora/evidence/usage-analysis/`에 남겨 사용자에게 전달한다. 실제 터치·보조기기·외부 사용량 및 장기간 리셋 관측은 수행 여부를 따로 표시하며 gate 통과로 완료 처리하지 않는다. 운영 DB·설정·인증을 테스트 목적으로 수정하지 않는다.
3. 화면 모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §2·§3·§5·§9, 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)의 정보 범위·솔직한 상태·목록 밀도·맥락 유지·키보드/터치 읽기 규칙을 따른다.

## 1. 현재와 결과 사이의 부족한 것

1. 사용량 화면은 Goal·역할·모델 세그먼트와 단일 표를 읽는다. 기간·계정 필터와 분석 화면이 없다。재사용할 경계는 usageScreen·V.usage·공통 표 틀이다. 근거: `cmd/theora/console/console.js.d/32-view.js:30–38`, `cmd/theora/console/views.js.d/26-usage.js:9–27`.
2. 모델 누적에는 provider/model과 토큰 합만 있고 시간·계정·작업·재사용·제공 여부의 모수가 없다. 응답과 전환 전 시도를 함께 세는 현재 의미는 재사용한다. 근거: `core/store/model_usage.go:12–55`, `core/store/schema.sql:37–56,70–77`.
3. 한도는 계정 key당 최신 값으로 교체/병합한다. 과거 %p 이력이 없고 같은 값의 MergeQuota는 최신 행도 쓰지 않는다. 근거: `core/store/quotas.go:38–54,57–78,81–122`.
4. 로그는 직전 입력 대비 재사용만 표시하고 사용량 표는 이번 전체 입력 대비 히트를 표시한다. 근거: `cmd/theora/console_log_summary.go:367–396`, `cmd/theora/console/views.js.d/26-usage.js:1–7`.
5. PrevInput은 첫 요청·작은 직전 입력·TTL 변경·Refresh 등에서 없다. 직전 입력 수치의 제공 여부도 기록하지 않는다. 근거: `core/agent/types.go:350–360,378–393,442–446`, `docs/core/design/07-agent.md:15–18`.
6. Response에는 provider/model/account·Usage·상태·Effort·ServiceTier·Refresh가 있지만 Tried는 더 적은 필드만 갖는다. Claude Input은 비캐시·읽기·쓰기를 합친 값이다. 없는 과거 메타데이터를 현재 설정으로 채우면 안 된다. 근거: `core/codex/types.go:30–33,84–98`, `core/claude/decode.go:120–125`.
7. 사용량 API는 시작 프로젝트 Store와 by만 받는다. 등록 목록 ID·경로 검사·읽기 전용 open·출처 오류 경계는 이미 있다. 근거: `cmd/theora/console_api.go:309–336`, `cmd/theora/console_projects.go:35–74,101–141`.
8. 한도 API는 홈 DB를 읽고 끊긴 계정의 마지막 관측도 가진다. 프로젝트마다 한도를 합치거나 GET에서 provider를 호출하면 안 된다. 근거: `cmd/theora/console_settings.go:28–81`, `docs/core/design/08-providers.md:182–190`.
9. 사용량 갱신은 시작 프로젝트의 runs/model_usage/judge_usage에 묶여 있다. 다른 출처의 응답과 홈 이력도 재조회에 연결해야 한다. 근거: `cmd/theora/console/console.js.d/70-screen.js:2–14,24–39`, `cmd/theora/change_hub.go:69–86`.
10. 로그 문구와 사용량/비교 라벨은 log/settings 언어 영역에 분리돼 있다. 근거: `core/lang/en/log.json:19–22`, `core/lang/en/settings.json:56–58`, `cmd/theora/console/table.js:29`. 모양·성능 수치의 새 측정은 없다. Task 줄 수는 분할용 추정이다.
11. 미제공과 실제 0은 조회 전 생산 경계에서 이미 같아진다. codex.Usage는 존재 표식 없는 int 필드이고 Responses·Completions는 누락을 0으로 변환한다. Claude는 포인터로 읽지만 tokenCount(nil)=0으로 존재를 버린다. 따라서 조회만으로 둘을 구별한다는 가정은 깨져 있다. 근거: `core/codex/types.go:84–97`, `core/codex/stream.go:66–93`, `core/codex/completions_stream.go:27–39,75–78`, `core/claude/decode.go:13–49,120–125`.
12. 본 응답·Refresh·Tried/오류 note는 현재 숫자 Usage와 Cache.Add를 기록하며 수치별 제공 근거가 없다. 새 제공 표식이 이 형제 경로 모두를 통과해야 한다. 실제 provider fixture부터 DB·표시까지 검증하지 않고 JSON 필드를 수작업으로 생략한 Store fixture만으로는 부족하다. 근거: `core/agent/types.go:460–483`, `core/agent/look.go:114–129`, `core/agent/response_usage.go:11–17`, `cmd/theora/account_switch.go:45–54,150`.

## 2. 응답 자료와 두 캐시 지표

### 2.1 기록 단위

새 분석은 프로젝트 events가 정본이다. Store가 model_response·그 안의 Tried·note.provider_tried를 출처 + event seq + 시도 위치로 한 번씩 펼친다. 같은 비용을 runs/model_usage/Cache.Add에서 다시 더하지 않는다. 실제 응답/시도의 provider·model·account를 사용하고 현재 설정·마지막 run 모델로 채우지 않는다. Items·프롬프트·자격은 분석 질의/HTTP에 싣지 않는다. 기록 시각은 응답/실패 note의 at이며 공급자 청구 시각이나 모든 네트워크 재전송 횟수가 아니다. UI 횟수는 기록된 요청/시도 기준이다.

차원은 source, event key, at, goal/task, stage, attempt, round, provider/account/model, effort/tier, request kind/status다. 숫자는 input/cached/output/write와 쓰기 분해, prev_input 및 아래 제공 여부다. 없는 메타데이터는 미기록으로 남기고 Tried의 결손을 마지막 성공에서 복사하지 않는다. parent_run 비용은 기존처럼 부모 Goal·Task·attempt에 귀속하고 자식의 실제 구현/검토 단계는 유지한다. 부모 합과 자식 원문을 중복 합산하지 않는다. 설계 대화·회고·정리·착륙 확인·위키도 실제 기록이 있으면 포함한다.

### 2.2 수치의 생산·기록 계약

조회가 제공 여부를 추측하지 않도록 다음 사실을 decoder에서 만든다.
- codex.Usage의 기존 정수 필드는 수치 의미를 유지한다. 선택 필드 `Known *UsageKnown`을 추가한다. UsageKnown은 Input·CachedInput·Output·CacheWrite5m·CacheWrite1h의 bool 필드다. Known 객체 없음은 제공 여부를 수집하지 않은 기록/생산자, 객체 안 false는 해당 decoder에서 값이 확인되지 않음, true와 수치 0은 실제 확인한 0이다. 필드 자체가 null/누락이면 true로 만들지 않는다. 잘못된 형식은 기존 protocol 오류 정책을 따르며 정상 0으로 만들지 않는다.
- 실제 새 decoder는 응답 초기부터 빈 Known 객체를 두고, 유효 숫자를 수신한 필드만 true로 만든다. 스트림 안에서 뒤 사건이 필드를 생략했다고 앞서 받은 사실을 지우지 않고 명시적 0은 갱신한다. true 여부는 provider 이름·현재 시각·현재 옵션·숫자의 양수 여부가 아니라 실제 수신/정확한 정규화 근거로 정한다.
- Responses의 input_tokens/output_tokens/input_tokens_details.cached_tokens, Completions의 prompt_tokens/completion_tokens/prompt_tokens_details.cached_tokens를 각각 존재를 보존해 읽는다. 사용량 객체만 있다는 이유로 그 하위 필드 전부를 제공됐다고 처리하지 않는다. 미지원 쓰기 필드는 unknown이다.
- Claude는 input_tokens(비캐시)·cache_read_input_tokens·cache_creation_input_tokens와 출력·5m/1h 쓰기의 포인터 존재를 유지한다. 정규화 Input은 구성 성분이 모두 확인될 때만 Known.Input=true다. 쓰기 전체는 aggregate 필드가 있거나 5m와 1h가 모두 있어 정확히 합칠 수 있을 때만 확인된다. split 하나만 있으면 전체를 추정하지 않는다. aggregate와 둘 다 있는 split 합이 다르면 불일치로 표시하고 진짜 0으로 바꾸지 않는다.
- 쓰기 aggregate를 잃지 않도록 Usage에 `CacheWriteTotal *int`도 둔다. 포인터 0과 nil을 구별하고 전체 쓰기와 5m/1h 제공 여부를 독립 보존한다. aggregate만 받은 응답은 전체 쓰기만 표시하고 분해는 —다. 이는 분석 자료 필드이며 기존 Cache.Add 비용 합을 역으로 제공 근거로 사용하지 않는다.
- Response와 Tried가 같은 Usage를 그대로 운반한다. account 전환의 appendFailed/triedError, agent 본 응답·RefreshResponse·compaction 응답·provider_tried note가 Known/CacheWriteTotal을 버리지 않고 기존 JSON에 선택 필드로 남긴다. 새 표·숫자 기본값 변경·이전 events 재작성은 없다.
- cacheState는 이전 Usage.Known.Input의 사실도 함께 보유하고 cacheNext/CacheBasis를 통한 이어받기에서도 유지한다. 판정 기록에 `PrevInputKnown`을 추가한다. 양수 PrevInput만 있다고 확인된 분모로 승격하지 않는다. 기존 캐시 끊김 판정·실행 예산·캐시 유지 정책의 조건과 수치 합산은 변경하지 않으며 이 표식은 분석 가용성용이다.
- 원문을 유지하므로 새 판본이 기록한 선택 필드를 직전 판본이 무시해도 기존 수치 읽기가 계속 가능해야 한다. Known의 nil이나 false를 성공 writer가 임의 true로 채우지 않는다. 다수 응답을 더한 run/model_usage/Cache.Add 숫자는 개별 제공 여부의 증거가 아니다.

### 2.3 과거 기록과 가용성

Known이 없는 과거 Usage는 명시적 0과 미제공을 구별할 수 없다. 정수 JSON 키가 있거나 값이 양수라는 이유로 ‘수치별 제공 확인’ 표식을 소급 만들지 않는다. 과거 events는 수정하지 않는다. 원래 수치들은 `기록값`으로 보존·조회하고, 확인된 분석값과 별도 상태(제공 확인/미제공/제공 여부 미확인/자료 이상)를 전달한다. `Cache.Add`·runs·model_usage·다른 요청의 Known으로 결손을 채우지 않는다. 과거 PrevInputKnown도 없으면 분모 제공 여부 미확인이다.

요약·표·시간 막대의 기록 토큰 합은 계속 읽을 수 있으나 확인된 전체 사용량이라고 주장하지 않고 자료 범위와 수치별 확인 횟수를 함께 제공한다. 미확인된 0은 정상 0 토큰/0%로 표시하지 않는다. 캐시 비율은 필요한 값이 모두 확인된 표본에서만 계산하고 계산 가능 범위를 붙인다. 과거 기록만 있으면 확인된 히트·재사용은 —이며 ‘과거 수치 제공 여부 미확인’ 사유와 기록 토큰은 남는다. 표식 없는 기록과 표식이 있는 기록이 섞여도 서로의 의미를 바꾸지 않는다.

숫자 합만 받는 기존 사용량/비교 표현도 이를 확인된 캐시 0%로 승격하지 않는다. 제공 근거를 못 받는 비율은 —와 설명으로 표시하고 기록 토큰은 보존한다. 새 분석 API가 확인된 비율과 coverage를 전달할 때만 정상 지표로 표시한다. CLI 원문/기존 scalar API 수치와 내부 비용 통계는 그대로 남기되 새 분석의 ‘확인된 값’ 근거로 사용하지 않는다. 이 제약은 UI 범위를 줄이는 선택이 아니라 과거에 이미 소실된 정보의 한계다.

### 2.4 산식과 모수

- 개별 히트 = CachedInput/Input. Input과 CachedInput이 모두 확인되고 유효하며 Input>0인 표본만 비율이 있다. 집계 히트는 그 동일한 유효 표본 집합의 ΣCachedInput/ΣInput이다. 확인 안 된 CachedInput을 0으로 넣고 분모에 Input만 더하지 않는다. `hit_n/hit_m`, 분자·분모 토큰과 확인 범위를 함께 반환하며 부분이면 확인된 요청 기준임을 표시한다.
- 개별 재사용 = min(CachedInput/PrevInput,1). 캐시 읽기가 확인되고 PrevInputKnown=true, PrevInput>0인 본 응답만 유효하다. 현재 필터 안에서 이전 요청을 다시 찾지 않는다. Refresh·Tried·비교 기록 없는 응답은 재사용에서 제외한다.
- 평균 재사용 = 반올림 전 유효 개별 재사용 비율 합/유효 횟수. 토큰 크기로 가중하지 않는다. 그룹·버킷을 합칠 때 합과 횟수를 합치며 평균끼리 평균 내지 않는다. 유효한 캐시 읽기 0은 0%로 포함하고 미제공/미확인은 제외한다. N/M에서 M은 선택된 모든 기록 요청/시도 수, N은 재사용 계산 가능 수다. N=0이면 —다.
- 음수·비유한 값·Input보다 큰 CachedInput과 모순된 제공 표식은 자료 이상이며 정상 범위로 조용히 자르지 않는다. 재사용의 100% 상한만 의도된 정의다. 출력·캐시 쓰기는 히트 분자에 넣지 않는다.
- 입력 구성은 캐시 읽기와 비캐시(Input−CachedInput)이다. 둘 다 확인된 표본에만 정확한 구성을 제공하고 나머지는 미확인 구간/기록값으로 구분한다. 쓰기는 비캐시의 부분값이므로 중복해 쌓지 않는다. 쓰기 전체와 split 누락을 각각 —로 보여 준다.
- 관측 소모 분석의 x=Input+Output도 두 수치가 확인된 범위에서만 확인된 토큰으로 사용한다. 불완전한 구간을 완전한 관계 수치로 계산하지 않고 coverage/제외 이유를 남긴다.

core/store/usage_rates.go가 제공 여부를 입력으로 받는 작은 순수 산식을 소유하고 로그·집계가 공유한다. store→codex import는 추가하지 않는다. 분석 조회는 JSON의 Known/CacheWriteTotal/PrevInputKnown을 Store 자료로 투영한다.

## 3. 계정 한도 관측 이력

새 표는 quota_observations 하나다. 기존 quotas는 실행 선택용 최신 정본이다. 논리 필드는 seq, account_key, at, kind(merge/replace/error), 실제 incoming windows JSON, plan/credits/credit_state다. (account_key,at,seq) 인덱스를 둔다. 공용 Store schema에 빈 표가 생길 수 있으나 실제 수집은 기존 홈 quota writer만 한다. 가짜 프로젝트 run이나 새 DB·패키지·주기 작업자를 만들지 않는다.

SaveQuota·MergeQuota·SaveQuotaError가 최신 행과 이력 append를 같은 immediate transaction으로 commit/rollback한다. 재Open에도 순서와 값이 유지된다. MergeQuota의 changed 반환·quotas.observed_at 의미는 유지하지만 실제 동일 창을 다시 받으면 이력은 남긴다. 미수신 창을 최신 행에서 복사해 새 관측으로 기록하지 않는다. replace는 소멸, error는 실패 경계를 남기고 마지막 정상 값을 지우지 않는다. 미지원/빈 헤더를 0%로 만들지 않는다. 같은 at는 seq로 구분한다.

설치 뒤 실제 수집부터 시작하고 과거 quotas 행을 소급 삽입하지 않는다. collected_since를 제공한다. 새 표 없는 read-only는 history_available=false이고 GET이 schema를 설치하지 않는다. 읽기 오류를 빈 이력으로 바꾸지 않는다. 기존 응답 헤더·수동/포털 조회만 사용하며 추가 provider 요청·폴링·보관 기간/자동 삭제를 만들지 않는다.

## 4. 조회 조건과 API

기존 /api/usage?by=...의 scalar 경로는 중간 Task와 텍스트 사용량을 위해 유지한다. 새 화면은 mode=analysis를 명시하고 응답 기록 기준이라고 표시한다.

입력: from/to의 RFC3339 [from,to), IANA zone, hour/day/week bucket. 오늘·최근 7일·이번 달·직접 지정과, 한 계정/창에서 실제 시작·끝을 식별한 경우의 현재 주기를 제공한다. 리셋 끝에서 기간을 빼 시작을 추정하지 않는다. 브라우저 시간대·DST로 날짜 경계를 구하고 SQL은 UTC로 정규화한다.

반복 가능한 필터는 project/provider/account/model/goal/task/stage/attempt/round/effort/tier/request_kind/status다. 같은 키 OR, 다른 키 AND이며 미기록은 null, 키 부재는 전체다. Goal/Task는 출처 포함 키, project는 등록 ID만 받고 경로는 받지 않는다. project=all을 UI 기본으로 한다. by는 provider/account/model/stage/goal/task이며 필터와 별개다. 관측 창은 account+원문 label로 선택한다.

미지 키·시간대/시각·뒤집힌 범위·비양수 시도/회차·잘못된 enum·출처 키는 400이다. 값 바인딩과 고정 열 매핑을 쓰고 임의 SQL을 조립하지 않는다. 선택이 사라져도 0건 선택으로 남기고 전체로 바꾸지 않는다.

응답은 filters,total,rows,series,facets,quotas,observations,relations,coverage,sources/partial/errors,collected_since,as_of다. coverage는 지표별 확인 횟수·전체 횟수·기록값과 확인값의 차이를 포함한다. facets는 자기 필터만 제외한 전체 대상에서 구한다. 오류/미기록/미확인/0/필터 0건을 구분한다.

출처별 기존 resolver·OpenReadOnly로 직렬 조회하고 같은 출처의 total/rows/series/facets는 한 읽기 transaction·동일 event 상한을 쓴다. 전역 원자 snapshot이라고 주장하지 않고 출처별 시각·상한을 제공한다. 홈 한도·이력은 한 번만 읽는다. 실패 출처를 partial로 남기며 모든 관련 자료 실패를 0으로 보이지 않는다. GET은 provider·로그인·설정 쓰기를 하지 않는다.

events(kind,at,seq) 인덱스로 기간 후보를 먼저 줄이고 필요한 JSON 필드만 투영한다. Items를 전부 읽어 브라우저로 보내지 않는다. 스트리밍 합산과 ctx 취소를 사용한다. 점이 많으면 시간 버킷의 합/횟수/coverage로 표시하고 선택 상세는 원래 구간을 읽는다. 측정 없는 성능 상한·임의 결과 절단을 두지 않는다.

## 5. 분석과 해석 경계

추이는 같은 시간축 위아래에 토큰 막대와 계정 한도 관측을 둔다. 토큰/%를 같은 수치축으로 섞지 않는다. 실제 점과 확인된 구간만 그리며 리셋/오류/소멸에서 끊고 마지막 관측 이후를 연장하지 않는다. 주기 시작·리셋 미확인도 구별한다. 비중은 by별 가로 막대다. 캐시 그래프는 확인된 히트와 평균 재사용을 각각 켜고 끄며 각 점에 서로 다른 계산 가능 모수를 제공한다.

소모 후보 구간은 한 계정/원문 창의 연속된 직접 성공 관측 (a.at,b.at]다. from/to 안에 완전히 포함되고 양끝의 동일 미래 ResetsAt·b.at>a.at·중간 오류/소멸/하락 없음이 확인돼야 delta=b.used−a.used를 계산한다. reset 불명·경계/누락·출처/토큰 확인 부족은 제외 이유와 함께 남긴다. 범위 밖 anchor는 문맥용이며 부분 기간에 전체 delta를 배분하지 않는다. 긴 간격은 두 관측뿐이라는 사실과 간격을 표시한다.

산점도의 x는 같은 구간의 선택된 Theora Input+Output, y는 계정 전체 한도 %p다. 입력/캐시/출력·coverage를 상세에서 읽고 모델 전용 창의 적용 범위를 표시한다. 작업/모델/프로젝트 필터로 토큰을 좁혀도 계정 delta를 비례 축소하지 않는다. 다른 앱·병렬 작업 때문에 인과 비용이 아니라 같은 구간 관측이다.

환산 비율은 동일 계정/창의 유효 구간 Σdelta/Σ선택 토큰이며 구간 수·기간·계산 가능한 범위를 함께 표시하고 0 분모는 —다. 계정/다른 길이 창의 %를 합치거나 평균하지 않는다. 회귀선·소진 예측·고정 단가 추정은 없다. 잔액만 있는 API 계정은 잔액/시각/토큰을 보여 주고 없는 %·리셋·관계는 미지원이다.

## 6. 화면과 상호작용

사용자가 고른 시안의 순서: 기간·프로바이더·계정/상세 필터 한 줄 → 적용 조건 → 전체 입력·비캐시·출력·히트/부차적인 평균 재사용 N/M → 계정별 현재 한도 → 추이/소모 분석 → 상세 표. 현재 한도는 선택 기간의 토큰과 달리 ‘현재’ 정보다. 제공 여부와 지표 coverage는 기존 위계의 보조 설명/정확한 읽기에 표시하며 미확인 0을 정상 0으로 보이지 않는다. 시안 수치·임시 외국어·inline 스크립트·22px를 복제하지 않고 UI 표준 토큰·큰 숫자 규칙을 따른다.

계정/창은 촘촘한 행으로 비교하고 카드 격자를 만들지 않는다. quota 임계색·리셋 상대/절대 시각 표현을 재사용한다. 넓을 때 그래프를 나란히, 좁을 때 기존 content 안에 쌓고 고정 제어 줄은 한 줄/가로 스크롤 규칙을 따른다. 상세 필터는 지정 조건 모두의 실제 다중 선택이고 임시 ‘추가 조건’ 하나로 대신하지 않는다. 공통 table.js 정렬·경계·구성별 폭·숫자 정렬값을 사용한다.

그래프는 클릭·Tab·방향키·Enter·Space로 같은 항목을 선택하고 정확한 이름·시각·수치·모수를 상세/표에서 읽는다. 조건을 좁히면 되돌릴 칩을 남긴다. 소모 점은 구간 상세를 먼저 열어 계정 delta를 작업 비용으로 오인하지 않게 한다. 필터·집계·보기·선택·펼침·정렬·포커스·스크롤은 갱신과 뒤로/앞으로에 유지한다. generation+query key로 늦은 성공/실패를 버리고 새 조건의 자료가 오기 전 이전 값을 새 결과로 표시하지 않는다.

SSE의 관련 events/runs/model_usage와 홈 quotas/quota_observations·프로젝트 목록은 재조회 신호다. 중복 신호는 기존 수명 경계에서 합치고 타 출처도 현재 범위를 갱신한다. 이탈 요청은 취소한다. 읽기만으로 provider를 조회하지 않으며 명시적 새로고침이 필요할 때만 기존 /quota/refresh를 사용하고 엔진 꺼짐은 기존 오류로 표시한다.

작업·대화 작업 로그는 공유 요약에서 `입력 30K · 히트 33.3% · 재사용 100% · 출력 2K`처럼 구분한다. 미제공/미확인 값은 —와 이유를 두고 펼쳐 읽기에 정확한 수치/분모/제공 상태를 제공한다. 기존 aggregate만으로 가용성을 알 수 없는 사용량/비교 표현은 확인된 히트로 표시하지 않는다. 캐시 비용 절감률·연속성 진단은 별도 지표이며 바꾸지 않는다.

Jev 보조 표·외부 콘솔 링크는 유지하고 provider 구독과 분리한다. 기존 UTC 오늘/월/전체 범위를 표시하고 지원하지 않는 계정·모델 필터가 적용된 것처럼 보이지 않는다. 언어는 기존 settings·log와 새 usage 영역을 사용하며 ko 이외 en/ja/zh-Hans/zh-Hant 경로를 Task touches에 펼친다.

## 7. 원인 수정·정본·중간 상태

검토 지적 1의 공통 원인은 숫자 생산에서 필드 제공 여부가 사라지는 것이다. Responses/Completions/Claude 모두에서 보존하고 본 응답/Refresh/Tried/note·직전 입력까지 연결한 뒤 조회·집계·표시가 소비하게 한다. producer만 고치거나 Store fixture만 바꾸고 종료하지 않는다. 실제 wire→decoder→agent 기록→DB 재Open→조회/집계/로그 통합 검사를 별도 Task에 둔다.

사용자 결과와 UI·산식은 바꾸지 않는다. 새 표식은 기존 숫자와 함께 선택 필드로 게시하고 중간 Task마다 엔진이 동작하게 한다. 각 Task가 바꾼 DESIGN 절을 같은 Task에서 제자리 갱신한다. §5 SQL과 schema는 같은 Task다. 예산 파일·import 방향·독립 검토·gate·주입 시계는 유지하고 pending 다른 Goal을 완료로 가정하지 않는다. 필요한 동일 원인 확장은 record_decision으로 이유를 남긴다. 식별자/새 경로/테스트명은 DESIGN §3.2 금지 어휘를 피한다.

## 8. 제외

외부 앱 토큰 수집, 인과 비용 배분·구독 금액 환산·예측, 새 공급자/인증/폴링, 과거 events 재작성·가용성 소급 생성·과거 한도 추정, 캐시 유지/끊김/예산 정책 변경, 새 DB/패키지/외부 차트 라이브러리, 임의 JSON·프롬프트 본문 필터, 운영 데이터 정리/보관 기간은 제외한다. 숫자만 남은 과거 기록에서 실제 0을 복원하는 일도 할 수 없는 범위로 명시한다. 실제 터치·외부 사용·장기간 리셋 관측은 사후 미확인 항목으로 분리한다.

## 9. Task

1. **`usage-observation` — 응답 수치의 제공 여부를 보존한다** (~250줄). 읽을 절: 이 설계 §0·§1의 11·§2.2–§2.3, DESIGN §2.2·§3·§8.2·§8.5. 부족: 11. codex.Usage에 Known과 CacheWriteTotal 계약을 추가하고 Responses·Completions의 개별 필드 존재/명시적 0·스트림 갱신을 보존한다. 기존 수치 의미·전송·재시도 정책은 유지한다. 완료 조건 테스트: 새 TestUsageObservation에서 실제 SSE decoder/Client fixture로 사용량 전체 누락, 하위 cached 누락/null/0/양수, Input/Output 독립 누락, 뒤 chunk의 생략/명시 0과 terminal failed/incomplete를 구별한다. 기존 protocol/retry/observer 기대값은 추가 메타데이터를 반영하되 숫자·상태·호출 약속은 유지한다. 변경 허용 경로: core/codex/types.go, core/codex/usage_observation.go, core/codex/stream.go, core/codex/completions_stream.go, core/codex/usage_observation_test.go, core/codex/contract_responses_protocol_test.go, core/codex/contract_completions_protocol_test.go, core/codex/contract_provider_retry_test.go, core/codex/contract_stream_observer_test.go, docs/core/TESTS.md, docs/core/design/08-providers.md. touches: core/codex/types.go, core/codex/usage_observation.go, core/codex/stream.go, core/codex/completions_stream.go, docs/core/TESTS.md, docs/core/design/08-providers.md. DESIGN §8.2·§8.5를 제자리 갱신한다. deps: 없음. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 제공되지 않은 숫자가 기록 전에 0이 된다. 결과: 실제 0과 미제공을 정규화 응답에서 구분한다. 방법: 기존 decoder와 Usage에 수치별 제공 근거를 함께 담는다.

2. **`usage-recording` — 사용량 제공 근거를 실행 기록까지 잇는다** (~240줄). 읽을 절: 이 설계 §0·§2.2–§2.4·§7, DESIGN §2.2·§3·§5.4·§7.2·§8.5. 부족: 5·6·11·12. Claude 포인터 존재·전체 쓰기/분해·정규화 Input의 가용성을 연결하고 agent cacheState/CacheBasis·PrevInputKnown을 기록한다. 본 응답·Refresh·Tried/note에 Usage 메타데이터가 그대로 직렬화되게 한다. Cache.Add를 가용성 근거로 쓰지 않고 예산/끊김/캐시 유지 정책은 바꾸지 않는다. 완료 조건 테스트: Claude의 새 TestUsageObservation은 실제 Messages fixture의 미제공/명시 0·전체 쓰기만 있음·split만 일부/모두 있음·불일치를 구분한다. agent의 새 TestUsageRecording은 본 응답/Refresh/Tried/note JSON, 확인된/미확인 직전 입력과 CacheBasis 이어받기에서 표식을 확인한다. 변경 허용 경로: core/claude/decode.go, core/claude/usage_observation_test.go, core/claude/contract_messages_protocol_test.go, core/claude/contract_claude_stream_test.go, core/agent/types.go, core/agent/usage_recording_test.go, core/agent/contract_agent_loop_test.go, docs/core/TESTS.md, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/08-providers.md. touches: core/claude/decode.go, core/agent/types.go, docs/core/TESTS.md, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/08-providers.md. DESIGN §5.4·§7.2·§8.5를 제자리 갱신한다. deps: usage-observation. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 별도 protocol과 형제 기록 경로도 같은 정보를 잃는다. 결과: 수신한 제공 근거와 직전 분모의 근거가 JSON까지 이어진다. 방법: Claude 정규화와 기존 agent 응답 기록을 연결한다.

3. **`cache-rates` — 캐시 히트와 재사용 표시를 구분한다** (~220줄). 읽을 절: 이 설계 §0·§2·§6, DESIGN §2.2·§3·§5.4·§7.2·§8.5·§18.6·§18.8. 부족: 4·5·10·11. 제공 상태를 받는 Store 순수 산식과 로그를 연결한다. 숫자 합만 있는 기존 사용량/비교를 확인된 0%로 표시하지 않으며 기록 토큰을 보존한다. 새 정상 지표는 두 산식·분모/coverage를 구분한다. 완료 조건 테스트: 새 TestCacheRates는 100/80/0의 요청 평균 60%, 토큰 크기 차이·100% 상한 뒤 평균·반올림·미확인/유효 0을 구분한다. TestConsoleLog는 Known/PrevInputKnown이 있는 26000/8676/8700에서 히트 33.4%·재사용 100%, cached 누락과 명시 0, 표식 없는 과거 0의 —, API/SSE·대화 공유 표시를 확인한다. 기존 표/비교 계약은 자료가 없을 때의 —와 정확한 숫자 정렬을 확인한다. 변경 허용 경로: core/store/usage_rates.go, core/store/usage_rates_test.go, cmd/theora/console_log_summary.go, cmd/theora/console_event_text_test.go, cmd/theora/console_contract_test.go, cmd/theora/language_log_contract_test.go, cmd/theora/console_table_views_test.mjs, cmd/theora/console_toolbar_test.mjs, cmd/theora/console_compare_contract_test.go, cmd/theora/console/views.js.d/26-usage.js, cmd/theora/console/views.js.d/36-compare.js, cmd/theora/console/table.js, core/lang/, docs/core/TESTS.md, docs/core/design/08-providers.md, docs/core/design/18-console.md. touches: core/store/usage_rates.go, cmd/theora/console_log_summary.go, cmd/theora/console/views.js.d/26-usage.js, cmd/theora/console/views.js.d/36-compare.js, cmd/theora/console/table.js, core/lang/en/log.json, core/lang/ja/log.json, core/lang/zh-Hans/log.json, core/lang/zh-Hant/log.json, core/lang/en/settings.json, core/lang/ja/settings.json, core/lang/zh-Hans/settings.json, core/lang/zh-Hant/settings.json, docs/core/TESTS.md, docs/core/design/08-providers.md, docs/core/design/18-console.md. DESIGN §8.5·§18.6·§18.8을 제자리 갱신한다. 언어 영역: log·settings. deps: usage-recording. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 서로 다른 분모와 모호한 0이 같은 캐시 %로 보인다. 결과: 두 지표와 계산 불가 사유를 정확히 읽는다. 방법: 저장된 제공 표식과 숫자를 공유 산식·로그/표 표현에서 해석한다.

4. **`quota-history` — 실제 한도 관측을 이력으로 남긴다** (~260줄). 읽을 절: 이 설계 §0·§3, DESIGN §3·§5 본문/§5.1·§5.2·§5.5·§8.5. 부족: 3·8. quota_observations/인덱스·구간/수집 시작 조회를 추가하고 quota writer의 최신 값·incoming 관측을 같은 transaction으로 기록한다. changed/최신 시각 의미는 유지하고 read-only 설치/backfill은 하지 않는다. 완료 조건 테스트: TestQuotaHistory는 원자 rollback·재Open·동일 at 순서·동일값 관측/changed=false·부분 병합·replace 소멸·실패 뒤 마지막 정상 값·빈 미지원 헤더·과거 미생성·표 없는 read-only를 실제 임시 DB로 확인한다. TestQuotaStorage는 유지한다. 변경 허용 경로: core/store/schema.sql, core/store/quotas.go, core/store/quota_history.go, core/store/quota_history_test.go, core/store/contract_quota_storage_test.go, docs/core/TESTS.md, docs/core/design/05-storage.md, docs/core/design/08-providers.md. touches: core/store/schema.sql, core/store/quotas.go, core/store/quota_history.go, docs/core/TESTS.md, docs/core/design/05-storage.md, docs/core/design/08-providers.md. DESIGN §5 SQL·§5.1·§5.5·§8.5를 제자리 갱신한다. deps: 없음. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 최신 한도만으로 과거 소모를 알 수 없다. 결과: 수집 시점부터 정상 관측과 실패 경계를 읽는다. 방법: 홈 Store의 quota writer transaction에 이력을 함께 넣는다.

5. **`usage-samples` — 응답별 사용량을 조회 자료로 펼친다** (~290줄). 읽을 절: 이 설계 §0·§2·§4, DESIGN §2.2·§3·§5.2·§5.4·§7.2·§8.5. 부족: 2·5·6·11·12. body 없는 표본·기간/상한 조회를 만들고 본 응답/Tried/note를 한 번씩 투영한다. parent_run·at·Known/CacheWriteTotal/PrevInputKnown과 과거 기록값/미확인을 보존한다. 인덱스를 SQL 정본과 함께 추가한다. 완료 조건 테스트: TestUsageSamples는 두 모델/계정·실패 시도·Refresh·부모 귀속·동일 시각 seq·범위 경계·새 미제공/명시 0·과거 동일 숫자의 미확인을 구분하고 runs/model_usage/Cache.Add 재합산을 잡는다. 변경 허용 경로: core/store/usage_samples.go, core/store/usage_samples_test.go, core/store/schema.sql, docs/core/TESTS.md, docs/core/design/05-storage.md. touches: core/store/usage_samples.go, core/store/schema.sql, docs/core/TESTS.md, docs/core/design/05-storage.md. DESIGN §5 SQL·§5.4를 제자리 갱신한다. deps: usage-recording. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 누적 표만으로 분석 차원과 제공 여부를 알 수 없다. 결과: 과거를 바꾸지 않고 응답의 기록값·확인값·조건을 읽는다. 방법: event 후보를 먼저 거르고 필요한 JSON 필드만 투영한다.

6. **`usage-rollups` — 같은 조건으로 사용량과 캐시를 집계한다** (~280줄). 읽을 절: 이 설계 §0·§2·§4·§5, DESIGN §3·§5.2·§5.4·§8.5·§18.8. 부족: 2·5·6·11. 같은 읽기 transaction/상한의 표본에 OR/AND·그룹·시간 버킷·facets를 적용한다. 기록 토큰 합과 확인 범위, 히트의 유효 쌍 분자/분모·hit_n/m, 재사용 합/N/M을 분리하고 PrevInput을 다시 찾지 않는다. 완료 조건 테스트: TestUsageRollups는 요청별 평균과 토큰 히트 차이·상한 뒤 평균·그룹/버킷 병합·미제공/미확인/명시 0·혼합 자료의 coverage·선택 후 0건·자기 필터 제외 facets·[from,to)·DST를 검증한다. cached 미확인 요청의 Input만 히트 분모에 더하면 실패해야 한다. 변경 허용 경로: core/store/usage_rollups.go, core/store/usage_rollups_test.go, docs/core/TESTS.md, docs/core/design/05-storage.md, docs/core/design/18-console.md. touches: core/store/usage_rollups.go, docs/core/TESTS.md, docs/core/design/05-storage.md, docs/core/design/18-console.md. DESIGN §5.4·§18.8을 제자리 갱신한다. deps: cache-rates, usage-samples. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 결손과 서로 다른 모수를 합치면 비율이 왜곡된다. 결과: 같은 조건에서 합계·히트·평균 재사용의 계산 범위를 읽는다. 방법: 유효 표본 집합과 합/횟수를 유지해 마지막에 비율을 구한다.

7. **`usage-filters` — 분석 조회 조건을 명확히 검증한다** (~200줄). 읽을 절: 이 설계 §0·§4, DESIGN §3·§18.2·§18.8·§18.11. 부족: 1·7. query 파서가 기간/IANA zone/버킷·출처 포함 작업 키·모든 지정 필터·집계·창 선택을 검증한다. 필요하면 표준 time/tzdata를 사용한다. 미지 키·enum·뒤집힌 범위를 거부하고 전체/미기록을 구분한다. 완료 조건 테스트: TestUsageFilters는 정상 복수 선택/미기록·다중 출처 키와 잘못된 시각/시간대/정수/enum/경로/키를 구분한다. 변경 허용 경로: cmd/theora/usage_query.go, cmd/theora/usage_query_test.go, docs/core/TESTS.md, docs/core/design/18-console.md. touches: cmd/theora/usage_query.go, docs/core/TESTS.md, docs/core/design/18-console.md. DESIGN §18.8·§18.11을 제자리 갱신한다. deps: usage-rollups. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 조합 조건의 뜻이 모호하면 잘못 집계된다. 결과: 허용한 조건만 일관되게 수용한다. 방법: 단일 query 파서에서 검증·정규화한다.

8. **`usage-api` — 여러 프로젝트의 분석 자료를 함께 읽는다** (~280줄). 읽을 절: 이 설계 §0·§3·§4·§6, DESIGN §3·§5.2·§18.2·§18.3·§18.8·§18.11. 부족: 7·8·11. mode=analysis를 기존 출처/read-only 경계에 연결하고 출처 snapshot·조건·집계·coverage와 홈 한도/관측을 한 번 조립한다. scalar 경로·텍스트 출력·별도 Jev 범위는 유지한다. 완료 조건 테스트: TestUsageAnalysis는 두 임시 출처의 동명 작업/복수 계정·부분/전체 실패·홈 오류·옛 schema·조건 0건·가용성 coverage·비밀/Items 미노출·GET 무변경·동시 append의 출처별 일관성·ctx 취소를 확인한다. 변경 허용 경로: cmd/theora/usage_api.go, cmd/theora/usage_api_test.go, cmd/theora/console_api.go, docs/core/TESTS.md, docs/core/design/18-console.md. touches: cmd/theora/usage_api.go, cmd/theora/console_api.go, docs/core/TESTS.md, docs/core/design/18-console.md. DESIGN §18.3·§18.8·§18.11을 제자리 갱신한다. deps: quota-history, usage-filters. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 토큰은 출처별이고 한도는 계정 전체다. 결과: 수치 범위와 읽기 실패를 분리해 분석에 전달한다. 방법: 기존 resolver/read-only로 직렬 조회해 조립한다.

9. **`quota-analysis` — 토큰과 한도 변화를 관측 구간으로 비교한다** (~250줄). 읽을 절: 이 설계 §0·§3·§5, DESIGN §3·§8.5·§18.8·§18.11. 부족: 3·8·11. 순수 함수가 계정/원문 창·리셋/실패 경계와 토큰 확인 범위로 구간·제외 이유·delta·관측 비율을 만든다. 현재 주기의 실제 시작 식별 여부와 relations를 API에 연결한다. 완료 조건 테스트: TestQuotaAnalysis는 정상쌍·반복값 0·리셋/하락/실패/소멸/reset 미확인/동일 at/일부 걸친 기간·계정/창 분리·모델 범위·토큰 미확인·0 분모·부분 출처를 구분한다. 작업 토큰이 줄어도 계정 delta가 줄면 실패해야 한다. 변경 허용 경로: cmd/theora/usage_quota.go, cmd/theora/usage_quota_test.go, cmd/theora/usage_api.go, cmd/theora/usage_api_test.go, docs/core/TESTS.md, docs/core/design/18-console.md. touches: cmd/theora/usage_quota.go, cmd/theora/usage_api.go, docs/core/TESTS.md, docs/core/design/18-console.md. DESIGN §18.8·§18.11을 제자리 갱신한다. deps: usage-api. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 계정 변화를 작업 비용으로 오해하기 쉽다. 결과: 유효 구간과 한계를 보며 %p를 비교한다. 방법: 실제 관측쌍과 확인된 선택 토큰을 짝짓는다.

10. **`usage-surface` — 사용량을 시안의 요약과 상세 표로 배치한다** (~280줄). 읽을 절: 이 설계 §0·§2·§6, DESIGN §3·§14.2·§18.4·§18.8·§18.10, UI 디자인 표준 §2·§3·§5·§9와 UI/UX 원칙. 부족: 1·4·10·11. 순수 표현 함수로 요약·재사용 N/M·히트 coverage·계정 한도·상세 표·미제공/미확인/오류·별도 Jev를 배치한다. 공통 표/한도·부분 색 토큰을 사용하고 새 문구는 usage 영역이다. 완료 조건 테스트: TestConsoleUsageSurface/console_usage_surface_test.mjs는 실제 표현 함수의 조건/모수·기록값과 확인값·정렬 숫자·정확한 읽기·미확인 0과 실제 0·빈 자료/필터 0건/부분 오류를 구분한다. 모양을 자동 단언하지 않는다. 변경 허용 경로: cmd/theora/console/views.js.d/28-usage-analysis.js, cmd/theora/console/console.css.d/26-usage.css, cmd/theora/console/console.css.d/01-parts.css, cmd/theora/console_usage_surface_test.go, cmd/theora/console_usage_surface_test.mjs, core/lang/, docs/core/TESTS.md, docs/core/design/18-console.md. touches: cmd/theora/console/views.js.d/28-usage-analysis.js, cmd/theora/console/console.css.d/26-usage.css, cmd/theora/console/console.css.d/01-parts.css, core/lang/en/usage.json, core/lang/ja/usage.json, core/lang/zh-Hans/usage.json, core/lang/zh-Hant/usage.json, docs/core/TESTS.md, docs/core/design/18-console.md. DESIGN §18.8을 제자리 갱신한다. 언어 영역: usage. deps: usage-api. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 표만으로 현황과 자료 한계를 빠르게 읽기 어렵다. 결과: 선택한 시안의 위계로 실제 값과 모수를 읽는다. 방법: 표현 번들과 기존 표/한도 부품을 사용한다.

11. **`usage-charts` — 사용 추이와 소모 관계를 그래프로 읽는다** (~280줄). 읽을 절: 이 설계 §0·§2.4·§5·§6, DESIGN §3·§14.2·§18.4·§18.8, UI 디자인 표준·UI/UX 원칙. 부족: 1·4·8·10·11. SVG 조각에 공통 시간축·비중·히트/평균 재사용 추이·소모 산점도/상세를 넣는다. 실제 경계와 미확인 자료를 구분하고 키/접근 이름·정확한 모수 읽기를 제공한다. 외부 라이브러리/CSP 완화는 없다. 완료 조건 테스트: TestConsoleUsageCharts/console_usage_charts_test.mjs는 리셋/누락/가용성별 구간 분리·두 비율과 모수 차이·계정 창 분리·선택의 원본 키/기간/수치·키보드 접근을 확인한다. 색/좌표/뷰포트 sweep 단언은 없다. 변경 허용 경로: cmd/theora/console/views.js.d/29-usage-charts.js, cmd/theora/console/views.js.d/28-usage-analysis.js, cmd/theora/console/console.css.d/26-usage.css, cmd/theora/console_usage_charts_test.go, cmd/theora/console_usage_charts_test.mjs, core/lang/, docs/core/TESTS.md, docs/core/design/18-console.md. touches: cmd/theora/console/views.js.d/29-usage-charts.js, cmd/theora/console/views.js.d/28-usage-analysis.js, cmd/theora/console/console.css.d/26-usage.css, core/lang/en/usage.json, core/lang/ja/usage.json, core/lang/zh-Hans/usage.json, core/lang/zh-Hant/usage.json, docs/core/TESTS.md, docs/core/design/18-console.md. DESIGN §18.8을 제자리 갱신한다. 언어 영역: usage. deps: usage-surface, quota-analysis. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 숫자만으로 변화와 관계를 읽기 어렵다. 결과: 같은 조건의 추이/비중/소모 관계를 선택해 읽는다. 방법: 집계/coverage와 관측 구간을 접근 가능한 SVG·상세로 그린다.

12. **`usage-controls` — 분석 필터와 화면 갱신을 연결한다** (~290줄). 읽을 절: 이 설계 §0·§4·§6, DESIGN §3·§14.2·§18.2·§18.3·§18.4·§18.8·§18.11, UI 디자인 표준·UI/UX 원칙. 부족: 1·7·9·10. route를 새 mode에 연결하고 기간/출처·다중 필터·칩·집계·점 선택·뒤로/앞으로를 소유한다. query generation과 기존 route/SSE를 연결해 타 출처/홈 변경과 늦은 성공/실패·이탈을 처리한다. 완료 조건 테스트: TestConsoleUsageControls/console_usage_controls_test.mjs는 실제 이벤트→query→화면, OR/AND·그룹/필터 유지·해제·그래프 좁히기, 역순 성공/실패·복귀·타 출처/SSE·포커스/스크롤 유지·취소와 읽기만으로 refresh POST 없음까지 검사한다. 변경 허용 경로: cmd/theora/console/console.js.d/33-usage.js, cmd/theora/console/console.js.d/32-view.js, cmd/theora/console/console.js.d/68-events.js, cmd/theora/console/console.js.d/70-screen.js, cmd/theora/console_usage_controls_test.go, cmd/theora/console_usage_controls_test.mjs, cmd/theora/console_toolbar_test.mjs, core/lang/, docs/core/TESTS.md, docs/core/design/18-console.md. touches: cmd/theora/console/console.js.d/33-usage.js, cmd/theora/console/console.js.d/32-view.js, cmd/theora/console/console.js.d/68-events.js, cmd/theora/console/console.js.d/70-screen.js, core/lang/en/usage.json, core/lang/ja/usage.json, core/lang/zh-Hans/usage.json, core/lang/zh-Hant/usage.json, docs/core/TESTS.md, docs/core/design/18-console.md. DESIGN §18.3·§18.8·§18.11을 제자리 갱신한다. 언어 영역: usage. deps: usage-charts. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 필터와 갱신 없이는 정적 시안에 그친다. 결과: 조건을 유지하며 최신 분석을 조작한다. 방법: 전용 query 상태와 기존 화면 수명/SSE를 연결한다.

13. **`usage-wire` — 공급자 수치가 분석까지 이어지는지 검증한다** (production 0줄). 읽을 절: 이 설계 §0·§2·§7, DESIGN §2.2·§3·§5.4·§7.2·§8.5·§14.1·§18.6·§18.8. 부족: 11·12. TestUsageWire 하나가 로컬 httptest의 실제 Responses/Completions/Messages fixture → codex.Client/Claude preset → agent 본 요청·Refresh·계정 전환 시도 기록 → 임시 Store append/Close/재Open → 표본·집계/분석 API·로그의 생산 경로를 연결한다. 최소 구별 행은 (1) 직전 확인 입력 8000·현재 Input 10000에서 cached 누락/null 대 명시 0, (2) 양수 cached와 확인/미확인 직전 입력, (3) Claude 전체 쓰기만 있음·split 누락/명시 0, (4) 동일 숫자의 표식 없는 과거 기록이다. 미제공은 히트/재사용 N에서 제외하고 실제 0은 포함하며 M·토큰 기록값·쓰기 전체/분해·로그의 —/0%가 각각 맞아야 한다. 기록 후 재Open한 JSON의 제공 표식을 직접 대조한다. DB JSON 수작업만으로 새 제공 여부 사례를 만들지 않는다. 과거 해석용 행만 과거 형식 fixture를 쓴다. 프로세스 실행·외부 network·운영 자격은 없다. 변경 허용 경로: cmd/theora/usage_wire_test.go, docs/core/TESTS.md. touches: docs/core/TESTS.md. deps: cache-rates, usage-rollups, usage-api. checks: []. 전체 검사는 gate가 한다.

brief — 이유: 손으로 만든 조회 fixture는 생산 단계의 정보 소실을 놓친다. 결과: 실제 0과 미제공이 저장 후 로그/평균까지 다르게 해석됨을 확인한다. 방법: 실제 protocol decoder와 agent/Store를 한 임시 경계 검사로 연결한다.

모든 일반 Task에 의존하는 마지막 goal-review는 등록 때 엔진이 자동 추가한다. 이 초안에는 직접 넣지 않는다.


## 공통 gate 수리 선행
사용자의 막힌 Task 확인·대응 요청에 따라 -trimpath의 도구체인 루트 누락은 별도 policy-toolchain/policy-root Task에서 고친다. 이 선행이 done된 통합 head에서 기존 후보 변경을 보존해 재시도한다. 원래 제품 범위·단언·gate·독립 리뷰는 유지한다. advisor/question-guidance, usage-analysis/quota-analysis, usage-analysis/usage-surface는 이 선행을 소비한다.
