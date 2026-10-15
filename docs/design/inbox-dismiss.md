# 받은편지함 알림을 지우고 카드를 왼쪽에 맞춘다 (inbox-dismiss)

콘솔 머리줄의 받은편지함(종 버튼)에서 알림마다 오른쪽 위 `×`로 그 알림을 지우고, 맨 위 `모두 지우기`로 보이는 알림을 한 번에 지운다. 지운 알림은 같은 사건이 남아 있는 동안 다시 나오지 않고, 새 사건(새 질문, 다음 구조 단계, 다시 멈춘 엔진)은 다시 나온다. 모든 카드의 글이 받은편지함 왼쪽 같은 선에서 시작한다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-15, 운영 세션, 받은편지함 스크린샷과 함께).** "구조검토가 child처럼 들어가는것, 알림에서 지울 수 없는것 두가지를 좀 수정하고싶네."

**관측할 결과.** 운영 세션이 1280×800 창에서 잰 지금 값과, CSSOM으로 규칙을 임시로 넣어 잰 바뀐 뒤 값이다.
- 카드 정렬: 지금은 같은 받은편지함 안의 카드 네 개(구조 검토 3, 자가개선 1)의 첫 글자 x가 907·931·960·907이다. 짧은 카드일수록 오른쪽으로 들어가 앞 카드의 자식처럼 보인다. 바뀐 뒤에는 넷 다 907이다.
- 지우기: 알림마다 `×` 버튼(aria-label `알림 지우기`)이 있고 누르면 그 알림이 사라지고 종 버튼의 수가 하나 준다. 알림이 하나라도 있으면 맨 위에 `알림` 머리와 `모두 지우기` 버튼이 있고 누르면 그때 보이던 알림이 모두 사라진다. 콘솔을 새로 열거나 UI를 재시작해도 지운 알림은 다시 나오지 않는다. 같은 Task가 새 질문으로 다시 멈추거나, 같은 패키지가 다음 줄 수 단계를 넘거나, 엔진이 다시 멈추면 그 알림은 새로 나온다.
- 바뀌지 않는 것: 알림을 지워도 Task 상태·질문·retro 카드·구조 단계·Telegram 자동 알림은 그대로다. 보드의 blocked 표시와 Task 상세의 답변 칸도 그대로다. Telegram `/status`는 같은 snapshot을 쓰므로 받은편지함 수와 질문 요약에 지운 알림이 빠진다(콘솔 받은편지함과 같은 목록).

**확인 방법.**
1. 테스트: 3절의 완료 조건.
2. 착륙 뒤 운영 확인 (브라우저, UI 재시작 뒤): 받은편지함을 열어 카드 첫 글자 x가 같은지 본다. 구조 검토 카드 하나를 `×`로 지우고 수가 주는지, 새로고침 뒤에도 없는지 본다. `.theora/data/inbox-dismissed.json`에 key 하나가 있는지 본다. dark 테마에서도 `×`와 머리줄을 본다. `모두 지우기`는 운영자가 원할 때 누른다(지운 뒤 되돌리는 기능은 없다).

## 1. 부족한 것

1-1. **카드 글이 가운데로 몰린다.** `cmd/theora/console/console.css` 5행 공통 `button,.btn{…display:inline-flex;align-items:center;justify-content:center;…}`가 모든 button에 `justify-content:center`를 준다. 8행 `.inbox-item{display:grid;gap:2px;width:100%;…}`는 grid로 바꾸지만 `justify-content`를 덮지 않는다. grid 열이 내용 너비(가장 긴 줄)로 잡히고 버튼 안 가운데에 놓이므로, 긴 줄이 없는 카드일수록 글 전체가 오른쪽으로 들어간다. 자가개선 카드는 본문이 길어 열이 가득 차서 왼쪽에 붙는다. `<a class="inbox-item">`·`<div class="inbox-item">`은 공통 button 규칙을 받지 않아 문제가 없다. DOM은 중첩되지 않았다(운영 세션이 `#inbox` innerHTML로 확인: 카드 넷이 모두 `#inbox`의 직계 자식).

1-2. **알림을 지울 수 없다.** 받은편지함 행은 snapshot마다 상태에서 새로 만든다(`cmd/theora/console_snapshot.go` `consoleSnapshot` 75–87행: Maestro 결정·escalate, blocked·needs_input Task(`consoleBoardRows` 106행), 구조 단계(`console_structure.go`), 열린 retro 카드(`console_retro.go`), 엔진 정지·auth_paused·push_failed(`consoleSystemInbox`)). 구조 단계와 retro 카드는 다른 상태가 바뀌기 전에는 사라지지 않고, 콘솔에는 행을 숨기는 상태도 요청도 없다. `cmd/theora/console/console.js` `paintInbox`(229–247행)에도 지우기 버튼이 없다.

## 2. 설계

**판단.** 지우기는 받은편지함에서 감추는 것이며 원래 상태(Task·retro 카드·구조 단계)를 바꾸지 않는다. 행마다 그 사건을 가리키는 key를 두고, 지운 key 목록을 콘솔 데이터 파일 하나에 둔다(계정 프로필 캐시 `.theora/data/account-profiles.json`과 같은 자리·같은 쓰기 방식). 목록은 지금 받은편지함에 있는 행의 key만 남겨 끝없이 자라지 않는다. 지우기는 브라우저가 아니라 서버에 두어 다른 창·UI 재시작 뒤에도 같다.

**사건 key.** 행이 이미 `key`를 가지면(엔진 정지 `engine-stopped:<stopped_at>`, Telegram 알림과 같은 값) 그대로 쓴다. 나머지는 kind·id·goal·task·run·text와 발생값의 sha256 앞 8바이트(hex 16자)다. 발생값은 행마다 다르다.
- blocked·needs_input(Task 행에서 만든 알림): 그 Task의 **maestro가 아닌 stage의 마지막 run id**(상태 무관). 행의 `at`은 `tasks.updated_at`이라 제목·spec 수정(`core/store/goal_update.go` 101행)에도 움직이고 초 단위라 같은 초의 재발생을 못 가른다. Task가 다시 막히려면 retry·답변·예산 승인 뒤 새 attempt 진행이 있어야 하고, 그 진행은 prepare·implement·gate·review·merge 같은 Task 작업 run을 연다(실패든 성공이든). 그래서 새로 막히면 이 값이 커진다. Maestro run은 Task 작업이 아니라 막힘을 다루는 감독 run이라 성공·실패 모두 제외한다(질문을 지운 뒤 Maestro가 provider 실패로 끝나도 같은 사건이다). 제목 수정은 run을 만들지 않는다. run이 없으면 0이다. 한계: 새 attempt가 run을 하나도 열지 못하고(`openStage` 자체 실패) 같은 사유로 다시 막히면 같은 사건으로 본다. 그때도 Task는 보드에 blocked로 남는다.
- 나머지(Maestro 결정·escalate·구조 단계·retro·auth_paused·push_failed): 행의 `at`. Maestro 행은 `run`(그 Maestro run id), 구조 단계는 단계 기록 시각과 text(줄 수·단계), retro는 카드 `id`가 사건을 가른다.

**console.css.**
- 8행 `.inbox-item{display:grid;gap:2px;width:100%;text-align:left;margin:0;padding:8px 10px;height:auto;background:transparent;border:0;border-radius:8px;white-space:normal}`를 다음으로 바꾼다. `justify-content:stretch`가 grid 열을 카드 너비로 펴고, 오른쪽 36px은 `×` 자리다.
  ```css
  .inbox-item{display:grid;justify-content:stretch;gap:2px;width:100%;text-align:left;margin:0;padding:8px 36px 8px 10px;height:auto;background:transparent;border:0;border-radius:8px;white-space:normal}
  ```
- 같은 8행 끝(`.inbox-time{…}` 뒤)에 다음을 더한다.
  ```css
  .inbox-head{display:flex;align-items:center;justify-content:space-between;gap:8px;padding:2px 4px 6px 10px}.inbox-row{position:relative}.inbox-dismiss{position:absolute;top:6px;right:6px;width:26px;height:26px;color:var(--muted)}.inbox-dismiss:hover{color:var(--text)}
  ```
  `.inbox-dismiss`는 `icon-btn` class도 받는다(`.icon-btn{width:30px;height:30px;padding:0}`, 뒤의 `.inbox-dismiss` 규칙이 같은 구체성에서 나중이라 26px가 이긴다). 예산 승인 버튼(`V.actionButton('예산 승인','grant',…)`)은 카드 뒤 같은 `.inbox-row` 안에 그대로 붙어 카드 아래에 놓인다.

**새 `cmd/theora/console_inbox.go`.**
```go
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

var (
	consoleInboxDismissing sync.Mutex // one /inbox/dismiss read-modify-write at a time
	consoleInboxFile       sync.Mutex // Windows cannot rename over a file another snapshot is reading
)

// Dismissed inbox keys sit beside the account profile cache. Only keys of rows
// still in the inbox are kept, so the list never outgrows the inbox.
func consoleInboxPath(project string) string {
	return filepath.Join(project, ".theora", "data", "inbox-dismissed.json")
}

// A key names one occurrence: a new question, the next line step or a new stop has a new key.
func consoleInboxKey(n consoleRow, occurrence any) string {
	if key, ok := n["key"].(string); ok && key != "" {
		return key
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%v\x00%v\x00%v\x00%v\x00%v\x00%v\x00%v", n["kind"], n["id"], n["goal"], n["task"], n["run"], n["text"], occurrence)))
	return hex.EncodeToString(sum[:8])
}

// Task notices carry tasks.updated_at, which any Task edit moves; the latest Task-work run names the stop.
// Maestro runs supervise the stop rather than cause it, so they never make a dismissed stop new.
func consoleInboxOccurrence(ctx context.Context, s *store.Store, n consoleRow) (any, error) {
	if n["kind"] != "blocked" && n["kind"] != "needs_input" {
		return n["at"], nil
	}
	goal, _ := n["goal"].(string)
	task, _ := n["task"].(string)
	runs, err := s.Runs(ctx, graph.TaskRef{GoalID: goal, ID: task}, nil)
	if err != nil {
		return nil, err
	}
	last := int64(0)
	for _, run := range runs {
		if run.Stage != "maestro" {
			last = run.ID
		}
	}
	return last, nil
}

func consoleInboxRead(project string) ([]string, error) {
	consoleInboxFile.Lock()
	data, err := os.ReadFile(consoleInboxPath(project))
	consoleInboxFile.Unlock()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var keys []string
	if json.Unmarshal(data, &keys) != nil {
		slog.Warn("ignore invalid inbox dismiss list", "file", consoleInboxPath(project))
		return nil, nil
	}
	return keys, nil
}

func consoleInboxWrite(project string, keys []string) error {
	data, _ := json.Marshal(keys)
	path := consoleInboxPath(project)
	temp := path + ".tmp"
	consoleInboxFile.Lock()
	defer consoleInboxFile.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}

func consoleInboxHide(ctx context.Context, s *store.Store, d *consoleData, project string) error {
	keys, err := consoleInboxRead(project)
	if err != nil {
		return err
	}
	hidden := map[string]bool{}
	for _, key := range keys {
		hidden[key] = true
	}
	shown := d.Inbox[:0]
	for _, n := range d.Inbox {
		occurrence, err := consoleInboxOccurrence(ctx, s, n)
		if err != nil {
			return err
		}
		key := consoleInboxKey(n, occurrence)
		n["key"] = key
		if hidden[key] {
			d.dismissed = append(d.dismissed, key)
			continue
		}
		shown = append(shown, n)
	}
	d.Inbox = shown
	return nil
}

func (c *consoleControl) inboxDismiss(ctx context.Context, data []byte, s *store.Store) (consoleRow, int, error) {
	var input struct {
		Keys []string `json:"keys"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if len(input.Keys) == 0 {
		return nil, 400, errors.New("keys required")
	}
	consoleInboxDismissing.Lock()
	defer consoleInboxDismissing.Unlock()
	d, err := consoleSnapshot(ctx, s, c.project)
	if err != nil {
		return nil, 500, err
	}
	shown := map[string]bool{}
	for _, n := range d.Inbox {
		shown[n["key"].(string)] = true
	}
	keys := append([]string{}, d.dismissed...)
	for _, key := range input.Keys {
		if shown[key] {
			keys = append(keys, key)
			delete(shown, key)
		}
	}
	if err := consoleInboxWrite(c.project, keys); err != nil {
		return nil, 500, err
	}
	return consoleRow{"dismissed": len(keys)}, 200, nil
}
```
- 파일 읽기와 교체는 같은 `consoleInboxFile` 잠금 안에서만 한다. Windows의 `os.ReadFile`은 DELETE 공유 없이 열므로 읽는 동안 `os.Rename`이 sharing violation으로 실패할 수 있고, 잠금이 둘을 갈라 놓는다. dismiss끼리는 `consoleInboxDismissing`이 snapshot → 쓰기를 한 번에 하나씩 하게 해 두 창의 지우기가 서로의 key를 덮지 않는다. 콘솔 process는 project마다 하나라 package 잠금이면 된다.
- blocked·needs_input 행마다 `s.Runs`를 한 번 부른다. 받은편지함의 Task 알림은 막힌 Task 수만큼이라 적다.
- 지금 받은편지함에 없는 key(그 사이 사라진 행, 이미 지운 행)는 무시하고 200이다. 그래서 `모두 지우기`와 상태 변화가 겹쳐도 실패하지 않는다.
- 깨진 파일은 경고만 남기고 빈 목록으로 본다(지운 알림이 다시 보일 뿐 snapshot은 실패하지 않는다). 다음 지우기가 파일을 새로 쓴다.

**console_snapshot.go.**
- `consoleData`(20–31행)의 `Judge` 필드 뒤에 다음을 더한다.
  ```go
  // dismissed holds keys of inbox rows hidden by /inbox/dismiss; not part of the JSON.
  dismissed []string
  ```
- `consoleSnapshot`의 `consoleSystemInbox(&d)`(87행)와 `return d, nil` 사이에 다음을 넣는다.
  ```go
  if err := consoleInboxHide(ctx, s, &d, project); err != nil {
  	return d, err
  }
  ```

**console_write.go.**
- `consoleWritePath`의 case 목록 끝(`"/ui/stop"` 뒤)에 `"/inbox/dismiss"`를 더한다.
- `action`의 switch 첫 case 앞에 다음을 더한다.
  ```go
  case "/inbox/dismiss":
  	return c.inboxDismiss(ctx, data, s)
  ```
  성공하면 `write`가 이미 `c.signals.publish(1)`을 불러 열린 콘솔이 snapshot을 다시 받는다.

**console.js.**
- `paintInbox`(229행)에서 `$('inbox').innerHTML=d.inbox.map(n=>{`를 `const items=d.inbox.map(n=>{`로 바꾸고, 마지막 줄 `}).join('')||V.empty('볼 것이 없습니다');`를 다음 두 줄로 바꾼다. 카드별 return 줄은 그대로다.
  ```js
  }).map((item,i)=>`<div class="inbox-row">${item}<button class="icon-btn inbox-dismiss" data-action="inbox-dismiss" data-key="${V.esc(d.inbox[i].key)}" aria-label="알림 지우기" title="알림 지우기">×</button></div>`).join('');
  $('inbox').innerHTML=items?`<div class="inbox-head"><strong>알림</strong><button class="btn" data-action="inbox-dismiss-all">모두 지우기</button></div>${items}`:V.empty('볼 것이 없습니다');
  ```
- `sendAction`의 첫 줄 `if(action==='retro-run')return post('/retro/run',{});` 다음에 다음을 넣는다.
  ```js
  if(action==='inbox-dismiss')return post('/inbox/dismiss',{keys:[button.dataset.key]});
  if(action==='inbox-dismiss-all')return post('/inbox/dismiss',{keys:state.snapshot.inbox.map(n=>n.key)});
  ```
- `writeAction`의 `else if(!result?.url)$('notice').textContent=action==='ui-restart'?'UI 재시작 중…':'저장되었습니다.';`를 `else if(!result?.url && !action.startsWith('inbox-'))$('notice').textContent=action==='ui-restart'?'UI 재시작 중…':'저장되었습니다.';`로 바꾼다. 지운 알림이 사라지는 것이 결과라 `저장되었습니다.` 안내를 띄우지 않는다.
- 클릭은 기존 문서 click 위임(`event.target.closest('[data-action]')` → `writeAction`)이 받는다. `×`는 카드 버튼의 형제라 카드의 `data-action`·`data-task`를 부르지 않는다.

**docs/core/design/03-budgets.md (DESIGN §3.1).** 7행 끝 문장 `단계값은 설정이 아닌 상수이고 카드 닫기 버튼은 없다.`를 `단계값은 설정이 아닌 상수다. 카드는 받은편지함의 ×로 감출 수 있고 감춰도 구조 단계 기록과 Telegram 알림은 그대로다 ([inbox-dismiss](../../design/inbox-dismiss.md)).`로 바꾼다.

**바꾸지 않는 것.** 받은편지함 행을 만드는 함수들(Maestro·Task·구조·retro·시스템), Telegram 자동 알림(`telegram_notices.go`, 엔진 정지 key `engine-stopped:<at>` 포함), retro 카드 상태, `/api/snapshot`의 다른 필드. `inbox` 행에는 `key` 필드가 더해진다(엔진 정지 행은 원래 key 그대로).

## 3. Task

1. **`inbox-dismiss` — 받은편지함 알림을 하나씩·모두 지우고 카드 글을 왼쪽에 맞춘다** — 2절. 완료 조건:
   - `TestConsoleInboxDismiss` (`cmd/theora`, 새 `console_inbox_dismiss_test.go`. 하위 test 이름은 괄호 안):
     - (`hide`) `projectStore`·`seedTask`·`consoleNeedsInput(t,s,ref,"Which?",1)`로 needs_input 행 하나를 만든다. `consoleInboxOf`의 행 하나에 길이 16인 `key`가 있다. `uiHandler(s, dir, "127.0.0.1:1234", "127.0.0.1:1")`에 `consolePost`로 `/inbox/dismiss` `{"keys":[<key>]}` → 200. 그 뒤 `consoleInboxOf`가 빈 목록이고, `.theora/data/inbox-dismissed.json`을 읽어 `[]string{<key>}`와 같다. 같은 key와 `"unknown"`을 함께 다시 보내면 200이고 파일은 여전히 `[]string{<key>}`다.
     - (`same-stop`) 지운 뒤 같은 Task에 stage `maestro` run 둘을 `finishConsoleMaestro`와 같은 방식(`s.StartRun`, `s.FinishRun(…, "succeeded", "", …)`)으로 하나는 성공, 하나는 `s.FinishRun(…, "failed", graph.ProviderUnavailable, …)`로 실패로 끝내도 행은 숨겨진 채다. `consoleInboxKey`에 같은 행을 `at`만 바꿔 같은 발생값으로 주면 key가 같다(제목 수정으로 `updated_at`만 움직인 경우).
     - (`new-stop`) 지운 뒤 (Task 작업 run이 새로 열리므로) `s.Answer(ctx, ref, "use text", "human")` → `AttemptStarted` → `consoleFailRun(t,s,"t","implement",2,graph.NeedsInput)` → `AttemptFailed`(NeedsInput, 같은 질문 `"Which?"`, MaxAttempts 1)로 다시 막으면 행이 다른 key로 다시 보인다(새 failed run).
     - (`prune`) 파일을 `["stale"]`로 덮어쓰면 행이 보이고, 그 key를 지우면 파일이 `[]string{<key>}`다.
     - (`invalid`) `{"keys":[]}`와 `{"keys":["x"],"extra":1}`는 400이다. 파일 내용을 `{`로 깨뜨려도 `/api/snapshot`은 200이고 행이 보인다.
     - (`engine-key`) `consoleInboxKey(consoleRow{"kind":"engine_stopped","key":"engine-stopped:A"}, "A")`는 `engine-stopped:A`다.
     - (`concurrent`) 행이 있는 상태에서 goroutine 8개가 20번씩 번갈아 `/api/snapshot` GET과 그 행 key의 `/inbox/dismiss` POST를 보내면 모든 응답이 200이다(읽기·교체 경합 회귀).
   - `TestConsoleInboxKey` (같은 파일): 같은 행·같은 발생값이면 같은 key, 발생값만 다르거나 `text`만 다르면 다른 key, 길이는 16이다.
   - `TestConsoleInboxDismissAssets` (같은 파일, 제공된 `console.css`·`console.js` 텍스트 검사):
     - `console.css`에 2절의 `.inbox-item{display:grid;justify-content:stretch;gap:2px;width:100%;text-align:left;margin:0;padding:8px 36px 8px 10px;` 규칙과 `.inbox-row{position:relative}`, `.inbox-dismiss{position:absolute;top:6px;right:6px;width:26px;height:26px;` 규칙이 있고 `.inbox-item{display:grid;gap:2px;`는 없다.
     - `paintInbox` 본문(`function paintInbox`부터 다음 `\nfunction `까지)에 `const items=d.inbox.map(n=>{`, `data-action="inbox-dismiss" data-key="${V.esc(d.inbox[i].key)}" aria-label="알림 지우기"`, `data-action="inbox-dismiss-all">모두 지우기</button>`, `:V.empty('볼 것이 없습니다')`가 이 순서로 나온다.
     - `sendAction` 본문(`async function sendAction`부터 `\ndocument.addEventListener('click'`까지)에 `post('/inbox/dismiss',{keys:[button.dataset.key]})`와 `post('/inbox/dismiss',{keys:state.snapshot.inbox.map(n=>n.key)})`가 있다.
   - 기존 단언 갱신: `console_tidy_test.go` `TestConsoleEngineActionWaits`(61행)의 `"else if(!result?.url)$('notice').textContent=action==='ui-restart'?'UI 재시작 중…':'저장되었습니다.';"`를 `"else if(!result?.url && !action.startsWith('inbox-'))$('notice').textContent=action==='ui-restart'?'UI 재시작 중…':'저장되었습니다.';"`로 바꾼다.
   - 기존 테스트는 그대로 통과해야 한다: `stop_notice_test.go` `TestConsoleEngineStoppedInbox`(엔진 정지 행 key `engine-stopped:<at>` 유지), `console_retro_test.go` `checkRetroChatWiring`(카드 return 줄과 `nested card control` 검사), `console_inbox_test.go`, `console_structure_test.go`(행 필드는 필요한 key만 비교한다), `console_shell_test.go`의 `볼 것이 없습니다` 검사, DESIGN 문서를 파싱하는 테스트.
   - 변경 허용 경로: `cmd/theora/console/console.css`, `cmd/theora/console/console.js`, 새 `cmd/theora/console_inbox.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_write.go`, 새 `cmd/theora/console_inbox_dismiss_test.go`, `cmd/theora/console_tidy_test.go`, `docs/core/design/03-budgets.md`. touches: 같은 여덟 경로.

Task가 하나라 goal-review는 붙지 않는다.
