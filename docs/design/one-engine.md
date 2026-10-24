# 엔진 하나가 등록된 모든 프로젝트를 돌린다 (one-engine)

PC에 Theora는 하나이고 엔진 프로세스도 하나다. `theora run`은 프로젝트 없이 홈 `~/.theora`에서 엔진을 켜고, 그 엔진이 등록된 모든 프로젝트의 Task를 돌린다. 프로젝트를 추가하면 켜져 있는 엔진이 그 프로젝트를 맡고, 제거하면 내려놓는다. 프로세스는 늘거나 줄지 않는다. 동시 Task 한도·계정 상태·설정·바이너리 교체는 엔진이 한 번만 갖고, 저장소·DB·worktree·gate·병합은 프로젝트마다 둔다.

## 0. 결과

사용자 요청(2026-10-24), 순서대로:

- 엔진 메뉴의 '다시 확인'을 보고 "그게 왜 다시 확인이며, 다시 확인이 왜 명시적으로 필요한지 모르겠어."
- "단일 콘솔로 프로젝트를 관리하자고 했었거든." "프로젝트를 추가할 떄 엔진이 추가되는건 이상하지."
- "지금 태스크 한도가 16인 이유가 있을거아냐." "theora가 아닌 프로젝트의 메인이 바뀌는데 리빌드할 필요가 있나?"
- "초안은 auto relay를 따르는게 좋겠어. 그건 multi project가 잘 되고 있었거든."
- "igor-theora가 항상 모든 유저의 프로젝트 대상이라고는 정해지지 않았어." "엔진이야 뭐 설치위치에 따라 다를 수 있지 않을까?"
- 착륙 때 엔진이 한 번 꺼지는 것에 "theora가 갱신되면 당연히 엔진이 리빌드되니까 그렇게 되겠지."

이 Goal은 `in-place-binary`(같은 자리 교체, 감독 전용 부모)와 `theora-home`(설정·등록 목록을 홈 `~/.theora`에) 뒤다. 사용자는 "애초에 theora를 멀티구동시킬 생각이 없는데"라고 했고 홈을 `~/.theora`로 고정하는 안을 골랐다("1로 하자."). 그래서 Theora 여러 벌이 같은 프로젝트를 다투는 경우는 다루지 않는다.

auto-relay의 모양(`src/bin/server/state.rs`의 `ServerState`·`ProjectInstance`): 프로세스 하나가 정규화한 저장소 경로를 키로 프로젝트 인스턴스를 두고, 인스턴스마다 실행 슬롯·정지·로그·실행 중 자식을 따로 가져 한 프로젝트의 오류가 다른 프로젝트에 닿지 않는다. 역할·모델·계정·알림은 프로세스에 하나이고 사용자 전역 저장소에 있다. 자기 교체는 서버 하나를 통째로 바꾼다.

관측(2026-10-24): 엔진은 프로젝트마다 감독 부모·자식·`run.lock`·wake endpoint·실행 계약을 따로 갖고, 콘솔 메뉴가 프로젝트마다 켜기·끄기·다시 확인을 보인다. 병렬 한도는 공유 설정인데 엔진마다 센다. 계정 상태 `accounts.state`는 프로젝트마다 있어 한 엔진이 본 소진을 다른 엔진이 모른다. 재빌드는 실행 바이너리 revision이 그 프로젝트 저장소에 있을 때만 켜져 다른 프로젝트 엔진은 교체되지 않는다.

결과:

- **엔진은 홈에 하나이고, 그 배타 소유는 일하는 프로세스가 일이 끝날 때까지 쥔 OS 잠금이다.** `theora run`은 프로젝트 설정 없이 홈 `~/.theora`에서 돈다. 실제 작업은 엔진 자식이 하므로, 자식이 시작할 때 `~/.theora/data/engine.lock`을 기다리지 않고 잡고 모든 프로젝트의 worker가 끝날 때까지 쥔다. 잡지 못하면 이미 엔진이 일하고 있으므로 자식은 아무것도 시작하지 않고 exit 2하며 부모도 끝난다(부모만 죽고 옛 자식이 남은 경우도 같다). 감독 부모는 부모 중복과 부모 기록 덮어쓰기를 막으려고 `~/.theora/data/parent.lock`을 기다리지 않고 잡아 살아 있는 동안 쥔다. pid 기록으로 중복을 판정하거나 stale 파일을 지우는 규칙은 없다(지금 `acquireLock`·`checkParent`의 pid 판정을 대신한다). wake endpoint(`~/.theora/runtime/execution.json`), runtime 신호, 엔진 `~/.theora/data/run.state`는 그 자식이 하나이고, 부모 기록은 `in-place-binary`가 나눈 `~/.theora/data/parent.state`다. 콘솔 켜기도 같은 명령이다. 엔진이 하나이므로 프로젝트마다 따로 소유 잠금을 두지 않는다.
- **엔진은 등록 목록의 모든 프로젝트를 맡는다.** 프로젝트마다 지금의 `engine.Engine` 하나를 그 프로젝트의 Store·Git·Hosting·gate로 만들고, 정규화한 경로로 같은 저장소는 하나만 둔다.
- **비대기 잠금은 `in-place-binary`가 공개한 `codex.TryLockFile`이다.** 홈 `engine.lock`·`parent.lock`과 `events compact`가 이것을 쓴다.
- **최초 활성화는 프로젝트의 상태로 정한다.** 프로젝트를 들이는 공통 지점(시작, 자동 교체, 실패 재시도, 실행 중 등록, 전에 맡지 못했던 프로젝트를 처음 맡을 때 모두)에서 엔진은 그 DB의 실행 계약을 본다.
  - 계약 0(한 번도 활성화되지 않음): 지금의 냉기동 절차(백업·계약 활성화·선택과 자동시작 비우기·generation)를 그 프로젝트에 한다. 프로세스가 어떤 재시작으로 떴는지와 무관하다.
  - 계약 1: 사람이 켠 냉기동일 때만 선택·자동시작을 비우고 generation을 올린다. `in-place-binary`가 자식으로 옮긴 냉기동 표시(내부 자식 인자)를 모든 프로젝트로 넓힌 것이다. 자식은 맡은 모든 프로젝트를 이 규칙으로 들인 뒤 엔진 `run.state`에 그 부모 pid의 냉기동 완료(`ColdDone`)를 쓰고, 부모는 그 기록을 본 뒤의 launch(자동 교체·실패 재시도)에는 표시를 넘기지 않는다. 첫 자식이 도중에 죽으면 다음 자식이 표시를 받아 마저 한다.
  - 그 밖(자동 교체·재시도·실행 중 다시 등록된 활성 프로젝트)에는 선택·자동시작·generation을 그대로 두므로, 제거 뒤 다시 등록한 프로젝트는 그 Task를 잇는다.
  - 들이기는 호스트 하나가 차례로 하므로 확인과 초기화가 한 프로젝트 안에서 직렬이다.
- **목록 변경은 엔진에 바로 닿는다.** 등록·제거·경로 변경을 저장한 명령(CLI·콘솔)이 홈 엔진 endpoint에 wake를 보낸다. UI가 꺼져 있어도 닿는다. 엔진은 wake마다 등록 목록을 읽어 들이거나 내보낸다.
- **내보내기는 worker가 끝날 때까지 기다린다.** 목록에서 빠진 프로젝트는 새 시작을 멈추고 작업을 취소한 뒤 모든 worker가 끝나기를 기한 없이 기다린다. 그동안 콘솔은 그 프로젝트를 `내보내는 중`으로 보인다. 모두 끝나면 마지막 기록(열린 run interrupted), Store 닫기 순서다. 다시 등록하면 지금의 재시작처럼 기록에서 잇는다. 그래서 제거·경로 변경은 실행 중 Task가 있어도 거부하지 않고, 콘솔은 제거 확인에 그 프로젝트에서 도는 Task 수를 보인다.
- **맡지 못한 프로젝트는 그 프로젝트만 빠진다.** 저장소가 아니거나 열 수 없음, 프로젝트 `project` 블록 오류, DB 열기·계약 활성화 실패는 맡지 못함이며 사유는 엔진 `run.state`의 프로젝트별 항목과 콘솔 메뉴에 보인다. gate 파일 없음과 gh 인증 실패는 지금처럼 정상 운영이다.
- **PC·계정 단위는 하나다.**
  - provider는 하나이고 `accounts.state`·사용량 관측은 홈 `data/`다. 프로젝트 엔진이 넘기는 cache key·run id 앞에 프로젝트 구분을 붙인다. 옛 키 기록은 7일 만료로 사라진다.
  - 설정은 엔진이 wake마다 한 번 읽어 판본 번호와 함께 모든 프로젝트 엔진에 준다. 각 엔진은 판본이 바뀌었을 때 적용한다. 합친 병렬 한도도 이 판본에서 읽는다.
  - `max_parallel_tasks`는 모든 프로젝트를 합친 수다. 각 프로젝트의 admission은 "합친 한도 − 다른 프로젝트가 쥔 자리"를 자기 한도로 삼아 지금의 우선순위·자리 양보 판단을 그대로 한다. 실제 자리는 attempt job을 띄우는 순간 하나씩(비교 그룹은 그룹 크기만큼 한꺼번에) 엔진의 mutex 아래에서 얻고, job이 끝나거나 띄우지 못하면 돌려준다. 돌려줄 때 모든 프로젝트 엔진을 깨운다.
  - 인증 대기·판정기 401·재빌드·부모·바이너리 revision·맡지 못함 목록은 엔진 `run.state`에, push 실패·touch 대기·로컬 main 갈라짐은 프로젝트 `run.state`에 남는다.
- **재빌드는 실행 바이너리 revision을 가진 등록 프로젝트 하나(소스 프로젝트)만 본다.** Theora 소스 저장소가 등록돼 있을 때만 켜지고, 그런 프로젝트가 둘 이상이면 등록 순서의 첫 프로젝트다. 호스트가 하나뿐이므로 빌드 엔진도 하나다. 교체 대기 시각·3분 상한·안전 판정·취소는 엔진이 한 번에 소유한다. 모든 프로젝트의 새 시작을 보류하고, 결정은 등록 순서대로 모든 프로젝트 엔진의 안전 잠금을 잡은 채 모두 안전하면(또는 3분이 지나면) 모두 표시·취소한 뒤 잠금을 푼다.
- **부모는 프로젝트를 만지지 않는다.** `in-place-binary`대로 부모는 프로세스 감독만 하고, 교체 실패의 수정 Goal은 parent 기록의 `replace_failed`를 읽은 엔진이 소스 프로젝트(실행 바이너리 revision을 가진 등록 프로젝트)에 등록한다. 소스 프로젝트가 없거나 맡지 못하면 WARN만 남긴다. 반복 실패와 회복은 `in-place-binary`의 `restart_failing`·`restart_steady` 알림 그대로다.
- **프로젝트 사이 순서는 두지 않는다.** 프로젝트 안의 Goal 우선순위·자리 양보는 그대로다. 합친 빈자리는 먼저 띄우는 job이 가진다. 독차지 문제가 보이면 그때 분배 규칙을 정한다.
- **콘솔 엔진 메뉴는 엔진 하나를 다룬다.** 켜기·끄기 하나와 UI 재시작, 맡지 못함·내보내는 중인 프로젝트의 이름과 사유다. '다시 확인'은 없다. 사용량 표는 홈 관측을 읽는다.
- **엔진 밖 main 변경은 새 attempt가 반영한다.** 비교가 아닌 Task의 attempt base를 정하는 공통 지점(`attemptHead`)이 upstream 모드에서 fetch한 뒤 읽는다. 새 worktree와 이어받기 모두 이 지점을 지난다. 비교 Task의 고정 base는 그대로다. fetch 실패는 WARN 후 가진 ref다. 손으로 고친 설정은 다음 wake에 읽는다.
- **옛 부모 아래에서는 시작하지 않는다.** 부모 protocol을 3(엔진 하나)으로 올린다(1 = 감독 전용 부모, 2 = 같은 자리 교체, 3 = 엔진 하나). `in-place-binary`가 만든 부모 호환 검사 하나(`checkChildExecution`)가 이를 보고, 모자라면 자식은 아무것도 시작하지 않고 `parent_restart_required`를 남긴 뒤 exit 0한다.
- **전환은 운영자가 모든 Theora 프로세스를 다시 켜는 절차다.** 옛 UI와 다른 프로젝트의 옛 엔진(재빌드가 꺼져 있어 교체되지 않는다)은 자식 교체로 바뀌지 않으므로 자동 전환 코드는 두지 않는다. 운영자는 모든 프로젝트 엔진과 UI를 끄고, 홈의 `theora.exe`로 UI를 띄운 뒤 엔진을 켠다.
- **실행 중 정비 명령은 엔진을 본다.** `events compact`는 프로젝트 `run.lock` 대신 홈 `engine.lock`을 기다리지 않고 잡아 본다. 잡지 못하면(엔진이 켜져 있음) 대상이 등록됐는지와 관계없이 바로 거부한다. 엔진은 제거된 프로젝트도 worker가 끝날 때까지 만지고, 정비 중 등록된 프로젝트를 곧바로 맡을 수 있기 때문이다. 잡으면 정비하는 동안 쥐고 있어 그 사이 엔진이 켜지지 않는다.
- **새 사람용 문구는 번역 표와 함께 들어간다.** 이 Goal이 더하거나 바꾸는 화면·Telegram·받은편지함·CLI 문구는 등록된 `ui-language`의 규칙대로 `lang.Text` id로 쓰고, 같은 Task에서 `core/lang`의 en·ja·zh-Hans·zh-Hant 표에 함께 넣는다. `TestLanguageTables`가 빠진 번역을 검사한다.

확인 방법:

- 리뷰 전 필수(각 Task spec이 실행 명령을 적는다):
  - `TestEngineHost`(cmd/theora, 임시 홈과 등록 프로젝트 둘):
    - 프로젝트 밖 폴더에서 `theora run`이 엔진을 켜고, 두 프로젝트의 선택 Task가 같은 엔진 pid에서 돈다. 두 번째 `theora run`은 홈 잠금을 잡지 못해 바로 거부된다. 옛 잠금 파일이 남아 있어도(쥔 프로세스 없음) 새 부모·자식이 잡는다. 부모만 죽이고 새 `theora run`을 켜면 옛 자식이 `engine.lock`을 쥐고 있으므로 새 자식은 아무것도 시작하지 않고 exit 2하며, 옛 자식이 끝난 뒤에는 정상으로 켜진다.
    - 냉기동은 두 프로젝트의 선택을 비우고, 자동 교체 뒤의 새 자식은 선택을 유지한다. 첫 자식이 냉기동 도중 끝나면 다음 자식이 표시를 받아 마저 하고, 냉기동 완료 기록 뒤의 교체·재시도 자식은 표시를 받지 않는다.
    - UI 없이 CLI로 프로젝트를 등록하면 새 프로세스 없이 그 프로젝트가 계약 1로 들어와 선택 Task가 시작한다. 냉기동 완료 뒤 자식이 끝나고 다음 자식이 뜨기 전에 등록한 새 프로젝트도 계약 0이므로 첫 활성화를 거쳐 들어오며, 선택하지 않은 Task는 시작하지 않는다.
    - 제거하면 그 프로젝트가 내보내는 중을 거쳐 worker가 모두 끝난 뒤 열린 run이 interrupted로 닫히고 Store가 닫힌다. 다시 등록하면 그 Task를 잇는다.
    - 저장소가 아닌 경로는 맡지 못함과 사유가 엔진 `run.state`에 남고 다른 프로젝트는 계속 돈다. gate 파일이 없는 프로젝트는 정상으로 돈다.
    - 설정 저장 뒤 wake 하나로 두 프로젝트 엔진이 같은 판본을 적용한다.
    - 두 프로젝트의 같은 번호 대화가 provider 계정·캐시 기록을 서로 다른 키로 남긴다.
    - protocol 2(직전 Goal의 프로젝트별 부모) 기록 아래의 자식은 작업을 시작하지 않고 exit 0한다.
    - 엔진이 켜져 있으면 등록 여부와 관계없이 `events compact`는 기다리지 않고 거부되고, 엔진이 꺼져 있으면 홈 `engine.lock`을 쥔 채 실행되며 그동안 `theora run`의 자식은 exit 2한다.
    - 교체 자식의 빠른 실패 뒤 다시 뜬 호스트가 소스 프로젝트 DB에 수정 Goal을 등록하고, 소스 프로젝트가 없으면 Goal 없이 WARN만 남긴다. 부모는 어느 프로젝트의 Store도 열지 않는다.
  - `TestSharedSlots`(cmd/theora): 한도 2에서 두 프로젝트에 ready Task 셋이 동시에 admission해도 도는 job은 2를 넘지 않는다. 비교 쌍이 자리 하나만 얻을 수 있으면 아무것도 띄우지 않고 자리를 쥐지 않는다. 한 job이 끝나면 다른 프로젝트의 기다리던 후보가 다른 wake 없이 시작한다. A의 낮은 순위 implement와 B의 Task가 한도 2를 채운 상태에서 A에 높은 순위 후보가 오면 A의 낮은 순위 Task가 양보한다.
  - `TestHostReplace`(cmd/theora): 교체 대기에서 두 프로젝트 모두 새 attempt 시작이 보류된다. 한 프로젝트에 안전하지 않은 attempt가 있으면 3분 전에는 어느 프로젝트도 취소하지 않고, 모두 안전해지면 함께, 3분이 지나면 안전 여부와 무관하게 교체한다. 소스 프로젝트가 아닌 프로젝트의 main 변경은 빌드하지 않는다.
  - core/engine `TestAttemptBaseFetch`: upstream 모드에서 엔진 밖 push 뒤 새 worktree attempt와 이어받는 attempt 모두 push한 head를 base로 쓴다. 비교 Task는 고정 base를 쓴다. core/engine `TestSettingsReload` 표: 같은 판본은 다시 적용하지 않고 다른 판본은 적용한다.
  - `TestConsoleEngine`(cmd/theora, 콘솔 번들 화면 검사 포함): 엔진 메뉴가 엔진 하나의 켜기·끄기와 맡지 못함·내보내는 중 프로젝트, `엔진을 다시 켜야 합니다`를 보이고, 제거 확인에 도는 Task 수가 보인다.
- 착륙 뒤 운영자 단계와 관측(evidence `.theora/evidence/one-engine/`):
  1. 엔진이 `엔진을 다시 켜야 합니다`로 꺼진 것을 확인하고, 켜져 있는 다른 프로젝트 엔진을 옛 콘솔에서 끈다. 모든 프로젝트에 살아 있는 `.theora/data/run.lock`이 없음을 확인한다.
  2. UI를 끄고, igor-theora `.theora/data/accounts.state`를 홈 `data/`로 옮기고, 설치된 `theora.exe`(같은 자리 교체로 이미 새 판)로 UI를 띄운 뒤 엔진을 켠다.
  3. 관측: board-game Task 하나와 igor-theora Task 하나가 같은 엔진 pid로 기록되고, 프로젝트별 `run.lock`·`execution.json`이 생기지 않는다.

## 1. 부족한 것

1. 엔진 진입점이 프로젝트를 요구한다. `dispatch`가 `run` 전에 프로젝트 설정을 읽고, `startRun`·`runEngine`·`checkedRunDeps`·`assembleRunDeps`·`serveChild`가 `cfg.Project` 하나로 만들며, 감독 부모(`runParent`·`superviseChildren`)·`acquireLock`·`openExecutionPort`·`publishExecutionEndpoint`·`childSignals`·`parentHalt`와 상태 파일(state.go `readRunState`·`writeParentState`, ui.go `uiRunState`)이 그 경로에 묶인다. `events compact`(events.go `eventsCompact`)는 프로젝트 `run.lock`으로 실행 중을 판정한다.
2. 실행 중 프로젝트 참가·이탈과 일하는 프로세스의 소유가 없다. 엔진은 등록 목록을 읽지 않고, 냉기동은 `in-place-binary` 뒤로 자식이 자기 프로젝트 하나에 대해 하고, 프로젝트 소유는 그 프로젝트 `run.lock`의 pid 판정이다. 목록 변경 신호는 UI 허브로만 간다(`projectRegistryUpdate` → `sendChange`).
3. 프로젝트 준비 실패가 엔진 전체를 끝낸다(`assembleRunDeps`의 저장소·store·역할 검사 오류).
4. 이탈 정리가 프로세스 종료에 기댄다. `Engine.stop`은 30초 뒤 worker 합류 없이 반환하고, 그 뒤는 프로세스 종료가 정리한다.
5. provider 상태가 프로젝트마다고 키가 프로젝트 안의 id다. `newFileProviderAt`의 `statePath`, `useStore`의 프로젝트 Store, `accountRequest`·`previousTarget`이 찾는 `CacheKey`/`RunID`(designer.go `design-chat:<id>`, brief.go `briefing:<id>`, stages.go·lanes.go·maestro.go의 Goal/Task 키). 콘솔 사용량(`consoleQuotas`, `console_accounts.go`)도 프로젝트 Store·파일을 읽는다.
6. 설정 변경 감지기가 한 소비자용이다. `settingsReader.reload`는 같은 hash에 nil을 돌려주고 `Engine.reloadSettings`는 nil이면 적용하지 않는다.
7. 병렬 한도 확인·점유 확정·양보 판단이 엔진마다다. `admit`은 자기 점유와 설정 한도를 `priorityAdmission`에 넘기고, 실제 시작(`startCandidates`/`startEligible`, 비교 그룹은 compare.go `startCandidates`)과 분리돼 있다.
8. 재빌드·교체 결정이 엔진마다다(`initRebuild`, `checkRebuild`, `switchAttempts`, `canSwitchAttempt`, `readWorkersActive`, 각자 `ErrRestartInto` 반환).
9. 교체 실패의 수정 Goal 등록이 엔진 하나·프로젝트 하나를 전제한다(`in-place-binary`가 옮긴 등록 경로가 그 엔진의 자기 프로젝트에 쓴다).
10. 엔진 관찰 상태가 프로젝트 `run.state` 한 snapshot에 섞인다(`runState`, `writeStateLocked`).
11. '다시 확인'이 엔진 밖 main 반영의 유일한 길이다(`/engine/reload`, `runtime/reload`, `Engine.Reload`·`reloadMain`, 메뉴). attempt base는 fetch하지 않는 `goalHead`를 `attemptHead`로 읽는다(`freshTree`, 이어받기의 `mergeIfMoved`).
12. 콘솔이 프로젝트별 엔진을 본다(`consoleEngine`, `consoleExecutionReady`·`consoleExecutionStore`, `/engine/start`·`/engine/stop` 대상, 24-projects.js 메뉴, 62-dialogs.js `askProjectRemove`, `projectBusy`).
13. 엔진 로그에 프로젝트 구분이 없다.
14. DESIGN이 프로젝트별 엔진을 정본으로 적는다(§1.1·§1.3, §4.5, §5(엔진 자료 위치), §8, §10, §15.1–§15.6, §18, TESTS.md).

## 2. 설계

- **엔진 이음새(core/engine, `engine-seams`).** 기본값이 지금 동작인 이음새를 두고 cmd 쪽 최소 호출자만 맞춘다.
  - `Deps.Slots`: `Available()`(이 프로젝트의 admission 한도), job을 띄우기 직전 `Take(n)`(all-or-nothing)과 job 종료·띄우기 실패 때 `Give(n)`. nil이면 지금처럼 설정 한도만 본다.
  - `Deps.Reload`가 `(Settings, version)`을 돌려주고 엔진은 마지막 적용 판본과 다를 때 적용한다.
  - `switchAttempts`를 안전 잠금·판정 / 표시·취소 / 잠금 해제 단계 메서드로 나누고, `Deps.Switch`가 있으면 교체 대기·결정을 그쪽이 소유한다. 없으면 지금처럼 자기 결정이다.
  - `Deps.ProjectKey`를 provider에 넘기는 cache key·run id 앞에 붙인다. 빈 값이면 지금과 같다.
  - `run.state` 쓰기를 엔진 몫과 프로젝트 몫으로 나누고, `Deps.HostState`가 있으면 엔진 몫을 그쪽에 쓴다.
  - `Engine.Leave(ctx)`: 새 시작을 멈추고 작업을 취소한 뒤 worker 합류까지 기한 없이 기다리고 마지막 기록을 한다(`stop`의 단계를 재사용하되 30초 상한 없이).
  - `attemptHead`가 비교 Task가 아니고 upstream 모드면 `refreshMain`으로 fetch한 뒤 `goalHead`를 읽는다. `Engine.Reload`·`reloadMain`은 호출자가 남아 있으므로 이 Task에서는 지우지 않는다.
- **호스트 본체(cmd/theora, `host-core`).** 아직 진입점에 연결하지 않은 호스트 타입과 그 계약 테스트다(이 Task가 착륙해도 운영 동작은 바뀌지 않는다).
  - 정규화한 경로를 키로 프로젝트 엔진 표, 들이기(Store·Git·Hosting·gate·line budget·goal 등록으로 `engine.Deps` → 위 최초 활성화 규칙 → `engine.New`·`Run`, 실패는 맡지 못함), 내보내기(`Leave` → Store 닫기), wake마다 설정 판본·등록 목록 반영·모든 엔진 `Wake`.
  - 자리 장부(`Available`·`Take`·`Give`, mutex 하나), 교체 결정자(소스 프로젝트 판정, 대기 시각·3분 상한, 등록 순서 잠금·판정·표시·취소·해제), 엔진 `run.state` 기록자, provider 하나(홈 `accounts.state`, 홈 `data/core.sqlite3`의 quota 행)와 `ProjectKey`, 프로젝트 logger의 `project` 속성.
  - 냉기동 절차는 `in-place-binary`가 자식으로 옮긴 함수를 프로젝트마다 부른다. 홈 경로는 `theora-home`이 정한 `~/.theora`다.
- **연결(cmd/theora, `host-wire`).** 진입점과 콘솔을 호스트로 바꾸고 protocol을 올린다.
  - `theora run`을 설정 없이 도는 명령으로 옮기고, 부모·자식·`run.lock`·endpoint·신호·엔진 `run.state`·`parentHalt`·상태 파일 읽기와 쓰기·UI의 run 상태 읽기를 홈 경로로 쓴다. 부모는 `parent.lock`을 쥐고 자식은 홈 `engine.lock`을 쥔다(pid 기반 `acquireLock`·`checkParent` 중복 판정을 대신한다). 부모 protocol 3이며, 부모는 프로젝트를 만지지 않고 내부 자식 인자로 냉기동 표시만 넘긴다. `events compact`는 홈 `engine.lock`으로 실행 중을 판정한다.
  - 교체 실패의 수정 Goal은 호스트가 소스 프로젝트에 등록한다.
  - `projectRegistryUpdate`는 저장 뒤 홈 엔진 endpoint에 wake를 보낸다.
  - 콘솔: `consoleEngine`은 엔진 `run.state` 하나와 맡지 못함·내보내는 중 목록, `parent_restart_required`를 읽는다. `/engine/start`·`/engine/stop`은 대상 프로젝트를 받지 않는다. 실행 선택 요청 준비 판정은 홈 엔진과 그 프로젝트가 맡겨졌는지로 본다. 사용량은 홈 관측을 읽는다. `/engine/reload`·`runtime/reload`·`Engine.Reload`·`reloadMain`·메뉴 버튼을 지운다. 제거 확인은 도는 Task 수를 보이고 `projectBusy`는 그 프로젝트에서 띄운 UI만 본다.

## 3. 하지 않는 것

- 프로젝트 사이 Goal 우선순위·합친 실행 큐·자리 분배 규칙.
- 프로젝트 DB·worktree·gate·병합 직렬화의 통합.
- `theora ui`의 시작 프로젝트 문맥(Telegram·넘김 대화 범위) 변경.
- 실행 계약 0 경로 정리, 설계 대화·비서·Telegram의 프로젝트 범위 변경, 파일 변경 감시.
- 옛 위치를 읽는 이행 코드.

## 4. Task

### engine-seams

부족한 것 4–8, 10, 11의 engine 쪽과 14의 §4.5·§15.4·§15.5. 변경 허용 경로:

- `core/engine/types.go`
- `core/engine/scheduler.go`
- `core/engine/execution.go`
- `core/engine/compare.go`
- `core/engine/rebuild.go`
- `core/engine/run_state.go`
- `core/engine/settings.go`
- `core/engine/inherit.go`
- `core/engine/stages.go`
- `core/engine/lanes.go`
- `core/engine/maestro.go`
- `core/engine/designer.go`
- `core/engine/brief.go`
- `core/engine/contract_run_state_test.go`
- `core/engine/contract_execution_test.go`
- `core/engine/contract_settings_reload_test.go`
- `core/engine/contract_attempt_base_fetch_test.go`(새 파일)
- `core/engine/contracts_test.go`
- `cmd/theora/settings_reload.go`
- `cmd/theora/run.go`
- `docs/core/design/04-execution.md`
- `docs/core/design/15-engine.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §4.5·§4.7·§4.10, §9, §15.2–§15.5. 완료 조건: `TestAttemptBaseFetch`, core/engine `TestSettingsReload`와 기존 engine 계약이 통과한다(이음새가 nil이면 동작이 같다). 생산 코드는 약 280줄로 본다.

### host-core

부족한 것 2–5, 7–10, 13의 호스트 본체. `engine-seams` 뒤. 진입점에 연결하지 않으므로 운영 동작은 바뀌지 않는다. 변경 허용 경로:

- `cmd/theora/engine_host.go`(새 파일)
- `cmd/theora/engine_host_slots.go`(새 파일)
- `cmd/theora/engine_host_replace.go`(새 파일)
- `cmd/theora/engine_host_contract_test.go`(새 파일)
- `cmd/theora/contracts_test.go`
- `cmd/theora/execution_contract.go`
- `cmd/theora/run.go`
- `cmd/theora/quota_skip.go`
- `cmd/theora/account_state.go`
- `core/lang`
- `core/engine/rebuild.go`(교체 안전 검사의 종료 상태, 2026-10-24 승인)
- `core/engine/contract_run_state_test.go`(그 회귀 행)
- `docs/core/TESTS.md`

읽을 절: DESIGN §4.5·§4.10, §8, §15.1–§15.4. 완료 조건: 호스트를 직접 만들어 검사하는 `TestSharedSlots`, `TestHostReplace`와 `TestEngineHost`의 들이기·내보내기·맡지 못함·설정 판본·provider 키 행이 통과한다. 생산 코드는 약 300줄로 본다.

### host-wire

부족한 것 1, 2의 신호, 9, 11의 삭제, 12와 14의 §1·§5·§8·§10·§15·§18. `host-core` 뒤. 변경 허용 경로:

- `cmd/theora`
- `core/engine/scheduler.go`
- `core/lang`
- `docs/core/design/01-scope.md`
- `docs/core/design/03-budgets.md`(accounts.state·사용량 관측 위치 문장, 2026-10-25 승인)
- `docs/core/design/04-execution.md`(Tick의 reloadMain 문장, 2026-10-25 승인)
- `docs/core/design/05-storage.md`
- `docs/core/design/08-providers.md`
- `docs/core/design/10-cli.md`
- `docs/core/design/11-config.md`(계정 상태·사용량 관측 위치 문장, 2026-10-25 승인)
- `docs/core/design/15-engine.md`
- `docs/core/design/18-console.md`
- `docs/core/OPERATOR-BRIEF.md`(accounts.state·사용량 관측 위치 문장, 2026-10-25 승인)
- `docs/core/TESTS.md`

읽을 절: DESIGN §1, §4.10, §5, §8, §10, §15, §18. 완료 조건: `TestEngineHost` 전체, `TestConsoleEngine`, `TestConsoleExecution`, `TestLanguageTables`가 통과한다. 생산 코드는 약 340줄(진입점·부모·신호·잠금 약 140, 홈 endpoint로 바뀌는 wake 소비자(console_events.go `watchTicks`, console_priority.go, tasks.go, goal_stop.go, run_control.go, compare.go, account_switch.go, telegram*.go 등)의 홈 인자 약 60, 콘솔 약 120, 삭제 다수)로 본다. 이 소비자들이 cmd/theora 전반에 있으므로 허용 경로와 touches는 디렉터리 단위다.
