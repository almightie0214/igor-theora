# 저장 표시가 설정 행을 밀지 않고, 토글·모델 버튼에서 군더더기를 뺀다 (settings-steady)

## 0. 결과

사용자 요청(2026-10-19, role-save 착륙 뒤 화면 확인): 역할 행의 `저장 대기`·`저장됨`이 행 안 자리를 차지해 강도 슬라이더가 옆으로 밀린다. 값을 바꿨다 되돌릴 때마다 bar 위치가 바뀌어 불편하다.

- 저장 표시는 행·설정 칸의 흐름에서 자리를 차지하지 않는다. 바꾸는 동안(저장 대기·저장 중)은 회전 아이콘 하나, 저장되면 체크 아이콘 + `저장됨` 라벨이 그 행(역할 행) 또는 설정 칸의 오른쪽 위에 겹쳐 보인다. 표시가 생기고 사라져도 슬라이더·버튼·글자 위치는 바뀌지 않는다.
- 아이콘 토글(역할 행 Fast, 설계·비서 Fast, Jev 사용, 비서 사용) 옆의 `켜짐`/`꺼짐` 글자를 뺀다. 상태는 토글의 켜짐 모양과 `aria-pressed`로 알린다.
- 모델 트리거(역할 행, 비교 arm, 설계·비서 모델 선택)에서 모델 이름 옆 chevron(`down`)을 뺀다. 버튼과 메뉴 동작은 그대로다.
- 역할 칸의 `모델 추가`(+) 버튼은 역할 이름 줄이 아니라 머리 묶음(역할 이름·설명·상속 안내)의 세로 가운데에 둔다.
- 확인: 콘솔 JS 실행 테스트에서 역할 행 강도를 바꾸면 저장 표시가 행 오른쪽 위 겹침 요소에 회전 아이콘→`저장됨`으로 보이고 문서 흐름의 자식이 아니며(절대 위치), 토글 옆 상태 글자와 모델 트리거 chevron이 없다.

### 관측 (2026-10-19, 이 세션의 코드 확인)

- `views.js` `roleEntry`: 저장 칸 `small.save-status`가 `.model-line` 안 마지막 자식이라 내용이 생기면 줄 폭이 바뀐다. Fast 버튼 뒤 `small.toggle-state`(`켜짐`/`꺼짐`), 모델 이름 `strong` 안 `icons.down`.
- `console.css` `.save-status`는 `inline-flex` + `margin-left:8px`로 흐름 안에 있다. `paintSaveMarks`는 pending이면 `저장 대기` 글자, saving이면 spinner + `저장 중`, saved면 check + `저장됨`을 쓴다.
- `roleCards`의 머리는 `<div class="row"><h2>…</h2>${actionButton('모델 추가','role-add')}</div><small>설명</small><small class="role-inherited">`라서 +가 이름 줄에 붙는다.
- 상태 글자: `views.js` 726(Jev)·795(비서), `design.js` `design-fast-state`, `console.js` 1275·1354·2093의 갱신 코드. chevron: `console.js` 1405(역할)·2163(비교 arm), `design.js` 689(설계·비서), `views.js` 684·773.

## 1. 부족한 것

1. 저장 표시가 흐름 안에 있어 내용이 바뀔 때마다 같은 줄의 컨트롤이 밀린다. UI 표준 §5.7이 "필드 오른쪽"과 `저장 대기` 글자를 정해 두었다.
2. UI 표준 §5.8이 아이콘 토글 옆 `켜짐`/`꺼짐` 글자를 요구한다.
3. UI 표준 §5.9가 모델 트리거를 "값 + chevron"으로 정한다.
4. 역할 칸의 + 위치가 머리 묶음과 맞지 않는다.

## 2. Task

### settings-steady — 저장 표시를 겹침으로 옮기고 토글 글자·모델 chevron을 빼고 + 를 머리 가운데에 둔다

읽을 것: 본 설계 §0~1, UI 표준 `docs/core/ui-design-standard.md` §5.7~5.9·아이콘 표(`down`, `check`, spinner), UI/UX 원칙 `docs/core/uiux-principles.md` 원칙 8, DESIGN §18의 자동 저장·역할 행 문단(`docs/core/design/18-console.md`).

- 저장 표시(`.save-status`, 모든 `data-save` 칸: 역할 행·사용 모델·자가개선·병렬 수·Jev·계정 크레딧): 기준 상자(역할 행은 `.role-entry`, 그 밖은 가장 가까운 `.settings-section` 또는 `.account-actions`)를 `position:relative`로 하고, 저장 칸은 그 오른쪽 위에 `position:absolute`로 겹친다. pending·saving은 spinner 아이콘만(글자 없음, `aria-label`·`title`로 `저장 중`), saved는 check + `저장됨`(11 muted). error는 지금처럼 칸을 비우고 기존 `.model-error`·`save-failed` 표시를 쓴다. 겹침이 같은 줄 컨트롤(역할 행 우측의 계정 배지 등)과 겹치지 않게 기준 상자의 위쪽 여백 안에 둔다. 마크업 위치는 바꿔도 된다(예: `.model-line` 밖, `.role-entry` 직속).
- 토글 상태 글자: 역할 행 Fast의 `small.toggle-state`, Jev·비서 머리의 `small.toggle-state`, 설계·비서의 `#design-fast-state`를 지우고 그 갱신 코드를 지운다. 버튼의 `aria-pressed`·켜짐 모양은 그대로다.
- 모델 트리거 chevron: 역할 행(`views.js` roleEntry, `console.js` 이름 갱신), 비교 arm, 설계·비서 모델 버튼에서 `icons.down`을 지운다. 열기·키보드 동작은 그대로다. 표 머리 정렬·접기 chevron 등 모델 트리거가 아닌 곳은 그대로다.
- 역할 칸 머리: 역할 이름·설명·상속 안내를 한 묶음으로 감싸고, + 버튼은 그 묶음 오른쪽에 세로 가운데 정렬한다.
- UI 표준 §5.7(저장 상태: 오른쪽 위 겹침, 대기·중은 회전 아이콘, 저장됨은 체크+라벨, 흐름 자리 없음), §5.8(상태 글자 없음, 켜짐 모양+`aria-pressed`), §5.9(모델 트리거는 값만, 단계 슬라이더는 모델 트리거 오른쪽), 원칙 8의 "필드 옆" 문장, DESIGN §18의 "저장 대기→저장 중→저장됨을 필드 옆에" 문장을 현재 동작으로 고친다.
- 생산 변경 예상: CSS·JS 순감 또는 ±20줄. 새 dependency·timer·설정은 더하지 않는다.

테스트:
- 저장 상태·토글 글자·chevron을 단정하는 기존 `.mjs` 검사(`console_account_table_test.mjs`, `console_assistant_settings_test.mjs`, `console_engine_menu_test.mjs`, `console_rows_test.mjs` 등 grep으로 찾은 것)를 새 표시로 바꾼다. 역할 행 강도 변경 검사에 저장 칸이 `.role-entry` 직속 겹침 요소이고 pending에 글자가 없으며 saved에 `저장됨`이 있다는 단정을 더한다. 화면 치수 매트릭스는 더하지 않는다. 전체 검사는 gate가 한다.

변경 허용 경로:
- `cmd/theora/console/console.js`
- `cmd/theora/console/views.js`
- `cmd/theora/console/design.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console_account_table_test.mjs`
- `cmd/theora/console_assistant_settings_test.mjs`
- `cmd/theora/console_engine_menu_test.mjs`
- `cmd/theora/console_rows_test.mjs`
- `cmd/theora/console_assistant_test.mjs`
- `cmd/theora/console_toolbar_test.mjs`
- `docs/core/ui-design-standard.md`
- `docs/core/uiux-principles.md`
- `docs/core/design/18-console.md`

touches: `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/design/18-console.md`. deps: 없음.

완료 조건:
- 실제 `console.js` 실행에서 역할 행 강도를 바꾸면 저장 칸은 `.role-entry` 직속이고 pending·saving에는 spinner만, saved에는 `저장됨`이 있다. CSS에서 그 칸은 `position:absolute`다.
- 역할 행·Jev·비서·설계 화면에 `켜짐`/`꺼짐` 상태 글자 요소가 없고 토글의 `aria-pressed`는 그대로 바뀐다.
- 역할 행·비교 arm·설계 모델 트리거에 `down` 아이콘이 없다.
- 역할 칸의 + 버튼이 머리 묶음과 같은 flex 줄에서 `align-self:center`(또는 같은 효과)다.

brief — 왜: 저장 표시가 행 흐름 안에 생겼다 사라지며 강도 슬라이더를 밀고, 토글 상태 글자·모델 chevron이 군더더기이며 + 위치가 머리와 어긋난다. 무엇을: 저장 표시를 행·칸 오른쪽 위 겹침(대기·중 회전 아이콘, 저장됨 라벨)으로 옮기고, 토글 상태 글자와 모델 트리거 chevron을 빼고, + 를 머리 묶음 가운데에 둔다. 어떻게: `.save-status`를 기준 상자 안 절대 위치로 바꾸고 `paintSaveMarks` 문구를 줄이며, 상태 글자·chevron 마크업과 갱신 코드를 지우고 역할 머리를 묶음+버튼 flex로 바꾼 뒤 UI 표준·원칙·DESIGN 문장을 맞춘다.

## 3. 착륙 뒤 운영자 확인

- 재빌드 뒤 설정 `Role·모델` 탭에서 강도를 바꿨다 되돌려 슬라이더가 움직이지 않고 오른쪽 위에 회전 아이콘→`저장됨`이 보이는지, Fast 옆 글자·모델 chevron이 없고 +가 머리 가운데인지 화면으로 본다.
