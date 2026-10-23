# 보드를 프로젝트별로 묶고 Goal 번호에 접두를 단다 (project-board-prefix)

상태별 보드는 `Goal | Task | 진행 | 동작` 순서가 되고, 전체 프로젝트 보기에서는 프로젝트 띠로 묶었다 풀 수 있으며, Goal 번호는 프로젝트마다 다른 접두(`IT-337`)로 콘솔·Telegram·CLI에 보이고 CLI 인자로도 받는다.

## 0. 결과

**원래 요청.** "Goal - Task 순으로 보이게 하고, Project 단위로 그룹을 묶었다 풀었다 할 수 있게 해줘. 필터말고, 전체를 프로젝트 단위로 보고싶을 때도 분명 있을거거든. 그룹마다 Goal ID의 접두 스펠링을 다르게 하면 더 직관적으로 알기 좋겠어."

**사람의 결정.**
- 열은 `Goal | Task | 진행 | 동작`이다. Task 칸은 Goal 칸처럼 번호와 제목을 한 칸에 둔다. ID·제목 열은 따로 두지 않는다.
- 프로젝트로 묶기는 프로젝트 띠 아래에 상태 띠를 두는 구조(프로젝트 > 상태)다. 필터와 별개로 켜고 끄는 토글이다.
- Goal 접두는 프로젝트 이름에서 자동으로 기본값을 정하고, 프로젝트 관리에서 고칠 수 있다.
- 접두는 콘솔, Telegram 메시지, CLI 출력과 CLI 인자(`IT-337`)에 적용한다. Task 번호 `T-<n>`은 그대로다.
- 묶기를 끈 전체 보기에서는 프로젝트 이름을 행에서 빼고 접두로만 구분한다. 마우스를 올리면 프로젝트 이름이 보인다.
- 예전 형식 `G-<n>` 입력은 받지 않는다. 그 프로젝트의 접두만 받는다.

**결과(관찰 가능한 상태).**
1. **열.** 상태별 보드 머리가 `Goal / Task / 진행 / 동작`이다. Task 칸은 `T-898 대화 목록을 프로젝트 그룹으로 그린다` 한 칸이다. 정렬·Goal 필터·열 너비 조절은 새 열에서도 된다. 기본 순서는 Goal 순이고, 같은 Goal 안에서는 Task 번호 순이다.
2. **프로젝트로 묶기.** 보드 범위가 `전체 프로젝트`이고 보기가 상태별·Goal별일 때 툴바에 `프로젝트로 묶기` 토글이 보인다. 켜면 프로젝트 띠(이름·접두·개수) 아래에 그 프로젝트의 실행 중·막힘·대기 띠(Goal별이면 Goal 띠)가 들어간다. 프로젝트 띠를 누르면 접고 펼친다. 토글 상태와 프로젝트 띠 접힘은 새로고침해도 남는다. 한 프로젝트만 볼 때와 그래프 보기에는 토글이 없다.
3. **Goal 접두.** 등록 프로젝트마다 접두가 하나 있다. 자동값은 이름에서 정한다(`igor-theora` → `IT`). 다른 프로젝트와 겹치거나 `T`가 되면 규칙대로 다음 후보를 쓴다. 이미 등록된 프로젝트도 같은 규칙으로 접두를 받는다. 프로젝트 관리에서 대문자 1~3자로 고칠 수 있고, 형식이 틀리거나 `T`이거나 다른 프로젝트와 겹치면 이유를 보이며 거절된다. 이름을 바꿔도 접두는 그대로다.
4. **적용 범위.** 다음 곳의 Goal 번호가 `<접두>-<n>`이다.
   - 콘솔: 보드, Goal 머리, 그래프, Task 상세, 작업 이력, Goal 필터, 우선순위 목록, 사용량, 비교
   - Telegram: Goal 완료 알림, issue 닫기 실패 알림
   - CLI 출력: `status` 표, `goal start/stop`, `compare add`, `retro attempts`
   
   CLI 인자는 다음처럼 해석한다.
   - 그 프로젝트의 접두(대소문자 무시)를 받는다.
   - 다른 등록 프로젝트의 접두를 넣으면 어느 프로젝트의 Goal 번호인지 알리고 아무것도 하지 않는다(exit 2).
   - 어느 프로젝트의 것도 아닌 `<글자>-<n>`도 그 프로젝트의 형식을 알리며 exit 2다.
   - 목록에 없는 프로젝트(시작 프로젝트만 쓰는 경우 등)는 접두가 `G`다.

**확인 방법.**
- **리뷰 전 필수.** 엔진이 기록하는 candidate gate(`cmd/theora` 묶음) 안에서 각 Task의 완료 조건 테스트가 통과한다. 소유는 구현자이고, 환경은 attempt worktree다. 남는 증거는 그 gate 결과다.
  - `TestProjectPrefix`: 자동 규칙, 저장, 수정 거절, `/api/projects`의 `prefix`
  - `TestNumberArguments`: 접두 인자와 CLI 출력
  - `TestTelegramNotices`: 완료 알림의 접두
  - `TestConsoleExecution`의 보드 열 시나리오
  - `TestConsoleNavigation`의 `console_route_prefix_test.mjs`·`console_route_project_groups_test.mjs` 시나리오
- **착륙 뒤 운영 관찰.** 코리스 님이 실제 콘솔에서 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 화면을 검수한다. 대상은 다음과 같다. 남길 증거는 검수 메모(필요하면 화면 캡처)다.
  - 전체 프로젝트에서 묶기를 켜고 끄기
  - 프로젝트 띠 접기와 새로고침 뒤 유지
  - 접두 수정이 보드에 바로 반영되는지
  - 다음 Goal 완료 때 Telegram 알림의 접두

## 1. 부족한 것

1-1. **Goal 번호는 어디서나 `G-`다.** 번호는 프로젝트마다 1부터 센다(`docs/core/design/05-storage.md:217`). 그래서 전체 보기에서 서로 다른 프로젝트의 `G-5`가 겹친다. 콘솔이 `G-`를 쓰는 곳은 다음과 같다.
- `goalLabel`: `cmd/theora/console/views.js.d/14-base.js:72-75`
- 다른 Goal 참조: `views.js.d/16-board.js:48-51`
- 대기 칩: `views.js.d/16-board.js:92-94`
- 그래프의 외부 노드: `views.js.d/18-graph.js:44`
- 작업 이력 Goal 필터 라벨: `cmd/theora/console_project_data.go:239`

1-2. **등록 목록 항목에 접두가 없고, 지금 판본은 모르는 키를 버린다.**
- 항목은 `name·path·added_at`뿐이고 파일은 `{"projects":[…]}` 모양이다(`cmd/theora/project_registry.go:18-26`, `docs/core/design/10-cli.md:52`).
- 읽기는 파일을 그 구조체로 풀고(`project_registry.go:70`), 쓰기는 읽은 구조체 전체를 다시 쓴다(`project_registry.go:100-107`). 그래서 지금 판본 프로세스(아직 교체되지 않은 UI, 다시 빌드하지 않은 CLI)가 새 판본이 쓴 파일에 목록 쓰기를 하면 `prefix`가 지워진다. 잠금(`project_registry.go:91-95`)은 쓰기를 차례로 세울 뿐 필드 유실을 막지 않는다.
- 재사용할 것(관찰): 지금 판본은 파일이 구조체로 풀리지 않으면 오류를 돌려주고(`project_registry.go:70-71`), 쓰기는 그 오류에서 파일을 쓰기 전에 멈춘다(`project_registry.go:100-103`). 읽기(`project_registry.go:57-79`)와 잠금 아래 쓰기(`project_registry.go:83-129`)가 그대로 쓸 경계다.
- UI는 엔진과 별개 프로세스이고 자동 교체에는 대기 구간이 있다(`docs/core/design/15-engine.md:101`, `:105`).

1-3. **접두를 고칠 경로가 없다.**
- 콘솔의 프로젝트 쓰기는 add·remove·rename·path뿐이다(`cmd/theora/console_write.go:77`, `:181`, `:285-292`).
- 행 메뉴도 이름 수정·디렉터리 바꾸기·제거뿐이다(`views.js.d/08-assistant-turn.js:29-33`).
- 대화상자 제출은 kind로 갈라진다(`console.js.d/62-dialogs.js:115-117`, `:156-158`).
- 이름 수정 함수(`cmd/theora/project.go:81-106`)는 같은 잠금·중복 검사 형태다.

1-4. **콘솔 출처에 접두가 없다.**
- 출처 구조체는 `id·name·path·branch·current·error·busy·counts`뿐이다(`cmd/theora/console_projects.go:14-23`).
- 시작 프로젝트 행은 등록된 같은 경로에서 이름만 받는다(`console_projects.go:48-53`).
- 목록 읽기 실패는 출처 오류 줄로 보이고 시작 프로젝트 행은 남는다(`console_projects.go:35-40`).

1-5. **CLI 인자 해석이 `G` 고정이다.**
- `displayNumber(text,"G")`와 `unknown goal G-<n>` 오류가 `G`로 고정돼 있다(`cmd/theora/seq.go:19-25`, `:52-69`).
- 오류 분류는 `unknownSeq`만 2이고 나머지 오류는 1이다(`seq.go:27-33`, `cmd/theora/main.go:303-307`).
- 계약 문서도 G 번호를 적는다(`docs/core/design/10-cli.md:48`).
- 프로젝트 경로를 받지 않으므로 그 프로젝트의 접두를 알 수 없다.

1-6. **CLI·Telegram 출력이 `G-`로 고정돼 있다.**
- `status` 표: `cmd/theora/output.go:105`
- `goal start/stop`: `cmd/theora/goal_stop.go:42`
- `compare add`: `cmd/theora/compare.go:269`
- `retro attempts`: `cmd/theora/retro.go:127`
- Goal 완료 알림: `cmd/theora/telegram_notices.go:51`
- issue 닫기 실패 알림: `cmd/theora/issue_notice.go:33`, `:42`

  알림 후보 함수는 이미 프로젝트 경로를 받는다(`telegram_notices.go:28`).

1-7. **상태별 보드 열이 `ID / 제목 / Goal / 진행 / 동작`이다.**
- 열 정의: `cmd/theora/console/table.js:8`
- 행: `views.js.d/16-board.js:44-47`
- ID·제목 칸: `views.js.d/14-base.js:81-86`
- 문서: `docs/core/design/18-console.md:99`
- 기본 정렬은 Task seq다(`console.js.d/28-board.js:15-19`, `18-console.md:107`). §18.4의 표 규칙도 기본 정렬 예로 "보드·Goal 보드의 ID 오름차순"을 적는다(`18-console.md:88`).

1-8. **전체 보기 행이 ID 칸 앞에 프로젝트 이름을 붙인다.**
- 코드: `console.js.d/30-goal-board.js:3-4`, `views.js.d/14-base.js:81-83`
- 문서: `18-console.md:99`

1-9. **프로젝트로 묶는 구조가 없다.**
- 상태별 보드는 `running·blocked·pending` 세 묶음만 `group-<status>` id로 그린다(`console.js.d/28-board.js:99-114`).
- Goal별 보드는 Goal 띠만 그린다(`console.js.d/30-goal-board.js:15-29`).
- 보드 도구에는 보기 세그먼트만 있다(`console.js.d/28-board.js:130-136`).
- 묶음 머리 일괄 동작의 대상 계산과 진행 중 표시는 상태 하나로 키를 잡는다(`console.js.d/04-execution.js:100-124`, `:144-149`).
- 상태 띠 접힘은 DOM `dataset`에만 있다(`console.js.d/68-events.js:65`).
- 재사용할 저장 방식(관찰): 보기 선택은 localStorage `boardView`에 기억한다(`console.js.d/10-theme.js:7-8`). 설계 목록 접힘은 JSON 배열로 기억한다(`cmd/theora/console/design.js.d/16-contents.js:57`).

1-10. **프로젝트 관리 화면에 접두가 보이지 않는다.** 개요 탭은 경로·병합 브랜치·설정 파일만 보인다(`views.js.d/24-projects.js:30`).

1-11. **보드 검사가 옛 열을 단언한다.**
- `console_board_columns_test.mjs:22`의 `['ID','제목','Goal','진행','동작']`
- `:66`의 정렬 `['id','task','goal']`
- `:560-561`의 `.row-project`

  재사용할 것(관찰):
  - 새 `console_route_<기능>_test.mjs` 시나리오는 Go 목록을 고치지 않아도 `TestConsoleNavigation`이 돌린다(`cmd/theora/browser_contract_test.go:16-46`, `contracts_test.go:409-410`).
  - fixture 프로젝트는 `cmd/theora/console_dom_fixture.mjs:134`에 있다.
  - 번호 인자 계약은 `TestNumberArguments`(`contracts_test.go:702-705`), 알림 계약은 `TestTelegramNotices`(`contracts_test.go:858-863`)다.

## 2. Goal 접두의 저장과 규칙

### 2.1 저장과 파일 모양

새 판본은 `~/.theora/projects.json`을 최상위 JSON 배열 `[{name,path,added_at,prefix}, …]`로 쓴다. 지금 모양 `{"projects":[…]}`로는 쓰지 않는다.
- **이유.** 지금 판본은 파일을 `{projects}` 구조체로 풀고 모르는 키를 버린다(1-2). `projects` 항목에 `prefix`만 더하면 지금 판본의 쓰기가 그 키를 지운다. 최상위 배열은 그 구조체로 풀리지 않아 지금 판본의 읽기가 오류를 내고, 지금 판본의 쓰기는 파일을 쓰기 전에 멈춘다. 그래서 지금 판본이 접두를 지우는 쓰기는 일어나지 않는다(6절 판본 전환).
- **읽기.** `projectRegistryRead`는 첫 비공백 글자로 모양을 고른다. `[`면 배열, `{`면 지금 모양(새 판본이 아직 쓰지 않은 파일)이다. 그 밖은 형식 오류다. 내부 값 `projectRegistry{Projects}`는 그대로 두어 호출하는 쪽은 바뀌지 않는다. 읽기는 접두가 없거나 형식에 맞지 않거나 앞 항목과 겹치는 항목에 2.2의 규칙으로 값을 채운 목록을 돌려준다. 읽기는 파일을 쓰지 않는다.
- **쓰기.** `projectRegistryUpdate`는 다음 순서다.
  1. 채운 목록을 읽는다.
  2. `change`를 적용한다.
  3. 새로 더한 항목에도 같은 채우기를 한 번 더 한다.
  4. 그 결과를 늘 배열 모양으로 쓴다.

그래서 처음 쓰는 순간 기존 항목의 접두가 저장된다. 그 뒤 항목을 지우거나 다시 정렬해도 남은 항목의 접두는 바뀌지 않는다. 같은 목록이면 몇 번을 읽어도 같은 값이 나오므로 CLI와 콘솔이 같은 값을 본다.

### 2.2 자동 규칙

정해진 규칙이며 모델 판단이 없다.
- **글자열 L**은 이름의 ASCII 영문자를 대문자로 바꿔 순서대로 모은 것이다. 단어는 ASCII 영문자가 이어진 구간이다.
- **기본값**은 단어 수로 정한다.
  - 단어 2개 이상: 앞 3단어까지의 첫 글자(`igor-theora` → `IT`, `a-b-c-d` → `ABC`)
  - 단어 1개: 그 단어의 앞 2글자(`theora` → `TH`, 1글자 단어는 그 글자)
  - 단어 0개(예: `테오라`): `P`
- **후보 순서**는 아래와 같고, 처음으로 쓸 수 있는 값을 쓴다.
  1. 기본값
  2. 기본값이 3자 미만이면 기본값 뒤에 L의 글자를 앞에서부터 하나씩 붙인 값. 3자면 기본값의 앞 2자 뒤에 L의 글자를 하나씩 붙인 값(`igor-test`는 `IT`가 쓰였으면 `ITI`).
  3. `AA`…`ZZ`, 다음 `AAA`…`ZZZ`의 사전순
- **쓸 수 없는 값**은 `T`(Task 번호 `T-<n>`과 같은 모양)와, 이미 다른 항목이 가진 접두다.
- 형식은 늘 `^[A-Z]{1,3}$`다.

**접두를 알 수 없는 경우.** 한 프로젝트 경로의 목록 조회 결과는 셋으로 나뉜다.
- **목록 파일이 없음**, 또는 **정상으로 읽었는데 그 경로가 목록에 없음**(등록하지 않은 시작 프로젝트, 테스트용 임시 프로젝트): 접두는 `G`로 확정된다.
- **읽기 실패**(잘못된 JSON, 읽기 권한, 이름 없는 항목): 접두를 확인하지 못한 상태다. 표시는 `G`로 하고 표시 때문에 명령을 실패시키지 않는다. 번호 인자는 3절대로 효과 전에 오류로 끝낸다.

### 2.3 수정

`projectPrefixSet(name, prefix, out)`이 `projectRename`과 같은 모양으로 한 잠금 아래 바꾼다.
1. 입력은 앞뒤 공백을 떼고 대문자로 바꾼다.
2. 다음은 쓰기 전에 거절한다.
   - `^[A-Z]{1,3}$`가 아닌 값이나 `T`: `errProjectInvalid`
   - 다른 항목과 같은 값: `errProjectExists`. 메시지에 그 프로젝트 이름을 넣는다.
   - 목록에 없는 이름: `errProjectUnknown`
3. 모두 exit 2로 분류된다(`projectExit`). 사용 중인 프로젝트도 바꿀 수 있다(이름 수정과 같다).
4. 성공 출력은 `접두: <이전> → <새 값>`이다.

이름을 바꿔도 접두는 그대로다.

콘솔 `POST /project/prefix`는 `{name,prefix}`를 받아 이 함수를 부른다. 성공은 200 `{output}`, 거절은 400이다. 출처를 받지 않는 쓰기 목록과 Sec-Fetch-Site 보호 목록(`console_write.go:77`, `:181`)에 rename과 같이 넣는다. `project list` 출력은 이름 다음 칸에 접두를 둔다.

### 2.4 접두를 읽는 쪽

- 콘솔 출처(`consoleProjectSource`)에 `prefix`를 싣는다. 시작 프로젝트 행이 등록된 같은 경로를 만나면 이름과 함께 접두도 받는다. 등록되지 않았거나 목록을 읽지 못했으면 `G`다(목록 읽기 실패는 지금처럼 출처 오류 줄로 보인다). `/api/projects`·`/api/project-board`·`/api/project-done`의 `projects`에 그대로 나간다.
- CLI·Telegram은 프로젝트 경로로 `goalNumbers(project)`를 만든다. 이 값은 다음을 담는다. 경로 비교는 `sameProjectPath`를 쓴다.
  - 그 프로젝트의 접두(확정이면 등록값 또는 `G`, 읽기 실패면 표시용 `G`)
  - 다른 등록 프로젝트의 `접두 → 이름` 표
  - 목록 읽기 오류(확정이면 없음)

## 3. 번호 표기와 인자 (CLI·Telegram)

- **표기.** `goalNumbers.Label(seq)`가 `<접두>-<seq>`를 만든다. 아래 출력이 모두 이 값을 쓴다. 목록 읽기 실패에서도 표기는 `G-<seq>`로 나가고 명령은 계속된다.
  - `status` 표의 NO 칸
  - `goal start/stop`의 `<번호> <goal> started|stopped`
  - `compare add`의 `<번호> theora-compare-<id>: …`
  - `retro attempts`의 `<번호>/T-<n>`
  - Telegram의 `✅ <번호> | <제목> 완료 (<n> Tasks)`와 issue 닫기 실패 알림
  - 콘솔 작업 이력의 Goal 필터 라벨 `<번호> | <제목>`. 접두로 구분하므로 프로젝트 이름은 붙이지 않는다.
- **인자.** 다음 Goal 인자를 같은 함수 `resolveGoalArg(ctx, s, numbers, text)`가 해석한다.
  - `status`·`usage`·`goal close`·`goal issue`·`goal start/stop`의 Goal 인자
  - 콘솔 `/status`·`/usage` 텍스트의 Goal 인자. 그 출처의 경로로 `goalNumbers`를 만들고, 오류 문구는 그 경로의 기존 오류 응답으로 나간다.

  해석 순서는 다음과 같다.
  1. 정확히 일치하는 slug가 먼저다(지금 규칙 유지). 목록 읽기와 무관하다.
  2. `^[A-Za-z]{1,3}-[1-9][0-9]*$` 모양이면 다음 순서로 판정한다.
     - `goalNumbers`에 목록 읽기 오류가 있으면 번호를 찾지 않고 `Goal 번호 접두를 확인하지 못했다: <읽기 오류> (slug로 지정하거나 ~/.theora/projects.json을 고친다)`로 끝낸다. 이 오류는 `unknownSeq`가 아니므로 `commandCode`가 exit 1로 분류한다(`seq.go:27-33`, `main.go:303-307`). 목록 읽기는 사람 입력의 잘못이 아니라 실행 실패라서 2가 아니다(`projectExit`의 구분과 같다). 표시용 `G`로 판정하지 않으므로 이 상태에서 `G-5`도 번호로 받지 않는다.
     - 앞부분을 대문자로 바꾼 값이 그 프로젝트 접두면 번호로 찾는다. 없으면 `unknown goal <접두>-<n>`, exit 2다.
     - 다른 등록 프로젝트의 접두면 `<입력>은 프로젝트 <이름>의 Goal 번호다 (--project로 그 프로젝트를 지정)`, exit 2다.
     - 그 밖이면 `unknown goal <입력> (이 프로젝트의 Goal 번호는 <접두>-<n>)`, exit 2다.
  3. 나머지는 지금처럼 slug로 넘긴다.

  모든 판정은 Goal을 고르기 전에 끝나므로 오류에서는 어떤 상태도 바뀌지 않는다. `G-5`는 이 프로젝트의 접두가 `G`로 확정됐을 때만 번호다. 번호 오류 타입은 `unknownSeq`를 넓혀 쓰고 `commandCode`가 2로 분류한다. Task 인자(`T-<n>`)는 바꾸지 않는다.

## 4. 상태별 보드 열과 접두 표시 (콘솔)

- **접두 출처.** `V.setProjectSource(() => state.projects)`를 둔다. 기존 `setProviderSource`(`views.js.d/22-quota.js:29`, `console.js.d/00-state.js:8`)와 같은 방식이다. `goalLabel(goal)`은 `goal.project`의 출처 `prefix`로 `<접두>-<seq>`를 만들고, 출처나 접두가 없으면 `G`다.
- **호출하는 곳.** 1-1의 하드코딩과 모든 `goalLabel` 호출이 Goal의 `project`를 넘긴다. 대상은 다음과 같다.
  - `goalCell`, 상세 머리
  - 대기 칩, `refLabel`, 그래프 외부 노드
  - 우선순위, 사용량, 개요, 비교
  - Goal 열 필터 라벨
  
  `projectData()`가 목록을 받으면 다음 그리기부터 새 접두가 쓰인다. 접두 수정 뒤 `/api/projects`를 다시 읽는 기존 흐름(`62-dialogs.js:111`)으로 바로 반영된다.
- **상태별 열.** `tables.board.cols`는 `['goal','task','stage','actions']`, `room`은 `task`다. 정렬은 `{goal,task}`이고 기본 정렬은 `goal`이다.
  - Task 칸은 Goal 칸과 같은 모양으로, `T-<n>`(mono muted) 뒤에 제목(말줄임, 전체는 tip)을 둔다.
  - Goal 정렬은 접두, Goal seq, Task seq 순이다. Task 정렬은 Task seq다. 기본 상태(`sort:''`)도 Goal 정렬 순으로 두고, Goal 머리에 오름차순 표시를 한다.
  - Goal별 보드의 열 `ID / 제목 / 상태 / 동작`과 그 정렬(기본 ID 오름차순)은 바꾸지 않는다. 그래서 §18.4 표 규칙의 기본 정렬 예(`18-console.md:88`)는 "상태별 보드의 Goal 오름차순, Goal 보드의 ID 오름차순"으로 고친다.
- **프로젝트 이름.** 전체 보기 행의 ID 칸 앞 이름(`rowProject`)을 없앤다. 대신 Goal 번호 글자에 `data-tip`·`title`로 프로젝트 이름을 단다. 범위와 무관하게 늘 달아서 키보드 포커스로도 볼 수 있게 한다(UI/UX 원칙 12). 행 aria-label은 지금처럼 프로젝트 이름을 포함한다.
- **프로젝트 관리.** 행 메뉴에 `Goal 접두 수정`을 더한다. 이름 수정과 같은 대화상자(`projectForm` kind `prefix`)를 연다.
  - 입력칸 라벨은 `Goal 접두`이고 현재 값이 채워져 있다. 안내는 `대문자 1~3자 · T 제외 · 다른 프로젝트와 겹칠 수 없음`이다.
  - `/project/prefix`로 보낸다. 실패하면 대화상자와 입력을 두고 서버 이유를 오류 영역에 보인다(기존 `projectWrite`).
  - 이름 수정처럼 사용 중에도 쓸 수 있다.
  - 프로젝트 개요 탭에는 `Goal 접두` 줄을 더한다.
- **화면 기준.** 행 모양은 [UI 표준 §5.1](../../docs/core/ui-design-standard.md)을, 대화상자는 §5.11을 따른다. 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)의 4(한 번만)·11(맥락)·12(키보드)를 따른다.

## 5. 프로젝트로 묶기 (콘솔)

- **토글.** `boardTools()`가 보기 세그먼트 뒤에 [UI 표준 §5.8](../../docs/core/ui-design-standard.md) 아이콘 토글을 둔다.
  - 모양: `folder` 아이콘, aria-label·tip `프로젝트로 묶기`, `aria-pressed`
  - 보이는 때: 보드 범위가 전체(`state.project===''`)이고 보기가 상태별·Goal별일 때만
  - 저장: localStorage `boardProjectGroups`에 `on|off`. 기본은 off이고 읽기 실패나 모르는 값도 off다.
- **상태별(켬).** `state.projects` 순서로, 보일 행이 있는 프로젝트마다 다음을 그린다.
  1. 프로젝트 띠 `tr.group`을 그린다. 그 안의 버튼 `data-project-group=<id>`는 `aria-expanded`를 가지고, chevron·이름(13/600)·접두(mono)·개수를 담는다.
  2. 그 아래에 그 프로젝트 행만 담은 실행 중·막힘·대기 띠를 기존 `groupRow`로 그린다(id `group-<project>-<status>`).
  
  띠 규칙은 다음과 같다.
  - 개수는 검색·Goal 필터를 적용한 그 프로젝트의 행 수다.
  - 빈 프로젝트 띠와 빈 상태 띠는 숨긴다.
  - 상태 띠 접힘은 지금처럼 메모리에만 둔다.
  - 실행 중 칩 선택은 지금처럼 보드 전체에 하나다.
- **일괄 동작.** 묶기 상태의 상태 띠 `시작`·`정지`는 그 프로젝트의 그 상태 행만 대상으로 한다. `groupPlan(status, project)`, 진행 중 키 `<project>|<status>`로 바꾸고, 포커스 반환도 같은 키를 쓴다. 확인창·직렬 전송·결과 영역은 기존 흐름(18-console.md:103-105)을 그대로 쓴다.
- **Goal별(켬).** 프로젝트 띠 아래에 그 프로젝트의 열린 Goal 띠를 두고, 그 뒤에 그 프로젝트의 `끝난 Goal n개`를 둔다(접힘 키 `@finished/<project>`). 개수는 띠 안 열린 Goal 수다. 우선순위 목록은 한 프로젝트 범위에만 있으므로 바뀌지 않는다.
- **접힘 저장.** 프로젝트 띠 접힘은 두 보기가 같이 쓴다. localStorage `boardProjectFolds`에 접힌 출처 id의 JSON 배열로 둔다. 잘못된 값은 모두 펼침이다. 접힌 프로젝트의 상태·Goal 띠와 행은 그리지 않는다.
- **끔이거나 한 프로젝트 범위.** 4절의 평평한 배치다. 묶기 켬·끔이나 접기를 바꿔도 검색·정렬·필터·선택·상세는 그대로다. 프로젝트 띠 버튼을 누른 뒤 포커스는 같은 띠 버튼에 남는다.
- **헤더.** 헤더 상태 요약과 개수 규칙은 바꾸지 않는다.
- **화면 기준.** 그룹 행은 UI 표준 §5.2를 따르고, 동작은 원칙 7·11·12를 따른다.

## 6. 실패·경계

- **목록 쓰기.** 쓰기가 잠금 경합으로 실패하면 지금처럼 오류를 돌려주고 목록은 그대로다(`project_registry.go:91-95`). 접두 수정 실패는 콘솔 400과 대화상자 오류이며 목록은 바뀌지 않는다.
- **읽기 채우기.** 2.1의 채우기는 읽기에서도 같은 결과를 내므로, 아직 저장되지 않은 상태에서도 CLI·콘솔·Telegram의 표기가 같다. 사람이 파일을 고쳐 접두가 겹치면 뒤 항목이 다시 정해진 값을 받는다. 다음 쓰기에서 그 값이 저장된다.
- **목록 읽기 실패.** 표시는 `G`, 콘솔은 기존 출처 오류 줄, CLI 번호 인자는 exit 1(3절)이다. slug 인자와 번호 없는 명령은 지금처럼 동작한다.
- **판본 전환.** 목록을 쓰는 프로세스는 콘솔 UI와 `theora project …`·`theora` CLI다. 엔진 자식은 목록을 쓰지 않는다. 전환 순서와 소유자는 다음과 같다.
  1. `goal-prefix-registry`가 착륙하면 엔진이 새 바이너리를 빌드하고, UI는 §15.6의 자동 교체로 새 판본이 된다(소유: 엔진). 사람이 쓰는 CLI 바이너리를 다시 빌드하는 일은 코리스 님이 한다.
  2. 착륙만으로 파일은 바뀌지 않는다. 새 판본의 읽기는 쓰지 않는다. 새 판본에서 첫 목록 쓰기(프로젝트 추가·제거·이름·경로·접두 수정)가 일어날 때 파일이 배열 모양이 된다.
  3. 그 전에는 지금 판본도 그대로 읽고 쓴다. 지금 판본이 쓴 파일에는 접두가 없고 새 판본이 2.2로 채우므로 잃을 접두가 없다.
  4. 그 뒤 아직 교체되지 않은 프로세스는 목록 읽기·쓰기가 형식 오류로 실패하고 파일을 쓰지 않는다(1-2의 관찰). 콘솔은 출처 오류 줄을, CLI는 오류와 exit 1을 보인다. 사람은 UI를 다시 띄우거나(`POST /ui/restart`, §15.6) CLI를 다시 빌드한다.

  그래서 전환 중의 결과는 접두 유실이 아니라 옛 프로세스의 오류다. 새 판본이 켜졌는지는 콘솔의 `/api/projects`에 `prefix`가 있는지(화면에서는 Task 3 뒤 프로젝트 개요의 `Goal 접두` 줄), CLI는 `project list`에 접두 칸이 있는지로 안다. 배열 모양을 지금 판본의 구조체로 풀 수 없다는 것은 `TestProjectPrefix` (g)가 확인한다.
- **실행 중 프로세스.** 엔진·UI가 실행 중일 때 접두를 바꾸면 다음이 그 뒤 읽기부터 새 접두를 쓴다.
  - 콘솔: `projects` 신호를 받아 목록을 다시 읽는다(`project_registry.go:127`).
  - CLI 명령: 실행할 때마다 읽는다.
  - Telegram: 알림을 만들 때마다 `goalNumbers`를 읽는다.
  
  이미 보낸 알림 문구는 바꾸지 않는다.
- **테스트 격리.** 테스트는 `HOME`·`USERPROFILE`을 임시 디렉터리로 두고 목록을 쓴다(기존 방식 `console_write_contract_test.go:28`). 운영 `.theora/`·홈 목록을 건드리지 않는다.

## 7. 고칠 DESIGN 절

- **§10.1** `10-cli.md:12`·`:46`·`:48`. 46·48행(표시 번호, 인자, 목록 읽기 실패의 exit 1)은 `prefix-numbers`가, 12행(`project list` 출력)은 `goal-prefix-registry`가 고친다.
- **§10.2** `10-cli.md:52`(파일 모양을 최상위 배열로, 두 모양 읽기, 목록 항목·접두 규칙·수정, 판본 전환의 실패 방식)를 `goal-prefix-registry`가 고친다.
- **§10.4·§10.5·§10.7** `10-cli.md:114`·`:118`·`:140`·`:146`을 `prefix-numbers`가 고친다.
- **§18.4** `18-console.md:88`(표 규칙의 기본 정렬 예: 상태별 보드 Goal 오름차순, Goal 보드 ID 오름차순)을 `board-prefix-columns`가 고친다.
- **§18.5**
  - `18-console.md:97`(표시 번호), `:99`(열·프로젝트 이름·기본 순서), `:107`(정렬), `:114`(대기 칩·참조): `board-prefix-columns`가 고친다.
  - 묶기 항목과 `:103`(묶음 대상): `project-board-groups`가 고친다.
- **§18.8** `18-console.md:190`(행 메뉴·접두 대화상자), `:192`(개요의 Goal 접두)를 `board-prefix-columns`가 고친다.
- **§18.11** `18-console.md:300`(`projects`의 prefix), `/project/prefix` 행, `:352`(출처 없는 쓰기 목록)를 `goal-prefix-registry`가 고친다.
- **§19.4** `19-notify.md:86`과 §19.7의 알림 형식을 `prefix-numbers`가 고친다.

## 8. 하지 않는 것

1. Task 번호 `T-<n>`은 바꾸지 않는다. 프로젝트 사이에 Task 번호가 겹치는 것은 그대로이며, Goal 접두와 행의 Goal 칸으로 구분한다.
2. `G-<n>` 입력 호환은 두지 않는다(사람의 결정).
3. Goal별 보드 열(`ID / 제목 / 상태 / 동작`)과 작업 이력 표 열(`Goal / ID / 제목 / …`)의 구성은 바꾸지 않는다. 그 안의 Goal 번호만 접두를 쓴다.
4. 모델이 읽는 packet의 Goal 표기는 그대로 `G-<n>`이다. 대상은 설계자 `# Goals`(`core/engine/designer_packet.go:238`)와 설계 리뷰 출력(`core/engine/design_review.go:286`)이다. 사람에게 보이는 표기만 바꾼다.
5. CLI의 `project prefix` 명령은 만들지 않는다. 수정은 콘솔 프로젝트 관리에서 하고, CLI는 `project list`로 본다.
6. 그래프 보기의 프로젝트 묶기는 하지 않는다. 그래프는 이미 출처별로 나뉜다.
7. 묶기 켬 상태의 상태 띠 접힘 저장과 프로젝트별 실행 중 칩은 두지 않는다.
8. GitHub issue 사본의 제목·본문 형식은 바꾸지 않는다.
9. 받은편지함에는 Goal 번호 표기가 없으므로(Task 라벨 `T-<n>`만 씀, `cmd/theora/console_inbox.go:229`) 바꿀 것이 없다.
10. 지금 판본이 새 파일을 읽을 수 있게 하거나 옛 프로세스를 자동으로 멈추는 장치는 두지 않는다. 옛 프로세스는 6절대로 오류를 내고 교체·재빌드로 풀린다.

## 9. Task

1. **`goal-prefix-registry` — 등록 목록에 Goal 접두를 정하고 고친다** (약 290줄) — 2절, 6절, 7절의 §10.1(12행)·§10.2·§18.11, DESIGN §3. 부족한 것: 1-2, 1-3, 1-4. 완료 조건 테스트:
   - 새 최상위 `TestProjectPrefix`(`cmd/theora`, 새 `project_prefix_contract_test.go`, `contracts_test.go` 등록, TESTS.md `ProjectPrefix` 항목 추가). 각 하위 사례는 `HOME`·`USERPROFILE`을 임시로 둔다.
     - (a) 접두 없는 지금 모양 목록 `{"projects":[igor-theora, igor-test, theora, 테오라, t]}`를 파일로 쓴다. `project list` 출력의 접두가 차례로 `IT, ITI, TH, P, TT`이고, list 뒤 파일 바이트는 그대로다.
     - (b) 같은 목록에 `project rename theora x`를 한다. 파일의 다섯 항목 모두에 위 접두가 저장되고, x의 접두는 `TH`로 남는다.
     - (c) 저장된 `prefix:"IT"`인 항목 뒤에 접두 없는 `igor-tool`이 있다. 이 항목은 `ITI`를 받는다. 저장값 `"it1"` 또는 앞 항목과 겹치는 값은 규칙 값으로 다시 정해진다.
     - (d) 목록 쓰기 함수(`projectRegistryUpdate`)로 접두 없는 항목을 더한다. 같은 쓰기에 그 항목의 접두가 저장된다.
     - (e) `POST /project/prefix`에 `{name:"theora",prefix:" ab "}`를 보내면 200이고 저장값은 `AB`다. 다음은 모두 400이고 파일이 그대로다.
       - `T`, `ABCD`, `A1`
       - 다른 프로젝트의 `IT`. 본문에 그 프로젝트 이름이 있다.
       - 없는 이름
     - (f) `/api/projects`의 각 출처에 `prefix`가 있다. 등록되지 않은 시작 프로젝트는 `G`이고, 등록된 같은 경로의 시작 프로젝트는 등록 접두다. 목록 파일이 `invalid`이면 시작 프로젝트의 `prefix`는 `G`이고 응답의 출처 오류가 비어 있지 않다.
     - (g) (b)의 쓰기 뒤 파일의 첫 비공백 글자가 `[`다. 그 바이트를 지금 판본의 모양 `struct{Projects []struct{Name, Path, AddedAt string}}`(json 태그 `projects`·`name`·`path`·`added_at`)으로 `json.Unmarshal`하면 오류다. 새 읽기는 그 파일에서 (b)와 같은 이름·경로·접두를 돌려준다. 첫 글자가 `[`·`{`가 아닌 파일은 새 읽기가 형식 오류를 돌려준다.
   - 변경 허용 경로: `cmd/theora/project_registry.go`, 새 `cmd/theora/project_prefix.go`, `cmd/theora/project.go`, `cmd/theora/console_write.go`, `cmd/theora/console_projects.go`, 새 `cmd/theora/project_prefix_contract_test.go`, `cmd/theora/contracts_test.go`, `cmd/theora/console_write_contract_test.go`, `cmd/theora/project_add_contract_test.go`, `docs/core/TESTS.md`, `docs/core/design/10-cli.md`, `docs/core/design/18-console.md`.
   - touches: `cmd/theora/project_registry.go`, `cmd/theora/project_prefix.go`, `cmd/theora/project.go`, `cmd/theora/console_write.go`, `cmd/theora/console_projects.go`, `docs/core/design/10-cli.md`, `docs/core/design/18-console.md`.
   - deps: 없음.

   brief — 왜: 프로젝트마다 다른 Goal 접두가 있어야 전체 보기와 CLI·Telegram에서 같은 번호를 구분할 수 있고, 아직 교체되지 않은 프로세스가 저장된 접두를 지우면 안 된다. 무엇을: 등록 목록 항목에 자동으로 정해 저장하는 접두와 콘솔 수정 경로, 출처의 `prefix`를 두고, 목록을 지금 판본이 풀 수 없는 최상위 배열로 쓴다. 어떻게: 기존 목록 읽기·잠금 쓰기에 두 모양 읽기와 배열 쓰기를 넣고 `projectRename` 모양의 함수를 `/project/rename` 옆 경로로 연결한다.

2. **`prefix-numbers` — CLI·Telegram의 Goal 번호를 접두로 쓰고 받는다** (약 250줄) — 2.2절의 접두를 알 수 없는 경우, 2.4절, 3절, 6절의 목록 읽기 실패, 7절의 §10.1(46·48행)·§10.4·§10.5·§10.7·§19.4·§19.7, DESIGN §3. 부족한 것: 1-1(작업 이력 Goal 필터 라벨 `console_project_data.go:239`), 1-5, 1-6. 완료 조건 테스트: 새 `prefix_numbers_contract_test.go`의 하위 사례이며, 모두 `HOME`·`USERPROFILE`을 임시로 두고 대상 프로젝트를 접두 `IT`로, 다른 프로젝트 `other`를 접두 `OT`로 목록에 등록한다(아래 읽기 실패·파일 없음 사례는 그 목록 대신 해당 파일 상태를 둔다).
   - `TestNumberArguments`에 `PrefixArguments`를 더한다.
     - `status IT-5`·`status it-5`의 출력이 `status g`와 같다.
     - `status G-5`는 exit 2이고 stderr에 `IT-<n>` 형식 안내가 있다.
     - `status OT-5`는 exit 2이고 stderr에 `other`가 있으며 stdout이 비어 있다.
     - `goal close OT-5 why`는 exit 2이고 그 Goal의 Task 상태가 그대로다.
     - `status IT-99`는 exit 2이고 `unknown goal IT-99`다.
     - slug `it-5`가 있으면 slug가 우선한다.
     - 목록 파일을 `invalid`로 둔 홈에서 `status G-5`·`status IT-5`는 exit 1이고 stderr에 `접두를 확인하지 못했다`가 있으며 stdout이 비어 있다. `goal close G-5 why`도 exit 1이고 그 Goal의 Task 상태가 그대로다. 같은 홈에서 `status g`는 exit 0이다.
     - 목록 파일이 없는 홈에서 `status G-5`의 출력이 `status g`와 같다.
   - 같은 테스트에 `PrefixOutputs`를 더한다.
     - `status` 표 NO 칸이 `IT-5`다.
     - 계약 0 경로 `goal stop`(또는 비교 Goal)의 출력이 `IT-5 <goal> stopped`다.
     - `retro attempts`의 NO가 `IT-5/T-<n>`이다.
     - 목록에 없는 프로젝트와 목록 파일이 `invalid`인 홈에서는 `status` 표 NO 칸이 `G-5`이고 exit 0이다.
   - `TestTelegramNotices`에 `TelegramGoalPrefix`를 더한다. done Goal이 있는 등록 프로젝트에서 `telegramCandidates`의 완료 알림이 `✅ IT-5 | <제목> 완료 (1 Tasks)`이고, 미등록 프로젝트는 `✅ G-5 | …`다.
   - `/api/project-done`의 `goal_options` 라벨이 `IT-5 | <제목>`인 사례를 `console_project_data_contract_test.go`에 표 한 줄로 더한다.
   - TESTS.md `NumberArguments` 문장에 접두 인자·다른 프로젝트 거부·목록 읽기 실패의 exit 1을 더한다.
   - 변경 허용 경로: `cmd/theora/seq.go`, `cmd/theora/output.go`, `cmd/theora/goal_stop.go`, `cmd/theora/goal_issue.go`, `cmd/theora/tasks.go`, `cmd/theora/compare.go`, `cmd/theora/retro.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_status.go`, `cmd/theora/issue_notice.go`, `cmd/theora/console_project_data.go`, `cmd/theora/console_api.go`, `cmd/theora/main.go`, 새 `cmd/theora/prefix_numbers_contract_test.go`, `cmd/theora/contracts_test.go`, `cmd/theora/seq_contract_test.go`, `cmd/theora/console_project_data_contract_test.go`, `docs/core/TESTS.md`, `docs/core/design/10-cli.md`, `docs/core/design/19-notify.md`.
   - touches: `cmd/theora/seq.go`, `cmd/theora/output.go`, `cmd/theora/goal_stop.go`, `cmd/theora/compare.go`, `cmd/theora/retro.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/issue_notice.go`, `cmd/theora/console_project_data.go`, `docs/core/design/10-cli.md`, `docs/core/design/19-notify.md`.
   - deps: `goal-prefix-registry`.

   brief — 왜: 사람이 CLI·Telegram에서 보는 번호와 입력하는 번호가 콘솔과 같은 접두여야 다른 프로젝트 Goal을 잘못 고르지 않고, 접두를 확인하지 못한 번호는 효과를 내면 안 된다. 무엇을: 그 프로젝트 접두로 표기·해석하고 다른 프로젝트 접두는 exit 2로, 목록을 읽지 못한 번호 인자는 exit 1로 거절한다. 어떻게: 목록의 `prefix`와 읽기 오류로 `goalNumbers`를 만들어 `resolveGoalArg`와 각 출력 함수에 넘긴다.

3. **`board-prefix-columns` — 보드 열을 Goal·Task 순으로 하고 접두를 보인다** (약 280줄) — 4절, 7절의 §18.4(88행)·§18.5(97·99·107·114행)·§18.8, DESIGN §3, [UI 표준](../../docs/core/ui-design-standard.md) §5.1·§5.11, [UI/UX 원칙](../../docs/core/uiux-principles.md). 부족한 것: 1-1(콘솔 화면), 1-7, 1-8, 1-10, 1-11. 완료 조건 테스트:
   - `console_board_columns_test.mjs`(`TestConsoleExecution`)의 단언을 새 계약으로 바꾼다.
     - 상태별 머리가 `['Goal','Task','진행','동작']`, 정렬 버튼이 `['goal','task']`다.
     - Goal 머리 기본 `aria-sort`가 ascending이고, 행 순서가 Goal seq 다음 Task seq다.
     - Task 칸에 `T-<n>`과 제목이 함께 있고 `[data-col="id"]` 칸은 없다.
     - 전체 범위 행에 `.row-project`가 없다. Goal 번호 요소의 `data-tip`이 그 행의 프로젝트 이름이다.
     - Goal별 머리는 그대로 `['ID','제목','상태','동작']`이고 ID 머리 기본 `aria-sort`가 ascending이다.
   - 새 `console_route_prefix_test.mjs`(`TestConsoleNavigation`이 자동 실행)는 fixture 프로젝트 A·B에 접두 `AL`·`BE`를 준다(`console_dom_fixture.mjs` 준비 변경). 다음을 단언한다.
     - (a) 상태별 Goal 칸, Goal별 머리, 그래프 외부 노드, Task 상세 머리, Goal 열 필터 라벨의 번호가 각각 `AL-`·`BE-`다.
     - (b) `prefix`가 없는 출처는 `G-`다.
     - (c) A 행 메뉴 `Goal 접두 수정`이 현재 값 `AL`로 대화상자를 연다. 제출하면 `/project/prefix`에 `{name:'Alpha',prefix:'XY'}`가 한 번 간다. 다시 읽은 `/api/projects`가 `XY`를 주면 보드 A 행이 `XY-`다.
     - (d) 400 응답이면 대화상자가 열린 채 서버 이유를 보이고 입력값이 남는다.
     - (e) 프로젝트 개요에 `Goal 접두` 값이 있다.
   - TESTS.md `ConsoleNavigation`에 접두 표시·수정 문장을 더한다.
   - 변경 허용 경로: `cmd/theora/console/table.js`, `cmd/theora/console/views.js.d/14-base.js`, `cmd/theora/console/views.js.d/16-board.js`, `cmd/theora/console/views.js.d/18-graph.js`, `cmd/theora/console/views.js.d/22-quota.js`, `cmd/theora/console/views.js.d/24-projects.js`, `cmd/theora/console/views.js.d/26-usage.js`, `cmd/theora/console/views.js.d/28-overview.js`, `cmd/theora/console/views.js.d/36-compare.js`, `cmd/theora/console/views.js.d/08-assistant-turn.js`, `cmd/theora/console/console.js.d/00-state.js`, `cmd/theora/console/console.js.d/04-execution.js`, `cmd/theora/console/console.js.d/28-board.js`, `cmd/theora/console/console.js.d/30-goal-board.js`, `cmd/theora/console/console.js.d/62-dialogs.js`, `cmd/theora/console/console.css.d/12-tables.css`, `cmd/theora/console_board_columns_test.mjs`, 새 `cmd/theora/console_route_prefix_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `docs/core/TESTS.md`, `docs/core/design/18-console.md`.
   - touches: `cmd/theora/console/table.js`, `cmd/theora/console/views.js.d/14-base.js`, `cmd/theora/console/views.js.d/16-board.js`, `cmd/theora/console/views.js.d/18-graph.js`, `cmd/theora/console/views.js.d/24-projects.js`, `cmd/theora/console/views.js.d/08-assistant-turn.js`, `cmd/theora/console/console.js.d/00-state.js`, `cmd/theora/console/console.js.d/28-board.js`, `cmd/theora/console/console.js.d/30-goal-board.js`, `cmd/theora/console/console.js.d/62-dialogs.js`, `docs/core/design/18-console.md`.
   - deps: `goal-prefix-registry`.

   brief — 왜: 사람은 Goal이 먼저 보이는 보드와 프로젝트마다 다른 Goal 번호를 원했고 행 앞 프로젝트 이름은 빼기로 했다. 무엇을: 상태별 열을 `Goal | Task | 진행 | 동작`으로, 콘솔의 모든 Goal 번호를 출처 접두로, 프로젝트 관리에 접두 수정을 두고, §18.4의 기본 정렬 예를 같이 맞춘다. 어떻게: `setProviderSource`와 같은 출처 함수로 `goalLabel`이 `state.projects`의 `prefix`를 읽고 기존 프로젝트 대화상자를 kind `prefix`로 넓힌다.

4. **`project-board-groups` — 전체 보드를 프로젝트 띠로 묶고 접는다** (약 290줄) — 5절, 7절의 §18.5(묶기 항목·103행), DESIGN §3, [UI 표준](../../docs/core/ui-design-standard.md) §5.2·§5.8, [UI/UX 원칙](../../docs/core/uiux-principles.md). 부족한 것: 1-9. 완료 조건 테스트: 새 `console_route_project_groups_test.mjs`(`TestConsoleNavigation`이 자동 실행)는 fixture A(Alpha)·B(Beta)에 실행 중·대기 행을 둔다. 다음을 단언한다.
   - (a) 전체 범위 상태별에서 토글이 보이고 `aria-pressed=false`이며 `[data-project-group]`가 없다.
   - (b) 토글을 누르면 `aria-pressed=true`이고 띠 순서가 Alpha, Beta다. Alpha 띠 아래 상태 띠의 행은 모두 A 출처다. 띠 개수 글자가 A 행 수와 같다.
   - (c) Alpha 띠를 누르면 A 행과 A 상태 띠가 사라지고 B는 그대로다. `aria-expanded=false`이고 포커스가 Alpha 띠 버튼에 남는다.
   - (d) 같은 storage로 새 컨트롤러를 부팅하면 토글 켬과 Alpha 접힘이 남는다. `boardProjectFolds`가 잘못된 JSON이면 모두 펼침이다.
   - (e) Goal별 보기에서 띠 아래에 그 프로젝트 Goal 띠만 있다. 그 프로젝트의 끝난 Goal 묶음이 띠 안에 있고, Alpha 접힘이 Goal별에도 적용된다.
   - (f) 검색으로 B 행이 없으면 Beta 띠가 숨는다.
   - (g) 프로젝트 필터 A에서는 토글과 띠가 없다. 다시 전체로 오면 띠가 돌아온다.
   - (h) 켬 상태에서 A 대기 띠의 `시작`을 누르면 확인창 목록에 A Task만 있다. 확정하면 A Task만 `scope:task`로 보내고 B 대기 띠 버튼은 busy가 아니다.
   - TESTS.md `ConsoleNavigation`에 프로젝트 묶기 문장을 더한다.
   - 변경 허용 경로: `cmd/theora/console/console.js.d/28-board.js`, `cmd/theora/console/console.js.d/30-goal-board.js`, `cmd/theora/console/console.js.d/04-execution.js`, `cmd/theora/console/console.js.d/10-theme.js`, `cmd/theora/console/console.js.d/68-events.js`, `cmd/theora/console/views.js.d/16-board.js`, `cmd/theora/console/console.css.d/12-tables.css`, 새 `cmd/theora/console_route_project_groups_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `cmd/theora/console_board_columns_test.mjs`, `docs/core/TESTS.md`, `docs/core/design/18-console.md`.
   - touches: `cmd/theora/console/console.js.d/28-board.js`, `cmd/theora/console/console.js.d/30-goal-board.js`, `cmd/theora/console/console.js.d/04-execution.js`, `cmd/theora/console/console.js.d/10-theme.js`, `cmd/theora/console/console.js.d/68-events.js`, `cmd/theora/console/views.js.d/16-board.js`, `docs/core/design/18-console.md`.
   - deps: `board-prefix-columns`.

   brief — 왜: 필터로 좁히지 않고도 전체 보드를 프로젝트 단위로 보고 접을 수 있어야 한다. 무엇을: 전체 범위의 상태별·Goal별 보드에 기억되는 묶기 토글과 접히는 프로젝트 띠를 두고, 묶음 일괄 동작을 그 프로젝트로 좁힌다. 어떻게: 기존 `groupRow`·Goal 띠·`groupPlan`을 프로젝트 키로 넓히고 `boardView`와 같은 localStorage 저장을 쓴다.
