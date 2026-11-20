# Task 보드

## 소유와 후행 연결

- `route.tsx`는 `/tasks`, `view`가 있는 `/`, Task 목록 출처의 `/task/<goal>/<task>`를 연결한다. query 없는 `/`는 작업 공간이다. 이미 통합된 graph route의 목록 주소는 빼서 중복 등록하지 않는다. 오래된 `goal` query는 목록을 제한하지 않고 생성하는 주소에서 지운다.
- 선행 `boardData`·`useBoardSearch`가 자료 투영·서버 match·읽기 취소/재개를 소유한다. 빈 검색은 본문 GET을 하지 않는다. 검색 중 상태는 최초 읽기·최초 실패·부분 결과·확정 0개·갱신 실패의 마지막 성공을 구분한다.
- `BoardScreen`은 route/project 목록 맥락, 임시 Goal 필터·running 칩·표 선호·상세 탐색을 소유한다. `StatusBoard`의 **한 DataTable**이 묶음/비묶음/전체 0행에도 남아 전역 표 머리와 Goal 필터 수명이 프로젝트 행 존재에 종속되지 않는다. 프로젝트 띠와 상태 그룹을 평탄하게 조합하고 공용 표가 정렬·접힘·키 탐색을 맡는다. 프로젝트 접힘만 `boardProjectFolds`에 저장하며 상태 접힘은 화면 메모리에 남긴다. 보기/상세/화면 왕복은 필터·정렬을 보존한다.
- 보드 목록 신원은 route/project이고 상세 `PanelDetail.id`는 출처/Goal/Task다. 목록의 프로젝트·검색 포함 여부로 상세 존재를 판정하지 않는다. `allTasks`는 모든 SSE 출처에 현재 검색의 보충 행을 출처 포함 키로 합친 자료이고 `tasks`는 목록 범위의 검색 후 미완료 행이다. 다른 출처에 같은 Goal/Task id가 있어도 섞지 않는다.
- `BoardSlots.view(context)`는 후행 **web-board-goal**의 Goal별 본문 자리다. context는 `address`, 목록 `tasks`, 범위 독립 `allTasks`, `projects`, 명시 열기 `onOpen(task)`를 준다. 완전한 Goal 머리·finished·우선순위는 후행이 data context에서 읽는다. `tools(context)`는 넓은 보기의 후행 도구 자리이며 좁은 보기의 추가 도구 반입은 그 후행이 같은 메뉴 소유점에서 완성해야 한다. 이미 착륙한 그래프의 별도 route/자료/배치는 복제하지 않는다.
- **web-board-drag**는 `StatusBoardProps`의 tasks, filter/onFilter, chip/onChip, selected, onOpen/onToggle를 소비하고 기존 `TableGroup.actions`에 그룹 동작을 연결할 수 있다. 실행 요청은 기존 `detail/ExecutionControls`의 `GroupExecutionControls`·`ExecutionController`를 재사용한다. 묶음 선택·끌기·그룹 일괄 실행·우선순위 저장은 이번 구현에 없다.
- **web-detail**은 `BoardSlots.detail(context, task, close)`로 PanelDetail을 공급한다. id에는 출처/Goal/Task를 모두 넣는다. 현재 기본 본문은 전체 제목·표시 상태·진행과 막힘 원문 요약이다. 상세 API·탭·로그·질문 작성은 후행 몫이다. `onOpen`은 현재 항목도 열린 채 유지하며, `onToggle`은 목록 행 재선택만 닫는다.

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
| 선택 통지를 activation으로 오인함. 기준: 화살표 선택·마우스 선택·Enter/touch action을 중복 탐색하는가 | StatusBoard 입력 경계에서 마우스 선택만 toggle에 연결하고 Aria row action은 키보드/터치/virtual activation을 맡긴다. 행 본문 double-click의 추가 action만 막고 내부 제어·링크·열 손잡이는 유지한다. |
| 자손 collection의 commit이 부모 lifecycle 뒤에 끝남. 기준: 사라진 조작의 focus가 body/grid에 남는가 | BoardFocus가 실제 제거를 관찰해 같은/다음 그룹 또는 표 스크롤 영역으로 인계한다. 외부 입력·숨은/inert 화면에는 개입하지 않는다. GoalFilter는 전체 0행에서도 살아 있는 머리 트리거로 복귀한다. |

위 기준으로 보드 전체·board.spec.ts와 승인한 공용 연결을 검색했다. 범위 밖 후속은 history/scope.ts의 별도 선택 순번과 graph/GraphScreen.tsx·projects/ProjectsScreen.tsx의 내부 ExecutionProvider다. 이번 변경만으로 모든 화면이 단일 실행 소유자를 소비한다고 주장하지 않는다. 서버 API·SSE·번역·옛 콘솔 서빙·운영 자료는 변경하지 않았다.

## 옛 시나리오 대응

| 옛 기능 | 새 검사 |
| --- | --- |
| console_board_columns: Goal/Task/진행/동작, 표시 상태 그룹 순서, 닫힌 선행 제외, 참조·진행·답 접수, 번호 정렬 3상태 | Board.test.tsx 및 선행 model.test.ts; 공용 DataTable/width/resize 검사 |
| Goal 필터의 찾기·다중 선택·체크·개수·0개 보존·키보드·지우기·Escape/바깥 누름 | 선행 GoalFilter.test.tsx, Board.test.tsx, board.spec.ts의 실제 입력 ArrowDown/Enter |
| 묶음/비묶음의 다른 프로젝트 Goal만 선택·마지막 행 SSE 완료/제거·전체 0행 입력/포커스 유지 | Board.test.tsx |
| running 칩, 프로젝트 묶기·영속 접힘·상태 접힘 기억 | Board.test.tsx, DataTable.test.tsx의 controlled folds |
| console_route_board/list: legacy 주소·행 재선택/Enter 닫기·다른 출처 상세·목록 맥락·필터/정렬·초안·포커스/스크롤·좁은 목록 inert | Navigation.test.tsx, ScreenRegion/PanelLayout.test.tsx, board.spec.ts |
| console_rows: 본문 GET 없는 base/rows 갱신·출처 격리·키 신원·검색 match/오류/재개 | Board/Navigation/SearchView.test.tsx 및 선행 Search.test.tsx; 원본 병합·JSON·cursor는 data 검사 재사용 |
| 행 실행·출처/generation·중복/비활성·접수/SSE·거부/미확인·재시작 확인·A/전체 공유 큐·이탈 중 SSE/늦은 응답 | Execution.test.tsx, 기존 detail/execution.test.tsx 및 ShellServices.test.tsx |
| language_board_contract의 플랫폼 표시 언어 | Board.test.tsx의 선택 언어와 선행 model 검사; 서버 번역 계약은 기존 Go 검사 유지 |
| 화면 도구 좁힘·메뉴 선택/포커스·단일 touch activation | BoardTools/Navigation.test.tsx, board.spec.ts의 실제 touch와 긴 번역 |
| 200행 중 1행 native rows→DOM 갱신→다음 frame, 행 신원·열린 메뉴·포커스·선택·스크롤, 후속 칩 소멸 복귀 | Board.test.tsx, board.spec.ts |
| Goal 머리/finished/우선순위, 묶음 선택/끌기/그룹 실행, 상세 API/탭/로그/질문 | 각각 web-board-goal, web-board-drag, web-detail/web-log와 web-parity 몫 |

손으로 만든 DOM fixture나 옛 JS는 import하지 않는다. 색·CSS·치수를 동작 테스트에서 단언하지 않는다.

## 증거와 한계

- 직전 후보는 읽기 전용 runs 메타데이터 조회에서 run 3500 capture의 `a8b63cc0764632be31df1ab235a81dca83fb5bd1`로 확인했다. 그 소스의 BoardTools·StatusBoard·board.spec.ts를 읽어 필요한 행 입력 분리와 반응형 메뉴를 반입했으며 전체 patch를 자동 적용하지 않았다. 이전 review는 반려였고 그 후보는 완료 근거가 아니다.
- 주소 경계 보완 전 중간 판본의 보드·셸 fixture 실행은 새 통합 base에서 재빌드한 앱이다. 원시 200행 측정은 **352.39999997615814ms**, 1 running·1 paused·198 ready 중 Task 199 제목 하나 변경, Chromium 157.0.4341.60 / Windows 10.0.26300 / Ryzen 7 9700X / 1440×900이다. 경계는 native rows dispatch→실제 DOM 갱신 후 다음 animation frame이다. 같은 실행에서 열린 메뉴·포커스·선택·스크롤·모든 행 신원과 후속 칩 제거 복귀, fixture smoke와 셸 두 탐색 왕복을 확인했다. 이 구현자 run에서는 빌드/브라우저 검사를 직렬로 실행했다. 호스트의 다른 Task/프로세스 부하는 통제하지 않았다.
- 중간 판본은 입력 908의 운영자 보존 답 뒤 `I:\project\igor-theora\.theora\evidence\react-console\board-run3651-rows-measurement.json` 원문을 읽어 확인했다. 실행 참조 `3651/run_95521cccd8fa716a504503e571e4b4c6`·build `3651/run_6b6a687e33330ccb2b685cdd7f13b511`·digest `21d43ea09667acebd680c83d82fe5d68babbe655450f100c239dda082e1b8487`이며 최종 후보 결과로 재사용하지 않는다. 운영자가 같은 시각 vertex-gemini Goal의 호스트 부하를 별도 기록했다. 이 관측만으로 코드 회귀가 없다고 결론 내리지는 않는다.
- 입력 909로 보존한 `I:\project\igor-theora\.theora\evidence\react-console\board-run3651-final-rows-measurement.json`도 원문을 읽어 **242ms**, build `3651/run_ea0922e358c892d849e3731ed437c52a`·실행 `3651/run_86f118409fbd13df771eb383ca7c955d`·digest `7e8c94a4916d2c747c7c7de7fd594198f0b157aadb3730ae0e6f693007ddb1fc`를 확인했다. 파일의 FINAL 표시는 당시 전달 기준이며, 그 뒤 발견한 최초 관측 경계 결함(D448) 수정 전 판본이다. 현재 후보의 최종 증거로 재사용하지 않는다. 두 파일의 원문은 덮어쓰지 않는다.
- 위 과거 기록은 이번 Round 3 후보의 증거가 아니다. 과거 실행 대화·질문·측정을 조회하거나 복원하지 않고 현재 소스로 검사했다. 이번 실행과 보존 상태는 아래에 따로 기록한다.
- Playwright 원본 attachment: `web/test-results/board-measures-one-native--9ce3b--focus-selection-and-scroll/board-rows-measurement.json`. 예약 evidence 경로는 직접 쓰거나 우회하지 않으며 별도 운영자 보존 답과 절대 경로 원문 확인 뒤에만 보존 완료로 인용한다.
- 이전 149/205/225.9/182.8/173.4/191.2/164.5ms와 run 3354의 동시 실행 302.5ms는 이번 후보 결과가 아니다. 기존 파일은 덮어쓰지 않는다. 옛 콘솔과 같은 PC·같은 조건의 2배 기준 최종 판정은 web-parity가 맡는다.
- `npm run check`와 이를 감싸는 Go webcheck 종합 검사는 엔진의 착륙 전 gate 몫이다. 고정 후보의 실제 webcheck 대상·종료·캐시 여부, 전체 gate exit 0 및 독립 리뷰 PASS는 아직 미확인이다. 실제 기기·Safari·IME·보조기기 사용감·시각 검수도 자동 동작 검사로 대신하지 않는다.

### Round 3 현재 소스 검사

- `Board.test.tsx`의 단일 출처 표를 시작 A/명시 A·B × tasks []/null/실제 행으로 넓혔다. 등록 대기·실패·갱신 중에도 관측 값과 표·열린 combobox·입력·포커스·행 신원이 남는지, 등록 이름과 해당 출처 오류가 뒤에 오면 정본으로 반영하는지 확인한다. 수정 전에는 B의 세 행이 모두 실패했다(`3828/run_f3630508a1236a58a3a6c5481a9eea10`).
- 최종 동작 소스에서 보드·헤더·표·셸·실행의 변경 경로 한정 Vitest 12파일 167개가 성공했다(`3828/run_f5e392af28519ea479d418097eab3e4c`). Header 등록 조회 회귀는 숨김/재진입 갱신도 포함한다. typecheck(`3828/run_d21167513474ce77d8219e2a5965bafc`)와 변경 경로 eslint(`3828/run_dc480cbbab1209adfa36c54f9a6e31f9`)도 성공했다. Vitest 출력에는 빈 href 및 기존 act 경고가 남아 있으며 경고가 없었다고 주장하지 않는다.
- build `3828/run_38482fc66bed36a9f96740c74a34d337` 뒤 직렬 실행한 `board.spec.ts shell.spec.ts --workers=1`은 6개 성공했다(`3828/run_834bfb5d83d4dd87559da2b0ebcf37f8`). 두 실행의 엔진 시작/끝 tree가 검사 입력 판본의 기준이다. 이후 변경은 이 README의 보고뿐이며 앱·검사 소스는 바꾸지 않았다.
- 이번 200행 측정은 **200.9000000357628ms**다. 입력은 1 running·1 paused·198 ready, Task 199 제목 1행 변경, 1440×900, Chromium 157.0.4341.60 / Windows 10.0.26300 / Ryzen 7 9700X이며 경계는 native rows dispatch→DOM 갱신 뒤 다음 animation frame이다. 같은 검사에서 메뉴·포커스·선택·스크롤·행 노드 유지와 후속 칩 제거 포커스 복귀를 확인했다. 호스트의 다른 프로세스 부하는 통제하지 않았다. 옛 콘솔 동일 조건 2배 기준은 web-parity의 몫이다.
- 입력 957에서 운영자가 원문을 덮어쓰기 없이 보존했다고 답했다. `I:\project\igor-theora\.theora\evidence\react-console\board-run3828-round3-rows-measurement.json`과 같은 폴더의 `board-run3828-round3-rows-measurement.provenance.json`을 직접 읽어 attachment의 조건·측정값 및 위 두 실행 참조와 대조했다. provenance의 build/e2e 시작·끝 tree는 모두 `772a6ef046a3598c7d2b5cf091ed077c08f97df3`이며, 원문 SHA-256은 운영자 기록상 `8bc0a9cc5a9a4399adfcad57b0327ec3ba7bccacb0f9ad3084c0c91132d56dc9`다. 예약 경로는 구현자가 직접 쓰거나 우회하지 않았다.
