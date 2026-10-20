# 설계 턴은 전역 limits만 따르고 상수 상한을 두지 않는다 (design-turn-cap)

설계 턴의 run 한도는 다른 run과 같은 전역 `limits`(`max_total_tokens`·`max_run_duration`)다. 설계 턴에만 더 작은 상수 상한(300,000 토큰·30분)을 두지 않는다.

## 0. 결과

사용자 요청(2026-10-20, 설계 대화 22): 설계 턴이 컴팩션이 아니라 턴 상한으로 끊긴다. run 8009는 35요청·10분 37초 동안 캐시 안 된 입력 240k + 출력 70k = 310k를 써서 300,000 상한에 걸렸고, 초안을 저장한 직후 답을 쓰다 끊겼다. 그때 컨텍스트는 272k로 1M 창의 50% 컴팩션 기준에 멀었다. 300,000은 리뷰 p90의 2.5배로 잡은 값인데, 창이 큰 모델은 컴팩션 없이 그보다 많이 읽으므로 누적 상한이 먼저 닿는다. 사용자 결정: 상수 상한을 없애고 전역 `limits`만 쓴다.

- `core/engine/designer.go`의 `designTurnTokens`·`designTurnDuration`과 그 둘로 `spec.Limits`를 줄이는 두 줄(`:131-132`)을 지운다. 설계 턴 run의 `MaxTotalTokens`·`MaxRunDuration`은 다른 run처럼 전역 `limits`의 값이다(`stages.go:110`과 같은 출처).
- `budget_exhausted`의 턴 오류 문구 `designBudgetLine`은 숫자를 빼고 `이번 답이 limits의 토큰·시간 한도를 넘어 끊겼습니다. 저장된 초안은 남아 있습니다.`로 바꾼다. 분기(`finishDesignTurn`의 `graph.BudgetExhausted`)는 그대로다.
- DESIGN §20.3(`docs/core/design/20-design-chat.md:53`)의 "역할 한도와 300,000 중 작은 값 … 30분 중 작은 값" 문장을 "설계 턴의 `MaxTotalTokens`·`MaxRunDuration`은 전역 `limits`를 그대로 쓴다"로, `:65`의 `budget_exhausted` 행 문구를 새 문구로 바꾼다.
- 바뀌지 않는 것: 예산이 세는 양(§7.6, `core/agent/loop.go:234-237`), 컴팩션 기준, CacheKey, reviewer run의 한도, 다른 실패 분기의 문구.
- 확인: 설계 턴 run의 `MaxTotalTokens`가 전역 `limits.max_total_tokens`와 같다. 기존 설계 계약 테스트(`DesignConversation` 등)가 통과한다. 전체 검사는 gate가 한다.

## 1. 부족한 것

- 1-1 `core/engine/designer.go:19-21` 상수 셋과 `:131-132`의 `min` 두 줄이 설계 턴만 300,000 토큰·30분으로 줄인다.
- 1-2 `docs/core/design/20-design-chat.md:53`·`:65`가 그 상한을 현행 동작으로 적는다.

## 2. Task

1. **`design-turn-cap` — 설계 턴의 상수 상한을 지우고 전역 limits만 쓴다** (약 −5줄) — 부족한 것: 1-1, 1-2. 읽을 것: DESIGN §20.3 설계자 실행 단락, §7.6(예산 토큰 = `Input − CachedInput + Output`).
   - `core/engine/designer.go`: `designTurnTokens`·`designTurnDuration` 상수와 `:131-132` 두 줄을 지운다. `designBudgetLine`을 `이번 답이 limits의 토큰·시간 한도를 넘어 끊겼습니다. 저장된 초안은 남아 있습니다.`로 바꾼다.
   - `docs/core/design/20-design-chat.md`: `:53` 첫 문장을 "설계 턴의 `MaxTotalTokens`·`MaxRunDuration`은 전역 `limits`를 그대로 쓴다. 창이 큰 모델은 컴팩션 전에 많이 읽으므로 설계 턴만 더 작은 누적 상한을 두지 않는다."로, `:65` 행의 문구를 새 문구로 바꾼다.
   - 새 테스트는 없다. 기존 계약 테스트가 300,000·30분·옛 문구를 참조하지 않는다(검색 기준 2026-10-20 main 46f92357).
   - 완료 조건: `go build ./...`·`go vet ./core/engine`이 통과하고 `core/engine`의 기존 테스트가 통과한다. 변경 허용 경로: `core/engine/designer.go`, `docs/core/design/20-design-chat.md`. touches: 같은 두 파일. deps: 없음.
   - brief — 왜: 설계 턴만의 300,000 토큰 누적 상한이 큰 창 모델에서 컴팩션보다 먼저 닿아 답을 끊는다. 무엇을: 상수 상한 둘과 `min` 두 줄을 지우고 전역 limits만 쓴다; 오류 문구에서 숫자를 뺀다; DESIGN §20.3 두 문장을 맞춘다. 어떻게: 삭제와 문구 교체뿐이다.

전체 검사는 gate가 한다.
