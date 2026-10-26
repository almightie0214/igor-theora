# 넘김은 비서가 바로 지시를 보내 진행시키고 결과만 짧게 알린다 (handover-autosend)

Maestro가 사람에게 넘긴 Task는 넘김 대화의 비서가 원인을 찾아 Maestro에게 지시를 바로 보내 Task를 다시 움직인다. 사람에게는 "이런 일이 있었고 이렇게 처리했다"는 짧은 보고 하나만 Telegram으로 간다. 사람은 읽고 고치고 싶을 때만 답장이나 대화로 수정 지시를 낸다. 넘김 대화가 열릴 때는 알림을 보내지 않고, 비서가 처리하지 못했을 때만 사람을 부른다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션, 원문):

- "먼저, 사양을 좀 변경해서 '유저가 보내라고 하지 않아도 먼저 보내서 태스크를 진행시킨다.' '원인과 결과를 간결하게 요약해서 유저에게 `이런 내용이 있었고 이렇게 해결했다.`라고 텔레그램으로 전달한다.' '유저는 그걸 읽어보고 수정하고 싶으면 수정 지시를 따로 내린다.' 로 가져가자. 유저가 확인을 못할 때 저기서 막혀있는건 손해야."
- (Telegram 화면을 보이며) "읽기가 너무 어렵기도 하고, 타이밍도 잘못됐지. 채팅방이 열릴때 알림이 오는게 아니야. 채팅방에서 아무것도 못할때 알림이 와야지. 물론 그런일은 이제 없어야겠지만 말야. 보고가 너무 거창해. 쓸데없는 내용이 너무 많아. 핵심만 간결하게 요약하지 못하고있어."
- "텔레그램에서 사용하는 '마크다운'형식이 좀 다를 수 있으니 한번 확인해봐. 그래도 서식이 있는게 보기 편하지."

받아들인 위험(사용자 결정의 뜻): 넘김 대화의 근거 글(`handover.md`)은 다른 agent가 쓴 글이라, 그 글에 영향받은 잘못된 지시가 사람 확인 없이 Maestro에게 먼저 갈 수 있다. 이 Goal은 지시의 목적지(그 프로젝트의 그 넘김 Task)와 명령 모양만 고정하고 지시 내용은 판정하지 않는다. 남는 방어는 Maestro 자신의 역할 계약(설계 결과·허용 경로를 벗어나는 지시를 따르지 않음), 리뷰·gate, 그리고 사람이 처리 보고를 읽고 고치는 것이다. 사람의 "확인 못 해서 멈춰 있는 손해"를 이 위험보다 크게 본 결정이다.

이 결정은 G-366 `handover-analysis`의 "답안을 쓰고 보내지 않고 사람의 답을 기다린다"와 "원래 ❓/🧭 알림은 즉시, 분석은 뒤따른다"를 넘김에 한해 바꾼다. 넘김이 아닌 Maestro escalate·한도 알림은 그대로다.

지금의 동작(코드 확인, origin/main `8468ad59`):

- 넘김 대화는 UI의 Telegram 감시(`telegramWatch.inspect`)가 프로젝트마다 `openHandoverChats`로 먼저 열고, 같은 주기에서 `notifyProject`로 알림을 고른다. `openHandoverChat`은 `engine.TaskHandover`가 돌려준 현재 넘김 run마다 `handover:<goal>/<task>:<run>` 기록과 대화·첫 입력을 함께 만든다. 첫 입력 글은 `handoverRequest`("…지시 답안을 쓰고, 보내지는 말고 사람의 답을 기다린다.")다.
- 같은 넘김에 대해 Telegram은 넘김 대화와 별개로 즉시 알린다. needs_input 막힘은 `telegramTaskNotice`의 ❓(`input:` 키, escalate 사유 전문), 그 밖은 `telegramMaestroNotices`의 🧭(`maestro:` 키)다. 첫 턴이 끝나면 `telegramHandoverNotice`가 `🧭 … 비서 분석`(`handover-sent:` 키)으로 첫 턴 답 전문을 하나 더 보낸다. 이 분석은 넘김이 여전히 현재일 때만 보낸다(`telegramHandoverCurrent`). 운영 화면(T-1096)에서는 ❓ 질문이 먼저 오고 3분 뒤 Markdown 기호(`##`, `**`, 코드 블록)가 그대로 보이는 약 2,500자 분석이 왔다.
- 비서의 `run`은 `assistantPermit`이 허용 여부를 정한다. `Decide`(규칙 deny > ask > allow, 맞는 규칙이 없으면 `review`)를 따르고, 오염된 턴이면 `assistantDecision`이 allow도 `review`로 바꾼다. `review`는 `assistantJudge`가 이번 턴 글과 행동만 보고 판정한다. 넘김 대화는 첫 턴이 `assistant_taint: handover`로 오염된 채 시작하고(`assistantStartTaint`, `untrustedInput`), 답이 문맥에 남는 동안 다음 턴도 오염된다. 운영 홈 설정에는 G-366의 `theora task` ask 규칙이 없다. 그래서 사람이 "보내"라고 답한 턴의 `theora task tell`이 판정으로 가서, 판정이 보는 사용자 글 "보내"만으로는 보낼 대상을 알 수 없어 off_request 0.63으로 막혔다. 최근 tell 5건 중 3건이 이렇게 막혔다. 새 설치의 기본 규칙(`DefaultAssistant`)에는 `theora task` ask가 있어 이 경우 승인 카드가 뜬다.
- Telegram 전송(`telegramBot.sendText`)은 `parse_mode` 없이 평문으로 보낸다. 그래서 비서 답의 Markdown이 기호 그대로 보인다. Bot API 10.3(2026-08-24) "Formatting options" 확인: 서식은 `parse_mode`의 MarkdownV2·HTML·Markdown(legacy) 중 하나다. MarkdownV2는 굵게가 `*x*`이고 서식 밖의 `_ * [ ] ( ) ~ ` > # + - = | { } . !`를 모두 `\`로 이스케이프해야 하며, 일반 Markdown(`**x**`, `## 제목`, `- 항목`)을 그대로 넣으면 받지 않는다. HTML은 `<b>`·`<i>`·`<u>`·`<s>`·`<code>`·`<pre>`·`<a href>`·`<blockquote>`(접기 `expandable`)만 받고, 태그가 아닌 `<`·`>`·`&`만 `&lt;`·`&gt;`·`&amp;`로 바꾸면 된다. 머리글·목록 서식은 어느 모드에도 없다. 본문 길이 한도는 서식 해석 뒤 4,096자다.
- 승인 카드(`🔐 비서 승인 요청`, `🔧` 명령 승인)는 실행할 argv를 글자 그대로 보여 주어야 하고, 답장 판정(`telegramCardText`)은 카드 글의 첫 줄·끝 줄을 비교한다.
- 비서 run의 명령 결과는 `tool_result` 사건의 출력 끝 `[exit N]`으로만 남는다. 지시를 보냈는지 엔진이 따로 기록하지 않는다. `Store.Tell`은 Task의 마지막 run에 `operator_message` note를 더할 뿐 넘김을 소진하지 않으므로, 넘김이 현재인지로는 보냈는지 알 수 없다. 끊긴 턴은 같은 턴의 `run_id`를 새 run으로 바꿔 이어 가므로(`claimDesignQueue`, `designContinuation`의 `continued_from`) 마지막 run만으로도 알 수 없다.
- 비서 `run`의 cwd는 모델이 정하는 절대 경로이고, `theora` 명령은 cwd로 프로젝트를 고른다(`parseArguments`). 대화 입력의 request id는 콘솔 입력(`turnInput`)과 `AcceptDesignTurn`이 호출자 값을 그대로 받는다. `handover:`·`forward:` 접두는 `untrustedInput`이 오염 시작에 쓰지만, 누구나 그 접두를 쓸 수 있다. 넘김·전달 대화는 전용 생성 함수 `AddHandoverChat`·`AddForwardChat`이 만든다.
- 일반 턴에서 provider가 없거나 거절하면 `finishDesignTurn`은 턴을 실패로 끝내지 않고 대화 대기열을 멈춘다(`PauseDesignQueue`, `design_chats.queue_paused`). 이때 턴은 끝나지 않은 채 남는다(`DesignTurn.Complete` 거짓).
- 넘김이면 needs_input 막힘의 ❓(`input:`) 말고도 그 밖의 막힘(gate 실패 등)의 ⛔(`blocked:` 키, `telegramTaskNotice`)가 같은 넘김에 대해 즉시 간다(`telegramTaskNotices`, 검사 `telegramWaitsBlockedEscalate`).

결과(착륙 뒤 참이어야 하는 것):

1. **넘김 대화는 지시를 바로 보낸다.** 첫 입력 둘째 줄은 `첨부의 넘김을 분석해 원인을 찾고, Maestro에게 지시를 보내 Task를 진행시킨 뒤 무엇이 있었고 어떻게 처리했는지 짧게 보고한다.`다. `roles/designer/skills/handover.md`는 이 순서를 따르게 한다. 원인을 확인하고, 사람이 정할 결정이라도 Goal 결과를 가장 잘 지키고 되돌리기 쉬운 쪽을 비서가 골라 지시를 쓰고, 그 턴에서 `theora task tell <goal>/<task> "<지시>"`를 실행한다. 사람이 보내라고 하기를 기다리지 않는다. 사람만 할 수 있는 일(로그인·결제·비밀 값 입력)이 필요하면 지시에 그렇게 적고 보고에도 적는다. 이후 턴에서 사람이 고쳐 달라고 하면 고친 지시를 같은 방법으로 바로 보낸다.
2. **보내기는 판정·승인 없이 허용된다.** `handover:`·`forward:` request id는 전용 생성 함수만 만든다. 일반 입력 경로(`AcceptDesignTurn`, 그 앞의 콘솔 `turnInput`)는 이 접두의 request id를 거부한다. 그래서 대화의 `handover:` 입력은 `AddHandoverChat`이 실제 넘김에 대해 만든 것뿐이다. 엔진은 그 입력의 넘김 기록 키(`handover:<goal>/<task>:<run>`)를 그 대화의 모든 턴 run에 넘긴다(`Assistant`의 칸 하나, 끊긴 턴을 잇는 run 포함). `assistantPermit`은 다음을 모두 만족하는 run만 규칙 deny가 아니면 allow한다: argv가 정확히 `["theora","task","tell","<goal>/<task>","<지시 한 인자>"]`(인자 5개)이고, `<goal>/<task>`가 그 키의 Task이고, 실제 cwd가 그 대화의 프로젝트 폴더(`Assistant.ProjectDir`, 같은 해석 규칙)다. 이 허용은 ask 규칙·오염 재판정·행동 판정보다 앞선다. 다른 Task·프로젝트, 다른 `theora` 명령, 인자 수가 다른 argv는 지금의 경로 그대로다. 넘김이 아닌 대화(전달 대화·Telegram 대화 포함)와 기본 `theora task` ask 규칙은 바뀌지 않는다.
3. **보냈다는 사실은 엔진이 턴 기준으로 기록한다.** 2의 허용으로 실행한 tell이 exit 0으로 끝나면 엔진이 그 프로젝트 store의 `telegram_messages`에 `handover-told:<turn id>` 기록(chat_id·message_id 0, 넘김 기록과 같은 record-only 방식, 이미 있으면 그대로)을 남긴다. turn id는 그 run이 처리하는 대화 턴이다. 끊긴 턴을 잇는 run은 같은 턴을 처리하므로(`claimDesignQueue`) 어느 run에서 보냈든 같은 키다. 뒤 턴의 수정 전송은 다른 턴 id라 첫 턴 기록과 섞이지 않는다. 그래서 분류에 시각 비교가 없다. exit가 0이 아니면 남기지 않는다.
4. **대화가 열릴 때는 알리지 않는다.** 넘김 기록(`handover:<goal>/<task>:<run>`)이 있는 현재 넘김이면, 그 넘김의 사람용 알림 세 가지를 한 판정으로 모두 고르지 않는다: ❓(`input:`), ⛔(`blocked:`), 🧭 escalate(`maestro:`). 같은 Task의 Maestro 한도 알림(`limit:`)은 그대로 보낸다. 넘김 기록이 없으면(대화 열기 실패) 지금처럼 간다. 감시는 대화를 먼저 열고 알림을 고르므로, 열기에 성공한 넘김의 알림은 처음부터 고르지 않는다. 넘김이 아닌 막힘·escalate(실행 중 Task의 escalate 포함)는 그대로다.
5. **첫 턴이 끝나면 하나만 알린다.** 넘김 기록마다 첫 턴이 끝났고(답 또는 오류), 대화가 남아 있고, Goal이 닫히지 않았으면 아래 둘 중 맞는 것 하나(`handover-sent:` 키)를 보낸다. 두 알림의 근거는 다르다. 처리 보고는 "첫 턴이 보냈다"는 기록만 보고 Task 상태·현재 넘김 여부를 묻지 않는다(보내면 넘김이 풀리고 Task가 끝날 수도 있기 때문이다). 처리 못 함은 "첫 턴이 보낸 기록이 없고, 그 넘김이 아직 사람을 기다린다"일 때만이다. 사람을 기다림은 엔진 함수 하나가 판정한다: `TaskHandover`가 그 run이고, 엔진이 Maestro를 다시 부를 근거로 쓰는 대기 지시 판정(`messageMaestro`, `OperatorMessages`)이 그 Task에 아직 처리되지 않은 지시를 보지 않을 때다. 그래서 뒤 턴·콘솔·Telegram 등 어느 경로로든 지시가 이미 접수돼 Maestro 실행을 기다리는 넘김은 사람을 기다리는 것이 아니다. `Store.Tell`이 넘김을 소진하지 않아 `TaskHandover`만으로는 이 상태를 구별하지 못하기 때문이다. 이미 풀린 넘김도 알리지 않는다.
   - 첫 턴(넘김 입력 턴)의 `handover-told:<첫 턴 id>` 기록이 있으면 **처리 보고**다: `🧭 T-<n> | <제목> · <프로젝트 이름> 넘김 처리`, 첫 턴 답, `이 메시지에 답장하면 이 대화로 이어집니다`.
   - 기록이 없고 넘김이 아직 사람을 기다리면(오류, 실행 실패, 보내지 않음) **처리 못 함 알림**이다: `❓ T-<n> | <제목> · <프로젝트 이름> 넘김 처리 못 함`, 첫 턴 답(답이 없으면 오류와 Maestro escalate 사유), 같은 답장 안내. 넘김은 풀리지 않았으므로 받은편지함의 기존 넘김 행도 남는다.
   - 첫 턴이 끝나지 않았는데 대화 대기열이 멈췄고, 첫 턴의 보낸 기록이 없고, 넘김이 아직 사람을 기다리면(`queue_paused`, provider 없음·거절 등) 그때 **처리 못 함 알림**을 한 번 보낸다(`handover-paused:<goal>/<task>:<run>` 키). 머리는 같은 `❓ … 넘김 처리 못 함`, 본문은 `비서 대화가 멈췄습니다`와 Maestro escalate 사유다. 대기열이 풀려 첫 턴이 끝나면 위 두 경우대로 `handover-sent:` 알림이 따로 간다.
   - 4,000 rune 자르기·연결 seed·중복 방지·답장으로 대화 잇기(`AcceptAssistantTelegram`)는 지금 규칙 그대로다.
6. **보고는 짧다.** skill은 첫 턴 답을 네 줄 안팎(목표 400자 이하)으로 쓰게 한다. 무엇이 막혔나, 원인, 보낸 지시의 요지, 결과(Maestro에 전달됨 또는 실패와 이유) 순서다. 줄 머리 라벨은 `**원인**` 같은 굵게, 식별자·경로는 `` `x` ``로 쓰고, 머리글·표·코드 블록은 쓰지 않는다. 지시 전문·근거 목록·명령 argv는 보고에 넣지 않는다. 지시 전문은 대화의 도구 기록에 남는다. 처리 못 함일 때는 사람이 무엇을 정하거나 해야 하는지 한 줄을 더한다.
7. **비서 답은 Telegram에서 서식으로 보인다.** 비서 답을 싣는 Telegram 메시지(결과 5의 넘김 처리·처리 못 함, 대화 답장의 `assistant-out:`)는 `parse_mode: HTML`로 보낸다. 고정 머리·답장 안내는 HTML 이스케이프만 하고, 답 본문은 변환 함수 하나가 Telegram HTML로 바꾼다: 먼저 `&`·`<`·`>`를 이스케이프하고, `**x**`→`<b>`, `` `x` ``→`<code>`, ```` ``` ```` 블록→`<pre>`, `#` 머리글 줄→굵은 줄, `- `·`* ` 목록 줄→`• `, `[글](http(s) 주소)`→`<a href>`(다른 scheme은 글 그대로)로 바꾼다. 짝이 맞지 않는 표시는 글자 그대로 둔다. 코드가 먼저다: 코드 블록·`` `x` `` 안의 글은 이스케이프만 하고 다른 표시(`**`, `#`, 링크)를 해석하지 않는다. 굵게·머리글 줄 안에서는 코드·링크를 만들지 않는다(Telegram은 code·pre를 다른 서식 안에 두지 못한다). 링크 주소는 `http://`·`https://`로 시작하고 공백·제어 문자가 없을 때만 쓰며 속성 값으로 `&`·`<`·`>`·`"`를 이스케이프한다. 링크 글은 이스케이프만 한다. 4,000 rune 자르기는 변환 전 원문에 하고, 잘려 열린 코드 블록은 끝에서 닫는다. 그래서 서식 해석 뒤 길이는 원문보다 길어지지 않는다. Telegram이 서식 오류로 거절하면 같은 메시지를 원문 평문으로 한 번 다시 보낸다. 승인 카드·엔진 고정 알림(❓·⛔·🧭 Maestro·✅ 등)은 지금처럼 평문이다.

전환(전환 코드 없음): 동작은 착륙한 엔진·UI로 바뀐 뒤부터다(엔진은 허용·기록, UI는 알림). 결과 5는 착륙 전 대화에도 적용되지만 근거가 사실과 맞는다. 착륙 전 대화의 첫 턴은 옛 입력 글대로 보내지 않았으므로 처리 보고 대상이 아니다(`handover-told:` 없음). 옛 방식으로 뒤 턴에서 보냈거나 사람이 다른 경로로 답했으면, Maestro가 이미 돌았든(넘김이 풀림) 아직 돌기 전이든(대기 지시 있음) 사람을 기다리는 것이 아니므로 처리 못 함도 보내지 않는다. 지시도 없이 넘김이 남아 있으면 실제로 사람을 기다리는 중이므로 처리 못 함 알림이 맞다. 어느 경우도 지시를 다시 보내지 않는다. 운영 데이터 확인(2026-10-26, 두 등록 프로젝트 store): `handover:` 기록 13개(igor-theora)·0개(board-game) 중 `handover-sent:`가 없는 4개(ui-language/lang-settings 2개, one-engine/host-core, one-engine/host-wire)는 모두 Task가 done이라 현재 넘김이 아니어서 알림이 없다. 이미 답을 내고 "보낼까요?"로 끝난 대화는 사람이 답장하면 그 턴의 tell이 2의 허용으로 바로 실행된다. 착륙 시점에 실행 중인 첫 턴은 옛 입력 글을 따르면 처리 못 함(넘김이 현재일 때)으로, 새 skill대로 보내면 처리 보고로 분류된다.

확인(운영자, 착륙 뒤):

- 엔진·UI가 착륙 revision으로 돈다(`theora status`의 revision). 다음 실제 넘김 하나에서 Telegram에 넘김 대화 열림 알림이 오지 않고, 몇 분 안에 `🧭 … 넘김 처리` 짧은 보고 하나만 오고, 굵게·코드 서식이 기호 없이 보인다. Task는 사람 개입 없이 다시 진행된다. 그 메시지에 "지시를 이렇게 고쳐서 다시 보내"라고 답장하면 비서가 고친 지시를 승인 카드 없이 보낸다. 증거는 `.theora/evidence/handover-autosend/`에 둔다.

## 1. 부족한 것

1-1. 넘김 대화가 사람의 "보내"를 기다리고, 그 "보내"마저 판정에 막혀 Task가 사람 확인 전까지 멈춘다.
1-2. 넘김 Telegram 알림이 대화가 열릴 때(❓/🧭) 오고, 분석은 길며, 넘김이 풀리면 보내지 않는 조건이라 자동 처리 뒤 결과를 알릴 수 없다.
1-3. 넘김 대화의 허용 근거가 될 request id 접두와 cwd를 호출자·모델이 정할 수 있어, 그대로 쓰면 다른 대화·프로젝트가 자동 전송을 얻는다.
1-4. 처리 못 함을 알릴 근거(보냈다는 기록, 멈춘 대화)가 없다.
1-5. 비서 답을 평문으로 보내 Markdown 기호가 그대로 보이고 서식이 없다.

## 2. 변경 (`auto-tell`)

- `cmd/theora/handover_chat.go`의 `handoverRequest` 글과 언어 파일(`core/lang/*/chat.json`).
- `core/store`: `AcceptDesignTurn`이 `handover:`·`forward:` request id를 거부(전용 생성 함수는 그대로), `handover-told:` 기록 쓰기·조회.
- `core/agent`: `Assistant`에 넘김 키 칸과 전송 기록 콜백, `assistantPermit`에 결과 2의 허용(argv·Task·cwd), `assistantRun`에서 exit 0이면 콜백.
- `core/engine`: 넘김 대화 run을 준비할 때(`assistantStartTaint` 옆, 대화 배달 목록을 이미 읽는 자리) 넘김 입력의 키를 `Assistant`에 넣고 콜백을 `handover-told:` 기록 쓰기로 연결한다. 끊긴 턴을 잇는 run(`assistantContinuedTaint` 경로)도 같다.
- `core/engine`: 사람 기다림 판정 함수 하나(`TaskHandover`와 `messageMaestro`를 함께 씀)를 내보내고 결과 5의 두 처리 못 함 분기가 쓴다.
- `cmd/theora`: `telegramTaskCandidates`(⛔·❓)와 `telegramCurrentMaestro`(🧭)가 같은 판정 하나로 결과 4의 생략, `telegramHandoverNotice`·`telegramHandoverCurrent`를 결과 5로(처리 보고는 넘김 기록·첫 턴 완료·`handover-told:<첫 턴>`, 처리 못 함은 그에 더해 기록 없음·`queue_paused`와 현재 넘김), 머리 글자와 언어 파일(`core/lang/*/notice.json`).
- `cmd/theora/telegram.go`의 `sendText`에 HTML 전송과 서식 오류 시 평문 한 번 재전송, 비서 답 메시지(`telegramHandoverNotice`·`assistant-out:` 경로)에 결과 7의 변환 함수(한 곳).
- `roles/designer/skills/handover.md`와 `roles/designer/agent.md`의 handover 설명: 결과 1·6.
- DESIGN: §12.6(넘김 skill 설명, 행동 판정 단락의 "외부 글에 노출된 턴은 허용 행동도 같은 판정을 거치지만…"과 "기본 `theora task` ask 규칙… 넘김 답안을 보내는 argv를… 승인한다", "판정의 사용자 글은 고정 두 줄의 턴 글뿐" 문장을 결과 2의 예외와 맞춤), §19(넘김 알림 표 ❓·⛔·🧭·비서 분석 행, 생략 판정, 처리 못 함, 수신 분기, 비서 답 메시지의 HTML 서식), §20.1(넘김 첫 입력 글, request id 접두 거부), §11.5(`theora task` 명령은 "사람이 실제 실행 argv를 승인 카드에서 보고 결정"한다는 문장에 넘김 대화의 넘김 Task tell 예외. 기본 규칙 값은 그대로), §20.3(넘김 대화가 "사람의 답을 기다리며 보내라는 요청 뒤에만… 승인 카드"라고 적은 문장). TESTS.md의 AssistantPolicy·AssistantTurn·HandoverChat·HandoverNotice·TelegramNotices·TelegramChat 문장.

## 3. 하지 않는 것

- 넘김이 아닌 대화의 판정 입력(짧은 승인 답이 앞 답을 가리키는 문제)은 바꾸지 않는다. 넘김 대화에서는 2의 허용으로 생기지 않는다.
- 기본 `theora task` ask 규칙과 운영 홈 rules는 바꾸지 않는다.
- MarkdownV2 이스케이프 방식은 쓰지 않는다(일반 Markdown과 문법이 달라 거절 위험이 크다). 승인 카드와 엔진 고정 알림은 변환하지 않는다.
- 용어 통일(비서·대화·채팅, 구현자·Maestro·조율자)은 사용자가 단어를 정한 뒤 따로 한다. 이 Goal은 새 머리 글자 `넘김 처리`·`넘김 처리 못 함` 외의 이름을 바꾸지 않는다.
- 받은편지함 행·콘솔 화면은 바꾸지 않는다(넘김이 풀리면 행이 빠지는 지금 규칙으로 처리 못 함만 남는다).
- 이미 열린 넘김 대화의 전환 코드는 없다(§0 전환).
- 멈춘 대기열을 자동으로 다시 돌리지 않는다. 처리 못 함 알림으로 사람에게 알린다.

## 4. Task

Task 하나라 `goal-review`는 붙지 않는다.

1. **`auto-tell` — 넘김 대화가 지시를 바로 보내고 결과만 짧게 알린다** (production 약 260줄). 읽기: 이 설계 §0~3, DESIGN §11.5 비서 명령 규칙, §12.6 넘김·비서 정책·행동 판정, §19 넘김 알림·수신 분기, §20.1 넘김 대화 생성·첫 입력, §20.3 오염 계승. 코드: `core/agent/assistant_run.go`의 `assistantPermit`·`assistantDecision`·`assistantRun`, `core/agent/assistant.go`의 `Assistant`, `core/agent/assistant_policy.go`의 `Decide`, `core/engine/assistant.go`의 `assistantStartTaint`·`assistantContinuedTaint`·`untrustedInput`, `core/engine/assistant_ask.go`, `core/engine/maestro_tell.go`의 `messageMaestro`·`maestroTarget`, `core/engine/maestro.go`의 `TaskHandover`, `cmd/theora/handover_chat.go`, `cmd/theora/telegram_assistant.go`의 `telegramHandoverNotice`·`telegramHandoverCurrent`, `cmd/theora/telegram_notices.go`의 `telegramCurrentMaestro`·`telegramTaskNotice`·`telegramMaestroNotices`·`telegramProjectCandidates`, `cmd/theora/ui_lifecycle.go`의 `telegramWatch.inspect`, `cmd/theora/telegram.go`의 `sendText`·`sendOrdered`, `cmd/theora/telegram_poll.go`의 `telegramCardText`, `core/store/telegram.go`, `core/store/design_chats.go`의 `AcceptDesignTurn`, `core/store/assistant.go`의 `AddHandoverChat`·`AddForwardChat`, `core/store/design_stops.go`의 `PauseDesignQueue`, `core/engine/designer.go`의 `finishDesignTurn`, `cmd/theora/console_design_delivery.go`의 `turnInput`, `roles/designer/skills/handover.md`. 부족한 것: 1-1~1-5. 완료 조건: §0 결과 1~7이 반영되고, `TestDesignTurns`에 `AcceptDesignTurn`이 `handover:`·`forward:` request id를 거부하고 행을 남기지 않는 사례가, `TestAssistantPolicy`에 오염된 넘김 대화에서 넘김 Task tell → 판정·승인 없이 실행과 전송 콜백, exit 1 → 콜백 없음, ask 규칙이 있어도 허용, deny 규칙은 거부, 다른 Task·인자 6개·`theora task retry`·cwd가 다른 프로젝트 폴더 → 지금 경로(판정), 넘김 키가 없는 대화의 같은 argv → 지금 경로 사례가, `TestAssistantTurn`의 handover 사례(입력은 `AddHandoverChat`으로 만든다)에 첫 턴·다음 턴(일반 입력)·끊긴 첫 턴을 잇는 run 모두 넘김 키가 `Assistant`에 실리고 tell에서 판정 호출이 없으며 exit 0이면 `handover-told:` 기록이 한 번 남는 사례가, `TestHandoverChat`에 새 첫 입력 글 사례가, `TestHandoverNotice`에 첫 턴이 끊겼다 이어진 run에서 보낸 경우와 첫 턴 뒤 다른 턴에서 보낸 경우를 같은 초에 만든 사례(앞은 처리 보고, 뒤는 처리 보고로 바뀌지 않고 접수된 지시가 있으므로 처리 못 함도 없음), 첫 턴이 보낸 뒤 Task가 done이 된 다음 첫 턴이 끝난 경우 → 처리 보고, 보낸 기록이 없고 넘김이 풀린 경우(뒤 턴·다른 경로) → 알림 없음, 첫 턴이 끝난 뒤 뒤 턴이나 `theora task tell`로 지시가 접수됐지만 Maestro run이 아직 시작하지 않은 경우 → 알림 없음, 첫 턴이 보낸 뒤 대기열이 멈춘 경우와 멈춘 대기열이라도 지시가 접수됐거나 넘김이 풀린 경우 → 처리 못 함 없음, 넘김 기록이 있으면 ❓(needs_input)·⛔(gate 실패 막힘)·🧭 escalate 생략·한도 알림 유지, 기록이 없으면 지금 알림 전송, 첫 턴 전 `handover-told:` → 넘김이 풀린 뒤에도 `넘김 처리` 한 번, 없음·오류 → `넘김 처리 못 함`(오류면 escalate 사유 포함), 첫 턴 미완료+`queue_paused` → `handover-paused:` 처리 못 함 한 번 뒤 첫 턴 완료 시 `handover-sent:` 알림, 첫 턴 뒤의 `handover-told:`는 분류를 바꾸지 않음, 대화 삭제·Goal 닫힘 → 없음, 답장 → 같은 대화 입력 사례가, `TestTelegramChat`에 비서 답 메시지가 `parse_mode: HTML`이고 변환 사례(`**원인**`·`` `a<b` ``·`## 제목`·`- 항목`·짝 없는 `**`·잘려 열린 코드 블록·`javascript:` 링크는 글 그대로, 코드 안의 `**x**`·`# 제목`·`[글](https://e.x)`는 서식 없이 글자 그대로, 따옴표가 든 링크 주소는 속성이 깨지지 않음, 굵게 안의 `` `x` ``는 code를 만들지 않음)와 서식 오류 거절 → 원문 평문 한 번 재전송, 🔐 승인 카드는 `parse_mode` 없이 argv 글자 그대로인 사례가 있다. 리뷰 전 필수 검사: `go test ./core/store -run '^TestDesignTurns$' -count=1`, `go test ./core/agent -run '^TestAssistantPolicy$' -count=1`, `go test ./core/engine -run '^TestAssistantTurn$' -count=1`, `go test ./cmd/theora -run '^(TestHandoverChat|TestHandoverNotice|TestTelegramNotices|TestTelegramChat)$' -count=1`. 변경 허용 경로: `core/agent/assistant.go`, `core/agent/assistant_run.go`, `core/agent/assistant_policy.go`, `core/agent/contract_assistant_policy_test.go`, `core/engine/assistant.go`, `core/engine/assistant_ask.go`, `core/engine/designer.go`, `core/engine/designer_continue.go`, `core/engine/maestro_tell.go`, `core/engine/maestro.go`, `core/engine/contract_assistant_test.go`, `cmd/theora/handover_chat.go`, `cmd/theora/handover_chat_contract_test.go`, `cmd/theora/telegram.go`, `cmd/theora/telegram_assistant.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_assistant_contract_test.go`, `cmd/theora/handover_notice_contract_test.go`, `cmd/theora/telegram_project_contract_test.go`, `cmd/theora/contracts_test.go`, `core/store/telegram.go`, `core/store/maestro_status.go`, `core/store/design_chats.go`, `core/store/contract_design_turns_test.go`, `cmd/theora/console_design_delivery.go`, `core/lang/`, `roles/designer/skills/handover.md`, `roles/designer/agent.md`, `docs/core/design/11-config.md`, `docs/core/design/12-roles.md`, `docs/core/design/19-notify.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
