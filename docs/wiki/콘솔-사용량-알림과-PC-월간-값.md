---
description: 어느 등록 프로젝트의 사용량 커밋이든 콘솔의 PC 전체 Jev 이번 달 값이 모든 출처 snapshot에서 갱신되는 경로(usage.pc 알림, judgeSpend 비교 재사용, 사용량 화면 다시 그리기)
---

# 콘솔 사용량 알림과 PC 월간 값

콘솔은 판정기(Jev)의 **PC 전체 이번 달 금액**(`PC 전체 · 이번 달 (UTC)`, 한도 %, `한도 도달` 상태)을 왼쪽 아래 메뉴의 사용현황 묶음(`web/src/shell/SideMenu.tsx`의 `UsageMenuSection`)과 사용량 화면 Jev 칸에 그린다. 이 값은 등록된 모든 프로젝트의 DB에서 계산되므로, 어느 프로젝트가 판정 사용량을 기록하든 화면 값이 다음 `rows`로 바뀌어야 한다. 이 페이지는 그 경로와 이유를 설명한다. 바탕 개념은 [[콘솔]]의 SSE 갱신, [[교훈-판정기-회고]]의 판정기, [[저장소-Store]]의 `usage` 표다.

## 값이 만들어지는 곳

- `judgeView`(`cmd/theora/judge_usage.go`)가 출처 board snapshot의 `judge` 행을 만든다. 모든 출처의 `judge` 행이 같은 PC 값을 싣는다.
- 사용량 칸의 원천은 `judgeSpend`가 한 번에 읽는 `judgeSpending`(자기 DB의 `store.JudgeTotals`, Jev 설정이면 `jevMonth`의 PC 이번 달 금액과 읽기 성공 여부)이다. `judgePCMonth`가 이 값으로 `pc_month_cost`·`percent`·`cap`·`status`(`미확인`·`한도 도달`)를 채운다. CLI `theora usage`도 같은 행 모양을 쓴다.
- `jevMonth`(`cmd/theora/jev_spend.go`)는 `projects.json`의 등록 프로젝트 DB를 읽기 전용으로 열어 이번 달 판정 `estimated_usd`를 더한다. 같은 물리 경로는 한 번만 센다. 엔진의 판정 허용 판단(`jevCall.admit`)은 이 알림 경로와 별개로 부를 때마다 `jevMonth`를 새로 읽는다.
- `jevMonth`가 더하는 `estimated_usd`는 보고된 입력이 있는 요청 행에만 값이 있다(미보고 요청 행은 NULL, `uicheck`의 Jev 요청도 같은 프로젝트 DB에 행을 남겨 합계에 든다 → [[판정-사용량-요청-단위]]).
- 판정이 아닌 사용량 행(모델 응답 등)은 `estimated_usd`가 없고 `JudgeTotals`·`JudgeMonthUSD`가 `kind='judge'`만 세므로 `judge` 행을 바꾸지 않는다.

## 알림이 닿는 범위

원인은 값의 의존 범위(모든 프로젝트)와 알림 범위(자기 프로젝트)가 어긋난 것이었다. 지금은 다음과 같다.

- 모든 사용량 쓰기는 store 커밋 훅이 표 이름 `usage`로 알리고(`core/store/changes.go`), 엔진·UI 두 프로세스 모두 `changeHub.receive`(`cmd/theora/change_hub.go`)에 모인다.
- `changeHub.projectChange`는 경로가 같은 출처에 원래 표 이름을 그대로 보내고, `usage`가 들어 있으면 **다른 모든 출처**에 `screenChange(<id>, ["usage.pc"])`를 보낸다. 판정 기록 경로에 따로 분기를 두지 않는 이유는 알림이 표 이름만 싣기에 판정 행과 모델 응답 행을 구별할 수 없고, 모든 쓰기가 이 한 곳을 지나기 때문이다.
- 다른 출처에 `usage`를 그대로 보내지 않고 `usage.pc`라는 이름을 쓰는 이유: `usage`가 `tables`에 실리면 화면의 `readPanelsOnce`(`70-screen.js`)가 사용량 분석 화면(`/api/usage`)을 쓰기 하나에 출처 수만큼 다시 읽는다. `usage.pc`는 화면 패널 표에 없어 화면 읽기를 만들지 않는다(`inbox.hidden`·`run.state`와 같은 종류의 이름).
- 사용량 분석 화면 자체는 기록한 출처의 `tables` `["usage"]` 하나로 다시 읽는다(`/api/usage`의 `usageSourceRollup`이 모든 출처를 읽는다). `tasks` 같은 다른 표 알림은 지금처럼 그 출처에만 간다. 홈·`login`·`projects` 알림은 이미 모든 출처에 간다.

## board 재사용 판단

`screenSource.snapshot`(`cmd/theora/screen_rows.go`)은 알림마다 board를 다시 만들지 않고 `screenReuseBoard`로 재사용을 판단한다.

- 재사용할 수 있는 표 이름은 `events`·`usage`·`usage.pc`·`repo`뿐이다(`screenBoardUnchanged`). 그 밖의 표, 새 `note` 이벤트, 날짜 바뀜, 저장소 주소 변경은 board를 다시 만든다.
- `usage`나 `usage.pc`가 든 알림이면 그 출처 설정(`projectJudge`)으로 `judgeSpend`를 읽어 `screenView.spend`(화면에 보내지 않는 출처 상태)와 같을 때만 재사용한다. 지난 요청 수만 비교하던 방식은 다른 프로젝트의 판정을 보지 못했다.
- `judgeSpend`는 board보다 먼저 읽는다(cursor와 같은 순서). 그 사이의 동시 쓰기는 다음 알림에서 한 번 더 다시 만들 뿐 사라지지 않는다.
- **판정기 가용성은 조회하지 않는다.** `judgeView`를 알림마다 부르면 chat 판정 설정에서 `judgeActive`가 모델 응답마다 엔진 `?judge` 연결을 만들고, 그 실패가 board 읽기 실패로 SSE를 끊는다. 가용성 변화는 `login`·`run.state` 알림이 board를 다시 만드는 경로가 맡는다.
- 값이 같으면 board도 `rows`도 없다. 다르면(판정 기록) 출처마다 board를 다시 만들어 `judge` 행이 `rows`로 간다.

비용: 사용량 커밋 하나마다 stream이 열린 출처마다 설정 파일 읽기, 자기 DB `JudgeTotals`, Jev 설정이면 `jevMonth`의 등록 DB 열기·합계 쿼리를 한다. 네트워크와 엔진 연결은 없다. 출처 N개면 커밋 하나에 DB 열기가 N×N회로 늘어난다는 점은 설계에서 인정한 비용이다. 프로젝트별 금액 캐시는 월 경계·등록 변경·읽기 실패 무효화가 필요해 하지 않았고, 출처가 늘어 비용이 문제가 되면 다시 정한다.

## 화면

사용량 화면(`web/src/screens/usage/UsageScreen.tsx`)과 사용량 패널(`UsagePanel.tsx`)은 Jev 줄의 `judge`를 `/api/usage` 응답이 아니라 `useUsageHome()`이 읽는 현재 출처 snapshot에서 가져온다. 그래서 현재 출처의 `rows`가 `judge.pc_month_cost`를 바꾸면 `/api/usage` 요청 없이 Jev 칸이 바뀐다(`UsageScreen.test.tsx`가 `rows` 한 번으로 Jev 칸이 바뀜을 본다). 이전 화면에서는 다른 출처의 `tables`로 시작한 사용량 다시 읽기가 `rows`보다 먼저 끝나면 Jev 칸이 다음 그리기까지 낡을 수 있어 이 읽기 길을 따로 고쳤다.

## 하지 않은 것

- 출처마다 자기 프로젝트 금액만 싣고 화면이 합산하기: 한도 %·`한도 도달` 판정이 JS에 중복되고 다른 출처가 붙기 전 첫 화면은 합을 모른다.
- PC 값을 시작 출처에만 싣기: 출처 snapshot마다 `judge`가 있다는 계약을 바꾸는 별도 결정이다.
- 알림마다 `judgeView` 행 전체 비교: 위의 가용성 조회 문제.
- 설정·키·켜기 변경 알림, provider 계정 선택은 이 경로와 무관하다(설정 변경은 이미 `login`).

## 근거 테스트

`cmd/theora/screen_rows_contract_test.go`의 `caseScreenBoardReuse`(`PC usage unchanged`·`PC judge changed` 포함), `cmd/theora/console_judge_contract_test.go`·`cmd/theora/run_contract_test.go`(`usage.pc` 알림과 `rows`), `cmd/theora/jev_spend_test.go`(`judgeSpend`), 화면은 `web/src/screens/usage/UsageScreen.test.tsx`. 실제 운영에서 다른 프로젝트 판정 기록 뒤 값이 바뀌는지는 이 위키 작성 시점에 확인하지 못했다.

docs/core/DESIGN.md §18에 같은 규칙이 한 문장으로 적혀 있다.
