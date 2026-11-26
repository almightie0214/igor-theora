# Task 보드

## 소유와 후행 연결

- `route.tsx`는 `/tasks`, `view`가 있는 `/`, 그리고 `from=tasks`인 `/task/<goal>/<task>`를 `boardView !== 'graph'` 조건으로 연결한다(`graph/route.tsx`는 `boardView === 'graph'` 조건으로 같은 경로를 분담한다). `from=done`은 작업 이력(`history/route.tsx`), `from=decisions`는 결정 목록(`decisions/route.tsx`)이 맡아 각각 목록 옆에 상세를 열며, `from`이 없거나 `workspace`·그 밖인 `/task/<goal>/<task>`는 작업 공간(`workspace/route.tsx`)이 맡는다. query 없는 `/`는 작업 공간이다. 오래된 `goal` query는 목록을 제한하지 않고 생성하는 주소에서 지운다.
- 선행 `boardData`·`useBoardSearch`가 자료 투영·서버 match·읽기 취소/재개를 소유한다. 빈 검색은 본문 GET을 하지 않는다. 검색 중 상태는 최초 읽기·최초 실패·부분 결과·확정 0개·갱신 실패의 마지막 성공을 구분한다.
- `BoardScreen`은 route/project 목록 맥락, 임시 Goal 필터·running 칩을 소유한다. 열 폭·정렬 기억은 `HeaderServices`의 페이지 수명 표 기억 하나가 맡고, 프로젝트 선택 변경에 그 정렬만 초기화한다. `StatusBoard`의 **한 DataTable**이 묶음/비묶음/전체 0행에도 남아 전역 표 머리와 Goal 필터 수명이 프로젝트 행 존재에 종속되지 않는다. 프로젝트 띠와 상태 그룹을 평탄하게 조합하고 공용 표가 정렬·접힘·키 탐색을 맡는다. 프로젝트 접힘만 `boardProjectFolds`에 저장하며 상태 접힘은 화면 메모리에 남긴다. 보기/화면 왕복은 필터·정렬을 보존한다(Goal별 정렬은 `HeaderServices`의 페이지 수명 표 기억이 맡는다).
- 보드 목록 신원은 route/project이며 `from=tasks` Task 상세는 보드·그래프 `PanelLayout`의 상세 자리에 공용 `RetainedTaskDetail`로 열어 출처/Goal/Task별 초안·탭·스크롤을 보존한다. 우선순위 패널이 열려 있으면 Task 상세가 오른쪽 자리를 갖고 닫으면 우선순위 패널이 돌아온다. 목록의 프로젝트·검색 포함 여부로 상세 존재를 판정하지 않는다. `allTasks`는 모든 SSE 출처에 현재 검색의 보충 행을 출처 포함 키로 합친 자료이고 `tasks`는 목록 범위의 검색 후 미완료 행이다. 다른 출처에 같은 Goal/Task id가 있어도 섞지 않는다.
- `BoardContext`는 `address`, 목록 `tasks`, 범위 독립 `allTasks`, `projects`, 열린 `selectedTask`, 명시 열기/닫기 `onOpen(task)`을 준다. Goal별 본문·우선순위 패널·보드 보기 도구는 같은 `BoardTools` 소유점을 공유하며 `/tasks?view=graph`도 그 도구를 그대로 쓴다. 이미 착륙한 그래프의 별도 route/자료/배치는 복제하지 않는다.
- **web-board-drag**는 `StatusBoardProps`의 tasks, filter/onFilter, chip/onChip, onOpen을 소비하고 기존 `TableGroup.actions`에 그룹 동작을 연결할 수 있다. 실행 요청은 기존 `detail/ExecutionControls`의 `GroupExecutionControls`·`ExecutionController`를 재사용한다.
- Task 상세 본문은 공용 `RetainedTaskDetail`·`TaskDetail`이 소유하며 작업 공간(`WorkspaceDetail`)과 목록 화면(`PanelLayout`의 `taskPanelDetail`)이 함께 쓴다. Task 번호·로그 전체와 상세 안의 관련 Task/Goal 이동은 `taskDetailHref`의 최종 query 경계를 공유한다.

## 공통 연결과 수정 원인

공용 표·셸·헤더·실행 표시의 변경 범위는 현재 Task의 명시된 allowed 경로다. 그 밖의 공용 기능은 변경하지 않는다.

| 원인·소유점·찾기 기준 | 찾은 자리와 처리 |
| --- | --- |
| 내부 접힘만 가진 표로는 프로젝트 투영·접힘 기억을 연결할 수 없음. 기준: 접힘·선택 정책을 화면이 복제하는가 | DataTable/types에 controlled Set/불변 통지와 selectionBehavior 전달만 추가. 미지정 소비자는 내부 상태를 그대로 사용하고 보드만 replace를 쓴다. 그룹·정렬은 기존 표가 소유한다. |
| 상세가 섞인 목록 키와 opener 우선 반환. 기준: 상세 source/path가 목록 수명을 바꾸거나 명시 복귀 대상을 가리는가 | ScreenRegion의 board/tasks만 route/project 키로 고침. panel-focus는 유효한 명시 반환을 한 번 평가하여 우선한다. 보드는 마지막 상세 키의 현재 보이는 행, 없으면 자기 표 스크롤 영역을 돌려준다. 다른 화면의 초안 격리는 그대로다. |
| 화면 범위보다 오래 살아야 하는 실행 상태가 Activity 안에서 생성됨. 기준: 보드 범위 왕복·이탈이 실행 소유자를 바꾸는가 | StartingProject의 ConsoleData 안·Activity 밖에 기존 ExecutionProvider 한 개를 배치. 같은 Store의 보드 A/전체 전환에서 pending·오류·출처별 큐·generation을 공유하며 다른 Store는 격리한다. 실행 알고리즘은 변경하지 않는다. |
| 숨은 화면의 현재 project 비교로는 중간 선택 변경을 알 수 없음. 기준: 비활성 중 실제 범위 변경을 놓치거나 일반 탐색을 변경으로 오인하는가 | HeaderServices의 보존 경계가 선택 가능한 주소의 변경 순번만 기록한다. 보드는 재진입 때 마지막 소비 순번과 비교하여 기존 resetOrders 및 필터/칩 초기화를 실행한다. A→B→A·전체 왕복도 감지하되 비선택 화면·사용량 보고서 필터·같은 범위·검색·source·SSE·폭 변화는 세지 않는다. 접힘·너비·상세 초안·명령 상태는 초기화하지 않는다. |
| 목록 필터를 상세 존재로 잘못 사용함. 기준: 목록 포함 여부로 상세 대상 존재를 판정하는가 | BoardScreen의 목록 `tasks`와 상세 `allTasks` 투영을 분리. 기본 상세 본문으로 A/B 같은 id, 검색 대기·검색 제외·foreign 주소와 닫기 후 목록 맥락을 검사한다. |
| 등록 이름 정본을 snapshot/행으로 역전함. 기준: registry 이름을 snapshot/행 이름으로 덮는가 | BoardScreen은 HeaderServices 이름을 그대로 쓰고 prefix만 snapshot에서 보충한다. model은 item.name을 행 이름으로 쓴다. 실행의 targetFromState도 caller project_name만 보존하고 최신 상태·generation·missing·확인 직전 재검증은 유지한다. 이름 미제공 때 행/id fallback도 유지한다. |
| 최초 base 대기·조회 불가를 전체 빈 배열과 동일시함. 기준: 미관측/일부 실패를 확정 0개로 바꾸는가 | HeaderServices의 ProjectSources가 등록 목록·pending·complete·error를 한 상태로 소유한다. 최초/갱신 대기는 complete=false, 완전 성공만 true이고 실패·partial은 false다. 기존 목록·오류를 보존하고 완전 성공에 오류를 지운다. readiness 무효화는 입력 key 변경 렌더에서 처리하고 effect는 GET·취소만 맡는다. BoardScreen은 출처별 base/tasks 관측과 이를 결합한다. tasks:null은 관측된 빈 값, 미제공은 미관측이다. 표와 필터 수명은 끊지 않는다. |
| 명시 출처를 등록 목록에 포함된 것으로 가정함. 기준: 명시 출처의 관측·행 투영이 registry 포함 여부에 종속되는가 | BoardScreen의 projects 투영에서 명시 address.project가 없을 때만 보충해 observation·matches·검색이 같은 출처 목록을 쓴다. 등록 이름·오류가 있으면 정본으로 유지하며 시작 출처 A와 다른 명시 B의 []/null/실제 행을 지연·실패 등록 조회 중에도 구별한다. 상세 allTasks의 독립 출처 보충은 유지한다. |
| 선택 통지를 activation으로 오인함. 기준: 화살표 선택·마우스 선택·Enter/touch action을 중복 탐색하는가 | StatusBoard 입력 경계에서 마우스 선택만 `onOpen`에 연결하고 Aria row action은 키보드/터치/virtual activation을 맡긴다. 행 본문 double-click의 추가 action만 막고 내부 제어·링크·열 손잡이는 유지한다. |
| 자손 collection의 commit이 부모 lifecycle 뒤에 끝남. 기준: 사라진 조작의 focus가 body/grid에 남는가 | BoardFocus가 실제 제거를 관찰해 같은/다음 그룹 또는 표 스크롤 영역으로 인계한다. 외부 입력·숨은/inert 화면에는 개입하지 않는다. GoalFilter는 전체 0행에서도 살아 있는 머리 트리거로 복귀한다. |

위 기준으로 보드 전체·board.spec.ts와 승인한 공용 연결을 검색했다. 보드가 스스로 상세를 만들지 않으므로 보드 안의 상세 슬롯과 그 죽은 분기를 모두 지웠다. 실행 소유자는 `ShellServices`의 `ExecutionProvider` 하나이며 보드·그래프·프로젝트·작업 공간이 그 소유자를 소비한다(`web/src/screens/board/Execution.test.tsx`의 ‘shares one execution owner …’ 검사). 서버 API·SSE·번역·옛 콘솔 서빙·운영 자료는 변경하지 않았다.

## 옛 시나리오 대응

| 옛 기능 | 새 검사 |
| --- | --- |
| console_board_columns: Goal/Task/진행/동작, 표시 상태 그룹 순서, 닫힌 선행 제외, 참조·진행·답 접수, 번호 정렬 3상태 | Board.test.tsx 및 선행 model.test.ts; 공용 DataTable/width/resize 검사 |
| Goal 필터의 찾기·다중 선택·체크·개수·0개 보존·키보드·지우기·Escape/바깥 누름 | 선행 GoalFilter.test.tsx, Board.test.tsx, board.spec.ts의 실제 입력 ArrowDown/Enter |
| 묶음/비묶음의 다른 프로젝트 Goal만 선택·마지막 행 SSE 완료/제거·전체 0행 입력/포커스 유지 | Board.test.tsx |
| running 칩, 프로젝트 묶기·영속 접힘·상태 접힘 기억 | Board.test.tsx, DataTable.test.tsx의 controlled folds |
| console_route_board/list: legacy 주소·행/Enter 상세 열기·다른 출처 상세·목록 맥락·필터/정렬·초안·포커스/스크롤·가린 목록 비활성 | Navigation.test.tsx, WorkspaceIntegration.test.tsx, ScreenRegion/PanelLayout.test.tsx, board.spec.ts |
| console_rows: 본문 GET 없는 base/rows 갱신·출처 격리·키 신원·검색 match/오류/재개 | Board/Navigation/SearchView.test.tsx 및 선행 Search.test.tsx; 원본 병합·JSON·cursor는 data 검사 재사용 |
| 행 실행·출처/generation·중복/비활성·접수/SSE·거부/미확인·재시작 확인·A/전체 공유 큐·이탈 중 SSE/늦은 응답 | Execution.test.tsx, 기존 detail/execution.test.tsx 및 ShellServices.test.tsx |
| language_board_contract의 플랫폼 표시 언어 | Board.test.tsx의 선택 언어와 선행 model 검사; 서버 번역 계약은 기존 Go 검사 유지 |
| 화면 도구 좁힘·메뉴 선택/포커스·단일 touch activation | BoardTools/Navigation.test.tsx, board.spec.ts의 실제 touch와 긴 번역 |
| 200행 중 1행 native rows→DOM 갱신→다음 frame, 행 신원·열린 메뉴·포커스·선택·스크롤, 후속 칩 소멸 복귀 | Board.test.tsx, board.spec.ts |
| Goal 머리/finished/우선순위, 묶음 선택/끌기/그룹 실행, 상세 API/탭/로그/질문 | 각각 web-board-goal, web-board-drag, web-detail/web-log와 web-parity 몫 |

손으로 만든 DOM fixture나 옛 JS는 import하지 않는다. 색·CSS·치수를 동작 테스트에서 단언하지 않는다.

## workspace 상세 생산 연결 (web-detail-workspace-link)

이번 연결 뒤의 정본은 이 절이다. 아래 과거 Round 3 측정·실행 기록은 당시 보드 구현의 기록이며 현재 후보의 실행 근거로 재사용하지 않는다.

| 원인·주인·찾기 기준 | allowed 및 승인 경로에서 찾은 자리와 처리 |
| --- | --- |
| Task 주소를 보드/작업 공간이 나누어 소유하고 source를 목록 필터와 혼동함. 기준: `/task` 소유 및 source/project가 실제 대상과 목록 수명에 함께 쓰이는가 | workspace/board route를 분리하고 workspace navigation은 기존 `resolveTaskRef`를 소비한다. ScreenRegion은 workspace 목록 project별 수명만 보존한다. 목록 밖 완료 Task도 실제 source의 상세를 읽는다. |
| 주소별 진행 재생성이 초안·읽기 위치를 잃게 함. 기준: 루트·Goal·연결 대화·Task 주소 변경이 같은 실제 영역을 교체하는가 | WorkspaceScreen 내부만 source/종류/ID별 Activity로 보존한다. 최초 대화 연결 해석은 기존 공유 index가 정산될 때까지 한 번만 기다려 임시 chat 영역과 Goal 영역이 같은 상세 GET을 중복 생성하지 않는다. index 실패 후에는 직접 대화를 읽고 후속 registry 갱신으로 다시 숨기지 않는다. 명시 대화의 원시 연결은 registry 투영 밖이어도 소비한다. |
| 화면 표시와 문서 visible을 한 수명으로 오인함. 기준: 가린 진행이 입력·로그·타이머 수요를 계속 갖거나 문서 숨김이 상세 닫기가 되는가 | WorkspaceArea가 현재 영역/휴대폰 목록/wide·선택 progress 표시를 계산한다. WorkspaceDetail의 실제 표시와 document visibility를 합친 읽기 demand를 분리하고 선행 progressDemand를 소비한다. Workspace의 내부 실행 provider를 제거하여 ShellServices 공용 소유자를 가리지 않는다. |
| 상세의 지역 query를 다음 Task에 누수함. 기준: Task 이동 최종 URL에 이전 run/decision/tab/raw가 남는가 | `taskDetailHref` 한 경계에서 지운다. TaskList 번호/로그 전체와 선행 Goal·개요·후행 슬롯의 이동이 이 경계를 소비한다. 목록 query와 명시 from의 tasks/done/decisions, 직접·workspace의 대상 Goal 복귀를 보존한다. |
| 행 action이 focus capture보다 먼저 라우트를 떠남. 기준: 현재 source/Goal/Task의 실제 opener를 공용 복귀 소유자에 전달하는가 | 검토자 승인 BoardScreen 경계에서 StatusBoard onOpen·onRowAction, GoalBoard onOpen, RowActions onOpen을 함께 처리한다. 공통 open을 우회하는 TaskCell Link는 click capture로 같은 경계를 소비한다. 실제 사용 가능한 내부 링크/컨트롤 focus는 보존하며 수정키/새 탭 누름은 건드리지 않는다. 별도 복귀 소유자는 만들지 않는다. |
| portal focus와 재연결 grid parking이 저장 opener를 덮거나 복귀를 취소함. 기준: 현재 화면 DOM 소유가 없는 focus나 같은 표의 임시 grid focus를 사용자 이동으로 처리하는가 | 검토자 승인 ScreenReturn의 remember/start/moved/restoreTable 한 소유점에서 구별한다. 실제 TablePublicationContext 게시를 기다리고 헤더·다른 표·source·사용자 이동과 유효한 하위 인계는 계속 존중한다. RetainedRegion/BoardFocus는 별도 기존 수명으로 유지하고 복제하지 않는다. |
| 보존 화면 effect 재연결을 새 패널 선택으로 오인함. 기준: 같은 id 재연결이 제목으로 강제 진입하는가 | 검토자 승인 panel-focus에서 마지막 처리 id를 보존한다. 최초 열기·실제 id 변경·닫힘 이후 재열기는 제목 진입을 유지한다. PanelLayout의 BoardScreen/ProjectsScreen 소비, LayoutFocus 배치 인계, ScreenReturn.coveredTitle 복귀는 변경하지 않는다. |
| 통합 fixture가 상세 자료/생산 route를 갖지 않거나 happy-dom media listener 초기값을 오해함. 기준: 완료 상세가 live 목록에서만 파생되거나 신규 영역의 첫 resize가 무시되는가 | 보드 fixture는 server 완료 자료와 live 행을 전체 신원으로 합치고 기존 fetch 실패·지연 주입을 유지한다. workspace test-harness는 happy-dom 네이티브 MediaQueryList의 listener를 구독 시 현재 값으로 초기화한다. 손으로 만든 DOM 대역은 없다. |
| 실행과 조회를 총 요청 수의 무제한 허용으로 섞음. 기준: 다른 method/추가 GET을 필터로 숨기거나 length/every로 통과시키는가 | Execution 검사는 POST·정상 Goal GET·취소/재시도·성공 판본 캐시·관련/무관 SSE를 분리하고 원시 전체 method/path/개수도 비교한다. 시작 시 registry 보충에 따른 index 두 읽기와 각 composer 진입의 settings 재검증도 명시한다. 쓰기 성공 직후에는 POST 외 후속 GET이 없다. |

검사 분담: 선행 WorkspaceDetail/TaskDetail/ScreenReturn 단위 검사는 표면·슬롯·게시/복귀 알고리즘을 계속 소유한다. WorkspaceIntegration은 실제 RoutedApp과 workspace/board route를 조립하여 원 DOM·초안·선택·실제 스크롤 소유자·opener, A/B 같은 ID, 직접 완료 Task, 연결 대화, 실제 링크로 만든 history, SSE·문서 숨김/복귀와 화살표 왕복을 검사한다. Navigation/Finished/GoalBoard/Priorities는 실제 상세 닫기·뒤로로 보드 상태/finished 캐시/1400·800·390 포커스 복귀를 검사한다. board e2e 두 파일은 기존 smoke와 실제 상세 왕복만 바꾸며 새 상세 Chromium 시나리오는 원 web-detail의 detail.spec.ts 몫이다.

200행 측정은 **상세 없는 조건**(`detailOpen=false`, `legacyComparison=false`)이다. 상세를 연 옛 측정과 동일 조건의 성능 대조를 충족했다고 주장하지 않는다. 서버 API·SSE·번역·옛 콘솔, 다른 화면의 내부 provider, 보드 미사용 슬롯 정리는 이 Task 밖이다. 전체 gate와 독립 리뷰 조건은 유지한다.

## 증거와 한계

- 직전 후보는 읽기 전용 runs 메타데이터 조회에서 run 3500 capture의 `a8b63cc0764632be31df1ab235a81dca83fb5bd1`로 확인했다. 그 소스의 BoardTools·StatusBoard·board.spec.ts를 읽어 필요한 행 입력 분리와 반응형 메뉴를 반입했으며 전체 patch를 자동 적용하지 않았다. 이전 review는 반려였고 그 후보는 완료 근거가 아니다.
- 주소 경계 보완 전 중간 판본의 보드·셸 fixture 실행은 새 통합 base에서 재빌드한 앱이다. 원시 200행 측정은 **352.39999997615814ms**, 1 running·1 paused·198 ready 중 Task 199 제목 하나 변경, Chromium 157.0.4341.60 / Windows 10.0.26300 / Ryzen 7 9700X / 1440×900이다. 경계는 native rows dispatch→실제 DOM 갱신 후 다음 animation frame이다. 같은 실행에서 열린 메뉴·포커스·선택·스크롤·모든 행 신원과 후속 칩 제거 복귀, fixture smoke와 셸 두 탐색 왕복을 확인했다. 이 구현자 run에서는 빌드/브라우저 검사를 직렬로 실행했다. 호스트의 다른 Task/프로세스 부하는 통제하지 않았다.
- 중간 판본은 입력 908의 운영자 보존 답 뒤 `I:\project\igor-theora\.theora\evidence\react-console\board-run3651-rows-measurement.json` 원문을 읽어 확인했다. 실행 참조 `3651/run_95521cccd8fa716a504503e571e4b4c6`·build `3651/run_6b6a687e33330ccb2b685cdd7f13b511`·digest `21d43ea09667acebd680c83d82fe5d68babbe655450f100c239dda082e1b8487`이며 최종 후보 결과로 재사용하지 않는다. 운영자가 같은 시각 vertex-gemini Goal의 호스트 부하를 별도 기록했다. 이 관측만으로 코드 회귀가 없다고 결론 내리지는 않는다.
- 입력 909로 보존한 `I:\project\igor-theora\.theora\evidence\react-console\board-run3651-final-rows-measurement.json`도 원문을 읽어 **242ms**, build `3651/run_ea0922e358c892d849e3731ed437c52a`·실행 `3651/run_86f118409fbd13df771eb383ca7c955d`·digest `7e8c94a4916d2c747c7c7de7fd594198f0b157aadb3730ae0e6f693007ddb1fc`를 확인했다. 파일의 FINAL 표시는 당시 전달 기준이며, 그 뒤 발견한 최초 관측 경계 결함(D448) 수정 전 판본이다. 현재 후보의 최종 증거로 재사용하지 않는다. 두 파일의 원문은 덮어쓰지 않는다.
- 위 과거 기록은 이번 Round 3 후보의 증거가 아니다. 과거 실행 대화·질문·측정을 조회하거나 복원하지 않고 현재 소스로 검사했다. 이번 실행과 보존 상태는 아래에 따로 기록한다.
- Playwright 원본 attachment: `web/test-results/board-measures-one-native--9ce3b--focus-selection-and-scroll/board-rows-measurement.json`. 예약 evidence 경로는 직접 쓰거나 우회하지 않으며 별도 운영자 보존 답과 절대 경로 원문 확인 뒤에만 보존 완료로 인용한다.
- 이전 149/205/225.9/182.8/173.4/191.2/164.5ms와 run 3354의 동시 실행 302.5ms는 이번 후보 결과가 아니다. 기존 파일은 덮어쓰지 않는다. 옛 콘솔과 같은 PC·같은 조건의 2배 기준 최종 판정은 web-parity가 맡는다.
- 웹 종합 검사는 엔진의 착륙 전 gate(`theora.gate.json`의 웹 gate 명령) 몫이다. 고정 후보의 전체 gate exit 0 및 독립 리뷰 PASS는 아직 미확인이다. 실제 기기·Safari·IME·보조기기 사용감·시각 검수도 자동 동작 검사로 대신하지 않는다.

### Round 3 현재 소스 검사

- `Board.test.tsx`의 단일 출처 표를 시작 A/명시 A·B × tasks []/null/실제 행으로 넓혔다. 등록 대기·실패·갱신 중에도 관측 값과 표·열린 combobox·입력·포커스·행 신원이 남는지, 등록 이름과 해당 출처 오류가 뒤에 오면 정본으로 반영하는지 확인한다. 수정 전에는 B의 세 행이 모두 실패했다(`3828/run_f3630508a1236a58a3a6c5481a9eea10`).
- 최종 동작 소스에서 보드·헤더·표·셸·실행의 변경 경로 한정 Vitest 12파일 167개가 성공했다(`3828/run_f5e392af28519ea479d418097eab3e4c`). Header 등록 조회 회귀는 숨김/재진입 갱신도 포함한다. typecheck(`3828/run_d21167513474ce77d8219e2a5965bafc`)와 변경 경로 eslint(`3828/run_dc480cbbab1209adfa36c54f9a6e31f9`)도 성공했다. Vitest 출력에는 빈 href 및 기존 act 경고가 남아 있으며 경고가 없었다고 주장하지 않는다.
- build `3828/run_38482fc66bed36a9f96740c74a34d337` 뒤 직렬 실행한 `board.spec.ts shell.spec.ts --workers=1`은 6개 성공했다(`3828/run_834bfb5d83d4dd87559da2b0ebcf37f8`). 두 실행의 엔진 시작/끝 tree가 검사 입력 판본의 기준이다. 이후 변경은 이 README의 보고뿐이며 앱·검사 소스는 바꾸지 않았다.
- 이번 200행 측정은 **200.9000000357628ms**다. 입력은 1 running·1 paused·198 ready, Task 199 제목 1행 변경, 1440×900, Chromium 157.0.4341.60 / Windows 10.0.26300 / Ryzen 7 9700X이며 경계는 native rows dispatch→DOM 갱신 뒤 다음 animation frame이다. 같은 검사에서 메뉴·포커스·선택·스크롤·행 노드 유지와 후속 칩 제거 포커스 복귀를 확인했다. 호스트의 다른 프로세스 부하는 통제하지 않았다. 옛 콘솔 동일 조건 2배 기준은 web-parity의 몫이다.
- 입력 957에서 운영자가 원문을 덮어쓰기 없이 보존했다고 답했다. `I:\project\igor-theora\.theora\evidence\react-console\board-run3828-round3-rows-measurement.json`과 같은 폴더의 `board-run3828-round3-rows-measurement.provenance.json`을 직접 읽어 attachment의 조건·측정값 및 위 두 실행 참조와 대조했다. provenance의 build/e2e 시작·끝 tree는 모두 `772a6ef046a3598c7d2b5cf091ed077c08f97df3`이며, 원문 SHA-256은 운영자 기록상 `8bc0a9cc5a9a4399adfcad57b0327ec3ba7bccacb0f9ad3084c0c91132d56dc9`다. 예약 경로는 구현자가 직접 쓰거나 우회하지 않았다.
