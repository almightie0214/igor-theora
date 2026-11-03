---
description: 휴대폰 콘솔의 당겨서 새로고침 — Touch Events 입력 제어기, 공유 페이지 이탈 보호, 대화 작성값 저장 소유권, 표시, 검증과 확인하지 못한 것
---

# 콘솔 당겨서 새로고침 (휴대폰)

홈 화면 앱에는 브라우저 새로고침 조작이 없고 콘솔은 문서 스크롤을 고정한 채 내부 패널만 스크롤한다(`cmd/theora/console/console.css.d/02-base.css`). 그래서 휴대폰 배치의 보이는 본문을 맨 위에서 아래로 충분히 당겼다 놓으면 **현재 URL의 `location.reload()`를 한 번** 실행한다. 설계는 `docs/design/pull-refresh.md`, 정본 규칙은 `docs/core/design/18-console.md` §18.4(`휴대폰 당김 새로고침`·페이지 이탈 보호)와 `docs/core/design/20-design-chat.md` §20.9의 작성값 저장 문단이다. 콘솔 전체 구조는 [[console-ui]]를 본다.

## 하는 것과 하지 않는 것

- 패널 데이터만 다시 읽는 `refresh()`(`console.js.d/48-refresh.js`)나 PC의 UI 재시작과 다른 길이다. 새 자산과 끊긴 연결까지 문서째 다시 읽는다. 서버 API·설정 언어·대화 생성·Task 실행은 요청하지 않는다.
- 별도 새로고침 버튼·메뉴·상시 띠는 없다. PC 우클릭 제스처([[console-mouse-gestures]])에 터치를 섞지도 않는다.
- 전체 문서 스크롤 전환, service worker·오프라인 캐시, 주기 polling, 페이지 메모리의 표 정렬·열 필터 영속화는 하지 않았다. 재로딩 뒤 화면은 URL과 이미 저장된 작성값을 따른다.
- 당김 거리 88 CSS px와 6 CSS px 흔들림 구간은 표준의 터치 대상 44px 두 개 길이와 기존 끌기 기준을 가져온 **설계 제안값**이지 사용성 측정이 아니다.

## 코드 구조

| 책임 | 파일 | 핵심 |
| --- | --- | --- |
| 입력·표시·한 번 실행 | `cmd/theora/console/console.js.d/21-pull-refresh.js` | `pullCandidate`, `pullRequest`, `pullCandidateValid`, `samplePull`, `reloadFromPull`, `cancelPullRefresh` |
| 표시 CSS | `cmd/theora/console/console.css.d/53-pull-refresh.css` | `.pull-refresh-state` (이 표시만 소유) |
| 이탈 보호(언어 변경과 공유) | `console.js.d/22-header.js` | `languageDirty`, `askPageLeave`, `leavePage`, `switchLanguage` |
| 주소·탐색 경계 연결 | `console.js.d/02-route.js`(`address`), `08-route-apply.js`(`navigate`) | 둘 다 `cancelPullRefresh()`를 부른다 |
| 대화 작성값 저장 소유 | `cmd/theora/console/design.js.d/10-compose.js`, `26-files.js`, `30-send.js` | `storeCompose`, `releaseCompose`, `chatIdle` |
| 번역 | `core/lang/{en,ja,zh-Hans,zh-Hant}/base.json` | `당겨서 새로고침`·`놓으면 새로고침`·`새로고침`·확인 문장(ko는 원문 키) |

`console.js.d/`는 이름순으로 이어 붙으므로 `21-pull-refresh.js`가 `state`·`touchLayout`·`$`를 쓰고, `22-header.js`의 `leavePage`는 호출 시점에 정의되어 있다.

## 입력 제어기 (`21-pull-refresh.js`)

- 이벤트는 `touchstart`·`touchmove`·`touchend`·`touchcancel`을 **문서 capture 단계**로 받는다. 네이티브 세로 스크롤이 시작되면 취소될 수 있는 Pointer Events에 기대지 않고 전역 `touch-action:none`도 쓰지 않는다. `touchmove`만 `passive:false`이고 **소유가 확정된 후보의 취소 가능한 이벤트에서만** `preventDefault()`한다.
- 시작 조건: `pullEnvironment()`가 폭 689px 미만·`touchLayout.matches`·문서 표시·`body.inert` 아님·`visualViewport.scale===1`을 요구한다. 설치 여부나 user-agent는 보지 않아 같은 크기의 브라우저 탭도 같다. 한 손가락, 편집 요소 포커스 없음, 열린 dialog·popover·받은편지함·`quota-menu` 없음(`pullSurfaceOpen`), 비어 있지 않은 글 선택 없음이 필요하다.
- 시작 대상 제외: 입력·버튼·링크·슬라이더·이미지(`img`·`image`·`[role="img"]`)·사진 뷰어·첨부(`.design-file`)·크기 조절 손잡이·끌기 손잡이·`contenteditable`·`iframe` 등 `touchstart` 안의 `closest` 선택자다. 일반 글·목록 본문에서 당긴다.
- 스크롤 경로: 시작 노드에서 `#stage`까지 `pullPath`로 조상 목록을 고정한다. `pullPathValid`는 **모든** 조상이 연결·부모 관계 유지·`hidden`/`inert` 아님·`display:none` 아님·`scrollTop<=0`이어야 하며(음수 탄성은 맨 위), 안쪽이 맨 위여도 바깥이 내려가 있으면 시작하지 않는다. 다른 패널이나 document로 대신 고르지 않는다. 넘침 없는 `overflow:auto/scroll` 본문도 허용된다.
  - 가시성은 시작 대상 노드에만 `checkVisibility()`를 요구한다. 조상 전부에 요구하면 `display:contents`처럼 자기 상자가 없는 조상(제공 답 템플릿의 일반 글)이 있는 보이는 본문을 거부하기 때문이다. `display:none` 조상은 자손도 숨기므로 별도로 막는다([[review-lessons]] L16840.1).
- 판정: `samplePull`이 6px 미만이거나 두 축이 같으면 기다리고, 위쪽·가로가 더 큰 이동으로 확정되면 후보를 포기하며(나중에 아래로 와도 되살리지 않음), 세로 아래가 더 크면 소유한다. 거리 `dy>=88`이면 `ready`, 되돌리면 다시 `pull`이다. 타이머·속도 조건은 없다.
- 실행: `touchend`에서 손가락이 모두 떼였고 후보가 여전히 유효하며 최종 거리가 88 이상일 때만 `reloadFromPull`을 한 번 호출한다. 손을 놓기 전에는 재로딩하지 않는다.
- 취소(`cancelPullRefresh`): 추가 손가락(후보가 있을 때 들어온 두 번째 `touchstart`), `touchcancel`, 이동 중 무효, 스크롤 이벤트로 경로가 맨 위를 벗어남, `toggle`로 표면 열림, 편집 요소 `focusin`, 문서 숨김·blur·resize·`visualViewport` resize/scroll·`touchLayout` change·popstate·hashchange, 시작 노드/경로 제거(후보 수명 안의 `MutationObserver`), 주소 변경(`02-route.js`의 `address`)과 탐색 시도(`navigate`)다. 취소 뒤 남은 `touchend`는 실행하지 않고 다음 독립 입력은 정상이다. 진행 중 `pullRequest`가 있으면 abort해 이탈 절차도 버린다.

## 페이지 이탈 보호 (`22-header.js`)

언어 변경과 당김, [[console-mouse-gestures|마우스 제스처]]의 새로고침이 **같은 `leavePage(options)`**를 쓴다. 두 번째 작성값 검사나 별도 초안 저장소는 없다. 옵션은 확인 dialog의 `id`·`title`·`note`·`confirm`, 취소용 `signal`, 같은 화면 판정 `current`, 마지막 동작 `commit`이다.

순서(`leavePage`):

1. `state.languageBusy`를 진행 잠금으로 쓰고(이미 잠겼거나 `signal`이 중단됐으면 즉시 반환) `document.body.inert=true`로 편집을 잠근다. 원래 inert 값과 포커스·선택 범위를 기억한다.
2. `leaveSettings()`(설정 저장 큐 비우기, `08-route-apply.js`)와 `design.chatIdle()`(대화 첨부 읽기·초안 저장 대기)를 기다린다. 각 대기 뒤 `current()`로 같은 화면인지 확인한다.
3. `languageDirty()`(설정 폼 `settingsFormDirty`·`state.saveDrafts`·`.design-file`·입력/select/체크/contenteditable의 기본값 대비 변경) 또는 `chatIdle()`이 돌려준 작성 여부가 참이면 `askPageLeave`의 확인 dialog를 연다. 깨끗하면 묻지 않는다.
4. 확정되었거나 깨끗하고 `current()`이면 `options.commit()`을 호출한다. 취소·Esc·`signal` 중단·예외에서는 진행 잠금을 풀고 body inert를 **원래 값**으로 되돌리며 같은 화면이면 포커스·선택을 복원한다. 오류는 기존 `fail`로 알린다.

- 당김의 `commit`은 `location.reload()` 하나다. 확인 문구는 `새로고침하면 작성 중인 내용이 사라질 수 있습니다. 계속할까요?`와 [취소]·[새로고침]이다. 언어 변경(`switchLanguage`)은 자기 문구로 `/settings/language`를 저장한 뒤 reload하며 기존 저장·실패·포커스 동작을 유지한다.
- `reloadFromPull`의 `current`는 시작 주소·`state.navigation` 세대·문서 표시를 확인한다. 대기·확인 중에 탐색했다 같은 주소로 돌아와도 `navigation` 세대가 달라 이전 실행은 버려진다. 완료·실패 때 표시(`pullState`)와 `pullRequest`를 정리한다.
- 중요: **대기 완료는 저장 성공이 아니다.** `leaveSettings()`와 `chatIdle()`이 끝났다는 사실만으로 깨끗하다고 보면 저장 실패한 값을 확인 없이 잃는다. 그래서 아래 대화 저장 소유권이 남은 미저장 값을 `chatIdle()`의 반환에 넣는다.

## 대화 작성값 저장 소유권 (`design.js.d`)

대화 입력의 글·첨부는 IndexedDB `theora-design`/`compose`에 저장된다([[console-chat-thread]]의 저장 절). 화면을 떠난 뒤 끝나는 첨부 쓰기가 있고 저장은 실패할 수 있어서, 당김 새로고침 때문에 다음 규칙을 한 소유 지점에 모았다.

- `pendingFiles`(키별 `{key,text,files,jobs,unsaved,value}`) 항목은 **저장이 성공할 때까지** 글·파일 바이트를 메모리에 유지한다. `10-compose.js`의 `storeCompose(draft)`가 일반 저장(`saveCompose`)과 비가시 첨부 writer(`26-files.js`의 `queueFiles`)의 공통 쓰기이며 쓰기 전에 `unsaved=true`로 표시한다. 같은 스냅샷(`draft.value`)의 성공만 `unsaved`를 지우고, 쓰기 실패는 삼키되 값은 남긴다.
- `releaseCompose(draft)`가 항목 해제 규칙의 유일한 자리다. 첨부 작업(`jobs`)이 없고 `unsaved`가 아니며 현재 map의 항목이 같은 객체일 때만 지운다. 일반 저장 성공, 첨부 종료(`queueFiles`의 `finally`), 비가시 거절 인계 종료(`30-send.js`의 `restoreRequest` 안 `finally`)가 모두 이 함수를 부른다. 인계 중 재방문해 편집한 최신 글을 앞 인계의 종료가 지우지 않게 하려는 경계다(L16902.0). `acceptedCompose`의 `pendingFiles` 키 이동은 같은 객체를 옮기므로 미저장 상태가 이어진다.
- `loadCompose`는 `pendingFiles`의 항목을 저장된 값보다 먼저 복원한다. 그래서 확인 dialog를 취소하고 원래 대화로 돌아오면 미저장 글·첨부를 다시 편집·저장할 수 있다.
- `chatIdle()`은 `editor.composeLoad`와 첨부·선택 카드·저장 큐가 안정될 때까지 기다린 뒤, 현재 입력 글·첨부 **또는 `unsaved`가 남은 어떤 항목**이 있으면 참을 돌려준다. 다른 빈 작성창으로 바뀌었어도 마찬가지다.
- 새 저장소·전송 상태·자동 재시도는 만들지 않았다. 요청 기록(`send:` 키)의 저장·삭제와 수용/거절 의미는 그대로다.

## 표시 (`53-pull-refresh.css`, `paintPullState`)

- `#stage`에 붙인 `role="status"` 요소 하나(`.pull-refresh-state`)가 입력 수명 동안에만 보인다. 당김은 `down` 아이콘+`당겨서 새로고침`, 준비는 `refresh` 아이콘+`놓으면 새로고침`, 대기/실행은 `spinner`+`새로고침 중`이다. 같은 단계에서는 다시 그리지 않아 보조기기 알림이 이동마다 반복되지 않는다.
- `position:absolute`·`pointer-events:none`이라 헤더·본문 크기와 스크롤을 옮기지 않는다. `z-index:8`은 같은 stage의 전체 폭 Task·프로젝트 상세(z-index 6과 불투명 배경) 위에 보이게 한 값이다(L16840.2). 간격은 `--sp-2`·`--sp-3`·`--sp-6` 토큰만 쓴다(UI 표준 §3.4, L16840.3). `prefers-reduced-motion`이면 spinner 회전을 끈다. 모양·px는 자동 단언하지 않는다.

## 검증과 확인하지 못한 것

- `TestConsolePullRefresh`(`cmd/theora/console/console_pull_refresh_test.go`가 같은 폴더의 `console_pull_refresh_test.mjs`를 `runConsoleBrowser`로 실행)는 실제 제공 모듈에 Touch Events를 보내 정상 release의 한 번 reload, 임계 미달·되돌림, 중간 스크롤·안쪽/바깥 스크롤·예외 대상·열린 표면·확대, 후보 중 노드 제거·주소 변경·취소와 다음 입력, 설정 저장 대기 중 탐색·중복 당김, 작성값 확인 취소·확정·오류, 실제 IndexedDB `tx.onerror`로 실패시킨 비가시 첨부·교체된 작성창·거절 인계 재방문, 답 템플릿의 `display:contents` 경로를 다룬다. 계약 문장은 `docs/core/TESTS.md`의 `ConsolePullRefresh`다. 공통 DOM·터치 대역은 `console_dom_fixture.mjs`, 대화 저장소 준비는 `console_compose_fixture.mjs`에 있고 언어 전환 회귀는 Go가 언어를 정하므로 `cmd/theora`에 남은 `console_language_test.mjs`(`TestConsoleLanguage`)가 맡는다. 이 위키는 테스트를 다시 실행하지 않았다.
- 설계상 착륙 뒤 운영자와 사용자가 확인할 몫이며 이 위키는 결과를 확인하지 못했다: 1440×900·1024×768·390×844 라이트·다크 화면 관찰, 실제 폰(기종·OS·브라우저 계열은 설계가 등록 전 미결정으로 남긴 항목)의 정상 당김·중간 스크롤·가로 스크롤·사진 핀치·짧은 당김·키보드·메뉴 열림·글/첨부가 있는 상태의 취소·확정, 증거 위치 `.theora/evidence/pull-refresh/`. DOM fixture는 네이티브 스크롤·핀치와 운영 앱의 자산 반영을 입증하지 않는다.
