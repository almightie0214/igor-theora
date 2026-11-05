---
description: 설정의 계정 추가 dialog가 공급자별 구독/API 한 줄 선택과 API 키 단계로 나뉘는 구조, 단일 제출·IME·출발 dialog 귀속·필드 오류 규칙, 계정 행의 다시 로그인과 seq 기반 완료 판정
---

# 계정 추가 dialog: 구독과 API 키 단계

설계는 `docs/design/chat-surface-density.md` §5(`account-steps` Task), 정본은 `docs/core/design/18-console.md` §18.9(계정 추가 문단)이고 모양은 `docs/core/ui-design-standard.md` §5.7·§5.11이다. 계정 표와 순서·사용량은 [[providers-and-accounts]]와 `18-console.md`가 다루며 이 페이지는 `+ 계정 추가`를 눌러 열리는 modal과, 같은 `provider-connect` 동작을 쓰는 계정 행의 `다시 로그인`을 설명한다. 계정 추가 dialog 자체의 서버 키 확인·저장(`/provider/key`)과 로그인(`/provider/connect`) 계약은 바꾸지 않았고, `/provider/connect`의 선택 필드 `account`는 아래 "거부 계정 다시 로그인" 절에 있다. 이 위키는 코드를 읽었고 실제 브라우저·Edge·IME·터치 관찰은 하지 못했다(설계상 착륙 뒤 운영자 몫).

## 두 단계 화면

코드는 `cmd/theora/console/views.js.d/34-accounts.js`의 `accountDialog()`(마크업)와 `console.js.d/62-dialogs.js`의 `accountDialog(opener)`(열기·이벤트), 단계 함수 `accountKeyStep`·`accountKeyVisible`·`accountKeyReset`·`accountKeyErrors`다. 한 `<dialog id="account-dialog">`가 두 단계를 `hidden`으로 바꿔 쓴다.

- **선택 단계** `#account-choices`: `providers()`(`views.js.d/22-quota.js`, 곧 snapshot의 `providers` 순서·이름·`login`·`key`)를 돌며 공급자마다 점·이름·`구독`·`API` 버튼 한 줄을 그린다. 지원하지 않는 방식의 버튼은 만들지 않으므로 키 전용·로그인 전용·추가 공급자·표시 이름 변경이 하드코딩 없이 따라온다. OpenAI 키는 별도 공급자가 아니라 `codex`의 API 경로다([[providers-and-accounts]]). 버튼의 접근 이름은 `{0} 로그인`·`{0} API 키`처럼 공급자와 방식을 함께 담는다.
- **구독**은 기존 `provider-connect` 동작(`40-accounts.js`, `/provider/connect`)이다. 일반 브라우저에서는 `66-actions.js`의 `commitWrite`가 클릭 동기 구간에서 `window.open('about:blank')`를 먼저 열어 popup 차단을 피하고, 진행 중 중복 로그인은 `state.loginPending`이 막는다.
- **API 단계**는 `provider-key-open`이 선택 단계를 숨기고 `#claude-key-form`을 보인다. 제목은 `t('{0} API 키', providerName)`, 머리의 뒤로 버튼(`account-key-back`)·입력 위 이름표·키 입력 `#claude-key-input`(처음엔 `password`)·눈 버튼(`account-key-visibility`)·키 오류 `#account-key-error`가 있고 workspace 입력 `#key-workspace`는 공급자가 `claude`일 때만 보인다(다른 공급자의 workspace는 서버도 거부한다). 저장 버튼은 이 단계에서만 보인다.
- **뒤로**는 요청 없이 `accountKeyReset`으로 키·workspace·오류·보기 상태를 지우고 선택 단계로 돌아가며 `dialog.keyOpener`(누른 API 버튼)에 포커스를 돌린다.
- **눈 버튼**은 `V.icons.eye`/`eyeOff`(`views.js.d/04-icons.js`)로 바꾸고 `aria-pressed`·보기/숨기기 접근 이름·툴팁을 갱신한다. 입력 값은 그대로 두고 선택 범위(`selectionStart/End/Direction`)를 복원하므로 보기 전환이 값·커서를 바꾸지 않는다. dialog를 다시 열면 항상 password다(`onclose`의 `accountKeyReset`).
- **Edge 중복 버튼**은 `54-dialogs.css`의 `#claude-key-input::-ms-reveal{display:none}`으로 이 입력에서만 숨긴다. 다른 password 폼에는 적용하지 않는다.
- 모양: `#account-dialog[open]`은 최대 440px(좁으면 `surface-width − 32px`) 가운데이고 본문만 스크롤하며 취소·저장 줄은 고정이다(`54-dialogs.css`의 공용 dialog 규칙 재사용). 키 오류·workspace 오류 글은 `#account-dialog .error-text`로 입력 바로 아래에 놓인다.

### 가로 머리에서 제목이 줄어들게 한 이유 (L16563.0)

`54-dialogs.css`의 `dialog h2{flex:none}`는 세로 dialog에서 제목 높이를 지키려는 규칙인데, 새 가로 머리 `.account-heading`(뒤로 버튼 + `h2`)의 제목에도 적용되어 긴 공급자 이름이 줄지 못하고 잘렸다. 원인을 소유한 `.account-heading`에서 버튼은 `flex:none`, `h2`는 `flex:1;min-width:0`으로 나눠 고쳤다(일반 dialog의 세로 흐름과 휴대폰 `h2` 내부 가로 스크롤 규칙 `@media (width < 689px){dialog h2{white-space:nowrap;overflow-x:auto}}`는 그대로). 모든 공급자의 선택/API 제목이 같은 머리를 쓰므로 한 규칙이 함께 고친다 ([[review-lessons]]).

## 제출·오류·늦은 결과

- **한 제출 함수**: `accountDialog`의 `submit()`이 form `submit` 이벤트·keydown Enter·저장 버튼을 모두 받아 API 단계가 보일 때만 `writeAction(저장 버튼)`을 부른다. keydown은 `event.isComposing`·`dialog.composing`(form의 `compositionstart/end`가 관리)·`keyCode===229`·`event.repeat`이면 `preventDefault`만 하고 제출하지 않는다. 입력이나 저장 버튼에서의 Enter만 제출이며 `submit` 이벤트는 기본 동작을 막고 같은 함수를 부르므로 form/keydown/click이 겹쳐도 요청은 하나다. 그래도 `commitWrite`가 `state.writeBusy`와 `def.accountDialog && dialog.composing`이면 즉시 돌아가 두 번째 제출을 막는다.
- **키·오류 전달**: `posted('provider-key', {accountDialog:true, fieldError:accountKeyErrors, …})`(`40-accounts.js`)가 키·workspace(Claude만)·공급자를 `send` 시점 DOM에서 읽어 `/provider/key`를 보낸다. `commitWrite`는 제출 때 `account=button.closest('dialog')`로 출발 dialog를 고정하고 `account.busy=true`를 걸어 뒤로·공급자 변경·보기 버튼을 잠그며, `fieldError`가 있는 동작은 입력·버튼(취소 제외)을 비활성으로 둔다. 취소는 계속 눌러 닫을 수 있다.
- **필드 오류**: 실패하면 서버 응답이 아직 수용 전(`accepted=false`)일 때만 `accountKeyErrors(account, error)`가 키 아래 `#account-key-error` 또는 workspace 아래 `#account-workspace-error`에 글을 쓰고 해당 입력에 `aria-invalid`·`aria-describedby`를 건다. workspace로 보내는 기준은 Claude이면서 메시지가 알려진 workspace 오류 번역문 네 개 중 하나와 정확히 같을 때다. 그래서 이 문구들이 `core/lang`·서버 오류 원문과 어긋나면 키 아래로 떨어지는 결합이 있다. 토스트(`fail`)로 중복 표시하지 않고, 값과 modal은 남긴다. 키를 로그·localStorage·오류 원문에 새로 싣지 않는다.
- **출발 dialog 귀속**: 성공 처리와 오류 표시 모두 `account?.isConnected && account.open`을 확인한 뒤에만 닫거나 쓴다. Esc·취소로 닫은 뒤 다시 연 새 `#account-dialog`는 다른 노드이므로 늦은 결과가 새 dialog의 입력·오류·포커스를 바꾸지 않는다. `onclose`는 키·오류를 지우고 dialog를 제거한 뒤 연 버튼으로 포커스를 돌린다.
- **저장 뒤 조회 실패**: `def.send`가 성공하면 `accepted=true`가 되어 이후 `refresh('settings')` 실패는 키 거부 필드 오류가 아니라 기존 `fail(error)` 경로로 간다. 재제출도 만들지 않는다. `commitWrite`의 다른 쓰기·구독 오류 정책은 바뀌지 않았다.

## 거부 계정 다시 로그인

`account-relogin` Goal이 계정 행에서 같은 key로 다시 로그인하는 길을 열었다. 서버의 교체 규칙과 `rejected`가 풀리는 방식은 [[providers-and-accounts]]의 "거부된 구독 계정 다시 로그인" 절이 맡고, 여기서는 설정 화면이 그 요청을 보내고 끝을 알아보는 방법만 적는다.

- **버튼.** `views.js.d/34-accounts.js`의 `accountRow`는 API 키가 아닌 모든 계정 행에 `다시 로그인` 버튼(`data-action="provider-connect"`, `data-provider`, `data-account=<key>`)을 둔다. 한 행의 버튼 순서는 다시 로그인 → `한도 뒤 크레딧` → `연결 해제`이고 `.account-action-group > .account-buttons` 한 묶음이다 (`22-providers.css`). API 키 계정에는 connect 버튼이 없고, 포털 세션을 쓰는 키 계정만 `provider-portal` 버튼(`포털 로그인`/`다시 로그인`)을 갖는다. 연결 해제는 행 단위 확인(`연결을 해제할까요`)을 거친다.
- **같은 동작, 다른 본문.** `40-accounts.js`의 `provider-connect`는 추가 dialog의 `구독` 버튼과 같은 동작이다. 버튼에 `data-account`가 있으면 `POST /provider/connect` 본문에 `account`가 들어가고(`{provider, account}`), 없으면 `{provider}`만 간다.
- **거부 배지.** `22-quota.js`의 `accountBadge`는 `rejected`를 `거부됨 · 다시 로그인 필요`로 보이고, 사유(`reason`)가 있으면 배지가 `.account-rejection.read-expand` 버튼(`aria-expanded`)이 되어 눌러서(클릭·Enter·Space) 숨은 `.account-reason`을 펼친다. 사유는 `data-user` 텍스트로 이스케이프되어 들어간다. `68-events.js`는 `.account-rejection`만은 폭과 상관없이(다른 `.read-expand`는 689px 미만에서만) `V.readExpansion`에 넘긴다.
- **완료 판정은 `seq`로.** `commitWrite`(`66-actions.js`)는 로그인 동작이면 요청을 보내기 전에 `state.loginPending={seq:null}`을 걸고, 응답을 받은 뒤에야 `seq`를 채운다. `loginDone`(`46-drops.js`)은 `pending.seq!==null && data.login.seq>=pending.seq && !data.login.active`일 때만 참이다. 그러므로 POST 전에 시작한 설정 읽기, 또는 POST 응답 전에 도착한 비활성 응답은 새 로그인을 끝낸 것으로 오인하지 못한다. 서버는 `/api/settings`의 `login:{seq,active}`와 `login_error`를 준다 (`console_settings_http.go`). 같은 key 재로그인은 계정 목록이 바뀌지 않으므로 "새 key가 보이면 끝" 같은 판정은 쓸 수 없고, 계정 파일의 만료 시각·이름이 바뀌는 refresh 알림만으로도 끝나지 않는다. 빠르게 끝나 POST가 돌아오기 전에 이미 `active:false`인 경우(fast)도 `seq`가 채워진 첫 읽기에서 끝난다. 읽기는 `settingsScreen`(`32-view.js`)과 `login` 표 알림 때의 `/api/settings` 재조회(`70-screen.js`)가 한다.
- **실패와 중복.** 실패는 `login_error`({provider,message,at})로 와서 `accountGroups`가 그 공급자 표 머리 아래 `.provider-error` 행으로 보이며, 그 공급자에 계정이 하나도 없어도 행이 남는다. 로그인이 진행 중이면 다른 로그인 동작은 `writeAction`이 막고 토스트 `로그인이 진행 중이다`를 한 번만 띄운다.
- **글.** `다시 로그인`과 `거부됨 · 다시 로그인 필요`는 `core/lang/{en,ja,zh-Hans,zh-Hant}/settings.json`에 번역이 있다.
- **검사와 한계.** `cmd/theora/console/console_account_relogin_test.mjs`가 같은 key POST 본문, POST 전후 `seq`, 오래된 읽기, 파일 메타 변경, fast·slow와 성공·실패 조합, 추가 경로의 같은 완료 판정, 버튼 묶음 순서, 거부 사유 펼침(휴대폰 폭 포함)을 보도록 작성됐고 `hive_login_test.mjs`가 포털 계정 버튼을 다룬다. 이 위키 작업에서 실행하지 않았으며 실제 브라우저 관찰은 확인하지 못했다.

## 문구와 검사

새·변경 키(`구독`, `API`, `API 키 보기`, `API 키 숨기기`, `{0} 로그인`, `{0} API 키`)는 `core/lang/{en,ja,zh-Hans,zh-Hant}/settings.json`에 있고 ko는 원문 키다. 뒤로·취소·저장·API 오류 번역은 기존 키를 쓴다.

`cmd/theora/console/console_account_quota_test.mjs`에 `PASS account API steps: back/reset/focus, reveal/selection, Enter/IME/single POST, field errors/retry and originating dialog`(`cmd/theora/console/browser_test.go`의 `TestConsoleSettings/console_account_quota_test.mjs`)가 있고, `console_account_models_test.mjs`는 snapshot 기반 추가 공급자를 다룬다. 이 위키는 두 파일의 단언 본문까지 대조하거나 실행하지 않았다. 폭·px·CSS 문자열은 자동 단언하지 않기로 했다. 실제 Edge 보기 버튼·IME·터치와 375×812·375×470·200% 확대의 잘림은 착륙 뒤 운영 관찰로 남아 있으며 확인하지 못했다. 같은 Goal의 다른 화면은 [[console-chat-composer]]·[[console-chat-thread]]를 본다.
