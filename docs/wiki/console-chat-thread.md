---
description: 설계 대화의 말풍선 구조. 내 글의 첨부→본문→메타 배치, 답 여백·시각 줄, 본문 복사, 작업 기록 줄, 대기 글 상태, 보내기 기록, 두 줄 목록 행의 현재 구조
---

# 대화 본문: 말풍선·작업 기록 줄·대기 글·보내기 기록·목록 행

`chat-bubbles` Goal(`docs/design/chat-bubbles.md`)이 만든 대화 화면에 `chat-work-line` Goal(`docs/design/chat-work-line.md`)이 작업 기록 줄과 보내기 버튼을 얇게 바꾼 현재 구조다. 정본은 `docs/core/design/20-design-chat.md` §20.8–§20.10, 모양은 `docs/core/ui-design-standard.md`다. 입력 줄과 모델 선택창은 [[console-chat-composer]], 서버가 주는 값과 대기열 규칙은 [[design-chat]], 번들 구조는 [[console-ui]]를 본다. 설계의 목표와 코드 사실을 구별하기 위해 아래는 `cmd/theora/console/design.js.d/`와 `console.css.d/38-design.css`를 읽고 확인한 것만 적는다. 폭·색·px는 자동 단언하지 않으며([[gate-and-quality-rules]]), 이 위키는 실제 브라우저 관찰을 하지 않았다.

## 말풍선 본문

`00-templates.js`의 `thread`가 턴마다 `article[data-thread-turn]`을 그리고 `turnRequest`(내 글), 작업 기록 줄, `answerBubble`(답), 승인·결정 카드를 이어 붙인다.

- 내 글은 오른쪽 `.design-user > .design-bubble.mine`, 답은 왼쪽 `.design-answer > (사진) + .design-answer-column`이다. 답 열 안 순서는 작업 기록 줄 `.design-work[data-progress]` → `.design-bubble.theirs` → `V.assistantTurn`(승인) → `decisionCard`(결정)다. 답이 없는 진행 턴은 말풍선 없이 줄만 둔다. 줄은 `run_id`가 있거나 아직 답·오류가 없는 진행 턴에만 생긴다. 승인·결정은 답 본문과 한 흐름에 섞이지 않게 말풍선 밖 카드로 둔다.
- **작업 기록 줄**: 테두리·배경·안쪽 여백이 없는 한 줄이다(`console.css.d/38-design.css`의 `.design-work`는 아래 간격만 준다. 예전 `.design-turn-card` 규칙은 없다). `20-progress.js`의 `mountProgress`가 노드를 `design-progress design-work`로 만들고, 머리 버튼 안 순서는 typing 점 → `.design-progress-text` → `.design-progress-activity` → 펼침 화살표다. 화살표는 접힘에서 `folded`로 오른쪽, 펼침에서 아래를 가리킨다. 펼침·로그 읽기·따라가기와 `.design-progress-head`·`-log` 이름은 그대로라 다른 fixture가 같은 이름으로 누른다. 사용자 요청이 "테두리 없이 얇게, 답 위쪽"이었기 때문에 카드가 아닌 줄이 되었다.
- **응답 중 배치**: `22-stream.js`의 `placeStream`이 스트림 노드(`.design-stream`)를 늘 작업 기록 줄의 다음 형제로 둔다. 답 후보가 있으면 `design-bubble theirs`를 켜고, 없으면 끈 채 상태 글만 보인다. 줄 안에 붙이는 분기는 없다. 줄 노드가 없으면 붙이지 않는다.
- **보내기 아이콘**: `answerBubble`이 답 말풍선 `.design-bubble-meta`의 직속 자식을 `[data-fold-content]`와 `data-fold-keep` 줄 둘로만 만든다. keep 줄 안 순서는 전달 `button.icon-btn.design-forward`(`data-forward-turn`, `aria-haspopup="menu"`, `aria-controls`)와 바로 뒤 메뉴 div `#design-forward-<id>`(`row-menu`, `popover`) → 복사 버튼(아래 "본문 복사 버튼") → 오른쪽 끝 시각 버튼 `.design-fold`다. 버튼은 글자 없이 `V.icons.forward`(`views.js.d/04-icons.js`, `reply`의 좌우 반전인 꺾인 오른쪽 화살표)만 담고 접근 이름·`data-tip`이 `다른 프로젝트로 보내기`다. `forwardable === true`인 답에만 있다. 메뉴 동작은 `18-assistant.js`의 `bindForward`가 같은 속성을 읽어 그대로 한다. 우클릭 메뉴는 두지 않기로 했다.
- **keep 줄에 두는 이유**: 접힘 CSS `[data-folded]>:not(.design-fold):not([data-fold-keep]){display:none!important}`가 메타의 다른 직속 자식을 숨기며 author `!important`가 popover 열림 표시보다 앞선다. 버튼이나 메뉴 div를 메타 직속에 두면 접힌 기본 상태에서 사라지거나 열리지 않으므로, 메타에 들어가는 모든 동작 요소는 keep 줄 안에 둔다. 크기는 24px 아이콘 버튼이고 터치(`(hover:none),(pointer:coarse)`)에서는 44×44다.
- **폭** (`chat-table-read`의 `wide-answer`, `docs/design/chat-table-read.md`): 내 글은 `.design-user>.design-bubble{width:85%}`로 오른쪽 정렬과 85% 비율을 유지한다. 답 열 `.design-answer-column`은 `flex:1;min-width:0;max-width:100%`라 사진과 gap을 뺀 남은 폭을 모두 쓴다. 689px 미만 휴대폰에서는 `.design-answer>.assistant-photo`가 숨고 답 열이 남은 폭을 쓰며 예전 95% 덮어쓰기 규칙은 없다. 머리·본문·로컬 메시지·입력부는 824px 상한과 그에 의존한 margin 없이 `.design-conversation`의 `--chat-pad`(800px 미만 12px, 그 밖 16px)만 좌우 여백으로 쓴다. 대기 글 버튼 줄(`.design-queue-actions`)은 85% 폭을 유지한다.
- **답 말풍선 오른쪽 여백과 본문 끝 간격** (`answer-spacing`의 `bubble-gap`, `docs/design/answer-spacing.md`): 답 열 전체를 줄이면 작업 기록 줄과 승인·결정 카드까지 좁아지므로 여백은 말풍선이 가진다. `38-design.css`의 `.design-bubble.theirs{margin-right:24px}`가 바깥 오른쪽 여백이고 `@media (width < 689px)` 안에서 8px로 줄어든다. 공용 `.design-bubble`의 안쪽 padding(8px 12px)과 왼쪽 시작점은 그대로다. `theirs`를 가진 저장 답·검토 답·오류·중단 표시·실시간 답 후보(`22-stream.js`)가 같은 규칙을 받고 새 JS 분기는 없다. 내 글·입력부·작업 기록·카드 폭은 이 규칙의 대상이 아니다. 24px와 8px는 실측한 최적값이 아니라 설계가 고른 값이다.
- **본문 끝과 시각 줄 사이**: 간격은 `.design-bubble.theirs` 아래 좁은 선택자가 본문/메타 경계에서 소유한다. 오류·중단 표시의 직속 `p[data-user]`와 일반 답 본문 `div[data-user]`의 마지막 자식, 그 안의 마지막 인용(`blockquote`) 안 마지막 자식, 마지막 목록 항목의 마지막 중첩 `ul/ol`처럼 말단으로 이어지는 사슬만 `margin-bottom:0`이 되고(`38-design.css`의 "terminal block chain" 주석 아래 규칙), 메타 앞은 `.design-bubble.theirs>.design-bubble-meta{margin-top:4px}`다. 중간 문단·목록 항목 사이 간격과 표 셀 안 문단은 건드리지 않으며 전역 `.markdown p`·버튼 규칙도 바꾸지 않았다. 말단 margin이 겹쳐 빈 문단 같은 공간이 생기던 것이 시각 줄이 멀어 보인 원인으로 설계는 추정했다(브라우저 실측은 하지 않았다). 시각 버튼 높이는 정밀 포인터에서만 `.design-bubble.theirs .design-bubble-meta .design-fold{min-height:24px}`로 작게 두고, 터치에서는 44×44를 그대로 지킨다.
- **답 속 표**: `.design-bubble.theirs .markdown-table tbody td`만 `white-space:normal;overflow:visible;text-overflow:clip;overflow-wrap:anywhere;vertical-align:top;height:auto`라 문장과 긴 URL·인라인 코드가 열 폭 안에서 줄바꿈된다. 전역 `td`(`02-base.css`의 한 줄·말줄임)·표 머리·작업 보드 등 다른 표는 그대로이고 공통 표 틀의 열 폭·정렬·조절·가로 스크롤(`.table-scroll`)을 그대로 쓴다. 이유는 비교 목록용 셀 규칙이 읽는 글에 새어 문장이 말줄임되었기 때문이다. 코드 블록·그림은 말풍선 안에서 가로 스크롤한다.
- 시각은 말풍선 안 오른쪽 아래다. 내 글의 시각은 펼침 없는 `<time>`, 답의 시각은 keep 줄 오른쪽의 `button.design-fold`(`aria-expanded`)이며 누르면 모델·소요·토큰이 시각 위에 펼쳐진다. 펼침은 `14-draw.js`의 `applyFolds`가 `turn:<id>` 키로 관리하며, 이 키는 폭과 무관하게 적용되고 다른 fold 키는 좁은 화면에서만 버튼이 생긴다. 휴대폰에서는 펼친 상세 줄을 한 줄 가로 스크롤로 둔다(`38-design.css`의 휴대폰 규칙).
- `cancelled` 턴은 `thread`가 걸러서 그리지 않고 날짜 구분선에서도 빠진다.
- 색은 테마 부분 `chat-message`(이름은 `내 말풍선`, id 유지)와 `chat-answer`(기본 `--bg-sub`)다(`console.css.d/01-parts.css`의 `--p-chat-answer-bg`, `theme.js` 부분 표·샘플).
- **첨부 사진**: 보낸 PNG·JPEG 첨부는 `attachment`(`00-templates.js`)가 링크가 아닌 `button.design-file[data-photo-id]`로 그려 화면 안 뷰어를 연다. 텍스트 첨부만 새 탭 `<a>`로 남는다. 뷰어는 [[console-photo-viewer]]를 본다. 내 글 말풍선 안의 배치는 아래 "내 글 말풍선" 절이 설명한다.

## 내 글 말풍선: 첨부 → 본문 → 메타

`chat-media-layout` Goal(`docs/design/chat-media-layout.md`의 `media-caption`)이 일반·대기·로컬 내 글을 한 말풍선 안의 세 영역으로 정리했다. 정본은 `docs/core/design/20-design-chat.md` §20.9, 모양은 `docs/core/ui-design-standard.md` §5.18이다. 파일마다 말풍선·시각·상태를 따로 만들지 않는다. 업로드 형식·개수·크기, 저장·전송 의미, 뷰어, 작성창·결정 카드 입력·답한 카드의 첨부 모양은 바뀌지 않았다. 이 위키는 코드만 읽었고 간격·정렬·격자의 실제 화면은 확인하지 못했다. 설계상 착륙 뒤 운영 관찰(1440×900·1024×768·390×844 라이트·다크, `.theora/evidence/chat-media-layout/`) 몫이다.

- **생성 순서**: `00-templates.js`의 `turnRequest`(저장·대기 글)는 `.design-bubble.mine > .design-user-row`(`bubbleFiles` 결과 → 본문 `p.design-message`) 다음에 `.design-bubble-meta.design-queue`를 둔다. `localBubble`(sending·uncertain·rejected)은 같은 `bubbleFiles` → 본문 → 메타 순서를 `.design-user-row` 래퍼 없이 말풍선 직속으로 둔다. 첨부가 없으면 `bubbleFiles`가 빈 문자열을 돌려주므로 빈 묶음이 생기지 않고, 본문이 비면 문단과 복사 버튼이 없다. 대기 글의 끼어들기·수정·취소 줄은 여전히 말풍선 밖이다.
- **한 묶음, 두 렌더러**: `bubbleFiles(items, render)`가 첨부 배열을 정렬·재분할하지 않고 원래 순서로 `.design-files.design-bubble-files`를 만들고 각 항목에 `data-media`를 붙인다. 파일(사진이 아닌 항목)은 `file`, 연속한 사진은 두 열 격자의 `photo`, 연속 사진 행의 홀수 마지막 사진은 `wide`다. 저장 글은 `attachment(a, source, attr)`가, 로컬 글은 `<span class="design-file">` 안에 `localFileLabel`을 넣는 렌더러가 항목을 만든다. 저장 글의 사진 버튼·파일 링크, 로컬 글의 `data-local-photo` 인덱스와 `30-send.js` `paintLocal`의 파일별 `bindLocalPhoto` 바인딩(`.design-file` 항목 수·순서가 `r.files`와 일치해야 한다)은 그대로 쓴다. 결정 카드 답은 여전히 옛 `attachments`로 그린다([[console-photo-viewer]]).
- **CSS 소유**: `38-design.css`의 `.design-bubble.mine .design-bubble-files`가 두 열 grid이고 `[data-media=file|wide]`는 전체 행(`grid-column:1/-1`)이다. 칩 배경·테두리·안쪽 여백은 `.design-bubble-files>.design-file`에서 지우며 말풍선이 묶음을 소유한다. 사진은 `width:auto;height:auto;max-width:100%;max-height:96px`로 비율을 유지한다. 말풍선(`.design-bubble.mine`)이 `container-type:inline-size`이고 `@container (width < 94px)`에서 한 열로 바뀐다. 그래서 작성창·결정 카드가 쓰는 공용 `.design-files`·`.design-file` 규칙은 바뀌지 않는다. 터치(`(hover:none),(pointer:coarse)`)에서 묶음 안 버튼·링크는 `min-height:44px`다. 94px·96px·두 열은 측정한 최적값이 아니라 설계가 고른 값이다.
- **간격**: 본문 끝(또는 첨부만 있으면 첨부 끝)에서 메타까지는 `.design-bubble.mine>.design-bubble-meta{margin-top:4px}` 하나가 소유하고 첨부와 본문 사이는 `.design-bubble-files+.design-message{margin-top:6px}`다. 예전 빈 `.design-files`의 위쪽 여백은 더해지지 않는다. 메타 줄은 `align-items:center`이고 `.design-queue [data-delivery]`·`.design-bubble-meta time`은 inline-flex 가운데 정렬, `.design-delivery-icon`은 `line-height:0`·`svg{display:block}`라 안쪽 글자 baseline이 정렬에 끼지 않는다. 같은 `[data-delivery]` 슬롯 규칙은 답한 결정 카드 메타(`.design-choice-meta`)에도 적용된다. 체크 하나만 `transform`으로 옮기는 보정은 없다.
- **공용 규칙과 겹칠 때의 특이도**: 말풍선 전용 미리보기 크기 규칙 `.design-bubble-files .design-file :is(img,canvas)`(0,2,1)가 뒤에 나오는 공용 `.design-file img`·`.design-file canvas`(0,1,1)와 같은 특이도였을 때 공용 `max-width:96px`가 셀 상대 `max-width:100%`를 덮어 좁은 격자에서 미리보기가 겹쳤다. 크기를 소유하는 선택자에 `.design-file` 경계를 넣어 이기게 했고 좁은 폭용 예외 분기는 추가하지 않았다. sending·uncertain·rejected 로컬 글의 canvas와 저장 글 `img`가 같은 규칙을 쓴다([[review-lessons]]의 L15969.0).
- **검사**: `TestConsoleChat/ChatDOM`의 말풍선·대기 글·요청 말풍선·복사 항목과 `TestConsolePhotoViewer`가 혼합 첨부의 사진·파일 대상과 동작 독립성을 검사하는 것이 설계의 약속이다. 격자 행 수·px·CSS 문자열은 자동 단언하지 않는다. 이 위키는 테스트를 실행하지 않았고 본문까지 대조하지 않았다.

## 본문 복사 버튼

`bubble-copy` Goal(`docs/design/bubble-copy.md`)이 본문이 있는 말풍선에 `복사` 아이콘 버튼 하나를 더했고, `copy-by-clock` Goal(`docs/design/copy-by-clock.md`)이 그 자리를 우상단에서 하단 시각 바로 왼쪽으로 옮겼다. 정본은 `docs/core/design/20-design-chat.md` §20.8–§20.9, 모양은 `docs/core/ui-design-standard.md` §5.18이다. 새 서버 API·저장 상태는 없고 브라우저의 `navigator.clipboard.writeText`만 쓴다. 실제 화면·붙여넣기 관찰은 설계상 착륙 뒤 운영자 몫이며 이 위키는 확인하지 못했다.

- **무엇을 복사하나**: 표시된 글이 아니라 원문 소유자의 문자열이다(`design.js.d/17-copy.js`의 `bodyCopyText`). 일반·대기(queued·steer) 내 글은 `turn.text`, 저장·검토·중단 답은 `turn.answer`, 오류가 표시되는 답은 숨은 답이 아니라 `t(turn.error)`, 로컬(sending·uncertain·rejected) 글은 `requests`의 `r.payload.text`다. 실시간 답 후보는 누른 시점 `stream.items`의 `reply` 항목만 빈 줄로 이은 값(`streamCopyText`)이며 진행 설명·상태 라벨은 넣지 않는다. 시각·모델·토큰·전달 상태·첨부는 들어가지 않는다. 이유는 렌더된 DOM을 읽으면 메타와 표시 변환(`V.retroCardText`, Markdown 렌더)이 섞이기 때문이다.
- **버튼이 없는 경우**: `00-templates.js`의 `bodyCopyButton(kind,id,text)`는 `text`가 빈 값이면 버튼을 만들지 않아 첨부만 있는 글에는 없다. 후보는 `22-stream.js`의 `placeStream`이 복사할 `reply` 본문이 있고 `s.done`이 아닐 때만 후보 노드 끝에 `.design-bubble-meta` 줄을 붙여 그 안에 버튼을 두고(시각·전달 버튼은 만들지 않는다), 그 밖에는 그 줄째 지운다. 이미 버튼이 있으면 다시 만들지 않아 append 중에도 포커스가 유지된다. 시스템 줄·승인/결정 카드·작업 기록·초안 패널은 대상이 아니다. 초안 JSON 복사(`#design-copy`, `16-contents.js`)는 별개로 그대로다.
- **한 위임 경로**: 버튼은 `data-copy-body`(종류 `user|answer|local|stream`)와 `data-copy-id`(turn id 또는 request_id)만 가지고 본문을 속성에 싣지 않는다. `14-draw.js`가 새 대화 본문을 만들 때 `#design-thread`에 `bindBodyCopy` listener 하나만 달며 재그리기마다 다시 달지 않는다. 클릭하면 `bodyCopyText`가 현재 controller의 `data`·`requests`·`stream`과 식별자·소속 노드가 맞을 때만 문자열을 돌려주고, 대화가 바뀌었거나 대상이 사라졌으면 `null`이라 아무것도 복사하지 않는다. 대화·출처가 바뀔 때 `14-draw.js`가 `bodyCopyScope`를 올려, 완료 전에 대화가 바뀐 Promise가 새 대화에 안내를 붙이지 못하게 한다.
- **결과 알림**: `writeText`가 resolve된 뒤에만 `toast(t('복사됨'),'info')`를 보인다. API 부재와 거부·동기 예외는 같은 `catch`에서 `fail(new Error(t('본문을 복사하지 못했습니다')+' · '+원인))`로 보이고 재시도나 다른 복사 방식은 없다. 새 실패 키는 `core/lang/{en,ja,zh-Hans,zh-Hant}/chat.json`에 있고 `복사`·`복사됨`은 기존 키(`base.json`·`theme.json`)를 쓴다. 복사는 POST·작성값 저장·대기 상태 변경·강제 스크롤을 하지 않고 `preventDefault`/`stopPropagation`으로 대기 펼침·전송 재확인·되돌리기·사진 보기·메타 펼침·보내기를 발동시키지 않는다.
- **자리와 크기**: 버튼은 모두 하단 시각 줄 안에서 정상 흐름으로 자리를 차지한다. 답(저장·검토·오류·중단)은 `answerBubble`의 `data-fold-keep` 줄에서 전달 뒤·시각 앞이라 모델·토큰 상세가 접혀도 남고, 접힘 CSS가 keep 줄은 숨기지 않기 때문이다. 내 글·대기 글은 `turnRequest`의 `.design-bubble-meta.design-queue`에서 `복사 → 시각 → [data-delivery]`, 로컬 글은 `localBubble`의 메타에서 `복사 → 시각 → 전송 상태 아이콘` 순서이며 시각이 없으면 시각만 빠진다. 대기 글 아래 끼어들기·수정·취소 줄은 바꾸지 않았다. `38-design.css`에는 복사 전용 absolute·오른쪽 padding·최소 높이 규칙이 없고 `.design-bubble .design-body-copy.icon-btn`이 크기만 정한다(정밀 포인터 24×24, `(hover:none),(pointer:coarse)` 44×44). 줄은 한 줄 가로 스크롤 flex라 휴대폰 넘침은 줄 안에서 읽는다. 기존 내 글 85% 폭·답 오른쪽 여백·`.markdown`·전역 버튼 규칙은 바꾸지 않았다. 우상단에 두면 본문 여백을 전용으로 먹기 때문에 시각 옆으로 옮겼다는 것이 사용자 요청의 취지다.
- **재그리기 중 포커스**: 메시지·대기열·로컬 말풍선은 DOM을 새로 만들므로 복사 버튼 포커스가 이어져야 한다. `14-draw.js`의 `focusFoldKey`는 복사 버튼을 `copy:<종류>:<id>` 키로 따로 분류하고 `applyFolds`가 같은 종류·id 버튼에 `preventScroll`로 포커스를 돌려준다. 이 복원은 stream 노드가 다시 붙은 뒤여야 후보 버튼도 찾으므로 `16-contents.js`의 `updateContents`와 `26-files.js`의 `renderQueue`는 `mountStream` 다음에 `applyFolds`를 부른다([[review-lessons]]의 L15549.0). 로컬 말풍선은 `30-send.js`의 `paintLocal`이 현재 포커스가 복사 버튼인지, 사진 버튼인지, `data-local-action`(재확인·되돌리기)인지 구별해 같은 동작에 돌려주므로 복사 버튼이 첫 버튼이 되어도 재확인 포커스를 빼앗지 않는다.
- **검사**: `cmd/theora/console_chat_test.mjs`의 `bubble copy reads owned bodies at click time and keeps independent actions`(`TestConsoleChat/ChatDOM`)가 가짜 clipboard에 전달된 값을 원문과 대조하고 API 부재·reject·throw, 후보 append/reset/terminal, 대화 전환 중 Promise 완료, 대기 글 포커스를 검사한다. 설계는 접힌·펼친 답에서 복사 클릭·Enter·Space가 메타 펼침이나 전달을 일으키지 않는 독립성도 이 검사에 보강하라고 정했다(이 위키는 그 보강의 범위를 테스트 본문까지 대조하지 않았다). 위치·치수는 자동 단언하지 않는다. 계약 문장은 `docs/core/TESTS.md`의 `ConsoleChat` 항목에 있다. 이 위키는 그 검사를 실행해 보지 않았다.

## 대기 글: 버튼 줄과 상태 아이콘

글자 상태("반영됨" 등)와 입력창 위 안내 줄(`#design-timing`·`#design-delivery-note`)은 없다. 대신:

- **상태 아이콘**: `26-files.js`의 `paintQueue`가 내 말풍선의 `[data-delivery]` 자리에 아이콘 하나를 둔다. ready·running은 spinner(`반영 중`), 반영됐거나 done·steered면 `checkcheck`(`반영됨`)이고 queued·steer·cancelled에는 없다. `role="img"`와 접근 이름을 가진다. 답한 결정 카드의 메타도 같은 자리를 쓴다.
- **버튼 줄**: queued·steer 말풍선 아래 `.design-queue-actions`에 테두리 없는 글자 버튼 `toggle`·`edit`·`cancel`이 있다. queued의 첫 버튼은 `끼어들기`(`/design/queue/now`), steer면 `끼어들기 취소`(`/design/queue/hold`)다. 큐가 멈췄거나(`queue_paused`) 응답 중이 아닌 queued는 첫 버튼이 `지금 보내기`이고 줄을 늘 보인다(`paintQueueActions`의 `always`). `수정`은 `editQueue`가 글·첨부를 작성창에 올려 `/design/queue/edit`로 보내며, 수정 중에는 입력 상자 안 ✕(`#design-edit-cancel`)와 대상 말풍선 `data-editing`이 표시된다. `queueAction`이 요청을 보내고 409면 다시 읽는다.
- **보이기**: 정밀 포인터는 hover·`:focus-within`에서 opacity로 드러내고, 터치(`(hover: none), (pointer: coarse)`)에서는 말풍선이 `button`(`aria-expanded`, `대기 메시지 동작`)이 되어 누름·Enter·Space로 펼치며 다른 곳 누름·Esc로 접는다(`closeQueueActions`, `queueEscape`). 펼침은 `queue:<id>` 키로 다시 그려도 남는다.
- **보내기/중지 단일 자리**: `30-send.js`의 `paintSend`가 보내기와 중지를 같은 자리에서 번갈아 보인다. 정리 중(`stopWaiting`)에는 중지가 spinner·`disabled`·`aria-busy`·`생성 정리 중`이다. 첫 Esc는 중지를 1초 `design-stop-armed`로 강조하고 숨긴 `#design-stop-status`가 `한 번 더 누르면 중지`를 읽는다. 강조는 중지가 실제로 보일 때만 의미가 있으므로 `stopPress`를 보내기 표시 결정에 포함한다(L14130.0). 결정 카드를 기다리는 동안 입력·첨부·보내기가 잠기고 placeholder가 `결정 카드에 먼저 답하세요`다.

응답 중 보내기는 `mode:queue`, 큐가 멈춘 대화의 보내기는 `steer`다(`send`의 `mode` 계산). 서버 쪽 hold·중지 규칙은 [[design-chat]]에 있다.

## 보내는 중·미확인·거절 기록

보낼 때 글·첨부는 그 요청의 **보내기 기록**으로 옮겨 가고 입력칸은 비며, 그 뒤 쓴 글은 내용이 같아도 새 작성값이다. 이전에는 수용 때 내용을 비교해 작성값을 지워 입력칸을 먼저 비우면 다음 글을 잃을 수 있었다.

- **저장**: `10-compose.js`의 IndexedDB `theora-design`/`compose` 저장소에 작성값과 다른 키 `send:<작성 키>:<request_id>`로 요청마다 하나다(`sendKey`, `saveRequest`, `deleteRequest`). 값은 `{state:'sending'|'uncertain'|'rejected', source, chat, payload, files, reason, at}`다. 화면 메모리는 request_id별 `requests` Map이고 `localRequests()`가 `at` 순으로 돌려준다. `loadRequests`가 `send:<키>:` 접두 범위를 읽어 새로고침·새 controller 뒤에도 복원하며 `sending`은 `uncertain`으로 바뀐다. 상세에 같은 `request_id` 턴이 이미 있으면 `reconcileRequests`가 그 기록만 지운다.
- **전송**: `30-send.js`의 `send`가 기록을 만들고 `transmit`이 POST한다. 대기 글 수정(`sendEdit`)은 기록·말풍선 없이 기존 경로다.
  - 200: 그 요청 기록만 지우고(`acceptedCompose`→`deleteRequest`) 서버 턴으로 바꾼다. 새 대화(chat 0)였다면 같은 editor가 아직 그 대화를 볼 때만 출처와 키를 새 id로 옮긴다.
  - 5xx·연결 오류: `uncertain`. 말풍선의 `triangle` 아이콘 버튼을 누르면 같은 request_id·payload·출처로 다시 보낸다. 미확인 기록이 있는 동안 보내기는 비활성이고 접근 이름이 `앞 메시지의 전송 결과를 먼저 확인하세요`다(`uncertainSend`, `pendingSend`).
  - 4xx: 입력칸이 비어 있으면 `restoreRequest`가 글·첨부를 입력칸에 되돌리고 이유를 오류 줄에 보인다. 아니면 `rejected`로 남아 `alert` 아이콘의 `보내지 못함` 말풍선이 된다. 보내기는 막지 않고, 여러 개가 함께 남을 수 있으며 각각 입력칸이 비었을 때만 따로 되돌린다.
- **미확인과 거절은 다른 아이콘**: `localBubble`이 rejected에는 `alert`, uncertain에는 `triangle`을 쓴다(L14151.2).

리뷰에서 확인된 소유 경계(상세는 [[review-lessons]]): 잠금은 editor 교체로 초기화되는 bool이 아니라 `requests` Map의 `sending`·`uncertain`이 가진다. 첨부 디코딩이 끝나기 전에 후행 저장이 예약만 되면 거절 복원이 작성값을 놓치므로 `26-files.js`의 `queueFiles`가 저장을 기다리고 `saveCompose`가 Promise를 돌려준다.

## 두 줄 대화 목록 행

`chatGroup`의 링크는 두 줄이다. 첫 줄은 보조기기에서 숨긴 첫 글자 원(`span.design-chat-initial`, `data-tone` 0–5)·제목·`<time>`·상태 아이콘(`chatBadge`: 응답 중 spinner·오류 triangle)·읽지 않은 수이고, 둘째 줄은 `small.design-chat-preview`다(`preview_mine`이면 `나: ` 접두). 그룹·더 보기·행 메뉴 `row-actions`는 이전 그대로다.

- `data-tone`은 `chatTone(project, id)`의 고정 해시를 6으로 나눈 값이라 같은 대화는 늘 같은 색이다. 색은 테마 부분 `chat-initial`(`--p-chat-initial-bg`, 기본 `--accent`)의 색상을 `tone*60`도 돌린 값이다(`38-design.css`의 `.design-chat-initial`).
- 시각 `chatTime(updated_at)`: 오늘 `HH:MM`, 올해 `MM-DD`, 그 밖 `YYYY-MM-DD`이고 전체 시각은 `title`·`data-tip`이다. 상대 시간을 쓰는 일반 원칙의 예외로 UI 기준 문서에 적혀 있다.
- 빈 미리보기여도 갱신 시각의 44px 터치 영역이 행 아래에서 잘리지 않도록 `.design-chat-preview`에 한 줄 최소 높이를 둔다(L14016.0).
- 미리보기 문자열은 서버가 만든다. 원료 조회는 `core/store/design_chats.go`의 `designChatPreviewColumns`, 다듬기는 `cmd/theora/console_design.go`의 `designListPreview`다([[design-chat]]).

## 주의할 CSS 의존

- 같은 속성을 여러 규칙이 다루는 곳에서는 선택자 특이도가 실제로 이기는지 확인해야 했다. 대기 버튼의 `border:0`은 `button.small-label`로, 입력 줄 원형 버튼의 모서리는 `#design-attach/#design-send/#design-stop` ID 선택자로 올렸다(L14135.0, L14211.0). 같은 클래스를 쓰는 형제 버튼이 한 규칙으로 함께 고쳐진다.
- 휴대폰 모델 패널이 열렸을 때의 여백 규칙은 [[console-chat-composer]]에 있다.
