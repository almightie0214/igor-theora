## 19. 알림·받은편지함

알림은 엔진이 사람에게 넘긴 일과 현재 상태를 보여 주는 읽기 면이다. Telegram 전송문과 받은편지함의 플랫폼 문구는 만드는 순간 `lang.Current()`의 PC 언어를 따른다. 사람·agent가 쓴 글과 이미 저장된 글은 번역하지 않는다. 사건 키·상태·대화 제목의 판정용 접두는 언어와 무관한 원문을 유지하며, 표시할 때 번역한다. 받은편지함에서 감추기, Telegram 전송 기록, GitHub issue 사본은 각각 별개다. 알림을 읽거나 감췄다는 이유로 Task·질문·카드의 원래 상태를 바꾸지 않는다. schema는 §5, 역할과 사람 넘김 판단은 §12, 콘솔 공통 HTTP·보안 경계는 §18·§13, 설계 상담은 §20을 따른다.

### 19.1 사람에게 넘긴 일

Task의 질문·막힘을 사람에게 보일지는 `engine.TaskHandedOver` 한 곳에서 판정한다. 대상은 `blocked`이면서 `closed: ` 사유가 아닌 Task이며, 현재 막힘의 run에 대한 `MaestroHandedOver` 결과를 사용한다. 소진되지 않은 사람 대상 escalate와 Maestro 한도 도달이 사람의 일이 된다. 저장된 상담 기록은 이력일 뿐 현재 알림이나 사람 넘김으로 세지 않는다. 콘솔 받은편지함·Telegram·브리핑은 막힘 넘김의 이 판정을 공유하고, Maestro 알림은 `store.HumanMaestroNotices`에서 읽는다. 이 원천은 사람 대상(to human 또는 생략)이 아닌 escalate의 Action·Text·To만 비우며 Limit·LimitSeq·RunID는 그대로 둔다. Maestro가 처리하는 중인 막힘을 사람의 일처럼 중복해서 내놓거나, 이전 human escalate가 남은 막힘에서 최신 designer escalate 본문을 사람에게 보내지 않기 위해서다. Telegram은 추가로 막히지 않은 Task에서 tell 뒤의 Maestro human escalate와 한도도 사건 키별 한 번 보내며 받은편지함·브리핑에는 넣지 않는다.

분석 대화를 여는 현재 넘김은 위 bool 판정과 구별한다. `store.MaestroHandover`는 현재 막힘 run 뒤의 최신 비-consult Maestro run 하나가 성공한 human escalate이고 명령 결과·거부로 소진되지 않았을 때만 그 id를 돌려주며 나머지는 0이다. 최신 run이 실행 중이거나 reply·answer·retry 등 다른 결과이면 이전 escalate가 있어도 현재 넘김은 없다. 소진 조건은 `MaestroHandedOver`와 같은 SQL 조각을 쓴다. `engine.TaskHandover`는 blocked이고 `closed: ` 사유가 아닌 Task에만 이를 적용하고 호출자는 닫힌 Goal을 제외한다. 정체와 기록 키는 `handover:<goal>/<task>:<run id>`다. 한도 도달만 있는 막힘과 진행 중 Task의 escalate는 분석 대상이 아니며, 기존 `TaskHandedOver`의 미소진 escalate 또는 한도 도달이라는 bool 의미와 🧭/❓ 알림은 유지한다. UI 감시는 Telegram 연결과 무관하게 시작·등록 프로젝트 각각의 현재 넘김 대화를 그 프로젝트 store에 연다(§20.1).

- ❓는 답이 필요한 질문이다. `needs_input: ` 사유에서 질문을 가져오며, Telegram은 그 질문 키에 해당하는 마지막 run의 Maestro 결과가 사람 대상 `escalate`일 때만 그 사유를 대신 보낸다. 아직 끝나지 않은 Maestro 관측이나 이전 질문의 사유를 새 질문 키로 보내지 않는다.
- Maestro가 `answer`·`retry`로 스스로 푼 막힘은 사람의 일이 아니므로 받은편지함·Telegram에 넣지 않는다. 결정 내용은 Task 상세의 Maestro run에서 보고 이의는 UI의 지시(`tell`)로 한다.
- 🧭 넘김 통지는 사람 대상 `escalate`·한도 도달이다. 콘솔은 현재 넘김 판정이 참일 때만 표시하며, 닫힌 Goal의 Task 알림은 제외한다.
- 등록 준비 설계는 Task 넘김과 별개로 사람이 등록을 선택할 일이다. `DesignReady`가 판정한 현재 PASS 판본만 콘솔에 보이며 Telegram에는 보내지 않는다.

부모의 반복 재기동 실패는 Task의 사람 넘김과 별개인 프로세스 알림이다. UI는 parent.state의 `restart_failing` 시작 시각을 사건으로 삼아 `엔진이 반복해서 멈추고 있습니다`와 횟수·마지막 종료 코드·stderr 첫 줄을 받은편지함과 Telegram에 보인다. 같은 실패 묶음의 횟수 갱신은 새 알림을 만들지 않는다. `restart_steady`가 생기면 `엔진이 다시 정상으로 돕니다`를 사건당 한 번 알리고 실패 행은 제거한다. 부모가 계속 재시도하므로 이 알림은 재시작 승인 요청이 아니며 Maestro run이나 Task 질문을 만들지 않는다. 문구는 다른 플랫폼 문구와 같은 언어 경계를 따른다.

### 19.2 받은편지함 행과 이동

콘솔은 모든 등록 프로젝트의 `inbox`를 합쳐 보드 필터와 무관하게 보인다. 출처별 SSE base와 rows에는 시작 프로젝트뿐 아니라 외부 프로젝트의 inbox도 실으며, 행의 `project`·`project_name`으로 출처와 이름을 보인다. 같은 Goal·Task·대화 id나 사건 key가 프로젝트마다 반복될 수 있으므로 브라우저의 항목·포커스·임시 숨김 키는 `(project,key)`다. 처리·등록·대화 이동은 행의 출처로 가고, Task 상태 조회도 그 출처의 행만 사용한다. Telegram도 시작·등록 프로젝트의 알림을 다루며 전송 기록은 사건이 생긴 프로젝트에 남긴다. 엔진 알림·브리핑과 답장 아닌 명령·일반 글은 홈(시작 프로젝트)에서만 다룬다.

snapshot의 `inbox`에는 질문(`needs_input`), 막힘(`blocked`), Maestro 넘김·한도(`maestro`), 명령 승인(`run_request`), 자가개선(`retro`), 등록 준비 설계(`design_ready`), 비서 분석(`handover`), 엔진 정지(`engine_stopped`), 인증 중단(`auth_paused`), 전송 실패(`push_failed`), 착륙 확인(`landing_check`)과 반복 재기동 실패(`restart_failing`)·정상화(`restart_steady`) 행이 들어간다. 행은 종류에 따라 `kind`, `id`, `goal`, `task`, `seq`, `task_title`, `title`, `text`, `at`, `url`, `run`, `limit_seq`, `key`를 가진다. 대화로 이동하는 행은 `chat`을 가진다. 명령 승인 행의 `seq`는 승인 요청 사건 번호이며 `argv`도 담는다.

종은 받은편지함을 열고 닫으며 개수는 보이는 행 수다. 개수 글자는 계속 갱신하되 0이면 숫자 배지를 숨기고, 양수이면 다시 보인다. 받은편지함과 종 밖을 누르면 닫히고 그 클릭의 원래 동작은 그대로 일어난다. Esc로 닫으면 포커스는 종으로 돌아간다. 열린 열 필터·메뉴·대화상자가 Esc를 먼저 소비하며, 받은편지함이 닫혀 있을 때 Esc는 포커스를 옮기지 않는다. 안쪽을 눌러도 닫히지 않지만 자가개선 카드의 상담 시작 창 열기와 등록 준비 설계의 대화 이동은 아래 규칙대로 닫는다. 종의 `aria-expanded`는 모든 여닫기 경로에서 열림 상태를 따른다. 여닫기는 한 함수에서 `hidden`과 `aria-expanded`를 함께 바꾸어 화면과 보조기기의 상태가 어긋나지 않게 한다.

머리는 `알림`·`모두 읽음`, 각 행에는 `알림 지우기` 이름의 ×가 있다. `모두 읽음`은 화면에 보이는 키 전부를 감춘다. 빈 상태는 `볼 것이 없습니다`다. 모양과 치수는 [UI 디자인 표준](../ui-design-standard.md)을 따른다. ×와 `모두 읽음`은 응답을 기다리지 않고 행을 바로 숨기며 개수를 줄인다. 실패하면 되돌리고 오류를 알린다. 지우기는 다른 쓰기와 줄을 서지 않고, 지우기 뒤 화면을 다시 읽지 않는다. 다른 창은 `inbox.hidden` 신호로 따라온다. 브라우저가 숨긴 키는 snapshot이 그 행을 더 보이지 않으면 잊는다. × 뒤 포커스는 다음 행의 ×(없으면 앞 행의 ×, 행이 없으면 종)이고, `모두 읽음` 뒤에는 종이다. 받은편지함을 다시 그려도 포커스는 같은 키의 ×에 남는다.

| 행 | 동작 |
| --- | --- |
| Task 질문·막힘·Maestro 넘김 | Task 상세로 이동한다. 예산 부족 막힘에는 예산 승인 동작도 붙는다. |
| 명령 승인 | argv·사유와 승인·거부를 보인다. 승인 상태나 결과가 이미 있는 요청은 넣지 않는다. 승인은 실행 권한이므로 단순 감추기와 별개다. |
| 인증 중단 | 계정 설정으로 이동한다. |
| 반복 재기동 실패·정상화 | `restart-failing:<시작 시각>` 키로 실패 횟수·종료 코드·stderr 첫 줄을 보인다. 정상화되면 실패 행이 빠지고 `restart-steady:<시각>` 키의 정상화 행을 보이며 Task 실행 상태는 바꾸지 않는다. |
| 자가개선 | 카드 전체가 받은편지함을 닫고 모델·추론 선택 창을 여는 버튼이다. `설계 시작`으로 확정해야 상담을 전송한다. |
| 비서 분석 | 종류 이름은 `비서 분석`이다. Task 라벨과 답 앞 두 줄을 담은 카드 버튼은 받은편지함을 닫고 `/design/<chat>`으로 간다. 등록 버튼은 없다. |
| 등록 준비 설계 | 종류 이름은 `설계 등록`이다. 제목·글을 담은 카드 버튼은 받은편지함을 닫고 `/design/<chat>`으로 간다. 형제 `등록` 버튼은 `/design/register`에 chat·goal·revision을 보내 즉시 등록한다. 버튼을 중첩하지 않는다. 성공 토스트는 `Goal <id>를 등록했습니다.`이며 warning은 덧붙이고 실패는 기존 오류 표시를 쓴다. |
| 착륙 확인 | Goal마다 소비된 마지막 확인 결과를 보인다. 수정 Goal이 있으면 그 Goal의 `fix` Task 상세로 이동하고, 없으면 이동 없는 상태 행이다. |
| 그 밖의 행 | 안전한 외부 URL이 있으면 링크, 없으면 상태를 표시한다. |

비서 분석 행은 `TaskHandover`가 돌려준 현재 넘김 run의 `handover:<goal>/<task>:<run>` 키를 request id로 가진 첫 턴에 답·안내 또는 오류가 있고 대화가 남아 있을 때만 보인다. 행은 `kind:handover`, chat·goal·task, 같은 사건 key, title(Task 라벨), text(답 앞 두 줄, 답이 없으면 오류), at를 가진다. 넘김이 풀리거나 대화를 지우면 행이 빠진다. Telegram 전송·감추기와 대화 수명은 별개다.

등록 준비 설계 행은 id `<chat>/<goal>`, chat·goal·revision, title(대화 제목), text `대화 <제목>에서 등록 준비가 된 설계가 있습니다.`, key `design-ready:<chat>/<goal>:r<revision>`을 가진다. 등록되거나 판본이 바뀌어 준비가 아니면 다음 snapshot에서 빠진다. 감추기는 다른 카드와 같은 dismiss이며 새 판본은 별도 키다.

착륙 확인 행은 `kind: landing_check`, 확인한 Goal의 제목, run·완료 시각과 `landing-check:<goal>:<run>` 키를 가진다. 요청을 소비한 성공 run 또는 interrupted를 제외한 두 번째 실패 run만 대상이다. 실패 항목이 있으면 `실패 n개 · 수정 Goal <번호>를 등록했습니다`, 수정 Goal 자체의 재실패면 `다시 실패 n개 · 직접 확인이 필요합니다`, 등록 연결이 없으면 `수정 Goal을 등록하지 못했습니다`를 보인다. `manual` 항목은 `직접 볼 것: <최대 3개 이름>(외 n개)`, 두 번의 run 실패로 포기하면 `착륙 확인을 실행하지 못했습니다: <오류 첫 줄>`을 보인다. 해당 문구를 `·`로 잇고 `.theora/evidence/<goal>/check-<run>/` 경로를 붙인다. 항목 이름에 개행이 있어도 뒤따르는 항목·외 n개·증거 폴더를 잃지 않도록 착륙 확인 본문은 줄 수로 자르지 않고 요약 전체를 보인다. 수정 Goal이 있으면 그 Goal·Task를 이동 필드로 싣되 제목은 확인한 Goal의 것으로 유지한다. 모두 통과하고 사람 몫이 없으면 행이 없으며 Telegram으로는 보내지 않는다. 확인 실행과 수정 Goal 등록은 §12.10을 따른다.

자가개선 카드를 누르면 전송하지 않고 받은편지함을 닫고 `설계 상담 시작` 창을 하나 연다. 설명은 `retro 카드 <id>를 상담할 모델과 추론을 고릅니다.`이며 모델 선택·추론 강도·안내 줄·오류 줄(`role="alert"`)과 [취소] [설계 시작]을 둔다. 포커스는 모델 선택으로 간다. 창을 열 때마다 `/api/settings`를 한 번 읽고 응답의 `design_model`을 초기값으로 쓴다. 이 값은 §20.2의 현재 쓸 수 있는 마지막 명시 선택이며, 없으면 reviewer 역할 첫 항목을 쓴다. 읽는 동안 또는 실패하면 `설계 시작`은 비활성이며 오류를 창에 보인다. 초기값과 reviewer 첫 항목이 모두 없으면 모델 선택 전까지 비활성이다. `취소`·Esc는 전송 없이 닫고 종으로 포커스를 돌린다. 선택은 창 안에서만 쓰고 설정이나 `/design/model`을 저장하지 않는다.

모델은 기본 select에 `providerIDs()` 순서의 provider별 optgroup으로 `models_shown`을 보인다. 값은 `provider:model`, 글자는 모델 id이며 현재 선택은 목록 밖이어도 남긴다. 추론은 `roleEffortInner`를 재사용하며 능력은 `settings.models[provider]`의 해당 id에서 읽는다. provider 조회 실패나 `capability_lookup_failed`는 빈 능력으로 본다. 단계 순서·미확인·미지원·목록 밖 저장 effort 표시는 §20.9와 같다. 모델을 바꾸면 모든 역할에서 같은 provider·model을 쓰는 첫 항목(없고 직전 선택이 같은 모델이면 직전 선택)의 비어 있지 않은 저장 effort를 우선하고 목록 밖이어도 보존한다. 저장 effort가 없을 때만 직전 effort를 이어 쓰며 확인된 단계 밖이면 `high`(없으면 첫 단계)로 바꾼다. 보정한 경우에만 `이 모델의 지원에 맞춰 추론을 바꿨습니다.`를 안내한다.

`설계 시작`은 현재 snapshot에서 같은 출처·종류 retro·id의 카드를 다시 찾는다. 없으면 `카드가 더 이상 열려 있지 않습니다.`를 보이고 보내지 않는다. 있으면 카드의 출처로 `POST /design/send`를 보내 chat 0을 열고, 성공하면 창을 닫고 같은 출처의 `/design/<chat>`으로 이동한다. 본문은 `retro 카드 <id>를 상담하자`이고 `<id>.md` 첨부(`text/plain`, 카드 원문)에 선택한 `model:{provider,model,effort}`를 더한다. 초기 모델을 그대로 둔 경우 비어 있지 않은 초기 `service_tier`도 보내지만 모델을 바꾸면 싣지 않으며 `context_tokens`는 보내지 않는다. Fast 선택은 대화 안에서 한다. 전송 중에는 선택과 두 버튼을 비활성으로 하고 Esc도 막아 중복 전송을 방지한다. 실패하면 창·선택·주소를 유지하고 응답 오류(없으면 `설계 상담을 열지 못했습니다.`)를 보이며 다시 시작할 수 있게 한다. 구조 검토는 착륙 카드가 아니라 retro 카드로 다룬다(§12.8).

### 19.3 감추기의 사건 키와 저장

키가 이미 있는 행은 그대로 쓴다. 대표적으로 엔진 정지는 `engine-stopped:<stopped_at>`, 명령 승인은 `request:<goal>/<task>:<seq>`, 착륙 확인은 `landing-check:<goal>:<run>`이다. 착륙 확인의 수정 Goal 등록 여부나 표시 언어가 바뀌어도 같은 run은 같은 키를 유지한다. 나머지는 `kind·id·goal·task·run·text·발생값`을 NUL로 이어 sha256 앞 8바이트를 16자리 hex로 만든다.

발생값은 `blocked`·`needs_input`이면 Maestro가 아닌 stage의 마지막 run id(없으면 0), 나머지는 `at`이다. Task 수정 시각은 제목·spec 편집에도 움직이고 같은 초의 재발생도 구분하지 못하므로 질문·막힘의 사건 기준으로 쓰지 않는다. Maestro run은 막힘을 다루는 관측이므로 성공·실패 모두 제외한다. 새 시도가 run을 하나도 열지 못하고 같은 사유로 다시 막히면 같은 사건으로 취급하지만 Task는 보드에 남는다.

감춘 키 배열은 해당 프로젝트의 `.theora/data/inbox-dismissed.json`에 둔다. `/inbox/dismiss?project=<id>`는 요청 출처의 파일만 바꾸고 그 출처의 `inbox.hidden`을 알린다. `모두 읽음`은 보이는 항목을 출처별로 묶어 각각 보내며 실패한 출처의 임시 숨김만 되돌린다. 서버에 저장하는 사건 key에는 출처를 붙이지 않으므로 같은 사건 key를 감춰도 다른 프로젝트에는 영향이 없다. 다른 브라우저 창과 UI 재시작에도 같은 목록을 사용한다. 읽기·파일 교체와 dismiss 요청 직렬화에는 프로세스 내 mutex를 사용한다. 0700 디렉터리의 0600 임시 파일에 쓴 뒤 rename으로 교체한다. 파일이 없으면 빈 목록, JSON이 깨졌으면 WARN 뒤 빈 목록으로 읽고, 다른 I/O 오류는 호출 실패로 돌려준다.

`POST /inbox/dismiss {keys}`는 다음과 같이 처리한다.

1. 빈 목록·잘못된 JSON·모르는 필드·빈 키·256바이트를 넘는 키는 400이다. 개수 제한은 없다. 본문 상한은 16MiB다. `모두 읽음`이 보이는 키 전부를 한 요청으로 보내기 때문이다.
2. 잠금 안에서 키 파일을 읽고 목록에 없는 키만 요청 순서대로 붙인다. snapshot은 읽지 않는다. 지우기는 누른 즉시 반영되어야 하고, 화면에 없는 키는 어떤 행과도 맞지 않아 숨기는 것이 없으므로 걸러 낼 필요가 없다.
3. 목록은 정리하지 않는다. 키는 사람이 누를 때만 생기고 대부분 16자 hex 해시이며 명시 키도 수십 바이트라 크기가 문제 되지 않는다. 해시 키로 하루 100번 지워도 1년에 약 700KB다.
4. 붙인 키가 없으면 파일을 쓰지 않고 200이다. 파일 읽기·저장 실패는 500, 새 키 저장 성공은 `inbox.hidden` 변경 신호를 낸다. 응답은 `{"dismissed": <목록 길이>}`다.

이 경로는 Task 답변·승인·카드 채택을 하지 않으며 Telegram 알림 기록도 지우지 않는다. `/status`의 받은편지함도 이 감춤이 반영된 같은 snapshot이다.

### 19.4 Telegram 연결과 전송

Telegram은 콘솔의 로컬 설정 경로에서 봇 토큰을 등록하고, 봇이 받은 개인 chat을 사람이 확인하여 연결한다. 연결 전에는 `private` chat만 대기 후보로 삼으며 연결 뒤에는 정확히 그 chat id의 메시지만 수용한다. 자동으로 처음 말을 건 사람을 연결하지 않는 것은 외부인이 제어권을 가져가지 못하게 하기 위해서다.

| POST 경로 | 입력·결과 |
| --- | --- |
| `/telegram/token` | `{token}`. 빈 값·경로 구분자·공백 등은 400. 10초 안에 `getMe`로 유효한 bot인지 확인한 뒤 연결 없는 설정으로 저장하고 세션을 다시 만든다. |
| `/telegram/bind` | `{chat_id}`. 현재 대기 chat과 같고 아직 연결되지 않았을 때만 연결한다. 불일치는 409. 홈 엔진 알림과 시작·등록 프로젝트 전부의 기존 후보를 seed한 뒤 설정을 저장하며 하나라도 실패하면 500이고 연결은 저장하지 않는다. |
| `/telegram/test` | `{}`. 연결 없으면 409, 있으면 테스트 메시지를 보낸다. |
| `/telegram/unbind` | `{}`. 설정 파일을 지우고 연결·대기·오류 상태와 세션을 초기화한다. |

설정은 프로젝트와 무관한 홈 `~/.theora/config/telegram.json`의 `token·chat_id·chat_title`이며 임시 파일+rename으로 저장한다. 공개 설정 응답에는 토큰 대신 configured 여부·chat 제목·대기 후보·오류만 낸다. 토큰 취급의 보안 원칙은 §13을 따른다. API 오류는 URL·응답 본문·원래 transport 오류 대신 로컬의 자격 증명 없는 문구로 만들고, 전송 문자열에 토큰이 있으면 `<token>`으로 치환한다. HTTP redirect는 따라가지 않는다.

수신은 `getUpdates(timeout=50, allowed_updates=[message])` long polling이다. offset은 메모리에 있으며 세션이 바뀌면 0부터 시작한다. 실패 대기는 5초부터 두 배씩 늘려 최대 5분이다. 401은 토큰 거부 상태로 멈추고 토큰 변경·연결 해제에 따른 세션 변경을 기다린다. 알림 송신은 실제 DB commit 경로와 변경 번호를 기준으로 바뀐 프로젝트만 검사한다. send는 10초 제한이고, 성공한 message id를 저장한 뒤에만 보낸 것으로 취급한다.

감시 대상은 UI 시작 프로젝트와 등록 프로젝트를 경로로 합친 집합이다. 시작 프로젝트는 미등록이거나 등록 파일이 없거나 깨져도 포함하며, 이때 접두는 `G`이고 이름 접미는 없다. 목록은 DB를 열어 보는 화면 출처 조회가 아니라 등록 파일만 읽는 `projectRegistryRead`로 시작 때와 홈의 `projects` 신호 때 읽는다. 60초 안전망에서도 등록 파일 수정 시각·크기가 달라졌을 때 다시 읽는다. 새 대상마다 콘솔 store와 별개인 쓰기 store 하나를 열어 등록 기간 동안 유지하고, 빠진 대상은 닫으며 열기 실패는 60초마다 다시 시도한다. 이 경계에서 등록 이름·Goal 접두를 snapshot하므로 후보 생성은 등록 파일이나 다른 프로젝트를 조회하지 않는다. 매 검사마다 store를 다시 열어 schema 보충 쓰기를 반복하지 않는다.

같은 프로세스의 `changeHub.commit`과 다른 프로세스의 `openChangeHub` 수신 입구에서 감시 대상 경로를 모아 한 번 깨운다. `projects` 목록 변경은 별도로 처리하고, 그 밖에는 표 이름으로 거르지 않는다. 화면용 `receive`의 엔진 홈 DB 변경 복제와 `engineChanged`·`change`의 합성 신호는 알림 경로에 넣지 않는다. 등록 프로젝트가 아닌 엔진 홈 경로도 제외한다. 경로를 받으면 해당 store의 `DataVersion(ctx)`(`PRAGMA data_version`, §5.2) 하나만 읽고, 검사 완료 때 기억한 번호와 같으면 후보를 계산하지 않는다. 다른 프로세스가 보낸 `run.state`도 DB 번호가 같으면 여기서 끝난다.

처음 연 store, 변경 번호가 달라진 store, 직전 검사가 실패한 store, Telegram 세션이 달라진 store만 넘김 대화·프로젝트 후보를 계산한다. 60초 안전망은 열린 store마다 번호 하나를 읽어 유실된 commit을 찾으며 바뀌지 않은 프로젝트 후보는 계산하지 않는다. 번호는 검사 전에 읽어 두므로 검사 도중 다른 연결에서 한 쓰기는 다음 검사에 잡히고 감시 자신의 쓰기는 자기 연결이라 번호를 바꾸지 않는다. 조회·대화 생성·전송 기록 오류 또는 API 실패·세션 변경으로 전송이 멈추면 실패로 남겨 DB 변경이 없어도 다음 깨어남에 다시 검사한다. Telegram 미설정은 실패가 아니라 세션 없음으로 기억하므로, 연결·토큰 변경·해제 뒤 첫 깨어남은 세션 변경으로 모든 프로젝트를 한 번 검사한다. 넘김 대화 생성은 연결 여부와 무관하다. 60초 ticker와 검사 프로젝트 관측 함수는 테스트에 주입하며 운영 관측 함수는 nil이다.

프로젝트 후보는 `telegramProjectCandidates`가 한 목록으로 만들고 전송과 seed가 공유한다. 엔진 하나의 재시작·정상화·정지(`telegramSystemNotices`)와 브리핑(`sendBriefings`)은 프로젝트 후보에서 빼고 홈 store로만 조회·전송·기록한다. 홈의 `run.state` 신호와 60초 ticker 때는 DB 변경 번호와 무관하게 이 홈 알림을 검사한다. 엔진 상태 파일과 브리핑 시간 초과는 프로젝트 DB commit 없이 생기기 때문이다.

알림 검사·전송은 설정 잠금 밖에서 그 순간의 토큰·chat과 세션으로 한다. 그래서 설정 응답과 화면이 후보 검사·전송을 기다리지 않는다. 설정 잠금은 설정·대기 chat·오류·세션만 지킨다. 사건 키 전송과 그 기록, 답장 처리는 한 전송 잠금으로 순서를 지킨다. 사건 키당 기록이 있어야 답장을 원래 요청과 그 프로젝트로 찾으므로, 보낸 질문·승인에 온 답장은 그 프로젝트 store의 기록 뒤에 처리된다. 세션이 바뀌면(토큰 변경·연결·연결 해제) 진행 중 전송을 취소하고 남은 후보를 보내지 않는다. 전송마다 그 순간의 세션이 검사 시작 시점과 같은지, 거부 상태가 아닌지, chat id가 같은지 확인한 뒤 샘플한 토큰·chat으로 보낸다. 알림·수신의 늦은 실패는 토큰 거부 표시를 덮지 않는다.

`telegram_messages`는 사건 키와 chat·message id·Task·전송 시각을 해당 프로젝트 store에 저장한다(표 정의는 §5). `HasTelegramMessage`로 같은 키를 다시 보내지 않는다. 답장의 소유 프로젝트는 `TelegramMessageKnown`으로 연결 chat·대상 message id가 같고 message_id가 0이 아닌 기록을 찾아 정한다. seed 기록은 답장 대상이 아니다. seed는 전송과 같은 프로젝트 후보 목록(`telegramProjectCandidates`: Goal·Task·Maestro·명령 요청·비서 분석·비서 출력·승인·주입 감지)과 홈 엔진 목록(`telegramSystemNotices`)에서 `input:`·`request:`·`assistant-ask:`를 제외한 것을 message_id 0으로 기록해 묵은 통지가 쏟아지지 않게 한다. 실제 답변·승인이 필요한 현재 요청은 연결 직후에도 보낸다.

연결 때는 설정 저장 전에 홈 store에 홈 엔진 목록과 홈 프로젝트 목록을, 다른 등록 프로젝트 store에는 각 프로젝트 목록을 seed한다. 어느 store든 열기·조회·기록·닫기가 실패하면 연결을 저장하지 않고 500으로 끝내며, 다시 연결하면 처음부터 같은 seed를 한다. 등록 목록에 새 DB 경로가 들어갈 때도 `projectRegistryUpdate`의 잠금 안에서 명령의 중복·사용 중 재검사와 접두 배정 뒤, 목록을 쓰기 전에 그 DB의 프로젝트 목록을 seed한다(§10.2). 거부된 변경은 seed하지 않으며 seed 실패는 목록을 바꾸지 않는다. seed 뒤 목록 저장이 실패해도 기록은 남고 재등록은 같은 키의 중복을 허용하지 않는다. 검사 시점에는 seed하지 않으므로 연결·등록 뒤 생긴 사건을 묻지 않는다.

seed 후보는 연결 상태·chat과 무관하다. 전송할 비서 출력은 현재 chat의 `assistant-in:` 기록이 있는 완료 턴만 읽지만, seed는 어느 chat이든 Telegram 입력 기록이 있는 완료 턴을 모두 읽는다. 등록과 연결이 다른 프로세스에서 겹쳐도 연결이 읽은 목록 밖의 프로젝트는 등록 잠금 안에서 같은 범위로 seed되며, 이미 목록에 있던 프로젝트는 연결이 다시 seed한다. 사건 key의 `ON CONFLICT DO NOTHING`으로 기존 기록을 지키므로, 등록 때 연결이 없었어도 나중에 연결한 chat에 지난 출력이 나가지 않는다.

| 알림 | 사건 키·내용 |
| --- | --- |
| ❓ 질문 | `input:<goal>/<task>:<마지막 run id>`. Task 라벨, 질문, 답장 안내. force_reply를 붙인다. |
| ⛔ 막힘 | `blocked:<goal>/<task>:<attempt>:<사유 sha256 앞 12 hex>`. Task 라벨과 사유. |
| 🧭 Maestro 넘김·한도 | `maestro:<goal>/<task>:<run>`, `limit:<goal>/<task>:<limit seq>`. 같은 질문 키로 이미 보낸 escalate는 중복하지 않는다. |
| 🧭 비서 분석 | `handover-sent:<goal>/<task>:<Maestro run>`. `🧭 T-<n> \| <제목> · <프로젝트 이름> 비서 분석`, 첫 턴 답(없으면 오류), `이 메시지에 답장하면 이 대화로 이어집니다` 순서다. 현재 넘김이고 대화가 남아 있을 때만 보낸다. 답이 길면 전체가 4,000 rune 안에 들도록 자르고 콘솔 대화 안내를 붙인다. 같은 후보 목록을 seed하므로 연결 전에 완료된 분석은 기록만 한다. 앞선 전송이 기다리는 동안 상태가 달라질 수 있으므로 전송 잠금을 얻고 세션을 확인한 뒤 실제 분석 송신 직전에 Task와 현재 넘김·대화 존재를 다시 조회한다. 수신 응답이 같은 잠금을 점유한 동안 넘김이 풀리거나 대화가 삭제되어도 분석과 전송 기록을 남기지 않는다. |
| 🔧 Task 명령 승인 | `request:<goal>/<task>:<seq>`. argv·사유·`승인`/`거부` 답장 안내와 force_reply. 4,000자를 넘으면 `argv가 길어 콘솔에서 승인하세요`로 대신한다. |
| ✅ Goal 완료 | `goal:<goal id>`. Goal 라벨과 완료 Task 수. |
| ⚠️ issue 닫기 실패 | `issue-close:<seq>`. `issue_close_failed` note의 사건 번호별로 Goal 라벨·slug·issue 번호와 직접 닫기 안내를 보낸다(§19.7). |
| 비서 출력 | `assistant-out:<turn>`. 현재 chat의 Telegram 수용 입력에 대한 완료 답·안내 또는 오류. seed는 모든 chat의 입력을 포함한다. |
| 🔐 비서 승인 | `assistant-ask:<run>:<seq>`. 활성 run의 미답 요청과 답장 안내. seed에서는 제외한다. |
| ⚠ 비서 주입 의심 감지 | `assistant-blocked:<run>:<seq>`. `비서가 주입 의심 내용을 표시해 넘겼습니다: <source>`를 보낸다. 모든 대화 run의 감지 사건이 대상이다. |
| 🛑 엔진 정지 | `engine-stopped:<stopped_at>`. 아래 정지 카드와 같은 원인·시각. |
| ⚠️ 반복 재기동 실패 | parent.state의 restart_failing 시작 시각별 한 번. `엔진이 반복해서 멈추고 있습니다`와 횟수·종료 코드·stderr 첫 줄. |
| ✅ 엔진 정상화 | restart_steady 시각별 한 번. `엔진이 다시 정상으로 돕니다`. |

Task가 있는 ❓·⛔·🧭 Maestro·🧭 비서 분석·🔧의 라벨은 `T-<n> | <제목> · <프로젝트 이름>`, Goal 완료는 `✅ <접두>-<n> | <제목> 완료 (<수> Tasks)` 형식이다. Task 번호는 프로젝트별이므로 등록 이름을 붙인다. 접두·이름은 위 감시 목록을 읽을 때 잡은 해당 프로젝트 값(§10.1)을 쓰며 후보마다 등록 파일을 다시 읽지 않는다. 목록 파일이 없거나 미등록 시작 프로젝트이면 `G`와 이름 접미 없음으로 계속한다. Task 없는 비서 출력·승인·주입 감지와 엔진 알림에는 프로젝트 이름을 붙이지 않는다. 이미 보낸 문구는 바꾸지 않는다. 일반 알림은 4,000 rune 안으로 자르고 말줄임표를 붙인다. 명령 요청은 argv 일부가 승인 대상으로 오인되지 않도록 자르지 않고 위 대체 안내를 쓴다.

### 19.5 Telegram 입력·상태·브리핑

답장은 먼저 홈, 이어 등록 목록 순서로 프로젝트 DB를 읽기 전용(`consoleProjectRead`)으로 열어 `TelegramMessageKnown`으로 원래 전송 기록을 찾는다. message id는 chat 안에서 유일하므로 처음 찾은 프로젝트가 소유자다. 조회 실패는 기록 없음으로 취급하지 않고 입력을 저장하지 않는다. 소유자가 홈이면 기존 store를, 다른 프로젝트이면 `consoleTargetOpen`으로 연 쓰기 store를 사용하며 조회·쓰기 연결은 처리 뒤 닫는다.

수신 분기는 순서가 중요하다. 찾은 프로젝트에서 대화 승인, Task 명령 승인, 비서 분석·비서 출력, ❓ 질문 답장 순서로 처리한다. 승인 답장을 브리핑이나 Task 질문의 답으로 돌리지 않는다. 어느 프로젝트에도 기록이 없거나 찾은 프로젝트에서 이 분기에 걸리지 않는 답장(예: ⛔ 답장)은 홈 브리핑이다. 답장이 아닌 글·명령은 홈에서 정확한 `/status`, `/run`·`/stop`·`/halt`, `/compact`·`/reset`, `/help`, 나머지 텍스트 순서로 처리한다.

- Task 명령 승인 답장은 저장된 chat·message id로 요청을 찾고 `승인` 또는 `거부`의 모든 지원 언어 표현(`lang.All`)을 수용한다. 비서 승인의 `항상`도 같은 규칙을 쓴다. 보냈던 카드의 제목·끝줄도 모든 지원 언어로 판독하므로 전송 뒤 언어를 바꿔도 답장할 수 있다. 잘린 카드나 본문이 없는 답장은 콘솔 안내만 하고 결정하지 않는다. `ApproveRun` 성공 뒤 기록을 가진 프로젝트를 깨운다. 만료·기결정은 다시 실행하지 않고 안내한다.
- 비서 분석(`handover-sent:`)·비서 출력(`assistant-out:<turn>`) 답장은 저장된 chat·message id로 해당 턴의 대화를 찾아 queue 입력으로 수용한다. 넘김 분석은 `handover:` request id로 대화를 찾는다. 대화 종류와 관계없이 `AcceptAssistantTelegram`이 대상 대화의 존재를 writer transaction에서 확인하고 `assistant-in:` 기록과 입력을 함께 저장하며 대기열 정지를 푼다. 삭제된 대화는 다시 만들지 않고 `이 대화는 삭제되었습니다`로 답한다. 모델은 그 프로젝트 경로와 대화로 조회하고, 수용 뒤 그 프로젝트를 깨운다. 수용한 입력의 답은 `assistant-out:`으로 한 번 보내며 그 출력에 답장해 계속할 수 있다. seed의 message id 0과 다른 chat의 기록은 답장 대상이 아니다.
- ❓ 메시지 답장은 `TelegramQuestion`으로 원래 Task를 찾아 해당 프로젝트 store의 `Store.Answer(..., human)`로 기록하고 그 프로젝트를 깨운다. 이미 처리됐으면 그 사실을 답한다.
- 답장이 아니고 `/`로 시작하지 않는 일반 글은 설정의 assistant 키 유무와 관계없이 `kind='telegram'` 대화의 queue 입력으로 수용한다. 호출자는 설정의 `assistant.mode`·`assistant.folders`(키가 없으면 `DefaultAssistant()` 값)를 전달한다. `TelegramChat`은 기존 대화를 읽고 없을 때만 쓰기 잠금 안에서 제목 `Telegram`과 전달한 기본 범위를 한 INSERT에 저장하므로 콘솔에서 삭제한 뒤 다음 글은 새 대화를 만든다. 기존 대화의 개별 범위는 설정 변경이나 새 입력·명령으로 덮지 않는다. `/compact`·`/reset`이 첫 입력인 경우와 입력 수용 transaction에서 대화를 다시 만드는 경우에도 같은 생성 규칙을 쓴다. 이 대화는 콘솔 목록에도 보인다. 출력·승인 요청·차단의 키는 각각 `assistant-out:<turn>`, `assistant-ask:<run>:<seq>`, `assistant-blocked:<run>:<seq>`로 유지한다. 출력은 대화 종류와 관계없이 `assistant-in:` 기록이 있는 Telegram 수용 입력만 보내고, 승인 요청·차단은 모든 대화의 run에서 보낸다. 승인 요청은 `🔐 비서 승인 요청` 제목으로 보내며 `승인`·규칙이 있을 때 `항상`·`거부` 답장을 기록을 가진 프로젝트의 원래 run·seq에 결정하고 그 프로젝트를 깨운다. `항상` 규칙은 프로젝트 파일이 아닌 공유 `settingsPath()`에 저장한다. 시간 만료 없이 활성 run의 미답 턴에서 결정·닫음 note가 없을 때 유효하며, 사람 결정과 엔진 닫음은 같은 store 전이의 첫 기록 하나로 확정한다(§12.6). 콘솔은 닫힌 요청을 `만료 · 실행하지 않음`으로 보이고 남은 시간은 표시하지 않는다. Telegram 답장은 저장된 chat·message 연결로 요청을 찾은 뒤 제목보다 먼저 읽기 전용 상태를 확인하여 닫혔으면 `만료됨`, 사람이 결정했으면 `이미 처리됨`으로 답한다. 열린 요청만 잘린 카드 확인과 결정 수용 시 유효성 재검사를 거친다. 재시작으로 닫힌 옛 제목 카드도 상태부터 판정하며 옛 제목을 수용하는 별도 판독은 두지 않는다. 대화 실행·권한 정책은 §7·§13을 따른다.
- `/compact`는 같은 Telegram 입력 수용 transaction 안에서 방 모델을 snapshot한 kind `compact` 턴과 중복 방지 키를 저장하고 대기열을 연다. 엔진이 §20.11대로 완료 턴을 접은 뒤 `압축했습니다 (<n>턴)`(실패하면 `압축하지 못했습니다.`)을 `assistant-out` 키로 보낸다. `/reset`은 §20.11대로 완료 턴에 표식을 찍고 checkpoint·오염을 비운 뒤 `대화 문맥을 초기화했습니다`를 보낸다. 두 명령 모두 기록·초안은 지우지 않는다.
- 그 밖의 텍스트(다른 메시지에 대한 답장 포함)는 브리핑 요청이다. 같은 chat·message id는 중복 수용하지 않는다. 엔진이 stopped이면 저장하지 않고 `엔진이 꺼져 있어 담당자가 없습니다`와 상태를 즉시 답한다. 실행 중이면 저장하고 깨운다. chat별 최근 10분의 미완료 요청은 세 개까지이며 초과하면 `앞의 질문을 처리 중입니다`다.
- 브리핑의 답·실패 또는 10분 경과 결과를 원문 message id에 답장으로 보낸다. 시간 초과는 `담당자가 답하지 못했습니다(시간 초과)`다. 전송 성공 뒤 `sent_at`을 기록하여 재전송을 막는다. briefer의 실행 계약은 §12를 따른다.

실행 명령은 저장된 실행 계약을 따른다. 계약 0은 `/run`·`/stop`·`/halt`를 `controlRun`의 start·stop·halt로 전달한다. 계약 1은 `/run`·`/stop`을 연결 프로젝트 전체의 `execution start|stop`으로 실행하고 `/halt`에는 `/stop` 사용 안내만 답한다. Task 실행 상태의 의미는 §4를 따른다.

`/status`는 같은 콘솔 snapshot·실행 제어 상태·최근 Task run·quota를 읽는다. 엔진 상태와 auth_paused·push_failed, `Running Tasks`의 `T-<n> <stage> r<round> <경과>`, 받은편지함 개수와 `T-<n> <질문 첫 줄>`, provider 한도·리셋·관측 시각을 보낸다. 긴 목록은 항목 수를 세어 생략하고 요약 절이 사라지지 않게 길이를 배분한다. `/help`는 현재 계약의 명령 의미, `/compact`·`/reset`, 질문 답장·Telegram 대화·브리핑 분기를 안내한다.

### 19.6 엔진 정지 카드

부모 상태가 `stopped`이고 `stopped_at`이 있으며 이유가 `exit`·`port`일 때 콘솔·Telegram에 🛑 알림을 만든다. 저장된 `maestro` 종료 기록도 같은 카드로 읽지만 부모는 이 종료 사유를 새로 만들지 않는다. 사용자 정지나 교체를 위한 종료는 사람이 다시 알아야 할 장애로 취급하지 않는다. 키의 시각은 부모가 기록한 RFC3339Nano UTC 문자열 그대로다. 부모의 기록·초기화는 §15가 소유한다. 자식의 parent_restart_required가 있고 엔진이 꺼졌으면 부모 종료 기록의 유무와 관계없이 `parent-restart-required` 키로 `엔진을 다시 켜야 합니다`를 보인다.

### 19.7 Goal issue 사본

issue는 로컬 Goal 카드의 백업 사본이다. 실행 정본은 store와 Git이며 외부 사본 갱신 실패가 이미 이뤄진 등록·병합을 되돌리지 않는다.

CLI `goal add`와 콘솔의 직접 Goal 등록은 `registerGoalCard`를 공유한다. Hosting이 활성인 이 등록은 `AddGoal` 전에 같은 프로세스에서 issue를 만들고 그 번호를 Goal INSERT에 넣는다. Hosting이 꺼져 있으면 issue 없이 등록한다. 생성 호출은 최대 다섯 번, 사이 간격 12초다. 다섯 번 모두 실패해도 경고와 함께 issue 없이 등록·진행하며 issue 번호 부재만으로 실행을 기다리지 않는다. 다만 설정·저장소 조회·임시 본문 작성 오류나 context 취소는 등록 오류로 돌려준다. 예약 `theora-` Goal은 만들지 않는다. issue 생성 뒤 AddGoal이 실패하면 만든 issue를 닫는다.

설계 리뷰 등록은 §20.6의 Goal·초안 transaction이 성공한 뒤 issue 전용 `RegisterGoal` callback을 한 번 부른다. callback은 Goal을 쓰지 않고 issue가 없으면 생성하고 있으면 현재 등록본의 본문·checklist를 편집한다. 생성·편집 실패는 이미 등록된 Goal을 유지하고 review의 경고 notice와 `theora goal issue <goal>` 재동기화 안내로 남긴다. CLI `goal add`의 생성 순서·재시도 규칙과 이 등록 뒤 동기화를 섞지 않는다.

본문은 사본임을 밝히는 첫 줄, `# <id>: <title>`, `## Summary`, `## Specification`, `## Tasks`, `## Design` 순서다. Task 목록은 done이면 `- [x]`, 나머지는 `- [ ]`다. 외부 사본을 보며 실제 진행과 초안을 혼동하지 않게 한다.

`theora goal issue <goal>`은 번호가 있으면 현재 등록본으로 본문·checklist를 편집한 뒤 번호를 출력한다. 없으면 완료 여부를 확인하고 사본 생성 뒤 `SetGoalIssueIfMissing`로 연결한다. 번호 저장 경쟁에서 지면 새로 만든 중복 issue를 닫는다. 생성·편집 실패는 오류로 반환하며 기존 Goal·issue 연결은 유지한다. 동기화 성공 뒤 엔진을 깨운다.

Task done 전이가 영속화된 직후 엔진은 Goal별 mutex 안에서 카드를 다시 읽고 issue 본문을 편집한다. 이어 `## Task merged: <goal>/<task>` 코멘트에 병합 commit과 이번 attempt의 리뷰 round별 판정·findings를 남긴다. 마지막 Task까지 끝났으면 완료 코멘트와 함께 issue를 닫는다. 동시 병합도 잠금 뒤 재조회하므로 오래된 체크리스트가 최신 상태를 덮지 않는다. 전체 리뷰 Task의 병합도 같은 경로다.

닫기 전에는 `issue_close_attempted` note를 기록하고 merge·goal_review run 기록을 확인하여 자동으로 다시 닫지 않는다. 실패는 WARN과 `issue_close_failed` note로 남긴다. note 저장에는 취소와 독립된 30초 context를 사용한다. 실패 알림은 `⚠️ <접두>-<n> | <goal slug>: main 병합됨, issue #<번호>을 닫지 못함 — 직접 닫아 주세요`로 사람이 issue를 직접 닫도록 안내한다. Telegram 접두는 §19.4의 감시 목록 snapshot·표시 규칙을 쓴다. 콘솔의 경고도 같은 형식이다. Goal 행의 `issue_close_failed`에는 실패한 issue 번호(없으면 0)를 전달하고, 화면에서 Goal의 출처와 현재 프로젝트 목록으로 번호를 붙인다. 접두는 바뀔 수 있으므로 서버에서 만든 경고 문자열을 보관하지 않으며, 시작·외부 프로젝트와 목록 재조회 뒤 그리기 모두 해당 Goal 번호와 일치한다. 외부 명령 stderr 원문을 경고에 흘리지 않는다. 등록 생성 외의 이 Goal issue 경로에는 자동 재시도를 두지 않는다.

### 19.8 자가개선 카드 issue 동기화

로컬 `.theora/retro/cards/<id>.md`가 정본이다. 새 카드의 문제·개선·효과·근거·제안 라벨은 작성 시점의 언어를 쓴다. 받은편지함의 문제 줄 추출과 `UpdateCard` 본문 검사는 `lang.All`로 모든 지원 언어의 문제 라벨을 받으며, 문제 라벨 없는 본문은 저장하지 않는다. 상담의 판정용 `retro 카드 <id>` 접두는 번역하지 않아 언어 전환 뒤에도 같은 등록을 채택한다. open·미연결 카드로 시작한 상담의 `design_drafts`에서 가장 먼저 등록한 Goal(초안 registered_at, 같으면 chat id·초안 id 순)을 찾아 로컬 `adopted·goal`을 기록한다. Hosting이 없어도 이 채택은 이뤄진다. adopted·dropped 결정은 끝 결정이다.

Hosting이 있을 때만 엔진 소유 background worker 하나가 사본을 동기화한다. 엔진의 주 실행 잠금을 잡고 외부 명령을 기다리지 않는다. worker 한 번의 외부 호출 예산은 다섯 개이며 각 호출은 30초 제한이다. 카드별 mutex와 임시 파일+rename으로 머리만 갱신한다.

- issue가 0이면 `[retro] <title>`로 생성하고 issue 번호·본문 sha256(`synced`)을 기록한다. 제목은 이후 바꾸지 않는다.
- 본문 해시가 달라지면 편집한다. 닫힌 카드도 본문 동기화는 계속한다.
- adopted는 연결 Goal의 issue 번호가 생긴 뒤 Goal 링크 코멘트를 한 번 남긴다. 그 Goal의 Task가 모두 done이면 닫고 `notified: closed`로 끝낸다.
- dropped는 사유 코멘트 뒤 닫고 `notified: dropped`로 끝낸다.
- 호출 실패는 WARN 뒤 그 카드만 주입 Clock 기준 5분 뒤 재시도한다. 머리를 성공한 것처럼 갱신하지 않는다. worker 종료는 엔진을 깨우며 엔진 종료 시 취소한다.

이 사본 동기화의 재시도는 Goal issue의 병합 통지 정책과 별개다. 파일 머리에 성공 단계를 남겨 각 단계의 중복 호출을 막는다.
