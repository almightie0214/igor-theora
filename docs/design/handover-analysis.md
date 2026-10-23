# 넘김에 비서 분석과 답안을 붙여 보낸다 (handover-analysis)

Maestro가 막힌 Task를 사람에게 넘기면, 그 넘김마다 비서 대화가 하나 열린다. 비서는 넘김 질문과 사유 전문을 자료로 받아 원인을 찾고, Maestro에게 보낼 지시 답안을 쓴다. 그 분석은 Telegram과 콘솔 알림으로 다시 온다. 사람은 그 대화에 "보내" 또는 고칠 내용을 답한다. 보낼 때는 명령 승인 카드에서 실제로 보낼 지시를 그대로 보고 승인한다.

## 0. 결과

사용자 요청(2026-10-23): 대화 60(`T-934 원인이 뭐야?`)을 보고 "채팅방이 에스컬레이트 대응을 할 수 있게 하고싶은데"라고 했다. 이어서 "지금은 알림과 텔레그램으로 오잖아. 그럼 비서가 원인과 답안을 붙여서 텔레그램과 알림으로 다시 왔으면 좋겠어"라고 했다. 아래 네 가지는 추천대로 정했다.

- 넘김마다 새 대화를 연다.
- 원래 🧭/❓ 알림은 지금처럼 바로 보내고, 분석은 뒤따라 보낸다.
- 대상은 사람에게 넘긴 Maestro escalate뿐이다. 한도 도달은 넣지 않는다.
- 모델은 대화 기본값(마지막으로 고른 대화 모델)을 쓴다.

관측(2026-10-23, 대화 60의 run 10831·10841·10852 기록):

- 비서는 넘김 질문의 전문을 읽지 못했다.
  - `theora status`에는 escalate의 첫 줄만 나온다.
  - `theora log`는 run 기록 전체라서 출력이 잘렸다.
  - `theora goal show`는 행동 판정이 막았다(요청 밖 점수 0.57, 기준 0.5).
- `theora task tell …`도 판정이 막았다(요청 밖 0.88). 그 턴의 사용자 글이 질문이었기 때문이다. 판정은 이번 턴 사용자 글과 행동만 보므로, 사람이 앞의 답안을 승인했는지 알 수 없다.
- 대화의 범위가 unrestricted라서 `outside: true` 기본 규칙(`theora status`·`theora usage`)도 맞지 않았다. 그래서 status 같은 읽기도 판정을 거쳤다.
- 넘김에 답하려면 `task tell`을 써야 Maestro에게 닿는다. designer 계약에는 이 절차가 없다.

결과:

- **현재 넘김.** 현재 넘김은 막힌 Task의 **가장 최근 Maestro run 하나**로 정한다. 이 run은 현재 막힘 run 뒤의 것이고, consult run은 제외한다. 아래 세 조건을 모두 만족해야 현재 넘김이다.
  - 그 run이 성공으로 끝났다.
  - 결과가 human escalate다.
  - 그 escalate가 명령 결과나 거부로 소진되지 않았다(지금 `MaestroHandedOver`와 같은 소진 규칙).

  최신 run이 아직 실행 중이거나 다른 결과(reply·answer·retry 등)로 끝났으면 현재 넘김이 없다. 🧭가 최신 Maestro 결과를 보이는 규칙과 같다. 이전 escalate가 있어도 마찬가지다.
  - 넘김의 정체는 그 escalate run id이고, 키는 `handover:<goal>/<task>:<run id>`다.
  - 한도 도달만 있는 막힘, 닫힌 Goal의 Task, 막히지 않은 Task의 escalate는 현재 넘김이 아니다.
  - 받은편지함·Telegram·브리핑이 쓰는 `TaskHandedOver`의 bool 의미("미소진 escalate 또는 한도 도달")는 바꾸지 않는다.
- **대화 열기.** UI 시작 프로젝트에 현재 넘김이 생기면 그 넘김에 대화 하나가 열린다. Telegram 설정 여부와는 관계없다.
  - 대화를 열 때 같은 transaction에서 사건 키 중복 방지 기록(`telegram_messages`)에 `handover:<goal>/<task>:<run>` 행을 message_id 0, chat_id 0으로 남긴다. DESIGN §5는 이 표를 사건 키의 중복 방지 기록으로 정의하고, 보내지 않고 기록만 하는 행은 message_id 0으로 둔다. 이 행이 이 넘김을 이미 처리했다는 기록이다. Telegram 분석 알림의 전송 기록은 따로 `handover-sent:<goal>/<task>:<run>` 키로 남긴다.
  - 기록이 있는 넘김으로는 대화를 다시 열지 않는다. UI를 다시 시작해도, 사람이 그 대화를 지워도 마찬가지다. 대화 삭제는 이 기록을 지우지 않으므로 대화 수명과 넘김 기록이 분리된다.
  - 엔진 run의 events에는 쓰지 않는다. Maestro run의 마지막 event로 한도 도달을 판정하는 `MaestroNotices`가 바뀌지 않게 하기 위해서다.
  - Maestro가 다시 escalate하면 새 run이므로 새 대화가 열린다.
  - 지운 대화의 넘김은 받은편지함 행과 Telegram 분석 알림을 내지 않는다. 그 넘김의 옛 분석 메시지에 답장하면 `이 대화는 삭제되었습니다`라고 답한다.
  - 대화의 모델과 범위는 새 대화와 같다. 모델은 `designInitialModel`이고, 범위는 설정 assistant 기본값(키가 없으면 `DefaultAssistant()`)이다.
- **첫 입력은 엔진 고정 글뿐이다.** 행동 판정은 턴 글을 사용자의 말로 본다. 그래서 첫 입력 글에는 다른 agent가 쓴 글(Task 제목 포함)을 넣지 않는다.
  - 첫 줄은 대화 제목이 되는 `T-<n> 넘김 분석`이다.
  - 둘째 줄은 고정 요청이다. "첨부의 넘김을 분석해 원인과 Maestro에게 보낼 지시 답안을 쓰고, 보내지는 말고 사람의 답을 기다린다."
  - Task 라벨과 제목, `<goal>/<task>`, blocked 사유 전문(needs_input 질문 포함), Maestro escalate 사유 전문, Maestro run id는 첨부 `handover.md`(text/plain)에만 싣는다.
- **오염 시작.** 첫 run은 오염된 채 시작한다(`assistant_taint: handover` note). 그래서 허용 규칙에 맞는 행동도 판정을 거친다. 오염 표시는 지금 규칙대로 그 답이 문맥에 남는 동안 다음 턴으로 이어진다.
- **보내기는 승인 카드로 한다.** 비서 기본 규칙에 `theora task` 접두 명령의 ask 규칙을 `outside` true·false 두 줄로 더한다.
  - `theora task`의 하위 명령(retry·answer·tell·grant·approve)은 모두 Task를 바꾸므로 한 접두로 묶는다. 범위가 sandbox든 unrestricted든 같다.
  - 이 규칙이 맞으면 판정 대신 기존 비서 승인 카드가 뜬다. 콘솔 카드와 Telegram 🔐 메시지 모두, 사람이 실행될 argv를 그대로 보고 승인한다. 승인과 실행 내용이 같은 요청에 묶인다.
  - 오염된 run에서도 ask는 ask로 남는다.
  - 설정에 assistant 키가 이미 있는 운영 설정에는 착륙 뒤 운영자가 같은 두 규칙을 한 번 더한다.
- **비서의 일.** 넘김 대화의 모든 턴에서 비서는 넘김 대응 skill을 따르고 grill은 쓰지 않는다.
  1. 첨부를 읽는다.
  2. 코드·설계·로그로 원인을 확인한다.
  3. 원인과 `theora task tell <goal>/<task> "<지시>"` 답안을 답하고, 보낼지 묻고 끝낸다.
  4. 사람이 보내라고 하면 그 턴에 `run`으로 실행해 승인 카드를 띄우고, 결과를 확인한다. 고치라고 하면 답안을 고쳐 다시 묻는다.
- **Telegram.** 현재 넘김의 첫 턴에 답(또는 오류)이 저장되면 아래 순서의 메시지를 한 번 보낸다.
  - `🧭 T-<n> | <제목> 비서 분석`
  - 답 본문. 4,000자를 넘으면 지금 비서 출력처럼 자르고 콘솔 안내를 붙인다.
  - `이 메시지에 답장하면 이 대화로 이어집니다`

  전송 사건 키는 `handover-sent:<goal>/<task>:<run>`이다. 이 알림은 다른 Telegram 알림과 같은 후보 목록에서 나오므로 연결 직후 seed와 중복 방지 규칙을 그대로 따른다. 넘김이 풀리면 보내지 않는다.
- **Telegram 답장.** 아래 두 메시지에 단 답장은 그 대화에 queue 입력으로 들어간다.
  - 이 비서 분석 메시지
  - 비서 출력 메시지(`assistant-out:<turn>`). Telegram 대화든 넘김 대화든 같다.

  그 입력의 답도 지금 Telegram 입력처럼 다시 온다. ❓ 답장, 승인 답장, 그 밖의 답장의 처리는 그대로다.
- **콘솔 알림.** 현재 넘김의 첫 턴에 답이 있는 동안 받은편지함에 `비서 분석` 행이 하나 보인다.
  - 행 제목은 Task 라벨이고 본문은 답의 앞 두 줄이다. 행을 누르면 `/design/<chat>`으로 간다.
  - 넘김이 풀리면 행이 빠진다. 사건 키는 `handover:<goal>/<task>:<run>`이다.

확인 방법:

- 리뷰 전 필수(엔진 gate가 후보에서 돌리는 affected 테스트 안의 계약 테스트):
  - store의 넘김 계산: `MaestroHandedOver`를 검사하는 store `RunApproval` 계약 표에 행을 더한다.
    - 현재 escalate run id가 나오는 경우: needs_input escalate, needs_input이 아닌 escalate, 재escalate(새 run id), escalate 뒤의 consult run.
    - 0이 나오는 경우: 이전 질문의 escalate 뒤 한도 도달(`telegramWaitsOlderEscalate`와 같은 상태), 한도 도달만 있음, 명령 결과·거부로 소진된 escalate.
    - 0이 나오는 경우(escalate 뒤 새 Maestro run): escalate H1 뒤 H2가 실행 중일 때, H2가 reply로 끝났을 때.
    - 같은 표에서 `MaestroHandedOver`의 bool은 지금과 같다.
  - `TestHandoverChat`(cmd/theora):
    - 현재 넘김이 있는 store에서 감시 한 번을 돌리면 대화가 하나 생긴다. 첫 턴의 글은 위 고정 두 줄이고 Task 제목은 들어 있지 않다. `handover.md`에는 질문·사유 전문이 있다. 모델·범위는 기본값이고, request id는 `handover:<goal>/<task>:<run>`이다.
    - 다시 돌리거나 새 store 연결로 돌려도 대화가 늘지 않는다. 그 넘김의 `handover:` 기록 행이 하나 있고, Maestro run의 events는 늘지 않는다.
    - 그 대화를 지운 뒤 다시 돌려도 대화가 생기지 않는다.
    - 감시가 현재 넘김을 읽은 뒤 생성 전에 그 넘김이 풀리면(새 Maestro run, answer 뒤 새 막힘과 한도 도달) 대화·턴·기록 행이 생기지 않고, `MaestroNotices`의 한도 표시는 그대로다.
    - 재escalate는 대화를 하나 더 만든다. 현재 넘김이 아닌 경우는 대화를 만들지 않는다.
    - Telegram이 설정되지 않아도 대화가 생긴다.
  - engine `AssistantTurn` 계약 표(오염 행): request id가 `handover:`인 턴의 run은 `assistant_taint: handover` note와 함께 시작한다. 그 run에서는 허용 규칙(`theora status`)에 맞는 `run`도 판정을 거친다. 그 판정의 사용자 글은 턴 글뿐이며 첨부 본문은 들어가지 않는다. 같은 run의 `theora task tell` 실행은 판정 없이 승인 카드가 된다.
  - config 기본값 검사(core/config 계약 테스트): `DefaultAssistant()` 규칙에 `theora task` ask 두 줄이 있고, DESIGN §11.5 JSON 블록과 같다.
  - `TestHandoverNotice`(cmd/theora):
    - 현재 넘김의 첫 턴 답이 저장되면 Telegram 가짜 서버로 위 형식의 메시지가 한 번만 간다. 넘김이 풀린 뒤나 연결 전에 답한 분석은 연결 seed로 기록만 하고 보내지 않는다.
    - 분석 메시지와 비서 출력 메시지에 단 답장은 그 대화의 queue 입력이 되고, 그 답이 Telegram으로 간다.
    - ❓ 답장은 지금처럼 Task 답변이 된다.
    - 받은편지함에는 현재 넘김이고 그 대화가 있을 때만 `handover` 행(chat·key·Task 라벨·답 앞부분)이 있다.
    - 대화를 지운 넘김은 알림과 행을 내지 않는다. 그 넘김의 분석 메시지에 답장하면 삭제 안내가 오고 입력은 생기지 않는다.
  - 콘솔 화면 테스트(`console_route_inbox_test.mjs`, `TestConsoleNavigation`이 실행): `handover` 행을 누르면 `/design/<chat>`으로 간다.
- 착륙 뒤 운영 관찰(운영자):
  1. 콘솔 설정에서 비서 규칙에 `theora task` ask 두 줄(outside true·false)을 더한다.
  2. 실제 넘김 하나에서 아래를 확인하고 `.theora/evidence/handover-analysis/`에 남긴다.
     - 🧭 다음에 비서 분석이 Telegram으로 오고, 콘솔 알림 행에서 대화가 열린다.
     - "보내" 답장 뒤 🔐 승인 카드에 그 지시 argv가 보인다.
     - 승인하면 Maestro가 그 지시로 깨어난다.

## 1. 부족한 것

1. "현재 넘김"과 그 escalate run을 돌려주는 계산이 없다.
   - `MaestroHandedOver`는 현재 막힘 뒤에 미소진 escalate가 하나라도 있는지와 한도 도달을 SQL 하나에서 bool로 합친다. 최신 Maestro run이 무엇인지는 보지 않는다.
   - Telegram은 `MaestroNotices`의 최신 결과와 `telegramQuestionCurrent`의 실행 중 검사를 따로 조합한다(`telegramTaskNotices`·`telegramCurrentMaestro`).
   - 넘김을 처리했다는 기록도 없다. 대화 행은 `DeleteDesignChat`으로 지워진다.
2. 넘김이 생겨도 대화가 열리지 않는다. UI의 알림 감시(`telegramBot.watch` → `notify`)는 Telegram 전송만 하며, Telegram이 설정되지 않으면 아무것도 하지 않는다.
3. 비서가 넘김 전문을 받을 길이 없다. 대화 문맥의 `# Goals` 줄에는 Task 상태만 있다. `status`는 escalate의 첫 줄만 보인다(`maestroOutput`/`statusNotices`).
4. 넘김 글을 사용자 요청과 떼어 둘 장치가 없다. 행동 판정의 사용자 글은 턴 글 전체다(`assistantRequest`). 오염 시작 사유는 checkpoint와 문맥 안의 오염 run뿐이다(`assistantStartTaint`).
5. 사람의 승인과 실행할 지시를 묶는 경로가 없다. 규칙 없는 `run`은 판정으로 가고, 판정은 앞의 답안을 모른다. 기본 규칙(`DefaultAssistant`)은 `outside: true` 읽기 두 줄뿐이라 unrestricted 대화에서는 맞지 않는다.
6. designer 계약(`roles/designer/agent.md`)은 새 대화를 grill로 시작하게 하고, 넘김 대응 절차가 없다.
7. Telegram에 넘김 분석 알림이 없다. 비서 출력은 Telegram 대화에서 Telegram으로 받은 입력의 답만 보낸다(`AssistantTelegramTurns`).
8. 비서 출력에 단 답장은 대화로 가지 않고 브리핑이 된다(`assistantRequest`는 답장을 받지 않고, `messageText`의 default가 `briefRequest`다).
9. 받은편지함에 대화로 가는 넘김 분석 행이 없다(`consoleActionInbox`, `24-inbox.js`는 `design_ready` 행만 대화로 보낸다).
10. DESIGN이 위 동작을 적지 않는다.
    - §12.4·§19.1: 현재 넘김
    - §11.5: 기본 규칙
    - §12.6: 오염 사유, 넘김 대응
    - §20: 대화를 여는 주체
    - §19.2·§19.4·§19.5: 받은편지함 행, Telegram 표, 수신 분기

## 2. 설계

- **넘김 계산은 한 곳이다.** store에 `MaestroHandover(ctx, blocking) (run int64, err)`를 둔다.
  - 현재 막힘 run 뒤의 최신 비-consult Maestro run을 고른다. 그 run이 성공, human escalate, 미소진이면 그 id를, 아니면 0을 돌려준다.
  - 소진 조건은 `MaestroHandedOver`의 SQL 조각을 함께 쓴다(같은 파일의 한 상수나 함수). 두 판정이 따로 복제되지 않는다.
  - `MaestroHandedOver`/`TaskHandedOver`의 bool 의미와 호출자는 바꾸지 않는다.
  - engine에 `TaskHandover(ctx, s, task) (run int64, err)`를 둔다. blocked이고 `closed: ` 사유가 아닌 Task에서만 위 값을 돌려준다.
  - 넘김 대화, Telegram 분석 알림, 받은편지함 행은 모두 이 run으로 현재 넘김을 정한다. `MaestroNotices`로 따로 조합하지 않는다.
- **넘김 기록은 사건 키 기록이다.** 넘김을 처리했다는 기록은 `telegram_messages`의 `handover:` 행이다(§5의 중복 방지 기록, 기록만이면 message_id 0). 대화·턴 행은 사람이 지울 수 있으므로 사건 이력으로 쓰지 않는다. 엔진 run의 events에도 쓰지 않는다.
  - 대화 위치는 request id가 그 키인 턴으로 찾는다. 기록은 있는데 턴이 없으면 지워진 넘김이다.
  - Telegram 전송 키는 `handover-sent:`로 따로 둔다. 같은 키를 쓰면 대화 기록이 전송을 막기 때문이다.
- **여는 곳은 UI 감시 루프다.** `watch`의 매 검사(신호·60초)에서 Telegram 설정과 무관하게 먼저 넘김 대화를 연 뒤 `notify`를 부른다.
  - 대화를 여는 일은 UI 인스턴스 몫이다(§11.5·§20). 모델 초기값(`designInitialModel`)도 UI 쪽에 있다.
  - 넘김 대화는 UI 시작 프로젝트에만 연다. Telegram 연결 프로젝트와 같다.
  - 기본 범위 조회부터 입력 수용까지는 Telegram 대화처럼 `chatMu` 안에서 한다.
  - 대화를 연 뒤에는 연결 프로젝트를 깨우고 신호를 낸다.
- **store는 한 transaction으로 연다.** `AddHandoverChat(ctx, task, run, key, text, attachment, model, mode, folders, at)` 하나가 writer transaction 하나에서 처리한다.
  - 같은 transaction 안에서 그 run이 아직 그 Task의 현재 넘김인지 `MaestroHandover`로 다시 확인한다. 감시가 읽은 뒤 넘김이 풀렸거나 새 막힘이 생겼으면 아무것도 만들지 않는다. 현재성 확인과 생성이 한 writer 잠금 안에 있으므로, 이미 끝난 넘김에 대화가 생기지 않는다.
  - `handover:` 기록 행이 있으면 아무것도 만들지 않는다.
  - 둘 다 아니면 대화(kind 빈 값, 제목은 첫 줄), queue 턴(request id = 그 키, 첨부, `accepts_choices` 거짓), 기록 행을 함께 만든다.
  - 새 표·열·kind는 없다. request id의 `handover:` 접두는 오염 시작 판정에 쓴다.
  - Telegram은 결정 카드를 답할 수 없으므로 평문 질문을 쓴다.
- **오염 시작.** `assistantStartTaint`에 사유 하나를 더한다. 현재 턴의 request id가 `handover:`로 시작하면 오염된 채 시작하고 note를 남긴다. 다음 턴은 기존 `AssistantTaintedRuns`로 이어받는다.
- **승인 카드.** `DefaultAssistant()`와 DESIGN §11.5 블록에 `{"kind":"run","target":["theora","task"],"outside":true|false,"action":"ask"}` 두 줄을 더한다. 판정·Decide·카드 코드는 바꾸지 않는다. 승인은 기존 비서 승인(`DecideAssistantAsk`, 콘솔 카드, Telegram `assistant-ask`)이 실행 argv에 묶는다.
- **designer.** `roles/designer/skills/handover.md`에 위 순서를 둔다. `agent.md`의 대화 시작 규칙에 한 줄을 더한다: 첫 턴이 `T-<n> 넘김 분석`이고 `handover.md`가 첨부된 대화는 모든 턴에서 grill 대신 handover skill을 따른다.
- **Telegram 후보.** `telegramCandidates`가 현재 넘김마다 그 대화의 첫 턴 답을 `handover-sent:` 알림으로 낸다. 연결 seed가 같은 후보 목록을 쓰므로 연결 전 분석은 seed로 기록된다.
  - `AssistantTelegramTurns`는 Telegram 대화 조건을 빼고 `assistant-in:` 기록이 있는 모든 대화의 답한 턴을 낸다. `assistant-in:`은 연결 뒤 Telegram 입력에만 생기므로 seed 문제가 없다.
- **Telegram 답장.** 수신 분기에서 승인 답장 다음, ❓ 답장 앞에 검사를 하나 둔다. 답장 대상 기록의 키가 `handover-sent:`이면 request id가 그 넘김 키인 턴의 대화로(턴이 없으면 삭제 안내), `assistant-out:<turn>`이면 그 턴의 대화로 `AcceptAssistantTelegram`을 부른다(대상 대화 id를 받도록 넓힌다). 그래서 `assistant-in:` 기록과 출력 규칙을 그대로 쓴다. 새 입력은 지금처럼 그 대화의 `queue_paused`를 푼다. `/help` 문구도 고친다.
- **받은편지함.** `consoleActionInbox`가 현재 넘김마다 그 넘김 키의 턴이 있으면 그 첫 턴 답으로 `{kind:"handover", chat, goal, task, key, title, text, at}` 행을 낸다. `24-inbox.js`는 `handover`를 `비서 분석` 종류로 보이고, `design_ready`처럼 `data-action="design-open"` 버튼으로 그린다. 등록 버튼은 없다.

## 3. 하지 않는 것

- 비서가 승인 카드 없이 Task 명령을 실행하는 길은 두지 않는다. 판정을 건너뛰는 예외나 대화별 규칙도 두지 않는다.
- Maestro 한도 도달, Maestro를 거치지 않은 막힘, 막히지 않은 Task의 escalate(진행 중 Task에 대한 tell 답 등), 명령 승인 카드는 분석하지 않는다.
- UI 시작 프로젝트가 아닌 프로젝트의 넘김에는 대화를 열지 않는다. Telegram 연결과 같은 범위다.
- 원래 🧭/❓ 알림과 그 문구·키, `TaskHandedOver`의 의미는 바꾸지 않는다.
- 넘김 전문을 보여 주는 새 CLI 명령이나 `goal show` 허용 규칙은 더하지 않는다. 전문은 첨부로 간다.
- 운영 설정의 규칙을 자동으로 고치지 않는다. 착륙 뒤 운영자가 한 번 더한다.

## 4. Task

### handover-chat

부족한 것 1–6과 10의 §11.5·§12.4·§12.6·§19.1·§20. 현재 넘김 계산, 넘김마다 대화 열기, 오염 시작, `theora task` 승인 규칙, designer 넘김 대응. 변경 허용 경로:

- `core/store/maestro_status.go`
- `core/store/contract_run_approval_test.go`
- `core/engine/maestro.go`
- `core/store/assistant.go`
- `core/engine/assistant.go`
- `core/engine/contract_assistant_test.go`
- `core/engine/contracts_test.go`
- `core/config/assistant.go`
- `core/config/contracts_test.go`
- `cmd/theora/handover_chat.go`(새 파일: 감시 단계)
- `cmd/theora/handover_chat_contract_test.go`(새 파일)
- `cmd/theora/telegram_notices.go`(`watch`에서 감시 단계 호출)
- `roles/designer/agent.md`
- `roles/designer/skills/handover.md`(새 파일)
- `docs/core/design/11-config.md`
- `docs/core/design/12-roles.md`
- `docs/core/design/19-notify.md`(§19.1만)
- `docs/core/design/20-design-chat.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §3, §11.5, §12.4·§12.6, §19.1, §20.1·§20.3. 완료 조건: §0 확인 방법의 store 넘김 계산 표, `TestHandoverChat`, engine `AssistantTurn` 오염 행, config 기본값 검사가 통과한다. 전체 검사는 gate가 한다.

### handover-notice

부족한 것 7·8·9와 10의 §19.2·§19.4·§19.5. 넘김 분석을 Telegram과 받은편지함으로 보내고, 분석·비서 출력에 단 답장을 그 대화로 잇는다. `handover-chat` 뒤. 변경 허용 경로:

- `cmd/theora/telegram_notices.go`
- `cmd/theora/telegram_assistant.go`
- `cmd/theora/telegram_poll.go`
- `cmd/theora/handover_notice_contract_test.go`(새 파일)
- `cmd/theora/console_inbox.go`
- `cmd/theora/console/console.js.d/24-inbox.js`
- `cmd/theora/console_route_inbox_test.mjs`
- `core/store/assistant.go`
- `core/store/telegram.go`
- `docs/core/design/19-notify.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §3, §19.1·§19.2·§19.3·§19.4·§19.5, §20.1. 완료 조건: §0 확인 방법의 `TestHandoverNotice`와 콘솔 화면 테스트가 통과한다. 전체 검사는 gate가 한다.
