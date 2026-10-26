# 결정 카드를 닫게 하고 콘솔 배치를 다듬는다 (card-close-tidy)

대화의 결정 카드를 ×로 닫고 일반 메시지로 이어 갈 수 있으며, 열린 카드가 있으면 사이드바 `대화`에 점이 보이고, 로고·사용현황 패널·대화 목록 여백·컨텍스트 표시가 정돈된다.

## 0. 결과

**원래 요청(대화 89).** 1) 결정 카드를 무시하고 닫는 기능, 2) 열린 카드가 있으면 사이드패널 `대화`에 표시, 3) 사이드패널 로고 가운데 정렬, 4) 사용량 패널의 `관측 방금` 삭제와 너비 조정, 5) 대화 목록 위쪽 여백 조정, 6) 입력창 아래 컨텍스트 표시를 창 아래쪽 가운데로. 7번(대화에서 등록한 Goal을 바로 시작)은 엔진 실행 규칙이라 새 대화 90에서 따로 다룬다.

**사용자 결정.**
- 닫은 카드는 `닫음`으로 남고 다시 열지 않는다.
- 사용현황 패널은 문구가 빠진 만큼 좁히되 **사이드바의 사용현황 버튼 폭과 맞춘다**.
- 조정할 여백은 **화면 머리줄과 대화 목록 첫 그룹 사이**의 여백이다(첨부 그림).
- 이번 설계에서 정한 기본값(사용자가 바꿀 수 있음): 첫 그룹 위 여백은 0으로 붙인다. 컨텍스트 표시는 689px 이상에서 설정 줄 아래 별도 마지막 줄의 가운데에 둔다(휴대폰 배치는 유지). 카드 닫기는 확인 창 없이 바로 닫는다.

**결과(관찰 가능한 상태).**
1. 아직 답하지 않은 결정 카드 오른쪽 위에 `결정 카드 닫기` × 버튼이 있다. 누르면 카드는 질문 제목과 `닫음` 표시만 남고 하단 입력창·첨부·전송이 풀려 일반 메시지를 보낼 수 있다. 닫힘은 DB에 저장되어 새로고침·다른 기기·재시작 뒤에도 닫힌 채이고, 닫은 카드에는 더 답할 수 없다.
2. 어느 프로젝트든 답하지도 닫지도 않은 카드가 있는 대화가 하나라도 있으면 펼친·접힌 사이드바와 휴대폰 아래 탐색의 `대화` 아이콘에 점이 보이고, 모두 답하거나 닫으면 사라진다. 아직 새 열을 보충하지 않은 프로젝트 DB는 기존 조회 불가 출처로 빠지며 다른 프로젝트의 표시·갱신을 막지 않는다.
3. 펼친 사이드바 머리의 i/theora 로고가 가로 가운데에 있다.
4. 사이드바 사용현황 패널의 계정 줄에 `관측 <시각>` 문구가 없고, 패널 폭이 사이드바의 사용현황 버튼 폭과 같다. 조회 오류의 `마지막 확인 N분 전` 경고와 설정 계정 표의 관측 시각은 그대로다.
5. 넓은 화면의 대화 목록에서 머리줄 바로 아래에 첫 그룹 머리가 붙는다. 그룹 사이 여백은 유지한다.
6. 689px 이상에서 컨텍스트 표시가 입력부 맨 아래 줄의 가운데에 있다.

**확인 방법.**
- 리뷰 전(Task checks, 후보 gate가 실행): `TestDesignDecisions`·`TestReadOnlyStore`·`TestConsoleDesign`·`TestConsoleScreen`(1번), `TestConsoleDesignChoiceMark`·`TestConsoleDesignUnread`(2번), `TestConsoleQuota`(4번의 회귀).
- 착륙 뒤(운영 세션, [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)): UI를 새 판본으로 바꾼 뒤 1440×900·1024×768·390×844 × 라이트·다크로 결정 카드(대기·닫음), 사이드바 `대화` 점(펼침·접힘·아래 탐색), 로고, 열린 사용현황 패널, 대화 목록 첫 그룹, 입력부 컨텍스트 줄을 캡처해 `.theora/evidence/card-close-tidy/`에 남기고 사용자에게 보낸다. 모양·폭·위치(3~6번)는 DESIGN §3.3상 자동 단언하지 않으므로 이 검수가 판정이며, hover 등 정적 캡처로 안 보이는 것은 사용자가 실제 마우스로 본다.

## 1. 부족한 것

1-1. **카드를 끝내는 길이 답뿐이다.** 대기 카드는 `decision`이 있고 그 턴을 source로 하는 `kind='answer'` 턴이 없는 것으로만 정의된다(`core/store/design_choices.go:22`). 콘솔 쓰기는 `/design/choice/answer`만 있다(`cmd/theora/console_design.go:60-62`, `cmd/theora/console_write.go:94,202`). 대기 카드 그리기에는 닫기 동작이 없고(`cmd/theora/console/design.js.d/00-templates.js:119`), 카드 컨트롤러도 답 경로만 연결한다(`cmd/theora/console/design.js.d/28-choice.js:1-10,123-141`). 대기 카드는 입력·자동 실행을 잠근다(`docs/core/design/20-design-chat.md:150`, `core/store/design_delivery.go:239`).
1-2. **닫힌 상태를 저장·표시할 자리가 없다.** `design_turns`에 닫힘 열이 없고(`core/store/schema.sql:114-139`, 보충 목록 `core/store/seq.go:29-52`), 턴 읽기(`core/store/design_chats.go:489-498`)와 턴 응답(`cmd/theora/console_design.go:297-302`)도 없다. 카드 그리기는 답함·대기·제목만의 세 경우뿐이다(`00-templates.js:110-121`).
1-3. **사이드바 `대화`는 안 읽은 답 수만 안다.** 출처별 snapshot·rows는 `design_unread`만 담고(`cmd/theora/console_snapshot.go:65,91`, `cmd/theora/screen_rows.go:268`), 내비 그리기는 숫자 배지만 칠한다(`cmd/theora/console/console.js.d/70-screen.js:48-63`). 내비 아이콘 안에는 숫자 배지 하나뿐이다(`cmd/theora/console/index.html:29,79`).
1-4. **로고가 왼쪽에 붙는다.** 사이드바 머리는 로고 링크 하나만 담는데(`index.html:20-22`) `justify-content:space-between`이라 왼쪽에 놓인다(`cmd/theora/console/console.css.d/04-sidebar.css:2`).
1-5. **패널 계정 줄에 관측 시각이 있다.** `quotaDetails`가 `관측 {0}`을 그린다(`cmd/theora/console/views.js.d/22-quota.js:29`). 오류 경고는 별도 `stale`이 그린다(`views.js.d/14-base.js:14`, `22-quota.js:29` 끝). DESIGN은 패널에도 마지막 관측 시각을 남긴다고 적는다(`docs/core/design/18-console.md:356` 끝 문장).
1-6. **패널 폭이 320px 고정이다.** `#quota-list`가 `width:320px`이고(`04-sidebar.css:29`), 요약 버튼은 접기 버튼 옆 남은 폭을 쓴다(`04-sidebar.css:22`, `console.css.d/48-toolbar.css:1`). 배치 세 곳은 위치만 정한다(`console.js.d/26-quotas.js:34`, `console.js.d/20-viewport.js:15,26`).
1-7. **첫 그룹 위에도 그룹 사이 여백이 있다.** 모든 그룹 머리가 `margin-top:12px`이다(`console.css.d/38-design.css:14`). 휴대폰만 0이다(`38-design.css:249`). UI 표준은 689 이상에서 그룹 사이를 머리 위 여백으로 나눈다고 적는다(`docs/core/ui-design-standard.md:267`).
1-8. **컨텍스트 표시가 입력부 가운데가 아니다.** 컨텍스트는 설정 줄 안에서 `margin-inline:auto`로 왼쪽 프로젝트 버튼(`design.js.d/14-draw.js:84`)과 오른쪽 모델 도구(`design.js.d/00-templates.js:41-42`) 사이의 남은 칸 가운데에 놓인다(`38-design.css:133`). 689~800px만 마지막 줄 전체 폭이다(`38-design.css:194`). DESIGN·UI 표준도 이 배치를 적는다(`20-design-chat.md:229,262`, `ui-design-standard.md:321`).
1-9. **읽기 전용 수용 검사가 대화 조회가 쓰는 열을 보지 않는다.** `OpenReadOnly`의 `readSchema`는 대화 쪽에서 `design_chats.kind`와 `design_turns.chat_id·unread`만 확인한다(`core/store/read.go:59-67`, DESIGN `docs/core/design/05-storage.md:213`). 그런데 대화 목록·상세는 `designChatColumns`(대기 판정 `designChoicePending` 포함, `core/store/design_chats.go:401-407`)와 턴 열 목록(`design_chats.go:489`)을 읽는다. 출처의 읽기 가능 여부는 이 검사 성공으로 정해지고(`cmd/theora/console_projects.go:61-70`), SSE는 출처 base 하나라도 실패하면 모아 둔 정상 base도 보내지 않고 연결을 끝낸다(`cmd/theora/console_events.go:220-234`). 쓰기 `Open`의 열 보충이 모든 읽기보다 먼저 끝난다는 가정은 보장되지 않으므로, 새 `choice_closed_at`을 쓰는 순간 미보충 DB가 정상 출처로 통과한 뒤 SQL 오류로 다른 출처의 갱신까지 막을 수 있다. 같은 원인으로 지금도 조회 열과 검사 열이 따로 관리된다.

재사용: 대기 판정은 `designChoicePending` 한 상수가 입력 잠금·자동 실행·등록 시작·상세 `pending_choice`에 함께 쓰인다(`design_choices.go:22-43`, `design_delivery.go:239`, `design_chats.go:405,420`). 이 상수만 바꾸면 그 소비자가 모두 함께 풀린다. 출처별 rows 갱신은 `design_turns` 변경 신호로 이미 돈다(`cmd/theora/console_unread_contract_test.go:114`). 조회 불가 출처는 이미 `source.Error`로 목록·합산에서 빠진다(`console_projects.go:68-70`, `console.js.d/70-screen.js:53`).

## 2. 결정 카드 닫기 (1-1, 1-2, 1-9)

**저장.** `design_turns`에 `choice_closed_at TEXT`(NULL=열림)를 더하고 `schema.sql`·Open 보충 목록(`seq.go`)·DESIGN §5 schema에 같은 변경을 넣는다. 새 표는 없다. `designChoicePending`에 `AND q.choice_closed_at IS NULL`을 더해 닫힌 카드를 대기에서 뺀다. 이것이 잠금 해제의 유일한 지점이다.

**읽기 전용 수용(1-9).** `readSchema`의 대화 검사 두 줄을 실제 조회와 같은 SQL 상수로 바꾼다: `SELECT `+designChatColumns+` FROM design_chats c LEFT JOIN goals g ON g.id=c.goal_id LIMIT 0`과, 턴 읽기의 열 목록을 `designTurnColumns` 상수로 빼서 그 조회와 검사가 함께 쓰는 `SELECT …  FROM design_turns t LEFT JOIN runs r ON r.id=t.run_id LIMIT 0`이다. SQLite는 `LIMIT 0`이어도 준비 단계에서 상관 하위 질의의 열까지 확인하므로, 대기 판정(그리고 choice-mark의 `DesignChoiceChats`)이 읽는 `choice_closed_at`·`decision`·`source_turn_id`가 없으면 SQL 실행 전에 `ErrReadSchemaUnsupported`로 닫는다. 그러면 그 출처는 기존 경로대로 `source.Error`를 가진 조회 불가 출처가 되어 base 구독·대화 목록·내비 합산에서 빠지고 다른 출처의 base는 계속 간다. 읽기 연결에서 열을 보충하거나, 오류를 빈 목록으로 감추지 않는다. 그 DB를 쓰기 `Open`하면 보충되어 다시 읽힌다. 조회와 검사가 같은 상수를 쓰므로 이후 열을 추가해도 검사가 따로 어긋나지 않는다. DESIGN §5.2의 검사 열 문장을 이 규칙으로 바꾼다.

**쓰기.** `Store.CloseDesignChoice(ctx, chat, source, at)`은 writer transaction 안에서 `designChatForWrite`로 대화 수명을 확인하고 source 턴을 읽는다. 그 대화의 decision 턴이 아니거나 이미 답이 있으면 `ErrDesignChoiceStale`, 이미 닫혔으면 아무것도 바꾸지 않고 성공(같은 요청의 재전송·불확실한 응답 뒤 재시도), 열린 카드면 `choice_closed_at=at`을 쓴다. 대화의 `updated_at`·`queue_paused`·미읽음은 바꾸지 않는다(목록 순서는 대화 활동 기준, 정지 상태는 사용자가 정한 것). 답 경로(`AnswerDesignChoice`)는 같은 대기 상수를 쓰므로 닫힌 카드에 대한 답은 기존대로 `ErrDesignChoiceStale`(409)이다.

**HTTP.** `POST /design/choice/close` 본문 `{chat, source_turn_id}`(64 KiB, 미지 필드 400, 양수 아님 400). 없는 대화 404, stale 409, 성공 200이며 성공하면 대상 출처의 엔진을 기존 답 경로처럼 깨워 막혀 있던 대기 입력이 이어지게 한다. 쓰기 경로 목록(`console_write.go`)과 설계 쓰기 분기(`console_design.go`)에 넣는다. 턴 응답에는 닫힌 카드면 `choice_closed_at`을 싣는다.

**화면.** 대기 카드(`section.design-choice`) 오른쪽 위에 UI 표준 §5.4의 24(터치 44) `x` 아이콘 버튼을 두며 접근 이름·툴팁은 `결정 카드 닫기`다. 답 전송 중(`답 확인 중…`)에는 비활성이다. 누르면 그 대화의 출처로 `/design/choice/close`를 보내고, 성공하면 대화를 다시 읽고 포커스를 하단 입력(`#design-text`)에 둔다. 409면 오류 문구 없이 다시 읽어 서버 상태(답함 또는 닫힘)를 따른다. 그 밖의 실패는 카드 오류 줄(`data-choice-error`)에 보이고 카드와 카드 작성값을 유지한다. 확인 창은 두지 않는다: 질문은 닫은 카드에 남아 읽을 수 있고 같은 내용을 일반 메시지로 답할 수 있어, UI/UX 원칙의 확인 대상(지우기·중단·연결 해제·비용·다중 대상)에 해당하지 않는다. 카드 작성값은 원래 메모리에만 있으므로 닫으면 사라진다.

닫힌 카드(`design-choice-closed`)는 질문 제목들과 오른쪽 아래 `design-choice-meta`의 닫은 시각·`닫음`만 보이며 입력·버튼이 없다. 답한 카드의 성공 배경을 쓰지 않는다. 시각이 없으면 시각만 생략한다. 하단 입력 잠금 안내(`결정 카드에 먼저 답하세요 …`)는 대기 상태에서 계산되므로 닫으면 자동으로 사라진다.

## 3. 열린 카드 표시 (1-3)

`Store.DesignChoiceChats(ctx)`는 Telegram을 뺀 대화 중 `designChoicePending` 카드가 있는 대화 id를 오름차순으로 돌려준다(미읽음 집계와 같은 Telegram 제외 규칙). 이 조회가 읽는 열은 §2의 읽기 전용 수용 검사(`designChatColumns` 안의 대기 판정)가 이미 확인하므로, 미보충 출처는 이 조회에 닿기 전에 조회 불가 출처로 빠진다. 콘솔 snapshot·출처별 base·rows에 `design_choices`(대화 id 배열, 없으면 `[]`)를 `design_unread` 옆에 싣고 rows에서는 통째로 교체한다. 카드 생성·답·닫기는 모두 `design_turns` 쓰기라 기존 변경 신호로 다시 계산된다. 별도 GET·polling은 없다.

`70-screen.js`의 내비 그리기는 읽을 수 있는 모든 출처(오류 출처 제외)의 `design_choices` 개수를 더한다. 지금 열린 대화도 빼지 않는다(처리할 카드가 남아 있다는 표시이므로). 0보다 크면 `대화` 링크의 `.nav-icon` 안 점(`data-design-choice`, `aria-hidden`)을 보이고, 0이면 숨긴다. 점은 숫자 배지와 겹치지 않도록 아이콘 왼쪽 위 모서리에 두는 8px 원이며 `--accent`다. 링크 접근 이름은 안 읽은 답이 있으면 기존 `대화 · 읽지 않은 답 N개` 뒤에, 없으면 `대화` 뒤에 ` · 답할 결정 카드 M개`를 붙이고 둘 다 0이면 지운다. 펼친·접힌 사이드바와 아래 탐색(편집 중 메뉴로 옮겨진 경우 포함)의 같은 노드를 칠한다.

## 4. 화면 다듬기 (1-4~1-8)

- **로고(1-4).** `.side-head`를 가운데 정렬한다. 접힌 사이드바의 아이콘 배치와 맨 위 줄 모드의 끌기 영역은 그대로다.
- **사용현황 관측 문구(1-5).** 패널 계정 줄(`quotaDetails`)에서 `관측 <시각>` 요소와 그 CSS를 뺀다. 패널을 열 때마다 조회하며 조회 중·정지·오류 상태를 패널 제목이 보이고, 조회 오류는 `마지막 확인 N분 전` 경고가 남으므로 오래된 값을 최신처럼 보이지 않는다. 설정 계정 표(`quotaCells`)의 관측 시각은 유지한다.
- **사용현황 폭(1-6).** `26-quotas.js`에 `placeQuota()` 하나를 두어 요약이 사이드바 아래(`.side-bottom`)에 있고 사이드바가 펼쳐져 있으면 `#quota-list` 폭을 요약 버튼의 테두리 상자 폭으로 CSSOM에 넣고, 그 밖(접힌 사이드바·휴대폰의 아래 메뉴)에는 지워 기존 320px·가시 폭 상한을 쓴 뒤 `placeSurface`를 부른다. 배치 세 곳(`26-quotas.js:34`, `20-viewport.js:15,26`)이 이 함수를 쓴다. 폭이 같으므로 목록 왼쪽 끝도 요약 버튼과 맞는다.
- **목록 첫 여백(1-7).** 689px 이상에서 첫 그룹 머리의 위 여백을 0으로 하고 두 번째 그룹부터는 12px를 유지한다. 휴대폰은 이미 0이다.
- **컨텍스트(1-8).** 689px 이상에서는 컨텍스트 표시를 설정 줄(프로젝트 버튼·모델 도구) 다음의 별도 마지막 줄로 내리고 그 줄의 가운데에 둔다. 폭 규칙(내용 폭, 최소 140·최대 240)은 689~800px에도 똑같이 적용하여 전체 폭 예외를 없앤다. 입력부 칸과 같은 폭이므로 가운데가 입력 상자의 가운데와 같다. 한 줄 안에서 가운데를 맞추면 모델 도구(Fast·모델·추론 막대)가 반쪽 폭을 넘어 줄이 바뀌므로 별도 줄로 둔다. 휴대폰(689 미만)의 프로젝트·모델 버튼 옆 남은 폭 배치는 높이 예산 때문에 유지한다.

## 5. 문서 갱신

| Task | DESIGN | 그 밖 |
| --- | --- | --- |
| choice-close | §5(design_turns schema)·§5.1(Open 보충)·§5.2(읽기 전용 검사 열), §20.5(닫기·닫힌 카드), §20.9(잠금 문장의 대기 정의), §20.10·§18.11(경로 표) | UI 표준 §5.7(카드 닫기 버튼·닫힌 카드), TESTS.md(DesignDecisions·ReadOnlyStore·ConsoleDesign·ConsoleScreen 문장) |
| choice-mark | §18.3(base·rows 필드와 내비 합산), §18.11(`/api/snapshot`), §20.9(내비 배지 문단) | UI 표준 §5.3(카드 대기 점), TESTS.md(새 ConsoleDesignChoiceMark) |
| layout-tidy | §18.2(사이드바 머리 로고 가운데), §18.10(패널 관측 시각·폭), §20.9(설정 줄·컨텍스트 배치) | UI 표준 §4(사이드바), §5.2(대화 목록 그룹 머리), §5.7(컨텍스트 표시) |

DESIGN에는 바뀐 현재 동작만 제자리에 다시 쓰고 날짜·이전 모양·이 Goal 이름을 쓰지 않는다.

## 6. 하지 않는 것

6-1. 7번(대화에서 등록한 Goal을 대기 없이 바로 시작)은 엔진 실행 규칙이며 새 대화 90에서 설계한다.
6-2. 닫은 카드를 다시 여는 기능은 없다(사용자 결정).
6-3. Telegram의 결정 카드 닫기는 하지 않는다. 다만 저장소 판정은 공통이라 콘솔에서 닫은 카드에는 Telegram에서도 답할 수 없다.
6-4. 설계자에게 카드를 닫았다는 사실을 따로 알리지 않는다. 다음 일반 메시지가 그대로 이어진다.
6-5. 대화 목록 행에서 카드 대기를 `답하는 중` spinner로 보이는 현재 표시(`design_chats.go:420`, `00-templates.js:47`)는 바꾸지 않는다. 닫거나 답하면 사라진다.
6-6. 설정 계정 표의 관측 시각, 접힌 사이드바·휴대폰 사용현황 목록의 폭, 휴대폰 컨텍스트 배치는 바꾸지 않는다.
6-7. 출처 하나의 base 실패가 SSE 연결 전체를 끝내는 현재 동작(`console_events.go:220-234`)은 바꾸지 않는다. 이 Goal은 새 열 때문에 그 실패가 생기지 않도록 수용 검사에서 미리 거른다.

## 7. Task

1. **`choice-close` — 결정 카드를 닫을 수 있게 한다** (~220) — 이 설계 §2·§5, DESIGN §3·§5·§5.1·§5.2·§18.3·§18.11·§20.5·§20.9·§20.10, UI 표준 §5.4·§5.7, UI/UX 원칙. 부족한 것: 1-1, 1-2, 1-9. 완료 조건 테스트: `TestDesignDecisions`(core/store) 표 줄 — 닫은 뒤 `PendingChoiceID` 0·`Pending` 거짓이고 Open을 다시 해도 유지, 닫은 뒤 같은 대화의 보통 입력 수용(닫기 전에는 `ErrDesignChoicePending`), 닫은 카드에 답하면 `ErrDesignChoiceStale`, 답한 카드·다른 대화 source 닫기는 `ErrDesignChoiceStale`, 이미 닫은 카드 다시 닫기는 성공하고 `choice_closed_at`이 바뀌지 않음. `TestReadOnlyStore`(core/store)의 schema 표 줄 — `choice_closed_at`(그리고 대화 목록·턴 읽기 상수가 쓰는 열)을 뺀 DB는 `OpenReadOnly`가 `ErrReadSchemaUnsupported`로 거부하고 DB 바이트를 바꾸지 않으며, 같은 DB를 쓰기 `Open`한 뒤에는 읽기 전용으로 열려 대화 목록·상세 조회가 성공함. `TestConsoleDesign`의 `ConsoleDesignChoiceClose` — POST 200 뒤 상세 `pending_choice` 0과 그 턴의 `choice_closed_at`, 이어지는 `/design/send` 200, 엔진 wake 1회, 닫은 뒤 `/design/choice/answer` 409, 미지 필드·0 id 400, 없는 chat 404. `TestConsoleScreen`의 rowsBrowser(`console_rows_test.mjs`) — 대기 카드에 `결정 카드 닫기` 버튼이 있고 누르면 그 대화 출처로 chat·source_turn_id를 보내며, 다시 읽은 닫힌 카드는 질문 제목과 `닫음`만 있고 입력·버튼이 없으며 하단 입력이 풀리고 포커스가 `#design-text`로 감, 답 전송 중에는 닫기 비활성, 409는 오류 없이 다시 읽기, 그 밖 실패는 카드 오류 줄과 카드 유지. checks: `["go","test","./core/store","-run","^(TestDesignDecisions|TestReadOnlyStore)$","-count=1"]`, `["go","test","./cmd/theora","-run","^(TestConsoleDesign|TestConsoleScreen)$","-count=1"]`. 변경 허용 경로: `core/store/design_choices.go` · `core/store/design_chats.go` · `core/store/read.go` · `core/store/seq.go` · `core/store/schema.sql` · `core/store/contract_design_decisions_test.go` · `core/store/contract_read_only_store_test.go` · `cmd/theora/console_design.go` · `cmd/theora/console_design_choices.go` · `cmd/theora/console_write.go` · `cmd/theora/console_design_choice_close_test.go` · `cmd/theora/contracts_test.go` · `cmd/theora/console/design.js.d/00-templates.js` · `cmd/theora/console/design.js.d/28-choice.js` · `cmd/theora/console/console.css.d/38-design.css` · `cmd/theora/console_rows_test.mjs` · `cmd/theora/rows_dom.mjs` · `core/lang/en/chat.json` · `core/lang/ja/chat.json` · `core/lang/zh-Hans/chat.json` · `core/lang/zh-Hant/chat.json` · `docs/core/design/05-storage.md` · `docs/core/design/18-console.md` · `docs/core/design/20-design-chat.md` · `docs/core/ui-design-standard.md` · `docs/core/TESTS.md`. touches: `core/store/design_choices.go` · `core/store/design_chats.go` · `core/store/read.go` · `core/store/seq.go` · `core/store/schema.sql` · `cmd/theora/console_design.go` · `cmd/theora/console_design_choices.go` · `cmd/theora/console_write.go` · `cmd/theora/console/design.js.d/00-templates.js` · `cmd/theora/console/design.js.d/28-choice.js` · `cmd/theora/console/console.css.d/38-design.css` · `docs/core/design/05-storage.md` · `docs/core/design/18-console.md` · `docs/core/design/20-design-chat.md` · `docs/core/ui-design-standard.md`. deps: 없음.

   brief — 왜: 카드를 끝내는 길이 답뿐이라 답하기 싫은 카드가 입력창을 계속 잠근다. 무엇을: 카드를 닫아 `닫음`으로 남기고 일반 메시지로 이어 가되 새 열이 없는 출처는 미리 조회 불가로 거른다. 어떻게: 대기 판정 상수 하나에 닫힘 열을 더하고, 읽기 전용 수용 검사가 같은 조회 상수를 쓰게 한다.

2. **`choice-mark` — 열린 카드를 대화 내비에 점으로 알린다** (~110) — 이 설계 §3·§5, DESIGN §3·§5.2·§18.3·§18.11·§20.9, UI 표준 §5.3, UI/UX 원칙. 부족한 것: 1-3. 완료 조건 테스트: 새 `TestConsoleDesignChoiceMark` — 시작 프로젝트 snapshot과 외부 출처 base의 `design_choices`가 대기 카드가 있는 대화 id만 담고 Telegram·답한 카드·닫은 카드·카드 없는 대화는 빠지며 없으면 `[]`, 닫기 커밋 뒤 그 출처 rows가 해당 id를 뺀 배열로 교체됨, `choice_closed_at`을 뺀 외부 출처는 오류 출처로 표시되고 다른 정상 외부 출처와 함께 구독해도 정상 출처의 base(`design_choices` 포함)가 전달됨; DOM(`console_choice_mark_test.mjs`)에서 어느 출처든 항목이 있으면 사이드바·아래 탐색의 `대화` 점이 보이고 모두 비면 숨으며, 링크 이름이 안 읽은 답 유무에 따라 ` · 답할 결정 카드 M개`를 붙이고 둘 다 0이면 지워지고, 다른 화면에서도 push로 갱신되며 오류 출처는 합에서 빠짐. 기존 `TestConsoleDesignUnread`는 계속 통과. checks: `["go","test","./cmd/theora","-run","^(TestConsoleDesignChoiceMark|TestConsoleDesignUnread)$","-count=1"]`. 변경 허용 경로: `core/store/design_choices.go` · `cmd/theora/console_snapshot.go` · `cmd/theora/screen_rows.go` · `cmd/theora/console/console.js.d/70-screen.js` · `cmd/theora/console/index.html` · `cmd/theora/console/console.css.d/06-header.css` · `cmd/theora/console_choice_mark_contract_test.go` · `cmd/theora/console_choice_mark_test.mjs` · `cmd/theora/console_dom_fixture.mjs` · `cmd/theora/console_unread_test.mjs` · `core/lang/en/detail.json` · `core/lang/ja/detail.json` · `core/lang/zh-Hans/detail.json` · `core/lang/zh-Hant/detail.json` · `docs/core/design/18-console.md` · `docs/core/design/20-design-chat.md` · `docs/core/ui-design-standard.md` · `docs/core/TESTS.md`. touches: `core/store/design_choices.go` · `cmd/theora/console_snapshot.go` · `cmd/theora/screen_rows.go` · `cmd/theora/console/console.js.d/70-screen.js` · `cmd/theora/console/index.html` · `cmd/theora/console/console.css.d/06-header.css` · `docs/core/design/18-console.md` · `docs/core/design/20-design-chat.md` · `docs/core/ui-design-standard.md`. deps: `choice-close`.

   brief — 왜: 다른 화면에 있으면 답을 기다리는 카드가 있는지 알 수 없다. 무엇을: 열린 카드가 있는 동안 `대화` 내비에 점을 보인다. 어떻게: 미읽음 숫자와 같은 출처별 snapshot·rows·내비 그리기 경로에 대기 카드 대화 목록을 더한다.

3. **`layout-tidy` — 사이드바·사용현황·대화 배치를 다듬는다** (~60) — 이 설계 §4·§5, DESIGN §3·§18.2·§18.4·§18.10·§20.9, UI 표준 §4·§5.2·§5.7·§9, UI/UX 원칙. 부족한 것: 1-4, 1-5, 1-6, 1-7, 1-8. 완료 조건 테스트: 모양·폭·위치는 DESIGN §3.3이 자동 단언을 금지하므로 새 테스트를 두지 않고 착륙 뒤 §0의 화면 검수가 판정한다. `console_usage_panel_test.mjs`의 패널 목록 단언은 오류 경고(`마지막 확인`)만 요구하도록 바꾸고 계정 표(`quotaCells`)의 관측 시각 단언은 유지한다. `TestConsoleQuota` 통과. checks: `["go","test","./cmd/theora","-run","^TestConsoleQuota$","-count=1"]`. 변경 허용 경로: `cmd/theora/console/console.css.d/04-sidebar.css` · `cmd/theora/console/console.css.d/38-design.css` · `cmd/theora/console/views.js.d/22-quota.js` · `cmd/theora/console/console.js.d/26-quotas.js` · `cmd/theora/console/console.js.d/20-viewport.js` · `cmd/theora/console_usage_panel_test.mjs` · `docs/core/design/18-console.md` · `docs/core/design/20-design-chat.md` · `docs/core/ui-design-standard.md`. touches: `cmd/theora/console/console.css.d/04-sidebar.css` · `cmd/theora/console/console.css.d/38-design.css` · `cmd/theora/console/views.js.d/22-quota.js` · `cmd/theora/console/console.js.d/26-quotas.js` · `cmd/theora/console/console.js.d/20-viewport.js` · `docs/core/design/18-console.md` · `docs/core/design/20-design-chat.md` · `docs/core/ui-design-standard.md`. deps: 없음.

   brief — 왜: 로고·패널 문구와 폭·목록 여백·컨텍스트 위치가 사용자가 원하는 정렬과 다르다. 무엇을: 로고 가운데, 패널 관측 문구 삭제와 요약 버튼 폭, 첫 그룹 여백 0, 컨텍스트 아래 가운데 줄을 적용한다. 어떻게: 기존 CSS 규칙과 공통 배치 함수 앞의 폭 지정 한 곳만 바꾼다.
