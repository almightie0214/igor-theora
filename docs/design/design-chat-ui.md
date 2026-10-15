# 설계 화면을 채팅처럼 쓴다 (design-chat-ui)

이 파일이 이 Goal의 설계 정본이다.

## 0. 목적, 관측, 결정 (2026-10-13)

**목적.** 사용자 2026-10-13, 콘솔 `설계` 화면에 대해:

1. 보내기 버튼을 입력창 안에 아이콘으로 넣는다.
2. 파일 첨부.
3. 모델 선택.
4. 채팅 모양으로. 토큰·캐시·컨텍스트 크기는 표시한다.
5. 초안 패널을 닫았다 열었다 할 수 있다.
6. 전체적으로 카드형(테두리 상자)이 마음에 들지 않는다.

**관측.**

- 화면은 `cmd/theora/console/design.js`(97줄) 하나다. 세 열(`aside.design-list`, `section.design-conversation`, `section.design-draft`)이 각각 `border:1px solid var(--line);border-radius:8px` 상자다 (`console.css:28`). 다른 화면은 이 규칙을 쓰지 않는다.
- 턴마다 `사용자 · 시각` / `설계자 · 시각` 머리와 `비캐시 입력 N · 출력 M 토큰` 줄이 붙는다 (`design.js:4,16-17`). 캐시 입력, 모델, 컨텍스트는 API에도 없다. `/api/design/<id>`의 turn은 `uncached`·`output`만 준다 (`console_design.go:67-82`, store `design_chats.go:259` runs JOIN).
- 입력은 `<textarea>`와 그 아래 전체 폭 `보내기 (Ctrl+Enter)` 버튼이다. 첨부·모델 선택은 없다.
- 모델은 `roles.designer`(없으면 maestro 상속)로만 정해진다 (`core/engine/stages.go:149` `agentModel`). run별 모델 지정 경로는 없다.
- 요청 Item은 text만이다: `codex.Item.MarshalJSON`(`core/codex/types.go:129`)은 `input_text`/`output_text` 한 part, Claude `itemBlock`(`core/claude/encode.go:94`)은 `text` 한 block. 이미지 입력은 어느 provider에도 없다.
- 마지막 요청의 입력 토큰(= 지금 컨텍스트 크기)은 `loop.lastInput`(`core/agent/loop.go:224`)에만 있고 `agent.Result`에 없다. 응답 `codex.Response`에는 `Provider`·`Model`이 있다.
- `/design/send`는 공용 `consoleBody`의 64 KiB 상한을 받는다 (`console_write.go:61`).

**결정.**

- **첨부**: text 파일과 이미지(png·jpeg — 세 provider가 모두 받는 형식, xAI는 이 둘만 받는다). text는 packet에 넣고, 이미지는 첫 user 메시지의 image part로 보낸다. 한 턴 최대 5개, text 첨부 합계 256 KiB, 이미지 하나 5 MiB이고 긴 변 2,000px 이하(화면이 보내기 전에 줄인다. Claude는 한 요청 이미지가 20개를 넘으면 2,000px까지만 받는다), 한 턴 합계 10 MiB. 저장은 새 표 `design_attachments`(BLOB). 요청에 싣는 이미지는 이번 턴 것 전부와 지난 턴 것을 최신부터 원본 합계 15 MiB·20개까지다 (base64 약 20 MB. Claude 요청 상한 32 MB 안). text 첨부 본문도 이번 턴 것부터 지난 턴 것을 최신 순으로 그 run의 첨부 예산까지만 packet에 싣는다: `min(256 KiB, ContextTokens × 3/10, ContextTokens × 27/25 − 첨부 본문을 뺀 packet의 rune 수)` rune(0 미만이면 0). compaction 시작 기준은 `ContextTokens × 0.8` 토큰 ≈ `× 1.2` 자(`compaction_run.go:31`)이고 첫 packet은 축약되지 않으므로, 첨부를 더한 packet이 그 90%(`× 1.08` 자)를 넘지 않게 한다.
- **모델 선택**: 모델 select의 첫 항목은 `기본 (<roles.designer 첫 모델>)`이고 값이 비어 있다 — 지금처럼 `roles.designer` 목록(fallback 포함)을 쓴다. 다른 항목은 provider·model·effort를 명시한 선택이며 턴에 저장되고 fallback 없이 그 모델만 쓴다 (사용자가 직접 골랐다). 화면은 그 대화 마지막 턴의 선택(없으면 `기본`)을 처음 선택값으로 보이고, 보이는 선택을 그대로 보낸다 (`기본`이면 `model` 생략, 아니면 명시).
- **표시**: 설계자 답 아래 한 줄 `모델 · 입력 N (캐시 M) · 출력 K · 컨텍스트 U / W (p%)`. 대화 머리에는 합계와 마지막 컨텍스트.
- **레이아웃**: 상자를 없애고 세 영역을 1px 세로선으로만 나눈다. 대화는 가운데 최대 폭 820px 열, 사용자 메시지는 오른쪽 말풍선, 설계자 답은 배경 없이 왼쪽 본문이다. 초안 패널은 머리의 토글 버튼으로 열고 닫는다.
- 카드형 제거는 이 화면만이다. 다른 화면(설정의 `.card` 등)은 바꾸지 않는다.

현재 입력 API·큐·결정 답·모델 snapshot 계약은 [chat-experience §§3–5](chat-experience.md)가 아래 Task 이력보다 우선한다. `/design/send`와 `/design/queue/edit`는 16 MiB JSON 경계에서 text 또는 검증된 첨부를 수용한다. 명시 모델은 provider/model/effort/service_tier/context_tokens를 저장하며 Fast는 catalog의 실제 tier id다. 모델 생략도 수용 시점 기본 역할·창·fallback을 snapshot으로 저장한다(옛 빈 model 행의 실행은 기존 역할 경로 유지). 새 explicit 선택은 단일 객체만 허용하며 fallback 없이 저장된 ServiceTier를 provider request까지 전달한다. capability 미확인 때 새 effort 선택은 거절하고 기존 역할/턴에 저장된 선택은 유지한다. accepts_choices는 model JSON 밖에 저장되며 누락은 false다. 카드 UI가 준비되기 전 기존 화면은 이를 보내지 않고 질문 생성 schema도 아직 켜지 않는다. 원 request_id 재시도는 현재 설정이나 수정된 snapshot을 비교하지 않고 최초 의도로 판별한다. 큐 수정/취소/승격과 질문 답 route·readback은 DESIGN §17.11의 API 표를 따른다.

## 1. 첨부·모델·컨텍스트를 저장한다 (`design-turn-store`)

1. **schema** (`core/store/schema.sql`, store open이 기존 DB에 멱등으로 더한다 — `seq.go:35`의 열 추가 방식):
   - `design_turns`에 열 넷: `model TEXT NOT NULL DEFAULT ''`(고른 모델 JSON `{"provider","model","effort","context_tokens"}` 또는 빈 값), `answered_model TEXT NOT NULL DEFAULT ''`(답한 응답의 `provider/model`), `context_used INTEGER NOT NULL DEFAULT 0`, `context_window INTEGER NOT NULL DEFAULT 0`.
   - 새 표 `design_attachments(id INTEGER PRIMARY KEY, turn_id INTEGER NOT NULL REFERENCES design_turns(id), name TEXT NOT NULL, mime TEXT NOT NULL, size INTEGER NOT NULL, data BLOB NOT NULL)`.
2. **`AddDesignTurn`**(`core/store/design_chats.go:54`)은 `DesignTurnInput{Text string; Model string; Attachments []DesignAttachment}`를 받는다. 검사는 store가 한다. 첨부 검사 실패는 타입 `*DesignAttachmentError{Reason string}`(`Error()`는 `design attachment: <reason>`)으로 돌려주고 콘솔은 `errors.As`로 400을 낸다 (호출자 분기는 '첨부가 잘못됨' 하나이고 원인은 Reason에 있다 — DESIGN §3.2의 sentinel 재사용 금지에 걸리지 않는다):
   - text 규칙은 지금 그대로 (비어 있지 않음, 32 KiB 이하).
   - 첨부 5개 이하. `name`은 1–200 byte, `/`·`\`·NUL 없음. `mime`은 `text/plain`(text 파일은 모두 이 값으로 저장)·`image/png`·`image/jpeg` 중 하나.
   - text 첨부는 UTF-8이고 NUL이 없으며 한 턴 text 첨부 합계 256 KiB 이하. 이미지는 5 MiB 이하이고 `net/http.DetectContentType` 결과가 같은 mime이며 `image.DecodeConfig`(`image/png`·`image/jpeg` 등록)로 읽은 가로·세로가 모두 2,000 이하.
   - 한 턴 첨부 합계 10 MiB 이하.
   - 턴·첨부는 한 transaction.
3. **`AnswerDesignTurn`·`FailDesignTurn`**은 `DesignTurnMeta{AnsweredModel string; ContextUsed, ContextWindow int64}`를 더 받아 같은 UPDATE에서 쓴다.
4. **읽기**: `DesignChat`의 턴에 `Cached`(`runs.cached_input_tokens`), `Model`, `AnsweredModel`, `ContextUsed`, `ContextWindow`, `Attachments []DesignAttachmentInfo{ID, Name, Mime, Size}`(data 없이)를 더한다. `DesignAttachments(ctx, chat) ([]DesignAttachment, error)`는 그 대화의 첨부 전체를 턴·id 순으로 data와 함께 준다 (engine packet용). `DesignAttachmentData(ctx, id)`는 하나를 준다 (화면의 이미지 미리보기용).
5. 테스트 `core/store/design_attachments_test.go`(새 파일, `t.Parallel()`): `TestStoreDesignAttachments` — text 1 + png 1 저장 뒤 읽기(목록에 data 없음, `DesignAttachments`는 순서와 바이트가 같다), 위 거부 규칙 각각(6개 초과, 이름 `a/b`, mime 불일치, `image/webp`, text NUL, text 합계 257 KiB, 2,001px png, 합계 초과), 거부 때 턴도 생기지 않음. `TestStoreDesignTurnMeta` — Answer·Fail이 meta를 쓰고 `Cached`가 run JOIN 값이다. 옛 schema DB를 열면 열과 표가 생긴다.
6. 문서: `docs/core/design/05-storage.md` schema 블록에 열 넷과 표 하나 (`TestSchemaMatchesDesign`).

**완료 조건.** gate exit 0. 위 테스트와 기존 store 테스트 통과. 변경 허용 경로: `core/store/schema.sql`, `core/store/store.go`, `core/store/seq.go`, `core/store/design_chats.go`, `core/store/design_attachments.go`, `core/store/design_attachments_test.go`, `core/store/design_chats_test.go`, `core/store/store_test.go`, `core/engine/designer.go`(새 signature에 맞춘 호출만, meta는 빈 값), `cmd/theora/console_design.go`(새 signature에 맞춘 호출만), `cmd/theora/console_design_test.go`, `docs/core/design/05-storage.md`, `theora.budget.json`. touches: `core/store/schema.sql`, `core/store/store.go`, `core/store/design_chats.go`, `docs/core/design/05-storage.md`. deps: 없음.

## 2. 요청에 이미지를 싣고 마지막 응답을 결과에 남긴다 (`image-input`)

1. `codex.Item`(`core/codex/types.go:42`)에 `Images []Image` (`type Image struct{ Mime string; Data []byte }`). `role=user` message에만 쓴다. `Item.UnmarshalJSON`(`types.go:160`)은 2항의 `input_image` part를 `Images`로 되살린다 — designer의 Sink 경로가 요청을 역직렬화·재직렬화해 원본과 비교하므로(`core/engine/stages.go:98`, `core/agent/request_emit.go:153-185`) 왕복이 바이트 그대로여야 한다.
2. Responses 인코딩(`Item.MarshalJSON`, codex·xAI 공용): user message의 content는 `input_text` part 뒤에 이미지마다 `{"type":"input_image","image_url":"data:<mime>;base64,<data>"}`. 이미지가 없으면 지금과 바이트가 같다.
3. Claude 인코딩(`core/claude/encode.go` `itemBlock`): user message는 text block 뒤에 이미지마다 `{"type":"image","source":{"type":"base64","media_type":<mime>,"data":<base64>}}`. 이미지가 없으면 지금과 같다. (`itemBlock`이 block 하나를 돌려주는 모양이면 block 목록을 돌려주게 바꾼다.)
4. `agent.Spec`에 `Images []codex.Image`. `Run`이 첫 user Item(`loop.go:56`)에 붙인다. `Prior`가 있는 run(이어하기)에는 붙이지 않는다.
5. `agent.Result`에 `Last struct{ Provider, Model string; Input int }`: 마지막 응답의 `Provider`·`Model`·`Usage.Input` (`loop.go:224` `lastInput`을 쓰는 자리).
6. 입력 크기 계산(`inputChars` 등 compaction·`MaxInputChars` 검사)은 이미지를 세지 않는다 (text 기준 상한이다).
7. 테스트 `core/codex/image_test.go`, `core/claude/image_test.go`, `core/agent/image_test.go`(새 파일, `t.Parallel()`): 이미지 있는 user Item의 JSON 모양 두 provider, 이미지 없는 Item의 바이트가 바뀌지 않음, `Spec.Images`가 첫 요청 user Item에 실리고 두 번째 요청에도 대화 이력으로 남음, `Result.Last`가 마지막 응답 값, 이미지 있는 Item의 Marshal → Unmarshal → Marshal 바이트가 같고 Sink(`request_emit`)를 쓰는 run에서 이미지 요청이 `internal_error` 없이 나간다.

**완료 조건.** gate exit 0. 위 테스트와 기존 codex·claude·agent 테스트 통과. 변경 허용 경로: `core/codex/types.go`, `core/codex/image_test.go`, `core/claude/encode.go`, `core/claude/image_test.go`, `core/agent/types.go`, `core/agent/loop.go`, `core/agent/request_emit.go`, `core/agent/image_test.go`, `theora.budget.json`. touches: `core/codex/types.go`, `core/claude/encode.go`, `core/agent/types.go`, `core/agent/loop.go`. deps: 없음.

## 3. designer run이 고른 모델과 첨부를 쓰고 컨텍스트를 남긴다 (`design-turn-run`)

1. `designSpec`(`core/engine/designer.go:80`): 턴의 `Model`이 비어 있지 않으면 `spec.ProviderName`·`Model`·`Effort`·`ContextTokens`를 그 값으로, `ServiceTier`는 빈 값, `Fallback`은 nil, `Limits.MaxInputChars`는 `ContextTokens * 12 / 5`(`stages.go:92`와 같은 식)로 다시 계산한다. 비어 있으면 지금 그대로.
2. `designPacket`(`core/engine/designer_packet.go:16`): `# Message` 뒤에 `# Attachments` 절. 그 대화의 첨부를 턴 순서로, text는 `## <turn id> <name>` + 본문 fenced block, 이미지는 `## <turn id> <name> (이미지, 요청에 첨부)` 한 줄. text 본문은 이번 턴 것부터 지난 턴 것을 최신 순으로 첨부 예산(`designTextBudget(window, rest int) int` = `max(0, min(262144, window*3/10, window*27/25 − rest))`, `rest`는 text 본문 없이 만든 packet — 첨부 줄은 모두 `본문은 이번 요청에 없음` 모양으로 센다 — 의 rune 수)을 넘지 않는 데까지 파일 단위로 싣고 (예산을 넘는 파일은 건너뛰고 다음 파일을 본다), 싣지 못한 text는 `## <turn id> <name> (본문은 이번 요청에 없음)` 한 줄. 첨부가 없으면 절을 쓰지 않는다. `# Conversation`의 지난 턴에는 첨부 이름만 `(첨부: a.md, b.png)` 한 줄로 붙인다. `spec.Images`에는 이번 턴 이미지 전부와 지난 턴 이미지를 최신부터 원본 합계 15 MiB(`designImageBytes`)와 20개를 넘지 않는 데까지 싣고 (요청 안 순서는 턴·id 오름차순), 싣지 못한 이미지 줄은 `(이미지, 이번 요청에 없음)`으로 쓴다.
3. `runDesigner`: 답·실패를 쓸 때 meta = `Result.Last.Provider + "/" + Result.Last.Model`, `Result.Last.Input`, `spec.ContextTokens`.
4. 테스트 `core/engine/designer_attach_test.go`(새 파일, `t.Parallel()`, 기존 designer 테스트 fixture): 모델을 고른 턴은 그 provider·model·effort로 요청하고 fallback이 없다, 안 고른 턴은 `roles.designer`; text 첨부 본문과 이미지 줄이 packet에 있고 이미지가 요청 user Item에 실린다; 지난 턴 이미지가 15 MiB나 20개를 넘으면 오래된 것부터 빠지고 그 줄이 `이번 요청에 없음`이다; `designTextBudget` 표 테스트(window 200,000·rest 10,000 → 60,000; rest 190,000 → 26,000; rest 220,000 → 0; window 1,000,000·rest 0 → 262,144); `ContextTokens=200000`이고 나머지가 작으면 70,000 rune 파일은 `본문은 이번 요청에 없음`, 10,000 rune 파일은 실린다; 예산을 넘는 지난 턴 text는 오래된 것부터 빠진다; 모델을 고른 턴의 `MaxInputChars`가 고른 window 기준이다; 답한 턴의 `answered_model`·`context_used`·`context_window`.

**완료 조건.** gate exit 0. 위 테스트와 기존 designer 테스트 통과. 변경 허용 경로: `core/engine/designer.go`, `core/engine/designer_packet.go`, `core/engine/designer_attach_test.go`, `core/engine/designer_test.go`, `theora.budget.json`. touches: `core/engine/designer.go`, `core/engine/designer_packet.go`. deps: `design-turn-store`, `image-input`.

## 4. 채팅 화면 (`design-chat-screen`)

현재 입력창·정지 상태·초안 패널·읽기 표시의 계약은 [design-chat-controls §3–5](design-chat-controls.md#5-읽는-위치와-표시)가 정본이다. 연결된 입력 DOM 수명·조합 및 첫 전송 연결은 [chat-input-stability §2–4](chat-input-stability.md#2-연결된-입력창을-유지한다)를 따른다. 같은 대화 갱신·초안 탭 전환에서는 입력과 조상을 교체/분리하지 않고 value/selection/focus 복원 없이 내용 영역만 갱신한다. 이벤트는 composer 생성 때 한 번 연결하며 조합 중 Ctrl+Enter와 send는 전송하지 않는다. 파일 준비의 늦은 결과는 chat ID뿐 아니라 현재 연결된 composer 수명을 확인한다. 다른 대화 이동·화면 이탈·등록 후 읽기 전용 전환은 편집 종료다. 입력 외형·전송 전 이미지 썸네일은 [chat-compose §2–4](chat-compose.md#2-배치와-소유권)를 따른다. 현재 채팅/초안 배치 정본은 [chat-experience §2·§12](chat-experience.md#2-화면과-사용자-동작)다. 얇은 입력 테두리 안에 + 첨부·textarea·조건부 전송/정지를 같은 줄에 두고 여러 줄에서도 두 버튼을 아래에 맞춘다. 빈 값/공백만이고 첨부가 없으면 전송을 숨기고 첨부만 있으면 표시·전송한다. 밖의 다음 형제 도구 줄 오른쪽에는 모델/effort를 둔다. queue/steer·Fast/검색 dropdown/추론 바 연결은 후속 UI Task 범위다. 채팅은 772px 읽기 폭, 초안은 오른쪽 패널과 기존 설계/Task/JSON 탭을 유지하며 테마 변수로 여백과 typography를 적용한다. 응답 아래에는 실제 완료 시각·저장된 생성/완료 시각 차이의 소요·실제 answered_model·token/cache·마지막 완료 요청 context를, 머리에는 누적 사용량을 표시한다. 없는 시각이나 측정 모델을 만들지 않는다. textarea 강조선·select 화살표와 전용 여백만 제거하고 버튼/select의 키보드 포커스는 유지한다. 테두리 없는 컨트롤, `.panel-tabs`와 layout 우상단 고정 토글을 사용한다. pending 클릭은 해당 chat/turn 정지이며 정리 중에는 비활성, Ctrl+Enter는 전송 전용이다. 패널 ×만 제거하고 복사·localStorage·진행 로그·base의 등록 배선은 유지한다. 등록 UI의 소유권은 `design-chat-flow`에 있다. 아래 항목은 `design-chat-screen` Task의 이력이다.

읽기 위치는 §5.1의 하단 40px 규칙과 turn id + user/answer anchor를 쓴다. 입력 높이·첨부·패널·이미지·진행 로그·화면 크기 변경도 같은 외부 보정 경계를 지나며 전송 성공은 강제로 하단으로 보내지 않는다. 새 대화는 하단이다. 같은 대화 갱신에는 observer를 중복 없이 유지하고 다른 대화 이동/화면 이탈 때 해제한다. 진행 node·커서·열림 상태와 내부 로그/원문 스크롤은 보존한다. 현지 HH:MM과 사용자/답 사이를 포함한 날짜 경계, 목록/머리의 공유 제목(초안이 없으면 기존 title), 마지막 완료 요청의 모델·턴 관측과 현재 선택 모델의 비교는 §5.2–5.3을 따른다. `다음 요청에서 확인`·`측정값 없음`·`창 크기 미확인`은 서로 다른 상태다. 아래 화면 항목은 기존 Task 이력이며 이 현재 계약이 우선한다.

**API** (`cmd/theora/console_design.go`):

1. `POST /design/send` 본문: `{chat, text, model?, attachments?: [{name, mime, data(base64)}]}`. 이 경로만 본문 상한 16 MiB (`consoleBody`에 상한 인자를 더하고 다른 경로는 64 KiB 그대로). `model`은 `{provider, model, effort}`이며 `consoleModelChoices`의 목록에 있는 provider·model이고 effort가 설정 Role 카드가 받는 값이어야 한다 (아니면 400). 저장할 때 `context_tokens`는 서버가 이 순서로 정한다: (a) `roles.designer` 항목 중 같은 provider·model에 `context_tokens`가 있으면 그 값, (b) `config.ResolveContextTokens("designer", config.Role{Provider, Model}, catalog)`(catalog·내장 표), (c) 다른 역할 항목 중 같은 provider·model의 `context_tokens` 중 가장 작은 값. 0이거나 오류이면 400 `이 모델의 컨텍스트 창을 모릅니다. 설정에서 컨텍스트 창을 적으세요`. 첨부 검사는 store(1절)의 오류를 400으로.
2. `GET /api/design/<id>`의 turn에 `cached`, `model`(고른 값 객체 또는 null), `answered_model`, `context_used`, `context_window`, `attachments`(`id, name, mime, size`); chat에 `cached` 합계와 `context_used`·`context_window`·`context_model`·`context_turn`. [design-chat-controls §5.3](design-chat-controls.md#53-컨텍스트)이 이 컨텍스트 계약을 대체한다: 가장 최근 유효 측정 모델(provider/model)이 있는 턴의 값과 원래 모델·턴을 함께 준다. 실패·정지의 유효 측정도 포함하며 최신 턴이 미측정이면 이전 관측은 이전 턴으로만 표시한다. 관측이 없으면 모델은 빈 문자열, 턴·used·window는 0이다. engine은 마지막 본 요청의 agent Last를 쓰고 compaction delta·누적 usage를 쓰지 않는다. 실제 모델=spec 모델일 때만 spec 창을 쓰며, 다른 실제 모델은 같은 provider/model의 명시 역할 창 중 최솟값 또는 기존 config 내장 표만 사용하고 새 카탈로그 조회·추정 없이 미확인은 window=0이다. 입력·읽기·현재 선택 모델과 비교하는 UI 변경은 같은 설계 §4·§5를 따른다 (옛 Task 이력은 유지).
3. `GET /api/design/attachment/<id>`: 그 첨부의 바이트를 mime으로 (`Content-Disposition: inline`, `X-Content-Type-Options: nosniff`). text도 `text/plain; charset=utf-8`. 같은 Sec-Fetch-Site 검사.

**화면** (`cmd/theora/console/design.js`, `console.css`의 design 규칙):

1. **상자 제거.** `.design-layout`의 세 영역은 테두리·radius·padding 상자가 아니다. 왼쪽 목록(폭 240px)과 오른쪽 초안(폭 440px)은 안쪽 경계에 1px 세로선만 있고, 가운데 대화가 남은 폭을 채운다. 높이는 화면 끝까지이고 각 영역이 따로 스크롤한다.
2. **대화 머리** (가운데 위, 한 줄): 제목, 합계 `입력 N (캐시 M) · 출력 K · 컨텍스트 U / W (p%)`, 오른쪽 끝 초안 토글 아이콘 버튼 `id="design-draft-toggle"`(`aria-expanded`, title `초안 열기`/`초안 닫기`). 토큰 수는 1,000 이상이면 `12.3k`.
3. **메시지.** 메시지 열은 최대 820px로 가운데. 사용자 메시지는 오른쪽 정렬 말풍선(배경 `var(--bg-sub)`, radius 14px, 최대 폭 80%)과 그 아래 첨부 칩(이름·크기, 이미지는 썸네일 높이 96px, 클릭하면 `/api/design/attachment/<id>`를 새 탭). 설계자 답은 배경 없이 왼쪽 본문(`V.md`)이고 아래에 작은 회색 한 줄 `answered_model · 입력 N (캐시 M) · 출력 K · 컨텍스트 U / W (p%)`. `사용자 ·`/`설계자 ·` 머리 줄은 없애고 시각은 메시지 위에 마우스를 올리면 보이는 title로. 답하는 중이면 왼쪽에 점 세 개 애니메이션과 `설계자가 답하는 중입니다`; 엔진이 꺼져 있으면 지금 문장; 오류는 빨간 한 줄.
4. **입력창** (가운데 아래, 메시지 열과 같은 폭): 테두리 radius 14px 상자 하나 안에 위에서부터 (a) 첨부 칩 줄(각 칩에 × 제거), (b) `textarea#design-text`(테두리 없음, 1–10줄 자동 높이), (c) 아래 줄: 왼쪽 클립 아이콘 버튼 `id="design-attach"`(숨긴 `input type=file multiple`, accept는 `image/png,image/jpeg`와 `text/*,.md,.go,.js,.ts,.json,.yaml,.yml,.toml,.sql,.css,.html,.txt,.log`), 모델 select `id="design-model"`과 effort select `id="design-effort"`, 오른쪽 끝 원형 보내기 아이콘 버튼 `id="design-send"`(위쪽 화살표 SVG, `aria-label="보내기 (Ctrl+Enter)"`). 입력창 밖의 전체 폭 버튼은 없다. 이미지는 긴 변이 2,000px를 넘으면 canvas로 2,000px로 줄여 같은 mime으로 다시 만든다 (jpeg 품질 0.9). 클라이언트도 1절의 개수·크기 규칙을 먼저 검사하고 text 파일이 UTF-8로 읽히지 않으면 칩을 만들지 않고 오류를 보인다. 이미지 붙여넣기(paste 이벤트의 이미지 파일)도 첨부로 받는다. Ctrl+Enter로 보낸다. 답하는 중이면 보내기는 비활성.
5. **모델 select**: 첫 항목 `기본 (<roles.designer 첫 모델>)`(값 없음), 그 뒤는 설정 Role 카드의 모델 메뉴와 같은 목록이다: Role 화면처럼 `/api/settings/models`(provider 실시간 조회, `console.js:422`)를 불러 `/api/settings`의 `models_shown`이 있으면 그 목록으로 거른다. 조회 전에는 `/api/settings`의 `models`로 먼저 그린다. 처음 선택값은 그 대화 마지막 턴의 `model`, 없으면 `기본`. 보내기는 보이는 선택을 그대로 보낸다: `기본`이면 `model` 생략, 아니면 provider·model·effort 명시. `기본`일 때 effort select는 비활성.
6. **초안 패널**: 토글로 열고 닫는다. 상태는 브라우저 `localStorage` `theora.design.draft`(`open`/`closed`, 읽기·쓰기 try/catch); 저장 값이 없으면 초안이 있을 때 열림, 없을 때 닫힘. 닫히면 대화가 그 폭을 쓴다. 패널 안은 지금처럼 머리 `초안 r<n>`·`Goal로 등록`·탭(설계·Task·JSON)이며 상자 테두리는 없다.
7. 폭 1000px 미만: 목록은 위 가로 줄(대화 제목 칩), 초안 패널은 열면 대화 위에 덮는 오른쪽 패널(폭 100%, 닫기 버튼).
8. 기존 동작은 그대로다: 입력 중 text·스크롤 위치 보존(`draw`), 등록 확인 dialog, 오류 문장들.

**테스트** (`cmd/theora/console_design_test.go`): `TestConsoleDesignSend`에 model(목록 밖 → 400, 정상 → 턴에 `context_tokens` 포함 저장, designer 항목의 `context_tokens`가 catalog보다 우선, catalog에 없고 두 역할에 200,000·1,000,000이 있으면 200,000, window를 모르는 모델 → 400), 첨부(정상 png·text, mime 불일치 400, 64 KiB 넘는 본문이 이 경로에서는 받아지고 다른 쓰기 경로에서는 여전히 거부), `TestConsoleDesignAttachment`(바이트·mime·nosniff, 없는 id 404, cross-site 403), `TestConsoleDesignAPI`에 새 필드. `TestConsoleDesignScreen`·`TestConsoleDesignWiring`은 새 id(`design-draft-toggle`, `design-attach`, `design-model`, `design-effort`, `design-send`의 `aria-label`)와 `theora.design.draft`를 더하고, 없어진 문장(`보내기 (Ctrl+Enter)` 버튼 글자, `비캐시 입력`)의 단언을 고친다. CSS 단언: `console.css`의 `.design-layout>aside,.design-layout>section` 규칙에 `border-radius`가 없다.

**완료 조건.** gate exit 0. 위 테스트 통과. 변경 허용 경로: `cmd/theora/console_design.go`, `cmd/theora/console_write.go`, `cmd/theora/console_api.go`, `cmd/theora/console_design_test.go`, `cmd/theora/console_write_test.go`, `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `cmd/theora/console/views.js`(공용 함수 재사용에 필요한 export만), `theora.budget.json`. touches: `cmd/theora/console_design.go`, `cmd/theora/console_write.go`, `cmd/theora/console_api.go`, `cmd/theora/console/design.js`, `cmd/theora/console/console.css`. deps: `design-turn-store`.

## 5. 착륙 뒤

- 콘솔 재빌드 뒤 브라우저로 확인: 메시지 보내기(아이콘), text·이미지 첨부, 모델 바꿔 보내기와 답 아래 모델 이름, 컨텍스트 표시, 초안 토글 유지, 1000px 미만 배치.

### `chat-layout` 브라우저 확인 — Round 2 실행 증거

확인 이름: **설계 입력과 패널**. 정적 문자열 단언과 별도로 실제 headless Chromium에서 후보 자원을 로드하고 CDP의 마우스·키보드 입력, DOM geometry, computed style, HTTP 요청과 저장 결과를 검사했다.

**환경과 격리.** Windows (브라우저 UA: Windows NT 10.0; Win64; x64), Node v24.16.0, Chrome/149.0.7827.55 (CDP 1.3, revision `3188f8a607ae7e067593be8aab7f02d2451fec07`), viewport 1280×900 및 375×900, device scale factor 1, 밝은/어두운 테마. 기존 브라우저 캐시의 실행 파일을 사용하고 새 임시 프로필로 띄웠다 (`--headless=new --remote-debugging-port=0 --user-data-dir=<temp> --no-first-run --disable-background-networking --disable-sync --disable-extensions --no-proxy-server --no-sandbox`). 운영 DB·설정·프로필과 실제 provider는 사용하지 않았다.

**Fixture.** 허용된 `console_design_controls_test.go`에 일회성 `TestConsoleDesignBrowserRuntime`을 추가해 실행했다. `writeConsole`의 임시 project/store와 random loopback port의 `httptest` 서버에서 후보의 `design.js`·`console.css`·`views.js`를 실제 HTTP로 제공했다. 화면의 sidebar/workspace/header/content 틀에 `design.create`를 연결했으며 get/post는 브라우저 fetch, reload는 실제 `design.draw`다. `/api/settings`·`/api/settings/models`만 186자 모델 이름을 주는 격리된 fixture로 대체했다. 165자 이름의 text 첨부는 브라우저 File/DataTransfer로 기존 파일 입력에 넣었다. 대화·초안·pending 턴·연결 run·로그 event는 임시 store에 생성했다.

`/design/stop`, `/design/send`, `/api/design`, `/api/log`는 실제 `uiHandlerControl`을 통과했다. 서버 주소를 random port와 일치시켜 Host/Origin 검증도 통과했다. 정지 요청의 응답을 채널로 지연시켜 중복 클릭을 확인한 뒤 실제 정지 처리로 넘겼다. 정리 완료는 fixture endpoint에서 연결 run에 `FinishRun(interrupted)`를 적용한 뒤 API를 다시 읽었다. 따라서 실제 HTTP 정지/영속 상태/정리 상태/다음 전송을 확인한 것이며, 이 브라우저 검사 자체에서 provider 취소나 엔진 worktree 정리를 실행했다고 주장하지 않는다. 진행 표시에는 실제 로그 API를 사용하되 주입된 로그 본문 renderer는 event 개수와 cursor를 표시하는 fixture였다. 기존 공용 로그 본문의 모든 렌더링까지 검증한 것은 아니다.

브라우저가 없는 환경의 merge gate에 새 필수 런타임을 넣거나 테스트를 skip하지 않도록 일회성 실행 fixture는 확인 후 제거했다. 기존 `TestConsoleDesignControls`·`TestConsoleDesignPanel`은 계속 정적 배선 테스트로 남으며 이 브라우저 증거를 대신하지 않는다.

**확인 항목과 관측.**

| 항목 | 실제 브라우저 관측 |
| --- | --- |
| 승인 입력 배치·안쪽 전송 | 네 viewport/theme 조합에서 전송 아이콘은 textarea 오른쪽이면서 composer 경계 안에 있었다. 첨부 버튼은 textarea 아래, 모델은 첨부 오른쪽이었다. textarea는 실제 input event로 높이를 갱신했다. |
| 긴 모델·첨부 | 186자 모델을 명시 선택하고 165자 첨부 칩을 표시한 네 조합에서 document 및 composer의 `scrollWidth > clientWidth` 판정은 false였다. 숨겨서 통과시키지 않았으며 모델·첨부 제거 컨트롤은 그대로 있었다. |
| hover·키보드 포커스 | CDP mouseMoved로 첨부 버튼을 hover: 밝음 `rgb(247, 247, 248)`, 어두움 `rgb(24, 24, 27)` (각 테마의 `--bg-sub`). 첨부 버튼에서 실제 Tab 입력 뒤 모델 컨트롤은 `:focus-visible=true`, `outline=solid 2px`, `border=0px`였다. |
| 패널 전후 고정 토글 | 실제 마우스 클릭으로 열고 닫은 전후 토글 좌표는 1280px에서 `(1238,58)`, 375px에서 `(333,58)`, 크기는 모두 `30×30`으로 동일했다. 열린 좁은 overlay에서도 `elementFromPoint`가 토글 버튼을 반환했다. |
| 탭·패널 조작 | 열린 패널에서 JSON 탭을 실제 클릭하고 복사 버튼의 출현 및 `aria-pressed=true`를 확인한 뒤 같은 토글로 닫았다. |
| 진행 표시 | 실제 클릭으로 펼치기 → draw 갱신 뒤 동일 progress node와 열린 상태 유지 → 로그 요청 횟수 증가(폴링) → 다시 클릭하여 접기를 확인했다. |
| Ctrl+Enter·중복 방지 | pending 입력에서 실제 Ctrl+Enter 키 입력 뒤 post 수는 0. 정지 아이콘 클릭 뒤 `/design/stop {chat:1,turn:1}` 한 건, HTTP 응답을 지연한 동안 추가 클릭 후에도 한 건이었다. |
| 실제 정지→정리→전송 | 정지 응답 뒤 실제 API/화면에 `사용자가 생성을 정지했습니다.`가 나타났고 버튼은 비활성 `생성 정리 중`. 작성 text와 첨부 칩은 남았다. 연결 run 종료와 API 갱신 뒤 활성 전송 아이콘으로 돌아왔고 `/design/send`가 성공했다. Go에서 저장된 첫 턴의 정지 표식과 다음 턴의 `정리 뒤 전송` text도 검사했다. 성공 뒤에만 입력이 비워졌다. |

**후보 자원 SHA-256.** 브라우저 실행 중 embed된 자원을 측정했다.

```text
design.js    72eb5a7ae105fded5706c0e73e64758202d96323b764a3eae51b47df5a0c2f3d
console.css  86d8f8955596027cb5a244df03df0e9057bd4ba234829a11ca10ed715d337f3f
```

**직접 실행한 명령과 최종 원문 결과** (일회성 fixture의 최종 실행; exit 0):

```text
go test ./cmd/theora -run ^TestConsoleDesignBrowserRuntime$ -count=1 -v -timeout=3m

Environment {"protocolVersion":"1.3","product":"Chrome/149.0.7827.55","revision":"@3188f8a607ae7e067593be8aab7f02d2451fec07","userAgent":"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/149.0.0.0 Safari/537.36","jsVersion":"14.9.207.21"}
PASS layout 1280 light {"toggle":{"x":1238,"y":58,"w":30,"h":30,"right":1268,"bottom":88},"focus":{"id":"design-model","visible":true,"outline":"solid","width":"2px","border":"0px"},"hover":{"actual":"rgb(247, 247, 248)","expected":"#f7f7f8"},"overflow":false}
PASS layout 1280 dark {"toggle":{"x":1238,"y":58,"w":30,"h":30,"right":1268,"bottom":88},"focus":{"id":"design-model","visible":true,"outline":"solid","width":"2px","border":"0px"},"hover":{"actual":"rgb(24, 24, 27)","expected":"#18181b"},"overflow":false}
PASS layout 375 light {"toggle":{"x":333,"y":58,"w":30,"h":30,"right":363,"bottom":88},"focus":{"id":"design-model","visible":true,"outline":"solid","width":"2px","border":"0px"},"hover":{"actual":"rgb(247, 247, 248)","expected":"#f7f7f8"},"overflow":false}
PASS layout 375 dark {"toggle":{"x":333,"y":58,"w":30,"h":30,"right":363,"bottom":88},"focus":{"id":"design-model","visible":true,"outline":"solid","width":"2px","border":"0px"},"hover":{"actual":"rgb(24, 24, 27)","expected":"#18181b"},"overflow":false}
PASS progress expand/refresh/poll/collapse
PASS actual HTTP stop → disabled cleanup; Ctrl+Enter send-only; input/attachment retained [{"path":"/design/stop","payload":{"chat":1,"turn":1}}]
PASS cleanup completion → actual HTTP send, composer cleared only on success
--- PASS: TestConsoleDesignBrowserRuntime (2.32s)
PASS
ok github.com/almightie0214/igor-theora/cmd/theora 2.360s
```

초기 fixture 실행은 HTTP handler의 허용 Host와 random port 불일치로 실패했다. 위 최종 실행은 handler를 실제 listen address에 맞춘 뒤의 결과이며, 후보 UI/CSS를 변경해서 통과시킨 것이 아니다.

### `chat-reading` 브라우저 확인 — 설계 읽는 위치 (Round 1 자원)

**실행 환경.** Windows, Node, headless Chromium `Chrome/149.0.7827.55` (CDP 1.3, revision `3188f8a607ae7e067593be8aab7f02d2451fec07`), 브라우저 현지 시간대 `Asia/Seoul`. viewport 1280×900·375×900, 밝은/어두운 테마 네 조합과 읽는 중 1280×740으로 변경을 검사했다. 캐시된 브라우저 실행 파일과 새 임시 프로필, random loopback `httptest` 서버를 사용했다. 운영 `.theora/`·설정·실제 provider는 사용하지 않았다.

**Fixture와 한계.** 허용 경로 `console_design_reading_test.go`의 일회성 `TestConsoleDesignReadingBrowser`에서 후보 embed 자원 `design.js`·`console.css`·`views.js`를 HTTP로 제공했다. 실제 `design.create`/`draw`와 DOM event handler를 실행했고, CDP Runtime 평가로 scrollTop·메시지 bounding rect·레이아웃·표시 문자열·node 동일성·로그 요청 after를 검사했다. 입력은 textarea input, File/DataTransfer change, 버튼 click, 모델 change로 전달했다. 네트워크 get/post와 로그 본문 renderer는 메모리 fixture다. 전송 성공/답 추가와 SSE처럼 요청 중 지연된 redraw를 주입했으며 실제 SSE transport·provider·store 쓰기를 이 검사에서 실행했다고 주장하지 않는다. 진행 로그 본문은 높이가 있는 fixture 행이며 공용 로그 renderer 전체의 검증은 아니다. 이미지 로딩은 fixture SVG를 실제 HTTP로 받아 수행했다. ResizeObserver/MutationObserver를 원래 API의 subclass로 계수해 재렌더 뒤 각 1개, 이탈 뒤 각 0개를 확인했다. 브라우저/Node를 gate 필수 의존으로 만들거나 skip을 넣지 않도록 일회성 fixture는 실행 뒤 제거했다. 영구 `TestConsoleDesignReading`은 정적 배선 회귀 검사이고 아래 실제 동작 증거를 대신하지 않는다.

**관측.**

- 네 viewport/theme 조합에서 입력 확대(220px 상한)/축소·첨부 추가/삭제·패널 토글 뒤 하단 오차 ≤2px, 입력과 thread 겹침 없음, document 가로 넘침 없음.
- 하단에서 비예약 크기 이미지 로딩·전송 성공·답 추가/redraw 뒤에도 하단.
- 위로 읽을 때 입력 크기 변경·앞 메시지 이미지 로딩·패널 토글·전송/redraw·지연 요청 중 입력 뒤 동일 메시지 키와 상대 위치 오차 ≤2px. 요청 도중 쓴 입력도 유지.
- 진행 로그 펼침/접힘·폴링 뒤 외부 하단, 위를 읽을 때는 anchor 유지. redraw 뒤 progress node 동일성·열림 상태·내부 scrollTop=100 유지, 후속 요청에 after>0. 첫 브라우저 검사에서 내부 scrollTop이 0으로 바뀌는 것을 발견해 재삽입 전후 로그/원문 위치를 보존하도록 수정했다.
- viewport 변경 뒤 anchor 유지, anchor 턴 제거 때만 기존 scrollTop 제한 복원, 새 대화는 하단. 재렌더와 화면 이탈의 observer 계수 확인.
- 현지 자정을 넘는 같은 턴의 사용자/답 사이에 `2026-10-13`/`2026-10-14`, 시각 `23:59`/`00:01`. 빈 문자열 answered_at을 넣은 실패 fixture에는 time 없음, 정지 fixture의 저장 시각은 `03:04`. 이 실행은 실제 API의 Go zero time 문자열을 검증하지 않았으며 해당 누락은 아래 Round 2에서 따로 확인했다.
- 목록/머리 공유 초안 제목, 초안 없는 대화의 기존 title, 등록 뒤 같은 제목에 G-9·상태·링크. 명시 beta 선택과 alpha 관측은 `다음 요청에서 확인` 및 alpha 관측 설명, beta 실측 갱신은 30%, 창 0은 `창 크기 미확인`, 모델 없는 관측은 `측정값 없음`, 실제 입력 0은 0%. 기본 역할 alpha→beta 변경도 동일 비교.

**후보 자원 SHA-256.**

```text
design.js    d0f9e19be123db800cbe5ab7678814fe0e987ef07957b8cb1f221cd4bff95df2
console.css  411449f5de143c2b3f9fdc7e68b68413245fa4a6ba2f0ce6e1c98a8eca852b8c
```

**직접 실행한 명령과 최종 원문 결과** (일회성 fixture 최종 실행, exit 0):

```text
go test ./cmd/theora -run ^TestConsoleDesignReading -count=1 -v -timeout=3m

PASS bottom/resize/attachments/panel 1280 light ok
PASS bottom/resize/attachments/panel 1280 dark ok
PASS bottom/resize/attachments/panel 375 light ok
PASS bottom/resize/attachments/panel 375 dark ok
Local zone Asia/Seoul
PASS bottom image/send/reply ok
PASS shared title/local midnight/context ok
PASS registered title/default model/missing timestamps ok
PASS anchor/resize/image/send/SSE input ok
PASS progress node/cursor/open/internal scroll/external correction ok
PASS viewport anchor setup ok
PASS viewport resize anchor ok
PASS past-reading progress changes/program correction/anchor absence ok
PASS new chat bottom/observer departure ok
--- PASS: TestConsoleDesignReadingBrowser (15.08s)
PASS
ok github.com/almightie0214/igor-theora/cmd/theora 15.102s
```

초기 일회성 fixture 실행은 평가 코드의 줄바꿈 escaping, 실시간 모델 목록 fixture 모양, 등록 상태 해제 뒤 composer redraw 누락 때문에 실패했다. fixture를 바로잡은 최종 실행과 후보의 내부 로그 위치 수정 후 결과를 위에 기록했다.

### `chat-reading` Round 2 — API zero time 회귀 확인

`answered_at`이 없는 pending·옛 실패의 실제 API 표현은 `0001-01-01T00:00:00Z`다. `localTime`은 기존 `views.js`의 `dateAt`처럼 `0001`로 시작하는 시각을 없는 값으로 처리한다. 따라서 답의 `<time>`·날짜 구분선뿐 아니라 날짜 경계의 내부 상태도 갱신하지 않는다.

**검증 범위와 환경.** Windows, 위와 같은 Chromium 149.0.7827.55/CDP 1.3, 임시 프로필·loopback `httptest` 서버, 시간대 `Asia/Seoul`을 CDP로 고정. `readingTimeRows`는 pending·옛 실패·다음 날 완료·정지 `store.DesignTurn`을 실제 `designTurnRow`에 전달하고 그 결과를 `json.Marshal`했다. 이 JSON을 후보 `design.create`/`draw`에 공급해 DOM을 검사했다. 시각은 현지 `23:58`, `23:59`, 다음 날 `00:00`/`00:01`, 정지 `00:02`/`00:03`이다. 첫 두 턴의 답에는 `<time>`이 없고 날짜 구분선은 정확히 `2026-10-13,2026-10-14` 두 개뿐이었다. 이전 zero time이 날짜 상태를 바꾸어 뒤 턴의 구분선을 추가하는 회귀도 잡는 조건이다. 운영 DB·실제 provider는 쓰지 않았고 API row 생산/직렬화와 UI 렌더링을 연결했으며 store 조회나 HTTP API transport 자체를 실행한 것은 아니다.

영구 `TestConsoleDesignReadingTimes`는 실제 직렬화 값과 JS의 zero-time 제외 순서, 날짜 상태 변경 전 반환을 검사한다. 일회성 `TestConsoleDesignReadingTimeBrowser`는 위 DOM 결과를 실제 Chromium에서 검사했으며, 외부 런타임을 gate 필수 의존으로 만들거나 skip을 넣지 않도록 실행 후 제거했다. 수정 guard만 잠시 제거하고 이 동일 브라우저 검사를 실행했을 때 `invented answer time 1`로 실패했으며 guard를 복구한 뒤 다시 통과했다.

**수정 자원 SHA-256.** `design.js` = `6e08ed0c3a37a851a38990f771efecb3862682bb97b1bdf0bd7122c473c12fc0`. CSS는 Round 1 이후 바꾸지 않았다. Round 1의 전체 읽기 검사는 그때의 자원에 대한 증거이며 이번 브라우저 실행은 zero-time 시각/날짜 경계의 수정에 집중했다.

**직접 실행한 최종 명령과 원문 결과** (guard 복구 후, exit 0):

```text
go test ./cmd/theora -run ^TestConsoleDesignReadingTime -count=1 -v -timeout=2m

=== RUN   TestConsoleDesignReadingTimes
--- PASS: TestConsoleDesignReadingTimes (0.00s)
=== RUN   TestConsoleDesignReadingTimeBrowser
PASS actual API zero time: pending/old failure have no answer time/date; next-day boundary and completed/stop clocks intact
--- PASS: TestConsoleDesignReadingTimeBrowser (0.88s)
PASS
ok github.com/almightie0214/igor-theora/cmd/theora 0.895s
```

### `goal-review` — 정지 뒤 최종 로그와 열린 화면의 기본 역할 갱신

정지 의도 저장으로 턴이 non-pending이 되어도 연결된 run은 정리 중일 수 있다. `design.js`는 `/api/log`의 `run.open`이 true인 동안 마지막 조회를 유지하고, 실제 닫힌 응답을 공용 renderer에 전달한 뒤 종료한다. 처음부터 정리 중인 턴을 열어도 `turn.stopping`으로 조회를 시작한다. 빈 응답·조회 오류만으로 마지막 조회를 마감하지 않는다. 진행 node·커서·펼침 상태와 기존 2초 폴링을 재사용한다.

설계 `draw`는 같은 대화의 SSE 재그리기를 포함해 매번 `/api/settings`를 읽는다. 이 경로는 설정·보관 목록만 읽으며 provider 후보 조회를 추가하지 않는다. 유효한 draw의 설정을 모델 목록·기본 모델 이름·컨텍스트 비교에 함께 적용하고, 같은 대화에서 작성 중인 text와 명시 모델/effort는 유지한다. 기존 진입 때만 갱신하던 검사는 다른 탭에서 역할을 바꾼 뒤 열린 대화가 재그려지는 경계를 놓쳤다.

**실행한 브라우저 회귀 검사.** 허용된 `console_design_reading_test.go`에 일회성 `TestConsoleDesignReviewBrowser`를 넣어 실행했다. Windows, Node 24.16.0, Chromium 149.0.7827.55/CDP 1.3, 새 임시 프로필·loopback `httptest` 서버에서 후보 embed 자원 `design.js`·`views.js`·`console.css`를 사용했다. `console.js`의 `drawLogRun`부터 `paintEventBody`까지 실제 공용 renderer 함수를 그대로 추출해 `design.create`에 주입했다. 실제 DOM에서 다음을 검사했다.

- pending run의 model_request·미완료 tool_call을 받은 뒤 패널을 펼침 → 정지 표식과 `stopping:true`로 같은 대화 redraw → `/api/log` 응답은 여전히 `open:true`. 다음 조회가 유지되고 `after=2`였다.
- 빈 응답과 조회 오류를 주입해도 마지막 조회 유지, 오류 표시 후 정상 응답에서 해제. 늦은 정리 event seq 3을 받아 추가한 뒤 redraw에도 같은 progress node·section·펼침 상태 유지.
- 지연 종료 후 `stopping:false`로 redraw → `open:false`, `after=3` 응답의 최종 event seq 4 추가. 실제 공용 renderer가 `run-open`과 `.event-waiting`을 제거하고 미완료 tool의 `실행 중…`을 `—`로 마감. 이후 폴링과 불필요한 재조회 없음.
- 이미 정지됐으나 정리 중인 턴으로 새 화면 진입: 접힌 상태에서도 조회·폴링 시작, 닫힌 run 응답을 받은 뒤 종료.
- 대화를 떠나지 않고 기본 역할 alpha→beta 변경 후 redraw: 기본 option 이름 갱신, 이전 alpha 관측은 `다음 요청에서 확인` 및 원래 관측 설명, 새 beta 관측은 불일치 없이 30%. 작성 text 보존. 명시 alpha/low 선택 뒤 역할 변경·redraw에도 모델/effort 보존 및 명시 선택 기준 비교.

get 응답과 역할 변경은 메모리 fixture이며 실제 API transport·설정 저장·provider 취소·엔진 정리·SSE 연결을 실행한 검사가 아니다. SSE가 호출하는 동일 `design.draw` 경계를 직접 실행했다. 브라우저 interval은 계수 가능한 콜백으로 주입해 2초 로그 콜백의 유지/종료를 결정적으로 검사했으며 실제 2초 지연 측정은 하지 않았다. 운영 DB·설정·provider를 쓰지 않았다. 새 필수 브라우저 의존이나 skip을 gate에 넣지 않도록 일회성 fixture는 실행 후 제거했다. 영구 `TestConsoleDesignProgressFinish`·`TestConsoleDesignReadingRoleChanges` 및 기존 배선 테스트는 이 경계를 정적으로 고정하며 위 DOM 실행 증거를 대신하지 않는다.

**회귀 감도 확인.** run 종료 판정을 잠시 non-pending 기준으로 바꾸면 동일 브라우저 검사가 `stopped turn must still poll open run`으로 실패했다. 해당 수정만 복구하고 설정 조회를 이전의 진입/빈 캐시 조건으로 바꾸면 `same-chat settings not refreshed`로 실패했다. 두 수정 모두 복구한 최종 실행은 exit 0이었다. 최초 fixture 실행은 favicon 요청을 자원으로 처리한 테스트 서버 오류로 실패했으며, 404 처리 후 후보 자원을 변경하지 않고 통과했다.

**직접 실행한 최종 명령과 원문 결과** (일회성 fixture, 두 수정 복구 후):

```text
go test ./cmd/theora -run ^TestConsoleDesignReviewBrowser$ -count=1 -v -timeout=2m

=== RUN   TestConsoleDesignReviewBrowser
    console_design_reading_test.go:63: Environment {"protocolVersion":"1.3","product":"Chrome/149.0.7827.55","revision":"@3188f8a607ae7e067593be8aab7f02d2451fec07","userAgent":"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/149.0.0.0 Safari/537.36","jsVersion":"14.9.207.21"}
        PASS stopped open run → late event → closed run: same node, cursor, panel; real shared renderer closes run-open/waiting/tool; polling ends
        PASS same-chat default alpha → beta: old alpha mismatch, new beta 30%, text and explicit model/effort retained

--- PASS: TestConsoleDesignReviewBrowser (0.35s)
PASS
ok  github.com/almightie0214/igor-theora/cmd/theora 0.366s
```

### `compose-view` — 설계 입력창과 이미지 미리보기 브라우저 확인

정본: [chat-compose §2–4](chat-compose.md#4-검증). 기존 Task·실행 증거는 위에 그대로 두며 이 확인은 입력 외형과 전송 전 첨부 표시만 대상으로 한다.

**환경·격리.** Windows/amd64, Go 1.26.5, Node v24.16.0, headless Chrome 149.0.7827.55/CDP 1.3, viewport 1280×900 및 375×900, device scale factor 1, 밝은/어두운 테마의 네 조합에서 전체 시나리오를 반복했다. 설치된 Chromium 실행 파일과 새 임시 프로필을 사용했다. 시작 인자는 `--headless=new --remote-debugging-port=0 --user-data-dir=<temp> --no-first-run --disable-background-networking --disable-sync --disable-extensions --no-proxy-server --no-sandbox`다. 운영 데이터·설정·provider·외부 네트워크를 사용하지 않았다.

**실행 대역.** 허용된 `console_design_compose_test.go`에 일회성 `TestConsoleComposeBrowser`를 넣었다. loopback `httptest` 서버가 후보 embed `design.js`·`views.js`·`console.css`, sidebar/workspace/header/content 틀과 외부 테스트 module을 제공했다. 모든 응답에 현재와 같은 `Content-Security-Policy: default-src 'self'`를 적용했다. 테스트 module은 실제 `design.create`/`draw`를 사용했다. get은 20개 완료 메시지·긴 모델명·대화 상태의 고정 메모리 응답, post는 실제 loopback fetch의 `/design/send`·`/design/stop` 400/200 고정 응답이다. 요청 직전에 포착한 payload의 base64를 디코딩하여 최종 전송 이미지와 미리보기의 **모든 RGBA 픽셀을 비교**했다. 서버 저장·provider 취소·엔진 정리는 이 검사 대상이 아니다.

실제 CDP Tab/Home/Shift+Tab으로 버튼/select 포커스·네이티브 모델 선택·textarea 포커스를 확인했다. 나머지 조작은 실제 DOM click/input/change와 File/DataTransfer, 이미지 파일을 가진 paste event로 실행했다(운영체제 파일 dialog/클립보드 자체의 자동화가 아니다). 파일 선택으로 40×80 PNG, 붙여넣기로 160×80 JPEG, 파일 선택으로 2400×1200 JPEG와 긴 이름의 text를 추가했다. 최종 JPEG는 2000×1000, 썸네일은 최대 96px이며 text에는 canvas가 없었다. 원본과 재인코딩 결과를 구별할 수 있는 색 영역을 사용했다. 긴 파일명과 모델명에서도 document/첨부 줄의 가로 넘침이 없었다.

**실패·경쟁·읽기.** 잘못된 PNG, UTF-8 오류, 256 KiB 초과 text, 5 MiB 초과 PNG, 10 MiB 합계 초과 및 5개 개수 제한을 실제 파일 queue로 검사했다. 테스트 module에서 작은 canvas의 `getContext`만 null로 바꿔 준비 실패를 주입하고 원래 메서드로 되돌렸다. bitmap close를 계수해 성공·실패 모두 해제를 확인했다. HTTP 400과 post Promise rejection(`fixture network`, 통신 실패의 UI 경계 대역)을 각각 주입하여 작성 text·정상 첨부·미리보기·명시 모델/effort가 남는지 확인했다. 정상 200 뒤에는 작성 입력·첨부만 비워졌다. 같은 대화 SSE가 사용하는 `draw` 경계를 직접 호출해 같은 canvas 참조·작성 text를 검사했다(실제 SSE 접속 검사는 아니다). 이미지 디코딩 Promise를 붙잡은 동안 대화를 바꾼 뒤 해제해 새 대화에 결과가 붙지 않음을 확인했다.

pending 버튼은 정확한 `{chat:1,turn:99}`의 stop을 보냈다. stop 400에도 첨부를 유지했고, stop 200/정리 중 fixture에서는 버튼이 비활성, 완료 fixture 뒤에는 전송 상태였다. 하단과 위쪽 메시지 key/상대 offset을 각각 검사하면서 입력 확대/축소·썸네일 추가/제거·패널 토글을 실행했다. 도구 줄 wrap 경계는 테스트에서 모델 도구 줄의 inline width를 잠시 100%로 만들어 실제 두 줄 배치/ResizeObserver 보정을 강제한 뒤 원복했다. 네 화면 조합에서 하단과 위쪽 읽기 위치가 유지됐다. 픽셀·geometry·computed style의 직접 브라우저 검사이며 정적 배선 검사로 이 결과를 대체하지 않았다.

**회귀 감도.** 최종 bytes 대신 원본 file bytes를 preview에 전달하는 수정만 잠시 넣으면 동일 검사가 `preview pixels differ from request large.jpg`로 실패(exit 1)했다. 원복한 최종 후보의 전체 실행은 아래처럼 exit 0이다. 초기 대역은 마지막 option에서 ArrowDown이 wrap한다고 잘못 가정하여 실패했고, 네이티브 Home 선택으로 수정했다. 또 stop 성공 후 바로 전송 가능해진다고 기다리던 대역을 정리 중/완료 fixture의 분리된 상태 전이로 고쳤다. 이 두 준비 오류를 production 동작 변경으로 우회하지 않았다.

브라우저 없는 일반 Linux/Windows gate에 의존성을 추가하지 않도록 **일회성 함수·Node 대역·임시 import는 실행 후 제거했다**. 영구 `TestConsoleDesignComposer`·`TestConsoleDesignPreview`는 태그 구조/CSS/최종 바이트·queue·수명·전송 필드 경계를 검사하며 브라우저 실행을 요구하거나 skip하지 않는다.

**최종 후보 자원 SHA-256 및 직접 실행 원문** (아래 명령 exit 0):

```text
go test ./cmd/theora -run ^TestConsoleComposeBrowser$ -count=1 -v -timeout=3m
=== RUN   TestConsoleComposeBrowser
    console_design_compose_test.go:93: design.js sha256 aeb061046d2ab9eaa38606c823f785a795a13c605549f7ec8a0af10cc04e1941; console.css sha256 4d8af9daf9bb2dc56b816c5d322a09294e945dc66b623fdefc4d5d9dc6e241b2
        Browser {"protocolVersion":"1.3","product":"Chrome/149.0.7827.55","revision":"@3188f8a607ae7e067593be8aab7f02d2451fec07","userAgent":"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/149.0.0.0 Safari/537.36","jsVersion":"14.9.207.21"} Node v24.16.0 executable C:\Users\user\AppData\Local\ms-playwright\chromium-1228\chrome-win64\chrome.exe
        PASS layout 1280 light outside tools / inside send / neutral 1px border / no textarea outline / select appearance none padding 4px / long model no overflow
        PASS real Tab button design-send focus 2px
        PASS real Tab button design-attach focus 2px
        PASS real Tab select focus 2px
        PASS real Home native model selection and disabled effort
        PASS real Shift+Tab textarea no outline
        PASS file PNG / paste JPEG / 2400px JPEG → 2000px; aspect ratio 40x80,96x48; all preview pixels equal decoded actual send base64; only data,mime,name; text no canvas; same canvas/text after SSE draw
        PASS remove changes only matching preview/request; invalid decode/UTF8/text size/count/canvas null reject without erasing text/files; bitmaps closed success and failure; HTTP and network send failure preserve text/previews/model/effort
        PASS oversized image >5MiB and final byte total >10MiB rejected; normal preview/text retained
        PASS exact pending turn stop / stop failure preserves composer / disabled cleanup / completed send; success clears composer only
        PASS delayed image discarded on chat switch; bottom and upper message key/offset retained across thumbnail add/remove, textarea grow/shrink panel toggle and forced tool wrap at 1280 light
        PASS layout 1280 dark outside tools / inside send / neutral 1px border / no textarea outline / select appearance none padding 4px / long model no overflow
        PASS real Tab button design-send focus 2px
        PASS real Tab button design-attach focus 2px
        PASS real Tab select focus 2px
        PASS real Home native model selection and disabled effort
        PASS real Shift+Tab textarea no outline
        PASS file PNG / paste JPEG / 2400px JPEG → 2000px; aspect ratio 40x80,96x48; all preview pixels equal decoded actual send base64; only data,mime,name; text no canvas; same canvas/text after SSE draw
        PASS remove changes only matching preview/request; invalid decode/UTF8/text size/count/canvas null reject without erasing text/files; bitmaps closed success and failure; HTTP and network send failure preserve text/previews/model/effort
        PASS oversized image >5MiB and final byte total >10MiB rejected; normal preview/text retained
        PASS exact pending turn stop / stop failure preserves composer / disabled cleanup / completed send; success clears composer only
        PASS delayed image discarded on chat switch; bottom and upper message key/offset retained across thumbnail add/remove, textarea grow/shrink panel toggle and forced tool wrap at 1280 dark
        PASS layout 375 light outside tools / inside send / neutral 1px border / no textarea outline / select appearance none padding 4px / long model no overflow
        PASS real Tab button design-send focus 2px
        PASS real Tab button design-attach focus 2px
        PASS real Tab select focus 2px
        PASS real Home native model selection and disabled effort
        PASS real Shift+Tab textarea no outline
        PASS file PNG / paste JPEG / 2400px JPEG → 2000px; aspect ratio 40x80,96x48; all preview pixels equal decoded actual send base64; only data,mime,name; text no canvas; same canvas/text after SSE draw
        PASS remove changes only matching preview/request; invalid decode/UTF8/text size/count/canvas null reject without erasing text/files; bitmaps closed success and failure; HTTP and network send failure preserve text/previews/model/effort
        PASS oversized image >5MiB and final byte total >10MiB rejected; normal preview/text retained
        PASS exact pending turn stop / stop failure preserves composer / disabled cleanup / completed send; success clears composer only
        PASS delayed image discarded on chat switch; bottom and upper message key/offset retained across thumbnail add/remove, textarea grow/shrink panel toggle and forced tool wrap at 375 light
        PASS layout 375 dark outside tools / inside send / neutral 1px border / no textarea outline / select appearance none padding 4px / long model no overflow
        PASS real Tab button design-send focus 2px
        PASS real Tab button design-attach focus 2px
        PASS real Tab select focus 2px
        PASS real Home native model selection and disabled effort
        PASS real Shift+Tab textarea no outline
        PASS file PNG / paste JPEG / 2400px JPEG → 2000px; aspect ratio 40x80,96x48; all preview pixels equal decoded actual send base64; only data,mime,name; text no canvas; same canvas/text after SSE draw
        PASS remove changes only matching preview/request; invalid decode/UTF8/text size/count/canvas null reject without erasing text/files; bitmaps closed success and failure; HTTP and network send failure preserve text/previews/model/effort
        PASS oversized image >5MiB and final byte total >10MiB rejected; normal preview/text retained
        PASS exact pending turn stop / stop failure preserves composer / disabled cleanup / completed send; success clears composer only
        PASS delayed image discarded on chat switch; bottom and upper message key/offset retained across thumbnail add/remove, textarea grow/shrink panel toggle and forced tool wrap at 375 dark
--- PASS: TestConsoleComposeBrowser (10.43s)
PASS
ok  	github.com/almightie0214/igor-theora/cmd/theora	10.445s
```

### `input-dom` 1차 확인 — 연결된 입력 DOM (실제 IME 미확인)

아래는 1차 제출 당시의 직접 draw fixture 기록이다. 현재 판정과 실제 console.js HTTP·SSE 추가 검증은 이어지는 **Round 2** 단락을 따른다.

**판정:** `설계 입력 유지`의 DOM·합성 이벤트 부분은 아래 임시 Chromium fixture에서 확인했다. 실제 한글 IME의 `한글을 작성합니다` 조합은 **미확인 필수 완료 조건**이다. headless 환경에서 OS 입력기를 조작하지 않았으며 합성 composition 이벤트로 실제 IME PASS를 대신하지 않는다. §4.2.1 전체 PASS가 아니다.

**환경·대상:** Windows NT 10.0 Win64(x64), 로컬 Node 실행기, Chrome/149.0.7827.55 / CDP 1.3 / revision `3188f8a607ae7e067593be8aab7f02d2451fec07`. 기존 설치 브라우저만 사용했다. 1280×900·375×900, DPR 1, 밝은/어두운 테마를 CDP device metrics와 실제 CSS로 설정했다. 기준 base는 `307ae6fc2594e587154a6594185f993a3821e5b0`. 마지막 후보 `design.js` SHA256은 `4c30fcd6dcde10924ba8d0f1987821a4f6a1d1d12619445f5849ff859757c9d2`다.

**격리·방법:** 허용된 `console_design_input_test.go`에 일회성 `TestConsoleDesignBrowserRuntime`, 이어 `TestConsoleDesignBrowserFinal`을 넣어 실행했다. 임시 `httptest` loopback 서버가 embedded `design.js`·`views.js`·`console.css`와 고정 JSON을 반환했다. 별도 fixture가 `create`의 get/post/reload 경계를 연결했다. HTTP 반환값으로 새 대화(0)·기존 대화(7), pending/run·답·초안·등록 상태를 주입하고 `draw`를 호출했다. 실제 `console.js` SSE/라우터를 실행한 검사는 아니며 changed/engine 알림의 동일 draw 경계를 직접 호출했다. 로그 본문은 seq와 스크롤 가능한 `.event-detail`을 그리는 fixture renderer다. 실제 공용 로그 renderer 전체·provider 정지/등록 엔진 경로는 이번 브라우저 검사의 증거가 아니다. 운영 DB·설정·provider·외부 요청·새 의존성은 사용하지 않았다.

브라우저는 `--headless=new --remote-debugging-port=0 --user-data-dir=<worktree .theora 임시 프로필> --no-first-run --disable-background-networking --disable-sync --disable-extensions --no-proxy-server --no-sandbox`로 띄웠다. 표준 Node WebSocket으로 CDP Runtime 평가를 실행했다. DOM MutationObserver의 removedNodes를 초기 textarea·입력 조상·thread 참조와 비교하여 분리/재부착도 검출했고, textarea value setter/focus 호출을 계수했다. KeyboardEvent/CompositionEvent는 **합성 이벤트**이며 trusted 키보드·OS IME 입력이 아니다. 파일은 실제 File/DataTransfer·arrayBuffer·canvas/bitmap 경계를 사용했다. 임시 실행 fixture와 프로필은 실행 뒤 제거했다. 영구 검사 `TestConsoleDesignInputDOM`·`TestConsoleDesignComposition` 및 기존 회귀 테스트는 남겼으며 browser 설치를 merge gate의 새 필수 의존성으로 만들지 않았다. 이 세션에서 만든 실행기 탐색용 `TestConsoleDesignBrowserLocate`도 제거했으며 base의 기존 테스트 삭제/개명은 없다.

**관측:**

- 같은 대화 갱신·합성 조합 중 답 도착·초안 변경/탭 전환에 textarea, `.design-layout`, `.design-conversation`, `.design-input`, 입력 도구와 `#design-thread`가 계속 연결되었다. 제거 이력·갱신 value/focus 쓰기는 모두 0. 문자열·backward 선택(3–8)·커서·activeElement가 유지되었다.
- `isComposing` 단축키 및 composer 조합 상태의 단축키/보내기 버튼은 POST 0. compositionend만으로 전송되지 않았고 이후 Ctrl+Enter는 POST 1. 고정 400 거부 뒤 입력은 남았다. 초기 시험의 `oncompositionstart` 프로퍼티 대입이 Chrome 이벤트를 연결하지 않는 문제는 실제 fixture에서 실패했고, 생성 시 한 번 `addEventListener`로 연결하여 통과했다.
- 실제 PNG 미리보기 canvas와 text 첨부, 명시 beta/medium 선택이 갱신 후 유지되었다. 모델 option 참조도 그대로였으며 같은 편집 동안 실시간 모델 조회는 1회. 아래 modelGets 9는 파일 경쟁 검사를 위한 9개 명시 화면 진입의 합계다.
- 메시지 위쪽 anchor/상대 위치와 입력 높이 변경 후 하단 40px 규칙을 확인했다. 진행 node·펼침·양수 내부 로그/상세 scrollTop, HTTP after 커서가 유지되면서 새 로그가 추가되었다. observer는 같은 대화 중 유지, 이탈 후 활성 수 0. 아래 closed는 성공적으로 닫힌 ResizeObserver 누계다.
- arrayBuffer를 붙잡고 다른 대화 또는 같은 ID로 이탈/재진입한 뒤 준비를 완료/실패시켜도 이전 파일·오류가 새 composer에 나타나지 않았다. 등록된 상세는 textarea 없는 읽기 전용으로 전환했다.
- 모든 갱신을 새 편집으로 취급하도록 `const sameChat=false`만 주입한 음성 대조는 `connected DOM refresh`에서 실패했다. 이 대조는 과거 incident 재현이 아니라 교체 구현을 검출하는 구성된 변형이다.
- 최종 진행 갱신의 guard 순서 보완 후 별도 마지막 후보 시험에서 같은 run node 유지, HTML이 같을 때 run ID 42→43 node 교체, run ID 0/완료 시 slot 없는 이전 node 제거를 확인했다. 최종 후보에서도 네 폭/테마 조합의 입력 연결·값/선택/포커스와 늦은 파일 성공/실패 무효를 재검사했다.

**남은 확인(1차 제출 당시):** 실제 OS 한글 입력기로 조합하는 필수 시나리오(자모 분리·중복·누락·확정 키), 실제 console SSE의 changed/engine 이벤트를 통한 전체 경로, trusted 키보드 및 사람이 외형을 관찰하는 확인은 실행하지 않았다. 첫 전송 route/POST 응답 경쟁은 후속 `first-send` Task 범위이며 변경하지 않았다. 과거 브라우저 실행 증거는 수정하지 않았다.

**실행 원문 — 넓은 fixture (진행 guard 순서 보완 전 자원):**

```text
$ go test ./cmd/theora -run TestConsoleDesignBrowserRuntime$ -count=1 -v
=== RUN   TestConsoleDesignBrowserRuntime
    console_design_input_test.go:29: design.js SHA256 415b7ceac892d709ddf8696862f4d497f7f503cb09cdba2e1c03c5ea161680f9
    console_design_input_test.go:52: Browser {"protocolVersion":"1.3","product":"Chrome/149.0.7827.55","revision":"@3188f8a607ae7e067593be8aab7f02d2451fec07","userAgent":"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/149.0.0.0 Safari/537.36","jsVersion":"14.9.207.21"} platform win32
        1280 light {"width":1280,"theme":"light","results":[{"id":0,"draws":9,"posts":1,"modelGets":9,"connectedRemovals":0,"valueWrites":0,"focusWrites":0,"closed":9,"ime":"synthetic only; actual Korean IME NOT VERIFIED"},{"id":7,"draws":16,"posts":1,"modelGets":9,"connectedRemovals":0,"valueWrites":0,"focusWrites":0,"closed":18,"ime":"synthetic only; actual Korean IME NOT VERIFIED"}]}
        1280 dark {"width":1280,"theme":"dark","results":[{"id":0,"draws":9,"posts":1,"modelGets":9,"connectedRemovals":0,"valueWrites":0,"focusWrites":0,"closed":9,"ime":"synthetic only; actual Korean IME NOT VERIFIED"},{"id":7,"draws":16,"posts":1,"modelGets":9,"connectedRemovals":0,"valueWrites":0,"focusWrites":0,"closed":18,"ime":"synthetic only; actual Korean IME NOT VERIFIED"}]}
        375 light {"width":375,"theme":"light","results":[{"id":0,"draws":9,"posts":1,"modelGets":9,"connectedRemovals":0,"valueWrites":0,"focusWrites":0,"closed":9,"ime":"synthetic only; actual Korean IME NOT VERIFIED"},{"id":7,"draws":16,"posts":1,"modelGets":9,"connectedRemovals":0,"valueWrites":0,"focusWrites":0,"closed":18,"ime":"synthetic only; actual Korean IME NOT VERIFIED"}]}
        375 dark {"width":375,"theme":"dark","results":[{"id":0,"draws":9,"posts":1,"modelGets":9,"connectedRemovals":0,"valueWrites":0,"focusWrites":0,"closed":9,"ime":"synthetic only; actual Korean IME NOT VERIFIED"},{"id":7,"draws":16,"posts":1,"modelGets":9,"connectedRemovals":0,"valueWrites":0,"focusWrites":0,"closed":18,"ime":"synthetic only; actual Korean IME NOT VERIFIED"}]}
        NEGATIVE replacement rejected: Error: connected DOM refresh
            at check (http://127.0.0.1:56706/?broken=1:6:45)
            at window.runProbe (http://127.0.0.1:56706/?broken=1:42:3)
--- PASS: TestConsoleDesignBrowserRuntime (10.40s)
PASS
ok  	github.com/almightie0214/igor-theora/cmd/theora	10.413s
```

**실행 원문 — 마지막 후보:**

```text
$ go test ./cmd/theora -run TestConsoleDesignBrowserFinal$ -count=1 -v
=== RUN   TestConsoleDesignBrowserFinal
    console_design_input_test.go:23: design.js SHA256 4c30fcd6dcde10924ba8d0f1987821a4f6a1d1d12619445f5849ff859757c9d2
    console_design_input_test.go:32: Browser {"protocolVersion":"1.3","product":"Chrome/149.0.7827.55","revision":"@3188f8a607ae7e067593be8aab7f02d2451fec07","userAgent":"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/149.0.0.0 Safari/537.36","jsVersion":"14.9.207.21"}
        1280 light [{"id":0,"removed":0,"writes":0,"focus":0,"posts":1,"runTransitions":"passed","lateFiles":"success and error discarded","ime":"NOT VERIFIED"},{"id":7,"removed":0,"writes":0,"focus":0,"posts":1,"runTransitions":"passed","lateFiles":"success and error discarded","ime":"NOT VERIFIED"}]
        1280 dark [{"id":0,"removed":0,"writes":0,"focus":0,"posts":1,"runTransitions":"passed","lateFiles":"success and error discarded","ime":"NOT VERIFIED"},{"id":7,"removed":0,"writes":0,"focus":0,"posts":1,"runTransitions":"passed","lateFiles":"success and error discarded","ime":"NOT VERIFIED"}]
        375 light [{"id":0,"removed":0,"writes":0,"focus":0,"posts":1,"runTransitions":"passed","lateFiles":"success and error discarded","ime":"NOT VERIFIED"},{"id":7,"removed":0,"writes":0,"focus":0,"posts":1,"runTransitions":"passed","lateFiles":"success and error discarded","ime":"NOT VERIFIED"}]
        375 dark [{"id":0,"removed":0,"writes":0,"focus":0,"posts":1,"runTransitions":"passed","lateFiles":"success and error discarded","ime":"NOT VERIFIED"},{"id":7,"removed":0,"writes":0,"focus":0,"posts":1,"runTransitions":"passed","lateFiles":"success and error discarded","ime":"NOT VERIFIED"}]
--- PASS: TestConsoleDesignBrowserFinal (7.85s)
PASS
ok  	github.com/almightie0214/igor-theora/cmd/theora	7.870s
```

두 명령 모두 exit 0. 영구 Go 정적 검사는 실제 DOM 실행·OS IME의 대체 증거가 아니다.

임시 fixture 제거 뒤 마지막 패키지 검사 원문:

```text
$ go fmt ./cmd/theora
(exit 0, 출력 없음)
$ go test ./cmd/theora -count=1 -timeout=25m
ok  	github.com/almightie0214/igor-theora/cmd/theora	25.702s
$ go test ./core/policy -count=1
ok  	github.com/almightie0214/igor-theora/core/policy	1.722s
$ go run ./cmd/structurecheck -root cmd/theora
```

structurecheck의 JSON `summary` 원문은 `{"files":188,"functions":2000,"findings":33,"soft_warnings":33,"hard_findings":0,"blocking_findings":0,"exceptions":0,"complete":true}`였으며 exit 0. 패키지 검사에는 새 InputDOM/Composition과 기존 Reading/ReadingRoleChanges/ProgressFinish/Controls/Panel/Preview/Wiring/Composer가 포함된다. `git diff --check`는 exit 0·출력 없음. 전체 저장소 build/vet/gate는 이 구현 세션에서 실행하지 않았다.

### `input-dom` Round 2 — 실제 console.js HTTP·SSE 확인

**현재 판정:** finding 1의 실제 console.js 알림 경로 및 §4.2.1의 IME 외 항목을 아래 격리된 headless 실행으로 확인했다. **IME 실기 확인 = 운영자 착륙 후 확인(Task spec)**. 2026-10-15 운영자 결정과 `chat-input-stability` §4.2 마지막 문장에 따라 OS 한글 IME만 미확인 완료 조건으로 남긴다. 이 미확인만으로는 거절 사유가 아니며, 합성 composition 결과는 조합 가드 동작 증거일 뿐 한글 PASS가 아니다. 자모 분리·중복·누락 및 실제 입력기의 확정 키는 여전히 운영자 확인 대상이다.

**후보 식별:** 기존 후보 commit `8cd3de6ef17690e3a07e4c8b6ab4905e91688fcb`(Keep the design composer connected across chat refreshes), 통합 head `29ec904d6811b87fd6a17b7ff3e371fd5119c39d`를 엔진이 병합한 검사 HEAD `cd287ff87671842748910943e31a042d3c165ac6`. 이번 round는 production 자원을 변경하지 않았다. 실행 때 embedded 자원 5개의 SHA256을 기록했으며 아래 원문과 같았다. 새 문서/evidence commit은 이 제출 뒤 엔진이 생성한다.

**환경/격리:** Windows NT 10.0 Win64(x64), 기존 설치 Node와 Chrome/149.0.7827.55(CDP 1.3). OS 입력기: 사용하지 않음/미확인. worktree `.theora/` 아래 임시 프로필·driver, loopback `httptest` 서버, 고정 JSON snapshot/settings/design/detail/log 및 400 POST 응답만 사용했다. 운영 DB·운영 설정·provider·새 네트워크 의존성을 사용하지 않았다. 브라우저 플래그는 1차와 동일하다. `Emulation.setDeviceMetricsOverride`로 1280×900·375×900(DPR 1)을 설정했고 실제 CSS의 light/dark 테마를 각각 적용했다.

**실제 실행 경로:** 서버가 변경하지 않은 embedded `index.html`, `console.js`, `design.js`, `views.js`, `console.css`를 제공했다. `console.js`의 실제 `EventSource('/events')`는 `text/event-stream` 연결을 열었고 서버가 `event: changed` 및 `event: engine`/`data: {}`를 flush했다. 실제 listener→refresh→snapshot/quotas GET→view→design.draw→settings/list/detail GET 경로로 화면이 갱신되었다. fixture는 draw/create/get/post/reload 또는 로그 renderer를 대체하거나 직접 호출하지 않았다. 이벤트마다 snapshot의 프로젝트 이름도 바꾸어 실제 snapshot 적용과 후속 settings GET을 확인했다. `EventSource`/`ResizeObserver` 계수 대역은 native 생성자·observe·disconnect를 그대로 호출했고 알림을 합성하거나 억제하지 않았다. 새 대화는 각 2개, 기존 대화는 각 7개의 실제 서버 알림을 수신했다. 앱의 fetch는 원래 console.js 구현이며 Node 제어 HTTP만 고정 상태 변경과 요청 기록 조회를 수행했다.

**항목별 관측:**

- 새 대화 `/design`과 기존 `/design/7` 각각 네 폭/테마 조합(8회)을 실행했다. textarea 및 입력 조상 전체·thread 참조를 저장하고 subtree MutationObserver의 removedNodes까지 검사했다. 동일 편집 중 제거 이력 0, 갱신 value/focus/선택 복원 호출 0. `Input.insertText`로 넣은 `한글을 작성합니다 fixture`와 backward 선택(2–8), 커서·activeElement가 서버 알림 뒤 그대로였다. 이 문자열 삽입은 OS IME 조합이 아니다. 높이 검사는 별도 사용자 편집 fixture로 8행 입력을 넣었으며 그 명시 입력 쓰기는 갱신 쓰기 계수에서 제외했다.
- 합성 `isComposing` 키, compositionstart 뒤 Ctrl+Enter/보내기 버튼은 POST 0. 이 가드 상태 동안 새 질문/run·초안 변경·JSON 탭 전환·로그 추가·답 도착이 실제 SSE 경로로 계속 화면에 반영되었다. compositionend 후에도 자동 POST 0. 이후 CDP `Input.dispatchKeyEvent`의 Ctrl+Enter는 정확히 POST 1, 고정 HTTP 400 거부 뒤 입력/선택/첨부가 유지되었다. 캡처한 POST body의 chat ID·beta/medium 모델·첨부 2개를 확인했다. 실제 IME 확정 키의 관측이라고 해석하지 않는다.
- 실제 File/DataTransfer와 브라우저 canvas.toBlob으로 생성한 PNG·text 첨부를 input의 change 경로로 준비했다. preview canvas 참조/픽셀, 명시 beta/medium 및 선택 option 참조가 갱신 후 같았다. 같은 편집의 모델 목록 조회는 1회이며 SSE 때문에 추가 조회되지 않았다. 이탈 후 명시 재진입의 조회와 구분해서 계수했다.
- 기존 대화의 위쪽 읽기 anchor/key와 상대 위치가 pending 생성·초안 변경·탭 전환·답 도착 뒤 유지되었고, 하단 이동 뒤 입력 높이 변화 및 후속 engine 알림에도 바닥 거리 <40px였다. 새 대화는 메시지 없는 상태로 시작했으므로 읽기 anchor/진행 검사는 기존 대화에서 실행했다.
- 실제 공용 `drawLogRun`이 20개 log 행과 `?event=1`의 긴 상세 본문을 그렸다. 진행 node 동일성·펼침, 양수 내부 log/detail scrollTop(35/55) 및 상세 펼침이 유지되었다. 서버는 `after`보다 큰 seq만 반환했고 실제 after 요청은 아래와 같이 0→20→21이었다. 늦은 seq 21 및 완료 seq 22가 추가되었고 open:false 반환 뒤 공용 renderer의 run-open 표시가 해제되었다. `logAfter`의 반복 21은 완료 전/후 조회가 같은 이전 커서를 사용한 것으로 별도 재시도 추가가 아니다.
- arrayBuffer를 붙잡고 실제 console.js가 처리하는 링크 이동으로 다른 대화/화면에 이탈하거나 같은 ID에 재진입한 뒤 준비를 성공·실패시켰다(각 페이지 4회). 이전 파일/오류가 현재 composer에 붙지 않았다. root를 fixture가 직접 교체하지 않았으며 실제 route/serial 소유권을 그대로 사용했다.
- 같은 편집 중 reading ResizeObserver가 정확히 1개이며 최초 인스턴스와 같았다. 등록 goal_id의 SSE 상세를 받은 기존 대화는 textarea 없는 읽기 전용으로 바뀌었다. 실제 `/projects` 링크 이탈 뒤 활성 observer 수 0. 각 페이지의 error/unhandledrejection 배열은 비어 있었다. 등록은 고정 상세 상태의 반영 검사이며 실제 provider/등록 엔진을 호출한 검사는 아니다.

일회성 `TestConsoleDesignSSEBrowser`는 이 round에서만 작성·실행 후 제거했다. 기존 InputDOM/Composition 및 모든 base 테스트 선언은 그대로다. 영구 gate에 설치 브라우저·Windows 경로 의존성이나 skip을 추가하지 않았다. 초기 fixture 실행의 Page 도메인 미활성화(p 미정의), 디코딩되지 않는 고정 PNG, 이전 target의 남은 SSE 연결 격리 문제가 각각 실패로 드러났다. Page.enable, 브라우저 canvas로 유효 PNG 생성, 다음 페이지 전 명시 EventSource close/서버 연결 종료 확인으로 fixture를 고쳤으며 production 코드를 바꾸거나 단언을 낮추지 않았다. 성공 실행 뒤 observer 인스턴스/중복과 실제 snapshot 적용 단언을 추가하여 아래 최종 원문을 다시 얻었다.

**실행 원문(마지막 실행, exit 0):**

```text
$ go test ./cmd/theora -run TestConsoleDesignSSEBrowser$ -count=1 -v
=== RUN   TestConsoleDesignSSEBrowser
    console_design_input_test.go:28: index.html SHA256 43c0e95f063b31b2a413cd991fcec171a45846f57332b1f961fe6081b9a30b16
    console_design_input_test.go:28: design.js SHA256 4c30fcd6dcde10924ba8d0f1987821a4f6a1d1d12619445f5849ff859757c9d2
    console_design_input_test.go:28: console.js SHA256 0c4960e6b0f88990d02969d9a0ec2fc0c9458587859b3e7ff8581578495183d1
    console_design_input_test.go:28: views.js SHA256 e4ad34c9a353ba69f5ea64c59b9ccc522ab0cc398795fafe17a5a21b297ad506
    console_design_input_test.go:28: console.css SHA256 cdc7c6410503462a15158c6df87f9e5dae9657e3bd16468252d5329958809772
    console_design_input_test.go:32: ENV win32 {"protocolVersion":"1.3","product":"Chrome/149.0.7827.55","revision":"@3188f8a607ae7e067593be8aab7f02d2451fec07","userAgent":"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/149.0.0.0 Safari/537.36","jsVersion":"14.9.207.21"}
        PASS {"width":1280,"theme":"light","chatID":0,"removed":0,"valueWrites":0,"focusWrites":0,"selectionWrites":0,"thumbnail":"same DOM/pixels","model":"beta/medium","composition":"synthetic guards only","reading":"anchor/bottom for existing chat","progress":"actual shared renderer for existing chat","sse":{"changed":1,"engine":1},"emitted":["changed","engine"],"logAfter":[],"lateFiles":4,"readOnly":false,"activeObservers":0,"modelGets":1,"posts":1,"ime":"NOT VERIFIED; operator after landing"}
        PASS {"width":1280,"theme":"light","chatID":7,"removed":0,"valueWrites":0,"focusWrites":0,"selectionWrites":0,"thumbnail":"same DOM/pixels","model":"beta/medium","composition":"synthetic guards only","reading":"anchor/bottom for existing chat","progress":"actual shared renderer for existing chat","sse":{"changed":4,"engine":3},"emitted":["changed","engine","changed","engine","changed","engine","changed"],"logAfter":[0,20,21,21],"lateFiles":4,"readOnly":true,"activeObservers":0,"modelGets":1,"posts":1,"ime":"NOT VERIFIED; operator after landing"}
        PASS {"width":1280,"theme":"dark","chatID":0,"removed":0,"valueWrites":0,"focusWrites":0,"selectionWrites":0,"thumbnail":"same DOM/pixels","model":"beta/medium","composition":"synthetic guards only","reading":"anchor/bottom for existing chat","progress":"actual shared renderer for existing chat","sse":{"changed":1,"engine":1},"emitted":["changed","engine"],"logAfter":[],"lateFiles":4,"readOnly":false,"activeObservers":0,"modelGets":1,"posts":1,"ime":"NOT VERIFIED; operator after landing"}
        PASS {"width":1280,"theme":"dark","chatID":7,"removed":0,"valueWrites":0,"focusWrites":0,"selectionWrites":0,"thumbnail":"same DOM/pixels","model":"beta/medium","composition":"synthetic guards only","reading":"anchor/bottom for existing chat","progress":"actual shared renderer for existing chat","sse":{"changed":4,"engine":3},"emitted":["changed","engine","changed","engine","changed","engine","changed"],"logAfter":[0,20,21,21],"lateFiles":4,"readOnly":true,"activeObservers":0,"modelGets":1,"posts":1,"ime":"NOT VERIFIED; operator after landing"}
        PASS {"width":375,"theme":"light","chatID":0,"removed":0,"valueWrites":0,"focusWrites":0,"selectionWrites":0,"thumbnail":"same DOM/pixels","model":"beta/medium","composition":"synthetic guards only","reading":"anchor/bottom for existing chat","progress":"actual shared renderer for existing chat","sse":{"changed":1,"engine":1},"emitted":["changed","engine"],"logAfter":[],"lateFiles":4,"readOnly":false,"activeObservers":0,"modelGets":1,"posts":1,"ime":"NOT VERIFIED; operator after landing"}
        PASS {"width":375,"theme":"light","chatID":7,"removed":0,"valueWrites":0,"focusWrites":0,"selectionWrites":0,"thumbnail":"same DOM/pixels","model":"beta/medium","composition":"synthetic guards only","reading":"anchor/bottom for existing chat","progress":"actual shared renderer for existing chat","sse":{"changed":4,"engine":3},"emitted":["changed","engine","changed","engine","changed","engine","changed"],"logAfter":[0,20,21,21],"lateFiles":4,"readOnly":true,"activeObservers":0,"modelGets":1,"posts":1,"ime":"NOT VERIFIED; operator after landing"}
        PASS {"width":375,"theme":"dark","chatID":0,"removed":0,"valueWrites":0,"focusWrites":0,"selectionWrites":0,"thumbnail":"same DOM/pixels","model":"beta/medium","composition":"synthetic guards only","reading":"anchor/bottom for existing chat","progress":"actual shared renderer for existing chat","sse":{"changed":1,"engine":1},"emitted":["changed","engine"],"logAfter":[],"lateFiles":4,"readOnly":false,"activeObservers":0,"modelGets":1,"posts":1,"ime":"NOT VERIFIED; operator after landing"}
        PASS {"width":375,"theme":"dark","chatID":7,"removed":0,"valueWrites":0,"focusWrites":0,"selectionWrites":0,"thumbnail":"same DOM/pixels","model":"beta/medium","composition":"synthetic guards only","reading":"anchor/bottom for existing chat","progress":"actual shared renderer for existing chat","sse":{"changed":4,"engine":3},"emitted":["changed","engine","changed","engine","changed","engine","changed"],"logAfter":[0,20,21,21],"lateFiles":4,"readOnly":true,"activeObservers":0,"modelGets":1,"posts":1,"ime":"NOT VERIFIED; operator after landing"}
--- PASS: TestConsoleDesignSSEBrowser (14.40s)
PASS
ok  	github.com/almightie0214/igor-theora/cmd/theora	14.413s
```

임시 fixture 제거 뒤 지정 회귀 검사도 새로 실행했다:

```text
$ go test ./cmd/theora -run 'TestConsoleDesign(InputDOM|Composition|Reading|ReadingRoleChanges|ProgressFinish|Controls|Panel|Preview|Wiring|Composer)$' -count=1
ok  	github.com/almightie0214/igor-theora/cmd/theora	0.018s
$ go run ./cmd/structurecheck -root cmd/theora
```

두 명령 exit 0. structurecheck JSON의 `summary` 원문은 `{"files":188,"functions":2000,"findings":33,"soft_warnings":33,"hard_findings":0,"blocking_findings":0,"exceptions":0,"complete":true}`다. `git diff --check`는 exit 0·출력 없음, `git diff -- cmd/theora/console_design_input_test.go`는 출력 없음이었다. 이 round의 최종 변경은 이 문서뿐이다.

### `goal-review` Round 1 — 실제 첫 전송 HTTP·SSE 확인

**판정:** finding 1에서 빠졌다고 지적한 `chat-input-stability` §4.2.2 **설계 첫 전송 유지**를 아래 임시 콘솔에서 직접 실행했다. 데스크톱/375px × 밝은/어두운 테마의 네 조합 모두 통과했다. 앞선 `input-dom` Round 2의 400 POST 증거를 첫 성공의 증거로 재사용하지 않았다. **실제 OS 한글 IME는 미확인**이며, 정본 §4.2와 운영자 결정대로 착륙 후 운영자 확인 대상이다. 이번 compositionstart/end는 합성 가드 검사이지 실제 한글 조합·확정 키의 관측이 아니다.

**검사 대상/후보 식별:** 작업 HEAD/base `d7805ff6f11656e09fd2f58b169091bd51e554f9`(Merge task candidate). 첫 전송 변경까지 병합된 이 HEAD의 embedded `index.html`, `console.js`, `design.js`, `views.js`, `console.css`를 변경 없이 제공했다. 자원별 SHA256은 아래 원문에 있다. 이번 round의 최종 변경은 이 문서뿐이며 production 및 기존 테스트의 diff는 없다. 문서 후보 commit은 제출 뒤 엔진이 생성한다.

**환경/격리:** Windows NT 10.0 Win64(x64), 기존 설치 Microsoft Edge `155.0.4283.45` / CDP 1.3 / V8 `15.5.9.4`, Node `v24.16.0`(win32). OS 입력기: 사용하지 않음/미확인. `Emulation.setDeviceMetricsOverride`로 1280×900와 375×900(DPR 1)을 설정하고 실제 CSS의 light/dark 테마를 각각 적용했다. 새 의존성·브라우저 설치·실제 provider·운영 DB·운영 설정·운영 대화는 사용하지 않았다. `httptest.NewServer`의 loopback 고정 JSON/HTTP·SSE 서버와 worktree `.theora/first-browser-*` 아래 일회성 Node CDP driver/새 browser profile만 사용했다. 브라우저 옵션은 `--headless=new --remote-debugging-port=0 --user-data-dir=<임시 profile> --no-first-run --disable-background-networking --disable-sync --disable-extensions --no-proxy-server --no-sandbox`였다.

**실행 경계/측정 방법:**

- 실제 `index.html`이 실제 `console.js`/`design.js`/`views.js`를 로드했다. draw/create/navigate/get/post/reload/라우터를 fixture로 대체하거나 직접 호출하지 않았다. 실제 버튼·입력/파일 change·Ctrl+Enter 이벤트·사이드바 및 대화 링크, history.back/forward와 직접 URL 진입으로 검사했다. 입력 문자열 편집과 composition 이벤트는 합성이며 trusted 키보드/IME 검사는 아니다.
- 서버는 snapshot(정지한 엔진, 빈 Task/Goal), quotas, settings/models, 대화 목록과 ID 7/11의 고정 상세를 제공했다. POST 응답은 `{chat:11,turn:101}`, 상세는 실제 API 형태의 해당 turn과 고정 답을 사용했다. 요청별 channel로 POST와 GET을 각각 붙잡고, 제어 요청으로 개별 응답을 풀었다. 요청 기록은 서버에서 수집한 **실제 POST body/GET 경로**다. 시각·답·ID는 테스트 fixture이며 운영 실행/저장의 증거가 아니다.
- 서버가 실제 `text/event-stream`에 `event: engine` 또는 `event: changed`와 `data: {}`를 flush했다. 원래 `EventSource('/events')`의 listener → refresh → snapshot/quotas → view → design/settings/detail GET 경로를 그대로 실행했다. engine 이벤트는 실패한 상세의 정상화에, changed 이벤트는 오래된 `/design` GET의 순서 역전에 사용했다. SSE를 합성하거나 알림을 억제하지 않았다.
- 전송 전에 textarea, `.design-layout`, `.design-conversation`, `#design-thread`, `.design-input`, `.design-compose`, `.design-compose-entry`, `.design-compose-tools`, 전송/첨부 버튼과 모델/effort select의 참조를 저장했다. subtree MutationObserver는 removedNodes가 그 참조 자체 또는 참조를 포함하는 조상인지 검사했다. 별도 연결 상태 계수도 사용했다. 최종 노드 동일성뿐 아니라 순간 분리/재부착도 검출하는 검사다. 명시 화면 이동 이후에는 새 composer에 새 관측기를 설치했다.
- textarea의 value setter, focus와 setSelectionRange 호출을 계수했다. fixture의 명시 사용자 편집/선택만 계수에서 제외했다. PNG는 브라우저 canvas.toBlob → File/DataTransfer → 실제 file input change로 준비했고 text 파일도 함께 첨부했다. 실패 시 같은 canvas 참조·toDataURL 픽셀·첨부 수·선택 모델/effort를 확인했다. 각 DOM 검사에서 uncaught error/unhandledrejection이 없는지도 단언했다.

**항목별 관측(각 네 조합에서 동일):**

1. **첫 POST/후속 GET 각각 대기:** POST를 붙잡은 동안 URL은 `/design`, textarea/틀은 계속 연결되었고 원문·backward 선택(2–6)·포커스가 남았다. 서버가 받은 payload는 chat 0, 원문 `original request`, 명시 codex/beta/medium, PNG/text 첨부 2개였다. POST를 성공시킨 뒤 GET `/api/design/11`을 별도로 붙잡았다. GET 대기에도 화면이 비지 않았고 확정 URL은 `/design/11`, screen은 design, 기존 textarea/틀/모델 선택은 그대로였다. 입력 변화 없는 성공만 value를 **한 번** 비우고 첨부를 비웠다. 노드 제거/연결 중단과 focus/선택 복원 호출은 0이었다.
2. **수락 대기/history:** GET 대기 중 버튼은 disabled였다. 그 상태에서 **비어 있지 않은 새 입력** `blocked second request`로 Ctrl+Enter를 보내도 POST는 첫 요청 1개뿐이었다. 상세에 해당 turn 101이 오면 대기가 풀리고 그 새 입력은 남았다. CDP navigation history의 새 entry와 직전 `/design` entry를 확인했다. 뒤로 가기는 메시지 없는 `/design`의 **새** textarea, 앞으로 가기는 `/design/11`의 상세로 갔다. `/design/11` 직접 주소 진입도 같은 고정 상세를 조회/표시했다.
3. **요청 이후 편집/조합:** POST 대기 중 `new edit during request` 전체를 입력하고 backward 선택(3–9)을 설정했다. 평상시 편집 및 합성 compositionstart 상태를 각각 검사했다. 성공/ID 승계/GET 대기/상세 완료 모두 그 문자열을 그대로 남겼다. GET 대기에서 선택(3–9, backward)과 포커스가 같은 것을 단언했고, 모든 경계의 value/focus/선택 쓰기는 0이었다. 성공은 전송한 첨부만 비웠다. compositionend는 검사가 끝난 뒤 명시적으로 발생시켰다.
4. **검증/거부/통신 실패:** 공백뿐인 입력과 32,769-byte 입력은 POST 0. 고정 400/409와 통신 실패는 각각 POST 1이었다. 통신 실패는 `Content-Length: 1000`의 HTTP 헤더와 `{`만 보낸 뒤 연결을 닫아 response.text 읽기가 실패하도록 만들었다. 모든 경우 URL `/design`, 현재 text·backward 선택·포커스·PNG canvas/픽셀·text 첨부·beta/medium 선택이 유지되었고 value/focus/선택 쓰기는 0이었다. 클라이언트 검증/HTTP 오류는 기존 design-error, 통신 오류는 기존 notice 경로에서 관측했다.
5. **성공 후 GET 503:** POST 대기 중 쓴 `after request before detail`은 확정 ID 승계 뒤와 실패한 상세 GET 뒤에도 남았다. `/design/11`과 연결된 기존 틀, disabled 수락 대기가 유지되고 기존 notice에 503이 표시되었다. 추가 보내기에도 POST가 늘지 않았다. 다음 **실제 engine SSE**의 기존 refresh가 정상 상세를 가져와 turn 101의 수락 대기를 해제했다. 새 입력/DOM은 그대로, POST는 여전히 1개였다. 이후 보내기를 고정 409로 관측했으며 그 실제 payload는 **chat 11**이었다(chat 0을 재사용하지 않음).
6. **이탈/재진입 뒤 늦은 응답:** 새 `/design`과 기존 `/design/7` 각각에서, 프로젝트 화면 이탈·프로젝트를 거쳐 같은 URL 재진입·다른 대화 이동의 3경계와 성공/409/통신 실패의 3결과를 조합했다. **18건/폭·테마, 총 72건**이다. 이동은 실제 console 링크로 실행했고 재진입/다른 대화의 새 composer에는 `current fresh composer` 및 새 PNG/text 첨부를 넣었다. 원래 POST를 늦게 풀어도 현재 URL·입력·첨부/픽셀·오류/notice가 같았다. 프로젝트 화면의 HTML도 같았고 늦은 성공 때문에 새 상세 GET/이동이 생기지 않았다. 현재 composer 관측에서도 제거/연결 중단과 value/focus/선택 쓰기는 0이었다.
7. **GET 응답 역전:** `/design`의 실제 changed SSE가 시작한 목록 GET을 오래된 `STALE LIST MUST NOT PAINT` 응답으로 붙잡았다. 그 사이 첫 POST 성공과 새 ID 11의 상세 GET/화면 반영을 먼저 끝냈다. `new ID text`를 쓴 뒤 오래된 GET을 마지막에 풀었다. 최신 URL·수락 완료·turn 101 메시지·새 입력/틀이 유지되고 stale 목록이 화면에 나타나지 않았다. 여기서 성공 직후의 의도된 text 비움만 1회, 뒤늦은 GET의 추가 value/focus/선택 쓰기는 0이었다.

일회성 `TestConsoleDesignFirstBrowser`와 설치 실행기 탐색용 `TestConsoleFirstBrowserLocate`는 이번 run에서만 작성·실행한 뒤 제거했다. 정리 확인용 일회성 `TestConsoleFirstBrowserCleanup`도 실행 뒤 제거했다. base의 Test/Benchmark/Fuzz 선언을 삭제·개명하지 않았고 `console_design_first_send_test.go`는 base와 byte-for-byte diff가 없다. 브라우저/Windows 경로를 영구 gate 의존성이나 skip으로 추가하지 않았다. 임시 driver/profile은 실행 뒤 제거했다.

초기 fixture 실행에서는 이전 페이지의 남은 SSE 연결, 헤더 전 socket drop이 통신 실패로 고정되지 않는 문제, 재진입 시 반복 평가한 전역 const, 누적 이동으로 브라우저의 50-entry history 한도에 닿은 잘못된 계수 단언, 마지막 SSE 정리 대기가 실패했다. native EventSource.close를 페이지 간 fixture 정리에 사용하고, 통신 실패를 응답 본문 도중 종료로 고정하고, 평가 스코프를 분리하고, 폭/테마 suite 시작 때만 CDP history를 reset한 뒤 suite 안의 실제 push/back/forward entry를 검사하고, 마지막 연결을 명시 정리하여 고쳤다. production 수정이나 동작 단언의 삭제 없이 아래 최종 실행이 통과했다. 실제 한글 IME/사람의 외형 관찰/운영 provider 저장·등록/정지 엔진까지 검증했다고 주장하지 않는다.

**브라우저 실행 원문(마지막 실행, exit 0):**

```text
$ go test ./cmd/theora -run TestConsoleDesignFirstBrowser$ -count=1 -v
=== RUN   TestConsoleDesignFirstBrowser
    console_design_first_send_test.go:93: index.html SHA256 43c0e95f063b31b2a413cd991fcec171a45846f57332b1f961fe6081b9a30b16
    console_design_first_send_test.go:93: console.js SHA256 63b6d2f1f00aad6b146e53aa83103a81014708e09cef0ab1b39a2498ac6c55d2
    console_design_first_send_test.go:93: design.js SHA256 099deb72f226acb0436f9be6540b9241052c5e38b6f00806709a8749c574ff8c
    console_design_first_send_test.go:93: views.js SHA256 e4ad34c9a353ba69f5ea64c59b9ccc522ab0cc398795fafe17a5a21b297ad506
    console_design_first_send_test.go:93: console.css SHA256 cdc7c6410503462a15158c6df87f9e5dae9657e3bd16468252d5329958809772
    console_design_first_send_test.go:101: ENV win32 node v24.16.0 {"Browser":"Edg/155.0.4283.45","Protocol-Version":"1.3","User-Agent":"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/155.0.0.0 Safari/537.36 Edg/155.0.0.0","V8-Version":"15.5.9.4","WebKit-Version":"537.36 (@50f24ef2aa5369a074b8888b7db82d9c0652d642)","webSocketDebuggerUrl":"ws://127.0.0.1:61259/devtools/browser/4fb53ffd-fd7c-4647-97c5-f2b003c28f07"}
        PASS {"width":1280,"theme":"light","removed":0,"disconnected":0,"lateCases":18,"outcomes":["held POST/GET persistent DOM; captured chat0/beta/medium/2 attachments; unchanged success clear once; acceptance guard; push/back/forward/direct","request edits and synthetic active composition preserve whole value/backward selection/focus; success clears sent attachments only","empty/32769-byte/400/409/socket-drop preserve input/selection/focus/PNG pixels/text attachment/model/effort; zero or one POST","GET 503 retains confirmed ID/DOM/new text/accepted disabled; no repost; real engine SSE normalizes; following POST chat11","18 late responses: new/existing x projects/same-URL reentry/other-chat x success/409/socket-drop; current URL/input/attachments/errors/DOM unchanged","real changed SSE old /design GET held; new ID detail first; stale list returns last without overwriting new-ID screen"],"ime":"synthetic composition guard only; actual Korean IME NOT VERIFIED, operator after landing"}
        PASS {"width":1280,"theme":"dark","removed":0,"disconnected":0,"lateCases":18,"outcomes":["held POST/GET persistent DOM; captured chat0/beta/medium/2 attachments; unchanged success clear once; acceptance guard; push/back/forward/direct","request edits and synthetic active composition preserve whole value/backward selection/focus; success clears sent attachments only","empty/32769-byte/400/409/socket-drop preserve input/selection/focus/PNG pixels/text attachment/model/effort; zero or one POST","GET 503 retains confirmed ID/DOM/new text/accepted disabled; no repost; real engine SSE normalizes; following POST chat11","18 late responses: new/existing x projects/same-URL reentry/other-chat x success/409/socket-drop; current URL/input/attachments/errors/DOM unchanged","real changed SSE old /design GET held; new ID detail first; stale list returns last without overwriting new-ID screen"],"ime":"synthetic composition guard only; actual Korean IME NOT VERIFIED, operator after landing"}
        PASS {"width":375,"theme":"light","removed":0,"disconnected":0,"lateCases":18,"outcomes":["held POST/GET persistent DOM; captured chat0/beta/medium/2 attachments; unchanged success clear once; acceptance guard; push/back/forward/direct","request edits and synthetic active composition preserve whole value/backward selection/focus; success clears sent attachments only","empty/32769-byte/400/409/socket-drop preserve input/selection/focus/PNG pixels/text attachment/model/effort; zero or one POST","GET 503 retains confirmed ID/DOM/new text/accepted disabled; no repost; real engine SSE normalizes; following POST chat11","18 late responses: new/existing x projects/same-URL reentry/other-chat x success/409/socket-drop; current URL/input/attachments/errors/DOM unchanged","real changed SSE old /design GET held; new ID detail first; stale list returns last without overwriting new-ID screen"],"ime":"synthetic composition guard only; actual Korean IME NOT VERIFIED, operator after landing"}
        PASS {"width":375,"theme":"dark","removed":0,"disconnected":0,"lateCases":18,"outcomes":["held POST/GET persistent DOM; captured chat0/beta/medium/2 attachments; unchanged success clear once; acceptance guard; push/back/forward/direct","request edits and synthetic active composition preserve whole value/backward selection/focus; success clears sent attachments only","empty/32769-byte/400/409/socket-drop preserve input/selection/focus/PNG pixels/text attachment/model/effort; zero or one POST","GET 503 retains confirmed ID/DOM/new text/accepted disabled; no repost; real engine SSE normalizes; following POST chat11","18 late responses: new/existing x projects/same-URL reentry/other-chat x success/409/socket-drop; current URL/input/attachments/errors/DOM unchanged","real changed SSE old /design GET held; new ID detail first; stale list returns last without overwriting new-ID screen"],"ime":"synthetic composition guard only; actual Korean IME NOT VERIFIED, operator after landing"}
        PASS all four viewport/theme suites; real embedded console.js HTTP/SSE/router; no provider or operational data

--- PASS: TestConsoleDesignFirstBrowser (26.02s)
PASS
ok  	github.com/almightie0214/igor-theora/cmd/theora	26.043s
```

정리 확인 원문(exit 0, 확인용 테스트도 이후 제거):

```text
$ go test ./cmd/theora -run TestConsoleFirstBrowserCleanup$ -count=1 -v
=== RUN   TestConsoleFirstBrowserCleanup
    console_design_first_send_test.go:15: temporary profiles left: 0; cleaned remaining directories: 0
--- PASS: TestConsoleFirstBrowserCleanup (0.00s)
PASS
ok  	github.com/almightie0214/igor-theora/cmd/theora	0.182s
```

임시 브라우저 fixture 제거 뒤 지정 회귀 검사 원문(exit 0):

```text
$ go test ./cmd/theora -run 'TestConsoleDesign(InputDOM|Composition|FirstSend|SendRace|Reading|ReadingRoleChanges|ProgressFinish|Controls|Panel|Preview|Wiring|Composer)$|TestConsoleNavigateInPage$' -count=1 -v
=== RUN   TestConsoleDesignComposer
--- PASS: TestConsoleDesignComposer (0.00s)
=== RUN   TestConsoleDesignPreview
--- PASS: TestConsoleDesignPreview (0.00s)
=== RUN   TestConsoleDesignControls
--- PASS: TestConsoleDesignControls (0.00s)
=== RUN   TestConsoleDesignPanel
--- PASS: TestConsoleDesignPanel (0.00s)
=== RUN   TestConsoleDesignFirstSend
--- PASS: TestConsoleDesignFirstSend (0.00s)
=== RUN   TestConsoleDesignSendRace
--- PASS: TestConsoleDesignSendRace (0.00s)
=== RUN   TestConsoleDesignInputDOM
--- PASS: TestConsoleDesignInputDOM (0.00s)
=== RUN   TestConsoleDesignComposition
--- PASS: TestConsoleDesignComposition (0.00s)
=== RUN   TestConsoleDesignReading
--- PASS: TestConsoleDesignReading (0.00s)
=== RUN   TestConsoleDesignReadingRoleChanges
--- PASS: TestConsoleDesignReadingRoleChanges (0.00s)
=== RUN   TestConsoleDesignProgressFinish
--- PASS: TestConsoleDesignProgressFinish (0.00s)
=== RUN   TestConsoleDesignWiring
--- PASS: TestConsoleDesignWiring (0.00s)
=== RUN   TestConsoleNavigateInPage
=== PAUSE TestConsoleNavigateInPage
=== CONT  TestConsoleNavigateInPage
--- PASS: TestConsoleNavigateInPage (0.00s)
PASS
ok  	github.com/almightie0214/igor-theora/cmd/theora	0.129s
$ go run ./cmd/structurecheck -root cmd/theora
```

structurecheck은 exit 0이며 JSON `summary` 원문은 `{"files":194,"functions":2033,"findings":33,"soft_warnings":33,"hard_findings":0,"blocking_findings":0,"exceptions":0,"complete":true}`였다. `git diff -- cmd/theora/console_design_first_send_test.go cmd/theora/console/console.js cmd/theora/console/design.js`는 exit 0·출력 없음이었다. 전체 저장소 build/vet/test 및 merge gate는 이 구현 세션에서 실행하지 않았다.

### chat-layout 구현 확인 (2026-10-15, 브라우저/IME 미확인)

검사 대상은 base `139d5567fbf82733e996c72d41edc5560093fe5d` 위의 미커밋 `cmd/theora/console/design.js`·`console.css`와 compose/controls/metadata 테스트, 기존 screen 테스트의 승인 배치 치수 기대값 변경이다. Windows x64, Node `v24.16.0` 환경에서 아래 focused 검사를 실행했다. 운영 DB·설정·계정·7470 포트는 사용하지 않았다. 새 metadata 검사는 실제 `designTurnRow` JSON을 served JS의 thread에 넣으며, composer 검사는 served paintSend/send를 실행해 전송에서 소비한 text/attachments를 캡처한다. DOM 대역/정적 CSS wiring 검사이지 브라우저 픽셀·IME 증거는 아니다.

```text
$ go test ./cmd/theora -run TestConsoleDesign -count=1 -timeout=5m
ok  github.com/almightie0214/igor-theora/cmd/theora  5.114s
[exit 0]
$ go test ./cmd/theora -run 'TestConsoleDesign(ComposerLayout|Metadata|FirstSend|InputDOM|Composition|Reading|SendRace)$' -count=1 -v -timeout=5m
composer: empty/whitespace/text/attachment visibility, attachment-only and delayed POST, refusal retention, stop/cleanup, acceptance OK v24.16.0 win32 x64
--- PASS: TestConsoleDesignComposerLayout (0.03s)
--- PASS: TestConsoleDesignFirstSend (0.00s)
--- PASS: TestConsoleDesignSendRace (0.00s)
--- PASS: TestConsoleDesignInputDOM (0.00s)
--- PASS: TestConsoleDesignComposition (0.00s)
metadata: serialized completion, duration, actual model, tokens/cache/context, cumulative, missing, error/stop/read-only OK v24.16.0 win32 x64
--- PASS: TestConsoleDesignMetadata (0.03s)
--- PASS: TestConsoleDesignReading (0.00s)
PASS
ok  github.com/almightie0214/igor-theora/cmd/theora  0.079s
[exit 0]
$ go run ./cmd/structurecheck -root cmd/theora
summary: {"files":211,"functions":2316,"findings":38,"soft_warnings":38,"hard_findings":0,"blocking_findings":0,"exceptions":0,"complete":true}
[exit 0]
$ go test ./core/policy -count=1
ok  github.com/almightie0214/igor-theora/core/policy  1.930s
[exit 0]
$ git diff --check
[exit 0, no output]
```

최초 focused 실행은 기존 source assertion 둘(완료 시각 inline markup, send 속성 순서)이 실패했다. markup·속성의 기존 경계를 유지해 해소했다. 다음 실행은 기존 screen 치수 단언이 440px/80%/14px/220px를 요구해 실패했다. chat-experience §12의 승인 치수 305px/88%/16px/140px로 해당 단언만 바꿨다. 최종 위 focused 검사는 모두 성공했고 기존 테스트 선언을 삭제하거나 건너뛰지 않았다. `console_design_test.go` 한 줄은 승인한 배치로 바뀐 기대값에 한정한 DESIGN §3.5(1) 딸린 변경이다.

화면·실제 OS 한글 IME 항목은 **미확인 — Goal 완료 뒤 운영자 확인**이다. 운영자 답변(2026-10-15)은 chat-experience §9를 goal update로 변경했으며 화면(desktop·375–390px, light/dark)과 실제 OS 한글 IME 확인은 Goal 완료 뒤 운영자가 실제 콘솔에서 하고, 발견한 결함은 후속 Goal로 고친다고 명시했다. 따라서 이 제출에서는 나머지 완료 조건을 실제 design.js 실행을 포함한 focused 검사로 확인한다. 이 worktree의 §9 본문에는 아직 그 발행 변경이 없으므로 여기서는 기록된 운영자 답변을 적용하며 정본 파일을 임의로 편집하지 않는다.

이 세션에는 브라우저·OS IME 상호작용 도구가 제공되지 않았다. 임시 Node module 가용성 진단은 `playwright ERR_MODULE_NOT_FOUND`, `puppeteer ERR_MODULE_NOT_FOUND`를 출력했으며 브라우저를 실행하지 않았다. 그 진단용으로 이번 작업 중 추가했던 `TestConsoleDesignBrowserTools`만 제거했다(기존 테스트가 아니며 수용 검사가 아님). 브라우저·Playwright를 설치하지 않았다. 스크린샷과 브라우저/IME 관측 결과는 없으며 자동 검사를 그 항목의 PASS나 실제 IME 증거로 쓰지 않는다.

Goal 완료 뒤 운영자 관찰: 실제 콘솔에서 desktop·375–390px × light/dark의 한/여러 줄 +/send 정렬·빈 값/공백/첨부 조건부 send·오른쪽 모델 도구·초안 탭·metadata·갱신 중 입력 DOM/읽기 anchor·키보드/focus·접근 가능한 이름과 실제 OS 한글 조합/전송 가드를 확인한다. 실행 환경·자원 식별·관측 원문·이미지를 운영자가 남기고 결함은 후속 Goal로 처리한다. **아직 실행하지 않았다.** 전체 build/vet/test·gate는 엔진 소유다.

## 6. 하지 않는 것

- 다른 화면의 카드형(설정 `.card` 등)은 바꾸지 않는다.
- PDF·zip 등 text·png·jpeg가 아닌 파일(webp·gif 포함), 실패한 턴의 다시 보내기, 턴 편집은 하지 않는다.
- 고른 모델의 fallback 목록은 두지 않는다.
- designer가 worktree를 만들지 못하는 문제는 Goal `designer-tree`가 고친다.
