# 진행 설명과 도구 기록을 접힌 `생각 중` 줄 하나로 합친다 (thinking-fold)

## 0. 결과

사용자 요청(2026-10-20): 설계 대화의 진행 설명(생각 요약)은 모델 문맥에 들어가지 않는 화면용 기록이다. 도구 기록도 화면용이다. 둘을 한 접힘으로 합쳐 `생각 중`으로 두고, 펼치면 진행 설명과 도구 사용이 순서대로 나오게 한다. 답 미리보기는 모델이 실제로 내는 답이므로 지금처럼 본문에 흐른다. 접힌 머리줄에는 최신 진행 설명 한 줄을 보인다.

- 설계·비서 턴이 응답 중이면 답 위의 접힌 줄 머리가 `생각 중 · <경과>`이다. 그 뒤에 최신 진행 설명의 마지막 줄이 한 줄로 붙고 넘치면 말줄임으로 자른다. 진행 설명이 아직 없으면 지금의 도구 진행 문구(`파일을 읽는 중 · <경로>` 등)를 쓴다. 끝나면 지금처럼 `<n분 m초> 동안 작업`, 오류면 `작업 기록`이다.
- 펼치면 진행 설명 문단과 도구·모델 행이 seq 순서대로 한 목록에 나온다. 진행 설명은 항목(request·attempt·item) 하나가 문단 하나이고, 이어 오는 조각은 그 문단에 붙는다. reset된 항목은 목록에서 빠진다(실패한 시도, 검증에 실패한 응답).
- 본문 실시간 영역에는 진행 설명이 없다. 답 후보(`답변 작성 중 · 미확정`)만 흐르고 완료 때 저장 답으로 바뀐다(지금 동작).
- 완료 뒤와 새로고침 뒤에도 펼친 목록에 그 run의 진행 설명이 남는다. 같은 run의 events를 다시 읽기 때문이다.
- 모델 입력·저장 형식·events는 바뀌지 않는다.
- 확인: Go 테스트에서 commentary note 행이 item·op·text를 싣고 reply note 행은 지금처럼 글을 싣지 않는다. 실제 `console.js`·`design.js`를 실행하는 콘솔 테스트에서 펼친 작업 기록에 진행 설명 문단과 도구 행이 seq 순서로 나오고, append가 같은 문단에 붙고, reset 항목이 빠지며, 본문 실시간 영역에는 답 후보만 있고, 응답 중 머리줄이 `생각 중`과 최신 진행 설명 한 줄을 보인다.

### 관측 (2026-10-20, main 79fe8f10 코드)

- 진행 설명은 화면 전용이다. `design_stream` note는 model item·usage·저장 답을 만들지 않는다(DESIGN §20.8, `core/agent/design_stream.go:10-11`).
- 접힌 작업 기록은 `GET /api/log/theora-designer/designer?run=<run>&after=<seq>`와 콘솔 log push로 run events를 받아 공통 `drawLogRun`으로 그린다(`cmd/theora/console/design.js` `loadProgress`·`progressTask`·`log`).
- 로그 API는 `design_stream` note 행을 글 없이 `{seq,at,kind,design_stream:true}`로만 보낸다(`cmd/theora/console_log_summary.go:283-289`). `appendLogEvent`는 그 행을 건너뛴다(`cmd/theora/console/console.js:1825`).
- 진행 설명은 지금 SSE `foldStream`으로 본문 실시간 영역에 `진행 설명` 라벨과 함께 그려진다(`design.js` `foldStream`). 머리줄 문구는 `paintProgress`가 도구 이벤트로 정한 `p.activity`다.
- note 필드: `request, attempt, item, kind, op, text`, begin에는 `provider, model`(`core/agent/design_stream.go:30-39`). op는 begin·append·end·reset·truncated다.

## 1. 부족한 것

1. 로그 API가 진행 설명 글을 보내지 않아 작업 기록에 넣을 수 없다.
2. 작업 기록(`drawLogRun`)이 진행 설명 조각을 항목별 문단으로 접지 못한다.
3. 진행 설명이 본문 실시간 영역에 그려지고, 접힌 머리줄은 도구 진행만 보인다.

## 2. Task

### thinking-fold — 진행 설명을 작업 기록 안 문단으로 옮기고 머리줄에 한 줄을 보인다

읽을 것: 본 설계 §0~2, DESIGN §20.8 전체(`docs/core/design/20-design-chat.md`), DESIGN §18.6의 로그 행 문단(`docs/core/design/18-console.md`), `docs/core/ui-design-standard.md`(색·글꼴 토큰).

로그 API (`cmd/theora/console_log_summary.go`):
- `consoleEvent`는 `design_stream` note 중 `kind:"commentary"`이면 `{seq,at,kind:"note",design_stream:"commentary",request,attempt,item,op,text}`를 보낸다. `kind:"reply"`와 그 밖의 kind는 지금처럼 `design_stream:true`만 보낸다. text는 note 원문 그대로이며 자르지 않는다(항목당 256 KiB 한도는 이미 note 쪽에 있다).

작업 기록 (`cmd/theora/console/console.js`):
- `appendLogEvent`는 `design_stream==="commentary"` 행을 진행 설명 문단으로 접는다. 열쇠는 `request:attempt:item`이다. 첫 행(보통 begin)이 그 자리에 문단을 만들고, append는 같은 문단 text에 붙이고, begin은 text를 바꾸고, reset은 문단을 지우고, truncated는 문단 끝에 `미리보기 한도 도달`을 단다. end는 표시를 바꾸지 않는다. 문단은 seq를 `eventSeqs`에 넣어 중복 행을 지금처럼 거른다. 증분 읽기(`after`)로 begin 뒤의 조각만 와도 같은 열쇠의 문단에 붙는다.
- 문단은 text로 그린다(HTML·Markdown 아님). 표시할 때만 끝 공백을 자르고 저장된 text는 자르지 않는다(stream-label과 같은 이유: 뒤 append가 공백 뒤에 붙는다).
- 진행 설명 문단에는 라벨을 달지 않는다. 도구·모델 행과 구별되는 작은 들여쓰기·보조 글자색만 쓴다.
- `design_stream:true` 행은 지금처럼 건너뛴다.

화면 (`cmd/theora/console/design.js`):
- `foldStream`은 commentary 항목을 본문 실시간 영역에 그리지 않는다. 대신 그 턴의 progress에 최신 commentary 항목의 text를 넘긴다. reset으로 최신 항목이 빠지면 남은 마지막 commentary로 돌아간다. 본문에는 reply 항목만 남으므로 이어진 진행 설명 라벨 합치기(`design-stream-cont`)와 그 CSS는 지운다.
- `paintProgress`는 응답 중이면 `생각 중 · <경과>`를 쓰고, 최신 진행 설명이 있으면 그 text의 끝 공백을 자른 마지막 줄을, 없으면 `p.activity`를 다음 span에 쓴다. 그 span은 한 줄 말줄임(`white-space:nowrap; overflow:hidden; text-overflow:ellipsis`)이다. 끝난 턴·오류·run 전·엔진 꺼짐 문구는 그대로다.
- SSE·terminal·정지·steered·결정 카드에서 저장 답으로 바꾸는 지금 동작, 읽기 위치 보정(`changeReading`)은 그대로다.

생산 변경 예상: Go 약 10줄, JS 약 30~40줄 더하고 약 10줄(라벨 합치기) 지움, CSS 3~4줄. 새 API·표·설정·timer는 없다.

테스트 (기존 계약 테스트 안에 더한다):
- `caseConsoleLogSummaries`(`cmd/theora/console_contract_test.go`): commentary note 행이 `design_stream:"commentary"`와 request·attempt·item·op·text를 싣고, reply note 행은 `design_stream:true`만 싣는다.
- `cmd/theora/console_rows_test.mjs`의 설계 progress 검사: 같은 run에 도구 행, commentary begin, append(별도 push), 도구 행, 다른 item begin 뒤 reset을 보내면 펼친 작업 기록이 [도구, 문단(begin+append), 도구] 순서이고 reset된 문단이 없다. 문단 안에 HTML 태그가 그려지지 않는다.
- `cmd/theora/console_assistant_test.mjs`의 stream 검사를 바꾼다: commentary 조각은 `.design-stream-items`에 없고 reply만 있다. 응답 중 progress 머리줄에 `생각 중`과 최신 commentary의 마지막 줄이 보이고, 그 항목 reset 뒤에는 앞 commentary로 돌아간다. 라벨 합치기 단언은 지운다.
- 전체 검사는 gate가 한다.

DESIGN:
- §20.8 첫 문단: 응답 중 진행 줄은 `생각 중 · <경과>`와 최신 진행 설명 한 줄(없으면 도구 진행 문구)을 보인다.
- §20.8 화면 문단: 진행 설명은 실시간 영역이 아니라 작업 기록 안에 항목별 문단으로 seq 순서대로 보이며, 실시간 영역에는 답 후보만 흐른다. 라벨 합치기 문장은 지운다.
- §18.6: 로그 API는 design_stream commentary note만 글과 항목 식별자를 싣고 reply note는 싣지 않는다.

변경 허용 경로:
- `cmd/theora/console_log_summary.go`
- `cmd/theora/console/console.js`
- `cmd/theora/console/design.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console_contract_test.go`
- `cmd/theora/console_rows_test.mjs`
- `cmd/theora/console_assistant_test.mjs`
- `docs/core/design/20-design-chat.md`
- `docs/core/design/18-console.md`

touches: `cmd/theora/console_log_summary.go`, `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `docs/core/design/20-design-chat.md`, `docs/core/design/18-console.md`. deps: 없음.

완료 조건:
- 로그 API가 commentary note만 글과 항목 식별자를 싣는다.
- 실제 콘솔 JS 실행 테스트에서 펼친 작업 기록이 진행 설명 문단과 도구 행을 seq 순서로 보이고, 증분 조각이 같은 문단에 붙고, reset 항목이 빠진다.
- 본문 실시간 영역에는 답 후보만 있고, 응답 중 머리줄이 `생각 중`과 최신 진행 설명 한 줄을 보인다.

brief — 왜: 진행 설명은 모델 문맥에 들어가지 않는 화면용 기록인데 본문에 답처럼 흘러 대화를 길게 만들고, 완료 뒤에는 사라진다. 무엇을: 진행 설명을 도구 기록과 한 접힘에 순서대로 넣고 머리줄에 최신 한 줄만 보인다. 어떻게: 로그 API가 commentary note의 글을 싣고, `drawLogRun`이 항목별 문단으로 접고, `design.js`가 본문에서 진행 설명을 빼고 머리줄로 보낸다.

## 3. 착륙 뒤 운영자 확인

- 설계 대화를 하나 보내 응답 중 머리줄에 `생각 중`과 최신 진행 설명 한 줄이 보이고, 본문에는 답 후보만 흐르는지 본다. 끝난 뒤 접힘을 펼쳐 진행 설명과 도구가 순서대로 남았는지, 새로고침 뒤에도 같은지 본다.
