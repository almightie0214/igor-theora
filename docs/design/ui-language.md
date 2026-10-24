# 화면·알림·agent 언어를 설정으로 고른다 (ui-language)

콘솔 header의 지구본 메뉴에서 한국어·English·日本語·简体中文·繁體中文 중 하나를 고르면, 이 PC의 Theora 화면·알림·CLI 출력과 agent가 사람에게 쓰는 글이 그 언어로 나온다.

## 0. 결과

사용자 요청(2026-10-24): "외국어 대응하고싶어. 영어 일본어 중국어". 이어서 정한 것은 다음과 같다.

- 범위는 세 곳 모두다: 콘솔 화면, 엔진 알림·CLI, agent 출력 언어.
- 언어는 설정에서 하나 고른다. 화면·알림·agent가 모두 그 값을 따른다.
- 고르는 곳은 global header의 아이콘 메뉴다.
- 중국어는 간체와 번체를 둘 다 둔다.
- 독립 설정을 가진 프로젝트가 생겨도 언어는 PC 전체에 하나다.
- 대화에서 사람과 agent가 주고받는 글은 번역하지 않는다. 플랫폼이 내는 문구는 대화 안의 엔진 안내문까지 모두 번역한다: "어차피 외국어를 쓰는 사람들은 대화를 그들의 언어로 할거잖아. 플랫폼이 제공하는 언어는 다 번역해야지."
- 언어를 고르면 바로 다시 읽는다.
- 기준은 소스가 아니라 사용자다: "소스코드에는 한국어가 있어도 돼. 중요한 건 사용자가 자기 언어로 툴을 사용할 수 있냐는 거지."

결과:

- 홈 `~/.theora/language.json`의 `{"language": "<code>"}`가 이 PC의 언어다.
  - 값은 지원 언어 코드 중 하나다. 지원 언어는 번역 표 디렉터리(`core/lang/<code>/`)의 목록이고, 지금은 `ko`·`en`·`ja`·`zh-Hans`·`zh-Hant` 다섯이다.
  - 언어를 더할 때는 그 디렉터리(자기 이름 `name.txt`와 영역별 표)만 넣는다. 코드는 바꾸지 않는다.
  - 파일이 없거나 잘못되었으면 `ko`로 동작한다. 잘못된 경우에는 WARN을 남긴다.
  - 모든 프로젝트의 엔진·CLI·공유 UI가 이 값을 따른다.
- 모든 화면 header의 테마 버튼 왼쪽에 `globe` 아이콘 메뉴가 있다.
  - 지원 언어가 자기 이름으로 보이고, 지금 언어에 선택 표시가 있다.
  - 고르면 저장하고 바로 다시 읽는다.
  - 화면에 작성 중일 수 있는 내용이 있으면, 다시 읽기 전에 사라진다고 묻는다.
- 언어가 `en`이면 사용자는 Theora를 영어로 쓴다. 사람과 agent가 쓴 글, 프로젝트·Goal·Task 이름 같은 사용자 데이터 밖에서 한국어를 보지 않는다. 다른 언어도 같다. 대상은 다음과 같다.
  - 콘솔의 모든 화면 문구, 대화 안의 엔진 안내
  - Telegram 메시지, 받은편지함
  - CLI 출력
  - 로그인 콜백 화면
- agent는 사람에게 쓰는 글(설계 초안·Goal/Task 제목, 리뷰 요약·지적, retro 카드, briefer·비서 답, Maestro의 사람 넘김 사유)을 그 언어로 쓴다.
- 언어를 바꿔도 동작은 같다. 바꾸기 전에 보낸 Telegram 승인 카드, 만든 대화·카드도 그대로 동작한다.
- 이미 저장된 글은 바뀌지 않는다. 기본값 `ko`의 화면과 출력은 지금과 같다.

확인 방법:

- 리뷰 전 필수(엔진 gate가 후보에서 돌리는 affected 테스트 안의 계약 테스트):
  - `TestLanguageSetting`(core/lang): 홈 파일 읽기·쓰기 규칙이 위 결과와 같다.
    - 없거나 잘못되면 `ko`다.
    - 쓰기는 임시 파일 → rename이다. 중단되어 남은 임시 파일이 다음 쓰기를 막지 않는다.
    - 값을 바꾸면 다음 `Current()`가 새 값을 돌려준다.
    - `Languages()`는 표 디렉터리 목록과 각 `name.txt`를 돌려준다. 디렉터리에 없는 코드는 잘못된 값으로 `ko`다.
    - 표 파일 시스템을 인자로 받는 내부 함수로 검사한다: 디렉터리 하나(예: `de/name.txt`와 표)를 더한 fixture에서 그 언어가 목록·`Read`·`All`에 코드 변경 없이 나타난다.
  - `TestLanguageTables`(cmd/theora): 콘솔의 `t('…')`와 Go의 `lang.Text(…, "…")`·`lang.All("…")` 리터럴 id가 `ko`를 뺀 모든 지원 언어의 표에 있다. 자리표시자는 원문과 같다(콘솔 `{n}`, Go fmt 동사 순서).
  - `TestConsoleLanguage`(cmd/theora):
    - `POST /settings/language`는 지원 언어 코드를 저장하고 그 밖은 400이다.
    - `/static/lang.js`는 현재 언어 사전을 `no-store`로 준다.
    - en에서 `/`는 `<html lang="en">`다.
    - 브라우저 fixture에서 지구본 메뉴가 `Languages()`의 항목(지금 다섯)과 현재 선택을 보이고 좁은 폭에서는 `⋯`로 접힌다.
    - 바뀐 작성 내용이 없으면 바로 다시 읽는다. 작성 중인 입력이나 보내지 않은 첨부가 있으면 확인 대화상자가 뜬다. 취소하면 입력이 남고, 고르면 다시 읽는다.
    - 첨부를 읽는 중이거나, 입력창 초안 저장이 끝나기 전에 화면을 옮긴 상태에서 언어를 고르면 그 작업이 끝난 뒤에 판정한다. 다시 읽은 뒤 첨부·초안이 남아 있다.
  - 영역별 화면 검사(각 Task의 `TestLanguage<영역>`):
    - en으로 그 영역의 대표 화면·출력을 만들면, `data-user`(사용자 데이터, `docs/design/console-standard.md`의 기존 표시) 밖과 사용자 글 밖에 한글이 없다. Go 출력도 같다.
    - `data-user` 안에 보이더라도 플랫폼이 만든 글(도구 결과의 거부·만료 안내 등)은 그 Task의 테스트가 따로 영어임을 확인한다.
    - 그 영역의 판정(오류 색, 승인, 채택 등)이 `ko`일 때와 같다.
  - `TestRoleLanguage`(core/engine): 언어가 `ja`일 때 implement·review·설계 리뷰·Goal 리뷰·designer·Maestro·briefer·retro run과 이어가는 run의 요청 instructions에 `# Language`·`日本語`가 있다.
- 착륙 뒤 운영 관찰(운영자):
  1. 공유 UI와 `run` 부모를 새 바이너리로 재시작한 뒤 언어를 바꾼다.
  2. English로 다음을 캡처해 `.theora/evidence/ui-language/`에 남긴다: Task 보드, Task 상세 로그, 설정 계정 탭, 대화 하나, Telegram 알림 하나, `theora status`, 새 설계 대화의 첫 답.
  3. 日本語·简体中文·繁體中文도 보드를 하나씩 캡처한다.
  4. 한국어로 되돌린다.

## 1. 부족한 것

1. 언어 값이 없다. 사용자 단위 파일은 홈 `.theora/projects.json`(`cmd/theora/project_registry.go`)뿐이다.
2. 콘솔 문구가 한국어로 고정되어 있다. 2026-10-24 측정으로 70개 파일에 약 900줄이다.
   - `index.html`은 `lang="ko"`다.
   - `table.js`·`views.js.d/12-names.js`는 모듈 로드 때 라벨 표를 만든다.
   - 정렬은 `'ko'`로 고정되어 있다.
3. 콘솔에 번역 장치·사전이 없고, header에 언어 메뉴가 없다.
4. 엔진 문구가 한국어로 고정되어 있다. 비테스트 Go 코드 약 560줄이다.
   - Telegram·받은편지함: `telegram*.go`, `console_inbox.go` 등
   - CLI: `project.go`, `state.go`, `run_control.go` 등
   - 콘솔 응답: `console_*.go`, `portal_*.go`
   - 대화 안내: `core/engine/design*.go`, `core/store/design_*.go`
   - 비서 도구 결과의 플랫폼 문구: `core/agent/assistant_run.go`(거부·만료·대상 변경), `core/agent/mcp.go`(생략 표시). 로그 실패 요약에 그대로 보인다.
   - 로그·사용량·계정 라벨: `console_log*.go`, `core/claude/quota.go`, `core/codex/*.go`
   - 로그인 콜백 화면: `core/codex/login.go`
   - 순수 패키지 `graph`가 만드는 글: 자동 goal-review 제목(`goal_review.go`), touches 후보 오류(`spec.go`의 `SuggestTouches`)
5. 한국어 문구가 판정값을 겸하는 곳이 있다.
   - DB 상태값: `core/store/design_stops.go`의 `DesignTurnStopped`
   - Telegram 승인: 답장 단어와 카드 끝줄(`telegram_poll.go`, `telegram_assistant.go`)
   - 대화 제목 접두: `retro 카드 `(`core/engine/retro_cards.go`), `T-n 넘김 분석`(`handover_chat.go`)
   - retro 카드 본문 라벨: `console_retro.go`·`UpdateCard`
   - 콘솔이 파싱하는 서버 문구: `병합 tree gate`, `실패`, `정상`, `설계 리뷰 rN`, 프로젝트 추가의 `목록: WARN`(같은 문장이 CLI 출력이기도 하다)
   - 콘솔 안 비교: `actionButton`의 `키 삭제`
   - quota 라벨(병합 키): `core/store/quotas.go`
   - 자식 stderr 포트 신호: `parent.go`

   이것들을 그냥 번역하면 언어를 바꿀 때 동작이 깨진다. 목록은 조사로 찾은 예시다.
6. 역할 계약이 출력 언어를 한국어로 고정한다: designer·reviewer·retro와 designer skill. briefer는 질문 언어를 따른다. agent 요청에 언어가 없다.
7. 문서가 맞지 않는다.
   - DESIGN §2(패키지·import), §3.2(설정 파일 예외), §10, §11.6, §7.7·§12, §18, §19, §20, §4.1
   - `uiux-principles.md` "6. 한국어로 먼저 씁니다", `ui-design-standard.md` "한국어 라벨"

## 2. 설계

### 2.1 언어 값

- 새 leaf 패키지 `core/lang`(표준 라이브러리·`embed`만)이 홈 언어 파일과 번역 표를 소유한다.
- 함수:
  - `Read(home)`, `Save(home, code)`: `Save`는 임시 파일 → rename이다. 값 하나를 통째로 바꾸므로 잠금이 없다.
  - `Current()`: 홈 파일을 읽어 현재 코드를 돌려준다.
  - `Languages()`, `Name(code)`, `Text(code, id)`, `All(id)`, `Table(code)`: 내장된 표만 보고 파일을 읽지 않는다.
- 지원 언어 목록은 코드에 적지 않는다.
  - 내장된 `core/lang/<code>/` 디렉터리가 곧 목록이고, 각 디렉터리의 `name.txt`가 자기 이름이다.
  - `ko`는 원문이라 `name.txt`만 있다.
  - 허용 값 검사, 지구본 메뉴 항목(`/static/lang.js`가 내보내는 목록으로 JS가 그린다), `All`, 표 검사가 모두 `Languages()`를 쓴다.
  - 그래서 언어를 더해도 코드 변경이 없다.
- 사람에게 가는 글을 만드는 곳은 그때 `Current()`를 읽는다. 많은 글을 한꺼번에 만드는 함수는 시작에 한 번 읽는다.
  - 언어는 PC 전체 설정 파일 하나라서 호출자가 언어를 실어 나르지 않는다. 그래서 함수 시그니처가 바뀌지 않는다.
  - 프로세스 안의 전역 가변 값도 없다(DESIGN §3.2).
- 순수 패키지 `graph`는 파일을 읽지 않는다. 사람에게 갈 수 있는 글은 두 가지로 처리한다.
  - **값으로 내보낸다.** 예: `WithGoalReview`의 제목은 호출하는 store가 `Current()`로 만들어 넘긴다.
  - **값을 가진 오류 타입으로 낸다.** `Error()`는 지금 원문을 그대로 돌려주므로 agent·로그·기존 호출자는 바뀌지 않는다. 사람에게 보이는 경계(CLI)가 그 값으로 번역문을 만든다. 예: `SuggestTouches`의 touches 후보 오류.
- agent와 주고받는 글 중 무엇을 번역하는지:
  - agent에게 주는 지시(packet, 규칙 알림, 엔진 notice)는 대화 기록이라 번역하지 않는다.
  - 사람의 행동이나 시스템 상태를 알리는 도구 결과·오류는 플랫폼 문구라 번역한다. 로그·실패 요약에 그대로 보이기 때문이다. 예: 비서 승인 거부·만료·대상 변경(`core/agent/assistant_run.go`), MCP 내용 생략 표시(`core/agent/mcp.go`).
- 모든 core 패키지와 `cmd/theora`가 `lang`을 import할 수 있다. 패키지가 하나 늘어난다(Maestro `grant_budget`, 이 설계가 근거).
- `GET /api/settings`는 `language`를 싣고, `POST /settings/language`는 저장한 뒤 엔진들을 깨운다.

### 2.2 번역

- 원문 한국어 문장이 메시지 id다. 지금 문장을 그대로 두고 번역 호출로 감싼다. 그래서 `ko`는 지금과 같다.
- 표는 Go와 콘솔이 함께 쓴다: `core/lang/<code>/<영역>.json`(`ko`를 뺀 지원 언어마다). Task마다 자기 영역 파일만 고친다.
- Go: `lang.Text(code, id)`는 번역된 포맷 문자열만 돌려준다. 호출자의 기존 `fmt.Errorf`·`Fprintf`가 그대로 포맷하므로 `%w` 체인이 유지된다.
- 콘솔:
  - `/static/lang.js`는 서버가 요청마다 만드는 leaf 모듈이다. 현재 사전과 `t(id, ...args)`, `langCode`를 export한다.
  - `t`가 필요한 모듈은 이것을 직접 import한다. 그래서 모듈 로드 때 만드는 표도 번역되고 순환이 없다.
  - `index.html`은 Go 템플릿으로 `lang`과 정적 문구를 그린다.
  - 정렬은 `langCode`로 비교하고, 상대 시간은 `t()` 문장으로 만든다.

### 2.3 판정에 쓰이는 문자열

일반 규칙 셋이다. 위치별 예외는 두지 않는다.

1. **비교·저장·파싱되는 문자열은 그 자리에서 번역하지 않는다.** 원문 그대로 판정에 쓰고, 사람에게 보일 때 번역한다. 원문이 곧 메시지 id이므로 표시 쪽은 `t(값)`·`lang.Text(code, 값)`로 찾는다.
   - 보간된 값(예: `병합 tree gate · run 3`)은 이미 하던 파싱 뒤 부분만 번역한다.
   - 사람용 출력 문장이 판정 신호를 겸하면, 신호를 구조 필드로 따로 보내고 문장은 번역한다. 예: 프로젝트 추가 결과의 `목록: WARN`. `projectWriteResult`가 `warn` 필드를 보내고, 콘솔은 그 필드로 판정한다. 생산과 소비 전환은 한 Task에서 한다(§2.6).
   - 여러 곳이 같은 값을 보이면 표시 번역은 함수 하나가 맡는다. 예: quota 라벨은 `quotaLabelText`가 맡는다. 콘솔은 `/api/quotas`의 `label_text`를 보이고, Telegram `/status`도 같은 함수를 쓴다.
2. **어느 언어로 쓰였는지 모르는 글을 읽을 때는 모든 지원 언어를 받는다(`lang.All`).** 대상은 다음과 같다.
   - 사람이 쓴 Telegram 답장
   - 보낸 뒤 판독하는 승인 카드
   - retro 카드 본문 라벨(`UpdateCard`도 같은 검사)
   - 자식의 포트 사용 중 stderr
3. **콘솔은 표시 문구로 동작을 정하지 않는다.** 아이콘·속성은 코드 인자나 키로 정한다.

위 §1-5는 예시이고, 구현자가 번역하는 글이 판정에 쓰이는지 확인해 같은 규칙으로 처리한다.

### 2.4 언어 전환

- 지구본 메뉴는 엔진 메뉴의 `placeSurface`·`menuKeys`를 쓰고, 좁은 폭에서는 `fitToolbar`로 테마 버튼처럼 접힌다.
- 고르면 다음 순서로 처리한다.
  1. 본문을 `inert`로 둔다.
  2. `leaveSettings()`로 대기 중인 설정 저장을 끝내고, 대화 작성의 진행 중 작업(첨부 읽기, 입력창 초안 저장)이 끝나기를 기다린다. 대화 모듈은 이 대기를 위한 `chatIdle()`을 내보낸다. 화면을 옮겨도 그 작업은 대화 모듈에 남아 있으므로 같이 기다린다.
  3. 작성 중일 수 있으면 기존 확인 대화상자 형식으로 묻는다.
  4. 저장한다.
  5. `location.reload()`한다.
- 취소·실패하면 `inert`를 풀고 입력은 그대로다.
- **작성 중일 수 있음**은 넉넉하게 잡는다. 이미 저장된 값에도 물을 수 있지만 놓치는 쪽보다 안전하다.
  - 본문 편집 필드의 값이 그려진 기본값과 다르다.
  - 보내지 않은 첨부 칩이 있다.
  - 설정 초안이 남아 있다.

### 2.5 agent 언어

- `prepareSpec`이 instructions를 조립할 때 `Current()`를 읽어 `# Language` 절과 `Name`을 붙인다.
  - instructions는 모든 run(이어가는 run 포함)마다 조립되므로 모든 경로가 같은 값을 받는다.
  - engine·spec에는 언어 필드가 없다.
- 역할 계약은 "in Korean"을 "in the language named in `# Language` (Korean when there is none)"로 바꾼다.
  - 한국어 예문은 뜻을 영어로 적는다.
  - 초안 절은 번호로 가리킨다.
  - briefer도 `# Language`를 따른다.
  - retro 카드 본문의 `**<라벨>.**` 줄 형식은 지킨다.

### 2.6 Task 분할 규칙

- 각 화면·출력 영역은 한 Task가 번역한다.
- 함수 인자·응답 필드처럼 계약을 깨는 변경은 생산자와 모든 소비자를 한 Task에 둔다. 다른 Task가 번역하는 파일을 그 때문에 고치면 허용 경로에 `(번역 안 함)`으로 적는다.
- 새 필드·함수·오류 타입처럼 추가만 하는 계약은 생산 Task를 소비 Task의 deps에 둔다.
- 새 필드를 더하면서 기존 소비자가 판정에 쓰던 값(예: 출력 문장)을 같은 Task에서 바꾸면, 추가가 아니라 계약을 깨는 변경이다. 그 소비자의 전환도 같은 Task에 둔다.

## 3. 하지 않는 것

- 프로젝트·사람마다 다른 언어, 브라우저 언어 자동 감지는 두지 않는다.
- 대화에서 사람과 agent가 주고받는 글, 이미 저장된 글은 번역하지 않는다.
- 소스 코드의 한국어(주석, agent 전용 지시문, 판정용 원문)를 없애는 일은 하지 않는다.
- DESIGN·README 문서의 언어는 바꾸지 않는다.
- 숫자·시각 형식(KST 고정)은 바꾸지 않는다.
- 기존 한국어 단언 테스트를 다른 언어로 옮기지 않는다.

## 4. Task

모든 Task의 spec에 "전체 검사는 gate가 한다"를 쓴다. 새 최상위 테스트를 더하는 Task는 `docs/core/TESTS.md`를 허용 경로와 touches에 둔다(`docs/`는 `limits.shared_paths`). 표 경로 `core/lang/<l>/<영역>.json`은 `ko`를 뺀 지원 언어마다 하나씩, 지금은 en·ja·zh-Hans·zh-Hant 네 파일이다.

1. **`lang-base` — 언어 값과 번역 장치를 둔다** (약 230줄)
   - 읽을 절: DESIGN §2, §3.1·§3.2, §10, §11.6, §18.4·§18.9·§18.11, 이 설계 §2.1·§2.2·§2.4.
   - 부족한 것: 1, 3, 7(§2·§3.2·§10·§11.6·§18·uiux-principles·ui-design-standard).
   - 완료 조건 테스트: `TestLanguageSetting`, `TestLanguageTables`, `TestConsoleLanguage`.
   - 변경 허용 경로:
     - `core/lang/`
     - `core/policy/source_contract_test.go`
     - `cmd/theora/console_api.go`, `console_write.go`, `console_settings.go` (번역 안 함: `language` 필드)
     - `cmd/theora/language_contract_test.go`, `cmd/theora/console_language_test.mjs`, `cmd/theora/console_dom_fixture.mjs`
     - `cmd/theora/console/index.html`
     - `cmd/theora/console/views.js.d/04-icons.js` (번역 안 함: `globe`)
     - `cmd/theora/console/console.js.d/12-shell.js`, `22-header.js` (번역 안 함: 메뉴·접힘), `cmd/theora/console/console.css.d/`
     - `cmd/theora/console/design.js.d/10-compose.js`, `26-files.js`, `30-send.js` (번역 안 함: `chatIdle`)
     - `docs/core/design/02-dependencies.md`, `03-budgets.md`, `10-cli.md`, `11-config.md`, `18-console.md`
     - `docs/core/uiux-principles.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`
   - touches: 위 production 파일과 문서
   - deps: 없음
   - brief — 왜: 모든 번역 Task가 같은 값·표·호출을 쓴다. 무엇을: `core/lang`, `/static/lang.js`, 템플릿 `index.html`, 지구본 메뉴와 전환 순서, 표 검사. 어떻게: 임시 파일 rename, 엔진 메뉴의 배치·키 처리, `.d` 묶음을 그대로 쓴다.

2. **`lang-board` — 보드·그래프·표 문구를 번역한다** (콘솔 한국어 줄 약 150)
   - 읽을 절: DESIGN §18.4·§18.5, 이 설계 §2.2·§2.3.
   - 부족한 것: 2·5(보드·그래프·표·이름표, `병합 tree gate`·`실패` 표시, `actionButton`).
   - 완료 조건 테스트: `TestLanguageBoard`.
     - en 보드·그래프에 `data-user` 밖 한글이 없다. 모듈 로드 때 만드는 `table.js` 열 라벨과 `statusNames`도 영어다.
     - 원문 `병합 tree gate · run 3 [running]`·`실패`가 영어로 보이고 판정(병합 gate 묶음, 실패 색)은 같다.
     - en에서 API 키 계정 삭제는 휴지통 아이콘, 로그인 계정 연결 해제는 `x` 아이콘이다.
   - 변경 허용 경로:
     - `cmd/theora/console/views.js.d/` 중 `00-theme.js`, `02-markdown.js`, `04-icons.js`, `10-shell.js`, `12-names.js`, `14-base.js`, `16-board.js`, `18-graph.js`
     - `cmd/theora/console/table.js`
     - `cmd/theora/console/views.js.d/34-accounts.js` (번역 안 함: `actionButton` 인자)
     - `core/lang/<l>/board.json`
     - `cmd/theora/language_board_contract_test.go`, `cmd/theora/console_language_board_test.mjs`
     - `docs/core/TESTS.md`
   - touches: 위 콘솔 파일과 표
   - deps: `lang-base`, `lang-log` (`실패` 원문의 표 항목)
   - brief — 왜: 가장 많이 보는 화면이다. 무엇을: 문구 `t()` 감싸기, 판정 원문의 표시 번역, `actionButton`과 그 호출자의 코드 인자. 어떻게: 원문을 id로 두고 `${}`는 `{n}`으로 바꾼다.

3. **`lang-detail` — 상세·로그·실행 제어·셸 문구를 번역한다** (콘솔 한국어 줄 약 120)
   - 읽을 절: DESIGN §18.4·§18.6·§18.7, 이 설계 §2.2.
   - 부족한 것: 2(Task 상세·로그·실행 제어·셸·토스트).
   - 완료 조건 테스트: `TestLanguageDetail`. en의 Task 상세·로그 머리·실행 제어·토스트에 `data-user` 밖 한글이 없다.
   - 변경 허용 경로:
     - `cmd/theora/console/execution.js`
     - `cmd/theora/console/console.js.d/` 중 `04-execution.js`, `06-board-data.js`, `08-route-apply.js`, `12-shell.js`, `14-panels.js`, `18-toast.js`, `20-viewport.js`, `22-header.js`, `28-board.js`, `30-goal-board.js`, `32-view.js`, `48-refresh.js`, `50-detail.js`, `52-log.js`, `66-actions.js`, `68-events.js`, `70-screen.js`
     - `core/lang/<l>/detail.json`
     - `cmd/theora/language_detail_contract_test.go`, `cmd/theora/console_language_detail_test.mjs`
     - `docs/core/TESTS.md`
   - touches: 위 콘솔 파일과 표
   - deps: `lang-base`
   - brief — 왜: 보드 다음으로 많이 쓰는 화면이다. 무엇을: 문구 `t()` 감싸기. 어떻게: `lang-board`와 같다.

4. **`lang-settings` — 설정·프로젝트·사용량·비교 문구를 번역한다** (콘솔 한국어 줄 약 170)
   - 읽을 절: DESIGN §18.8–18.10, 이 설계 §2.2·§2.3.
   - 부족한 것: 2·5(설정·계정·모델·역할·캐시·프로젝트·사용량·비교·대화상자, `정상`·quota·개요 표 판정).
   - 완료 조건 테스트: `TestLanguageSettings`.
     - en 설정 각 탭·프로젝트·사용량·비교 화면과 대화상자에 `data-user` 밖 한글이 없다.
     - quota 창은 `label_text`를 보인다.
     - `정상` 판정과 개요 표의 `data-user` 행은 `ko`와 같다.
   - 변경 허용 경로:
     - `cmd/theora/console/views.js.d/` 중 `22-quota.js`, `24-projects.js`, `26-usage.js`, `28-overview.js`, `30-models.js`, `32-roles.js`, `34-accounts.js`, `36-compare.js`, `42-cache.js`, `44-settings.js`
     - `cmd/theora/console/console.js.d/` 중 `26-quotas.js`, `36-models.js`, `38-project-panel.js`, `40-accounts.js`, `42-roles.js`, `56-settings-save.js`, `60-compare.js`, `62-dialogs.js`, `63-folder-picker.js`
     - `core/lang/<l>/settings.json`
     - `cmd/theora/language_settings_contract_test.go`, `cmd/theora/console_language_settings_test.mjs`
     - `docs/core/TESTS.md`
   - touches: 위 콘솔 파일과 표
   - deps: `lang-base`, `lang-log`, `lang-board`, `lang-api`, `lang-cli` (`정상` 표 항목, `34-accounts.js`, `label_text`, `62-dialogs.js`)
   - brief — 왜: 설정·관리 화면 전체다. 무엇을: 문구 `t()` 감싸기와 판정 문구 표시. 어떻게: `lang-board`와 같다.

5. **`lang-chat` — 대화·받은편지함 화면을 번역한다** (콘솔 한국어 줄 약 180)
   - 읽을 절: DESIGN §19.2, §20, 이 설계 §2.2·§2.3.
   - 부족한 것: 2·5(대화·비서·받은편지함 화면, 리뷰 턴 머리·정지 문구·코드 제목 표시).
   - 완료 조건 테스트: `TestLanguageChat`.
     - en 대화 목록·작성란·결정 카드·받은편지함에 `data-user`와 대화 글 밖의 한글이 없다.
     - 원문 `설계 리뷰 r2 (run 9)`·`사용자가 생성을 정지했습니다.`·제목 `retro 카드 12`·`T-5 넘김 분석`이 번역되어 보인다.
     - 받은편지함의 retro 시작 첫 줄은 언어와 무관하게 `retro 카드 <id>`다.
   - 변경 허용 경로:
     - `cmd/theora/console/design.js.d/`
     - `cmd/theora/console/views.js.d/08-assistant-turn.js`, `40-assistant.js`
     - `cmd/theora/console/console.js.d/24-inbox.js`, `64-assistant.js`
     - `core/lang/<l>/chat.json`
     - `cmd/theora/language_chat_contract_test.go`, `cmd/theora/console_language_chat_test.mjs`
     - `docs/core/TESTS.md`
   - touches: 위 콘솔 파일과 표
   - deps: `lang-base`, `lang-api`, `lang-talk` (판정 원문의 표 항목)
   - brief — 왜: 대화 화면은 플랫폼 문구와 사람·agent 글이 섞인다. 무엇을: 플랫폼 문구만 번역하고 판정 원문은 표시에서 번역한다. 어떻게: 원문 파싱은 두고 보이는 부분만 `t()`로 바꾼다.

6. **`lang-theme` — 테마 문구를 번역한다** (콘솔 한국어 줄 약 60)
   - 읽을 절: DESIGN §18.9 테마, 이 설계 §2.2·§2.3.
   - 부족한 것: 2(테마 패널·편집기).
   - 완료 조건 테스트: `TestLanguageTheme`. en 테마 패널·편집기에 `data-user` 밖 한글이 없다. 샘플의 오류 표시 항목은 `ko`와 같다.
   - 변경 허용 경로: `cmd/theora/console/theme.js`, `core/lang/<l>/theme.json`, `cmd/theora/language_theme_contract_test.go`, `docs/core/TESTS.md`
   - touches: `cmd/theora/console/theme.js`, 표
   - deps: `lang-base`
   - brief — 왜: 테마 문구도 화면 문구다. 무엇을: `t()` 감싸기. 어떻게: 다른 콘솔 Task와 같다.

7. **`lang-notice` — Telegram·받은편지함 알림을 번역한다** (약 150줄)
   - 읽을 절: DESIGN §19, §12.8 카드, 이 설계 §2.1–2.3.
   - 부족한 것: 4·5(Telegram·받은편지함, 승인 판독, retro 접두·라벨, 넘김 제목).
   - 완료 조건 테스트: `TestLanguageNotice`.
     - en일 때 Telegram 가짜 서버로 가는 ❓·🧭·브리핑·승인 요청·`/status`에 사용자 데이터 밖 한글이 없다.
     - `ko`로 보낸 승인 카드에 언어를 바꾼 뒤 `승인`·`approve`·`承認`으로 답하면 승인된다. 잘린 카드는 지금처럼 콘솔 안내다.
     - `ko`·`en`으로 만든 retro 카드 모두 문제 줄과 채택을 찾고, `UpdateCard`는 문제 라벨 없는 본문을 거부한다.
   - 변경 허용 경로:
     - `cmd/theora/` 중 `telegram.go`, `telegram_assistant.go`, `telegram_brief.go`, `telegram_notices.go`, `telegram_poll.go`, `telegram_status.go`, `issue_notice.go`, `console_inbox.go`, `console_snapshot.go`, `console_retro.go`, `handover_chat.go`
     - `core/engine/retro_cards.go`, `core/engine/retro_files.go`, `core/store/briefings.go`
     - `core/lang/<l>/notice.json`
     - `cmd/theora/language_notice_contract_test.go`
     - `docs/core/design/19-notify.md`, `docs/core/TESTS.md`
   - touches: 위 production 파일과 문서
   - deps: `lang-base`, `lang-log` (`quotaLabelText`)
   - brief — 왜: 알림은 사람이 가장 먼저 읽는 글이다. 무엇을: 전송문 번역과 다섯 언어 판독. 어떻게: 보내거나 판독할 때 `Current()`를 읽고 `lang.All`로 판독한다.

8. **`lang-cli` — CLI 출력과 로그인 화면을 번역한다** (약 180줄)
   - 읽을 절: DESIGN §10, §15.1, 이 설계 §2.1–2.3.
   - 부족한 것: 4·5(CLI·하위 패키지 사람용 글·로그인 콜백·`SuggestTouches` 오류, 포트 신호, `목록: WARN` 신호).
   - 완료 조건 테스트: `TestLanguageCli`.
     - en에서 `status`·`project list`·`gate` 실패 안내·로그인 콜백에 사용자 데이터 밖 한글이 없다. touches가 빠진 Goal 등록의 후보 안내도 마찬가지다.
     - en에서 같은 이름 프로젝트를 추가하면 콘솔 응답이 400이다(`errors.Is` 유지).
     - 목록 저장만 실패한 프로젝트 추가의 콘솔 응답에 `warn: true`가 있고, en의 출력 문장에는 한글이 없다. 콘솔 `projectWrite`는 en에서도 그 응답의 경고 토스트를 닫힐 때까지 남긴다.
     - en 자식의 포트 사용 중 stderr를 부모가 `port`로 판정한다.
   - 변경 허용 경로:
     - `cmd/theora/` 중 `main.go`, `project.go`, `project_registry.go`, `project_prefix.go`, `state.go`, `run_control.go`, `run.go`, `command_git.go`, `gate.go`, `output.go`, `seq.go`, `retro.go`, `compare.go`, `ui_stop.go`, `wake.go`, `ui_lifecycle.go`, `parent.go`, `parent_signals.go`, `child_signals.go`, `events.go`, `execution_contract.go`, `goal_issue.go`, `line_budget.go`, `quota_skip.go`, `judge.go`, `account_login.go`, `account_state.go`, `account_switch.go`, `browser_other.go`, `browser_windows.go`, `uicheck.go`, `settings_reload.go`, `tasks.go`
     - `cmd/theora/console_write.go` (번역 안 함: `projectWriteResult`의 `warn` 필드)
     - `cmd/theora/console/console.js.d/62-dialogs.js` (번역 안 함: `projectWrite`가 `warn`으로 경고 판정)
     - `core/codex/login.go`, `core/config/context.go`, `core/config/assistant.go`, `core/config/mcp.go`, `core/gitops/integration.go`, `core/gitops/changes.go`, `core/graph/spec.go`
     - `core/lang/<l>/cli.json`
     - `cmd/theora/language_cli_contract_test.go`
     - `docs/core/design/10-cli.md`, `docs/core/TESTS.md`
   - touches: 위 production 파일과 문서
   - deps: `lang-base`
   - brief — 왜: CLI는 사람이 직접 읽는다. 무엇을: 출력·오류 번역, `SuggestTouches`의 값을 가진 오류 타입, 포트 신호 다섯 언어 판독, 프로젝트 추가 결과의 `warn` 필드(출력 문장은 번역). 어떻게: 명령 시작에 `Current()`를 읽고 기존 fmt 호출에 `lang.Text`를 넣는다.

9. **`lang-api` — 콘솔 응답을 번역한다** (약 130줄)
   - 읽을 절: DESIGN §18.11, 이 설계 §2.1–2.3.
   - 부족한 것: 4(콘솔 API의 오류·안내, `label_text`).
   - 완료 조건 테스트: `TestLanguageApi`. en에서 MCP 저장 오류·키 확인 오류에 한글이 없다. `/api/quotas`의 창마다 `label_text`가 있다.
   - 변경 허용 경로:
     - `cmd/theora/` 중 `console_accounts.go`, `console_assistant.go`, `console_chat.go`, `console_compare.go`, `console_design.go`, `console_design_choices.go`, `console_design_delivery.go`, `console_design_models.go`, `console_design_stop.go`, `console_execution_view.go`, `console_judge.go`, `console_key_error.go`, `console_lifecycle.go`, `console_mcp.go`, `console_model_measure.go`, `console_order.go`, `console_profile.go`, `console_provider.go`, `console_settings.go`, `model_roles.go`, `portal_browser.go`, `portal_file.go`, `portal_login.go`, `project_folders.go`
     - `core/lang/<l>/api.json`
     - `cmd/theora/language_api_contract_test.go`
     - `docs/core/TESTS.md`
   - touches: 위 production 파일과 표
   - deps: `lang-base`, `lang-log` (`quotaLabelText`)
   - brief — 왜: 콘솔 응답의 오류·안내도 화면에 보인다. 무엇을: 번역. 어떻게: 응답을 만드는 함수가 시작에 `Current()`를 읽는다.

10. **`lang-talk` — 대화 안내와 goal-review 제목을 번역한다** (약 140줄)
    - 읽을 절: DESIGN §4.1, §20, §12.6, 이 설계 §2.1–2.3.
    - 부족한 것: 4·5(대화의 엔진·store 안내, 비서 도구 결과의 플랫폼 문구, goal-review 제목, 정지·결정 상태값).
    - 완료 조건 테스트: `TestLanguageTalk`.
      - en이면 대화에 새로 저장되는 엔진 안내에 한글이 없다. 예: 한도 초과 줄, 끼어들기 이어가기 안내, 새 대화로 옮긴 답, Goal 등록 알림.
      - en에서 비서 승인을 거부·만료시키면 그 도구 결과와 로그 실패 요약이 영어다. MCP 내용 생략 표시도 영어다.
      - 리뷰 턴 머리와 `DesignTurnStopped`는 원문으로 남는다. 정지된 턴은 언어와 무관하게 취소로 판정된다.
      - en에서 새로 등록한 여러 Task Goal의 `goal-review` 제목이 영어다. `ko`면 `Goal 전체 리뷰`다.
    - 변경 허용 경로:
      - `core/engine/` 중 `design_review.go`, `designer.go`, `designer_continue.go`, `designer_stop.go`, `assistant.go`, `assistant_ask.go`, `chat_checkpoint.go`, `conversation_events.go`
      - `core/store/` 중 `design_attachments.go`, `design_checkpoint.go`, `design_choice_chat.go`, `design_choices.go`, `design_decisions.go`, `design_delivery.go`, `design_fields.go`, `design_ready.go`, `design_reviews.go`, `design_scope.go`, `design_stops.go`, `actions.go`, `maestro.go`, `assistant.go`, `run_requests.go`, `tasks.go`, `goal_update.go`
      - `core/graph/goal_review.go`
      - `core/agent/design_choice.go`, `core/agent/assistant_policy.go`, `core/agent/assistant_run.go`, `core/agent/mcp.go`
      - `core/lang/<l>/talk.json`
      - `core/engine/language_talk_contract_test.go`
      - `docs/core/design/04-execution.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`
    - touches: 위 production 파일과 문서
    - deps: `lang-base`
    - brief — 왜: 대화 안의 엔진 안내도 플랫폼 문구다(사용자 결정). 무엇을: 안내를 쓸 때의 언어로 쓰고, 판정 상태값은 원문으로 둔다. goal-review 제목도 쓸 때의 언어다. 어떻게: 쓰는 곳이 `Current()`를 읽고, `WithGoalReview`는 store가 넘긴 제목을 쓴다.

11. **`lang-log` — 로그·사용량·계정 라벨을 번역한다** (약 100줄)
    - 읽을 절: DESIGN §18.6, §18.10, 이 설계 §2.1–2.3.
    - 부족한 것: 4·5(로그·사용량·계정 라벨, quota 라벨 표시).
    - 완료 조건 테스트: `TestLanguageLog`.
      - en에서 `/api/log`·사용현황 응답 라벨과 키 계정 이름에 한글이 없다.
      - quota 라벨은 원문으로 저장된다. `quotaLabelText`는 `1주 · claude-opus-x`를 영어 고정 부분과 모델 이름으로, `1주 · 모델`을 모두 영어로 낸다.
      - 콘솔이 파싱하는 머리·`실패`·`정상`은 원문으로 남는다.
    - 변경 허용 경로:
      - `cmd/theora/console_log.go`, `console_log_detail.go`, `console_log_summary.go`, `judge_usage.go`, `quota_label.go`(새 파일)
      - `core/briefer/log.go`, `core/briefer/reads.go`, `core/claude/quota.go`
      - `core/codex/` 중 `quota.go`, `quota_headers.go`, `window_measure.go`, `portal.go`, `query.go`, `judge.go`, `auth.go`
      - `core/store/model_usage.go`, `core/store/judge_usage.go`
      - `core/lang/<l>/log.json`
      - `cmd/theora/language_log_contract_test.go`
      - `docs/core/TESTS.md`
    - touches: 위 production 파일과 표
    - deps: `lang-base`
    - brief — 왜: 로그·사용량은 서버와 하위 패키지의 라벨을 그대로 보인다. 무엇을: 번역과 quota 표시 함수. 어떻게: 라벨을 만드는 곳이 `Current()`를 읽는다.

12. **`lang-agent` — agent가 고른 언어로 사람에게 쓴다** (약 40줄)
    - 읽을 절: DESIGN §7.7, §12, 이 설계 §2.5.
    - 부족한 것: 6, 7(§7.7·§12).
    - 완료 조건 테스트: `TestRoleLanguage`. 역할 계약 고정 문구 테스트(`core/agent/contract_role_files_test.go`)를 새 문구로 고친다.
    - 변경 허용 경로:
      - `core/agent/loop.go`, `core/agent/contract_role_files_test.go`
      - `core/engine/role_language_contract_test.go`
      - `roles/designer/`, `roles/reviewer/agent.md`, `roles/retro/agent.md`, `roles/briefer/agent.md`, `roles/maestro/agent.md`
      - `docs/core/design/07-agent.md`, `12-roles.md`, `docs/core/TESTS.md`
    - touches: 위 production 파일, 역할 계약, 문서
    - deps: `lang-base`, `lang-notice` (다른 언어 라벨로 카드를 고치기 전에 다섯 언어 판독이 있어야 한다)
    - brief — 왜: 출력 언어는 instructions와 계약이 정한다. 무엇을: `prepareSpec` 한 곳의 `# Language`와 계약 문구. 어떻게: run 시작에 `Current()`를 읽는다.

13. **`lang-list` — 지원 언어 목록을 표 디렉터리에서 읽는다** (약 60줄)
    - 읽을 절: DESIGN §18.9·§18.11, 이 설계 §0(지원 언어)·§2.1.
    - 부족한 것: 착륙한 `lang-base`는 지원 언어를 다섯 곳에 고정했다.
      - `core/lang/language.go`의 `valid`
      - `core/lang/tables.go`의 embed 패턴·`Name`·`All`
      - `cmd/theora/console_write.go`의 허용 값 검사
      - `cmd/theora/console/console.js.d/22-header.js`의 메뉴 배열
      - 언어를 나열한 테스트

      그래서 언어를 더하려면 코드를 고쳐야 한다(사용자 요청 2026-10-24: "언어 목록을 표 디렉터리에서 읽도록").
    - 완료 조건 테스트: `TestLanguageSetting`과 `TestLanguageTables`의 §0 단언.
      - `Languages()`는 표 디렉터리와 각 `name.txt`를 돌려준다(`ko` 먼저, 나머지는 코드순).
      - 디렉터리 하나를 더한 표 파일 시스템 fixture에서 그 언어가 `Languages`·`Read`·`All`·표 검사에 코드 변경 없이 나타난다.
      - `POST /settings/language`는 목록에 없는 코드를 400으로 거부한다.
      - 지구본 메뉴는 `/static/lang.js`가 내보내는 목록으로 그린다.
    - 변경 허용 경로:
      - `core/lang/language.go`, `core/lang/tables.go`, `core/lang/language_test.go`
      - `core/lang/ko/name.txt`, `core/lang/en/name.txt`, `core/lang/ja/name.txt`, `core/lang/zh-Hans/name.txt`, `core/lang/zh-Hant/name.txt`
      - `cmd/theora/console_api.go` (번역 안 함: `/static/lang.js`의 언어 목록)
      - `cmd/theora/console_write.go` (번역 안 함: 허용 값)
      - `cmd/theora/console/console.js.d/22-header.js` (번역 안 함: 메뉴 항목)
      - `cmd/theora/language_contract_test.go`, `cmd/theora/console_language_test.mjs`
      - `docs/core/design/11-config.md`, `docs/core/design/18-console.md`
    - touches: 위 production 파일과 문서
    - deps: `lang-cli`, `lang-detail` (같은 파일을 고치는 Task 뒤)
    - brief — 왜: 언어를 더할 때 코드를 고치지 않게 한다. 무엇을: 고정 목록 다섯 곳을 `Languages()` 하나로 바꾼다. 어떻게: embed한 디렉터리 목록과 `name.txt`를 읽고, 표 로딩은 `*.json`만 읽는다.
