# 실시간 진행 설명을 라벨 하나 아래 한 덩어리로 붙인다 (stream-label)

## 0. 결과

사용자 요청(2026-10-20): G-237 stream-summary 착륙 뒤 설계 대화의 실시간 영역에 생각 요약이 잘 흐른다. 그런데 요약마다 `진행 설명` 라벨과 위아래 여백이 붙어 영역이 길게 늘어진다. 사용자 결정: 요약은 지금처럼 다 쌓고, 라벨은 한 번만 두고 여백을 줄여 한 덩어리로 붙인다.

- 이어진 진행 설명 항목들 위에 `진행 설명` 라벨이 한 번만 보인다. 그 아래 요약들은 짧은 간격으로만 떨어져 한 덩어리로 붙는다.
- 각 요약 끝의 빈 줄(provider가 붙이는 `\n\n` 같은 끝 공백)은 화면에 높이를 만들지 않는다.
- 답 후보(`답변 작성 중 · 미확정`)는 지금처럼 자기 라벨을 가진다.
- 첫 진행 설명이 reset으로 빠지면 남은 첫 항목 위에 라벨이 보인다. 한도에 닿은 항목은 그 항목 자리에 `미리보기 한도 도달`을 보인다.
- 확인: 실제 `design.js`를 실행하는 콘솔 테스트에서 진행 설명 셋이면 보이는 `진행 설명` 라벨이 하나이고, 끝 빈 줄이 표시 text에 없으며, 첫 항목 reset 뒤에도 라벨이 하나이고, reply 라벨은 그대로다.

### 관측 (2026-10-20, 이 세션의 코드·화면 확인)

- `cmd/theora/console/design.js` `foldStream`은 항목마다 `<small>`(라벨)과 `.design-stream-text`를 만들고, commentary면 `진행 설명`을 쓴다.
- `cmd/theora/console/console.css`: `.design-stream-item{margin:10px 0}`, `.design-stream-text{white-space:pre-wrap}`. Claude 요약은 끝에 빈 줄을 달고 오므로(run 7579 thinking 원문) pre-wrap에서 빈 줄이 높이로 남는다.
- 사용자 스크린샷: 요약 세 개에 라벨 세 개, 항목 사이 큰 간격.

## 1. 부족한 것

1. 이어진 진행 설명마다 라벨이 반복된다.
2. 항목 여백과 끝 빈 줄이 덩어리를 벌린다.

## 2. Task

### stream-label — 이어진 진행 설명은 라벨 하나와 짧은 간격으로 붙인다

읽을 것: 본 설계 §0~2, DESIGN §20.8의 화면 문단(`docs/core/design/20-design-chat.md`의 "화면은 이 내용을 `미확정`으로 구분하고…"), `docs/core/ui-design-standard.md`(색·글꼴 토큰).

- `foldStream`에서 항목이 더해지거나 바뀌거나 reset으로 빠질 때마다 남은 항목을 순서대로 보고 라벨을 다시 정한다. 바로 앞 항목도 commentary인 commentary는 라벨 text를 비우고(한도 도달이면 `미리보기 한도 도달`만) 그 항목에 `design-stream-cont` class를 단다. 첫 commentary와 reply 항목은 지금 라벨을 쓴다. 라벨 상태를 항목에 따로 기억하지 않고 매번 순서로 정한다. 콘솔 테스트의 DOM은 CSS 선택자를 계산하지 않으므로 형제 선택자만으로 숨기지 않는다.
- CSS: 빈 라벨(`.design-stream-item>small:empty`)은 높이를 만들지 않는다. 항목 여백을 위쪽 하나로 바꾼다: `.design-stream-item`은 `margin:10px 0 0`, `.design-stream-cont`는 `margin-top:4px`. 위아래 여백이 겹쳐(margin collapse) 10px로 남지 않게 하려는 것이다. 영역 바닥 여백은 `.design-stream`의 기존 여백이 맡는다.
- 표시 text는 끝 공백(빈 줄 포함)을 잘라 그린다. 저장된 `item.text`는 자르지 않는다. 이어 오는 append가 앞 공백 뒤에 붙어야 하기 때문이다.
- note·SSE·store·엔진은 바꾸지 않는다. 생산 변경 예상: JS 약 8~12줄, CSS 2~3줄.

테스트:
- `cmd/theora/console_assistant_test.mjs`의 stream 검사에 더한다: commentary 셋(끝에 `\n\n`가 있는 것 포함)에서 보이는 `진행 설명` 라벨이 하나, 표시 text에 끝 빈 줄이 없음, 첫 commentary reset 뒤에도 보이는 라벨 하나, reply 항목의 `답변 작성 중 · 미확정` 라벨은 그대로. 보이는 라벨은 text가 빈 아닌 `<small>`로 센다.
- 전체 검사는 gate가 한다.

DESIGN:
- §20.8 화면 문단에 "이어진 진행 설명은 라벨 하나 아래 짧은 간격으로 붙이고 표시할 때 끝 공백을 자른다. 답 후보는 자기 라벨을 가진다"를 더한다.

변경 허용 경로:
- `cmd/theora/console/design.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console_assistant_test.mjs`
- `docs/core/design/20-design-chat.md`

touches: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `docs/core/design/20-design-chat.md`. deps: 없음.

완료 조건:
- 실제 `design.js` 실행 테스트에서 이어진 commentary 셋에 보이는 라벨이 하나이고, 첫 항목 reset 뒤에도 하나이며, reply 라벨은 유지된다.
- 표시 text에 끝 빈 줄이 없고, 끝 공백 뒤에 온 append는 공백을 포함해 이어진다.

brief — 왜: 생각 요약마다 `진행 설명` 라벨과 여백·끝 빈 줄이 붙어 실시간 영역이 길게 늘어진다. 무엇을: 이어진 진행 설명은 라벨 하나 아래 짧은 간격으로 붙이고 끝 빈 줄을 그리지 않는다. 어떻게: `foldStream`이 변경마다 순서대로 앞 항목이 commentary인 commentary의 라벨을 비우고 class를 달며, CSS가 빈 라벨과 그 간격을 줄이고, 표시 text만 끝 공백을 자른다.

## 3. 착륙 뒤 운영자 확인

- 설계 대화를 하나 보내 실시간 영역에서 라벨이 한 번만 보이고 요약들이 붙어 보이는지, 답 후보가 나오면 자기 라벨이 보이는지 본다.
