---
description: 응답 기록의 사용량과 캐시 지표, 계정 한도 관측 및 콘솔 분석 조회의 현재 구조와 해석 경계를 설명한다
---

# 사용량과 한도 분석

사용량 화면은 선택한 Theora 응답 기록을 필터·집계해 토큰과 두 캐시 지표를 보여 주고, 별도의 계정 전체 한도 관측과 비교한다. 요청의 청구 비용이나 외부 앱 사용량을 추정하는 기능은 아니다. 설계와 선택 이유는 `docs/design/usage-analysis.md` §2–§6, 저장·콘솔 정본은 `docs/core/design/05-storage.md`와 `docs/core/design/18-console.md`에 있다. 저장 경계는 [[storage-sqlite]], 호출 하나가 행 하나인 사용량 표의 쓰기·읽기는 [[usage-table]], 화면·갱신 공통 경계는 [[console-ui]], 계정은 [[providers-and-accounts]]를 본다.

## 제공 근거에서 표본까지

- `core/codex/usage_observation.go`의 `observe`는 실제 수신한 입력·출력·캐시 읽기의 존재를 `Usage.Known`에 기록한다. `core/claude/decode.go`의 `messageUsage.normalized`는 비캐시 입력·읽기·쓰기 전체를 합쳐 Input을 만들고 세 성분이 확인된 경우에만 Input을 확인된 것으로 표시한다. 저장되는 쓰기는 5분·1시간 두 열이고 합계 열(`CacheWriteTotal`)은 없다. "쓰기" 집계는 두 열의 합이며 둘 중 하나라도 NULL이면 미제공이다 (`addWrite`).
- `core/agent/cache_observation.go`의 `cacheNext`, `cacheRecord`, `storedResponse`는 응답과 직전 입력의 제공 근거 `PrevInputKnown`을 기록에 잇는다. 이는 분석 가용성 정보이지 캐시 유지 정책의 변경이 아니다.
- 표본의 원천은 events를 펼친 결과가 아니라 `usage` 표다. `AppendEvent`가 응답·`Tried`·`provider_tried`마다 행을 같은 transaction에서 써 두며(쓰는 방법과 열의 의미는 [[usage-table]]), `core/store/usage_samples.go`의 `UsageSamples`는 `kind<>'judge'` 행을 `owner_run`의 `runs`와 조인해 attempt·round를 얻고 stage는 행 자신의 것을 쓴다. 응답·시도 자체의 provider/model/account를 쓰고 누적 합산을 다시 하지 않는다. 투영에는 Items·프롬프트·오류 본문이 없다. 시각은 기록 시각이며 모든 네트워크 재전송이나 공급자 청구 시각을 뜻하지 않는다.
- 표본의 토큰 수(`SampleUsage`)는 `*int64`다. NULL은 provider가 그 수치를 주지 않았다는 뜻(미제공)이고, 값 0은 확인된 0이다. 저장 단계에서 응답 JSON의 `Known` 표식이 있으면 값, 없으면 NULL로 줄어(`insertEventUsageSQL`) 예전의 없음/false/true/이상 4상태는 표본에 없다. 음수 같은 값 이상은 집계에서 자료 이상(`invalid`)이 된다 (`usageRateReason`, 로그의 `consoleUsageConsistent`). 과거 숫자만으로 제공 근거를 소급 생성하지 않는다.

## 두 캐시 지표와 집계

`core/store/usage_rates.go`의 `CacheHit`, `CacheReuse`, `CacheRateTotals`를 로그와 집계가 공유한다. 분석 화면의 사유는 `missing`(미제공), `invalid`(자료 이상), `zero`(분모 없음), `request_kind`(본 응답 외 요청)뿐이다. 사용량 분석에는 생산자가 없는 `unknown` 사유를 두지 않으며 측정 문구도 "확인 n/N · 미제공 · 자료 이상"이다(`views.js.d/28-usage-analysis.js`의 `usageMeasureText`).

- 히트는 확인된 유효 쌍의 캐시 읽기 / 이번 전체 입력이다. 집계 히트는 같은 유효 표본의 읽기 합 / 입력 합이다. 입력이 0이거나 읽기가 입력보다 크면 정상 비율이 아니다.
- 재사용은 확인된 캐시 읽기 / 확인된 직전 입력이며 최대 100%다. 본 응답만 대상으로 하고 Refresh·Tried는 제외한다. 평균은 계산 가능한 요청별 비율의 산술평균이지 토큰 가중 평균이 아니다. 그룹을 합칠 때 비율의 합과 횟수를 합친다.
- `core/store/usage_rollups.go`는 기록값과 확인값, 확인·미제공·이상 횟수, 히트 분자/분모와 재사용 합/횟수를 따로 보관한다. 두 지표의 N/M은 각각 계산 가능한 횟수 / 선택된 전체 기록 요청·시도 수다. 유효한 읽기 0은 포함하고 확인되지 않은 값은 0%로 승격하지 않는다.

작업·대화 로그는 `cmd/theora/console_log_summary.go`의 `consoleModelFields`와 `consoleUsageText`로 두 지표와 사유를 만든다. `cmd/theora/console/console.js.d/52-log.js`의 `addEventUsage`와 `showEventBody`는 정확한 수치와 분모·사유를 펼친 일반 텍스트에도 둔다. native title의 hover만이 유일한 읽기 경로가 아니다.

## 조회와 시간 경계

`cmd/theora/usage_api.go`의 `/api/usage`는 기존 scalar 조회를 유지하고 `mode=analysis`를 분석 경로로 보낸다. `cmd/theora/usage_query.go`가 RFC3339 기간 `[from,to)`, IANA 시간대, hour/day/week, 집계 기준과 필터를 검증한다. 기본은 최근 7일이다. 같은 키의 여러 값은 OR, 다른 키는 AND이며 `null`은 미기록, 키 부재는 전체다. `project=all`만 프로젝트 전체 표식이며 다른 차원의 실제 `all`은 값이다. Goal·Task는 출처 ID를 포함한다. 비양수 attempt/round는 거부되고 저장된 0은 `usageOrdinal`에서 미기록으로 투영된다.

`UsageRollups`는 `UsageSamples`의 한 읽기 transaction 안에서 total·그룹·시간 series·facets를 만든다. facets는 자기 차원의 필터만 제외하고 세며 선택된 값이 사라져도 0건 선택을 남긴다. `usageBucket`은 시간대의 지역 시계로 시/날짜/월요일의 시작을 `time.Date`로 만든다. 이 경계를 건너뛰거나 반복하는 시간대에서 가까운 시각을 찾지 않는다(예전의 별도 DST 바구니 계산은 없어졌다). Store 조회의 시간 경계는 포인터다. nil만 무제한이고 명시적 영 시각도 유효하다. 초 단위 저장값에 대한 소수 초 경계는 `quotaHistoryBound`가 다음 정수 초로 올려 하한과 상한 비교를 보존한다 (`core/store/quota_history.go`, `usage_samples.go`).

분석 API는 등록된 각 출처를 읽기 전용으로 열어 직렬 집계하고 출처별 상한·시각·오류와 `partial`을 반환한다. 출처 전체가 동시에 고정된 snapshot은 아니다. 홈의 현재 quota와 이력은 한 번 읽으며 읽기 실패를 0으로 바꾸지 않는다. GET은 provider를 호출하거나 설정·DB를 쓰지 않는다. 출처 구조는 [[console-ui]]와 [[console-route-contract]]에 이어진다.

## 한도 이력과 관측 관계

`core/store/quotas.go`의 `SaveQuota`, `MergeQuota`, `SaveQuotaError`는 최신 `quotas`와 `quota_observations` 추가를 같은 transaction에 둔다. 같은 값의 merge도 실제 들어온 관측을 남기되 최신 행의 변경 의미는 유지한다. 이력은 실제 incoming 창만 담고 replace의 창 소멸과 error를 경계로 남긴다. `QuotaHistory`는 같은 시각을 seq로 정렬하고 수집 시작 시각을 제공한다. 과거 최신값을 소급해 이력으로 기록하지 않는다. 표는 `schema.sql`에 있으므로 "표가 없는 옛 DB"를 따로 다루지 않으며, 판본이 맞지 않는 프로젝트는 읽기 전용 열기 자체가 거부되어 출처 오류가 된다([[storage-sqlite]]).

`cmd/theora/usage_quota.go`는 한 계정과 원문 창의 연속 관측 `(a.at,b.at]`에 선택된 토큰을 붙인다. 동일한 미래 리셋, 증가하는 관측 시각과 사용률, 기간 전체 포함, 오류·소멸 부재가 필요한 경계다. 부분 출처·토큰 제공 미확인·범위 불명 등도 관계 계산에서 사유와 함께 구별한다. 주기 시작은 실제 리셋 관측으로 식별될 때만 쓰며 창 길이에서 추정하지 않는다. 관계의 x는 확인된 선택 Theora 입력+출력, y는 계정 전체 한도 변화 %p다. 프로젝트·작업 필터로 토큰을 좁혀도 계정 변화를 비례 배분하지 않는다. 외부 앱이나 병렬 작업이 있을 수 있으므로 인과 비용·예측이 아니다.

## 화면과 수명

`cmd/theora/console/console.js.d/33-usage.js`는 `/usage`와 `/usage-view`의 기간·다중 필터·칩·집계·그래프 선택을 query에 담는다. `projectQuery:false`로 보드의 단일 프로젝트 문맥과 분리한다. 재조회는 generation, query key, 주소와 화면 serial을 대조해 늦은 응답을 버리고 조건이 바뀌면 이전 결과를 새 결과로 표시하지 않는다. 항목 포커스는 차원뿐 아니라 원본 값 `data-usage-value`로 복원한다. `cmd/theora/console/table.js`의 `orderScope:'page'`는 분석·Jev 정렬을 보드 프로젝트 초기화와 분리한다.

`cmd/theora/console/views.js.d/28-usage-analysis.js`는 요약·현재 계정 한도·상세 표와 기록값/확인값 설명을, `29-usage-charts.js`는 추이·비중·두 캐시율·계정 창별 관계 SVG와 선택 상세를 그린다. 그래프는 키보드와 클릭으로 선택하고 정확한 읽기 목록을 제공한다. Jev(판정 호출)는 시작 프로젝트의 `kind='judge'` 행을 UTC 오늘·이번 달·전체 범위로 별도 표시하며 분석 필터가 적용된 것처럼 취급하지 않는다. 판정 행은 분석 집계에 넣지 않으며(`request_kind` 선택지에도 없다) 판정 화면의 requests는 호출 수(`COUNT(*)`)다 ([[judge-service]]). `70-screen.js`의 사용량 패널은 `events`·`runs`·`usage`·홈 quota 이력 등의 SSE 표 신호를 재조회 신호로 쓰며 지운 `judge_usage`를 구독하지 않는다.

## 검증 범위

`core/store/usage_rollups_test.go`, `core/store/quota_history_test.go`, `cmd/theora/usage_api_test.go`, `cmd/theora/usage_wire_test.go`, `cmd/theora/console/console_usage_controls_test.mjs` 등에 각각 시간·제공 상태·API·생산 경로·화면 조작 계약이 있다. 리뷰 자료는 소수 초 양쪽 경계, 제공 표식과 누락 숫자의 모순, 다중 선택 포커스와 프로젝트 정렬 수명, 0 시도·회차를 특히 점검한 것으로 기술한다. 이 위키 작업에서 테스트를 실행하지 않았으며 설계가 요구한 착륙 뒤 화면 캡처와 실제 터치·외부 사용·장기간 리셋 관찰의 수행 여부는 확인하지 못했다.
