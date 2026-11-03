---
description: 설계 대화의 사진을 화면 안 dialog 뷰어로 여는 현재 구조. 사진 집합 소유권, 확대·이동·전체화면, 수명 정리, 지켜야 할 경계
---

# 대화 사진 뷰어

`chat-photo-viewer` Goal(`docs/design/chat-photo-viewer.md`)이 만든 현재 구조다. 이전에는 보낸 사진이 `target="_blank"` 링크라 PWA에서 대화를 벗어났다. 지금은 보낸 사진과 입력란·결정 카드·전송 기록의 사진 모두 대화 컨트롤러 안의 `dialog` 하나로 열고, 닫으면 읽던 자리와 작성값으로 돌아온다. 정본은 `docs/core/design/20-design-chat.md` §20.9, 모양은 `docs/core/ui-design-standard.md` §5.11(대화 사진 보기 예외), 계약 문장은 `docs/core/TESTS.md`의 `ConsolePhotoViewer`다. 말풍선과 입력부는 [[console-chat-thread]]·[[console-chat-composer]], 서버 쪽 첨부는 [[design-chat]], 번들 구조는 [[console-ui]]를 본다.

이 위키는 아래 코드를 읽고 확인했으며 실제 브라우저·PWA·터치·전체화면 관찰은 하지 않았다. 설계상 모양 확인과 실기기 확인은 착륙 뒤 운영자·사용자 몫이다([[recent-goals]]의 읽을 때 주의 참고).

## 어디에 있는가

| 파일 | 책임 |
| --- | --- |
| `cmd/theora/console/design.js.d/27-photo-viewer.js` | 뷰어 본체. `let photo`(열린 뷰어 하나), `openSentPhoto`, `openPhoto`, `loadPhoto`, `drawPhoto`, `zoomPhoto`, 포인터 처리, 전체화면, `closePhoto` |
| `cmd/theora/console/console.css.d/39-photo-viewer.css` | 넓은 dialog 표면, 머리·무대·도구 줄, 전체 보기와 `:fullscreen`, 터치 크기 |
| `design.js.d/00-templates.js` | 보낸 사진을 `button.design-file[data-photo-id]`로(텍스트 첨부는 기존 `<a>`), `isPhoto`, `localFileLabel`(작성·결정·로컬 말풍선의 보기 버튼) |
| `design.js.d/26-files.js` | `bindLocalPhoto`(로컬 사진 보기 연결), 보낸 사진 버튼 바인딩(`data-photo-id` → `openSentPhoto`) |
| `design.js.d/28-choice.js`, `30-send.js` | 결정 카드 답 칩과 로컬 전송 말풍선이 `bindLocalPhoto`를 부름 |
| `design.js.d/12-panels.js`, `14-draw.js` | 화면 이탈·출처 이동 때 `closePhoto(false)` |
| `cmd/theora/console/console_photo_viewer_test.mjs`, `console_photo_viewer_contract_test.go` | DOM fixture에서 실제 모듈을 실행하는 `TestConsolePhotoViewer` |

뷰어는 새 전역 상태·저장 표·API·외부 라이브러리를 두지 않고 `create` 안의 조각이다. 문구 키는 `core/lang/<언어>/chat.json`(`ko`는 원문 키라 표 없음)에 있다.

## 사진 집합은 호출 경로가 소유한다

`openPhoto(items, index, trigger, source, chat)`는 항목 배열(`name`, `mime`, `read()`), 시작 위치, 포커스 복귀 대상을 받는 최소 경계다. 원격과 로컬 바이트의 차이는 `read()`를 만든 쪽이 가진다.

- **보낸 사진** (`openSentPhoto`): 열 때 `data.turns`에서 `delivery!=='cancelled'` 턴의 PNG·JPEG 첨부를 턴 순서 다음 첨부 순서로 모은다. 현재 DOM의 접힘과 무관하다. 읽기는 기존 `get('/api/design/attachment/<id>', 'arrayBuffer', source)`이므로 출처가 다른 같은 숫자 id와 섞이지 않는다. 시작 위치는 `button.dataset.photoId`로 찾는다. 열 때 목록을 고정해서 같은 대화의 새 답/SSE 갱신은 열린 사진과 순서를 바꾸지 않는다.
- **로컬 사진** (`bindLocalPhoto(button, items, file, owner)`): `items`는 소유자의 첨부 목록이다. 일반 작성·대기 글 수정은 현재 `files`(소유자 `editor`), 결정 카드는 그 질문 답의 목록(소유자 `answer`), 전송 기록은 그 요청의 `r.files`(소유자 `r`)다. 클릭 때 `isPhoto`로 PNG·JPEG만 골라 `indexOf(file)`로 객체 정체성으로 시작 위치를 찾는다. 텍스트 첨부가 섞여도 인덱스가 틀어지지 않는 이유다. 항목은 열 때 `new Blob([a.bytes])`로 바이트를 고정하므로 원래 칩이 제거되거나 수용으로 말풍선이 교체되어도 열린 사진은 유지된다. 검증·축소가 끝난 바이트만 쓰고 축소 전 원본을 새로 보관하지 않는다.
- **내 글 말풍선의 위치**: 보낸 사진 버튼과 로컬 전송 글의 `data-local-photo` 버튼은 말풍선 위쪽 첨부 격자(`bubbleFiles`) 안에 있다. 뷰어가 쓰는 소유 배열·객체·`data-photo-id`는 DOM 순서가 아니라 데이터에서 오므로 배치가 바뀌어도 사진 집합 규칙은 같다([[console-chat-thread]]의 "내 글 말풍선").
- **보기 버튼과 제거 버튼은 따로다.** 보기 클릭은 `stopPropagation`하고, 제거는 뷰어를 열지 않는다. 잠긴 작성란(결정 카드 대기·전송 중)에서도 보기는 되고 제거·전송 잠금은 그대로다.
- **포커스 복귀 대상이 사라지는 경우**: 로컬 보기 버튼은 다시 그려지면 노드가 바뀐다. `bindLocalPhoto`가 노드 대신 `find()`로 `photoFile`·`photoOwner`가 같은 현재 버튼을 찾는 가짜 trigger(`isConnected` getter, `focus`)를 넘긴다. 닫을 때 `focusChatTrigger`(`16-contents.js`)가 trigger → 대화 머리 메뉴 버튼 → 목록 버튼 순으로 보이는 첫 대상에 `preventScroll`로 포커스한다. textarea에는 강제 포커스하지 않아 모바일 키보드를 올리지 않는다.

## 표면과 조작

- `openPhoto`가 `dialog.design-photo-viewer`를 `document.body`에 붙이고 `showModal()`한다. `.design-messages` 재그리기 밖이라 대화 갱신에 지워지지 않는다. 처음 포커스는 닫기 버튼이다.
- 머리 한 줄: 파일명 버튼(`.photo-name`, 누르면 `aria-expanded`로 전체 이름을 줄바꿈해 읽음)·`현재 / 전체`·닫기. 이전/다음은 `V.icons.down` 하나를 CSS로 각각 90도·-90도 돌려 쓴다(`39-photo-viewer.css`). 존재하지 않는 `left/right` 아이콘 키를 가정했던 지적이 있었다([[review-lessons]]). 한 장이면 이동 버튼을 숨기고 양 끝 방향은 `disabled`이며 순환하지 않는다.
- 그리기: `loadPhoto`가 `read()` → `createImageBitmap(Blob)` → `drawPhoto`로 canvas에 그린다. 화면용 blob/data URL은 없다. 읽는 중/실패는 `.photo-status`에 나오고 실패해도 이전·다음·닫기는 유지되며 자동 재시도는 없다. `drawPhoto`는 `Math.min(1, ...)`로 작은 사진을 기본 맞춤에서 키우지 않고 `devicePixelRatio`로 canvas 해상도를 맞춘다. `ResizeObserver`가 무대 크기 변화에 다시 그린다.
- **확대·이동**: `zoomPhoto(state, factor, x, y, dx, dy)` 하나가 배율(1 이상)과 기준점 이동을 함께 계산해 한 번 그린다. 휠은 커서 아래 지점을 기준으로 한다(`Math.exp(-deltaY*0.002)`). 버튼·키보드 +/-·`=`는 1.25배이며 기준점 이동량은 0이다. 핀치는 두 포인터의 거리 비와 중심 이동을 같은 호출에 넘긴다(`photoPointerMove`). 한 포인터는 확대된 사진을 끈다. 이동은 `drawPhoto`에서 실제 표시 경계로 제한하고 비유한 값은 거부한다. 맞춤 버튼이나 사진 전환(`loadPhoto`)은 배율·이동을 초기화하고 크기 변화 때는 `fit` 비율로 이동을 이어 받는다. pointercancel·lostpointercapture는 `endPhotoGesture`로 조작을 끝낸다. `touch-action:none`은 `.photo-image` 무대에만 있다.
- **키보드**: dialog의 `keydown`이 ←·→(이동), +/=/-(확대·축소), Esc(닫기)를 처리하고 `stopPropagation`으로 대화의 Esc 중지 처리에 닿지 않게 한다. `cancel` 이벤트도 같은 방식이다. 생성 중지로의 전파 차단은 이 두 리스너가 맡는다.
- **전체화면** (`togglePhotoFull`, `setPhotoFull`, `photoFullChanged`): 버튼은 `aria-pressed`를 가진 앱 전체 보기(`.photo-full-view`가 dialog를 가시 영역보다 키움)와 기본 팝업을 전환한다. native 요청 대상은 dialog가 아니라 그 안의 `.photo-surface`다. Fullscreen API가 dialog 자체를 허용하지 않아 소유자를 표면으로 두었고(L14708.0), 요청·`fullscreenchange`·Esc/cancel·닫기·CSS `:fullscreen`이 모두 이 표면을 가리킨다. 미지원/거부면 앱 전체 보기를 유지하고 `.photo-full-status`에 브라우저 전체화면이 아니라는 안내를 쓴다. native 해제는 `fullscreenchange`로만 판정하며 브라우저 Esc가 전체화면만 풀면 뷰어는 남는다. `fullSequence`로 닫힌 뒤 늦게 끝난 요청이 다시 남지 않게 한다.
- **터치**: `39-photo-viewer.css`의 `(hover:none),(pointer:coarse)` 규칙이 버튼 44×44를 지정한다. 확대·축소·맞춤·전체화면 도구는 한 줄에서 가로 스크롤한다. 네 도구는 `small-label` 글자 버튼이다(L14708.2). 대화 모양·px는 자동 단언하지 않는다.

## 수명과 정리

- 열린 뷰어는 컨트롤러당 하나다(`photo`). `openPhoto`는 먼저 `closePhoto(false)`를 부르고, 열기 전에 읽던 위치(`reading`)를 잡아 두며 닫으면 `applyReading`으로 돌린다.
- `loadPhoto`의 `sequence`와 `photo!==state` 검사가 늦은 읽기·디코딩 결과를 막고 쓰지 않는 `ImageBitmap`을 닫는다. 전체 사진 선행 캐시는 없다.
- `closePhoto(back=true)`는 세대 증가, `ResizeObserver`·`fullscreenchange` 리스너 해제, bitmap 닫기, 자신이 연 native 전체화면 `exitFullscreen`, dialog 제거를 한다. `back`이 참이고 아직 같은 `(source, chat)`이며 본문이 보일 때만 포커스를 돌린다. 이탈·이동 경로는 `false`로 포커스를 훔치지 않는다.
- **정리 연결점**: `12-panels.js`의 `readingClose`(대화 전환·화면 이탈)와 본문이 숨는 패널 전환(`if(!showChat)`), `14-draw.js`의 새 대화(chat 0) 출처 변경이다. 같은 대화 갱신(`sameChat`)은 뷰어를 유지한다.
- **chat 0의 출처 변경**: `sameChat`은 chat 0 작성값 소유권도 뜻해서 출처가 바뀌어도 참이다. 뷰어 정리에 그대로 쓰면 이전 출처 사진이 남는다. 그래서 `14-draw.js`는 `chatSource!==source`를 따로 비교해 `closePhoto(false)`를 부르고, 작성값·기록은 건드리지 않는다(L14864.0).
- **첫 전송 수용 인계**: `30-send.js`의 `showAccepted`는 새 대화의 첫 수용에서 `navigate(..., {adopt})` 콜백 안에서 `chatID`를 채택하며 같은 자리에서 열린 뷰어의 `photo.chat`·`photo.source`도 새 값으로 옮긴다. 이 인계가 없으면 `closePhoto`의 복귀 조건이 어긋난다(L14829.0). 다른 대화로 옮겨 간 뒤 늦게 도착한 수용은 기존 `active()` 검사로 걸러져 그 뷰어에 영향을 주지 않는다.

## 하지 않는 것

새 이미지 형식·영상·텍스트 뷰어, 본문 Markdown 그림·프로필 사진, 편집·회전·다운로드·썸네일 띠, 스와이프 전환, 모바일 뒤로가기용 방문 이력은 없다. 업로드 한도·DB·PWA·푸시·보안(§20.2, §18.2)은 바뀌지 않았다. 보기는 작성값·선택 범위·첨부·답·전송 기록을 바꾸거나 저장하지 않으며 localStorage/IndexedDB 상태를 추가하지 않는다.

## 알아 둘 점

- 설계 §3은 "같은 뷰어에 native fullscreen을 요청"이라 쓰지만 현재 코드의 요청 대상은 dialog 안 `.photo-surface`다. 코드가 맞다.
- 이 위키는 `TestConsolePhotoViewer`가 다루는 항목(사진 순서, 늦은 읽기, 확대·핀치, 전체화면의 성공·거부·늦은 완료, 로컬 사진 경계, 출처 이동 정리, 첫 수용 인계)을 `console_photo_viewer_test.mjs`의 테스트 이름으로만 확인했고 실행하지는 않았다.
