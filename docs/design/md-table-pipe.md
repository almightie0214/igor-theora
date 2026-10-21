# 콘솔 Markdown 표가 칸 안의 escape된 파이프를 글자로 보인다 (md-table-pipe)

## 0. 결과

사용자 요청(2026-10-21): T-806(`review-then-register/fix-table`)의 범위를 넓히는 대신 콘솔 표 렌더러의 원인을 별도 Goal로 고친다.

계기: fix-table은 PASS 답의 지적 대응표 셀에서 `|`를 GFM 방식 `\|`로 escape한다(설계 review-then-register §2.2). 그런데 콘솔 Markdown 렌더러 `mdCells`(`cmd/theora/console/views.js:86`)가 줄을 `split('|')`로 나누므로 `\|`에서도 칸이 갈려 표가 깨진다. 콘솔의 모든 Markdown 표시(설계 대화 답, 초안 칸, Goal design/spec, 로그 본문)가 `V.md()` → `mdBlocks` → `mdCells` 한 곳을 지나므로, 모델이 쓴 문서의 `\|`도 지금 같은 방식으로 깨진다.

결과로 바꿀 것:

- **표 칸의 `\|`는 칸 구분이 아니라 칸 안의 `|` 글자다.** `mdCells`는 줄 앞뒤의 바깥 `|`도 앞에 `\`가 없을 때만 떼고, 앞에 `\`가 없는 `|`에서만 칸을 나누며, 나눈 칸의 `\|`를 `|`로 바꾼다. 그래서 바깥 구분자 없는 `a | b\|`의 마지막 칸은 `b|`다. 머리줄·구분줄·본문 줄이 모두 같은 함수를 쓰므로 함께 맞춰진다.
- 표 줄 판별(`line.includes('|')`), 셀 안 인라인 문법, escape 순서(전체 escape 뒤 변환), 링크·HTML·그림 규칙은 바꾸지 않는다. `\\|`(escape된 역슬래시 뒤 파이프)는 다루지 않는다.
- 셀 안 줄바꿈은 이 Goal이 다루지 않는다. 표를 만드는 쪽(대응표는 fix-table)이 줄바꿈을 공백으로 바꾼다.
- 확인:
  1. `go test ./cmd/theora -run '^TestConsoleQuota$' -count=1` exit 0. 이 테스트가 돌리는 `console_usage_panel_test.mjs`에 실제 `V.md`로 `\|`가 든 표를 넣어, (가) 본문 행 `| a \| b | c |`의 칸이 둘이고 첫 칸 글자가 `a | b`, (나) 바깥 구분자 없는 본문 행 `a | b\|`의 칸이 둘이고 둘째 칸 글자가 `b|`인지 단언한다.
  2. 착륙 뒤 운영자가 fix-table 착륙 뒤의 실제 설계 대화 PASS 답에서 대응표가 깨지지 않는지 본다(review-then-register의 착륙 뒤 운영 관찰과 같이).
  3. 전체 검사는 gate가 한다.

## 1. 부족한 것

- 1-1. `cmd/theora/console/views.js:86` `mdCells`가 `\|`도 칸 구분자로 나눈다.
- 1-2. DESIGN §18 "Markdown과 입력"(`docs/core/design/18-console.md:137`)이 표 칸의 escape된 파이프를 적지 않는다.
- 1-3. `console_usage_panel_test.mjs:191`의 Markdown 문법 검사에 escape된 파이프 행이 없다.
- 1-4. `docs/core/TESTS.md:288`의 ConsoleQuota 계약이 이 Markdown 약속을 적지 않는다. 그 테스트가 Markdown 검사도 돌리므로 계약 문장에 더한다(DESIGN §3.3).

## 2. Task

**`table-pipe` — 콘솔 Markdown 표가 칸 안의 escape된 파이프를 글자로 보인다** — §0 전부. 부족한 것 1-1, 1-2, 1-3, 1-4.

- `cmd/theora/console/views.js`: `mdCells`가 줄 앞뒤 바깥 `|`를 앞에 `\`가 없을 때만 떼고, 앞에 `\`가 없는 `|`에서만 나누고, 칸의 `\|`를 `|`로 바꾸게 고친다. 다른 Markdown 함수는 고치지 않는다.
- `docs/core/design/18-console.md` 137행 단락 끝에 "표 칸의 `\|`는 칸 구분이 아니라 칸 안의 `|` 글자다."를 둔다.
- `cmd/theora/console_usage_panel_test.mjs`: 191행 근처 Markdown 검사에 §0 확인 1의 (가)·(나) 단언을 실제 `V.md` 출력으로 더한다. 새 테스트 파일·새 Go 테스트는 만들지 않는다.
- `docs/core/TESTS.md` 288행 ConsoleQuota 계약 끝에 "콘솔 Markdown 표 칸의 escape된 `|`는 칸 구분이 아니라 글자로 보인다."를 더하고 근거 절에 §18.6을 더한다.
- 변경 허용 경로: `cmd/theora/console/views.js`, `cmd/theora/console_usage_panel_test.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
- touches: `cmd/theora/console/views.js`, `cmd/theora/console_usage_panel_test.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleQuota$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §18.6의 "Markdown과 입력"(`18-console.md` 135~137행), §3.3 테스트 규칙.
- deps: 없음.

## 3. 다른 Goal과의 관계

- `review-then-register/fix-table`은 `md-table-pipe/table-pipe`를 교차 선행으로 둔다. fix-table은 콘솔 파일을 고치지 않고, 대응표 셀의 `|`를 `\|`로, 줄바꿈을 공백으로 바꾸는 것만 자기 범위(`core/engine/design_review.go`)에서 한다.

## 4. 착륙 뒤 운영자 확인

- §0 확인 2. 캡처는 `.theora/evidence/review-then-register/`에 함께 둔다.
