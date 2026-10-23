# Theora 위치 표기를 콘솔 안 링크로 한다 (place-link)

설계자가 답에 `theora://design/41`처럼 Theora 위치를 쓰면 콘솔이 이를 `대화 41` 같은 짧은 링크로 바꿉니다. 이 링크를 누르면 지금 탭에서 새로고침 없이 그 위치로 가고, 바깥 주소는 새 탭에서 열립니다.

## 0. 결과

**처음 요청.** "다른 세션(대화방)으로 가는 링크를 못 만드나봐. 깔끔하게 누르면 방이 바뀌도록 하고 싶어." 첨부 그림에서 설계자는 `http://127.0.0.1:7470/design/41`을 주소만 적었고, 이 글은 링크가 되지 않았다.

**사람이 정한 것**
- 표기 이름은 `theora://`로 한다.
- 자동으로 만드는 링크 이름에는 종류와 번호만 보인다(`대화 41`, `Task esc-stop`, `설정 · Provider 계정`). 제목을 보이고 싶으면 설계자가 `[글](theora://…)`로 쓴다.
- 다른 프로젝트를 가리킬 때만 이름 앞에 프로젝트 이름을 붙인다(`igor-web 대화 3`).
- 대화방뿐 아니라 콘솔의 모든 위치(대화, Task와 실행, Goal, 보드, 작업 이력, 프로젝트, 사용량, 비교, 설정 탭)로 가는 링크는 지금 탭에서 이동한다. 바깥 링크는 새 탭에서 연다.
- 텔레그램은 이번 범위에서 뺀다. 텔레그램에는 `theora://` 글이 지금처럼 그대로 보인다.
- Goal id는 `place-link`로 한다. 처음 등록한 G-354 `theora-link`는 `theora-` 예약 접두 때문에 시작할 수 없어서 "replaced by place-link"로 닫았다. 설계 내용은 그 판본(리뷰 r3 PASS)과 같다.

**결과(관찰 가능한 상태)**
- 설계자는 `theora://` 뒤에 콘솔 경로를 쓴다. 다른 프로젝트의 위치는 `?project=<프로젝트 이름>`을 붙인다. 이 이름은 `theora project list`와 콘솔 대화 목록에 보이는 프로젝트 이름이다.
- 콘솔에서 Markdown을 그리는 모든 곳에 같은 규칙이 적용된다. 대상은 설계 대화 답, 오른쪽 초안, Goal 요약·설계, Task spec·brief, 로그 본문이다. 한 글 안의 문단·제목·목록·인용·표 머리·표 칸·굵은 글 어디에 있든 똑같다. 이곳의 `theora://<경로>` 글은 §2 표의 짧은 이름을 단 링크가 되고, `[글](theora://<경로>)`는 그 글을 이름으로 단 링크가 된다.
- 링크를 왼쪽 버튼으로 누르면 페이지를 다시 불러오지 않고 주소와 화면만 그 위치로 바뀐다. 대화 링크라면 대화 칸에 그 방의 내용이 보이고 목록 강조가 그 방으로 바뀐다. 콘솔을 어느 호스트·포트로 열었든 똑같이 동작한다.
- 프로젝트에 속한 위치(대화 번호, Task, Goal, Task 보드, 작업 이력)는 프로젝트를 적지 않으면 그 글이 속한 프로젝트의 위치로 간다. 콘솔 시작 프로젝트와 다른 프로젝트의 대화·Task·로그에 쓴 `theora://design/3`은 그 다른 프로젝트의 대화 3을 열고, `theora://tasks`는 그 프로젝트 범위의 Task 보드를 연다. 새 대화·프로젝트·사용량·비교·설정은 프로젝트를 받지 않는 콘솔 화면이라 그 화면을 그대로 연다.
- `?project=<이름>`이 글이 속한 프로젝트와 다른 프로젝트를 가리키면, 링크 이름 앞에 콘솔 프로젝트 목록의 그 프로젝트 이름이 붙는다(`igor-web 대화 3`). 내부 출처 id(경로 해시)는 화면에 보이지 않는다.
- §2 규칙에 맞지 않는 표기는 링크가 되지 않고 글로 남는다. 여기에는 모르는 경로, 잘못된 번호, 허용하지 않는 쿼리, 프로젝트 목록에 없는 이름이 들어간다. 코드 칸·코드 블록 안의 표기도 링크가 되지 않는다.
- `http(s)://` 링크는 `target="_blank"`로 새 탭에서 열린다. 상대 주소 링크는 지금처럼 지금 탭에서 열린다.
- 설계자 규칙에 이 표기법이 들어가 있어서, 설계자는 Theora 위치를 콘솔 http 주소나 포트로 쓰지 않고 `theora://`로 쓴다.

**확인**
- 리뷰 전 필수 (구현자, attempt worktree, 엔진이 후보 revision에 묶어 기록하는 gate 결과가 증거): Task `place-link`의 완료 조건 테스트가 들어간 다음 두 명령이 exit 0이어야 한다. 설계자가 이 판본을 쓰기 전에 현재 checkout(`main...origin/main`)에서 두 명령을 직접 실행했고 모두 exit 0이었다(`ok …/cmd/theora 43.740s`, `ok …/core/agent 0.026s`).
  - `go test ./cmd/theora -run "^(TestConsoleNavigation|TestConsoleQuota)$" -count=1`
  - `go test ./core/agent -run "^TestRoleFiles$" -count=1`
- 착륙 뒤 운영 관찰 (운영자, 실제 콘솔의 PC 폭과 휴대폰 폭, [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md) 화면 검수): 설계 대화에서 설계자에게 다른 대화·다른 프로젝트 대화·Task·보드·설정 위치를 물어 링크가 붙은 답을 받는다. 링크를 누르면 새로고침 없이 방·화면이 바뀌고, 다른 프로젝트 링크 앞에 그 프로젝트 이름이 보이고, 쓰던 입력이 남고, 바깥 링크는 새 탭에서 열리는지 본다. 링크 모양은 [UI 디자인 표준](../core/ui-design-standard.md)의 글자 링크(`--accent-text`)와 같아야 한다. 증거는 `.theora/evidence/place-link/`에 둔 화면 사진이다.

## 1. 부족한 것

1-1. **콘솔 Markdown이 `theora://`를 모른다.** `cmd/theora/console/views.js.d/02-markdown.js:13`의 인라인 패턴은 코드, 굵게, `[글](주소)` 세 가지뿐이라 주소만 쓴 글은 링크가 되지 않는다. 같은 파일 :16은 http(s)가 아닌 scheme을 모두 거부하므로 `[글](theora://…)`는 글만 남는다.

1-2. **바깥 링크가 콘솔 탭을 바꾼다.** `02-markdown.js:18`은 `target` 없이 `<a href rel="noopener noreferrer">`를 만든다. `cmd/theora/console/console.js.d/68-events.js:19-21`은 같은 origin 링크만 가로채므로, 바깥 주소는 브라우저 기본 동작대로 지금 탭에서 열린다. 지금 동작은 `cmd/theora/console_usage_panel_test.mjs:200`이 정확한 markup으로 단언한다.

1-3. **Markdown 변환에 글의 출처가 없다.** `md(text,scope)`(`02-markdown.js:1`)는 프로젝트를 받지 않는다. 그런데 `?source=` 없는 `/design/<n>`은 콘솔 시작 프로젝트로 열린다(`console.js.d/08-route-apply.js:5`의 `state.source||currentProject()`). 그래서 다른 프로젝트 대화에 쓴 `theora://design/3`이 엉뚱한 방을 연다.
  - 바깥 호출 자리와 각 자리가 가진 출처:
    - `design.js.d/00-templates.js:130`: 설계 답. 대화의 `source`를 가지고 있다.
    - `00-templates.js:141`: 초안. `draftPanel(drafts,tab,current)`(:137)에는 출처가 없다. 호출은 `design.js.d/16-contents.js:13`이고, 이 자리는 `chatSource`를 가지고 있다.
    - `views.js.d/28-overview.js:4`: Goal 요약·설계. `g.project`를 가지고 있다.
    - `28-overview.js:19`: Task spec. `t.project`를 가지고 있다.
    - `28-overview.js:15`: Task brief(왜·무엇을·어떻게). `md()`가 아니라 `mdInline()`을 직접 부른다. `t.project`를 가지고 있다.
    - `console.js.d/52-log.js:243`: 로그 본문. 로그 키는 Task 키이고, `taskParts(key)[0]`이 그 출처다(`console.js.d/02-route.js:48,50`).
  - `md()` 안의 변환도 모두 글 단위 문맥 없이 `mdInline`을 부른다: 목록 항목(`02-markdown.js:29`), 표 머리(:50, `md()`의 :5가 `mdTable`을 부름), 제목(:66), 인용(:69가 `mdBlocks`를 다시 부름), 표 칸(:73), 문단(:82), 굵은 글·링크 글의 재귀(:15, :18). 그래서 바깥 호출에만 출처를 넘기면 표 머리 같은 내부 변환은 여전히 시작 프로젝트로 판정한다.

1-4. **라우팅용 출처 값은 프로젝트 이름이 아니다.** 콘솔의 출처 id는 정규화 경로의 SHA-256이고 이름은 따로 둔다(`cmd/theora/console_projects.go:57-59`). 서버는 이 id로만 대상을 찾는다(:102-108). 그래서 콘솔 주소의 `source` 값을 그대로 이름에 쓰면 64자리 해시가 보인다. 설계자도 이 id를 알 방법이 없다. 반면 이름은 다음과 같이 쓸 수 있다.
  - `theora project list`가 이름을 출력한다(`cmd/theora/project_registry.go:276`).
  - 레지스트리는 이름을 대소문자 구분 없이 유일하게 지킨다(`cmd/theora/project.go:92-95`).
  - 콘솔 views 모듈은 프로젝트 목록 `{id,name,current}`를 `projectSource()`로 읽을 수 있다(`views.js.d/14-base.js:72-73`, `console.js.d/00-state.js:9`). id로 이름을 찾는 기존 예가 있다(`14-base.js:82`).

1-5. **보드·작업 이력은 주소의 `project`로만 범위를 정한다.** `08-route-apply.js:38`은 주소에 `project`가 없으면 `state.project`를 `''`(전체 프로젝트)로 두고, `02-route.js:56-62`의 `boardAddress`도 프로젝트를 보충하지 않는다. 그래서 `theora://tasks`를 `/tasks`로 만들면 글이 속한 프로젝트가 아니라 전체 프로젝트 보드가 열린다.

1-6. **설정 탭 이름이 함수 안 지역 상수다.** `views.js.d/44-settings.js:2`의 `menus`는 `settings()` 안에만 있어서, 링크 이름(`설정 · Provider 계정`)을 만들 때 같은 이름을 쓸 수 없다.

1-7. **설계자 규칙에 위치 표기가 없고, 본문 계약에는 자리가 없다.** `roles/designer/agent.md:11`은 그림 블록 규칙만 둔다. 다른 대화를 가리키는 방법은 어디에도 없어서, 첨부 그림처럼 포트를 짐작한 절대 주소를 썼다. 그런데 `agent.md`+`theora.md` 합계는 20000자 상한(`core/agent/contract_role_files_test.go:219`)인데, 지금 PowerShell `Length`로 17810+2132=19942자라 문단 하나도 들어가지 않는다. 반면 `roles/designer/tools.md`(3876자)는 이 합계에 들지 않으며, designer 문구 검사는 세 파일을 이은 글에 대해 한다(:223). 이 파일은 reply 사용법(:13)을 담고 있다.

1-8. **DESIGN이 새 규칙을 담고 있지 않다.** `docs/core/design/18-console.md:158`(§18.6 Markdown과 입력)은 "링크는 HTTP·HTTPS·안전한 상대 URL만 받는다"와 `md(text, scope)`까지만 적고 있다. `docs/core/design/20-design-chat.md:213`(§20.9)은 설계자에게 그림 규칙만 지시한다고 적는다. `docs/core/TESTS.md:275`의 ConsoleNavigation 계약 문장에도 이 표기 변환이 없다.

**재사용할 기존 동작 (관찰)**
- 같은 origin 화면 링크를 누르면 `pushState`로 이동한다(`68-events.js:18-23`, DESIGN §18.4). 이 이동은 `consolePath()`(`08-route-apply.js:108`)가 등록된 화면 `paths`로 판정한다. `/design…`, `/task/…`, `/tasks`, `/done`, `/projects`는 쿼리가 있어도 가로챈다(`68-events.js:21`).
- Goal 링크는 `<a href="/projects" data-source data-design-goal>` 형태다(`00-templates.js:3`). 누르면 `state.projectDetail`을 `data-source`로 두고 프로젝트 패널의 Goal 목록을 열어 그 Goal로 스크롤한다(`68-events.js:22-23`). `console_route_design_link_test.mjs`가 이 동작을 검사한다.
- 화면별 주소 형식은 `08-route-apply.js:2-24`에 있다: `/design/<n>`, `/task/<goal>/<task>`, `/compare/report/<id>`(`[a-z0-9-]{1,24}`), `/settings/<탭 7개>`, `/usage`, `/projects`, `/tasks`, `/done`. `/tasks?project=<id>`·`/done?project=<id>`는 그 프로젝트 범위로 연다(:37-38).
- `navigationBrowser`(`browser_contract_test.go:42-43`)는 준비 디렉터리의 `console_route_*_test.mjs`를 이름순으로 모두 돌린다. 시나리오 파일 하나를 더해도 Go 목록은 바꾸지 않는다.
- 실제 `console.js`·`design.js`로 시작 프로젝트가 아닌 출처의 대화를 그리는 시나리오가 이미 있다. `console_route_design_source_test.mjs:36-37,62-64`는 실제 design.js를 `boot(...,D)`에 넣고 `/api/design/1?project=B`를 준비한다. fixture의 기본 `D`는 Goal 링크만 그리는 대체 구현이라(`console_dom_fixture.mjs:225`) 이 시나리오처럼 실제 design.js를 넣어야 한다.
- fixture 프로젝트는 id와 이름이 다르다: `A`/`Alpha`(시작 프로젝트), `B`/`Beta`(`console_dom_fixture.mjs:136`).
- Task 로그 시나리오(`console_route_log_test.mjs:9-21,54`)는 `/api/log/g/t`의 `format:'markdown'` 본문을 실제 `paintEventBody`로 그린다.
- 다른 https 링크 검사(`console_route_detail_test.mjs:36`, `console_route_inbox_test.mjs:54`)는 `getAttribute('href'|'rel')`로만 보므로 `target`이 더해져도 그대로 통과한다. 표 머리 상대 링크의 정확한 markup 검사(`console_table_views_test.mjs:234`)는 상대 주소라 바뀌지 않는다.
- 설계자 규칙의 문구 검사는 `core/agent/contract_role_files_test.go:107-129`의 designer 목록이 한다.

## 2. 표기와 변환 규칙

`theora://` 뒤에는 콘솔 경로(앞 `/` 없이)와 선택 쿼리를 쓴다. 받는 형식은 아래 표가 전부다. 다음 중 하나라도 해당하면 링크로 바꾸지 않고 원래 글을 그대로 둔다.
- 표에 없는 경로
- 형식이 틀린 번호·id
- 표에 없는 쿼리 키
- 프로젝트 목록에 없는 `project` 이름

| `theora://` 뒤 | 받는 쿼리 | 만드는 href | 짧은 이름 |
| --- | --- | --- | --- |
| `design` | 없음 | `/design` | 대화 |
| `design/<n>` (n은 1 이상의 정수) | `project` | `/design/<n>?source=<id>` | 대화 <n> |
| `task/<goal>/<task>` | `project`, `run`(1 이상의 정수) | `/task/<goal>/<task>?source=<id>[&run=<n>]` | Task <task> (run이 있으면 `Task <task> · 실행 <n>`) |
| `goal/<goal>` | `project` | `/projects` + `data-design-goal=<goal>` + `data-source=<id>` | Goal <goal> |
| `tasks` | `project` | `/tasks?project=<id>` | Task 보드 |
| `done` | `project` | `/done?project=<id>` | 작업 이력 |
| `projects` | 없음 | `/projects` | 프로젝트 |
| `usage` | 없음 | `/usage` | 사용량 |
| `compare` | 없음 | `/compare` | 비교 |
| `compare/report/<id>` (`[a-z0-9-]{1,24}`) | 없음 | `/compare/report/<id>` | 비교 <id> |
| `settings` | 없음 | `/settings` | 설정 |
| `settings/<탭>` (설정 메뉴의 7개 키) | 없음 | `/settings/<탭>` | 설정 · <설정 메뉴의 탭 이름> |

- goal·task id는 Goal 카드 id 규칙과 같은 소문자 slug(`[a-z0-9][a-z0-9-]{0,39}`)만 받는다.
- **글이 속한 프로젝트 id**는 변환에 넘어온 프로젝트 인자(§3)다. 비어 있으면 프로젝트 목록의 `current` 항목 id를 쓴다. 그것도 없으면 빈 값이다. 이 기본값은 링크를 만드는 한 함수에서만 정한다.
- **대상 프로젝트 id `<id>`**는 `project` 쿼리를 받는 행(대화 번호·Task·Goal·Task 보드·작업 이력)에서 다음과 같이 정한다.
  - `project` 쿼리가 있으면 percent-encoding을 푼 값과 이름이 같은 항목을 `projectSource()` 목록에서 목록 순서대로 찾는다. 대소문자는 구분하지 않는다. 찾은 첫 항목의 id가 대상이다.
  - 값이 비었거나, 풀기에 실패하거나, 일치하는 이름이 없으면 형식 오류로 보고 글로 남긴다.
  - `project`가 없으면 글이 속한 프로젝트 id가 대상이다. 그 값이 비면(프로젝트 목록이 비어 있을 때) `source`·`project` 쿼리를 붙이지 않는다.
- href에는 대상 id를 `encodeURIComponent`로 넣는다. 콘솔 주소에서 대화·Task는 `source`, 보드·작업 이력은 `project` 키를 쓴다. 그래서 보드·작업 이력도 글이 속한 프로젝트 범위로 열린다. 이름과 속성에는 escape해서 넣는다. 그래서 따옴표나 태그 모양 글자가 속성이나 새 요소가 되지 않는다.
- **이름 앞 프로젝트**: 대상 id가 글이 속한 프로젝트 id와 다르면 짧은 이름 앞에 목록에 있는 대상 프로젝트의 `name`과 공백을 붙인다(`Alpha 대화 2`, `Beta Task 보드`). 같으면 붙이지 않는다. 출처 id는 이름에 쓰지 않는다.
- 주소만 쓴 표기는 `theora://` 뒤로 `[A-Za-z0-9/?=&%._~-]`가 이어지는 부분을 하나로 읽는다. 끝의 `.`과 `,`는 표기에 넣지 않고 글로 남긴다. 그래서 `theora://design/41로`, `theora://design/41.`도 `41`까지만 링크가 된다. 이름에 이 밖의 글자(한글·공백 등)가 있으면 percent-encoding으로 쓴다. 변환은 escape된 글 위에서 일어나므로 `&amp;`는 `&`로 읽는다.
- `[글](theora://…)`는 같은 표로 href를 만들고 이름은 적은 글이다. 규칙에 맞지 않으면 지금의 안전하지 않은 링크처럼 글만 남긴다.
- 코드 안의 표기는 링크가 되지 않는다. 코드 칸은 인라인 패턴에서 먼저 소비되고, 코드 블록은 인라인 변환을 거치지 않기 때문이다(`02-markdown.js:13-14,59-63`).
- 설정 탭 이름은 `44-settings.js`의 메뉴 목록을 모듈 상수로 내보내 설정 화면과 링크 이름이 같은 목록을 쓴다. 그래서 링크 이름은 `설정 · Provider 계정`, `설정 · Role·모델`처럼 메뉴와 같다.

## 3. 글이 속한 프로젝트를 끝까지 넘긴다

`md(text, scope='', project='')`로 세 번째 인자를 더한다. 이 값은 §2의 대상 프로젝트 기본값과 이름 앞 프로젝트를 판정하는 데만 쓴다. 표 id와 스크롤에 쓰는 `scope` 규칙은 바꾸지 않는다.

**한 글 안에서는 출처가 하나다.** `md()`가 받은 프로젝트는 그 글을 그리는 모든 내부 변환이 그대로 이어받는다. `mdInline`, `mdBlocks`, `mdList`, `mdTable`은 프로젝트 인자를 받아 자기가 부르는 변환에 그대로 넘긴다. 이어받는 자리는 다음과 같다.
- 문단·제목·목록 항목(하위 목록 포함)·표 칸·표 머리
- 인용 안의 `mdBlocks` 재귀
- 굵은 글과 `[글](…)` 링크 글의 `mdInline` 재귀

내부 변환은 프로젝트를 새로 정하지 않는다. 기본값(§2의 `current`)은 링크를 만드는 한 함수에서만 적용한다. 그래서 같은 답의 본문 링크와 표 머리 링크는 언제나 같은 프로젝트로 간다.

**바깥 호출 자리**는 각자 가진 출처를 넘긴다.

| 자리 | 넘길 프로젝트 |
| --- | --- |
| 설계 답 `00-templates.js:130` | 그 대화의 `source` |
| 초안 `00-templates.js:141` | `draftPanel`(:137)에 출처 인자를 더하고, `16-contents.js:13`이 `chatSource`를 넘긴다 |
| Goal 요약·설계 `28-overview.js:4` | `g.project` |
| Task brief `28-overview.js:15` (`mdInline` 직접 호출) | `t.project` |
| Task spec `28-overview.js:19` | `t.project` |
| 로그 본문 `52-log.js:243` | `taskParts(logData.key)[0]` |

이 표가 지금 콘솔의 Markdown 호출 전부다(`md(`·`mdInline(` 검색 결과). 프로젝트 인자 없이 부르는 바깥 호출은 시작 프로젝트의 글로 본다. 그 글의 표·목록·인용 안에서도 같은 기본값이 이어진다.

## 4. 이동과 바깥 링크

- 만든 링크는 일반 `<a href>`이고 `target`이 없다. 그래서 기존 클릭 가로채기(`68-events.js:18-23`)가 그대로 처리한다.
  - 왼쪽 버튼이면 `navigate()`로 `pushState` 이동한다.
  - 수정키·가운데 버튼이면 브라우저에 맡긴다.
  - §2 표의 href는 모두 `consolePath()`가 받는 경로이고, 가로채기 조건을 통과하는 쿼리만 쓴다. 쿼리를 다는 경로는 `/design/<n>`, `/task/…`, `/tasks`, `/done`뿐이다. 따라서 클릭 처리 코드는 바꾸지 않는다.
- Goal 링크는 기존 Goal 링크와 같은 속성을 쓴다. 누르면 그 출처의 프로젝트 패널 Goal 목록이 열리고 그 Goal로 스크롤된다.
- 보드·작업 이력 링크는 기존 `/tasks?project=<id>` 주소 처리로 그 프로젝트 범위를 연다(`08-route-apply.js:37-38`).
- 대화 링크로 방을 옮기면 기존 설계 화면 전환(§20.9)이 처리한다. 대상 대화를 읽어 그리고 목록 강조를 갱신하며, 대화별 작성값은 남는다([UI/UX 원칙](../core/uiux-principles.md) "다른 화면으로 이동한 뒤에도 쓰던 글과 커서 위치가 남습니다").
- `http://`와 `https://`로 시작하는 Markdown 링크에는 `target="_blank"`를 더하고 `rel="noopener noreferrer"`는 유지한다. `target`이 있으므로 클릭 가로채기가 건드리지 않고 새 탭에서 열린다. 상대 주소 링크에는 `target`을 붙이지 않는다.
- 링크 모양은 기존 Markdown 링크와 같다([UI 디자인 표준](../core/ui-design-standard.md) `--accent-text` 글자 링크). 새 스타일은 더하지 않는다.

## 5. 설계자 규칙

`roles/designer/tools.md`의 reply 사용법 문단(:13) 다음에 한 문단을 둔다(영어, 계약 문체). `agent.md`+`theora.md`는 상한까지 58자만 남아 있어(§1-7) 그쪽에는 넣지 않는다. `tools.md`는 reply 글의 쓰는 법을 담는 자리이고 모든 대상 프로젝트의 설계자에게 붙는다.

> In reply text, to point to a place in Theora, write `theora://` followed by the console path, such as `theora://design/41`, `theora://task/<goal>/<task>`, `theora://goal/<goal>`, `theora://tasks` or `theora://settings/accounts`; for another project's place add `?project=<name>` with its name from `theora project list`, percent-encoding characters other than letters, digits and `-._~`, and use `[text](theora://…)` to choose the link text. The console turns it into a short link that moves within the current tab, so never write a console http address or port.

DESIGN에는 다음 두 자리를 그 자리에서 고쳐 쓴다.
- §20.9(`20-design-chat.md:213` 문단): 설계자가 이 표기를 쓰도록 지시받는다는 현재 규칙을 한 문장으로 더한다.
- §18.6(`18-console.md:158`): Markdown 링크 규칙을 §2·§3·§4 내용으로 고친다. 여기에는 프로젝트 이름으로 출처 id를 찾는 규칙, `md(text, scope, project)`의 글 프로젝트 인자와 그것을 한 글의 모든 내부 변환이 이어받는다는 규칙, 보드·작업 이력의 프로젝트 범위가 들어간다.

## 6. 하지 않는 것

6-1. 텔레그램 변환. 텔레그램 답에는 `theora://` 글이 그대로 보인다.
6-2. 링크 이름에 대화·Task 제목을 넣는 일. 제목이 필요하면 설계자가 `[글](theora://…)`로 쓴다.
6-3. 주소만 쓴 `http(s)://` 글을 자동으로 링크로 바꾸는 일. 콘솔 절대 주소(`http://127.0.0.1:7470/…`)를 콘솔 안 이동으로 바꾸는 일.
6-4. 대상의 존재 확인. 프로젝트 이름은 목록에서 찾지만, 대화·Task·Goal 번호는 형식만 맞으면 링크가 된다. 없는 대상으로 가면 기존 화면의 없음·오류 표시를 따른다.
6-5. 출처 id(`source=<해시>`)를 `theora://` 표기에서 직접 받는 일. 설계자가 알 수 없는 값이고 이름으로 대신한다.
6-6. 클릭 가로채기 규칙(`68-events.js:18-25`)과 화면 등록(`onScreen`)의 변경. Goal 전용 콘솔 주소 신설.
6-7. 다른 역할(구현자·리뷰어·Maestro) 규칙에 표기법을 넣는 일.
6-8. 전체 프로젝트 범위의 보드·작업 이력으로 가는 표기. `theora://tasks`·`theora://done`은 언제나 한 프로젝트 범위(글의 프로젝트 또는 `?project=`)로 연다.
6-9. 새 대화·사용량·비교·설정·프로젝트 화면에 프로젝트를 정해 여는 일. 이 화면들은 `project`를 받지 않고 지금 콘솔 동작대로 연다.
6-10. `agent.md` 문장을 줄여 자리를 만드는 일. 표기 문단은 `tools.md`에 둔다.
6-11. Goal 등록 때 `theora-` 예약 접두 id를 거부하는 검사. 사용자가 이번에는 하지 않기로 했다. 닫힌 G-354의 설계 파일 `docs/design/theora-link.md`도 그 Goal의 기록으로 그대로 둔다.

## 7. Task

1. **`place-link` — Theora 위치 표기를 콘솔 안 링크로 바꾼다** (약 330줄) — §2, §3, §4, §5. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6, 1-7, 1-8. 완료 조건 테스트: (a) `TestConsoleNavigation`이 새 시나리오 `cmd/theora/console_route_theora_link_test.mjs`를 돌린다. 이 파일은 `navigationBrowser`의 이름 패턴으로 잡히므로 Go 목록은 바꾸지 않는다. 시나리오는 `console_route_design_source_test.mjs`처럼 실제 `console.js`와 실제 `design.js`(`boot(...,D)`)로 부팅한다. 시작 프로젝트는 fixture의 A(`Alpha`)이고, 아래 출처 검사는 모두 시작 프로젝트가 아닌 B(`Beta`)의 글로 한다. 그래서 §3의 바깥 호출 자리나 내부 변환 중 하나라도 프로젝트를 넘기지 않으면 href가 `source=A`·`project=A`가 되어 실패한다. 단언하는 동작은 다음과 같다.
   - ① 실제 대화 렌더링: `/design/1?source=B`를 연다. `/api/design/1?project=B` 답에 다음을 담는다.
     - 문단에 `theora://design/3`, `theora://design/2?project=alpha`, `theora://design/3?project=Beta`, `theora://design/2?project=Gamma`, `theora://tasks`, `theora://done`.
     - 제목·목록 항목·하위 목록 항목·인용·굵은 글(`**theora://design/3**`)·표 머리·표 칸에 각각 `theora://design/3`.
     같은 대화의 초안 `design`에는 `theora://design/3`을 담는다. 대화 칸에는 다음이 보인다.
     - 문단, 제목, 목록, 하위 목록, 인용, 굵은 글, 표 머리, 표 칸의 `theora://design/3`이 모두 href `/design/3?source=B`, 글 `대화 3`인 링크.
     - href `/design/2?source=A`, 글 `Alpha 대화 2`인 링크. 이름은 id `A`가 아닌 목록 이름이고, 소문자 `alpha`도 찾는다.
     - `?project=Beta`는 같은 프로젝트라 앞 이름이 없는 `대화 3`.
     - `Gamma`는 `<a>` 없이 글로 남는다.
     - `theora://tasks`는 href `/tasks?project=B`, 글 `Task 보드`. `theora://done`은 href `/done?project=B`, 글 `작업 이력`.
     - 오른쪽 초안 칸에도 href `/design/3?source=B`, 글 `대화 3`인 링크가 있다.
   - ② 대화 이동: 대화 칸 문단의 `대화 3` 링크를 왼쪽 버튼으로 누르면 다음이 된다.
     - 기본 동작이 막히고 페이지를 다시 부팅하지 않는다.
     - `location.pathname`은 `/design/3`, `source`는 `B`다.
     - `/api/design/3?project=B` 요청이 나간다.
     - 대화 칸에 B 대화 3 답의 고유 글이 보인다.
     - 목록의 `.design-chat.active`가 href `/design/3?source=B`인 행이다.
     - 같은 방식으로 `Alpha 대화 2`를 누르면 `source`가 A인 `/design/2`로 가고, A 대화 2의 고유 글과 그 행의 강조를 보인다.
     - B 대화로 돌아가 `Task 보드` 링크를 누르면 기본 동작이 막히고 `location.pathname`은 `/tasks`, `project` 쿼리는 `B`, 화면은 `tasks`다.
   - ③ Task spec·brief·로그: B 출처 Task 상세 `/task/g/t?source=B`를 연다. spec, brief의 `why`, `format:'markdown'` 로그 본문 각각에 담은 `theora://design/3`이 href `/design/3?source=B` 링크로 그려진다.
   - ④ Goal 개요: `V.goalOverview`에 `project:'B'`인 Goal을 넘긴다. 요약의 `theora://design/3`은 href `/design/3?source=B`가 된다. `theora://goal/g`는 글 `Goal g`, `data-source="B"`, `data-design-goal="g"`인 링크가 된다. 이 링크를 누르면 `/projects`로 가고 `state.projectDetail`이 B가 된다.
   - ⑤ 변환 규칙(`V.md`, 프로젝트 인자 없는 시작 프로젝트 문맥):
     - `theora://task/g/t?run=2`는 `Task t · 실행 2`가 되고, 누르면 `/task/g/t`로 가며 run=2가 남는다.
     - `theora://settings/accounts`는 `설정 · Provider 계정`이 되고, 누르면 설정 화면의 accounts 탭이 된다.
     - `theora://design/3?project=Beta`는 `Beta 대화 3`이다.
     - `theora://tasks`는 href `/tasks?project=A`, 글 `Task 보드`다. `theora://tasks?project=Beta`는 href `/tasks?project=B`, 글 `Beta Task 보드`다.
     - 표 머리의 `theora://design/2`는 href `/design/2?source=A`다.
     - `[내 글](theora://design/2)`의 링크 글은 `내 글`이다.
   - ⑥ 바깥 링크: `[x](https://example.invalid)`에는 `target="_blank"`와 `rel="noopener noreferrer"`가 있다. 누르면 기본 동작이 막히지 않으며 `location.href`도 그대로다.
   - ⑦ 글로 남는 표기: 다음은 `<a>`를 만들지 않고 글을 남긴다.
     - `theora://nope`, `theora://design/0`, `theora://task/g`, `theora://settings/x`
     - `theora://design/2?foo=1`, `theora://design/2?source=A`, `theora://design/2?project=`, `theora://usage?project=Beta`
     - `[x](theora://nope)`
     - 코드 칸 안의 `theora://design/2`, 코드 블록 안의 표기
   - ⑧ 끝 문장부호: `theora://design/2.`과 `theora://design/2로`는 `2`까지만 링크가 되고 `.`과 `로`는 글로 남는다.
   - ⑨ escape: `theora://design/2?project=%22%3E%3Cimg%20src%3Dx%3E`는 요소나 속성을 만들지 않는다.
   (b) `TestConsoleQuota`의 `console_usage_panel_test.mjs:200` 표 줄을 바꾼다. http·https는 `target="_blank" rel="noopener noreferrer"`가 붙은 링크이고, 상대 주소(`/doc`, `./doc`, `../doc`, `doc.md`)는 지금처럼 target 없는 링크임을 단언한다. (c) `TestRoleFiles`의 designer 목록에 두 줄을 더한다. 하나는 ``to point to a place in Theora, write `theora://` followed by the console path``이고, 다른 하나는 ``add `?project=<name>` with its name from `theora project list` ``다. 이 문단은 `roles/designer/tools.md`에 두므로 `agent.md`+`theora.md` 20000자 검사(`contract_role_files_test.go:219`)는 그대로 통과해야 한다. 실행 명령은 `go test ./cmd/theora -run "^(TestConsoleNavigation|TestConsoleQuota)$" -count=1`과 `go test ./core/agent -run "^TestRoleFiles$" -count=1`이다. 변경 허용 경로: cmd/theora/console/views.js.d/02-markdown.js, cmd/theora/console/views.js.d/44-settings.js, cmd/theora/console/views.js.d/28-overview.js, cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/design.js.d/16-contents.js, cmd/theora/console/console.js.d/52-log.js, cmd/theora/console_route_theora_link_test.mjs, cmd/theora/console_dom_fixture.mjs, cmd/theora/console_usage_panel_test.mjs, roles/designer/tools.md, core/agent/contract_role_files_test.go, docs/core/design/18-console.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md. touches: cmd/theora/console/views.js.d/02-markdown.js, cmd/theora/console/views.js.d/44-settings.js, cmd/theora/console/views.js.d/28-overview.js, cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/design.js.d/16-contents.js, cmd/theora/console/console.js.d/52-log.js, roles/designer/tools.md, docs/core/design/18-console.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md. deps: 없음.

brief — 왜: 설계자가 다른 대화를 가리킬 때 포트를 짐작한 http 주소를 쓰고 그 글이 링크가 되지 않아, 사람이 누르는 것만으로 방을 옮길 수 없다. 무엇을: `theora://` 표기를 종류·번호 이름의 콘솔 안 링크로 바꾼다. 프로젝트에 속한 위치는 글의 프로젝트(또는 이름으로 적은 프로젝트)로 가고 다른 프로젝트는 이름으로 보이며, 바깥 링크는 새 탭에서 열고, 설계자 tools 규칙에 표기법을 넣는다. 어떻게: `md()`의 인라인 변환에 §2 표의 형식 검사와 href·이름 생성을 더한다. 글의 프로젝트는 인자로 받아 여섯 바깥 호출 자리가 넘기고 `md()` 안의 모든 내부 변환이 이어받는다. 프로젝트 이름은 기존 `projectSource()` 목록에서 id로 바꾸고, 이동은 기존 클릭 가로채기·보드 주소·Goal 링크 속성을 그대로 쓴다.
