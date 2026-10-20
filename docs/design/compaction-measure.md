# 짧은 첫 요청 뒤 tool 결과 하나로 run이 죽지 않게 한다 (compaction-measure)

compaction 수위 추정에 쓰는 문자/토큰 비율의 분자를 Items에서 요청 전체(instructions·tool 정의·Items)로 바꾼다. 분모(응답 Usage.Input)는 이미 요청 전체 토큰이다. 수위 판정·보호 규칙·checkpoint 형식은 바뀌지 않는다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-20, 운영 세션).** 비서와 첫 대화 "opus 5.5나 sol 6.1은 그림을 잘 못그리겠지?"가 `설계자가 답하지 못했습니다 (compaction_failed)`로 끝났다. 원인을 추적해 Goal로 등록한다.

**관측할 결과.**
- 비서 첫 턴처럼 packet이 몇백 자뿐인 run이 16K자 tool 결과 하나를 받아도 compaction이 돌지 않고 답을 끝낸다.
- 구현 run의 packet이 파일 참조 위주로 짧아도(1,307자) 첫 응답의 병렬 파일 읽기 결과 47K자에 `compaction_failed`가 나지 않는다.
- 성공한 compaction note의 `chars_per_token`이 실제 문자/토큰 밀도(정상 run 관측 2.6~4.1)를 가리킨다.
- 수위 판정(Items 추정 ≥ 창의 50%)·보호 규칙·checkpoint 형식은 지금 그대로다(기존 `TestCompaction` 유지).

**관측 (2026-10-20, main 3397c3a7, `.theora/data/core.sqlite3`).**
- run 7810 (`design_chats` 10 비서, `design_turns` 103, claude-opus-5-5, 창 1,000,000). 첫 요청 Items 269자(Kind·Role 포함), Instructions 11,915자, Tools 57개 63,459자. 응답 Usage.Input 27,273. 저장된 비율 = 269 / 27,273 = 0.0099 chars/token. 웹검색 결과 15,894자가 붙자 대화 18,225자 / 0.0099 = 1,847,771 토큰 ≥ 1,000,000 × 50%로 compaction에 들어갔고, 보호 group(최신 완결 응답 하나)만으로 low-water를 넘어 `protected compaction input exceeds low-water` → `compaction_failed`. delta 요청 전에 끝나 compaction 이벤트가 없다.
- run 7260·7244 (test-contract implementer, 2026-10-18): packet 1,307자, Usage.Input 6,784·7,571. 첫 응답의 병렬 `read_file` 결과(합 47K자) 뒤 같은 경로로 실패.
- 정상 run의 compaction note `chars_per_token`: 2.61~4.08 (runs 7332~7795).
- 코드: `core/agent/types.go` `Conversation.MeasureInput(items, tokens)`가 `inputChars(req.Items) / resp.Usage.Input`을 저장한다(`core/agent/loop.go` 231행 호출, `core/engine/conversation_events.go` 53행의 복원 경로도 같다). 분모는 instructions·tool 정의가 포함된 전체 요청 토큰, 분자는 Items뿐이다. packet이 고정 프롬프트보다 훨씬 작으면 비율이 수십~수백 배 작아지고, 그 run의 모든 수위 추정이 그만큼 부풀려진다. DESIGN §7.5 "그 요청에 보낸 Items의 문자 수"는 이 코드를 그대로 적은 것이다.
- 왜 이제 드러났나: G-196(역할 계약 축소)로 implementer packet이 파일 참조 위주로 짧아졌고, 비서(G-208)는 첫 턴에 대화·메모리가 비어 packet이 한 줄이다. 설계 대화 packet은 트리·Goal 목록으로 커서 비율이 1 이상이었다.

**확인 방법.**
1. 테스트: 4절 Task의 완료 조건.
2. 착륙 뒤 운영 확인: 5절.

## 1. 부족한 것

1-1. 비율의 분자가 요청 전체가 아니라 Items다. `MeasureInput`과 두 호출부(loop 응답 처리, engine 대화 복원)가 같다.

1-2. 분자·분모 불일치를 잡는 테스트가 없다. `TestCompaction`의 가짜 provider가 `Usage.Input = inputChars(req.Items)/4`로 토큰을 주어, Items만 세는 측정이 항상 맞아 보인다.

1-3. DESIGN §7.5가 Items 문자 수를 측정 분자로 적는다.

## 2. 변경

**`core/agent/types.go`.** `MeasureInput(req codex.Request, tokens int)`로 바꾼다. 문자 수는 `requestChars(req)` = `inputChars(req.Items)` + Instructions 룬 수 + 각 `ToolSpec`의 Name·Description·Parameters 룬 수. 양수일 때만 저장하는 조건과 "마지막 양수 측정 유지"는 그대로다. 주석은 "요청 전체 문자 / 응답 입력 토큰"으로 고친다.

**`core/agent/loop.go` 231행.** `MeasureInput(req, resp.Usage.Input)`. `req`는 Provider에 보낸 그 요청(Instructions·Tools 포함)이다.

**`core/engine/conversation_events.go`.** 복원 경로는 `requestItems` 대신 그 요청(`requests[requestIndex]`)을 들고 있다가 `MeasureInput(request, response.Usage.Input)`을 부른다. `agent.AssembleRequests`는 저장된 model_request payload의 Instructions·Tools를 그대로 unmarshal하므로 저장 형식·이벤트는 바뀌지 않는다.

**수위 추정은 그대로 Items 기준 휴리스틱이다.** `needsCompaction`·`compactionFits`·`ContinuationFits`는 지금처럼 `inputChars(items) / r`로 창 대비 수위를 본다. r만 요청 전체로 보정하고 고정 프롬프트(instructions·tool 정의)의 점유는 수위에 넣지 않으므로, 실제 창 점유는 추정보다 고정 프롬프트만큼(이번 관측 약 27K 토큰, 1M 창의 2.7%) 높다. 창이 고정 프롬프트와 비슷한 크기인 모델은 Items 추정이 50%에 닿기 전에 실제 context를 넘길 수 있고, 그 경우는 §7.5대로 `budget_exhausted`로 끝난다. 고정 프롬프트를 수위·보호 입력·continuation 판정에 넣는 변경은 이 Goal의 범위 밖이다(3절).

생산 변경: Go 약 10줄. 새 설정·이벤트·API는 없다.

**테스트 (`core/agent/contract_compaction_test.go`).** `TestCompaction` 안에 case 하나를 더하고 새 최상위 테스트는 만들지 않는다.
- `CompactionMeasuresWholeRequest`: 창 500,000. `testSpec`의 Instructions는 `RoleContracts`의 역할 파일로 덮이므로(`core/agent/skills.go` 91행), 기존 `putSkillText`로 `<RoleContracts>/<Role>/agent.md`에 ASCII 60,000자를 쓰고(64 KiB 상한 안) 첫 provider 요청의 Instructions에 그 본문이 들어갔는지 단언한다. packet은 300자. 가짜 provider는 `Usage.Input = requestChars(req)/4`를 돌려준다. 첫 응답은 `read_file` 호출 하나이고 결과는 20,000자, 둘째 응답은 submit. 단언: delta 요청(`CheckpointRequest`)이 0번, 둘째 요청 Items에 `# Checkpoint` 메시지가 없고, run이 submit으로 끝난다. 종전 코드로는 비율 ≈ 0.02가 되어 20,000자가 1,000,000 토큰으로 추정돼 compaction → `compaction_failed`이므로 회귀를 잡는다.
- `checkCompactionUsesMeasuredInput`: 가짜 provider의 토큰을 `requestChars(req)/4`로 바꾼다. 분자·분모가 같은 함수를 쓰므로 `chars_per_token` "4.00" 기대는 그대로다. 수위 교차 단언(`inputChars(req.Items)/2.4 < 250000`, `inputChars(req.Items)/4 >= 250000`)은 Items 기준이므로 그대로 둔다. "unchanged high-water and zero input" 하위 case의 `MeasureInput` 호출은 `codex.Request{Items: items}` 인자로 바꾼다.
- 다른 fixture(`checkpoint_fixture_test.go`의 `Prior.CharsPerToken: 2.4`)는 바뀌지 않는다. `core/engine/contract_design_quota_continue_test.go`는 비율을 상대 비교하므로 바뀌지 않는다.
- `docs/core/TESTS.md` `## core/agent`의 Compaction 줄을 `- Compaction — 요청 전체 문자와 실측 입력 토큰의 비율로 수위를 추정해 차면 packet·현재 지시·유효 호출 쌍을 보호하며 checkpoint로 줄이고 안전하게 줄일 수 없으면 재시도 없이 실패한다. — DESIGN §7.5`로 고친다.
- 전체 검사는 gate가 한다.

**DESIGN (`docs/core/design/07-agent.md` §7.5).**
- 첫 문단 "응답마다 그 요청에 보낸 Items의 문자 수와 Usage.Input이 모두 양수이면"을 "응답마다 그 요청 전체(instructions·tool 정의·Items)의 문자 수와 Usage.Input이 모두 양수이면"으로 고치고, 그 뒤에 "Items만 세면 packet이 고정 프롬프트보다 작은 첫 요청(비서 첫 턴, 파일 참조 packet)에서 비율이 수십 배 작아져 첫 tool 결과에서 compaction이 실패한다."를 더한다.
- 둘째 문단 "요청 직전 `inputChars / r ≥ context_tokens × 50%`이면 한 번 compaction한다." 뒤에 "이 수위는 Items 문자에 요청 전체로 보정한 r을 적용한 추정이며 고정 프롬프트(instructions·tool 정의)의 점유는 넣지 않으므로 실제 점유는 그만큼 높다."를 더한다.

## 3. 하지 않는 것

- 고정 프롬프트 점유를 high/low-water·보호 입력·continuation 판정에 더하는 변경(`compaction_run.go`·`compaction.go`·`designer_continue.go`). 수위는 Items 기준 휴리스틱으로 두고, 창이 작은 모델에서 실제 초과가 관측되면 그때 다룬다.
- provider 토큰 계산 API 호출, tool 정의 축약, 비서 전용 예외, 실패 시 재측정.
- 실패한 run 7810·turn 103의 재시도. 운영자가 비서에 새 메시지를 보낸다(5절).

## 4. Task

1. **`compaction-measure` — compaction 비율의 분자를 요청 전체 문자로 잰다** — 2절. 완료 조건:
   - `MeasureInput`이 `codex.Request`를 받아 Instructions·Tools·Items 룬 수의 합을 분자로 쓰고, loop 응답 처리와 engine 대화 복원이 그 요청으로 부른다.
   - `TestCompaction`에 `CompactionMeasuresWholeRequest` case가 있고(역할 파일로 넣은 60,000자 instructions, 300자 packet, 20,000자 tool 결과에서 delta 0번·checkpoint 없음·submit) 2절의 단언을 통과하며, 기존 case의 `chars_per_token` "4.00" 기대가 유지된다.
   - `docs/core/TESTS.md` Compaction 줄과 DESIGN §7.5 두 문단이 2절대로다.
   - 테스트는 가짜 provider만 쓰고 네트워크·운영 `.theora/`를 쓰지 않는다. 전체 검사는 gate가 한다.
   - 변경 허용 경로: `core/agent/types.go`, `core/agent/loop.go`, `core/agent/contract_compaction_test.go`, `core/agent/checkpoint_fixture_test.go`, `core/agent/conversation_fixture_test.go`, `core/engine/conversation_events.go`, `core/engine/contract_design_quota_continue_test.go`, `docs/core/design/07-agent.md`, `docs/core/TESTS.md`. touches: `core/agent/types.go`, `core/agent/loop.go`, `core/agent/contract_compaction_test.go`, `core/engine/conversation_events.go`, `docs/core/design/07-agent.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — 왜: compaction 비율의 분자가 Items뿐이라 packet이 고정 프롬프트보다 작은 첫 요청(비서 첫 턴 269자, 파일 참조 implementer packet)에서 비율이 0.01로 떨어지고, 첫 tool 결과 하나가 창의 몇 배로 추정돼 `compaction_failed`로 run이 끝난다. 무엇을: `MeasureInput`이 요청 전체(Instructions·Tools·Items) 문자를 응답 입력 토큰으로 나누게 하고, 수위 판정·보호 규칙은 그대로 둔다. 어떻게: `requestChars(req)` 한 함수로 분자를 바꾸고 loop·engine 복원 두 호출부가 요청을 넘기며, `TestCompaction`에 작은 packet·큰 instructions·20K자 tool 결과에서 compaction이 돌지 않는 case를 더한다.

Task가 하나라 goal-review는 붙지 않는다.

## 5. 착륙 뒤 운영자 확인

1. 엔진 재빌드·재시작 뒤 비서에게 웹검색이 필요한 질문(예: 같은 질문)을 다시 보내 답이 오는지 본다. 실패한 turn 103은 그대로 둔다.
2. 그 run의 model_request(Instructions·Tools·Items 문자 수 합)와 model_response Usage.Input의 비율이 2~4 범위인지 DB에서 확인한다.
