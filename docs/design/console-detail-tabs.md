# Goal·Task 정보 표시 개선 (console-detail-tabs)

콘솔 상세 패널을 `로그 | Goal | Task`로 나누고, Goal 탭에 Task 체크리스트와 설계 정본을, Task 탭에 육하원칙 설명을 Markdown으로 보인다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 관측과 결정 (2026-10-11)

- 지금 Task 상세의 탭은 `로그 | 개요`다 (`index.html:59`). 개요는 Task key·선행·후행·touches·merged_commit 아래에 spec 원문을 `<pre>`로 그대로 보인다 (`views.js` `taskOverviewData`). spec은 설계 Task 단락 + 공통 "규칙:" 문단이라, 이 Task가 **왜·무엇을** 하는지 읽으려면 테스트 이름과 경로 목록을 헤쳐야 한다 (예: G-104 T-221).
- Goal의 설계(`goals.design`, 최대 256 KiB Markdown)와 Task 목록은 콘솔 어디에도 보이지 않는다. snapshot의 Goal 행은 `summary`까지만 싣는다.
- Markdown(`**굵게**`, `` `코드` ``, 목록, 표)이 원문 그대로 보인다.
- **결정 (사용자, 2026-10-11).** 상세 탭을 `로그 | Goal | Task`로 나눈다. Goal 탭은 issue 카드와 같은 Task 체크리스트와 설계 정본을, Task 탭은 육하원칙 설명을 보인다. 문자열은 Markdown으로 렌더한다.

## 1. Task의 `brief` (Goal JSON)

Task에 선택 필드 `brief`를 더한다. 설계를 쓰는 세션이 Task 단락을 쓸 때 함께 쓴다.

```json
{"id": "issue-on-merge", "title": "...", "spec": "...", "touches": ["..."],
 "brief": {
   "why":  "issue가 Goal 진행을 따라가야 GitHub 사본만 보고도 어디까지 됐는지 안다.",
   "what": "Task가 Goal 브랜치에 병합될 때마다 issue 본문 체크리스트를 갱신하고 review 판정을 코멘트로 남긴다. issue 없는 Goal은 시작하지 않는다.",
   "how":  "scheduler의 done 전이 뒤 Goal별 잠금 안에서 카드를 다시 읽어 `gh issue edit`, 이어서 `gh issue comment`. 실패는 WARN이고 병합을 막지 않는다."
 }}
```

- 키는 `why`·`what`·`how` 셋이며 모두 필수(brief를 쓰면). 각 1–400 rune, 줄바꿈 없음, 인라인 Markdown 허용. 다른 키는 거부한다 (`objectFields`).
- 저장: `tasks.brief TEXT NOT NULL DEFAULT ''`에 JSON 그대로 (`ensureDisplayColumns`에 한 줄). `AddGoal`·`goal update`가 쓴다. 엔진이 더하는 sync·fix Task는 기본값(빈 문자열)으로 둔다.
- `goal update`에서 Task의 brief 키가 없으면 저장값을 유지하고 `null`이면 지운다 (design과 같은 규칙).
- 문서: DESIGN §10(`10-cli.md`)의 Goal JSON 예시와 검증 줄에 한 줄씩.

나머지 셋은 기계적으로 채운다 (LLM 요약을 쓰지 않는다):

| 항목 | 출처 |
| --- | --- |
| 누가 | implementer가 구현하고 reviewer가 검토한다(고정 문장) + 마지막 run의 stage·round·status |
| 언제 | 선행 Task(상태 포함) 다음, 후행 Task 전. 상태·attempt |
| 어디서 | `theora/<goal>/<task>/a<n>` → `goal/<goal>`, touches |

brief가 없는 Task(이미 등록된 Task, sync·fix Task)는 무엇을=title, 왜=Goal summary(없으면 Goal title), 어떻게="spec 원문 참고"로 보인다.

## 2. 탭

`로그 | Goal | Task` (`원본` 토글은 로그 탭에서만 보인다, 지금과 같다). 선택한 탭은 `localStorage`의 `detailTab`에 기억한다.

**Goal 탭** — 새 API `GET /api/goal/<goal>`가 `{id, title, summary, spec, design, issue, status, tasks:[{id, title, status, seq}]}`을 준다 (design이 커서 snapshot에 싣지 않는다. Goal 탭을 열 때 한 번 받는다).

1. 머리: Goal 번호·title·summary·issue 링크·`done/total`.
2. Task 체크리스트: issue 카드와 같은 순서·형식 (`[x]`/`[ ]` + Task 번호 + title + 상태 배지). 각 줄은 그 Task를 연다. 지금 보는 Task는 강조한다.
3. 설계: `design`을 Markdown으로 렌더한다. 비어 있으면 Goal `spec`을 렌더한다.
4. Goal 닫기 (지금 개요 탭 아래에 있던 것을 옮긴다).

**Task 탭** — `/api/task/<goal>/<task>` 응답에 `brief`(객체 또는 null)를 더한다. `consoleTask`가 이미 읽는 `s.Task` 결과에서 채운다 (snapshot에는 싣지 않는다).

1. 육하원칙 표: 왜 · 무엇을 · 어떻게 · 누가 · 언제 · 어디서 순서 (읽는 사람이 먼저 알고 싶은 순서). 왜·무엇을·어떻게는 인라인 Markdown 렌더.
2. 완료 조건·변경 허용 경로·spec 원문: `<details>` 하나에 spec을 Markdown 렌더 (접힌 채).
3. run 표 (지금과 같다).

## 3. Markdown 렌더

`views.js`에 `md(text)` 하나 (외부 라이브러리 없음). **먼저 `esc`로 전부 이스케이프한 뒤** 다음만 태그로 바꾼다: `#`–`####` 머리, 빈 줄 문단, `-`/`1.` 목록(들여쓰기 한 단계), `- [ ]`/`- [x]` 체크, ```` ``` ```` 블록, `` `코드` ``, `**굵게**`, `[글](url)`(http·https·상대 경로만, 나머지는 글자만), `|` 표, `>` 인용. 그 밖은 문자 그대로 둔다. 원시 HTML은 렌더하지 않는다 (이스케이프가 먼저이므로).

## 4. Task (Goal `console-detail-tabs`)

설계는 이 파일이 정본이다. 테스트는 운영 `.theora/`와 네트워크를 쓰지 않는다. §3.1 상한은 `theora.budget.json`의 측정값으로 올린다. DESIGN §3.5의 딸린 변경을 적용한다.

1. **`task-brief` — Task 설명(brief) 받기와 저장** (약 90줄) — 1절. 완료 조건 테스트: `TestParseGoalSpecBrief`(세 키 · 길이 · 줄바꿈 · 모르는 키 거부), `TestAddGoalStoresBrief`, `TestGoalUpdateKeepsBriefWhenMissing`(키 없으면 유지, null이면 지움), `TestConsoleTaskBrief`(`/api/task` 응답의 `brief`, 없으면 null). 변경 허용 경로: `core/graph/spec.go`·`model.go`, `core/store/seq.go`·`tasks.go`·`goal_update.go`, `cmd/theora/console_api.go`, 그 테스트, `docs/core/design/10-cli.md`, `theora.budget.json`. touches: `core/graph/spec.go`, `core/graph/model.go`, `core/store/seq.go`, `core/store/tasks.go`, `core/store/goal_update.go`, `cmd/theora/console_api.go`, `docs/core/design/10-cli.md`.
   brief — 왜: 설계 세션이 쓴 한 줄 설명이 있어야 콘솔이 Task를 사람 말로 보일 수 있다. 무엇을: Goal JSON의 Task에 `brief{why,what,how}`를 받아 저장하고 Task API로 내보낸다. 어떻게: graph 파서에 선택 필드, `tasks.brief` 열(JSON), update는 design과 같은 유지·삭제 규칙.
2. **`detail-tabs` — 로그·Goal·Task 탭과 Markdown 표시** (deps `task-brief`, 약 160줄) — 2·3절. 완료 조건 테스트: `TestConsoleGoalAPI`(design·spec·issue·Task 목록 순서와 상태), `TestConsoleGoalAPIUnknown`(404), `TestConsoleDetailTabs`(index.html의 세 탭과 `원본`), `TestConsoleMarkdownEscapes`(embed한 views.js의 `md`가 `esc` 뒤에 변환하는지 문자열로 확인), 그리고 done 뒤 운영 세션이 브라우저로 G-104의 Goal·Task 탭을 확인한다. 변경 허용 경로: `cmd/theora/console_api.go`, `cmd/theora/console/`(index.html·views.js·console.js·console.css), 그 테스트, `theora.budget.json`. touches: `cmd/theora/console_api.go`, `cmd/theora/console/`.
   brief — 왜: 지금 개요는 spec 원문 덩어리라 Goal·Task의 목적이 한눈에 안 보인다. 무엇을: 상세를 로그·Goal·Task 탭으로 나누고 Goal 탭에 체크리스트와 설계, Task 탭에 육하원칙을 Markdown으로 보인다. 어떻게: `/api/goal/<goal>`을 더하고 views.js에 이스케이프 후 변환하는 작은 `md()`를 둔다.

## 5. 다루지 않는 것

- 이미 등록된 Goal의 Task에 brief를 채우는 일: 필요한 Goal만 운영 세션이 `goal update`로 넣는다.
- issue 카드에 brief를 싣는 일 (G-104 `goalCard`와 겹친다. 그 Goal이 main 병합된 뒤 따로 본다).

- 이 Goal 자신의 Goal JSON에는 brief를 넣지 않는다 (등록 시점의 파서가 모르는 키를 거부한다). 4절의 brief 문단은 설계 예시다.
