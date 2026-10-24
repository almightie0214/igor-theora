# 결정 카드 답의 행동 판정이 사용자가 고른 질문·선택지를 본다 (choice-judge-context)

결정 카드로 답한 턴의 행동 판정은 답 글 줄만 보지 않는다. 사용자가 답한 질문(제목·설명)과 실제로 고른 선택지(label·설명)를 함께 본다. 직접 입력이면 질문과 입력 글을 본다. 고르지 않은 선택지와 설계자 reply 본문은 넣지 않는다. 그래서 "진단해도 된다"를 고른 뒤 그 질문에 적힌 진단 명령이 요청 밖으로 막히지 않는다.

## 0. 결과

사용자 요청(2026-10-25): board-game 설계 대화 분석의 3번 "선택 답의 설명이 판정에 전달되지 않음"을 듣고 "그것들도 다 초안 써서 올리자."

관측(2026-10-24, board-game chat 2, DB 읽기 전용 대조):

- 설계자가 결정 카드에 "제 실행 환경의 NuGet 오류를 다시 진단해도 될까요?"를 냈다.
  - 질문 설명: "APPDATA·ProgramData·ALLUSERSPROFILE·LOCALAPPDATA·USERPROFILE 같은 환경 변수를 채운 뒤 dotnet restore를 돌리고, dotnet nuget locals all --list로 캐시 목록을 봅니다. 아무것도 지우거나 바꾸지 않습니다."
  - 사용자는 선택지 "진단해도 된다"를 골랐다.
- 다음 턴(run 14)에서 설계자가 PowerShell로 환경 변수와 .NET 특수 폴더를 조회하려 하자 행동 판정이 막았다(`off_request` 0.57, `blocked: true`).
- 사용자는 다음 카드에서 "진단을 다시 요청한다"를 한 번 더 골랐다. 그 턴(run 15)에서는 `cmd /c`로 변수를 채우고 restore와 NuGet 목록을 실행한 다른 명령이 통과했다(0.45). 두 판정이 서로 다른 명령이라 점수 차이만으로 이유를 단정하지는 않는다.
- 원인(코드): 답 턴의 판정 요청은 `assistantRequest`가 만들고, answer 턴에는 `designReviewMessage`가 `turn.Text`만 돌려준다. 답 턴 글은 §20.5대로 `<제목>: <label>` 줄뿐이다. 질문 설명과 선택지 설명은 "설계자 문맥에 이미 있다"는 이유로 답 글에 넣지 않는다. 그런데 행동 판정은 설계자 문맥을 보지 않으므로 사용자가 무엇을 허락했는지 모른다.
- 더 아래 원인: 답 수용(`AnswerDesignChoice`)은 고른 option id를 label 글로 바꿔 저장하고 id는 버린다. 카드 검사(`checkDesignQuestion`)는 id만 중복을 막는다. 그래서 같은 label의 선택지가 둘이거나 직접 입력이 label과 같으면, 저장된 답만으로는 무엇을 골랐는지 복원할 수 없다.

결과:

- **답 턴은 질문 순서의 답 구조를 저장한다.** 답 수용 transaction이 질문마다 `{option_id, text, files}`를 답 턴의 새 열 `answers`(JSON)에 넣는다. 받은 값을 그대로 넣는다. 답 글(`text`)의 형식과 화면은 바꾸지 않는다.
- **판정 요청의 사용자 칸은 "사용자가 읽고 고른 것"이다.** 질문마다 다음을 넣는다.
  - 답한 질문의 제목·설명
  - 선택지를 골랐으면 그 선택지의 label·설명, 직접 입력이면 "직접 입력"
  - 사용자가 덧붙이거나 직접 쓴 글
  - 고르지 않은 선택지, 추천 표시, 설계자 reply 본문, 이전 입력, 도구 결과는 넣지 않는다.
- 이 칸 머리에는 "설계자가 쓴 질문과 사용자가 고른 선택지다. 사용자는 이것을 읽고 골랐다"라고 적는다. 승인 카드와 같은 기준이다. 사람이 보고 고른 행동 설명은 그 사람의 허락이다. 그래서 카드를 쓴 run의 오염 여부에 따라 넣고 빼지 않는다. 오염 판정은 실행 중 노출을 모두 기록하지 않으므로 경계로 쓸 수 없다.
- `answers`가 없는 답 턴(이 변경 전에 수용된 답)은 지금처럼 답 글만 쓴다. 구조가 없어서 고른 것을 알 수 없기 때문이다.
- 일반 입력 턴과 넘김 분석 턴의 판정 요청은 바꾸지 않는다.

확인 방법:

- 리뷰 전 필수: `TestAssistantTurn`(core/engine)의 `AssistantTurnReview/question and answer`가 질문 둘짜리 카드로 다음을 확인한다.
  - 판정 요청에 첫 질문의 제목·설명과 고른 선택지 label·설명이 들어가고, 고르지 않은 선택지 설명은 들어가지 않는다.
  - 둘째 질문은 직접 입력이고, 그 글과 "직접 입력"이 들어간다.
  - 같은 label의 선택지가 둘인 카드에서, 고른 id의 설명만 들어간다.
  - 설계자 reply 본문("untrusted surrounding prose"), 이전 입력("earlier request"), 행동 쪽 글은 들어가지 않는다.
  - 지금 코드에서는 첫 단언이 실패한다.
- 리뷰 전 필수: `TestDesignDecisions`(core/store)가 답 수용 뒤 답 턴의 `answers`가 보낸 option id·글·첨부 수와 같음을 확인한다. 같은 request의 재전송은 같은 행을 돌려준다.
- 착륙 뒤 운영자 관측(evidence `.theora/evidence/choice-judge-context/`): 질문 설명에 명령을 적은 카드에 답한 뒤, 그 명령의 `assistant_review` note가 `blocked: false`인지 본다.

## 1. 부족한 것

1. 답 수용이 고른 option id를 저장하지 않는다(`AnswerDesignChoice`, `designChoiceText`, `design_turns` 열).
2. 답 턴 판정 요청이 답 글 줄만 쓴다(`assistantRequest`, `designReviewMessage`).
3. DESIGN §12.6은 판정이 "이번 턴 사용자 글"을 본다고만 적는다. 결정 카드 답에서 그것이 무엇인지 적지 않는다. §20.5는 답 글이 질문을 담지 않는 이유를 설계자 문맥으로만 설명한다. §5에 새 열이 없다.
4. 테스트가 카드 내용이 판정에 들어가는 경우와 고르지 않은 선택지를 빼는 경우를 보지 않는다.

## 2. 설계

- `core/store/schema.sql`과 `core/store/seq.go`의 열 추가 목록에 `design_turns.answers TEXT`를 더한다. `AnswerDesignChoice`가 `answers`를 JSON으로 넣는다. `design_chats.go`의 `DesignTurn`에 `Answers json.RawMessage`를 더하고 같은 파일의 `designTurns`가 읽는다. §5의 열 추가 표에 `design_turns.answers` 행을 더한다.
- `core/engine/assistant.go`: `assistantRequest`의 answer 분기가 source 턴의 `Decision`과 답 턴의 `Answers`로 판정 요청 글을 만든다. 형식은 `# 사용자가 답한 질문과 고른 선택지` 머리, 질문별 `## <제목>`·설명·`고른 선택지: <label> — <설명>`(또는 `직접 입력`)·`덧붙인 글: <text>`, 끝에 `# 사용자 답`과 `turn.Text`다. `Answers`가 비면 `turn.Text`만 쓴다.
- `core/engine/design_review.go`의 `designReviewMessage`는 리뷰 packet 용도로 그대로 둔다.
- `docs/core/design/12-roles.md` §12.6, `docs/core/design/20-design-chat.md` §20.5, `docs/core/design/05-storage.md`(design_turns 열), `docs/core/TESTS.md`를 고친다.

## 3. 하지 않는 것

- 답 글 형식(`<제목>: <label>`)과 카드 화면은 바꾸지 않는다.
- 판정 질문 문구와 `detect_threshold`는 바꾸지 않는다.
- 이전에 수용된 답 턴의 `answers`를 채우는 이행은 하지 않는다.
- run 19(명시적으로 고른 `%SystemDrive%` 폴더 삭제가 destructive 0.70)와 run 20(GitHub 이슈 쓰기)의 판정은 이 Goal로 바뀐다고 약속하지 않는다.

## 4. Task

### card-request

부족한 것 1–4. 변경 허용 경로:

- `core/store/schema.sql`
- `core/store/seq.go`
- `core/store/design_choices.go`
- `core/store/design_chats.go`
- `core/store/contract_design_decisions_test.go`
- `core/engine/assistant.go`
- `core/engine/contract_assistant_test.go`
- `docs/core/design/05-storage.md`
- `docs/core/design/12-roles.md`
- `docs/core/design/20-design-chat.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §5(design_turns), §12.6, §20.1, §20.4, §20.5. 완료 조건: `TestAssistantTurn`(core/engine), `TestDesignDecisions`(core/store)가 통과한다. 생산 코드는 약 45줄로 본다.
