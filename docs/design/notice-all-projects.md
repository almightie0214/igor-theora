# 다른 프로젝트 넘김에도 대화와 알림을 연다 (notice-all-projects)

등록된 어느 프로젝트에서든 사람 넘김이 생기면 그 프로젝트 DB에 넘김 분석 대화가 열리고 Telegram 알림이 가며, 알림에 단 답장은 그 프로젝트로 간다. DB commit이 온 프로젝트만 검사하므로 사건 하나의 비용은 프로젝트 수와 무관하다.

## 0. 결과

사용자 요청(2026-10-25): board-game의 BG-5 T-5가 escalate됐는데 대화가 열리지 않은 화면을 보고 "theora로 진행하는 다른 프로젝트는 escalate 됐을 때 채팅이 자동으로 안열리는건가?" 이어서 "DB를 하나로 놓고 중앙관리 하는게 낫지 않겠어?", "프로젝트가 얼마나 많아질 줄 알고?"를 거쳐 "변경 신호가 온 프로젝트 DB만 검사해 넘김 대화·알림을 여는 Goal 초안을 써줘".

결정:

- 프로젝트별 DB(`<project>/.theora/data/core.sqlite3`)는 그대로 둔다. 비용은 DB 개수가 아니라 바뀐 것이 없는 DB를 다시 훑는 데서 나오므로, 바뀐 프로젝트만 검사한다. DB를 하나로 합치면 쓰기 잠금 하나를 모든 프로젝트가 나눠 쓰고 모든 표에 프로젝트 열과 자료 이전이 필요하다.
- 검사 계기는 실제 DB commit이 온 프로젝트 하나다(§2). 콘솔 화면용 신호는 엔진 홈 DB 변경을 모든 프로젝트 이름으로 퍼뜨리므로 쓰지 않는다. commit 통지는 프로세스 사이에서 유실될 수 있으므로, 60초마다 프로젝트마다 DB 변경 번호(`PRAGMA data_version`) 하나를 읽는 안전망을 둔다. 이 안전망만 프로젝트 수에 비례한다. 번호 읽기는 한 번에 약 2.4µs다(2026-10-25, board-game DB, Python sqlite3로 10,000회 평균). 프로젝트 1,000개면 1분에 약 2.4ms이고 후보 계산은 하지 않는다. 사용자에게 이 선택을 보고한다.

결과:

- **넘김 대화.** 등록 프로젝트 B의 Task에 현재 사람 넘김(`engine.TaskHandover`)이 생기면 B DB에 넘김 분석 대화가 열린다. 대화는 콘솔의 B 대화 목록과 B 받은편지함에 보이고 엔진이 B 대화로 처리한다. 기본 모델·범위·사건 기록 규칙은 지금 시작 프로젝트에 쓰는 것과 같다(§20.1).
- **알림.** 같은 검사가 B의 Telegram 후보(❓·⛔·🧭·🔧·✅·⚠️ issue·비서 분석·비서 출력·🔐 비서 승인·⚠ 주입 감지)를 보내고 전송 기록을 B DB에 남긴다. Task가 든 알림의 Task 라벨은 `T-<n> | <제목> · <프로젝트 이름>`이다. Task 번호는 프로젝트마다 따로 매겨지기 때문이다.
- **답장.** ❓·🔧·🔐·비서 분석·비서 출력 메시지에 단 답장은 그 메시지를 기록한 프로젝트 DB에서 원래 요청을 찾아 그 프로젝트 store에 기록하고 엔진을 깨운다. "항상" 규칙은 지금처럼 공유 설정에 저장한다.
- **검사 비용.** DB commit 하나는 그 프로젝트 하나의 변경 번호를 읽고, 번호가 바뀌었으면 그 프로젝트의 후보를 계산한다. 60초 안전망은 모든 프로젝트의 번호만 읽고, 바뀐 프로젝트와 직전 검사가 실패한 프로젝트만 계산한다. 엔진 재시작·정지 알림과 브리핑 같은 홈 알림은 홈에서 본다.
- **연결.** Telegram을 새로 연결하면 모든 프로젝트를 한 번 다시 검사한다. 그래서 연결 전에 생긴 답이 필요한 ❓·🔧·🔐는 DB가 바뀌지 않아도 간다.
- **묵은 이력.** 연결(bind) 때 홈 엔진 알림과 모든 등록 프로젝트를 seed하고, 새 프로젝트는 등록 잠금 안에서 seed한다. 그래서 지난 ✅·⛔·엔진 알림·비서 출력·주입 감지는 기록만 남는다.

확인 방법:

- 리뷰 전 필수: `reply-project`의 `TestTelegramConversation` 행 `TelegramReplyFindsProject`, `notice-seed`의 `TestTelegramNotices` 행 `TelegramSeedsEveryProject`와 `TestProjectAdd` 행, `notice-project`의 `TestTelegramNotices` 행 `TelegramNoticesByProject`와 `TestHandoverChat`의 다른 프로젝트 행. 각 Task 단락에 적는다. 명령 `go test ./cmd/theora -run 'TestTelegramNotices|TestTelegramConversation|TestHandoverChat|TestProjectAdd' -count=1`은 등록 전 현재 main에서 exit 0이었다. 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰(운영 세션, 사용자가 UI를 새 판본으로 다시 띄운 뒤, 실제 콘솔·Telegram): board-game에 현재 사람 넘김이 있으면 board-game 대화 목록에 `T-<n> 넘김 분석` 대화가 생기고, Telegram ❓ 또는 🧭가 `· board-game`을 달고 온다. 그 ❓에 답장하면 board-game Task에 답이 기록된다. igor-theora 알림이 한 번씩만 오는지도 함께 본다. 증거는 `.theora/evidence/notice-all-projects/`에 화면 캡처와 두 DB의 `telegram_messages` 행으로 남긴다.
- 착륙 때 한 번 생기는 일(관측 2026-10-25): board-game DB는 `telegram_messages` 0행이고 Task는 blocked 5·pending 3, done Goal은 없다. 첫 검사에서 그중 사람에게 넘겨진 현재 막힘만 ❓·⛔·🧭로 간다. 지난 이력은 없다. 별도 이전 절차를 두지 않는다.

## 1. 부족한 것

1-1. **검사가 시작 프로젝트 DB 하나만 읽는다.** `serveConsoleControl`이 UI 시작 프로젝트 store 하나를 `telegramBot.watch`에 넘기고, `checkNotices`→`openHandoverChats`·`notify`가 그 store의 Goal·Task만 본다. DESIGN §19.2는 "Telegram은 연결된 프로젝트만 다룬다"고 적는다. 다른 등록 프로젝트의 넘김에는 대화도 Telegram도 없다. 관측(2026-10-25 화면): board-game BG-5 T-5가 `needs_input` 막힘이고 Maestro escalate(human)가 기록됐지만 대화가 열리지 않았다.

1-2. **무엇이 바뀌었는지 모른다.** `watch`는 전역 신호(`consoleSignals.subscribe`)와 60초 ticker로 깨어나 매번 전체 후보를 다시 만든다. 프로젝트별 신호(`subscribeChanges`)로 바꾸는 것도 답이 아니다. `consoleProjectSources`는 부를 때마다 등록 프로젝트 DB를 하나씩 읽기 전용으로 열어 검사하므로, 신호마다 부르면 그것만으로 모든 DB를 연다. `changeHub.receive`는 엔진 홈(`engineRoot`) DB의 변경(`quotas` 등)과 `consoleSignals.engineChanged`의 `run.state`를 모든 등록 프로젝트 경로로 복제한다. 다른 프로세스의 commit은 `sendChange`가 200ms 제한으로 보내며 실패를 버리고, store의 `changes`는 callback 전에 pending을 비운다. 그래서 신호로는 어느 DB가 실제로 바뀌었는지 알 수 없고 유실도 막을 수 없다. 재사용할 것: store commit은 `changeHub.commit`(같은 프로세스)과 `openChangeHub` 처리 함수(다른 프로세스)로 실제 DB 경로와 함께 들어온다. store는 연결 하나(`SetMaxOpenConns(1)`, idle 1)를 유지하므로 SQLite `PRAGMA data_version`이 그 연결 밖의 commit마다 달라진다. 등록 목록만 읽는 `projectRegistryRead`가 있다.

1-3. **검사마다 store를 열면 그 자체가 쓰기가 된다.** `store.Open`은 schema 보충(`addRunModelColumn`의 run model 채우기 등)으로 열 때마다 UPDATE할 수 있다. 다른 프로젝트 store를 검사마다 `consoleTargetOpen`으로 열고 닫으면 열기가 변경을 만들고, 그 변경이 다시 검사를 부른다.

1-4. **넘김 대화가 시작 프로젝트 경로에 묶여 있다.** `openHandoverChat`은 설정(`config.Load(projectConfigPath(b.project))`)·모델(`designInitialModel(b.project)`)·깨우기(`connectProjectWake(b.project, …)`)에 `b.project`를 쓴다.

1-5. **프로젝트 하나에 속하지 않는 후보가 섞여 있다.** `telegramCandidates`가 `telegramSystemNotices`(엔진 하나의 재시작·정상화·정지)를 함께 내고, `notify`가 `sendBriefings`(Telegram 일반 글로 홈에 저장된 요청, 10분 시간 초과)를 함께 보낸다. 그대로 프로젝트마다 돌리면 같은 엔진 알림이 store마다 따로 기록돼 프로젝트 수만큼 간다.

1-6. **seed 범위가 보내는 범위와 다르고 시작 프로젝트에만 있다.** `/telegram/bind`는 홈 store만 `seed`한다. `seed`는 `telegramCandidates`(홈 엔진 알림 포함)만 읽는데 `notify`는 `telegramAssistantNotices`(비서 출력·승인·`AssistantBlockedEvents`의 지난 감지)를 더 보낸다. 그래서 지금도 연결 직후 지난 주입 감지·비서 출력이 나갈 수 있다. 비서 출력 후보는 `AssistantTelegramTurns(chat)`가 연결 chat의 `assistant-in:` 기록으로 고르므로, 지금 목록 그대로는 seed 범위가 연결 상태에 따라 달라진다. 다른 프로젝트 store에는 seed가 없어, 나중에 이력 있는 프로젝트를 등록하면 지난 ✅·⛔가 한꺼번에 나간다. `projectAddWithGit`은 첫 중복 검사 뒤 `projectInstall`(→`projectDatabase`)을 하고, 목록 잠금(`projectRegistryUpdate`) 안에서 중복을 다시 검사한 뒤 목록에 쓴다. `projectPathMove`도 `projectInstall` 뒤 별도의 `projectRegistryUpdate`로 등록 경로를 새 DB로 바꾼다. 새 DB가 감시 대상이 되는 경계는 두 명령 모두 이 잠금 안의 목록 쓰기다.

1-7. **답장이 홈 store에서만 원래 요청을 찾는다.** `messageText`→`runReply`(`assistantReply`의 `TelegramAssistantAsk`, `TelegramRunRequest`)·`assistantChatReply`(`TelegramAssistantChat`)·`briefRequest`→`answer`(`TelegramQuestion`)가 홈 store를 쓰고, 기록 뒤 깨우기는 `b.project`로 한다. 다른 프로젝트 store에 기록된 알림에 답장하면 찾지 못해 홈 브리핑으로 빠진다. `assistantRecordDecision`의 "항상" 규칙은 인자 없는 `settingsPath()`(공유 설정)에 저장하고, `caseTelegramAssistantSharedSettings`가 이를 지킨다.

1-8. **Task 라벨이 프로젝트를 말하지 않는다.** `telegramTaskNotice`(❓·⛔)·`telegramRunRequests`(🔧)·`telegramMaestroNotices`(🧭 `<goal>/<task>`)·`telegramHandoverNotice`(🧭 비서 분석)의 머리가 `T-<n> | <제목>` 또는 Goal/Task slug다. Task 번호는 프로젝트마다 따로라 igor-theora T-5와 board-game T-5를 구별할 수 없다. ✅와 ⚠️ issue는 이미 프로젝트별 Goal 접두를 쓴다. 다만 `telegramCandidates`가 부르는 `goalNumbers(project)`(seq.go)는 매번 등록 파일 전체를 읽고 모든 항목에 `sameProjectPath`(경로 정규화·파일 조회)를 한다. 프로젝트마다 부르면 사건 하나의 처리가 프로젝트 수에 비례한다.

1-9. **계약 문서와 기존 테스트가 시작 프로젝트를 전제한다.** DESIGN §19.1 둘째 문단 끝("UI 감시는 … 시작 프로젝트의 현재 넘김 대화를 연다"), §19.2("Telegram은 연결된 프로젝트만 다룬다"), §19.4(60초 검사, bind seed, Task 라벨, Goal 접두의 "연결 프로젝트 경로"), §19.5(답장 조회·깨우기 대상), §20.1 첫 문장("UI 시작 프로젝트에"), §10의 project add 등록 단계, §5.2(커밋 알림), TESTS.md의 HandoverChat·TelegramNotices·TelegramConversation·ProjectAdd 문장. 기존 테스트 중 `telegram_handover_contract_test.go`의 `telegramCheckQuestion`·`telegramRunningTellEscalate` 등은 라벨 전문을 단언한다.

## 2. 바뀐 프로젝트 판정

**commit 입구.** store commit 통지가 UI에 닿는 입구는 두 곳이다. 같은 프로세스의 `changeHub.commit`과 다른 프로세스 통지를 받는 `openChangeHub`의 처리 함수다. 다른 프로세스 입구로는 store commit 말고도 엔진·부모·자식의 상태 파일 신호(`runDeps`의 `StateChanged`, `writeChildState`, `writeParentState`가 보내는 `run.state`)가 들어온다. 이 두 입구에서 경로가 감시 대상이고 목록 변경(`projects`)이 아니면, 표 이름을 가리지 않고 그 경로를 알림 감시에 넘긴다(`consoleSignals`의 경로 집합과 깨우기 하나). 경로 하나에 드는 비용은 그 store의 변경 번호 읽기 하나다. `run.state`처럼 DB가 바뀌지 않은 신호는 번호가 같아 거기서 끝난다. 화면 갱신용 `receive`의 엔진 홈 복제와 `engineChanged`·`change`의 합성 신호는 이 입구를 지나지 않으므로 넘기지 않는다. 엔진 홈(`engineRoot`)은 등록 프로젝트가 아니므로 그 경로도 넘기지 않는다.

**store.** store에 `DataVersion(ctx)`(PRAGMA data_version)를 더한다. store는 연결 하나를 유지하므로(`SetMaxOpenConns(1)`, idle 1) 이 값은 그 연결 밖(다른 연결·프로세스)의 commit마다 달라진다. 알림 감시는 감시 대상마다 쓰기 store 하나를 연다. 감시 대상은 UI 시작 프로젝트와 등록 프로젝트를 경로로 합친 것이다(`consoleProjectSources`와 같은 합치기 규칙). 시작 프로젝트는 등록되지 않았거나 등록 파일이 없거나 깨져도 늘 들어가며, 이 경우 접두 `G`에 이름 접미가 없다. 지금 시작 프로젝트에 하던 검사가 그대로 이어진다. 목록은 등록 파일만 읽는 `projectRegistryRead`로 정하고, DB를 열어 보는 `consoleProjectSources`는 쓰지 않는다. 읽는 때는 시작, 홈의 `projects` 변경 구독(`subscribeChanges`), 그리고 60초 안전망이다. 안전망은 등록 파일의 수정 시각·크기를 보고 지난번과 다를 때만 다시 읽는다. 그래서 등록·제거 신호가 유실돼도 1분 안에 store 집합이 등록 파일과 같아진다. 다시 읽을 때 새 경로의 store를 열고 빠진 경로의 store를 닫는다. 각 프로젝트의 등록 이름·접두는 이때 잡아 둔다. 열지 못한 프로젝트는 실패로 남겨 60초마다 다시 연다. 감시의 store는 UI의 store(`s`)와 연결을 나누지 않으므로 콘솔이 홈 store로 쓴 것도 다른 연결의 commit으로 보인다. 열 때의 schema 보충은 등록 기간에 한 번이다(1-3).

**검사 여부.** 프로젝트마다 "검사를 마친 변경 번호와 Telegram 세션"을 기억한다. 프로젝트를 검사하는 경우는 다음뿐이다.

- 처음 연 store
- commit 입구로 경로가 오고, 그 store의 번호가 기억한 값과 다를 때
- 60초 안전망에서 번호가 다를 때(안전망은 열린 store마다 번호 하나를 읽는다)
- 직전 검사가 실패했을 때
- 기억한 세션이 지금 세션과 다를 때(연결·토큰 변경·해제 뒤의 첫 깨어남)

번호는 검사 전에 읽어 두므로 검사 중 생긴 변경은 다음에 다시 잡힌다. 감시 자신의 쓰기는 자기 연결이라 번호를 바꾸지 않으므로 검사가 검사를 부르지 않는다. 연결이 오류로 바뀌면 그 오류로 실패가 남아 다음에 다시 검사한다.

검사 중 store 조회·대화 생성·전송 기록 중 하나라도 오류이거나, 전송이 세션 변경·API 실패로 멈추면 그 프로젝트는 실패로 남는다. Telegram이 설정되지 않은 것은 실패가 아니며 그 검사의 세션은 "없음"으로 기억한다. 그래서 나중에 연결하면 세션이 달라져 다시 검사한다. 넘김 대화는 Telegram과 무관하게 연다(§20.1 그대로). 60초 ticker는 `consoleSignals.watchTicks`처럼 주입받는다.

## 3. 프로젝트 검사

### 3.1 넘김 대화

`openHandoverChats`가 그 프로젝트 store의 열린 Goal을 보고, `openHandoverChat`이 그 프로젝트 경로로 설정 assistant 기본값·`designInitialModel`·`connectProjectWake`를 쓴다. 생성은 지금처럼 UI의 대화 범위 잠금(`chatMu`) 안에서 `AddHandoverChat`으로 한다. 기본값은 설정을 읽어 정하므로 라벨 합집합을 새로 넓히지 않는다.

### 3.2 프로젝트 알림

후보 목록은 함수 하나(`telegramProjectCandidates`)가 만든다. 지금의 Task·Goal·Maestro·명령 요청·비서 분석 후보에 비서 후보(`telegramAssistantNotices`: 출력·승인·주입 감지)를 합친 것이다. `notify`와 `seed`가 같은 목록을 쓴다. Goal 접두와 Task 라벨의 이름은 목록을 읽을 때 잡아 둔 그 프로젝트의 등록 접두·이름이다. 후보 생성은 등록 파일을 읽지 않는다. 지금의 `goalNumbers(project)`는 부를 때마다 등록 파일을 읽고 모든 항목과 경로를 비교하므로, 알림 검사에서는 쓰지 않는다. 한 사건의 처리에서 다른 프로젝트를 조회하지 않는다. 전송 잠금·세션 확인·사건 키 중복 방지·`handover-sent` 송신 직전 재확인은 그대로다.

### 3.3 홈 알림

엔진 하나의 알림(`telegramSystemNotices`: 재시작·정상화·정지)과 브리핑(`sendBriefings`)은 홈 store로만 본다. 홈의 `run.state` 구독(`subscribeChanges(home, ["run.state"])`)과 60초 ticker 때 본다. 둘 다 프로젝트 DB 변경이 아니라 엔진 상태 파일과 시간으로 생기므로 변경 번호로 거르지 않는다. 비용은 상태 파일 하나와 미전송 브리핑 조회 하나다.

## 4. seed

전송 목록은 둘이다. 프로젝트 목록(§3.2 `telegramProjectCandidates`)과 홈 엔진 목록(§3.3 `telegramSystemNotices`)이다. `seed`는 넘겨받은 목록에서 지금 답이 필요한 `input:`·`request:`·`assistant-ask:`를 뺀 것을 message_id 0으로 기록한다. 보내는 목록과 seed하는 목록은 같은 함수에서 나온다. 사건 키는 chat과 무관하다(§5.5: chat을 바꿔도 행은 유지). seed의 목록도 chat과 무관하게 만든다. 전송할 때 비서 출력은 그 chat의 Telegram 입력(`assistant-in:` 기록) 턴만 고르지만(`AssistantTelegramTurns(chat)`), seed는 어느 chat의 입력이든 Telegram 입력이 있는 완료 턴을 모두 기록한다. 그래서 seed 결과는 연결 상태와 무관하고, 등록 seed와 bind가 서로 다른 프로세스에서 어떤 순서로 겹쳐도 빠지는 후보가 없다. bind가 읽은 목록에 없던 새 프로젝트는 이미 등록 잠금 안에서 같은 범위로 seed됐다. 목록에 있던 프로젝트는 bind가 다시 seed하며, 같은 키는 `ON CONFLICT DO NOTHING`으로 한 번만 기록된다. seed하는 때는 이력의 경계가 정확한 두 순간뿐이다.

- **연결.** `/telegram/bind`는 지금처럼 설정을 저장하기 전에 seed한다. 홈 store에는 홈 엔진 목록과 홈 프로젝트 목록을, 시작 프로젝트가 아닌 등록 프로젝트 store는 열어서 각 프로젝트 목록을 seed한다. 하나라도 실패하면 지금처럼 500이고 연결을 저장하지 않으며, 다시 bind하면 같은 seed를 처음부터 한다. 저장 뒤에는 세션이 바뀌므로 §2대로 모든 프로젝트를 한 번 검사해 현재 ❓·🔧·🔐를 보낸다.
- **등록 목록에 새 DB 경로가 들어갈 때.** add와 `project path`(경로 변경)는 모두 `projectRegistryUpdate`의 잠금 안에서 바꾼 목록을 쓴다. 그 함수가 `change`(각 명령의 중복·사용 중 재검사 포함)와 접두 배정을 마친 뒤 목록을 쓰기 전에, 바뀌기 전 목록에 없던 경로마다 그 DB를 열어 프로젝트 목록을 seed한다. 재검사에서 거부된 변경은 seed하지 않으므로, 늦은 add가 이미 등록된 프로젝트의 새 사건을 묻지 않는다. 앞으로 생길 다른 등록 명령도 같은 경계를 지난다. 잠금 밖에서는 엔진·감시가 그 경로를 보지 않는다. seed 실패는 목록을 쓰지 않는 실패다. seed한 뒤 목록 쓰기가 실패하면 등록되지 않은 DB에 기록만 남고, 다시 등록할 때 다시 seed한다.

검사 시점에는 seed하지 않는다. 그래서 연결이나 등록 뒤에 생긴 사건은 늦은 검사에서도 이력으로 묻히지 않는다.

## 5. 답장

답장(`reply_to_message`가 있는 메시지)은 먼저 답장 대상 기록을 가진 프로젝트를 찾는다. 등록 목록 순서(홈 먼저)로 각 프로젝트 DB를 읽기 전용(`consoleProjectRead`)으로 열어, `telegram_messages`에 (연결 chat, 대상 message id, message_id≠0) 행이 있는지 본다. 이 조회를 store의 `TelegramMessageKnown`으로 더한다. Telegram message id는 chat 안에서 하나뿐이므로 처음 찾은 프로젝트가 주인이다. 답장은 사람이 보낼 때만 일어난다.

찾은 프로젝트의 쓰기 store(홈은 `s`, 나머지는 `consoleTargetOpen`)와 경로로 지금 분기를 같은 순서로 탄다. 비서 승인(`assistantReply`), Task 명령 승인(`runReply`), 비서 분석·출력(`assistantChatReply`), ❓ 질문 답(`answer`)이다. 기록 뒤 `connectProjectWake`는 그 프로젝트 경로로 한다. "항상" 규칙은 지금처럼 `settingsPath()` 공유 설정에 저장한다. 어느 프로젝트에도 기록이 없는 답장과, 찾은 프로젝트에서 위 분기에 걸리지 않은 답장(예: ⛔에 단 답장)은 지금처럼 홈 브리핑이다. 답장이 아닌 글·명령(`/status`·`/run`·`/stop`·`/halt`·`/compact`·`/reset`·`/help`·일반 글)은 바꾸지 않고 홈이다.

## 6. 제외

6-1. DB를 하나로 합치기. 사용자와 프로젝트별 DB 유지로 정했다.
6-2. 명령과 일반 글 대화, 브리핑을 프로젝트별로 나누기. 연결 프로젝트(홈) 그대로다.
6-3. Task가 없는 카드(🔐 비서 승인, 비서 출력, ⚠ 주입 감지, 엔진 알림)에 프로젝트 이름 넣기.
6-4. `telegram_messages`의 (chat, message) 색인. 답장 조회는 사람의 답장마다 한 번이고 표가 작다. 느림이 측정되면 그때 더한다.
6-5. 한 프로젝트 안의 후보 계산 비용(모든 Goal·Task·run 조회). 지금 홈에서 하는 계산과 같다. 이번 결과는 프로젝트 사이의 비용이다.
6-6. 받은편지함. 이미 프로젝트마다 그 store를 읽으므로 B DB에 대화가 생기면 B 받은편지함에 보인다.
6-7. `store.Open`의 schema 보충이 같은 값으로 UPDATE하는 문제. 이번 설계는 감시의 store를 등록 기간에 한 번만 열어 영향을 없앤다. 보충 자체의 정리는 별개다.
6-8. 콘솔 화면 신호가 엔진 홈 변경을 모든 프로젝트로 퍼뜨리는 것. 화면 갱신의 계약이며, 알림 감시는 commit 입구에서 경로를 받으므로 그대로 둔다.
6-9. commit·목록 통지 전달을 보장하는 장치(재전송·확인 응답). 유실은 60초 안전망(변경 번호, 등록 파일 수정 시각·크기)이 잡는다.

## 7. Task

1. **`reply-project` — Telegram 답장을 알림의 프로젝트로 보낸다** (~80) — DESIGN §19.4의 전송 잠금·`telegram_messages` 문단, §19.5 첫 네 항목, §5.5의 `telegram_messages`. Gaps: 1-7, 1-9(§19.5와 TESTS.md TelegramConversation). Completion-condition tests: `TestTelegramConversation`에 행 `TelegramReplyFindsProject`를 더한다. 두 등록 프로젝트 A(홈)·B와 연결한 봇에서, B store에 다음 기록을 둔다: ❓(`input:`, message 101), 🔧(`request:`, message 102, 대기 요청), 비서 분석(`handover-sent:`, message 103, 남은 넘김 대화), 🔐(`assistant-ask:`, message 104, 규칙 제안이 있는 대기 요청). 101 답장은 B Task에 `Answer`로 기록되고 A에는 기록이 없다. 102 `승인`은 B 요청을 승인한다. 103 답장은 B 대화의 queue 입력이 된다. 104 `항상`은 B 요청을 결정하고 규칙을 공유 설정 파일에 저장하며, 프로젝트 설정 파일은 바뀌지 않는다. 각 기록 뒤 깨우기 연결이 온다. 어느 store에도 없는 message 999 답장은 A 브리핑으로 저장된다. 기존 A 기록 답장 행은 그대로 통과한다. Allowed paths: `cmd/theora/telegram_poll.go`, `cmd/theora/telegram_assistant.go`, `cmd/theora/telegram_brief.go`, `cmd/theora/telegram_project_contract_test.go`, `cmd/theora/contracts_test.go`, `core/store/telegram.go`, `docs/core/design/19-notify.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `cmd/theora/telegram_poll.go`, `cmd/theora/telegram_assistant.go`, `core/store/telegram.go`, `docs/core/design/19-notify.md`, `docs/core/TESTS.md`. deps: none.

   brief — why: 다른 프로젝트의 알림을 보내기 전에 그 답장이 올바른 프로젝트로 가야 한다. 이 Task만 착륙한 상태에서는 기록이 홈에만 있으므로 동작이 지금과 같다. what: 답장 대상 기록을 가진 프로젝트의 store·경로로 기존 답장 분기를 탄다. "항상" 규칙은 공유 설정 그대로다. how: `TelegramMessageKnown` 조회로 주인 프로젝트를 찾고, 기존 `runReply`·`assistantChatReply`·`answer`에 그 store와 경로를 넘긴다.

2. **`notice-seed` — 연결·등록 때 모든 프로젝트의 알림 이력을 묻는다** (~70) — DESIGN §19.4의 bind·seed 문단과 알림 표, §10의 project add·path 등록 단계, §5.5. Gaps: 1-6, 1-9(§19.4 seed, §10, TESTS.md TelegramNotices·ProjectAdd). Completion-condition tests: `TestTelegramNotices`에 행 `TelegramSeedsEveryProject`를 더한다. 등록 프로젝트 A(홈)·B를 두고, B store에 완료 Goal, 사람에게 넘긴 ⛔ Task, ❓ Task, 대기 🔧, Telegram 입력의 완료 비서 출력, 주입 감지 사건, 대기 🔐를 둔다. bind 성공 뒤 B store에 `goal:`·`blocked:`·`assistant-out:`·`assistant-blocked:` 키가 message_id 0으로 있고, `input:`·`request:`·`assistant-ask:`는 없다. A에 같은 종류를 두면 A도 같다. bind 전에 엔진 재시작·정지 사건이 있으면 그 키(`restart-steady:` 등)도 A에 message_id 0으로 있고 보내지 않는다. B store를 열 수 없으면 bind는 500이고 설정이 저장되지 않는다. `TestProjectAdd`에 행을 더한다. (1) 완료 Goal과 사람에게 넘긴 ⛔가 든 기존 DB를 가진 디렉터리를 `project add`하면, 등록 뒤 그 DB에 `goal:`·`blocked:` 키가 message_id 0으로 있다. (2) 새 빈 프로젝트 등록은 기록을 남기지 않는다. (3) 완료 Goal이 든 기존 DB를 가진 디렉터리로 `project path`를 하면 그 DB에 `goal:` 키가 message_id 0으로 있다. (4) 늦은 add 경합: 주입 지점 `projectInspect`(첫 중복 검사와 목록 잠금 사이에 돈다) 안에서 같은 디렉터리를 먼저 등록하고 그 DB에 완료 Goal을 만든다. 그러면 늦은 add는 목록 잠금 안 재검사에서 거부되고, 그 Goal의 `goal:` 기록은 생기지 않는다. (5) 새 경로의 DB를 열 수 없어 seed가 실패하면 목록은 바뀌지 않는다. `TelegramSeedsEveryProject`에는 다음도 넣는다. 연결이 없는 상태에서 chat C 입력의 완료 비서 출력이 든 B를 등록하면, bind 전에 이미 B DB에 그 `assistant-out:` 키가 message_id 0으로 있다. 그 뒤 C로 bind하고 검사해도 그 출력은 가지 않는다. `caseTelegramSeedsWithoutSending`은 그대로 통과한다. Allowed paths: `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_assistant.go`, `cmd/theora/telegram.go`, `cmd/theora/project.go`, `cmd/theora/project_registry.go`, `core/store/assistant.go`, `cmd/theora/telegram_project_contract_test.go`, `cmd/theora/telegram_contract_test.go`, `cmd/theora/project_add_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/design/19-notify.md`, `docs/core/design/10-cli.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `cmd/theora/telegram_notices.go`, `cmd/theora/telegram.go`, `cmd/theora/project_registry.go`, `core/store/assistant.go`, `docs/core/design/19-notify.md`, `docs/core/design/10-cli.md`, `docs/core/TESTS.md`. deps: `reply-project`.

   brief — why: 프로젝트마다 알림을 보내면 seed가 없는 store의 지난 이력이 한꺼번에 나간다. 지금 seed는 보내는 목록과도 다르다. what: 보내는 목록과 같은 목록에서 답이 필요한 것만 빼고, 연결과 등록 순간에 모든 해당 store에 기록한다. how: `telegramProjectCandidates`·`telegramSystemNotices`를 `notify`·`seed`가 함께 쓴다. bind는 홈 엔진 목록과 등록 store 전부를, `projectRegistryUpdate`는 잠금 안에서 목록에 새로 들어가는 DB 경로를 seed한다.

3. **`notice-project` — 바뀐 프로젝트만 검사해 넘김 대화·알림을 낸다** (~230) — DESIGN §19.1 둘째 문단, §19.2 첫 문단, §19.4 전체, §20.1 첫 문단, §5.2. Gaps: 1-1, 1-2, 1-3, 1-4, 1-5, 1-8, 1-9(§19.1·§19.2·§19.4 검사·라벨, §20.1, §5.2, TESTS.md HandoverChat·TelegramNotices). Completion-condition tests: `TestTelegramNotices`에 행 `TelegramNoticesByProject`를 더한다. 봇에는 ticker와 검사한 프로젝트를 알려 주는 관측 함수를 주입한다(운영 값은 nil). 등록 프로젝트 A(홈)·B·C와 연결한 봇으로 다음을 확인한다. (a) 시작 뒤 첫 깨어남에 세 프로젝트를 모두 검사한다. 등록 파일이 없거나 깨진 상태에서 등록되지 않은 시작 프로젝트로 띄우면, 그 프로젝트의 넘김 대화와 ❓가 지금처럼 나온다(접두 `G`, 이름 접미 없음). (b) 테스트의 별도 연결로 B에 ❓ 후보를 만들고 그 commit을 허브 commit 입구에 넣으면 B만 검사되고 B의 ❓만 간다. 라벨에 `· <B 이름>`이 붙고 기록은 B store에만 있다. (c) 엔진 홈 경로의 commit, `engineChanged`의 `run.state`, 같은 B 경로의 두 번째 통지(번호 그대로)는 어느 프로젝트의 후보 계산도 부르지 않는다. (d) 통지 없이 B에 다른 후보를 만들고 ticker 한 번을 넘기면 B만 검사되어 그 후보가 간다. 바뀌지 않은 A·C는 검사되지 않는다. (e) 연결 전에 B에 ❓를 만들어 미연결 상태로 검사를 마친 뒤 bind하면, DB 변경 없이 다음 깨어남에 B의 ❓가 간다. (f) B 넘김(human escalate)은 B store에 넘김 대화 하나를 열고 A에는 없으며, 깨우기 연결이 온다. (g) Telegram 전송 실패로 멈춘 B는 변경이 없어도 다음 깨어남에 다시 검사되어 보낸다. (h) 엔진 재시작·정지 알림은 A store에 한 번만 기록되고 B·C에는 없다. (i) 등록 목록에서 C를 빼고 `projects` 변경을 내면 C의 store를 닫고 더 검사하지 않는다. (j) `projects` 신호 없이 등록 파일에 D를 더하고 C를 빼면, 다음 ticker에서 D의 store가 열려 검사되고 C의 store는 닫힌다. (k) 다른 프로세스 입구로 B의 `run.state`가 오면 B 번호 하나만 읽고 후보 계산은 하지 않는다. (l) 목록을 읽은 뒤 등록 파일을 다른 내용으로 바꾸고 ticker 없이 B commit을 넣으면, B 알림의 접두·이름은 처음 읽은 값이다(후보 생성이 등록 파일을 읽지 않는다). `TestHandoverChat`에는 B의 넘김 대화가 설정 기본 범위·모델로 열리고, 삭제 뒤 다시 열리지 않는 행을 더한다. 기존 행의 알림 전문 단언은 라벨 접미(`· <이름>`)에 맞춰 기대값만 바꾸며, 그 밖의 기존 행은 그대로 통과한다. Allowed paths: `cmd/theora/telegram_notices.go`, `cmd/theora/handover_chat.go`, `cmd/theora/telegram.go`, `cmd/theora/telegram_assistant.go`, `cmd/theora/telegram_brief.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/change_hub.go`, `cmd/theora/console_events.go`, `cmd/theora/seq.go`, `core/store/changes.go`, `cmd/theora/telegram_project_contract_test.go`, `cmd/theora/telegram_contract_test.go`, `cmd/theora/telegram_handover_contract_test.go`, `cmd/theora/telegram_assistant_contract_test.go`, `cmd/theora/handover_chat_contract_test.go`, `cmd/theora/handover_notice_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/design/05-storage.md`, `docs/core/design/19-notify.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `cmd/theora/telegram_notices.go`, `cmd/theora/handover_chat.go`, `cmd/theora/telegram.go`, `cmd/theora/telegram_assistant.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/change_hub.go`, `cmd/theora/console_events.go`, `core/store/changes.go`, `docs/core/design/05-storage.md`, `docs/core/design/19-notify.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`. deps: `notice-seed`.

   brief — why: 다른 등록 프로젝트의 넘김에 대화와 알림이 없고, 지금 검사는 바뀐 것이 없는 DB도 다시 훑는다. what: 등록 프로젝트마다 store를 하나 열어 두고, commit이 온 프로젝트만 변경 번호로 확인해 그 store로 넘김 대화·알림을 처리한다. 엔진 알림·브리핑은 홈에서 본다. how: 허브 commit 입구가 경로를 감시에 넘기고, store `DataVersion`(PRAGMA data_version)과 연결 세션으로 검사 여부를 정하며, 기존 `openHandoverChat`·`notify`를 프로젝트 출처를 받게 바꾼다. 60초 안전망은 번호만 읽는다.
