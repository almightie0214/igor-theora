# Theora 운영 UI 설계

> 상태: 사용자가 승인한 v2 목업을 기준으로 한 화면·상호작용 계약. 최소 운영 UI는 B6-UI에서 제공하고 B7 cutover에 사용한다.

[승인된 v2 목업과 실행 안내](mockups/README.md)를 시각·상호작용 reference로 사용한다. 목업의 sample scheduler, 계정 simulator와 가짜 로그는 production 구현이나 정본이 아니다. 실제 실행 범위는 [Flow 실행 범위 계약](execution-scopes.md), 모델·계정·rotation은 [Provider 계정 설계](provider-accounts-and-rotation.md)가 정본이다.

## 1. 목적과 범위

사용자가 DB를 직접 수정하지 않고 Goal/Task를 입력하고, 이번에 무엇을 어디까지 실행할지 선택하고, 병렬 진행·리뷰·통합과 대기 이유를 확인하며 필요한 판단을 전달할 수 있어야 한다.

B6-UI는 최소 작업 등록, 목록/Task Graph, 실행 범위 preview/승인, 상세·이력·로그·Agent Lane, 역할별 모델과 전역 계정/rotation 설정을 포함한다. AI와 목표를 만드는 전체 Design Room은 C3, 고급 제품 화면과 시각화는 C8, sub-agent 증원·재위임은 B7 이후다. 기존 M2/M3 Task의 구현 범위를 당기지 않는다.

B6-UI는 기존 B6 다음, B7 이전의 추가 작업 묶음 이름이다. 이미 부여한 B0–B7/M1–M3 번호나 relay-owned Task 상태를 재작성하지 않는다.

## 2. 화면 구조

```text
Project / 업무 탐색
├─ 작업 공간
│  ├─ 실행 범위 바
│  ├─ Goal별 Task 목록 또는 Task Graph
│  └─ 선택 Task 상세
├─ 실행 기록
└─ 설정
   ├─ Project: 역할별 모델, 동시성·예산·실행 정책
   ├─ 전역: Provider 계정, quota group, rotation
   └─ 표시: 테마
```

업무 탐색, Task 작업 영역, 상세를 하나의 웹 애플리케이션 레이아웃에 둔다. Agent를 별도 floating 도구 창으로 중복 표시하지 않는다. 기본 Graph node는 Task이며 Goal은 접을 수 있는 그룹이다. Task 내부 Execution Graph와 NodeRun은 상세에서 내려가며 전체 화면에 모두 펼치지 않는다.

목록/Graph는 동일한 selection, active scope와 owner projection을 사용한다. 보기 전환으로 종료점이 사라지거나 새 실행이 시작되지 않는다. 여러 Goal/Task를 동시에 펼쳐 볼 수 있다. 좁은 viewport에서는 상세를 닫을 수 있는 반응형 영역으로 바꾸되 선택·실행 범위를 잃지 않는다.

초기 보기는 Task Graph다. Sidebar와 작업 영역의 Goal 선택기는 동일한 표시 필터를 공유하고 좁은 화면에서도 전체 Goal로 복귀할 수 있다. 상단 수치와 진행률은 마지막 Flow 목록 snapshot의 Goal/Task 수, `active` Task 수, `succeeded` 비율만 표시한다. 진행 중 Task 수는 현재 provider 호출 수나 예약 수가 아니다. 조회 전에는 `—`, 갱신 실패 시에는 기존 snapshot과 freshness 경고를 함께 유지한다.

프로젝트 연결과 새 Goal 입력은 상단 버튼에서 펼친다. 연결 성공 후 양식은 접고 입력·pending 원본은 유지한다. Scope는 선택 방식과 미리보기를 우선 표시하며 승인 evidence를 받은 뒤 승인 버튼을 드러낸다. 현재 승인 범위와 pause/drain은 접을 수 있는 상세로 제공하되 미확인 command, 재확인 동작과 조회 실패는 숨기지 않는다. Paper의 보라색 accent와 점선 canvas, 어두운 Slate/Midnight/Graphite와 나머지 테마는 같은 presentation token을 사용한다.

화면 틀은 목업처럼 sidebar·topbar·content·footer로 분리하고 전체 문서 대신 content가 스크롤한다. 설정은 왼쪽 세부 메뉴와 한 개 content 열을 사용한다. 일반, 실행·예산, Provider 계정, Rotation 정책, 테마 중 선택한 패널만 표시하며 각 패널의 입력·pending 상태는 mount된 view가 유지한다. 일반 화면에 모든 편집 폼을 펼치거나 Project/전역 설정을 두 열로 나란히 배치하지 않는다. 역할 요약은 카드, 전역 계정은 표, Rotation 선택은 세 정책 카드로 표시한다.

아이콘은 직접 그리지 않고 무료 라이선스 asset을 사용한다. 현재 bundle은 Lucide이며 고정 source revision과 ISC/MIT 고지를 보존한다. 설정의 역할별 모델은 Crew의 등록 정보, 실행 기록 페이지는 선택 Goal의 Flow Run history를 명시적으로 조회한다. 표시용 예시 Agent나 실행 기록은 production에 삽입하지 않는다.

## 3. 클릭, 선택과 실행

Task 카드와 목록 행의 명시적 종료점 체크박스는 수정키 없이 여러 종료점을 추가·해제한다. 네이티브 Space와 터치도 같은 체크 동작을 제공한다. Task 본문 버튼은 클릭/Enter/Space로 상세만 열며 종료점 집합을 바꾸지 않는다. 체크 동작은 상세를 열거나 preview·승인을 요청하지 않는다.

목록의 펼침 화살표, 설정 버튼 등 독립 control은 자기 동작만 수행하며 Task 선택/실행을 중복 발생시키지 않는다. 상세 패널을 닫아도 종료점은 유지한다. 상단 초안에는 Goal/Task 이름과 개별 해제 및 전체 선택 해제를 제공한다. 검색·Goal 필터에 가려진 선택도 개수와 이름을 확인하고 해제할 수 있다.

목록은 mockup v2의 Goal 제목·개수, 단일 외곽 테두리와 얇은 행 구분선을 따른다. 각 행은 종료점 체크, Task Key·제목과 선택/미리보기 설명, 현재 상태, 직접 선행 Key, 펼침 버튼의 다섯 열이다. 그래프 카드 DOM·최소 높이·선택 테두리를 재사용하지 않는다. 연보라 배경은 상세 기준 Task이며 종료점 집합은 체크로 구별한다. 펼침은 여러 행에서 유지되고 검색·Goal 필터·보기 전환·목록 갱신으로 초기화하지 않는다. 펼친 영역에는 현재 Task에 등록된 내부 단계와 명시된 의존 관계, 상세 보기 버튼을 표시한다. 단계 색상은 동일 Graph의 Flow 관측 상태만 사용하며 미조회 상태를 완료로 추정하지 않는다. Task의 제목과 별도 본문은 Flow bundle의 Objective와 Description에 보존하며, 목록의 상세 진입과 상태·이력 안내는 그대로 제공한다. 좁은 목록에서는 제목을 줄바꿈하고 선행 열을 다음 줄로 옮겨 320px에서도 모든 제어를 유지한다.

선택은 실행 초안이다. 실제 claim은 실행 preview의 별도 승인 뒤에만 가능하다. 상단에는 초안 종료점/범위와 이미 승인된 active scope를 구분해서 표시한다. 검색과 필터는 실행 범위가 아니다. 미리보기 버튼은 선택 방식과 종료점/Goal 개수를, 승인 버튼은 실제 미완료 범위와 자동 선행 개수를 요약한다. 서로 의존하는 종료점도 선택할 수 있으며 공통 선행 중복 제거와 실행 중 선행 재사용은 Flow preview/admission이 판정한다.

미리보기의 내부 단계별 대기 이유는 같은 Task와 같은 사용자 안내를 중복 표시하지 않고 작업별로 묶어 펼쳐 확인한다. 진행 중이거나 결과 확인이 필요한 기존 실행과 범위 축소 이후에도 계속되는 실행 경고는 접힌 이유 설명 밖에 유지한다.
포함 작업은 범위 구성과 자동 선행 여부를 표시한다. 실행 전 Task lifecycle 값을 실제 실행 중/중단으로 번역하지 않으며, 진행 중인 실행은 별도의 기존 실행 관측으로 표시한다.

기본 동작은 `선택한 Task까지 실행`이다. 미완료 선행 업무를 자동 포함하고 공통 선행 작업은 중복 제거한다. 필요한 선행 Task가 모두 유효하게 완료되어 실제 미완료 범위가 D 하나일 때에만 `D만 실행`으로 표시한다. B가 실행 중이면 B를 기다리는 `D까지 실행`이며 B를 중복 실행하지 않는다. 사용자가 선행 조건을 무시하는 별도 단독 실행 모드는 없다.

상단의 세 가지 선택은 `현재 Project 전체`, `선택한 Goal`, `선택한 Task까지`다. 복수 Goal·종료점 선택을 지원한다. 초기 전체 범위는 현재 Project의 등록·승인된 작업 snapshot이며 다른 Project나 앞으로 등록될 작업을 포함하지 않는다.

## 4. 실행 범위 미리보기

Graph에는 종료점, 자동 포함된 미완료 선행 Task, 재사용할 완료 Task, 범위 밖 Task를 구분해 표시한다. 종료점은 강조 테두리/텍스트, 포함 선행은 별도 outline, 완료는 완료 icon, 범위 밖은 낮은 강조를 사용한다. 색상만으로 의미를 전달하지 않는다.

Preview에는 실제 대상 수, 재사용 수, 이미 실행 중인 작업, 범위 밖 실행, 현재 시작 후보와 대기 이유가 나타난다. 범위 추가와 교체를 구분한다. 축소 시 이미 실행 중인 Task를 자동 취소하지 않으며 남아 있는 실행을 명시한다.

Preview는 예약이 아니다. 승인 시 snapshot이 stale이면 Flow가 갱신 내용을 반환하고 화면은 조용히 다른 범위로 실행하지 않는다. Pending command, accepted receipt, rejected/conflict 상태를 구분하며 optimistic UI로 Task 성공·예약 획득을 먼저 표시하지 않는다.

종료점 완료 후 그 후속 Task가 이미 시작되지 않도록 admission을 Flow가 사전에 제한한다. UI가 마지막 event를 보고 scheduler를 뒤늦게 중지하는 방식으로 구현하지 않는다. `선택 범위 완료`와 `Goal 완료`도 별도 표시한다.

## 5. 병렬 관계 표시

Task 선택 시 선행, 후속, dependency상 함께 진행할 수 있는 Task를 한눈에 구분한다. Tooltip/상세에서는 무엇 때문에 막혔는지 owner reason을 보여준다.

- 의존성상 병렬 가능: 서로의 완료를 기다리지 않는 관계.
- 현재 시작 후보: active scope, 완료 조건, 실행 capacity와 workspace/effect 조건을 반영한 Flow의 후보 집합.
- 실행 중/호출 대기: 실제 NodeRun 실행과 선택한 provider/account slot 대기를 구분.
- 통합 대기: target ref별 Prepare/Gate/Review/Publish 예약을 기다리는 상태.

`병렬 후보 3개 / 현재 시작 후보 2개`처럼 집합의 capacity 한도를 설명한다. 같은 열에 배치되었다고 다음 열 전체를 기다리지 않는다. B와 C가 함께 실행 중 B만 완료되어도 자원이 허용하면 D가 시작할 수 있다.

공유 계정·workspace 대기는 badge/reason으로 표시하고 Task Graph의 영구 dependency Edge로 만들지 않는다. 별도 worktree에서 같은 source path를 수정할 예정이라는 사실은 병렬 금지가 아니라 integration conflict 위험 정보다.

## 6. 대형 Graph, 확대와 전체화면

14개/28개 예시는 목업의 시험 데이터이며 제품의 Task 수 상한이 아니다. 실제 node/edge bounding box로 canvas 크기를 계산하고 가로·세로 스크롤을 제공한다. Task 수가 늘었다고 읽을 수 없는 크기로 자동 축소하지 않는다.

Task 카드는 재제공 목업의 184px 너비·124px 기본 높이·12px 제목과 54px 열 간격을 사용한다. 긴 제목과 상태는 생략하지 않고 실제 렌더링 높이를 측정하여 카드와 열 배치를 늘린다. 분기·합류 열은 세로 중앙에 배치하고 선행 위치를 기준으로 안정적으로 정렬한다. 인접 열은 곡선과 화살표로 연결하며 여러 열을 건너는 간선은 카드 위의 별도 경로와 측면 통로로 우회한다. 열은 표시용 의존 깊이이며 같은 열의 완료를 기다리는 실행 barrier가 아니다.

카드에는 작업 이름·짧은 상태·선택 체크를 표시하고 병렬 관계는 점선 외곽, 범위 미리보기는 테두리와 짧은 표식으로 구별한다. 선택 종료점과 Flow가 반환한 범위 미리보기는 별개다. 원문 Task Edge/`requires_success` 목록을 기본 화면에 표시하지 않는다. 각 카드의 접근 가능한 설명과 선택 상세에서 작업 이름으로 선행 관계를 제공하며, 병렬 가능성은 실제 실행 허가를 의미하지 않는다. 선택·상태·범위가 갱신되어 카드 높이가 바뀌면 연결선도 다시 계산하고 scroll/zoom은 보존한다.

수동 확대·축소, 100%, 전체 맞춤, 선택 Task로 이동을 제공한다. 화면 갱신, 상세 열기/닫기와 보기 전환 때 가능한 범위에서 scroll/zoom을 보존한다. 사용자가 전체 맞춤을 요청한 때에만 전체 크기에 맞춘다.

전체화면은 sidebar와 장식용 제목을 숨기고 실행 범위·Graph·상세를 유지한다. Browser fullscreen이 거부되면 넓은 앱 레이아웃으로 대체한다. Esc 또는 복귀 버튼으로 돌아오며 modal이 열린 경우 modal부터 닫는다. 상세는 독립적으로 닫을 수 있다. 전체화면은 실행 상태나 scope를 바꾸지 않는다.

## 7. Task 상세와 Agent Lane

상세 상단은 objective, dependency, active scope 포함 여부, 현재 단계와 대기 이유를 보여준다. 내부 진행은 Implement → Prepare → Gate → Review → Publish와 추가 Fix/Review round로 표현한다.

저장된 선택이 없으면 실행 중인 최신 시도, 현재 대기·중단 단계의 시도 순으로 우선 열고, 없으면 단계의 최신 기록 하나를 연다. 단계 간 시간순은 추정하지 않는다. 다른 단계·이전 시도 선택은 접힌 실행 이력 안에 사람이 읽는 단계·시도 이름으로 제공한다. 업무 단계, 같은 단계의 retry와 review round를 혼동하지 않는다. 최신 시도라도 종료되었으면 현재 실행으로 부르지 않는다. 과거 Run의 로그·manifest·Artifact를 현재 것으로 표시하지 않는다. 조회 시각은 실행 시각과 구별하며, owner가 보관하지 않은 시작 시각은 미보고로 표시하고 브라우저 시각이나 ID에서 추정하지 않는다.

기본 탭은 개요, 대화·진행 로그, 변경·검토, 기술 정보다. 현재 작업 상태·이유는 그래프/목록과 같은 상태 projection으로 표시하며 선택한 시도의 결과·최근 활동·남은 작업은 별도로 보여준다. 로그에는 에이전트/도구의 읽기용 응답, 일부 출력과 호출 준비/사용량 기록을 구별한다. 새 기록 확인과 자동 따라가기는 사용자 선택이며 기본은 읽던 위치 유지다. 긴 출력은 펼침과 복사를 제공한다. 같은 실행의 로그 DOM과 펼친 기록은 갱신 때 보존하며 탭·메뉴 이동 및 새로고침 뒤 프로젝트/작업/실행/에이전트별 읽기 위치를 복구한다. 원본 로그는 저장소에 복사하지 않는다.

변경·검토는 원래 구현 C, 고정 head H, 후보 M, 구조 검사 결과, 독립 지적사항과 게시 대상 확인을 일반 텍스트로 제공한다. 검토 입력의 존재를 검토 통과로 표시하지 않는다. 내부 manifest·checkpoint·artifact binding·receipt는 기술 정보로 분리한다. 이력이 없거나 조회가 실패해도 선택을 다른 실행으로 바꾸지 않으며 재조회와 연결/인증 확인을 안내한다.

Agent Lane에서는 어떤 Agent가 무엇을 해왔고 현재 무엇을 기다리는지 대화 이력처럼 보여준다. 실행 중에도 메시지를 입력·보존할 수 있지만 접수/전달 대기/특정 invocation에 전달/거부를 구분한다. 메시지 identity와 실제 수신 Run을 기록하고, 중복 전송·retry로 이전 메시지를 중복 실행하지 않는다. 이미 끝난 Run에 전달했다고 표시하지 않는다.

B6-UI의 최소 메시지 경로는 기존 NodeRun/Lane에 대한 journal 접수와 허용된 안전한 invocation 경계의 전달이다. 별도 Room Request 실행이나 mid-turn steering을 선행 구현하지 않는다. Fixed input·권한·작업 목표를 바꾸는 요청은 단순 메시지로 반영하지 않고 Flow의 명시적인 새 admission 경계를 거친다. Reviewer의 봉인된 verdict가 사후 메시지로 바뀌지 않는다.

Studio는 기존 DB에도 독립 Lane 메시지 table과 trigger를 기동 transaction에서 멱등 생성한다. 메시지 저장소가 없거나 비어 있는 것은 정상 초기화 대상이다. 기존 journal·Run·예산·미정산 호출 및 메시지 receipt를 변환하거나 초기화하지 않는다. 기존 table에 필요한 column이 없거나 나머지 현재 저장 계약 검증이 실패하면 초기화 transaction 전체를 rollback한다.

## 8. 설정 페이지

기본 제품 문구는 프로젝트·목표·작업·작업 단계·실행, 구현·독립 검토·수정·예외
조정으로 통일한다. 목록과 실행 범위, 실행 이력은 조회된 목표·작업 이름을 사용한다.
이름이 없으면 확인 불가를 표시하고 내부 ID를 대신 노출하지 않는다. 정상 상태의
mutation 허용·command 없음·admission 면책 문구는 표시하지 않는다.
읽기 전용, 갱신 실패, 저장 충돌과 미확정 결과는 원인과 다음 행동을 본문에 유지한다.

실행·예산에는 동시 작업 수와 저장 상태만 표시한다. 기술 진단과 개발 세션 영역, 과거 설정·승인 기록 조회 폼은 두지 않는다. 별도 진단 화면은 필요해질 때 설계한다.
새 목표 등록은 제목·설명·작업 내용·선행 작업 폼과 게시 전 구성 확인을 제공한다. A/B/C → D를 체크박스로 구성하고 서버 오류를 해당 입력에 표시한다. 등록과 실행 승인은 분리한다. 취소는 초안을 보관하고, 응답 미확정 시 같은 등록으로 결과를 확인하며 성공 전까지 다른 등록을 만들지 않는다. 서버 template과 authoring 명령의 계약은 [Goal 작성](bridge-and-goal-authoring.md#기존-task-직접-입력)을 따른다. JSON 가져오기는 프로젝트 연결의 개발 도구에만 남긴다.

개발 세션과 실행 권한의 backend 계약은 유지하며 다음 권한 컴포넌트는 현재 운영 설정 화면에 연결하지 않는다. 독립 browser fixture에서 검증한다.

실행 권한은 개발 세션의 실제 대기 중인 작업을 기준으로 경로·허용 동작·적용 대상과
1/4/8시간의 유효 기간을 검토한다. 서버가 5분 동안 유효한 확인 화면과 exact approval
binding을 발급하며 브라우저는 해시·revision·승인 시각을 만들지 않는다. 실행 권한은
모델 선택과 별개다. 기본 도구 권한 안의 작업은 프로필 승인을 요구하지 않으며 코드
실행 승인은 해당 Run과 동일한 권한의 continuation에서 명령마다 다시 요구하지 않는다.
새 Run·경로 또는 검증 후보의 변경은 새로운 확인 대상이다.

`/api/development/permissions`는 서버의 실제 process/Gate 요청과 이미 승인한 기록을
표시한다. `/api/development/permission/preview`에서 대상을 선택하고,
`/api/development/permission/approve`에 발급된 preview identity와 명시 확인만 보낸다.
서버는 현재 대상·경로·프로필과 미리보기의 일치 및 만료를 검사하고 Studio owner에
승인을 요청한다. 임의 digest를 받던 HTTP 승인 경로는 제공하지 않는다.
Trusted-local은 명령 allowlist나 폴더 격리 환경이 아니다. PC 사용자 권한으로 다른 파일,
인증 정보와 네트워크에 접근할 수 있음을 일반 화면에서 알린다. 실제 Crew Tool 권한과
Flow origin/resource lease, Studio의 dispatch 시점 검사는 그대로 유지한다.

브라우저 재연결은 확인 전 preview를 폐기하고 미확정 승인 결과는 원래 command로 조회한다.
승인 receipt는 만료·회수 이후에도 조회할 수 있지만 재생이 권한 갱신을 뜻하지 않는다.
새 API 세션에서는 이전 preview로 승인할 수 없다. 회수는 새 명령을 차단하며 이미
실행 중인 효과의 종료·정산을 추정하지 않는다. 과거 정책·승인 기록은 owner API로 조회할 수 있으며 실행·예산 화면에는 노출하지 않는다.
재접속 자동 복구(#211), 상세 이력 재구성(#212)은 각각 별도 범위다.

### 실행·예산

작업 단계의 시간 제한 입력은 제공하지 않는다. 동시 작업 설정과 저장 충돌·미확정 결과를 처리하며, 기존 자원 소비와 checkpoint를 초기화하지 않는다. 현재 실행 정책의 시간 제한 제거는 Flow의 설정 command로 저장하고 trusted host ceiling은 운영자가 함께 해제한다. 네트워크·process의 개별 timeout은 유지한다. 토큰 기반 점검·추가 배분·복구는 [진행 예산 설계안](agent-run-budget.md#13-토큰-기반-진행-점검과-자동-예산-배분--후속-구현-설계안)이며 아직 실행 동작에 적용하지 않는다.

### 설정 → 역할별 모델 — Project 에이전트 설정

구현, 독립 검토, 수정, 예외 조정 역할 카드에서 프로바이더·모델·추론·속도(표준/Fast)를 한 줄의 드롭다운으로 직접 변경한다. 좁은 화면에서는 세로로 배치한다. 별도 편집 버튼이나 편집 폼은 없으며 지원되는 조합을 선택하면 Studio 검증과 기존 Crew CAS command로 바로 저장한다. WORKSPACE에는 별도 에이전트 메뉴를 두지 않는다. 설정 → 역할별 모델을 선택하면 설정 메뉴·제목·내용 레이아웃을 유지한 채 같은 설정 화면 안에서 역할 카드를 표시한다. 다른 설정으로 이동해도 카드의 초안과 저장 상태는 유지한다.

Studio의 전역 로그인 계정 projection에서 프로바이더별 모델 표시 이름, 지원 effort와 관측 tier metadata를 선택한다. Protocol/catalog 관측은 시스템이 연결한다. 에이전트별 계정 선택은 제공하지 않으며 모든 역할은 전역 로그인 계정과 로테이션 정책을 사용하며 역할 저장 계약에 계정 연결 필드를 두지 않는다. 전역 정책은 새 Run admission에서 확정한다. 화면 조회만으로 기존 설정을 다시 저장하거나 실행 중 binding을 변경하지 않는다. Fast는 관측 `TierOptions`의 Fast 표시와 정확한 wire ID를 사용하며 모델·effort와 독립이다. 미지원 이전 선택은 그대로 보여주고 명시적 재선택 전 저장을 막는다. 알려지지 않은 가격·배수는 표시하지 않는다.

역할별 미저장 초안과 저장 결과는 메뉴 이동과 동일 프로젝트 인증 갱신과 새로고침에도 프로젝트별 sessionStorage에서 복구한다. 다른 프로젝트 연결은 초안을 보관한 뒤 새 문서에서 재인증하여 기존 초안/미확인 command를 섞지 않는다. 각 카드에서 해당 역할만 저장하며 추가 capability와 다른 역할의 설정은 유지한다. 미지원 조합·검증 실패는 초안을 유지하고, 응답 유실은 동일 command로 결과를 다시 확인한다. Revision 충돌은 최신 값과 내 변경을 함께 표시하고, 명시적으로 다시 적용한 뒤 별도로 저장한다. 계정 연결 해제·관측 만료·권한 오류를 표시하며 기존 Run binding은 변경하지 않는다.

작업 동시성·예산·실행 권한 프로필은 별도 설정이다. 역할에 모델을 배정했다고 Tool 권한이 늘어나거나 provider 호출 자원이 예약되지는 않는다.

### 전역 — Provider 계정

Provider별 account 등록·수정·사용 중지, safe display name, priority, 운영 호출 상한, 공유 quota group과 credential reference를 제공한다. 다른 Project가 같은 계정을 사용해도 같은 예약 사실을 표시한다.

Enabled/인증 필요/cooldown과 Flow의 사용 중 reservation/unknown effect를 구분한다. Provider가 보고하지 않은 quota는 `미보고`로 표시한다. 비밀은 write-only로 입력하고 조회·browser storage·일반 log에 남기지 않는다. 계정 disable과 진행 중 호출 cancel은 별도 동작이다.

### 전역 — Rotation 정책

저장한 전역 정책은 역할을 다시 저장하지 않아도 다음 새 Run에 적용한다.
진행 중인 Run과 그 재전송은 admission에 확정한 정책과 출처를 유지한다.

Provider별 연속성 우선, 순차 분산, 여유 우선을 설정한다. 연속성 우선이 초기 기본이며 모든 역할에 전역 계정 선택 정책을 적용한다. 최근 선택 이유, 전환 이유, cooldown 범위와 대기 원인을 보여준다. 다른 provider/model fallback과 계정 rotation을 구분한다.

목업의 정상 종료/429/인증 실패/응답 유실 버튼은 simulator다. 실제 운영 UI는 원격 실행이 끝났다는 evidence 없이 예약을 해제하거나 성공을 만들어내지 않는다.

### 테마

색상은 token으로 분리한다. 승인된 예시는 Paper, Slate, Midnight, Graphite, Forest, Sand, Rose, Lavender, Ocean, Contrast다. 테마를 바꾸어도 상태/선택 의미는 텍스트·아이콘·선 모양으로 유지한다. 화면에 불필요한 `실시간 연결 중` 장식을 두지 않는다. 실제 stale/disconnected 상태는 데이터 freshness와 disabled mutation 이유로 표시한다.

### 패널과 표시 설정

탐색은 180–360px(기본 210px), 상세는 280–560px(기본 328px) 범위에서 독립 조절한다. 화면 크기로 제한된 실제 폭과 사용자의 선호 폭은 구분한다. 중앙 작업 공간은 가로 분할에서 최소 360px을 확보하고, 작업 영역 전체가 652px 미만이면 상세를 위로 쌓는다. 700px 이하에서는 탐색과 상세를 모두 세로로 배치하며, CSS와 controller는 동일한 viewport media query를 사용한다. 이때 전체 너비 패널의 손잡이는 조절 불가 상태를 알린다. 별도의 패널 접기·열기·폭 초기화 버튼이나 전용 도구 영역은 두지 않는다. 탐색은 항상 표시하고 상세는 Task 선택으로 열고 상세 내부 닫기 버튼으로 닫는다.

손잡이는 pointer capture로 마우스·펜·터치를 지원한다. 키보드는 좌우 방향키(10px, Shift 40px), Home/End를 제공한다. Esc·pointer cancel·capture 상실·창 focus 상실은 진행 중 드래그를 취소하고 기존 폭과 텍스트 선택을 복구한다. 손잡이 두 번 클릭은 기본 폭으로 복귀한다. 패널 조작은 DOM을 다시 생성하거나 실행 command를 보내지 않는다. Graph는 기존 ResizeObserver로 viewport를 복구하고 상세의 내부 스크롤·초안은 같은 DOM에 유지한다.

브라우저 localStorage의 `theora.display`는 폭·테마·목록/그래프 선호만 allowlist로 저장한다. 새 화면은 표시 선호를 복원하지만 선택한 Task identity나 상세 내용, 실행 상태는 저장하지 않는다. 명시적인 Task 선택은 상세를 연다. 잘못된 저장값은 표시 기본값으로 처리하고 storage 접근이 거부돼도 현재 화면은 동작한다. 계정·credential·인증·실행 command·receipt·업무 초안은 이 저장소에 포함하지 않는다.

## 9. API, 보안과 상태

사용자가 허용한 임시 로컬 개발 모드는 `--local-no-auth`로 명시한다. 이 경우 모든 로컬 브라우저가 Project metadata를 조회해 자동 연결하며 bearer 입력·브라우저 저장은 사용하지 않는다. IPv4 loopback bind, loopback peer, 정확한 Host/Origin, cross-site 거부와 기존 owner authority/CAS는 유지한다. 기본 인증 모드와 외부 연결의 보안 정책을 자동 변경하지 않는다. SSH와 외부 챗봇 인증은 후속 설계로 남긴다.

Bridge가 owner command/query를 사용하며 UI의 배열·local storage가 업무 정본이 되지 않는다. Flow가 Graph와 범위/ready, Crew가 role 설정, Studio가 account/Room/Lane, Maestro가 process/incident를 소유한다. 재접속은 event cursor와 snapshot revision을 재대조하며 보이지 않는 화면에서도 이미 승인된 scope를 임의로 바꾸지 않는다.

최소 UI는 local 운영을 기본으로 하고 명시 설정 없이 외부 interface에 노출하지 않는다. Origin/session 검증과 mutation 권한을 두며 local browser라는 이유로 외부 웹페이지의 명령을 신뢰하지 않는다. 런타임 제어·credential 입력·Git 관련 명령은 server-side 정책과 receipt를 거친다.

Pause는 새 admission 중지와 현재 실행의 drain을 구분한다. Resume는 현재 park 이유와 승인 budget/effect 조건을 다시 검사한다. 상태 직접 편집, 임의 success, blind replay와 unknown 자원 강제 회수는 제공하지 않는다. 상세 오류는 빈 화면 대신 재시도 가능한 조회 오류와 action 불가 이유로 표현한다.

일반 작업 공간은 개발 세션 상태·원시 JSON·수동 갱신 패널 대신 필요한 권한과 검토 동작을 자동으로 관측해 표시한다. 승인 범위와 일시정지는 별도 접기 영역에 유지한다. 구조 검사가 중단되면 작업 상세에서 완료된 구현을 보존하고 실패한 검사부터 다시 시작할 수 있다. 화면은 종료 근거 확인→예약 정산→새 Prepare/Gate/Review/게시를 기존 owner API로 연결하고 hash·revision·JSON 입력을 요구하지 않는다. 미확정 요청은 같은 command로 결과를 확인하며 기존 round 한도·예산·역할·모델을 변경하지 않는다.

## 10. B6-UI와 B7 acceptance

1. 실제 Flow command로 Goal/Task를 등록하고 목록과 Task Graph에서 같은 projection을 확인한다.
2. 체크박스의 클릭/Space/터치 복수 선택과 본문의 상세 열기가 분리되며 그 자체로 실행을 시작하지 않는다. 숨은 선택 해제·전체 해제·복수 Goal·의존 종료점·목록 전환을 검증한다.
3. 14개보다 큰 Graph에서 두 축 scroll, zoom, 100%, 맞춤, 전체화면·Esc와 상세 변경 후 위치 보존을 확인한다.
4. D까지/D만, 복수 종료점, 전체 Project/Goal 선택, 완료 재사용, active 선행 중복 금지와 F 이후 G admission 금지를 [실행 범위 acceptance](execution-scopes.md#8-최소-acceptance)로 검증한다.
5. 병렬 dependency 관계와 실제 capacity 대기, 개별 Task 조기 전진, 직렬 integration을 구분해 표시한다.
6. NodeRun 이력·Agent 로그·checkpoint·review와 candidate/ref identity가 owner receipt와 일치한다.
7. 역할 모델과 전역 계정/rotation 설정의 적용 revision, 사용 중 계정과 공유 group, credential 비노출을 확인한다.
8. 메시지 접수와 실제 전달을 구분하고 UI disconnect/reconnect·중복 command가 중복 Run/Tool effect를 만들지 않는다.
9. B7은 [현재 승인된 M9 범위](design/M9-B7-SELF-HOSTING-CUTOVER.md#목표와-완료-경계)에 따라 기존 UI 설정/acceptance와 실제 owner API 샘플의 등록·승인·병렬 진행·독립 review·개별 통합·D/E 후속 실행을 연결한다. UI에서 수행하지 않은 샘플 단계를 UI 실사용으로 기록하지 않으며 코드 작성 종료만으로 Task 완료를 표시하지 않는다.

UI fixture와 실제 backend acceptance를 구분한다. 승인된 v2를 열 수 있다는 사실만으로 B6-UI나 B7 완료를 선언하지 않는다. Full Design Room, sub-agent, 범용 Graph 편집기와 multi-project scheduler는 이번 최소 UI의 완료 조건이 아니다.

### 저장·재접속 복구

설정은 저장 중, 저장됨, 수정 중, 충돌, 결과 확인 필요를 구분한다. 미확정 요청은 비밀 없는 동일 원본을 전송 전에 탭 저장소에 보관하며 일치하는 owner receipt로만 확정한다. 새로고침/인증 갱신 후 결과 다시 확인을 제공하고 새 identity나 승인 기간을 자동 생성하지 않는다. 설정 충돌은 최신 값과 내 변경을 비교하고 명시적 다시 적용 후 별도 저장한다. 인증 만료는 프로젝트 연결에서 인증 갱신, 네트워크 오류는 연결 확인 후 재확인, 권한 부족은 관리자에게 편집 권한 요청으로 안내한다. 상세한 저장 경계와 검증은 [운영 화면 복구](../web/README.md#초안과-미확정-결과-복구)를 따른다.
