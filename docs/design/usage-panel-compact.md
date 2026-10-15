# 사용현황 패널을 압축한다 (usage-panel-compact)

## 0. 결과

사용자 요청(2026-10-15): 사이드바 한도 패널의 세로 길이와 중복 정보를 줄인다. 사용자는 이 초안을 리뷰하고 PASS이면 Goal을 등록하도록 승인했다. 구현·완료 상태는 로컬 Goal 카드에서 확인한다.

- 제목은 `사용현황`. 새로고침 버튼을 없애고 닫힘→열림 때 기존 `/quota/refresh` 경로로 한 번 조회한다. 열린 상태의 재렌더·선택 변경은 조회를 반복하지 않는다. 조회 중 중복 요청과 엔진 정지 상태도 기존 제약을 지킨다.
- Provider별 제목을 한 번 표시하고 그 아래 계정들을 순위대로 묶는다. 계정마다 provider와 내부 key를 다시 쓰지 않는다.
- 계정은 각진 행과 얇은 구분선으로 표시한다. 둥근 중첩 카드·큰 간격·불필요한 빈 오류 단락을 없앤다. 선택은 배경으로 표시하고 키보드 선택과 포커스를 보존한다.
- 정상 `사용 중`, `대기`, `연결됨` 문구는 제거한다. 연결 안 됨·거부·소진·조회 오류 및 계정 설정으로 가는 동작은 유지한다.
- 계정명과 접힌 요약에 이메일 마스킹 적용: local part 앞 2자 이하와 `***`, 도메인은 유지한다. 1~2자 local part도 전체가 드러나지 않게 최소 1자를 숨긴다. 이메일이 아닌 별칭은 보존한다. 표시용 title/접근성 이름에도 원 이메일을 노출하지 않는다. 서버의 식별자·계정 데이터는 변경하지 않는다.
- 플랜과 크레딧은 작은 보조 줄 하나에 넣는다. 숫자 크레딧은 소수점 아래를 버리고 천 단위 구분자를 적용한다(62400.651 → 62,400). 0과 정보 없음은 구별하며 기존 무제한 등 비숫자 의미를 보존한다. 실제 잔액·라우팅 판단은 바꾸지 않는다.
- 창마다 기간과 정수 사용률, 얇은 바, 하단 왼쪽 남은 시간/오른쪽 `MM/DD HH:mm`를 표시한다. 남은 시간과 일시는 같은 시각을 기준으로 계산한다. 전체 날짜는 title에 제공한다.
- 지난 리셋은 패널 열기 재조회에서 받은 최신 다음 리셋 시각으로 교체한다. API가 여전히 과거 시각을 주거나 새 값이 없으면 `갱신 대기`와 `—`를 표시한다. 알려지지 않은 다음 시각을 창 라벨로 추정해 확정값처럼 표시하지 않는다. 엔진 정지·조회 실패는 짧게 구별한다.
- 관측 시각은 패널 하단이나 계정 보조 정보에 작게 유지한다. 오류가 없을 때 오류용 공간은 만들지 않는다.

## 1. 부족한 것

1. `console.js quotas()`가 새로고침 버튼과 계정별 긴 카드들을 만든다. 재렌더 때 details DOM을 교체하므로 toggle 이벤트의 중복 요청을 방지해야 한다.
2. `views.js quotaDetails()`가 provider·key·상태를 중복 표시하고 원 이메일과 소수 크레딧을 노출한다.
3. `quotaWindows()`의 `resetText()`는 과거 시각을 계속 노출하고, 남은 시간과 날짜를 한 텍스트로 합친다. `resetText()`는 계정 설정 표도 사용하므로 패널 변경이 설정 표를 의도치 않게 바꾸지 않도록 한다.
4. `console.css`의 패널·선택 카드·quota-window 간격과 둥근 테두리를 줄여야 한다.

## 2. Task

### compact-panel — 사용현황 패널 표시와 열기 조회를 수정한다

읽을 것: 본 설계 §0~2, DESIGN §3(`docs/core/design/03-budgets.md`), §17.11-2~3(`docs/core/design/17-11-console.md`), §17.24의 사이드바, §17.37의 공유 quotaCells/resetText 계약, §17.39-5.

구현은 기존 `quotas`, `refreshQuota`, `quotaDetails`, `quotaWindows`와 CSS를 수정한다. 새 dependency·계정 API·DB migration·provider 호출 경로를 추가하지 않는다. 생산 변경 예상 약 120~180줄. 전체 검사는 gate가 한다.

변경 허용 경로:
- `cmd/theora/console/console.js`
- `cmd/theora/console/views.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console_usage_panel_test.go`
- `cmd/theora/console_usage_panel_test.mjs`
- `cmd/theora/console_polish_test.go`
- `cmd/theora/console_view_test.go`
- `cmd/theora/console_tidy_test.go`
- `docs/core/design/17-11-console.md`
- `docs/core/design/17-24-console-layout.md`

touches: `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `docs/core/design/17-11-console.md`, `docs/core/design/17-24-console-layout.md`. deps: 없음.

완료 조건:
- 두 provider·복수 계정·복수 창 fixture에서 묶음, 정렬, 원 이메일 미노출, 키보드 선택을 확인한다.
- 짧은 이메일, 별칭, 0/소수/비숫자 크레딧, 미래/경계/과거/누락 리셋을 실제 JS 실행으로 검증한다.
- 닫힘→열림은 refresh 1회, DOM 재렌더·선택·열린 상태 유지·조회 중 반복 열기는 중복 0회, 정상 완료 뒤 다시 열면 새 조회 1회, 정지 엔진은 POST 0회임을 실행 검증한다.
- refresh 실패/시간 초과 후 다시 열기, 스크롤·포커스 유지와 연결 안 됨 안내를 검증한다.
- `TestQuotaListControls`, `TestQuotaResetText`, `TestConsoleAccountQuotaCards` 등 영향을 받는 기존 계약을 맞춘다. 문자열 검사만으로 이벤트 검증을 대신하지 않는다.
- 실제 브라우저 렌더링(1440×900과 390×844, light/dark, 좁은 화면에서 패널·이메일·리셋 줄 잘림 없음, 같은 두 계정/총 세 창 fixture의 기본 높이 내 표시)은 agent 실행 환경에 브라우저가 없으므로 착륙 뒤 운영자가 실제 콘솔에서 확인한다. Task는 위 동작을 실제 console.js를 실행하는 Node DOM fixture로 검증하고 제출 요약에 "실제 브라우저 layout 미확인 — 착륙 뒤 운영자 확인"을 적는다. 리뷰는 이 렌더링의 미실행을 결함으로 보지 않는다.

brief — 왜: 현재 카드는 중복 설명과 큰 간격 때문에 사용량 비교가 어렵다. 무엇을: provider별 밀도 높은 사용현황 패널과 열기 자동 조회. 어떻게: 기존 표시 함수·이벤트·CSS를 수정하고 fixture 동작과 두 viewport를 검증한다.

## 3. 시안과 승인

정적 검토 시안: `.theora/evidence/usage-panel-compact/preview.html`. 가상 계정·시각·사용량이며 제품 동작을 구현한 것이 아니다.

사용자 승인(2026-10-15): “응. 초안 리뷰해보고 패스하면 골 등록하자.” 독립 초안 리뷰 PASS 뒤 단일 Task Goal로 등록한다. 구현·독립 리뷰·gate·착륙은 Theora 엔진이 수행한다. 외부 모델 리뷰는 별도 사용자 요청 없이 시작하지 않는다.
