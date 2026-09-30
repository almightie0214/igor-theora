# Theora 운영 UI 설계

> 상태: 현재 운영 UI source와 #379 Project → Goal → Task 작업 공간의 화면·상호작용 계약.

[승인된 v2 목업과 실행 안내](mockups/README.md)는 색·밀도 같은 시각 reference다. 현재 작업 공간의 탐색과 상호작용은 이 문서와 source가 정본이며, 목업의 sample scheduler, 계정 simulator와 가짜 로그는 production 구현이 아니다. 실제 실행 범위는 [Flow 실행 범위 계약](execution-scopes.md), 모델·계정·rotation은 [Provider 계정 설계](provider-accounts-and-rotation.md)가 정본이다.

## 1. 목적과 범위

사용자가 DB를 직접 수정하지 않고 현재 Project의 모든 Goal을 탐색하고, 각 Goal의 Task 관계와 내용을 읽고, Project·Goal·Task에서 작업을 시작하며 진행과 로그를 확인할 수 있어야 한다.

B6-UI는 최소 작업 등록, 작업 공간의 Goal별 목록/Task Graph, 대상별 실행 시작, `개요`/`진척` 상세, 연속 작업 로그, 역할별 모델과 전역 계정/rotation 설정을 포함한다. AI와 목표를 만드는 전체 Design Room은 C3, 고급 제품 화면과 시각화는 C8, sub-agent 증원·재위임은 B7 이후다. 기존 M2/M3 Task의 구현 범위를 당기지 않는다.

B6-UI는 기존 B6 다음, B7 이전의 추가 작업 묶음 이름이다. 이미 부여한 B0–B7/M1–M3 번호나 relay-owned Task 상태를 재작성하지 않는다.

## 2. 화면 구조

```text
Project / 업무 탐색
├─ 작업 공간
│  ├─ 현재 Project와 Project 실행
│  ├─ 모든 Goal disclosure와 Goal 실행
│  ├─ Goal별 Task Graph 또는 목록
│  └─ Task 실행과 선택 Task 개요/진척
├─ 실행 기록
└─ 설정
   ├─ Project: 역할별 모델
   ├─ 전역: Provider 계정, quota group, rotation
   └─ 표시: 테마
```

업무 탐색, Task 작업 영역, 상세를 하나의 웹 애플리케이션 레이아웃에 둔다. Agent를 별도 floating 도구 창으로 중복 표시하지 않는다. 각 Graph node는 해당 Goal의 Task이며 Edge는 Task dependency만 나타낸다. 내부 실행 단계와 NodeRun은 Graph에 섞지 않는다.

목록과 Graph는 같은 Goal disclosure, 선택 Task와 owner projection을 사용한다. 보기 전환·검색·Task 열기·Goal 접기는 read-only이며 실행 preview나 승인을 요청하지 않는다. Task별 상세 탭과 로그 읽기 상태는 재진입할 때 복구한다. 좁은 viewport에서는 상세를 닫을 수 있는 반응형 영역으로 바꾸고 Goal·Task 탐색을 계속 제공한다.

초기 Graph 보기는 복구한 Goal 하나, 복구값이 없으면 첫 Goal 하나만 펼친다. Sidebar Goal 목록과 Goal 선택기는 없고 목록/Graph 전환은 Goal disclosure와 Task 선택을 보존한다. 상단에는 마지막 Flow 목록의 현재 Project Goal·전체 Task 수와 execution owner에서 확인한 `running`·`completed` Task 수를 표시한다. `running`은 current execution의 actual active Run으로만 판정하며 Studio operation 개수나 과거 Run만으로 추측하지 않는다. Flow 목록은 작업 화면이 활성인 동안 자동 갱신하며 조회 전에는 `—`, 갱신 실패 시에는 기존 snapshot 전체와 freshness 경고를 함께 유지한다. `registered` Task는 기본 chip을 표시하지 않고 상세 중단·복구 근거는 별도 execution history에서 읽는다.

프로젝트는 sidebar 워크스페이스 카드 아래 **프로젝트 열기**에서 폴더 선택 또는 최근 프로젝트 선택으로 연결한다. 단일 로컬 사용자의 프로젝트 선택 화면에는 서버 인증·고급 연결을 제공하지 않는다. 전환은 프로젝트별 입력·pending 원본을 보존하고 새 화면에서 owner 연결을 구성한다. [프로젝트 폴더 계약](project-folders.md)을 따른다. 새 Goal 입력은 작업 toolbar에서 펼친다. Project와 각 Goal·Task의 compact 실행 control은 대상 곁에 둔다. 큰 실행 범위 바, endpoint checkbox·draft, 승인 evidence/resource 관리 panel과 장식용 점 배경은 작업 공간에 두지 않는다. Paper의 보라색 accent와 어두운 Slate/Midnight/Graphite를 포함한 테마는 같은 presentation token을 사용한다.

화면은 sidebar·topbar·content로 분리하고 하단 가로 footer를 두지 않는다. 프로젝트 연결은 sidebar의 워크스페이스 카드 아래에 둔다. 전체 문서 대신 각 content 영역이 스크롤한다. 설정은 왼쪽 세부 메뉴와 한 개 content 열을 사용한다. 일반, 역할별 모델, AI 계정, 계정 자동 선택, 테마 중 선택한 패널만 표시하며 각 패널의 입력·pending 상태는 mount된 view가 유지한다. 일반 화면에 모든 편집 폼을 펼치거나 Project/전역 설정을 두 열로 나란히 배치하지 않는다. 역할 요약은 카드, 전역 계정은 표, Rotation 선택은 세 정책 카드로 표시한다.

아이콘은 직접 그리지 않고 무료 라이선스 asset을 사용한다. 현재 bundle은 Lucide이며 고정 source revision과 ISC/MIT 고지를 보존한다. 설정의 역할별 모델은 Crew의 등록 정보, 실행 기록 페이지는 선택 Goal의 Flow Run history를 명시적으로 조회한다. 표시용 예시 Agent나 실행 기록은 production에 삽입하지 않는다.

## 3. 탐색과 대상별 실행

사이드바 Goal 목록과 Goal 선택 dropdown은 두지 않는다. List와 Graph는 같은 full-width table, Goal row와 고정 header를 사용한다. Header는 `Goal N / Tasks N`으로 현재 owner projection의 전체 개수를 표시한다. List mode는 여러 Goal을 펼칠 수 있고 현재 보이는 Task가 속한 Goal row를 header 아래에 고정한다. Graph mode는 Goal 하나만 열어 table 안에 Graph row 하나와 toolbar 하나만 표시한다.

Task 카드와 목록 행의 본문 버튼은 클릭/Enter/Space로 해당 Task 상세만 연다. Graph와 목록은 Task-to-Task dependency와 owner 상태를 표시하지만 endpoint checkbox와 다중 종료점 draft는 제공하지 않는다. Task를 선택하면 해당 Task는 강하게, 직접·간접 선행 Task와 연결 Edge는 연하게 강조한다. Goal 접기, 검색, 보기 전환, Task 선택과 상세 열기·닫기는 API mutation을 만들지 않는다.

상단 toolbar는 새 목표 등록, 작업 검색, 목록/Graph 전환을 한 row에 둔다. `작업 흐름` 제목과 수동 새로고침 control은 표시하지 않고 owner polling과 owner-change event로 갱신한다. Table header, Goal row와 Task row는 서로 다른 배경과 border로 구분한다. Goal은 Task보다 큰 제목과 강한 배경의 상위 row이며, list mode는 각 Goal 아래 Task row를 들여쓴다. Task는 Key의 숫자를 자연수 순서로 정렬하고 Key·제목, 현재 상태와 직접 선행 관계를 표시한다. Goal row의 빈 영역은 disclosure를, Task row의 빈 영역은 Task 선택을 실행한다. Graph는 선택한 Goal 하나의 동일 Task identity와 dependency Edge만 table 안에 렌더링하며 node의 여백을 포함한 카드 전체가 선택 영역이다. 선택 Task는 목록/Graph에서 텍스트·테두리·`aria-current`로 구분하고, 내부 실행 단계는 compact 상태로만 보조 표시한다. 미조회 owner 상태를 완료로 추정하거나 resource 대기를 dependency Edge로 만들지 않는다.

Project와 각 Goal·Task에는 그 대상을 위한 control이 있다. Goal·Task의 실행 action은 hover와 keyboard focus에서 표시한다. Flow owner action은 `start`, `continue`, `fresh_start`, `stop`이며 `ScopeController`는 다음 target payload를 그대로 전달한다.

- Project: `{Kind: "project", Mode: "exact"}`
- Goal: `{Kind: "goal", Goal, Mode: "exact"}`
- Task: `{Kind: "task", Goal, Task, Mode: "exact"}`
- 여기까지 실행: 같은 Task target과 `{Mode: "through_task"}`

Goal 시작은 마지막 Task를 추정하지 않는다. Task의 `시작`·`이어하기`·`새로 시작`은 그 Task만 target으로 삼으며, 별도 `여기까지 실행`이 미완료 선행 closure를 preview한다. 완료된 Task를 다시 실행하지 않는다.

`시작`과 `여기까지 실행`은 `/api/execution/control/preview`의 target inventory, hold generation, scope/Graph revision과 digest를 `/api/execution/control/start`에 그대로 제출한다. 새 command는 Project의 current membership을 해당 immutable target으로 교체한다. accepted Start와 첫 claim 사이에는 Start·Stop을 모두 숨기고, 이후 execution은 `시작`·`이어하기`·`새로 시작` 중 현재 owner action으로만 연다. 응답 유실은 새 command를 만들지 않고 저장한 동일 payload와 CommandID로만 결과를 다시 확인한다.

owner projection이 `stop`을 허용한 대상은 `정지`를 표시한다. Project의 start-capable action은 `전체 시작`, Goal·Task는 `시작`·`이어하기`·`새로 시작`을 표시한다. stale·unknown·unauthorized·command pending에서는 mutation control을 표시하지 않는다. 일반 UI에는 별도의 admission pause 버튼을 두지 않는다. 기존 host pause가 남아 있으면 `전체 시작`으로 current execution을 검증한 뒤 admission을 재개한다. 응답 미확정과 확인이 필요한 오류는 숨기지 않는다.

## 4. Task 진행과 전체 작업 로그

Task 상세는 `개요`와 `진척`을 기본으로 제공하고 현재 미해결 근거가 있을 때만 `문제 N` 탭을 추가한다. 정상적인 선행 대기와 과거 실패는 문제 수에 포함하지 않는다. 문제 해결로 탭이 사라져도 진척 DOM과 열린 출력·읽기 위치를 유지한다. `개요`는 Flow가 저장한 `Task.Description`을 안전한 GFM reader로 표시하고 실행 조회 실패와 독립적으로 읽을 수 있다. `진척`은 선택 Task의 current execution Graph ID 아래 유효한 이전·현재 revision의 Run을 모두 모아 모든 round와 Node retry를 한 chronology에 유지한다. 선택 시 Task-lineage snapshot을 한 번 읽은 뒤 durable replay와 live stream을 같은 model에 적용한다. Execution metadata refresh는 current stage/revision을 별도로 갱신하고 허용 NodeRun lineage가 바뀔 때만 새 snapshot으로 연결하며 로그 본문을 주기적으로 query하지 않는다.

진척 로그에는 고정된 `구현`, `검증`, `검토`, `수정`, `통합` 단계와 round navigation을 두지 않는다. 현재 Task lineage의 모든 round와 retry는 exact Agent ID로 이름 붙인 접근 가능한 worker rail 안에서 Task 전체 chronology로 읽는다. Publisher는 rail header에 한 번만 표시하며 activity row마다 반복하지 않는다.

로그는 owner의 실제 기록 시각과 global evidence sequence 순서를 보존한다. 같은 worker의 연속 읽기·검색은 첫 call부터 한 stable investigation bundle로 증분하고, worker 변경·메시지·수정·검사·다른 행동은 열린 bundle을 닫는다. 늦은 receipt는 원래 row의 상태만 갱신하며 failure/effect unknown 뒤 도착한 조사부터 새 bundle을 시작한다. Provider의 완전 검증 frame에서 Studio가 공개 action·bounded subject·summary를 만든 뒤 commit된 관찰만 EOF 전 표시한다. 공개 stream에서는 raw arguments/output/error나 private JSON을 추측하지 않는다. 사용자가 Tool 행을 펼친 때에만 기존 인증된 `/api/run/log/query`로 exact Run/Dispatch/Call 근거를 읽는다. 기록된 명령·검색어·수정 요청·종료 코드·출력·오류의 허용 필드만 안전한 text로 표시하고 일반적인 credential은 마스킹한다. 임의 private JSON fallback은 없으며 상세 기록이 없으면 그 사실을 명시한다. `source.read`는 현재 읽기 범위의 원본 호출과 연결한다. Pending은 중립으로, failed·partial failure·effect unknown은 문구와 아이콘을 포함한 비색상 단서로 구별한다.

처음 열거나 사용자가 하단에 있을 때만 새 기록을 따라간다. 과거를 읽는 중에는 첫 visible record identity와 offset, 펼친 bundle, focused summary와 수동 scroll을 유지하고 unread action을 표시한다. 늦은 receipt와 activity가 rail 경계를 바꾸어도 같은 anchor를 복원한다. 완료 Task 재진입과 reconnect도 같은 model/DOM, expansion/focus와 1px reading anchor를 재사용한다. Task 전환은 이전 generation과 stream을 폐기해 늦은 event가 새 Task에 적용되지 않게 한다. 좁은 viewport에서는 시간/source 보조 열과 indentation을 줄이되 메시지 내용과 worker identity를 유지한다.

## 5. Owner 상태와 일반 작업 공간 경계

Flow만 Goal·Task·Graph와 current execution lifecycle을 변경하고 Studio만 Agent Run·공개 log를 기록한다. UI는 같은 owner snapshot의 `registered`/`running`/`completed`, current range와 action을 표시할 뿐 새 lifecycle이나 scheduler를 소유하지 않는다. revision/identity가 어긋나거나 owner 일부가 실패하면 정상 빈 상태나 성공으로 해석하지 않는다. 문제 카드는 실행 이력의 실제 원인과 다음 행동을 표시하되 이를 primary Task lifecycle로 승격하지 않는다.

일반 Task reader는 protected resource, manifest/checkpoint/artifact binding/receipt 원문, attempt/history filter, wake/resume toolbar와 임의 raw JSON을 표시하지 않는다. 펼친 Tool의 허용 상세 근거와 현재 `문제` 탭의 명시적 근거 위치는 예외다. 사용자 행동이 필요한 중단은 문제 탭에 현재 owner, 원인과 다음 행동을 모아 표시한다. 해당 backend query와 보존 자료는 삭제하지 않으며 기존 권한·정산·복구 계약도 바꾸지 않는다.

#394는 Task Run과 내부 실행 모델의 변경 여부를 맡는다. 이 화면은 과거 Task run·Graph revision·semantic lineage·임의 retry history 탐색을 새로 제공하지 않는다.

## 6. 대형 Graph, 확대와 전체화면

14개/28개 예시는 목업의 시험 데이터이며 제품의 Task 수 상한이 아니다. 실제 node/edge bounding box로 canvas 크기를 계산한다. Graph 내부 스크롤바는 두지 않고 빈 배경 drag로 이동하며 pointer 위치를 기준으로 wheel 확대·축소한다. Task 수가 늘었다고 읽을 수 없는 크기로 자동 축소하지 않는다.

Task 카드는 재제공 목업의 184px 너비·124px 기본 높이·12px 제목과 54px 열 간격을 사용한다. 긴 제목과 상태는 생략하지 않고 실제 렌더링 높이를 측정하여 카드와 열 배치를 늘린다. 분기·합류 열은 세로 중앙에 배치하고 선행 위치를 기준으로 안정적으로 정렬한다. 인접 열은 곡선과 화살표로 연결하며 여러 열을 건너는 간선은 카드 위의 별도 경로와 측면 통로로 우회한다. 열은 표시용 의존 깊이이며 같은 열의 완료를 기다리는 실행 barrier가 아니다.

카드에는 작업 이름·짧은 owner 상태, 상세 열기와 hover/focus 실행 control을 표시한다. 원문 Task dependency는 연결선과 접근 가능한 설명으로 제공하며 내부 실행 단계나 resource 관계를 Graph Edge로 만들지 않는다. 선택·상태가 갱신되어 카드 높이가 바뀌면 연결선도 다시 계산하고 pan/zoom은 보존한다.

Graph control은 선택한 Goal의 Graph row 상단에 축소, 확대, 100%, 전체 맞춤, 전체 화면 다섯 개를 한 번만 제공한다. 화면 갱신, 상세 열기/닫기와 보기 전환 때 Goal별 pan/zoom을 보존한다.

전체 화면은 native Fullscreen API를 호출하지 않고 선택한 Graph viewport DOM만 앱 내부 overlay로 옮긴다. 열 때 Graph를 가용 viewport에 맞추고 세로·가로 중앙에 배치한다. Overlay에는 Graph, 네 viewport control과 닫기만 표시한다. 닫기 또는 `Esc`로 원래 Goal row에 돌려놓고 opener focus, Task 선택, 선행 강조와 overlay에서 조정한 pan/zoom을 보존한다. 열린 modal이 있으면 `Esc`는 modal을 먼저 닫는다.

## 7. Task 상세와 로그

우측 상세 패널 상단에는 선택한 Task의 코드와 제목을 닫기 버튼과 함께 표시한다. Task 실행 control은 목록 행과 Graph 카드에 둔다. 그 아래 기본 탭은 `개요`와 `진척`이며, 현재 미해결 owner 근거가 있을 때만 `문제 N`을 추가한다. 패널 바깥 스크롤 없이 본문 또는 로그 viewport가 남은 높이 안에서 스크롤한다. 상태·선행·후속·내부 단계 설명을 탭 위에 반복하거나 실행 관리 panel을 다시 만들지 않는다.

`개요`는 Flow가 저장한 해당 Task의 `Description` 원문과 줄바꿈을 보존해 읽기용으로 표시한다. 본문이 없으면 `등록된 설계서가 없습니다`로 표시하며 제목이나 실행 상태를 설계서로 대신하지 않는다. 실행 조회 실패가 개요 표시를 막지 않는다.

`진척`은 `/api/execution/query`에서 선택 Task의 current execution Graph ID와 일치하는 모든 revision의 Run을 고르고 Studio binding을 exact Goal/Task/NodeRun/Node로 연결한다. 인증된 `POST /api/run/logs/query`는 Studio cut `S`의 immutable candidate keyset과 공개 target을 page로 반환하고, Flow `TaskLineageReceipt`로 현재 Task의 유효한 전체 execution lineage를 거른다. Candidate Graph metadata 누락은 Flow의 exact NodeRun binding으로 검증하고 불일치는 해당 candidate만 격리해 Studio 원인으로 표시한다. 구독 등록 high-water `H`까지 durable replay한 뒤 `POST /api/run/logs/stream`이 `>H`를 전달한다. Stream은 server-issued session/scope sealed cursor와 JSON control `ready`, `scope_reset`, `catch_up_required`, `server_closing`을 사용한다. 완료 Task 본문은 같은 model/DOM에 남으며 늦은 receipt·usage·recovery만 stable target에 적용한다. 로그 본문 polling과 dispatch 전체 stringify/re-render는 없다.

같은 Task의 tab, 연속 로그 DOM, 펼친 출력, 수동 scroll, follow/unread 상태는 자동 갱신과 Task 재진입에서 복구한다. 원본 로그와 cursor는 browser storage에 복사하지 않는다. Browser는 complete JSON event의 exact schema·UTF-8·decimal sequence를 검증한 뒤에만 cursor나 DOM을 바꾸고, unknown field나 raw structured fallback을 표시하지 않는다. 역할 제출은 agent 보고로만 표시하고 Flow 완료 판정으로 승격하지 않는다. token assessment는 owner가 허용한 예산 요약만 표시하고 내부 Request/Evidence/plan JSON을 노출하지 않는다. 보존 시각이 없는 과거 기록은 추정하지 않는다.

기존 Lane message backend와 receipt 계약은 유지하지만 #379 Task reader에 wake/resume toolbar나 Agent 메모 panel을 두지 않는다. Fixed input·권한·목표 변경은 메시지로 우회하지 않고 Flow의 새 admission을 거치며 Reviewer의 봉인 verdict를 사후 메시지로 바꾸지 않는다.

Studio는 기존 DB에도 독립 Lane 메시지 table과 trigger를 기동 transaction에서 멱등 생성한다. 메시지 저장소가 없거나 비어 있는 것은 정상 초기화 대상이다. 기존 journal·Run·예산·미정산 호출 및 메시지 receipt를 변환하거나 초기화하지 않는다. 기존 table에 필요한 column이 없거나 나머지 현재 저장 계약 검증이 실패하면 초기화 transaction 전체를 rollback한다.

## 8. 설정 페이지

기본 제품 문구는 프로젝트·목표·작업·작업 단계·실행, 구현·독립 검토·수정·예외
조정으로 통일한다. 목록, 대상별 실행 control과 실행 이력은 조회된 목표·작업 이름을 사용한다.
이름이 없으면 확인 불가를 표시하고 내부 ID를 대신 노출하지 않는다. 정상 상태의
command 없음·admission 면책 문구는 표시하지 않는다.
갱신 실패, 저장 충돌과 미확정 결과는 원인과 다음 행동을 본문에 유지한다.

실행·예산 설정 메뉴와 페이지는 제공하지 않는다. 내부 실행 예산·감독 정책은 그대로 유지하며 화면 조회나 연결이 정책을 새로 저장하지 않는다.
새 목표 등록은 제목·설명·작업 내용·선행 작업 폼과 게시 전 구성 확인을 제공한다. A/B/C → D를 체크박스로 구성하고 서버 오류를 해당 입력에 표시한다. 등록과 실행 승인은 분리한다. 취소는 초안을 보관하고, 응답 미확정 시 같은 등록으로 결과를 확인하며 성공 전까지 다른 등록을 만들지 않는다. 서버 template과 authoring 명령의 계약은 [Goal 작성](bridge-and-goal-authoring.md#기존-task-직접-입력)을 따른다. JSON 가져오기는 프로젝트 연결의 개발 도구에만 남긴다.

개발 세션과 실행 권한의 backend 계약은 유지하며 다음 권한 컴포넌트는 현재 운영 설정 화면에 연결하지 않는다. 독립 browser fixture에서 검증한다.

실행 권한은 개발 세션의 실제 대기 중인 작업을 기준으로 경로·허용 동작·적용 대상과
1/4/8시간의 유효 기간을 검토한다. 서버가 5분 동안 유효한 확인 화면과 exact approval
binding을 발급하며 브라우저는 해시·revision·승인 시각을 만들지 않는다. 실행 권한은
모델 선택과 별개다. 기본 도구 권한 안의 작업은 프로필 승인을 요구하지 않으며 코드
실행 승인은 해당 Run과 동일한 권한의 continuation에서 명령마다 다시 요구하지 않는다.
새 Run·경로 또는 검증 후보의 변경은 새로운 확인 대상이다.

초기 개발 단계의 코드 실행 권한은 전체 액세스(trusted-local)를 기본으로 한다. 작업별 허용 확인, 권한 유효 기간과 승인 미리보기 만료는 없다. 실행은 현재 PC 사용자 권한으로 수행하며, Flow의 작업 범위·취소와 토큰 예산, Studio의 operation evidence, Crew 역할별 도구 계약은 유지한다. Studio가 현재 Task intent와 호스트 설정에 묶인 불변 실행 권한을 자동 기록하고 Run별 exact receipt를 파생한다. 기존 기록과 미정산 효과는 변경하거나 초기화하지 않는다.

### 자동 token 감독과 실행 제어

실행·예산 설정 UI는 없으며 기존 자원 소비와 checkpoint를 초기화하지 않는다. 작업 단계의 시간 제한이나 동시 작업 수 입력·숫자형 작업 상한 projection도 제공하지 않는다. 연결 timeout·30초 연속 무응답 감시·사용자 취소·lease·승인 만료는 유지한다. 토큰 기반 점검·추가 배분·복구는 [토큰 감독 계약](agent-run-budget.md#13-토큰-기반-진행-점검과-자동-예산-배분)을 따른다.

### 설정 → 역할별 모델 — Project 에이전트 설정

구현, 독립 검토, 수정, 예외 조정, 예산 감독 역할 카드에서 통합 모델 드롭다운·추론 슬라이더·Codex 일반/빠름 토글을 한 줄로 배치한다. 좁은 화면에서는 세로로 배치한다. 모델의 관측 provider/protocol을 자동 연결하고 같은 ID의 다른 provider/protocol은 목록에서 구분한다. 별도 편집 버튼·편집 폼·다시 저장·변경 취소 버튼과 조합 지원 안내 문구는 없으며 지원되는 조합을 선택하면 Studio 검증과 기존 Crew CAS command로 바로 저장한다. WORKSPACE에는 별도 에이전트 메뉴를 두지 않는다. 설정 → 역할별 모델을 선택하면 설정 메뉴·제목·내용 레이아웃을 유지한 채 같은 설정 화면 안에서 역할 카드를 표시한다. 다른 설정으로 이동해도 카드의 초안과 저장 상태는 유지한다.

Studio의 전역 로그인 계정 projection에서 사용 가능한 모델 표시 이름, 지원 effort와 관측 tier metadata를 선택한다. 에이전트별 계정 선택은 제공하지 않으며 모든 역할은 전역 로그인 계정과 로테이션 정책을 사용하며 역할 저장 계약에 계정 연결 필드를 두지 않는다. 전역 정책은 새 Run admission에서 확정한다. 화면 조회만으로 기존 설정을 다시 저장하거나 실행 중 binding을 변경하지 않는다. 빠름은 관측 `TierOptions`의 Fast 표시와 정확한 wire ID를 사용한다. 모델을 명시적으로 바꾸면 지원되는 effort·속도는 유지하고 미지원 속도는 일반으로, 미지원 effort는 관측 기본 effort(미보고면 지원 최저 effort)로 선택한다. 추론 슬라이더는 지원되는 effort를 낮은 순서부터 표시하며 드래그 중에는 값만 표시하고 놓을 때 저장한다. 키보드 변경도 저장하며 비 Codex 모델에는 속도 토글을 숨긴다. 미지원 저장값은 그대로 보여주고 재선택 전 저장을 막는다. 알려지지 않은 가격·배수는 표시하지 않는다.

역할별 미저장 초안과 저장 결과는 메뉴 이동과 동일 프로젝트 인증 갱신과 새로고침에도 프로젝트별 sessionStorage에서 복구한다. 다른 프로젝트 연결은 초안을 보관한 뒤 새 문서에서 재인증하여 기존 초안/미확인 command를 섞지 않는다. 각 카드에서 해당 역할만 저장하며 추가 capability와 다른 역할의 설정은 유지한다. 미지원 조합·검증 실패는 초안을 유지하고, 응답 유실은 동일 command로 결과를 다시 확인한다. Revision 충돌은 최신 값과 내 변경을 함께 표시하고, 명시적으로 다시 적용하면 검증 후 자동 저장한다. 저장 실패·계정 조회 오류는 표시하며 기존 Run binding은 변경하지 않는다.

예산·실행 권한 프로필은 별도 설정이다. 역할에 모델을 배정했다고 Tool 권한이 늘어나거나 provider 호출권이 생기지는 않는다.

### 전역 — Provider 계정

현재 제품은 OpenAI 로그인·다시 로그인·연결 해제, safe display name, priority와 provider가 보고한 quota/reset 관측을 제공한다. 숫자형 운영 호출 상한이나 Project별 계정 연결은 제공하지 않는다.

Enabled/인증 필요/cooldown과 Studio의 진행 중 operation/unknown effect를 구분한다. Provider가 보고하지 않은 quota는 `미보고`로 표시한다. 비밀은 write-only로 입력하고 조회·browser storage·일반 log에 남기지 않는다. 계정 disable과 진행 중 호출 cancel은 별도 동작이다.

### 전역 — Rotation 정책

저장한 전역 정책은 역할을 다시 저장하지 않아도 다음 새 Run에 적용한다.
진행 중인 Run과 그 재전송은 admission에 확정한 정책과 출처를 유지한다.

Provider별 연속성 우선과 순차 분산을 설정한다. 연속성 우선이 초기 기본이며 모든 역할에 전역 계정 선택 정책을 적용한다. 최근 선택 이유, 전환 이유, cooldown 범위와 대기 원인을 보여준다. 다른 provider/model fallback과 계정 rotation을 구분한다.

목업의 정상 종료/429/인증 실패/응답 유실 버튼은 simulator다. 실제 운영 UI는 원격 실행이 끝났다는 evidence 없이 Studio operation을 정산하거나 성공을 만들어내지 않는다.

### 테마

색상은 token으로 분리한다. 승인된 예시는 Paper, Slate, Midnight, Graphite, Forest, Sand, Rose, Lavender, Ocean, Contrast다. 테마를 바꾸어도 상태/선택 의미는 텍스트·아이콘·선 모양으로 유지한다. 화면에 불필요한 `실시간 연결 중` 장식을 두지 않는다. 실제 stale/disconnected 상태는 데이터 freshness와 disabled mutation 이유로 표시한다.

### 패널과 표시 설정

탐색은 180–360px(기본 210px), 상세는 280–560px(기본 328px) 범위에서 독립 조절한다. 화면 크기로 제한된 실제 폭과 사용자의 선호 폭은 구분한다. 중앙 작업 공간은 가로 분할에서 최소 360px을 확보하고, 작업 영역 전체가 652px 미만이면 상세를 위로 쌓는다. 700px 이하에서는 탐색과 상세를 모두 세로로 배치하며, CSS와 controller는 동일한 viewport media query를 사용한다. 이때 전체 너비 패널의 손잡이는 조절 불가 상태를 알린다. 별도의 패널 접기·열기·폭 초기화 버튼이나 전용 도구 영역은 두지 않는다. 탐색은 항상 표시하고 상세는 Task 선택으로 열고 상세 내부 닫기 버튼으로 닫는다.

손잡이는 pointer capture로 마우스·펜·터치를 지원한다. 키보드는 좌우 방향키(10px, Shift 40px), Home/End를 제공한다. Esc·pointer cancel·capture 상실·창 focus 상실은 진행 중 드래그를 취소하고 기존 폭과 텍스트 선택을 복구한다. 손잡이 두 번 클릭은 기본 폭으로 복귀한다. 패널 조작은 DOM을 다시 생성하거나 실행 command를 보내지 않는다. Graph는 기존 ResizeObserver로 viewport를 복구하고 상세의 내부 스크롤·초안은 같은 DOM에 유지한다.

브라우저 localStorage의 `theora.display`는 폭·테마·목록/그래프 선호만 allowlist로 저장한다. 새 화면은 표시 선호를 복원하지만 선택한 Task identity나 상세 내용, 실행 상태는 저장하지 않는다. 명시적인 Task 선택은 상세를 연다. 잘못된 저장값은 표시 기본값으로 처리하고 storage 접근이 거부돼도 현재 화면은 동작한다. 계정·credential·인증·실행 command·receipt·업무 초안은 이 저장소에 포함하지 않는다.

## 9. API, 보안과 상태

사용자가 허용한 임시 로컬 개발 모드는 `--local-no-auth`로 명시한다. 이 경우 모든 로컬 브라우저가 Project metadata를 조회해 자동 연결하며 bearer 입력·브라우저 저장은 사용하지 않는다. IPv4 loopback bind, loopback peer, 정확한 Host/Origin, cross-site 거부와 기존 owner authority/CAS는 유지한다. 기본 인증 모드와 외부 연결의 보안 정책을 자동 변경하지 않는다. SSH와 외부 챗봇 인증은 후속 설계로 남긴다.

Bridge가 owner command/query를 사용하며 UI의 배열·local storage가 업무 정본이 되지 않는다. Flow가 Graph와 범위/ready, Crew가 role 설정, Studio가 account/Room/Lane과 공개 observation journal, Maestro가 process/incident를 소유한다. 재접속은 event cursor와 snapshot revision을 재대조하며 보이지 않는 화면에서도 이미 승인된 scope를 임의로 바꾸지 않는다. 공개 journal은 Agent context, Tool authority, retry/resume 또는 Flow acceptance의 입력이 아니다.

최소 UI는 local 운영을 기본으로 하고 명시 설정 없이 외부 interface에 노출하지 않는다. Origin/session/Project 검증을 두며 local browser라는 이유로 외부 웹페이지의 명령을 신뢰하지 않는다. 런타임 제어·credential 입력·Git 관련 명령은 server-side owner 정책과 receipt를 거친다.

기존 `/api/flow/control`의 pause/resume은 Project admission pause로 별도 표시한다. scoped stop과 섞지 않는다. 상태 직접 편집, 임의 success, blind replay와 unknown 자원 강제 회수는 제공하지 않는다. 상세 오류는 빈 화면 대신 재시도 가능한 조회 오류와 action 불가 이유로 표현한다.

일반 작업 공간은 개발 세션 상태·원시 JSON·수동 갱신·승인 범위·protected resource·실행 evidence panel을 표시하지 않는다. 필요한 owner 상태와 검토·정산 안내는 compact progress 또는 짧은 다음 행동으로만 표시한다. 관련 backend endpoint와 owner 자료는 그대로 존재하며 화면 제거를 삭제·정산·성공 처리로 해석하지 않는다. 미확정 시작 요청은 같은 command로 결과를 확인하며 기존 round 한도·예산·역할·모델을 변경하지 않는다.

## 10. 작업 공간 acceptance

1. 현재 Project의 모든 Goal이 한 full-width table에 표시되고 `Goal N / Tasks N` header와 현재 Task의 Goal row가 스크롤 중 고정된다. List mode는 여러 Goal, Graph mode는 정확히 한 Goal만 펼치며 Task 선택은 mutation 요청을 만들지 않는다.
2. Graph는 Task dependency만 표시하며 선택 Task와 모든 선행 Task를 다른 강도로 강조한다. Endpoint draft, 내부 stage node와 resource edge를 만들지 않고 320px에서도 Goal·Task control에 접근할 수 있다.
3. Project는 start-capable action을 모두 `전체 시작`으로 표시한다. Goal·Task는 owner action에 따라 `시작`, `이어하기`, `새로 시작` 또는 하나의 `정지`를 제공한다. Task의 `여기까지 실행`은 direct start와 분리한다.
4. Start preview/receipt는 owner target/mode, hold generation, Graph/scope revision과 digest를 대조한다. 새 command는 current membership을 immutable target으로 교체하며 응답 유실은 동일 command만 replay한다.
5. `개요`/`진척` 두 탭과 exact Agent ID worker rail을 확인한다. 고정 stage/round navigation 없이 current Graph의 모든 round/retry를 같은 전체 chronology에 유지한다.
6. 작업 로그가 commit된 공개 prefix를 EOF 전에 표시하고 snapshot→replay→live에서 current Graph의 모든 round/retry를 중복 없이 합성한다. Stable target reducer는 Markdown을 완료 때 한 번 확정하고, 연속 조사를 stable bundle로 증분하며 raw/private fallback 없이 안전한 Tool action·subject·status를 표시한다.
7. 로그 본문 polling 없이 늦은 event·Task/tab 재진입에서 sticky 읽기 context, visible anchor, expansion, scroll/follow/unread를 보존한다. Task 전환의 늦은 event는 거부하고 좁은 화면은 indentation과 보조 열을 먼저 줄인다.
8. 실행 evidence/resource/NodeRun/attempt/wake-resume panel이 일반 Task reader에 없고 owner 중단 안내만 남는다. 이 제거는 backend endpoint나 저장 자료의 삭제를 뜻하지 않는다.
9. Graph는 table 안의 한 row에서 내부 scrollbar 없이 drag와 pointer 기준 wheel zoom을 제공한다. 다섯 control 중 전체 화면은 Graph만 담는 앱 내부 overlay를 열고 자동 fit·중앙 정렬한다. Overlay 안에는 네 viewport control과 닫기만 남고 owner refresh와 닫기 왕복에서 선택·선행 강조·pan/zoom을 보존한다.

UI fixture와 실제 backend acceptance를 구분한다. Focused browser/model assertion은 scoped control 회귀면을 검증하지만 전체 backend 실행이나 full suite 성공을 뜻하지 않는다. #394 실행 모델 변경, 과거 run 탐색, backend 자료 삭제, Full Design Room, sub-agent, 범용 Graph 편집기와 multi-project scheduler는 이번 변경의 완료 조건이 아니다.

### 저장·재접속 복구

설정은 저장 중, 저장됨, 수정 중, 충돌, 결과 확인 필요를 구분한다. 미확정 요청은 비밀 없는 동일 원본을 전송 전에 탭 저장소에 보관하며 일치하는 owner receipt로만 확정한다. 새로고침/인증 갱신 후 결과 다시 확인을 제공하고 새 identity나 승인 기간을 자동 생성하지 않는다. 설정 충돌은 최신 값과 내 변경을 비교하고 명시적 다시 적용 후 별도 저장한다. 인증 만료는 프로젝트 연결에서 인증 갱신하고 네트워크 오류는 연결 확인 후 재확인한다. 상세한 저장 경계와 검증은 [운영 화면 복구](../web/README.md#초안과-미확정-결과-복구)를 따른다.

상세 패널은 중앙 작업 영역의 최소 공간을 남기면서 최대 1,000px까지 넓힐 수 있다. 저장한 너비도 같은 상한을 사용한다. 일반·전체화면 모두 shell을 viewport 높이에 고정하고 탐색·작업·상세의 내부 영역이 스크롤을 소유한다. 좁은 화면에서는 main 내부 스크롤로 접근성을 유지하며 문서 전체를 늘리지 않는다.

로그 본문과 개요는 같은 GFM 렌더러로 제목·강조·인용·번호/중첩/체크 목록·표·코드블록을 표시한다. 일반 줄바꿈은 시각적 개행으로 보존하며 추가 빈 줄과 코드 내부 공백도 유지한다. HTML은 텍스트로만 표시하고 위험한 URL은 링크로 만들지 않는다. 이미지는 자동으로 외부에 요청하지 않고 대체 텍스트 링크로 표시한다. Tool의 접힌 미리보기만 서식 기호를 제외한 한 줄 텍스트로 압축하며 저장된 원문은 바꾸지 않는다.
