# 콘솔의 선택 목록을 한 모양으로 맞춘다 (select-unify)

_revision 5 (2026-10-21): r4 minor 반영 — 단일 선택 체크 아이콘을 `--accent-text`로(아이콘 3:1)._

_revision 4 (2026-10-21): r3 지적 반영 — 다중 선택 체크 칸 채움을 `--on-accent`의 짝인 `--accent-fill`로._

_revision 3 (2026-10-21): r2 지적 반영 — 기본 select 펼친 목록은 말줄임·title 약속 밖, fast·provider 테스트 준비 줄 번호 정정, 카드 brief·touches 정리._

_revision 2 (2026-10-21): r1 지적 반영 — 역할 fast 칸의 갱신 경로(`entryFast`), 사용 모델 찾기의 키보드 순회, 대화 설정·Jev의 `저장됨` 글자, 구조·클래스 단언 삭제(DESIGN §3.3), shown-list의 DESIGN 문장, 테스트 준비 줄 보강, 삭제의 동작 줄 이동, 기준서 §5.9·DESIGN 겹침 문장, base-select 적용 대상._

## 0. 결과

사용자 요청(2026-10-21, 설정 Role·모델 화면 캡처와 함께): "전체적으로 select component의 디자인이 좀 별로인 것 같아. 하나 공통된 컴포넌트를 세련되게 만들고, 거기서 파생시켜서 사용하거나 하면 좋을 것 같아." 이와 함께 아래를 요청했다.

- 상단 제목 구역이 필요 없다. 설정 탭 전체에서 뺀다.
- hover가 모델 이름뿐 아니라 오른쪽 정렬된 provider까지 걸린다. provider는 정보 표시면 된다.
- 선택 목록의 provider 행은 머리처럼 색을 칠한다.
- fast 아이콘 여백이 너무 크다. fast를 못 쓰는 모델도 모델 이름 시작 위치가 맞아야 한다.
- 추론 강도 오른쪽 여백을 없앤다. `저장됨`은 표시하지 않는다. 다른 설정의 `저장됨`도 같이 없앤다.
- 사용 모델 목록이 중구난방이다.
- 표 열 필터도 기준서를 고치면서 같은 모양으로 맞춘다.
- Provider 계정 표의 머리와 provider 묶음 행 색이 같다. Task 표처럼 달라야 한다.

사용자가 확인한 시안은 `.theora/tmp/select-proto.html`이다(구현자는 읽을 수 없으므로 아래 문장이 정본이다).

### 0.1 이뤄질 상태

1. **선택 목록은 하나의 표면에서 파생한다.** 역할 모델, 비교 모델, 사용 모델, 설계 대화 모델, 표 열 필터 목록과 기본 `<select>`의 펼친 목록이 UI 기준서 §5.10의 같은 표면·묶음 머리·항목·체크 칸·찾기 칸·아래 동작 줄 모양을 쓴다. 기준서 §5.10이 이 모양을 정하고 `console.css`에는 공통 규칙 한 벌만 둔다. 목록마다 따로 정한 표면·항목 규칙은 남기지 않는다.
   - 기본 `<select>`는 `appearance: base-select`와 `::picker(select)`로 같은 표면을 입는다. 지원하지 않는 브라우저는 기본 모양 그대로다.
   - 묶음 머리(provider 이름)는 역할 칸 머리와 같은 `--bg-sub` 띠다. 목록을 스크롤해도 위(찾기 칸이 있으면 그 아래)에 붙어 있다.
   - 항목은 한 줄 28이며 넘치면 말줄임하고 title로 전체를 보인다. 기본 `<select>`의 펼친 목록은 내용 폭에 맞춰 열리므로 말줄임·title 약속 밖이다. 맨 앞 16 체크 칸은 늘 자리를 차지해 글자 시작이 맞는다.
2. **설정 화면에 상단 제목 구역이 없다.** 모든 설정 탭에서 제목·설정 파일 경로·안내 문장 블록(`.settings-heading`)이 사라지고 왼쪽 메뉴의 활성 항목이 현재 탭을 알린다.
3. **역할 행이 정돈된다.** 한 행은 `fast 칸 → 모델 이름 트리거 → provider → 단계 슬라이더 → 강도 라벨` 순서다.
   - fast 칸은 20×20(아이콘 14)이다. fast를 지원하지 않는 모델도 칸 자리를 비워 두어 모델 이름 시작이 같은 열에 선다.
   - 트리거는 모델 이름만 담고 hover 바탕도 이름에만 깔린다. provider는 트리거 밖의 12 muted 정보 글자다.
   - 강도 라벨 오른쪽에 여백이 없다.
4. **`저장됨`을 표시하지 않는다.** 저장 대기·저장 중에는 회전 아이콘만 보이고, 저장되면 표시가 사라진다. 역할의 회전 아이콘은 그 역할 칸 머리의 모델 추가 버튼 왼쪽에 하나만 보인다. 다른 설정(사용 모델·Jev·회고·병렬 수·계정 크레딧)은 지금 자리에서 회전 아이콘만 보인다. 대화 탭의 비서 설정 저장도 저장 중에는 회전 아이콘(`저장 중`)만, 성공하면 안내 줄을 비운다. 적용 시점 안내(이름·경계·규칙은 다음 턴부터, 기본 범위는 새 대화부터)는 폼의 고정 도움말 글자로 옮긴다. Jev 칸의 키 상태 글자는 `키 있음`·`키 없음`이다. 실패 표시(필드 `--danger` 테두리, 아래 오류 한 줄과 다시 시도)는 지금과 같다. 역할 저장 실패는 지금처럼 그 저장에 실린 행에 붙는다.
5. **사용 모델 목록이 정돈된다.** 펼친 목록 맨 위에 찾기 칸이 있고, provider 묶음 머리 오른쪽에 `고른 수 / 전체 수`가 보인다. 모델은 한 줄에 하나씩 세로로 선다(체크 상자, id, `새 모델` 배지, 역할에 쓰는 모델의 `사용 중`, 창 칸). 찾기는 대소문자 무시 부분 일치이며 일치하는 모델이 없는 묶음은 숨기고, 모두 없으면 `일치하는 모델 없음`을 보인다. 위·아래 화살표·Home·End는 보이는 항목만 돈다. 찾기 칸 안의 Home·End는 글자 커서를 옮긴다. 재표시는 찾기 값과 거르기를 유지하고, 목록을 닫았다 열면 찾기 값이 빈다.
6. **열 필터 목록이 같은 모양이다.** 찾기 칸·옵션·`지우기`가 공통 모양이다. 옵션은 한 줄 말줄임에 title, 개수는 오른쪽, `지우기`는 아래 구분선 뒤의 동작 줄 항목이다. 동작(§5.10 열 필터 단락)은 바뀌지 않는다.
7. **설계 대화 모델 목록이 provider로 묶인다.** 옵션 글자는 모델 id만이고 provider는 묶음 머리다. 키보드 활성 옵션은 테두리 대신 hover 바탕으로 보인다. 트리거의 title은 지금처럼 `provider / model`이다.
8. **Provider 계정 표의 머리와 묶음 행 색이 다르다.** provider 묶음 행이 Task 표 묶음 행(`tr.group`: 32, `--bg-group`, 상태 점·이름 13/600·개수)과 같은 모양이다. 표 머리는 `--bg-sub`다.

바뀌지 않는 것: 저장 시점·자동 저장 큐·충돌 처리(§18.9), 각 목록의 키보드 동작과 선택 의미, 역할 메뉴의 위로·아래로·삭제·끄기, 사용 모델의 창 칸 규칙, 열 필터의 선택·개수 규칙.

### 0.2 확인

- 각 Task의 리뷰 전 필수 검사(Task 단락)가 exit 0이다. 검사는 동작(찾기·선택·키보드·저장 표시·오류 위치)과 접근성 상태(접근 이름·`aria-*`·`disabled`·title)만 본다. 구조·클래스·배치·CSS와 지운 흐름의 부재는 검사하지 않고 리뷰가 diff를 이 §0과 기준서 §5.10에 대조한다(DESIGN §3.3 필요한 테스트).
- 전체 검사는 gate가 한다.
- 착륙 뒤 운영자 확인(필수 검사 아님): 설정 Role·모델·사용 모델 목록·Task 표 열 필터·설계 대화 모델 목록·테마 화면의 기본 select·Provider 계정 표를 라이트·다크와 1440·390 폭에서 캡처해 `.theora/evidence/select-unify/`에 남긴다.

### 관측 (2026-10-21, origin/main 0bf3f6f0)

- 선택 목록이 넷으로 갈라져 있다. `console.css` 430–436행 `.model-menu,.shown-menu`(+581–587행 사용 모델 덧규칙), 759–764행 `#design-model-menu`(1px 테두리·여백 8·`.active` outline), 823–833행 `.column-menu`(목록 240 따로 스크롤, 옵션 줄바꿈, `지우기`는 폭 100% 버튼). 기본 `<select>`는 `index.html` 프로젝트 선택, `theme.js` 171·183행, `views.js` 797·829·868행, `design.js` 398행이다.
- `views.js` `modelMenu`(702행)는 고른 항목에만 체크 아이콘을 넣어 글자 시작이 어긋나고, `.menu-head`는 바탕 없는 12 muted 글자다.
- `views.js` `roleEntry`(738행): fast 버튼은 지원하지 않으면 `hidden`이라 자리가 없어 이름 시작이 어긋난다. 트리거 `.model-name` 안에 이름 `strong`과 provider `small`이 같이 있어 hover가 provider까지 깔린다. `.fast-toggle`은 `padding:2px 4px`. `.model-line`은 저장 표시 자리로 `padding-right:64px`를 둔다(419행).
- `console.js` `paintSaveMarks`(2176행)가 저장됨에 체크와 `저장됨`을 쓴다. 역할 표시는 행마다 `[data-save="role:<역할>"][data-index]`로 있고 `mark.rows`가 보일 행을 정한다. 비서 설정 저장(2403·2422행)은 안내 줄에 `저장 중…`·`저장됨 · …`을 쓰고, Jev 칸(views.js 782행)은 `키 저장됨`을 쓴다.
- `console.js` `entryFast`(1412행)가 `roleEffort` 때마다 fast 버튼의 `hidden`·`disabled`를 다시 정한다. 역할 행과 비교 arm이 함께 쓴다.
- `console.js` `menuItems`(1364행)는 숨은 줄 안의 입력도 모으고 `menuKey`(1375행)는 목록 안 Home·End를 늘 가로챈다.
- `modelMenu`는 삭제를 `.menu-actions` 밖 별도 줄로 그리고 `console.css` 979행이 동작 줄 구분선을 다시 없앤다. 기준서 §5.9(282행)는 슬라이더를 모델 트리거 바로 오른쪽에 둔다고 적는다.
- `views.js` 880행 `settingsShell`이 `.settings-heading`(제목·`.mono` 경로·Role·모델 안내 문장)을 그린다.
- `shownModelsCard`(712행)는 provider마다 `flex-wrap` 가로 나열이라 줄이 들쭉날쭉하다.
- `accountGroups`(views.js) 묶음 행은 `tr.provider-group > td > .provider-band`이고 `.provider-band` 바탕이 `--bg-sub`(464행)이라 표 머리 `th`(117행, `--bg-sub`)와 같은 색이다. Task 표 `tr.group td`는 `--bg-group`(124행)이다.
- `design.js` `paintModels`·`paintModelList`가 옵션 글자를 `provider / model`로 평평하게 나열한다.
- 이 앱 브라우저(Chromium 152)는 `CSS.supports('appearance','base-select')`가 참이다.

## 1. 부족한 것

1. 선택 목록 표면·항목·묶음 머리 모양이 목록마다 다르고 기준서 §5.10은 표면과 항목 높이만 정한다. 기본 select의 펼친 목록은 OS 모양이다.
2. 설정 상단 제목 구역이 왼쪽 메뉴와 겹친다.
3. 역할 행: fast 칸이 없을 때 이름이 밀리고, hover가 provider까지 깔리고, fast 여백이 크고, 저장 표시 자리로 오른쪽 여백이 남는다.
4. `저장됨` 표시가 남는다(기준서 §5.7·원칙 8·DESIGN §18.9가 그렇게 적는다).
5. 사용 모델 목록이 가로 나열이고 찾기가 없다.
6. 열 필터 목록의 찾기 칸·옵션·`지우기` 모양이 공통과 다르다.
7. 설계 대화 모델 목록이 provider로 묶이지 않는다.
8. 계정 표 묶음 행이 표 머리와 같은 색이다.

## 2. Task

공통: 읽을 것은 이 설계 §0, UI 기준서 §5.2·§5.7·§5.10(T1 뒤의 판), DESIGN §18.9. 전체 검사는 gate가 한다. Task 제목·테스트 식별자에 `core/policy` 금지어를 쓰지 않는다.

### menu-base — 기준서 §5.10을 공통 선택 목록으로 고치고 역할 모델 메뉴와 기본 select에 입힌다 (부족 1·4의 문서)

- `docs/core/ui-design-standard.md`
  - §5.10 제목을 `메뉴·팝오버·선택 목록`으로 하고 앞 두 항목을 아래로 바꾼다. 열 필터 단락은 동작 그대로 두고 끝에 "모양은 위 선택 목록을 따른다."를 붙인다.
    - 표면: `--bg`, `--r-lg`, `--shadow-pop`, 안쪽 여백 4, 테두리 없음. 높이는 360과 화면 안 중 작은 값까지이며 넘치면 목록 안에서 스크롤한다.
    - 선택 목록(역할·비교·사용 모델, 설계 대화 모델, 열 필터)과 기본 `<select>`의 펼친 목록(`appearance: base-select`의 `::picker(select)`, 지원 브라우저만)은 이 표면 하나에서 파생한다.
    - 찾기 칸: 항목이 많을 수 있는 목록(사용 모델, 설계 대화 모델, 열린 값 열 필터)의 맨 위. §5.7 한 줄 입력 모양이며 스크롤해도 위에 붙어 있다.
    - 묶음 머리: 높이 24, `--bg-sub` 띠(역할 칸 머리와 같은 색), `--r-sm`, 좌우 8, 12/600 `--text-sub`. 오른쪽에 보조 글자(12 `--muted`). 스크롤해도 찾기 칸 아래(없으면 맨 위)에 붙는다. 묶음 사이 4.
    - 항목: 28, 13, 좌우 8, `--r-md`. 한 줄이며 넘치면 말줄임하고 title로 전체를 보인다(기본 `<select>`의 펼친 목록은 내용 폭에 맞춰 열리므로 제외). 맨 앞 16 체크 칸은 늘 자리를 차지한다. hover와 키보드 활성은 `--bg-hover`. 단일 선택의 고른 항목은 `--accent-text` 체크 아이콘 + `--accent-text` 600. 다중 선택의 체크 칸은 1px `--line-strong` 상자(`--r-sm`)이고 고르면 `--accent-fill` 채움·테두리 + `--on-accent` 체크(두 토큰은 짝이다)이며, 고를 수 없는 항목은 상자를 흐리게 하고 이유를 오른쪽 `--muted` 글자로 쓴다. 개수·태그·입력 같은 보조 정보는 오른쪽에 둔다.
    - 아래 동작 줄: 1px `--line` 구분선 뒤 글자 항목(28)을 가로로 둔다. 위험 항목은 `--danger-text` 글자로 오른쪽 끝에 둔다.
    - 트리거: 독립 선택은 §5.7 선택 모양 + 오른쪽 chevron이고, 역할 행 모델 트리거는 §5.2를 따른다.
  - §5.9 "모델 트리거(chevron 없이 값만) 바로 오른쪽에 둡니다"를 "역할 행에서는 provider 글자 오른쪽에 둡니다(§5.2 순서)."로 고친다.
  - §5.2 역할 칸 머리: "오른쪽 위 저장 상태 표시 자리를 늘 비워 둔다"를 지우고 "모델 행은 fast 칸(20, 아이콘 14, 지원하지 않아도 자리 유지) → 모델 트리거(이름만, 테두리·chevron 없음, hover 바탕은 이름에만) → provider(12 `--muted` 정보 글자) → 단계 슬라이더 → 강도 라벨 순이며 강도 라벨 오른쪽에 여백을 두지 않는다. 저장 중 회전 아이콘은 머리의 모델 추가 버튼 왼쪽에 둔다."로 쓴다. 그룹 행 항목에 "설정 Provider 계정 표의 provider 묶음 행도 같다."를 붙인다.
  - §5.7 저장 상태 표시: 저장 대기·저장 중은 회전 아이콘만(`aria-label`·`title` '저장 중'), 자리는 역할이면 그 역할 칸 머리의 모델 추가 버튼 왼쪽, 그 밖은 설정 칸(계정 크레딧은 동작 칸) 오른쪽 위 겹침. 저장되면 표시를 지우고 `저장됨`은 쓰지 않는다. 실패 항목은 그대로.
- `docs/core/uiux-principles.md` 원칙 8: 저장 표시 문장을 "저장 대기·저장 중은 회전 아이콘만 보이고 저장되면 사라집니다. 표시가 컨트롤을 밀지 않으며 실패는 필드 아래에 알립니다."로, '할 것'의 "곧 '저장됨'이 뜹니다"를 "회전 아이콘이 잠깐 돌고 사라집니다"로 바꾼다.
- `cmd/theora/console/console.css`: §5.10 공통 규칙 한 벌(표면·찾기 칸·묶음 머리·항목·체크 칸 단일/다중·구분선·동작 줄·위험)을 두고 `.model-menu`가 그것을 쓴다. 동작 줄 구분선을 없애는 979행 덮어쓰기는 지운다. `select`와 `::picker(select)` 양쪽에 `appearance: base-select`를 두고 `::picker(select)`에 공통 표면, `option`의 항목 모양, `option:checked`의 고른 모양, `::checkmark`를 체크 칸 자리에 둔다. 기존 `.model-menu [role=option]` 규칙은 공통 규칙으로 바꾼다. 다른 목록(`.shown-menu`·`.column-menu`·`#design-model-menu`)의 옮김은 뒤 Task가 하며 이 Task는 그 규칙을 깨지 않는다.
- `cmd/theora/console/views.js` `modelMenu`: 모든 옵션 맨 앞에 체크 칸 요소(`aria-hidden="true"`, 고른 항목만 체크 아이콘)를 둔다. 묶음 머리는 공통 묶음 머리 모양을 쓴다. 삭제는 위로·아래로와 같은 가로 동작 줄의 오른쪽 끝으로 옮기고 구분선은 동작 줄 위 하나다. 옵션 글자·`data-pick`·`aria-selected`·`aria-label`과 위로·아래로·삭제·끄기의 동작은 그대로다.
- 새 검사는 없다(모양만 바뀐다). 기존 역할 메뉴 검사가 그대로 통과해야 한다. 기존 검사가 삭제의 위치(구분선 다음 형제 등)를 단언하면 동작 단언으로 남기고 위치 단언은 지운다.

리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1`.

### role-rows — 설정 제목 구역을 빼고 역할 행과 저장 표시를 정돈한다 (부족 2·3·4) — deps: menu-base

- `cmd/theora/console/views.js`
  - `settingsShell`: `.settings-heading` 블록(제목·경로·안내 문장)을 그리지 않는다.
  - `roleEntry`: fast 버튼은 지원하지 않아도 DOM에 남기고 `hidden` 없이 `disabled`와 `aria-hidden="true"`·`tabindex="-1"`로 두며 CSS가 자리만 남긴다. `.model-name` 트리거는 모델 이름만 담고 provider는 트리거 밖 형제 `<small class="model-provider">`로 둔다. 행 안의 `[data-save]` 표시는 지운다.
  - `roleCards`: 역할 칸 머리의 모델 추가 버튼 왼쪽에 `<small class="save-status" data-save="role:<역할>" role="status">` 하나를 둔다.
- `cmd/theora/console/console.js`
  - `paintSaveMarks`: 저장 대기·저장 중은 회전 아이콘(`aria-label`·`title` '저장 중'), 저장됨은 빈 표시(`aria-label`·`title` 빈 값), 실패는 지금처럼. 역할 표시는 머리의 표시 하나이며, 실패의 `save-failed`와 `.model-error`는 지금처럼 그 저장에 실린 행(`mark.rows`, 없으면 행 전체)에 붙는다.
  - 모델을 고른 뒤 provider 글자 갱신(1458행 근처)은 새 `.model-provider`를 쓴다.
  - `entryFast`: 역할 행에서는 fast가 없으면 `disabled`·`aria-hidden="true"`·`tabindex="-1"`, 있으면 세 속성을 모두 걷어 양방향으로 맞추고 `hidden`은 쓰지 않는다. 비교 arm은 지금처럼 `hidden`·`disabled`다.
  - 비서 설정 저장: 저장 중 안내 줄은 회전 아이콘만(`aria-label`·`title` '저장 중'), 성공하면 빈 값, 실패는 지금처럼 오류 줄이다. `views.js`의 비서 설정 폼에 적용 시점 안내를 고정 도움말 글자로 둔다.
  - Jev 칸 키 상태 글자를 `키 있음`·`키 없음`으로 바꾼다(views.js).
- `cmd/theora/console/console.css`: `.settings-heading` 규칙 삭제. `.model-line` 오른쪽 여백 삭제, fast 칸 20×20·아이콘 14·숨김에도 자리 유지, 트리거는 이름 폭만큼(hover 바탕도 이름에만), provider 정보 글자, 강도 라벨 오른쪽 여백 없음. 역할 칸 머리의 저장 표시는 흐름 안의 작은 아이콘 자리다.
- `docs/core/design/18-console.md` §18.9: 자동 저장 단락의 "저장 대기·저장 중은 회전 아이콘만, 저장됨은 체크와 라벨로 역할 행·설정 칸(계정 크레딧은 동작 칸) 오른쪽 위 여백에 겹쳐 보이고 흐름의 자리를 차지하지 않는다."를 "저장 대기·저장 중은 회전 아이콘만 보이고 저장되면 지운다. 역할의 회전 아이콘은 그 역할 칸 머리의 모델 추가 버튼 왼쪽에 두고, 다른 설정은 설정 칸(계정 크레딧은 동작 칸) 오른쪽 위 여백에 겹쳐 흐름의 자리를 차지하지 않는다."로, "저장 상태는 조작한 행에만"을 "실패 표시는 조작한 행에만"으로 고친다. 역할 칸 머리 단락의 "트리거 안에 모델 이름(13/500)과 provider(12 muted)를 한 줄로 둔다"를 "트리거는 모델 이름(13/500)만 담고 provider(12 muted)는 트리거 밖 정보 글자다. fast를 지원하지 않는 행도 fast 칸 자리를 둔다"로 고친다. §18.9 첫머리에 "설정 화면은 탭 제목 구역 없이 왼쪽 메뉴의 활성 항목으로 현재 탭을 알린다."를 넣는다.
- 테스트 준비 고침(`console_account_table_test.mjs`):
  - 저장 표시 조회(362·368·372·420·421·423·428·558행 근처)를 역할 머리의 `[data-save="role:<역할>"]` 하나로 옮긴다. 저장 중은 회전 아이콘과 `aria-label` '저장 중', 저장 뒤는 빈 표시(`aria-label` 빈 값)다. 실패 오류가 그 행의 `.model-error`에 붙는 단언(558행 근처)은 의미 그대로 두고 표시 조회만 머리로 옮긴다.
  - 377·383행의 트리거 안 provider 조회(`.model-name small`)는 트리거 접근 이름이 모델 이름이고 provider 글자가 그 행에 보인다는 단언으로 바꾼다. 역할 행 fast 버튼의 `hidden === true` 단언(351·385·387·409행)은 fast 미지원 행의 버튼이 `disabled`·`aria-hidden="true"`·`tabindex="-1"`이라는 단언으로, 지원 모델로 바꾸는 단언 자리에서는 세 속성이 걷힌다는 단언으로 바꾼다. 비교 arm의 fast 단언은 그대로다.
  - 661행 Jev 단언은 `키 있음`으로 바꾼다.
  - `console_engine_menu_test.mjs` 69·75행과 `console_mcp_test.mjs` 41행의 `.settings-heading` 단언은 지운다(지운 흐름의 부재는 검사하지 않는다). 같은 줄의 다른 단언(설정 메뉴 활성 항목 등)은 남긴다.
  - 비서 설정 저장 검사가 안내 줄 글자를 보면 회전 아이콘·빈 값으로 맞춘다.

리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestConsoleSettings|TestConsoleEngine|TestConsoleMCP|TestConsoleChat)$' -count=1`.

### shown-list — 사용 모델 목록을 찾기·세로 목록으로 바꾼다 (부족 5) — deps: role-rows

- `cmd/theora/console/views.js` `shownModelsCard`: 펼친 목록(`.shown-menu`, `role="group"` 그대로) 맨 위에 `<input type="search" data-shown-search aria-label="모델 찾기" placeholder="모델 찾기">`. provider 묶음 머리에 이름, 상태 안내(받는 중·받지 못함·없음, 지금 문구), 오른쪽 `<small>고른 수 / 전체 수</small>`(고른 수 = 체크된 항목 수). 모델은 한 줄 하나: 체크 상자 `input[type=checkbox][data-shown]`(지금 속성 그대로) → id(말줄임, title 전체) → `새 모델` 배지 → 역할에 쓰면 `사용 중` muted 글자 → 창 칸(지금 조건·속성 그대로).
- `cmd/theora/console/console.js`: 찾기 입력 때 id에 대소문자 무시 부분 일치하지 않는 줄과 남은 줄이 없는 묶음을 `hidden`으로 둔다. 모두 숨으면 `일치하는 모델 없음`을 보인다. `paintShownModels` 재표시가 열림·포커스와 함께 찾기 값과 거르기를 유지한다. 목록을 닫았다 열면 찾기 값은 빈 값이다. `menuItems`는 숨은 줄 안의 항목을 빼고, `menuKey`는 찾기 칸 안의 Home·End를 가로채지 않는다.
- `docs/core/design/18-console.md` §18.9 사용 모델 단락 끝에 "펼친 목록은 위에 찾기 칸(대소문자 무시 부분 일치, 일치 없는 provider 묶음은 숨김)을 두고, 재표시는 찾기 값을 유지하며 다시 열면 비운다. 키보드 이동은 보이는 항목만 돈다."를 붙인다.
- `cmd/theora/console/console.css`: `.shown-menu`가 공통 표면·묶음 머리·항목·다중 체크 상자를 쓰고 폭 360(화면 안)이다. 581–587행의 가로 나열 규칙은 지운다.
- `cmd/theora/console_account_table_test.mjs`(기존 사용 모델 검사에 이어서): 찾기 입력 뒤 보이는 체크 상자가 모두 그 글자를 포함하고 일치 없는 묶음이 숨는지, 일치 없음 문구, 묶음 머리의 `n / m` 글자, 거른 뒤 아래 화살표가 숨은 항목을 건너뛰는지, 찾기 칸의 Home이 가로채이지 않는지, 재표시 뒤 찾기 값 유지와 다시 열 때 빈 값을 본다.

리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1`.

### column-filter — 표 열 필터 목록을 공통 모양으로 바꾼다 (부족 6) — deps: menu-base

- `cmd/theora/console/table.js` `columnMenu`·`columnFilter`: 찾기 칸은 공통 찾기 칸, 옵션은 `.menu-check` 상자(지금 `.column-check` 대체) → 값(한 줄 말줄임, `title` 전체) → 오른쪽 개수다. `지우기`는 구분선 뒤 동작 줄 항목이다. id·role·`aria-*`·`data-column-*`·개수 글자·키보드는 그대로다.
- `cmd/theora/console/console.css`: `.column-menu`가 공통 표면·항목·다중 체크 상자·동작 줄을 쓴다. 목록 따로 240 스크롤과 폭 100% `지우기` 규칙은 지운다. 823–833행의 다른 규칙도 공통으로 대체한다.
- `cmd/theora/console_board_columns_test.mjs`: 옵션마다 `title`이 값 전체인지 본다(말줄인 값을 보는 길, 원칙 14). 기존 동작 단언은 그대로다.

리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestConsoleExecution|TestConsoleTables)$' -count=1`.

### design-model-list — 설계 대화 모델 목록을 provider로 묶는다 (부족 7) — deps: menu-base

- `cmd/theora/console/design.js` `paintModelList`: 거른 옵션을 provider 순서(`V.providerIDs()`)대로 묶어 `role="group"`·`aria-label`이 provider 이름인 묶음과 공통 묶음 머리를 두고, 옵션 글자는 모델 id만, 맨 앞 `.menu-check`(고른 모델만 체크 아이콘)를 둔다. 옵션 id·`data-value`·`aria-selected`·키보드 순서(묶음 순서대로 옵션 전체)·`aria-activedescendant`는 그대로다. 트리거 title은 지금처럼 `provider / model`.
- `cmd/theora/console/console.css`: `#design-model-menu`·`#design-model-list` 규칙을 공통 표면·찾기 칸·묶음 머리·항목으로 바꾼다. 활성 옵션은 outline 대신 hover 바탕이다. 위로 열리는 자리(`bottom:100%`)는 그대로다.
- 테스트 준비 고침: `console_rows_test.mjs` 133행 근처의 옵션 글자 `orca / ocean` 단언을 옵션 글자 `ocean`과 그 옵션이 든 묶음의 `aria-label` provider 이름으로 바꾸고, 141행 `pickDesign`의 옵션 기대값도 맞춘다. 옵션 순서 단언(132행)은 그대로 성립해야 한다.

리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestConsoleScreen|TestConsoleChat)$' -count=1`.

### account-groups — Provider 계정 표의 묶음 행을 표 묶음 행 모양으로 바꾼다 (부족 8) — deps: menu-base

- `cmd/theora/console/views.js` `accountGroups`: 묶음 행을 `<tr class="provider-group group">`으로 두고 칸 안을 Task 표 묶음 행과 같은 구성(상태 점 → 이름 → `.count`)으로 둔다. `.provider-band` 래퍼는 지운다. 오류 행·빈 행은 그대로다.
- `cmd/theora/console/console.css`: `.provider-band` 규칙과 `.provider-group>td{padding:0}`를 지우고 묶음 행은 `tr.group` 규칙을 그대로 쓴다.
- 새 검사는 없다(모양만 바뀐다). 기존 묶음 행 검사(97·196행)가 그대로 통과해야 한다.

리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1`.
