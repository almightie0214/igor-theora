## 14. 확인 방법

DESIGN과 코드는 일치해야 한다. 동작을 바꾸는 Task는 해당 장을 같은 Task에서 현재 동작과 이유로 고쳐 쓴다. 확인은 검증하려는 경계에서 수행하고, 실행한 사실·출처·한계와 미확인을 구분한다. 자동 검사의 통과를 실제 사용 환경에서 확인하지 않은 결과로 확대하지 않는다.

### 14.1 계약과 검사 경계

테스트 작성 규칙(계약 단위·세 층·프로세스 예외·필요한 테스트 기준)은 §3.3, 구조·예산·기계 정책은 §3.1·§3.4가 정본이다. 보호하는 외부 관찰 약속과 절 번호는 [TESTS.md](../TESTS.md), 계약 목록 대응 검사와 프로세스 실행 허용 파일 목록은 `core/policy/tests_test.go`에서 확인한다. 여기서는 그 규칙에 따른 fixture·콘솔·리뷰·운영 확인 경계를 설명한다.

엔진의 일반 fixture는 [fake_git_test.go](../../../core/engine/fake_git_test.go)의 기록형 가짜 Git과 in-process gate를 사용하고 tick을 직접 부른다. `until`은 tick 뒤 조건을 보고, 아직 아니면 `Deps.AfterWake`의 채널 신호를 기다린다. `waitJobs`는 active job 종료 채널과 background job을 join한다. 시작·스트림 진입/해제·취소·종료를 채널로 동기화하고 주기 폴링·sleep·벽시계의 ‘일어나면 안 됨’ 창을 두지 않는다. 모든 대기는 `t.Deadline()`에서 만든 context 하나를 공유한다. `go test` 기본 timeout은 10분이고 `-timeout=0`이면 deadline이 없으므로 신호 없는 실패를 끊을 시간도 없다. 시간 경계의 제품 동작은 주입한 가짜 시계를 전진시켜 검사한다. 부하로 느린 실행과 신호가 오지 않는 실패를 임의의 짧은 대기 창으로 섞지 않으며, flake를 단언 약화로 숨기지 않는다.

가짜 Git은 모르는 `Local` 호출을 통과시키지 않는다. 엔진 계약은 기록형 가짜와 필요한 결과·오류를 주입하는 대역으로 성공·충돌·거부·오류 전달, 조율과 영속 상태를 확인한다. 실제 Git 어댑터·저장소 생성과 프로세스 실행을 engine 테스트 안에 두지 않으며 가짜/실제 이중 실행도 하지 않는다. 실제 객체 형식, checkout 바이트와 blob 차이, index의 symlink 종류, GC 뒤 객체 수명은 `core/gitops/smoke_test.go`의 소유 계약이 한 번 검사한다. 규모가 증가한 후보·이동한 head의 일반 게시와 실패 재진입은 `TaskMerge`·`MergeGate`가, 실제 capture·역방향 commit의 파일·부모·index 의미는 `CandidateCapture`·`RevertCommit`이 검사한다. 되돌림은 `docs/design/`만 보호하고 다른 경로는 일반 역방향 변경으로 처리한다.

cmd/theora 공용 fixture의 `configProject`는 설정과 gate 초안만 만들고 `projectStore`는 임시 DB를 더한다. 준비만을 위해 실제 `project add`나 Git·프로젝트 등록 목록을 호출하지 않는다. `TestMain`은 HOME·USERPROFILE만 임시 홈으로 바꾸고 끝에 지우며 TMP·TEMP·TMPDIR은 gate가 준 run 환경을 유지한다. UI 테스트는 실제 운영 포트 `127.0.0.1:7470`을 잡지 않고 주입된 주소·임시 포트를 쓴다. 운영 중인 엔진·콘솔, 실제 DB·자격 파일·사용자 홈·provider·gh를 테스트 준비 자원으로 쓰지 않는다. 네트워크·live·skip의 허용 경계도 §3.3을 따른다.

### 14.2 콘솔 동작과 UI 기준

콘솔 화면 동작은 Node `cmd/theora/*_test.mjs`의 DOM fixture에서 제공되는 실제 화면 모듈을 실행해 검사한다. Go의 `consoleModuleDir`는 embed된 콘솔 자산과 해당 fixture를 임시 디렉터리에 쓰고, `console_browser_test.go`의 `runConsoleBrowser`가 유일한 Node 프로세스 실행 경로다. 예를 들어 `TestConsoleTables`는 `console_table_test.mjs`로 pointer·keyboard 크기 조절, 취소, 최소 폭과 저장값 처리를 검사한다. 실행 제어는 Go의 HTTP 계약과 `console_board_columns_test.mjs`의 실제 이벤트 경로를 함께 본다. Node가 없거나 runner가 실패하면 skip이 아니라 테스트 실패다.

gate의 화면 동작 검사는 이 Node fixture 경계이며 실제 브라우저의 렌더링·스타일·크기·뷰포트 sweep을 전수 검사하지 않는다. [UI 디자인 표준](../ui-design-standard.md)의 모양과 [UI/UX 원칙](../uiux-principles.md)의 동작 기준은 설계·구현·리뷰가 따른다. 리뷰어는 diff에서 기준 위반을 blocking으로 지적할 수 있지만 전수 브라우저 검사를 요구하지 않는다. 리뷰 기준과 절차는 [REVIEW-PROTOCOL §4](../REVIEW-PROTOCOL.md#4-적대적-읽기-diff-전체를-한-줄씩)를 따른다.

`theora uicheck`는 그 렌더링 결함을 기계적으로 보는 별도 검사다. 자기 프로세스의 `HOME`·`USERPROFILE`을 빈 임시 디렉터리로 바꿔 홈의 프로젝트 등록과 설정을 읽지 않게 하고, 따로 만든 임시 디렉터리에 프로젝트 설정·store·fixture를 심은 뒤 `uiHandler`를 `127.0.0.1:0`에 띄운다. fixture는 상태가 섞인 보드 Goal 하나와 대기 Goal 하나, run 둘과 로그가 있는 Task 하나, 메시지 둘의 design chat 하나다. 화면 네 장(`/tasks`, `/task/<goal>/<task>?run=<id>`, `/settings`, `/design/<chat>`)을 1440×900 라이트로 headless 브라우저(`--browser`, 기본은 설치된 Edge 다음 PATH의 `msedge`·`chrome`)로 캡처한다. 캡처를 모두 마친 뒤 화면마다 한 번 `liveJudge.NoulsImages`를 state `{"screen":"shot","name":"<화면>"}`·asset 하나·그 화면을 적용 화면에 둔 질문만으로 보내고, enabled 질문이 임계값을 넘으면 FAIL exit 1이다. 질문 표는 `cmd/theora/uicheck.go`의 Go 리터럴 하나이며 적용 화면과 그 질문의 결함을 주입하는 변형 CSS를 함께 가진다: `rows_uneven`·`status_no_label`·`side_stripe`는 `/tasks`·`/task/...`, `selected_row_unclear`는 `/task/...`, 나머지는 네 화면 모두다. 적용 화면과 변형은 한 결정의 두 절반이다: 변형은 그 행이 나열한 화면 모두에서 실제로 결함을 만든다(예: `status_no_label`은 보드의 행 배지와 상세의 상태 태그에서 모두 라벨 글자를 없앤다). 그러므로 변형은 그 화면에서 조건적으로 숨거나 접히는 내용에 기대지 않고 늘 렌더되는 정적 마크업을 대상으로 하며, 허용이 아니라 강제로 결함을 만든다: `header_two_lines`는 `#filters`를 블록 배치로 바꿔 늘 렌더되는 `#toolbar-right`를 구조적으로 둘째 줄에 놓는다(제목 길이·`fitToolbar()`의 접힘과 무관하게 줄바꿈이 일어난다). 어떤 화면에서 결함을 만들지 못하는 변형은 그 화면을 그 행에서 빼거나 변형을 고친다(아래 보정 절).

`theora uicheck --serve <port>`는 같은 홈 격리와 fixture를 쓰되 `127.0.0.1:<port>`에 콘솔만 띄워 종료 신호까지 유지한다. 준비되면 `uicheck: serving http://127.0.0.1:<port>/`를 출력하며 종료할 때 서버·임시 프로젝트·임시 홈을 정리한다. 브라우저 탐색·판정 설정 읽기·캡처·판정 요청을 하지 않으므로 브라우저나 Jev 설정이 없어도 앱 확인에 쓸 수 있다. 포트는 1–65535이고 다른 플래그(명시한 `--project`와 `--calibrate=false` 포함)와의 조합은 exit 2다. 이 저장소의 `theora.check.json`은 `go run ./cmd/theora uicheck --serve {port}`와 `http://127.0.0.1:{port}/`로 착륙 확인용 fixture를 제공한다. checker의 `run_allow`는 임시 CDP 스크립트를 위한 `node`와 기존 화면 판정을 위한 `go run ./cmd/theora uicheck` 접두다 (§12.10).

`--calibrate`는 같은 fixture를 폭 1440×900과 1280×800에서 정상 네 화면과 질문별 변형 화면으로 캡처해 질문별 양성·음성 수와 AUROC, 분리 임계값을 출력하고 판정하지 않는다. 캡처는 판정 경로와 같게 모두 끝낸 뒤에 요청하므로 어느 캡처가 실패해도 요청은 0건이다. 변형은 `/static/console.css` 응답 끝에 붙는 CSS 하나이고 질문 행이 자기 변형을 가진다(질문 하나당 변형 하나). 양성은 그 질문의 변형 캡처, 음성은 같은 적용 화면·폭의 정상 캡처이며 둘 다 같은 질문 행의 적용 화면에서 나오므로, 변형이 결함을 만들지 못하는 화면이 양성에 섞이지 않는다. 그래서 정상·변형 캡처 수는 폭 2 × (정상 4 + Σ 질문별 적용 화면 수)이고 적용 화면 표가 바뀌면 함께 바뀐다(현재 질문 표면 2 × (4 + 23) = 54장). 1280을 쓰는 이유는 보정 배치가 gate 배치와 같아야 하기 때문이다: 1024에서는 상세 패널이 목록 행을 덮는다. AUROC ≥ 0.9인 질문만 `enabled:true`로 판정에 쓰고 임계값은 출력된 분리값이다. disabled 질문의 답도 표에 남기지만 임계값을 넘어도 판정을 바꾸지 않는다. 분리값은 음성 최대와 양성 최소의 중간을 float64의 모든 유효 숫자로 출력하므로, 그 값을 질문 표에 그대로 넣어도 정상 답이 임계값을 넘지 않는다.

일반 검사와 `--calibrate`는 모두 Jev(`typesafe`, url 없음)의 `uicheck` 목적이 사용 가능할 때만 판정한다. 로컬 서버·채팅 방식이면 캡처·판정·보정 요청 없이 `uicheck: SKIPPED 판정 방식이 화면 판정을 하지 않음` exit 0이다. 목적 사용 가능 여부는 비서 판정과 같은 `liveJudge`의 질문으로 정한다(§12.9).

판정은 fail-open이다: `ErrJudgeOff`·git 밖·브라우저 실행 파일 없음·캡처 실패·Jev 요청 오류(401 포함)는 모두 `uicheck: SKIPPED <사유>` exit 0이고, 앞의 넷은 요청 전에 판단한다. 키 문제와 외부 서비스 상태가 병합을 막지 않게 하려는 것이다. SKIPPED도 첫 줄 요약(화면·질문 수, 소요 시간, 그때까지의 토큰)과 마지막 줄 사유를 같은 보고 경로로 출력하고, `--out`이 있으면 이번 실행의 표로 `uicheck.txt`를 갱신해 앞선 실행의 PASS가 캡처 옆에 남지 않게 한다. 실패한 요청이 보고한 사용량도 그때까지의 토큰에 넣어 이번 실행의 지출을 보이게 하고, 오류 문구가 응답 본문을 여러 줄로 인용해도 사유는 한 줄로 접는다. 운영 DB `judge_usage`에는 기록하지 않지만 Jev 요청은 PC 전체 홈 원장에 기록한다. 임시 HOME 전 원래 홈의 절대 경로를 고정하여 중앙 DB와 최신 등록 목록·감사 재조사 모두 같은 원래 홈을 사용한다. 월 상한·원장/감사 읽기 실패도 전송 없이 SKIPPED이며 중앙 기록 실패로 요청을 다시 보내지 않는다. `--out`이 있으면 PNG와 표를 그 디렉터리에 남기고, `--out`이 없고 결과가 FAIL이면 주 checkout(공유 git 디렉터리의 부모)의 `.theora/evidence/uicheck/<HEAD 12자>-<UnixNano>/`에 남겨 착륙 뒤 참/거짓 판별에 쓴다. `--out` 없는 PASS·SKIPPED는 남기지 않는다. 질문 목록 밖의 결함과 미적 판단은 여전히 §8 운영자 검수의 몫이며 이 검사는 그것을 대신하지 않는다.

제공 정적 파일의 글자를 단언하는 Go 검사는 외부 주소·금지 API·CSP 같은 금지·보안 확인에만 쓴다. HTTP 응답·헤더·거부·저장 결과의 계약 검사는 Go에서 할 수 있지만, JS 이름·마크업 문자열을 화면 동작의 증거로 삼지 않는다. 글자 단언은 같은 동작의 리팩터를 깨뜨리면서 이벤트·요청·상태 적용의 결함은 놓치기 때문이다.

### 14.3 리뷰 전 필수 확인과 근거

설계의 각 확인은 `리뷰 전 필수` 또는 `착륙 뒤 운영 관찰`로 구분하고 담당·환경·관찰할 결과·남길 근거를 적는다. 같은 시점·담당·환경의 항목은 묶어도 된다. 설계 §0에는 결과 판단에 쓰는 확인을, Task에는 구현자가 리뷰 전에 충족할 완료 조건을 둔다. 리뷰 전 필수 검사 argv는 spec 산문이 아니라 Task 카드의 `checks` 필드와 초안 Task 단락에 같은 목록으로 적는다. 등록 전 실행 가능성과 기준 실행 확인은 §12.6을 따른다. 후보 gate는 `checks`를 별도로 실행하거나, 같은 후보의 Go 전체 검사가 포함 관계를 확정할 수 있으면 패키지 합집합으로 한 번 실행하여 충족한다. 원래 argv와 실제 명령의 결과·원문 연결을 후보 revision에 묶어 리뷰어에게 전하며, 합친 원래 argv를 별도로 실행했다고 표시하지 않는다(§6·§7.7). gate 파일이 없으면 `checks`도 미실행이다. 기존 등록 Task의 산문은 소급 이전하지 않고 `checks`가 없으면 소스로 테스트를 확인한다. 사후 관찰을 Task의 사전 실행 의무로 쓰지 않는다.

실제 IME·사람의 브라우저 조작처럼 에이전트의 도구·환경 밖인 필수 확인은 등록 전에 사용자와 담당·환경·시점·근거 전달을 결정한다. 미결정이면 먼저 묻는다. 등록 뒤 실행 불가나 시점 모순이 드러나면 구현자는 `ask_reviewer(question, context?)`로 필요한 결정을 요청하고 독립적인 작업을 계속한다. 답만 남으면 `wait_answer({})`로 기다리며 답 없이 해당 결정에 의존한 구현·제출을 하지 않는다. 사람이 해야 할 일은 검토자가 `human`으로 받은편지함에 올리고 사람이 Task 상세의 tell 또는 `theora task tell`로 답하며 구현자는 다음 본 요청의 Task 입력으로 읽는다. 구현자가 필수 항목을 사후 관찰로 옮기거나 완료 조건을 낮추거나 자동 테스트·gate를 동등한 수동 확인으로 바꾸지 않는다. 일반 테스트 실패는 범위 안에서 원인을 고친다.

구현 제출의 `summary`는 리뷰 전 필수 항목마다 수행 결과와 근거 또는 미확인 사유·필요한 결정을 대응시킨다. 실제 명령·수동 절차, 검사한 revision/자산, 환경, exit 상태 또는 수동 관찰, 관련 원문을 남긴다. 후보가 없으면 확인한 base와 변경 자산을 적으며 미래 hash나 수동 확인의 exit code를 만들지 않는다. 실패는 실패, 미실행·중단·출력 유실은 미확인이다. 사유를 적는 것은 면제가 아니다.

원문 대신 reviewer가 허용 도구·경로에서 읽을 수 있는 기록의 정확한 위치·범위를 제시해도 된다. 접근 불가한 `.theora/` 경로·구현자만의 출력 id·사라질 임시 파일이나 필요한 부분이 잘린 출력은 확보한 근거가 아니다. `tests_run`에는 실제 실행한 명령과 결과를 적되 항목별 대응을 `notes`나 `tests_run`만으로 대신하지 않는다. summary는 사실로 승격되지 않는 주장이며 리뷰어가 spec·diff·gate와 대조한다.

기계 gate의 실행·출력은 §6을 따른다. 사람 쪽 gate 증거는 `theora gate --all`을 권하며 첫 줄·끝줄의 `revision`이 리뷰 HEAD와 같고 둘 다 clean이어야 유효하다. `none`·`unknown`·dirty·불일치·누락은 그 HEAD의 통과 증거가 아니다. 엔진 gate는 packet에 기록된 candidate commit과 결과로 대조하며 사람 쪽 revision 줄을 대신 요구하지 않는다. gate 실패·필수 테스트의 부재나 요구를 단언하지 못하는 검사는 blocking이다. 독립 판정과 근거 절차는 [REVIEW-PROTOCOL §2](../REVIEW-PROTOCOL.md#2-기계-검사)를 따른다.

### 14.4 착륙 뒤 운영 관찰

착륙 뒤 관찰은 운영 세션이 새 판본과 실제 사용 환경에서 수행한다. 리뷰 전 필수 확인과 구별해 담당·환경·관찰 항목·미실행 여부를 따로 보고하고 gate 통과로 대체하지 않는다. 콘솔을 바꾼 Goal은 done 뒤 UI를 새 판본으로 바꾸어 headless Chromium/Edge 캡처와 영향 범위의 사용 동작을 확인한다. 필요한 브라우저를 실행할 수 없으면 확인 완료로 쓰거나 조용히 건너뛰지 않고 미확인으로 남긴다. 실제 포인터·터치·IME·보조기기의 확인은 운영자가 맡으며 자동 DOM fixture가 그 결과를 보장하지 않는다.

화면 크기·테마·전달 절차는 [REVIEW-PROTOCOL §8](../REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자), 일반 사용·상태·사용량·provider 관찰은 [OPERATOR-BRIEF §6](../OPERATOR-BRIEF.md#6-사용-확인과-마무리)에 둔다. 확인한 항목과 확인하지 못한 항목을 나눠 `.theora/evidence/<goal>/`에 남기고 제품 문제는 후속 Goal로 다룬다. 운영 관찰은 이미 통과한 Task gate를 현재 운영 결과로 바꾸는 절차가 아니다.
