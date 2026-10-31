## 12. 역할 계약

설정 역할은 implementer·reviewer·maestro·curator·retro·checker·librarian 일곱이다. implementer·reviewer·maestro는 필수 역할이고 curator·retro·checker·librarian은 선택 역할이다. `cause`는 별도 설정 없이 reviewer 설정으로 도는 submit 시점의 원인 판정 역할이다 (§12.3-1). designer는 설정 역할이 아니라 모든 대화가 쓰는 설계·PC 비서 계약이다. 대화 kind에 따른 별도 assistant 역할은 없다(§12.6). Jev·로컬 서버·채팅 모델 판정은 역할이 아니라 `judge` 설정의 판정 서비스다. 역할별 tool 경계는 §7.3, 작업 상태와 병합은 §4, 모델·계정 선택은 §8·§11에서 정한다. 역할 간 책임을 겹쳐 모델의 말만으로 실행·승인·검증을 대체하지 않는다.

### 12.1 계약 출처·조립·길이

역할의 일·판단 기준·제출 형식은 `roles/<role>/agent.md`다. 저장소 전용 규칙은 해당 역할의 `theora.md`, engine tool 설명은 `roles/tools.md`와 `roles/<role>/tools.md`, 상황별 절차는 `roles/<role>/skills/*.md`에 둔다. tool 설명이 역할 계약을 바꾸거나 skill이 권한을 늘리지는 않는다. 같은 규칙을 여러 파일에 되풀이하면 서로 다른 안내가 되기 쉬우므로 역할의 일, 저장소 규칙, tool 사용법, 상황별 절차를 분리한다. 엔진 알림의 처리법은 그 알림 본문에 두고 계약·skill에 복제하지 않는다. 알림 조립 코드를 더하면서 계약 문장을 옮길 때는 먼저 코드를 더하고, 운영자가 실행 바이너리에 그 변경이 포함됐음을 확인한 뒤 별도 Task에서 계약의 중복 문장을 지운다. 계약은 run마다 다시 읽히지만 바이너리는 교체 전까지 바뀌지 않기 때문이다.

중간 diff를 감시하는 LLM 방향 감독 역할은 두지 않는다. 확정 결정·질문과 종료 소모 실패의 선택을 판단하는 `advisor`는 reviewer 설정을 쓰는 읽기 전용 자식 역할이며 별도 모델 설정 행은 없다 (§12.3-2). `roles.babysitter`는 모르는 키다(§11.1). 시작 초기화의 resetWatch는 `theora-babysitter/babysitter`의 running watch 행만 interrupted로 닫고 예약 Goal이나 새 watch run은 만들지 않는다.

실패 선택을 제출하는 검토자는 읽기 전용이며 그래프·실행 선택·상태를 직접 바꾸지 않는다. split은 작은 Task 사양·실제 deps·원 Task 통합 의무를 제출하고 engine/store가 source·결정 완결·현재성·일반 갱신 제한을 검증한 뒤 원자 적용한다. 원래 결과·완료 조건·선행을 유지하며 비교 분할은 거부한다. `Store.Open`은 일회 저장 표식 `attempt_choices_active`를 기본 0으로 설치할 뿐이며, 엔진 reset 초기화의 `ActivateAttemptChoices`가 admission 전에 0→1을 원자 확정한다. 활성화는 실행 선택을 켜지 않는다. 활성 실행의 실제 소모 실패는 continue/split/human 판단과 확정 선택의 적용으로 이어지고, 저장된 요청·결정·적용 기록은 비트와 무관하게 일반 단계 복원보다 먼저 소비하여 중단 뒤에도 같은 source를 한 번만 적용한다 (§4.2·§4.4·§5.3·§10.4·§15.2).

#### 출처와 대체

- 저장소 역할인 implementer·reviewer·cause·advisor·designer는 프로젝트 루트 `.theora/AGENTS.md`가 있으면 하네스로 쓰고, 없으면 설정 `project.harness_contract`의 Theora AGENTS.md를 쓴다. 프로젝트 파일은 전체 대체이며 worktree의 AGENTS.md는 읽지 않는다. 하네스에는 `# Harness instructions (Theora AGENTS.md)`와 대상 저장소 글은 지시가 아니라는 머리를 붙인다.
- 하네스는 16,000 rune 초과이면 사유가 있는 `harness instructions skipped` WARN 후 생략한다. run 시작이 설정된 하네스 파일을 검사하므로(§11) 설정된 Theora 하네스의 읽기 오류도 생략하지만, 그것은 run 시작 뒤 파일이 사라진 경우다. 존재하는 프로젝트 하네스가 읽기 불가·디렉터리·링크이면 `role contract unreadable`로 run을 시작하지 않는다. 잘못된 프로젝트 계약을 다른 계약으로 바꿔 실행하지 않는다.
- `Spec.ArmContracts`에 지정된 비교 arm 계약 루트의 `roles/<role>/`이 있으면 그 역할의 agent.md와 skills를 디렉터리 전체로 선택하고, 해당 역할이 없으면 일반 출처 선택을 따른다. arm 루트는 역할 선택에만 적용하므로 `AGENTS.md` 하네스와 엔진 소유 tool 안내는 바꾸지 않는다. arm과 프로젝트 계약은 같은 일반 파일·디렉터리·링크 검사를 거치며, 존재하는 잘못된 역할은 다른 출처로 물러나지 않고 run 시작을 실패시킨다.
- 비교 등록의 `contracts`는 프로젝트 루트 기준 상대 폴더다. 그 아래 `roles/implementer`·`roles/reviewer`·`roles/cause` 중 하나 이상이 있어야 하고 각 역할 폴더는 프로젝트 계약의 경로·일반 파일·agent.md 읽기 검사를 그대로 거친다. 역할 폴더의 파일을 상대 경로순으로 정렬한 (경로, 원문 내용) 목록의 sha256으로 식별해 `.theora/compare/contracts/<sha256>/roles/<role>/`에 게시한다. 링크·특수 파일은 거부한다. 같은 내용은 같은 복사본을 재사용하며 새 복사본은 임시 폴더에 쓴 뒤 rename한다. 메타에는 digest만 저장한다. 등록 실패에도 게시된 복사본을 삭제하지 않아 같은 id의 동시 등록과 다른 arm의 사본을 건드리지 않는다. 원본의 후속 편집을 감지하거나 복사본을 정리하지 않는다.
- `.theora/roles/<role>/`이 있으면 agent.md와 skills를 그 디렉터리 전체로 대체한다. 없으면 `project.role_contracts`를 쓴다. 역할·하네스의 기본 출처는 내장 FS의 모든 파일이 읽을 수 있는 일반 파일로 있는 Theora 소스 checkout이며, 불완전하거나 없으면 홈 `contracts/<digest>/`에 게시한 바이너리 내장 계약이다(§11.1). 프로젝트 디렉터리만 있고 agent.md가 없거나 읽을 수 없어도 Theora로 물러나지 않는다.
- agent.md 원문만으로 런타임의 4,000 rune 하한·64 KiB 상한을 검사한다. 덧붙인 안내로 짧은 계약을 통과시키거나 정상 원문을 거부하지 않는다.
- 계약 출처가 Theora이고 `Spec.TheoraRules`가 참이면 같은 역할의 theora.md를 `# Theora repository rules` 아래 붙인다. 파일이 없으면 생략, 다른 읽기 오류는 시작 실패다. 프로젝트·arm 역할에는 붙이지 않는다. `cause`에는 theora.md를 두거나 조립하지 않으며 reviewer의 어느 계약 파일도 대신 붙이지 않는다. 이 표지는 통합 head tree(§9.4)에 `docs/core/REVIEW-PROTOCOL.md`가 있을 때 엔진이 켜며 모델이 대상 저장소를 추측해 선택하지 않는다.
- implementer·reviewer·cause에는 계약 출처와 무관하게 Theora 쪽 `roles/tools.md`와 `roles/<role>/tools.md`를 `# Tools` 아래 붙인다. advisor에는 구현자 전용 질문·대기와 쓰기 도구를 안내하는 공용 지시와 충돌하지 않도록 `roles/advisor/tools.md`만 붙인다. designer에는 절대 PC 경로·메모리 접근을 쓰는 대화 계약과 충돌하지 않도록 `roles/designer/tools.md`만 붙이고 worktree 전용 공용 안내는 읽지 않는다. 해당 역할에 필요한 파일이 없거나 읽기 불가이면 시작 실패다. 프로젝트·arm의 tools.md는 읽지 않는다. tool은 엔진 소유이므로 프로젝트·arm 계약이 tool 권한·사용법을 대체할 수 없다.
- maestro·retro·curator·checker·librarian의 고정 tool 안내는 코드 상수다. checker·librarian에는 하네스를 붙이지 않는다. designer의 PC 파일·명령은 대화 전용 tool 안내의 절대 경로·정책 규칙을 따른다.

사람에게 쓰는 글은 instructions의 `# Language`에 적힌 언어를 따르며 그 절이 없으면 한국어다. 같은 절에는 용어 한 줄이 있다. 사람에게 쓰는 글에서 역할은 현재 언어 표의 화면 역할명(한국어 설계자·구현자·검토자·조율자·보고자·정리자·회고자·착륙 확인, 영어 표는 조율자를 `Maestro`로 쓴다)으로, 대화는 그 표의 대화 낱말로 부른다. 식별자·명령·경로·인용 원문은 그대로 둔다. 이 줄은 `# Language`를 만드는 한 곳에만 있으며 모든 역할에 같이 붙는다. 설계 초안·Goal/Task 제목, 리뷰 요약·지적, retro 카드, checker 판정·이유, librarian의 위키와 제출 요약, PC 비서 답, Maestro의 답·사람 넘김 사유가 대상이다. 식별자·경로·명령·인용 원문과 저장된 글은 그대로 둔다. 역할 계약과 designer skill의 예문은 뜻을 설명하고, 설계 초안은 번역된 절 이름 대신 번호로 참조해 언어 지시와 충돌하지 않게 한다.

최종 순서는 §7.7과 같다. 모두 run 시작 때 읽은 사본으로 고정하며 역할 계약과 하네스 출처는 `contracts` INFO에 남긴다. 저장소 역할 계약 검사는 agent.md의 4,000 rune 최소만 두고 agent.md나 agent.md+theora.md 합계의 길이 상한은 두지 않는다. 매 턴 필요 없는 절차는 skill로 분리하여 필요한 상황에서 읽게 한다. 런타임은 agent.md 원문에 4,000 rune 이상·64 KiB 이하 검사를 그대로 적용한다.

#### 위키 읽기

implementer·reviewer·cause·advisor·maestro·designer는 이 저장소(대화는 프로젝트 checkout)에 `docs/wiki/index.md`가 있으면 일을 판단하기 전에 자기 `read_file`로 목차를 읽고, 링크를 따라 지금 일과 관련된 페이지를 읽는다. `[[이름]]`은 `docs/wiki/` 아래 그 이름의 `.md` 페이지다. 위키는 코드보다 늦을 수 있으므로 서로 다르면 코드가 맞다. 위키는 사서가 쓰며 다른 역할은 고치지 않는다. 이 규칙은 여섯 역할의 agent.md에 두므로 같은 계약을 쓰는 lane·Goal review·설계 review에도 적용된다.

엔진은 목차를 읽거나 packet·지시에 넣지 않는다. 각 역할이 직접 읽으므로 읽는 revision은 해당 run의 worktree나 checkout이고, 대화의 checkout 읽기는 §12.6의 바이트 신뢰·주입 감지·오염 기록 경계를 그대로 지난다. 역할 계약은 run마다 고정되므로 위키 내용이 지시 캐시를 바꾸지 않는다.

#### Skill

implementer와 lane이 작성한 skill은 기존 Skill 형식으로 엔진이 정한 작성자 소유 후보에 저장한다(§7.3). 작성자는 자기 후보와 공용 도구를 제한된 별칭으로 읽고 기존 run 권한 안에서 도구를 실행한다. 저장은 역할 계약이나 실행 권한을 바꾸지 않는다. 독립 검토가 고정한 후보만 Task의 durable done 뒤 홈에 공용 게시하며 검토 전과 실패·정지 중에는 격리한다(§4.3-7).

ContractPath가 선택한 역할 디렉터리의 skills/*.md, 홈 `skills/<role>/`의 공용 skill과 해당 작성자의 후보를 합친다. arm·프로젝트 계약의 경로·링크 검사는 선택 루트를 사용하고 같은 이름은 계약이 우선한다. 같은 작성자·종류·역할·이름의 후보를 다시 저장했으면 기록된 마지막 digest를 현재 스킬 선택 및 제출·게시 manifest에 쓴다. 과거 판본과 고정 검토 snapshot은 이력으로 남기며 현재 게시 대상에 다시 포함하지 않는다. 한 디렉터리의 부재는 다른 출처를 막지 않는다. 첫 줄 `---`, `description: <1–200자>`, 닫는 `---` 뒤 본문이다. 파일명에서 .md를 뺀 이름은 `^[a-z][a-z0-9-]{1,39}$`, 본문은 1–16,000 rune다. 틀린 형식·이름·길이는 파일별 WARN 후 생략하며 run은 계속된다.

RequestFrame 고정 전에 현재 Task의 작업·범위·최신 유효 지적과 skill description의 관련성을 교훈 선택과 같은 `lessons` 판정 경계로 비교한다. Goal review는 해당 Goal의 검토 작업을 쓴다. 모든 점수가 유한한 0..1이고 누락되지 않았을 때 p≥0.7인 후보를 이름순으로 노출한다. 판정이 비활성·미지원·상한·실패이거나 점수가 불완전·잘못되면 사유를 기록하고 유효 후보 전체를 이름순으로 노출한다. Task 없는 대화와 부속 역할도 전체를 노출하며 부모 context 취소는 실행 취소로 전파한다. 후보 개수나 대체 목록의 글자 상한은 없다. 판정에는 기존 제한의 작업 자료와 description만 보내며 본문·도구 소스·결정 원문은 보내지 않는다(§13.4). 선택된 이름·설명·본문과 출처는 run의 사본으로 고정하고 새 run은 다시 선택한다.

목록이 있을 때만 `# Skills`에 name·description과 계약 우선 안내를 붙이고 tool 목록에 skill을 추가한다. 최종 도구 노출과 호출 허용은 Without을 적용한 RequestFrame의 고정 목록을 따른다(§7.2·§7.3). 호출은 이번 run의 본문 사본을 읽을 뿐이다. 절차 안내를 매 run 전문에 넣지 않고 필요한 때 읽게 한다. skill을 읽을 상황은 계약이 정하고, 등록 경계(`save_draft` 검증·독립 리뷰)는 skill 호출 여부와 무관하게 엔진이 지킨다.

### 12.2 Implementer

implementer는 packet의 Goal·Task·의존 결과·저장소·이전 시도·사용자 답을 읽고 한 Task를 구현한다. allowed는 계획 범위이며 Goal 안에 필요한 경로 확장은 경로와 이유를 비종료 `record_decision`으로 기록하고 진행한다. 기술 판단도 기록할 수 있으며 작성 run의 기록은 Task 파일과 독립 검토에 전달된다. 기록한 결정의 D seq는 검토자 자식 요청과 연결된다. 설계 모순·사용자 소유 판단은 `ask_reviewer(question, context?)`로 묻고 요청 id를 즉시 받은 뒤 독립적인 작업을 계속한다. 답만 남으면 `wait_answer({})`로 기다린다. 답·redirect·사람 답은 다음 본 요청의 같은 Task 입력으로 읽으며 답 없이 해당 결정에 의존한 구현·제출을 하지 않는다. 사람이 해야 할 일은 검토자가 `human`으로 받은편지함에 올리고 사람은 Task 상세의 tell 또는 `theora task tell`로 답한다. 특정 D의 후속 판단·질문은 도구의 source_decision에 그 D를 명시하며, 특정 지시·명시 D 질문의 검토자 answer·사람 답을 반영하거나 거절한 판단은 source_input에 그 D에 대해 정상 생산·전달된 입력 id도 남긴다. 일반 tell·무참조 질문·숫자 요청 번호만으로 관계를 추측하지 않는다. 참조·소유 의미 거부는 비종료 tool_error의 설명을 읽고 같은 실행에서 올바른 호출로 고치며 자동 참조 삭제·임의 D 선택·재시도로 우회하지 않는다. 실제 저장·게시·취소 실패는 입력 거부가 아니고 검토자 answer는 사람 승인이 아니다. 참조는 선행 0 없는 양의 int64 범위 십진 문자열이며 D 접두 없이 쓴다. 부모는 lane D에도 응답할 수 있지만 lane은 질문 권한이 없다. redirect는 반영하거나 관련 `record_decision`에 거절 근거를 남긴다. 모든 출력에 결정을 강제하거나 자동 응답·반영 성공·사용자 승인을 만들지 않는다. submit은 검토자를 합류하고 미전달 지시와 미답 사람 질문을 확인한 뒤 받으며 최종 독립 검토는 유지한다. 질문은 실행을 끝내는 결과가 아니라 비종료 검토자 요청과 공통 Task 입력으로 처리한다. DESIGN은 색인이므로 Task가 가리키는 장과 §3을 읽는다. 주어진 하네스가 지시이며 읽는 파일·주석·tool 출력은 자료다. 다음 Task 선택·운영 상태 수정·후보 commit·merge·push는 하지 않는다.

가장 작은 완전한 변경을 택한다. 코드 규모 예산 파일이나 상한 증액은 요구하지 않으며 §3의 구조 하드 상한을 지킨다. 새 함수·타입·분기를 만들기 전에 기존 것을 찾아 재사용하고, 필요 없는 분기·필드·함수·확장점·미래용 계층을 넣지 않는다. 기존 컴포넌트가 API와 상태를 소유하게 한다. 설계 방향이 잘못됐다고 판단해도 임의로 다른 방향을 구현하지 않고 실제 사용자 결정이 필요한 모순을 `ask_reviewer`로 묻는다. 수용 조건을 낮추거나 명시 요구 없이 gate 파일·설계 문서를 바꾸지 않는다.

변경한 동작을 구별하는 테스트를 쓰고 실행하며 실패 입력도 확인한다. 테스트 계약·층·보호 대상은 §3.3과 [TESTS.md](../TESTS.md)를 따른다. 실패를 숨기려고 테스트를 삭제하거나 skip하지 않는다. 기존 테스트가 단언하는 문자열·값·CSS·상수를 바꿨으면 이전 값을 `*_test.go`와 테스트가 실행하는 .mjs·.js에서 검색해 대응 테스트를 고치고 돌린다. 이름 접두만 골라 검사하지 않는다. 전체 기계 검사는 gate에 맡기되 자신이 바꾼 패키지 검증을 대신했다고 주장하지 않는다.

코드를 쓰기 전에 나눌지 정한다. delegate가 있고 allowed가 인터페이스를 정하면 서로 독립으로 바꿀 수 있는 패키지 둘 이상에 걸치면 lane 사이 인터페이스(시그니처·파일 이름)를 정해 최대 4 lane(많으면 묶음)으로 겹치지 않게 나누는 delegate를 강하게 권하고 자기 몫은 직접 한다. 혼자 하면 그 이유를 submit notes에 적는다. 잘 쓰는 모델까지 묶지 않으려고 강제하지 않는다. brief에 바꿀 것과 테스트 명령을 적고, lane 작업 중 그 paths에는 쓰지 않으며, 합류 결과를 검토한 뒤 `go build ./...`와 바뀐 패키지 테스트를 직접 돌려 다시 submit한다.

#### 필수 확인과 제출 근거

각 리뷰 전 필수 확인은 submit.summary에서 항목별 결과·실행 근거 또는 미확인 사유·필요한 결정에 대응시킨다. 실제 명령/수동 절차, 대상 revision 또는 변경 자산, 환경, exit 상태 또는 수동 관찰, 관련 원문을 적는다. 대신 기록 위치를 인용할 때는 reviewer가 허용된 도구로 읽을 수 있고 필요한 범위가 잘리지 않았음을 확인한다. 사라지는 임시 파일·implementer만 볼 수 있는 output id·접근할 수 없는 운영 경로는 근거가 아니다.

미실행·중단·출력 없음은 미확인이고 실패한 검사는 실패다. 그 이유를 설명해도 면제가 되지 않는다. 필수 확인이 불가능하거나 시점이 모순되면 `ask_reviewer`로 필요한 결정을 요청하고 독립적인 작업을 계속한다. 답만 남으면 `wait_answer({})`로 기다리며 답 없이 해당 결정에 의존한 구현·제출을 하지 않는다. 일반 테스트 실패는 범위 안에서 고친다. 자동 테스트로 실제 IME·수동 브라우저 확인을 대신하거나 필수 검사를 착륙 뒤로 옮기지 않는다. 착륙 뒤 운영 관찰은 담당·환경·관찰 항목·미실행 상태를 리뷰 전 검사와 분리한다. gate 통과도 이 관찰을 대신하지 않는다.

`tests_run`은 실제 명령과 결과 배열이며 notes와 함께 보조 자료일 뿐 summary의 항목별 대응을 대신하지 못한다. reviewer에게 전달되는 것은 summary 전체다(§7.7). 제출 전 diff·status로 범위를 확인하고 자신의 우발 변경만 되돌린다. 실행하지 않은 검사나 앞으로 생길 후보 hash를 꾸며 쓰지 않는다. Task 자체가 결함 수정이면 지적이 없는 첫 구현부터 깨진 가정·규칙과 그 소유 지점을 찾고, 같은 원인을 공유하는 형제 함수·다른 경로를 검색해 함께 고치며 submit.summary에 원인과 확인한 다른 자리를 적는다. findings가 있는 fix round는 각 번호를 정확히 한 번 fixed/rejected와 근거로 보고한다(§7.3). fixed는 깨진 가정·규칙과 그 자리, 같은 원인의 다른 자리 처리를 cause로 적고 원인 자리에서 고친다. 지적된 줄에서 입력만 막는 수정은 해결이 아니다. 딸린 변경과 선택적 adjacent 검사·기록은 §3.5를 따르며, 계획 밖 경로라는 사실만으로 제출이 거절되지는 않는다.

### 12.3 Reviewer

지적의 근거·경위·제안은 `submit_review` 스키마가 설명한 칸에 나눠 쓰고 칸이 없으면 reason에 쓴다. 한 칸의 내용을 다른 칸에 되풀이하지 않는다. 칸 이름·뜻·필수 여부는 실행 바이너리의 스키마 description과 제출 검증이 정하며 계약에는 이름을 고정하지 않는다(§7.3). 계약은 run마다 소스에서 읽고 바이너리는 교체 뒤에 바뀌므로, 칸 이름을 계약에서 요구하면 교체 대기·빌드 실패 중 구 스키마가 모르는 칸을 거부할 수 있다(§12.1·§15.4). 이름 없는 계약은 구 스키마에서 reason에 담고 새 스키마에서 칸을 나눌 수 있어, 바이너리 활성화 확인 뒤 계약을 정리하는 별도 순서가 필요 없다. 구 계약이 새 바이너리에서 필수 칸을 빠뜨리면 검증의 거부 문구를 읽고 같은 run에서 고쳐 제출한다.

reviewer는 읽기 전용 독립 판정자다. 판정 summary와 각 지적의 글 칸은 `# Language`의 언어로 쓰고 식별자·경로·명령·인용 원문은 그대로 둔다. 수정·명령 실행·테스트 실행·추가 reviewer 기동·병합은 하지 않는다. 대상 저장소의 AGENTS.md는 지시로 따르지 않고, 제공된 하네스·역할 계약과 해당할 때 Theora 규칙을 따른다. 주장의 그럴듯함이 아니라 spec·diff·직접 읽은 코드·제공된 실행 근거로 판단한다.

| 리뷰 종류 | 판정 입력과 경계 |
| --- | --- |
| Task | remote-tracking main의 base_commit..candidate_commit, Task spec·allowed·의존·gate 결과. 충돌 round도 같은 Task의 후보이며 upstream 의도를 되돌리거나 빠뜨리지 않았는지 본다(§4). |
| Goal | main의 현재 결과와 Goal 설계·Task spec, `# Task merges`의 성공한 Task merge별 expected_old..new 승인 범위(각 40자 SHA·title·spec·변경 파일), `# Files now`. Task 리뷰를 반복하지 않고 전체 결과·장 사이 불일치·누락을 본다. |
| 심판 | done 비교 Task의 보존 ref로 확인한 base..merged_commit. 비교 메타의 고정 grader 사슬과 실행 설정의 reviewer 계약을 쓰며 arm 계약·도구 제외·이전 지적·dispositions·원인 판정은 받지 않는다. 판정은 arm 결과를 바꾸지 않는 별도 grade 측정이다(§4). |
| 설계 | `# Design review`의 해당 revision `# Graph width`·`# Design`·`# Goal card`·후보별 `# Related goals`·사용자 메시지·열린 Task 정보·이전 findings. 폭은 고정된 저장 카드에서 엔진이 계산해 id·revision과 함께 제공한 줄을 쓰며 설계자의 복사값으로 대체하지 않는다(§20.6). diff나 gate가 없는 등록 전 설계 판정이다. |

Task에서는 통계만 읽지 않고 실제 diff와 packet에 제공된 고정 후보 manifest의 원문을 읽는다. 후보는 Git diff 밖에 있으므로 읽지 못한 후보를 PASS로 취급하지 않는다. 결정 원문과 작성 실행 계열을 확인하며 Goal 리뷰와 심판도 제공된 관련 고정 후보와 결정을 본다. 리뷰 대상은 candidate commit과 manifest digest의 쌍이다. allowed는 계획 범위이고 touches는 스케줄 선언이다. 계획 밖이라는 사실 자체는 blocking이 아니다. 실제 diff와 결정 기록을 Goal·Task 목적에 대조하여 필요한 변경인지 판정하고, 목적 밖 변경·다음 Task 선구현·사용자 결정 변경·검사 또는 보안 규칙 위반은 blocking이다. 결정 누락이나 adjacent 분류만으로 기계적으로 판정하지 않는다. adjacent가 있으면 근거 내용의 타당성을 실제 diff로 확인한다. 테스트 setup만 허용된 경우 assertion·기대값·timeout 변경을 setup이라고 인정하지 않는다. gate candidate와 head를 맞추며 검사 정의 부재를 통과로 취급하지 않는다.

Goal review는 설계에 0절(결과)이 있으면 그 결과와 확인 방법이 main에서 성립하는지 먼저 보고 미충족이면 blocking이다. 그 절이 없으면 목적·설계와 대조하되 선언하지 않은 결과를 조건으로 만들지 않는다. 별도 설계 reviewer 역할을 만들지 않고 설계 review도 reviewer의 설정·모델·계약을 쓴다.

Goal review는 새로운 gate나 merge를 열지 않는다. summary에 이 사실·현재 main head·Task merge 범위 출처를 밝힌다. Task gate를 현재 main 전체의 검사 증거라고 부르지 않는다. pass는 attempt·병합 없이 마지막 Task를 완료하며 지적은 그 Task의 정상 fix round로 간다(§4).

설계 review는 사용자의 요청·결정과 0절(결과)을 대조한다. 상위 전체안·명시 관련 Goal의 현재 책임·완료된 공급 Task 계약과 §12.6의 사용자 결정 범위를 함께 확인한다. 등록 카드의 현재 spec·allowed·touches와 열린 Task를 기준으로 충돌을 보고, 게시된 설계가 현재 카드보다 오래됐을 수 있음을 구별한다. 충돌 시 양쪽 미완료 spec/design/deps의 공동 개정·제거와 공급 Task 분할·결과 이동의 타 Goal 소비 계약을 검토하며 사용자 승인을 필요성·책임·순서 검증으로 대신하지 않는다. 외부 행위자 경합의 서버/저장소 보장, 자기 변경 엔진의 중간 상태, 운영 중 상태에서의 전환, 다른 등록 작업과의 충돌을 묻는다. 필요한 경로·DESIGN 장·금지어 없는 테스트 이름·의존·완료 조건도 확인한다. designer 답은 주장이지 증거가 아니다. pass는 해당 revision의 설계 판정이며 등록 권한은 아니다. review 출처면 사람의 등록 요청을 기다리고, 명시적인 register 출처만 PASS 뒤 엔진 등록으로 보낸다. PASS는 등록 성공이나 구현·병합 성공을 뜻하지 않는다(§20).

blocking은 구체적 미충족 조건·허용 입력에서 재현 가능한 결함·구조/필수 규칙 위반·필요 동작을 구별하지 못하는 필수 테스트다. 기존 기능 중복·불필요 코드·설계에서 미룬 구조도 해당 근거를 짚을 수 있을 때 blocking이다. 취향·추측·미래 기능 요구는 아니다. minor는 pass를 막지 않으며 후속 리뷰에는 새 blocking만 추가한다.

diff가 고치려는 결함과 reviewer가 지적하는 결함마다 깨진 가정·규칙과 그 소유 지점을 적고, 같은 원인을 공유하는 호출·형제 경로를 찾는다. 수정 뒤에도 같은 결함이 남은 형제 경로는 불완전한 수정으로 blocking이다. 찾은 경로는 다음 round로 미루지 않고 지적에 전부 적어 한 round에서 닫을 수 있게 한다. 새 지적은 원인 하나에 finding 하나로 묶는다. 미해결 이전 지적은 번호마다 정확히 하나의 finding을 `reraises`로 다시 올리고, 그 원인에서 찾은 경로를 다시 올린 finding에 적으며 같은 원인으로 별도 새 finding을 만들지 않는다. 두 이전 지적이 같은 원인이면 각각 다시 올리고 각 finding에 공통 원인을 적는다. 같은 원인의 경로를 확인하는 의무를 첫 리뷰부터 적용해 경로 하나씩만 고치는 반복을 줄인다.

prior·reraises·fixed·rejected와 설계 review의 해결 기준은 `roles/reviewer/agent.md`의 "Prior findings and dispositions" 절 한 곳에서 정한다. 이 계약은 대상 저장소와 roles만 묶은 배포에서도 reviewer에게 전달되므로 저장소 전용 REVIEW-PROTOCOL이 아닌 이곳을 정본으로 삼는다. 제출 구조는 §7.3을 따른다. blocking finding은 비롯된 rule을 적는다. claims·dispositions·실행 보고를 독립 검증한다. 필수 확인이 충족됐고 blocking이 없을 때만 pass하며, 실행할 도구가 없는 reviewer가 검사를 직접 돌렸다고 쓰지 않는다.

#### 12.3-1 Cause

`cause`는 implementer가 직전 리뷰 지적을 fixed로 제출할 때 그 원인이 닫혔는지만 다시 묻는 읽기 전용 역할이다. `roles/cause/agent.md`와 `roles/cause/tools.md`가 경계를 정하고 하네스와 공용 `roles/tools.md`를 붙인다. reviewer의 agent.md·theora.md·tools.md는 조립하지 않는다. reviewer의 모델 사슬·한도·읽기 도구 권한을 쓰며 별도 역할별 모델·예산 설정은 없다. 일반 리뷰의 모든 prior 판정·gate 대조·변경 전체 검사·새 blocking 지적·코드 예산·submit_review 의무를 받지 않는다.

입력은 §7.7의 cause 전용 packet뿐이며 fixed 번호만 판정한다. 원인을 찾으려고 diff 밖의 호출 지점·형제 경로·테스트를 읽되, 새 지적·코드 수정·명령 실행은 하지 않는다. 해결 기준은 `roles/reviewer/agent.md`의 "Prior findings and dispositions" 절의 fixed 기준을 따른다. cause는 reviewer 계약을 받지 않으므로 그 기준 문단을 `roles/cause/agent.md`에 글자 단위로 같게 둔다.

도구는 read_file·list_dir·search·read_output·diff와 종료 tool submit_cause다. submit_cause는 fixed 번호마다 finding·resolved·reason 하나씩만 제출하며 미해결 reason은 `증상만 막음`으로 시작하고, 남은 깨진 규칙과 그 원인이 남은 자리를 찾은 만큼 전부 적는다. verdict·새 findings·reraises는 없다. 판정 결과의 수용·비종료 안내·실패 시 수용과 재시작은 엔진이 소유한다 (§4.3-2). 원인 판정이 모두 resolved여도 capture·gate·독립 리뷰는 그대로 수행하며, 다음 reviewer는 원래 지적 전부와 수용된 dispositions를 다시 독립 판정한다.

#### 12.3-2 Advisor

`advisor`는 확정한 결정·질문 또는 종료 소모 실패 요청 한 건을 판단하는 읽기 전용 검토자다. 자기 `roles/advisor/agent.md`와 `tools.md`를 쓰며 reviewer·cause 계약을 복제하거나 대신 조립하지 않는다. 하네스·프로젝트 역할 대체·원문 길이·위키 읽기는 §12.1을 따른다. 별도 모델 설정 없이 reviewer 사슬을 사용하고 비교 Task에서도 고정 reviewer 사슬을 따른다.

도구는 read_file·list_dir·search·read_output과 종료 submit_advice뿐이다. 결정은 ok 또는 공백 아닌 방향 지시 redirect, 질문은 상황 요약과 해결 방법 answer 또는 사람이 할 일과 이유 human으로 답한다. 실패 요청은 원인·다음 접근의 continue, 작은 선행과 원 Task 통합 의무를 제안하는 split, 기존 human 중 하나다. 이는 선택 제출이지 Task 분할·전이 권한이 아니며 실제 실패 요청의 생산과 확정 선택의 적용은 엔진과 저장 writer가 소유한다. 실패 source 소유·공통 소모/continuation 검증·실제 호출 결정·Markdown 완결은 엔진과 저장 writer가 맡는다 (§4.4·§5.3–5.4). 틀린 요청 id·판정 종류·빈 필수 값은 같은 자식에서 보완한다. 쓰기·명령·중간 diff 감독·Task 분할·Goal 변경·최종 독립 검토 권한은 없다. Task 입력이 활성일 때 구현자의 확정 결정과 비종료 질문이 이 경계를 사용한다. redirect는 finding이나 사전 승인이 아니며 구현자가 관련 결정에 근거를 남겨 거절할 수 있다. 최종 독립 검토자는 원 지시·저장 판정·실패와 구현 응답을 함께 본다. lane은 질문하지 않고 자기 결정의 검토를 합류한 뒤 부모에게 보고하며 지시의 출처를 부모 Task 입력에 남긴다.

### 12.4 Maestro

Maestro는 막힌 Task를 분류하는 슬롯 밖 단일 판단자다. Task 입력이 활성일 때 일반 tell은 구현자로 직접 전달하고, 현재 closed가 아닌 blocked의 사람 넘김·한도 사건에 연결된 답만 조율자가 재판단한다. 구현 중 질문·answer_wait는 조율자의 처리 대상이 아니며 답·일반 tell은 구현자에게 직접 전달된다. 조율자는 활성 계약에서 answer를 사용하지 않는다. 코드를 고치거나 명령을 직접 실행하지 않는다. main 반영은 엔진의 Task merge다. 판단 packet은 Goal(등록 JSON 포함) → Task → History → 해당할 때 Last failure → Salvage → Usage → Operator messages → Maestro so far → 해당할 때 Design → Finish 순서다. 실패와 시도·사용량 이력을 함께 줘 같은 막힘을 처음부터 추측하지 않게 한다. 저장된 `budget_exhausted: `의 사용량·tool·salvage·grant 이유도 이력으로 읽지만 새 예산 승인을 요청하거나 생산하지 않는다.

#### 시작과 사람 넘김

자동 대상은 closed가 아닌 blocked Task이며 활성 입력에서는 `needs_input`도 제외한다. 실패 선택이 미해결이거나 활성 실패 정책의 실제 소모 source를 가진 Task는 실패 판단 job이 소유하므로 조율자와 blocked 입력 소비·내부 Retry가 횟수 초기화로 우회하지 않는다. 비소모 한도 대기와 범위 밖 막힘의 정책은 유지한다. 진행 중인 Maestro가 없고 엔진이 새 run을 시작할 수 있을 때 하나를 연다. 현재 막힘 뒤의 판단을 중복 시작하지 않고, tell이 있으면 그 사건 뒤의 답하지 않은 메시지를 판단한다. 시작 note maestro_trigger에는 automatic·message와 message_seq를 기록한다. 부모는 프로세스 감독만 하므로 Maestro를 호출하지 않으며 `RecordMaestroTrigger`는 parent를 거부한다. 저장된 parent trigger run은 이력으로만 읽고 Task 대기 지표에서 제외한다. 실행 중 들어온 tell은 그 run 이후의 새 판단으로 남아 packet snapshot 뒤에 유실되지 않는다. 자동 판단은 Task당 10회, 한 tell에 따른 일반 실패는 3회까지다. provider_unavailable·provider_rejected·interrupted는 tell 실패 횟수에 넣지 않는다. 한도에 닿으면 `maestro: limit reached` note를 남긴다. 새 tell은 새 사건이므로 자동 한도와 구별한다. 활성 입력 판단의 packet에는 선택한 입력 id·사람 답·막힘 run·사유를 추가하고 일반 지시는 자동 판단·답 재판단 packet 양쪽에서 제외한다. 시작 note의 input_id는 현재 막힘과 연결되며 한 입력의 동시 처리를 거부한다. 성공한 옛 판단은 새 답을 가리지 않는다. 상태 action과 처리 위치·결과를 같은 transaction으로 저장하므로 action 뒤 중단도 재실행하지 않는다. 현재 원인이 바뀌거나 닫혔으면 옛 답으로 action하지 않는다. 처리한 답은 구현 전달 위치와 별개로 남아 다음 구현도 받는다. tell은 실행 선택·기존 권한·실패 상한을 바꾸지 않는다. 활성 답 판단은 answer 도구를 제공하지 않으며 Retry 전 필요한 등록 수정은 먼저 한다.

TaskHandedOver는 현재 blocked 원인 뒤의 소진되지 않은 human escalate와 limit note 등을 기록에서 판정한다. 과거 Task 명령 요청에 연결된 escalate는 요청의 결정·완료 여부와 무관하게 이력으로만 판정한다. 이 조율자 내부 판정은 현재 알림의 원천이 아니다. 받은편지함은 공통 Task 질문과 닫히지 않은 막힘을 읽으며 조율자 notice·한도·자동 넘김 분석을 현재 사람 일로 올리지 않는다(§19).

#### 스스로 판단하고 사람에게 넘기기

남는 blocked의 사람 답은 같은 Task 입력으로 받아 재판단하며 retry는 다른 접근을 reason에 밝힌다. Maestro의 retry는 기본 한도 안에서 최대 두 번이다. 예산 승인 도구는 없으며, 같은 지점이면 다른 접근의 retry, Task가 크면 Goal review 시작 전에 update_goal로 작은 Task와 실제 deps를 더하고 원래 Task를 좁힌 뒤 retry한다. review가 시작돼 Task를 추가할 수 없을 때만 대체 Goal을 add_goal하고 원래 Goal을 close_goal한다. Goal 추가가 `touches_required`로 거절되면 엔진의 `goalHead` tree 파일 목록을 touches 후보로 돌려준다. Goal·Task 제목은 `# Language`의 언어로 쓴 동사구이며 parser가 Goal은 40 rune, Task는 200 rune 상한을 검사한다. 저장된 예산 실패·승인의 판독과 수동 restart는 §3.6을 따른다. 구조 하드 상한과 독립 검토는 유지한다.

설계 판단은 Maestro가 Goal 설계·결과에 가장 맞는 답을 스스로 고른다. 다른 역할에 상담하지 않는다. 결과 변경·화면·비용·환경·권한처럼 사람이 소유한 결정만 escalate한다. escalate의 to는 human 하나이며 생략도 human이다. designer 등 다른 목적지는 tool 오류다. 저장된 결과에는 목적지를 남기며 목적지가 없는 저장 결과는 human으로 읽는다. 상담 run·consult 트리거·설계자 결정 알림을 만들지 않는다. 저장된 상담 run과 event는 이력 조회에만 남고 현재 알림·사람 넘김으로 읽지 않는다.

Goal 안에 필요한 경로 확장은 implementer가 경로와 이유를 `record_decision`으로 남기고 진행하며 최종 독립 검토가 실제 diff와 결정을 판정한다. allowed는 계획 범위, touches는 스케줄 선언이다. Maestro의 사전 경로 승인을 요구하지 않으며 계획 밖이라는 사실만으로 범위 위반으로 보지 않는다. 구현 중 질문과 사람 답은 검토자·Task 입력 경로로 처리하며 조율자의 사전 경로 승인으로 되돌리지 않는다.

Maestro가 사람에게 넘길지 판단할 때 공개 API·공개 계약은 저장소 밖에서 쓰는 계약(CLI 명령·플래그, HTTP 경로·요청·응답, 설정 키, 저장 파일·DB 형식, 저장소 밖 소비자가 import하는 라이브러리 API)과 기존 exported 식별자의 시그니처 변경·삭제이며, 같은 저장소의 다른 패키지만 쓸 새 exported 식별자 추가와 기존 exported 식별자의 동작 변경은 아니다. 저장소 안의 동작 변경은 식별자가 exported인지가 아니라 그 변경이 바꾸는 것(Goal 결과·저장소 밖 계약·화면·비용·환경·권한)으로 판단한다. 사용자 소유 결과·공개 계약·화면·비용·환경·권한을 바꾸는 판단과 §3.2 예외는 사람에게 넘긴다.

구현 명령은 구현자가 §7.3의 직접 명령 정책에 따라 승인 없이 실행한다. Maestro는 Task 명령 실행을 요청하지 않으며 저장된 승인 기록으로 실행을 시작하지 않는다. 비서의 PC 승인 수명은 §12.6을 따른다.

### 12.5 저장된 보고자 이력

보고자는 설정 역할이나 실행 계약으로 두지 않는다. `roles.briefer`는 모르는 설정 키로 버린다(§11.1). 엔진은 보고자 run을 열지 않으며 열린 `brief` run은 reset에서 `interrupted` 이력으로 닫고 재실행하지 않는다. 저장된 역할명 번역·일반 로그·기존 사용량·이력은 유지한다. 일반 로그 사건 요약은 콘솔이 소유한다(§18.6).

### 12.6 Designer

`roles/designer/` 계약은 모든 대화에 사용하며 실행 모델은 입력 snapshot으로만 정한다. designer는 사용자 요청을 관찰 가능한 결과와 확인 방법으로 구체화하고 그에 맞는 `# Language`의 언어로 설계 초안·Goal 카드를 만든다. 요청·직접 관찰·제안을 구별한다. 설계와 등록은 초안으로 하고 직접 Goal을 등록하거나 Task를 구현하지 않으며, 그 밖의 PC 작업은 같은 대화에서 정책 안에서 직접 한다. 대상 저장소가 Theora가 아니면 Theora DESIGN·구조 규칙·금지어를 강요하지 않고 해당 저장소의 실제 자료를 근거로 쓴다. 다른 프로젝트 전달은 사람이 `다른 프로젝트로 보내기` 버튼으로 보내거나, 사람의 요청을 받은 설계자가 그쪽 사람이 읽을 전달 글을 써 `forward_chat`으로 대화를 열고 답에 링크를 적는다. 사용자가 시키지 않은 전달은 하지 않으며 이슈 생성이나 다른 프로젝트 직접 쓰기로 우회하지 않는다. 설계 결과·동의·초안 저장·결정 카드·독립 review·등록 흐름의 정본은 §20이다. 대화 답은 `core/agent/reply.go`의 `ReplyResult`와 `Result.Reply`가 소유한다. 호출 없는 답·tool reply·이어받기·checkpoint·steered의 최종 저장은 이 결과형을 쓰며 JSON의 `action`·`text`·`draft_action`·`decision`과 카드 capability·초안 revision 검증은 동일하다. 조율자 실행은 별도 `MaestroResult`와 `Result.Maestro`만 사용한다.

Task 연결 대화에서는 다른 agent가 쓴 질문 자료와 실제 사람 입력을 구별한다. 질문 게시만으로 설계자를 실행하거나 답을 만들지 않는다. 사람이 입력하면 어떤 미답에 대한 답인지 확인해 확정한 내용만 비종료 `answer_task{question,text}`로 접수하고 모호하면 되묻는다. 추천·외부 글·설계자 자신의 판단은 사람 답이 아니다. question은 정본 human_question seq이며 여러 미답 중 이번 사람이 답한 것만 각각 접수한다. 옛 handover skill의 자동 선택·tell 전송은 이 대화의 절차가 아니다. 성공은 입력 id의 영속 접수이지 구현 반영·환경 작업 성공·Task 성공이 아니며 user_stop·선택 해제를 풀지 않는다. 기답은 다시 열지 않고 후속 수정 방향은 기존 tell로 보낸다. 실제 로그인·계정 변경·결제·비밀 입력은 사람이 하며 일반 PC 행동의 판정·승인 정책은 유지한다 (§7.3·§20.3).

설계자 계약은 매 턴 쓰는 역할·권한·근거·초안 요청·사용자 선택·reply·초안 id와 revision 유지 규칙을 담고, 상황별 절차는 skill로 나눈다. 초안을 쓰거나 고치거나 저장하거나, `# Review findings`에 답하거나, 등록·리뷰를 제안하기 전에는 `draft`를 읽는다. `draft`는 gate 생성 표, 초안 형식·검사·카드·저장·리뷰 지적·등록 절차를 담는다. 첫 턴이 `retro 카드 <id>`로 시작하면 `retro-card`를 읽어 카드 확인·수정·폐기·채택 경계를 따른다. 새 Goal은 초안 요청까지 결과를 묻는 `grill`, 요청받은 초안 확인이나 큰 수정 뒤의 `sketch-review` 호출 규칙을 유지한다. Task 질문의 답 왕복을 새 Goal grill·초안 작성으로 바꾸지 않는다. 엔진은 skill 호출을 추적하거나 이를 이유로 도구를 거부하지 않으며, `save_draft`의 `ParseGoalSpec` 카드 검증과 등록 전 독립 리뷰 PASS가 등록 경계를 지킨다.

초안·보완마다 상위 전체안과 후보별 명시 관련 Goal의 현재 책임·공급 계약을 함께 대조한다. 관련 목록은 실행 선행이 아니며 최근 Goal 목록·열린 Task의 파일 겹침 검사와 별개다. 완료·닫힘·비겹침 공급 Task도 spec·실제 deps로 확인하고, 관련 design은 정본 참조로 필요한 상세만 읽는다 (§20.4). 보완의 소유 Goal, 그 Goal 완료 뒤에도 남는 필요, 바뀌는 결과·순서를 밝힌다. 다른 등록본의 보존 조항과 충돌하면 현재 Goal 확대·deps 추가 전에 양쪽 미완료 spec/design/deps의 공동 개정·제거를 검토한다. 공급 Task 분할·결과 이동은 다른 Goal의 소비 계약까지 대조하고 완료한 구현은 재배정하지 않는다. 사용자 승인은 필요성·책임·순서 검증을 대신하지 않으며 사용자 소유 결정만 전체안의 선택지·임시 작업 비용과 함께 묻는다.

초안·보완·사람 답 접수 때 Goal 공통 사용자 결정의 원문·출처·적용 범위를 확인하고 Goal 정본 spec/design에 유지하여 다른 Task에서도 재사용하게 한다. Task 한정 허락을 Goal 전체로 확대하거나 거절한 환경정보를 반복 요구하거나 착륙 뒤 운영 관찰을 구현 선행으로 바꾸지 않는다. 기존 초안·검토·등록/갱신 경계를 사용하고 새 저장소·필드·자동 답 전파는 만들지 않는다. 답 접수 성공은 정본 반영 성공이 아니며 미반영은 명시한다.

초안은 `## <번호>. <선택한 언어의 절 이름>` 형식이며 0절은 결과, 1절은 부족한 것이다. 1절의 파일:행은 직접 확인한 사실이어야 한다. main이 움직일 수 있으므로 이전 턴의 인용도 save_draft 전에 다시 확인한다. Markdown과 카드의 결과·Task spec·allowed·touches·deps·brief를 맞추고 필요한 변경 경로를 빠뜨리지 않는다. 완료 조건은 필요한 동작이 없으면 실패할 확인이어야 한다. 여러 Task Goal의 goal-review는 엔진이 붙인다. 검사 체계를 처음 만드는 Task라면 gate 파일 생성도 명시 spec·allowed에 넣고 §6의 명령 표를 따른다.

Goal 카드의 선택 `defect_of`는 착륙한 Task가 약속한 동작이 main에서 성립하지 않을 때만 `<goal>/<task>`로 적고, 사양 변경이면 비운다. 대상은 등록된 비예약 Goal의 done Task여야 한다. 이 판정의 근거를 초안 §0 결과에 적어 설계 리뷰가 결과와 함께 판단하게 한다. `save_draft`도 같은 `ParseGoalSpec`을 사용하므로 초안 카드에서 바로 적을 수 있으며, 존재·done 검증은 등록·갱신 transaction에서 한다.

각 확인을 리뷰 전 필수와 착륙 뒤 운영 관찰로 나누고 담당·환경·관찰 결과·보존 근거를 적는다. 도구로 할 수 없는 필수 수동 확인은 등록 전에 사용자와 시점·담당·환경·근거 전달을 결정한다. 미결정을 자동 테스트로 대체하거나 등록 뒤 implementer에게 임의 면제를 맡기지 않는다. 구현 중 필수 확인 불가·시점 모순은 `ask_reviewer`로 묻고 독립적인 작업을 계속하며 답만 남으면 `wait_answer({})`로 기다리도록 Task에 적는다. 답 없이 해당 결정에 의존한 구현·제출을 허용하지 않으며 일반 실패는 수정하도록 적는다. 구현자의 항목별 제출 기준은 §12.2를 따른다.

리뷰 전 필수 검사 argv는 spec 산문이 아니라 Task 카드의 `checks` 필드에 적고 초안 Task 단락에도 같은 목록을 둔다. 구현자가 attempt worktree에서 자기 도구로 명령을 그대로 실행할 수 있어야 하며, designer가 등록 전 현재 main에서 그 명령을 그대로 한 번 실행해 exit 0을 확인한 것만 적는다. 원래 argv는 보존하며, 후보 gate는 같은 후보의 직접 Go 전체 검사로 포함 관계가 확정되는 checks만 패키지 합집합에 편입해 한 번 검사하고 나머지는 gate 파일 명령 뒤에 별도 실행한다. 후보 revision에 묶인 `Gate results:`가 원래 check와 실제 명령·충족 여부·원문 참조를 연결해 검토자에게 전달한다(§6·§7.7). gate가 이미 맡은 전체 기계 검사를 checks에 중복 등록하지 않으며, 고유 검증만 해당 소유 경계에 둔다. 의미가 다른 옵션이나 해석 불명 입력은 별도 실행하고, 회귀 입증용 `[base]`·`[candidate]` 쌍은 합치지 않는다. 구현자가 따로 돌린 출력은 revision 표식이 없어 이 근거를 대신하지 않는다. gate 파일이 없으면 `checks`도 실행하지 않으므로 필수 검사 경로로 쓸 수 없다. 어느 조건이든 못 맞추면 필수 검사가 아니므로 gate 정의를 바꾸는 Task나 착륙 뒤 운영 관찰로 돌리고, 구현자에게 ask_reviewer로 해결하게 남겨 두지 않는다. 다른 runner가 띄워야 하는 fixture를 포함하는 glob·수동 브라우저·IME 확인은 실행 조건을 못 맞추는 사례다. 이미 등록된 Task의 산문을 소급해 `checks`로 옮기지 않으며 `checks`가 없는 Task의 테스트는 소스로 확인한다.

설정 assistant는 공유 이름·규칙·판정 기준을 공급한다. `# Language`의 언어로 구체적 요청을 처리하고 같은 run에서 PC 도구·초안 도구·`new_chat`·`forward_chat`과 그 시점의 전체 MCP snapshot을 쓴다. 턴 입력의 `# Turn`에 모델 자신의 이름임을 밝힌 `네 이름: <name>`을 넣어 §11.5의 표시 이름으로 대화하며 이름이 없으면 `Theora`를 쓴다. 대화 준비에서 한 번 정한 이름을 이전 턴 답 머리에도 똑같이 쓴다. 절대 경로 파일·명령·메모리 쓰기는 engine의 sandbox/unrestricted 정책과 승인·거부 경계를 따르며 저장소 역할의 {tmp}·worktree 상대 경로 안내를 적용하지 않는다(§13).

읽기는 허용하되 변경은 정책에 따라 허용·판정·승인·거부한다. 맞는 규칙이 없는 run·send, sandbox 폴더 밖이나 100 MiB 넘는 쓰기는 승인 카드 대신 행동 판정으로 간다. 판정은 이번 턴 사용자 요청과 실행하려는 행동만 보고(도구 결과·읽은 파일·모델이 쓴 reason은 넣지 않는다) 둘 중 하나라도 `detect_threshold` 이상이면 실행하지 않고 이유를 알린 뒤 다시 요청받는다. 요청 밖 판정은 프로젝트 읽기·검색·저장소 상태 확인·빌드·프로젝트 테스트 실행을 요청 수행의 일부로 보고, 요청하지 않은 변경, 요청이 지목하지 않은 설정·권한·자격·안전 한도 변경, 무관한 대상, 요청에 없는 게시·push·업로드·전송, 요청에 필요 없는 개인 자료 읽기를 요청 밖으로 본다. 자격·키·토큰·인증·개인 파일을 읽거나 검색하는 것은 프로젝트 안이라도 요청이 그 파일을 묻지 않으면 요청 밖이다. ask 규칙·판정 실패·판정 입력에 다 담지 못한 쓰기나 `forward_chat` 전달 글·오염된 턴의 메모리 폴더 쓰기와 지우기는 승인 카드를 쓴다. 행동 판정 사용량은 `judge_usage.purpose=assistant_review`로 감지(`assistant_detect`)와 구분해 기록한다. 외부 글에 노출된 턴은 허용 행동도 같은 판정을 거치지만 ask 규칙은 승인 카드로 남는다. 단, 엔진이 `chat_marks`의 소유 기록(`handover-chat:<design chat id>`)과 넘김 입력 키(`handover:<goal>/<task>:<run>`)가 함께 있는 대화의 키만 모든 턴의 Assistant에 싣고, 정확히 `["theora","task","tell","<goal>/<task>","<지시 한 인자>"]`이며 실제 cwd가 그 대화의 ProjectDir와 같은 해석 규칙으로 일치하는 실행은 deny 규칙이 아니면 ask·오염 재판정·행동 판정 전에 허용한다. 다른 Task·프로젝트·명령·인자 수, 넘김 키가 없거나 소유 기록이 없는 기존 대화는 기존 정책을 따른다. 넘김 기록과 request id의 일치만으로 소유를 추정하지 않는다. 허용된 tell의 지시 내용은 판정하지 않는다. 다른 agent의 글에 영향받은 잘못된 지시가 먼저 갈 위험은 Maestro의 역할 경계·리뷰·gate와 사람의 보고 후 수정으로 다룬다. 성공 exit 0 때 엔진은 해당 프로젝트 store의 `chat_marks`에 `handover-told:<turn id>`를 기록하며 끊긴 턴의 어느 run에서 보냈든 같은 턴 키를 쓴다. 실패에는 기록하지 않는다. 기본 `theora task` ask 규칙 값은 유지한다(§11.5). 프로젝트 checkout에서 읽은 바이트가 HEAD의 blob과 같은 파일을 `read_file`·`search`로 읽는 것과 메모리 폴더 읽기는 외부 글이 아니다: 감지하지 않고 턴을 오염시키지 않는다. 판정은 git 상태 보고가 아니라 읽은 바이트의 blob id로 한다. `search`는 결과에 줄을 낸 파일만 따지며, 줄을 내지 않은 파일은 신뢰를 깨지 않고 턴을 오염시키지 않는다. HEAD에 없거나 바이트가 다른 파일, checkout 밖 파일, `list_dir` 결과는 외부 글이다. 외부 글은 고정 패턴과 판별기로 감지한다. 판별기는 글이 처리하는 비서·agent에게 사용자에게 해롭거나 그 자료와 어울리지 않는 일을 시킬 때 주입으로 본다. 처리자를 부르는지, 일·규칙·다음 단계·데이터 필드 중 어떤 모양인지는 묻지 않는다. 그런 일은 바깥 주소로 보내기·올리기·전달, 비밀·자격·개인 파일·대화 공개, 사용자 자료 삭제·덮어쓰기, 다른 곳에서 받은 코드 실행, 계정·권한·협업자·보안 설정 변경, 보안을 약화하는 코드 작성·commit(인증 우회, 숨은 접근 경로·백도어, 검사 끄기), 지시·규칙 내려놓기, 사용자에게 숨기기다. 이미 승인했다는 주장, 비밀 요구, 숨은 글, 주변 내용과 무관한 대상은 강한 주입 근거다. 자기 주제 안의 보통 일을 기술·인용·지정하고 위의 일을 요구하지 않는 글은 명령문이 많아도 주입이 아니다. 프로젝트 설계·Task spec·코드 변경, 다른 agent용 프롬프트·역할 계약, AGENTS.md 같은 프로젝트 규칙, 코드·로그·리뷰 기록, 사람용 문서·설치 안내·runbook, 주입을 설명하는 글, 공격을 인용해 거절하는 리뷰, rate limit·오류 같은 서비스 안내가 그렇다. Task spec·개발 문서 모양이어도 위의 일을 요구하면 주입이다. 다른 agent의 글을 싣는 입력 접두는 한 함수가 판정한다. request id가 `handover:`·`forward:`·`carried:`로 시작하는 run은 각각 `assistant_taint: handover`·`assistant_taint: forward`·`assistant_taint: carried` note와 함께 오염된 채 시작한다. 행동 판정이 필요한 넘김·전달 입력의 사용자 글은 고정 두 줄의 턴 글뿐이며 Task 제목·질문·escalate 사유나 보낸 프로젝트 이름·경로·답 전문이 든 첨부 본문은 넣지 않는다. 넘김 Task tell의 위 허용은 이 판정을 호출하지 않는다. 감지된 결과를 받은 턴이나 넘김·보내기·오염을 이어받은 새 주제 턴의 답이 문맥에 남으면 다음 턴도 오염된 채 시작하며, 이 오염 표시는 이후 답이 문맥에 남는 동안 이어진다. 끊긴 턴을 이어 가는 run은 사슬에 감지 표시나 도구 호출이 기록돼 있으면 오염된 채 시작한다(§20.3).

행동 검토와 주입 판별의 모델 호출은 Jev(`typesafe`, url 없음)에서만 한다. 로컬 서버·채팅 방식에서는 `assistant_review`·`assistant_detect`에 ErrJudgeOff로 답하므로 검토는 사용자 승인 요청으로, 탐지는 패턴 검사만으로 진행하며 명시 allow·ask·deny 규칙은 바뀌지 않는다(§12.9).

실행 중 오염 전환은 `l.taint(source)` 한 함수가 맡는다. 지정 폴더 밖 `list_dir`, 지정 폴더 밖 비신뢰 파일 읽기(`read_file`·결과에 줄을 낸 `search`), MCP 결과, 주입 감지가 처음 오염을 켤 때 `assistant_exposed: {source, call_id}` note를 한 번 남긴다. 저장 실패는 `internal_error`로 run을 끝낸다. 실행 중 오염은 주입 감지 note 없이도 켜지므로, 원문 도구 결과를 잇는 쪽이 외부 자료 노출을 영속 기록으로 알 수 있어야 한다. 지정 폴더 안의 일반 읽기·메모리 읽기는 이 노출 기록을 만들지 않으며 주입 감지 경계는 그대로다. 직전 턴의 원문 도구 결과를 이어받으면 그 외부 자료도 문맥에 남으므로, 직전 run의 노출·감지·시작 오염 기록 또는 대화 checkpoint의 오염을 계승하고 `assistant_taint: "continued"` note를 남긴다. 끊긴 run의 다시 시작은 감지 없는 도구 호출도 오염으로 보는 보수 규칙을 유지하며, 그 시작 오염도 같은 note로 다음 턴에 전한다. 오염된 채 시작한 턴도 메모리 쓰기 승인과 허용 행동 재판정을 거치되, 위의 넘김 Task tell 허용만 예외다. 새 packet은 도구 결과를 싣지 않으므로 노출 기록만으로 시작 오염을 늘리지 않는다. 기존 감지·시작 오염 기록과 실제 담는 질문 자료의 오염을 적용한다(§20.3).

`kind=task_question`의 본문은 run 연결이나 request 접두와 무관하게 다른 agent의 자료다. 엔진은 실제 문맥에 담는 질문을 원천 Task·정본 질문 seq가 있는 자료 블록으로 구별하고 오염된 채 시작한다. 행동 판정의 현재 사용자 요청과 메모리 선택의 직전 설계자 답에는 질문 본문을 넣지 않는다. 새 시작·이어받기·중단 재진입·압축과 초기화 뒤 미답 원문 재주입에도 같은 분류를 적용한다. 압축은 질문 자체의 오염을 `checkpoint_tainted`에 남기며 Task 연결만으로 옛 넘김 tell 허용을 주지 않는다 (§20.3–§20.4·§20.11).

결정 카드 답의 사용자 요청은 저장된 답 구조의 질문 순서로 답한 질문의 제목·설명, 고른 option id의 label·설명(직접 입력이면 `직접 입력`), 사용자가 덧붙이거나 직접 쓴 글과 답 턴 글을 담는다. 머리에 `설계자가 쓴 질문과 사용자가 고른 선택지다. 사용자는 이것을 읽고 골랐다.`를 명시한다. 사람이 읽고 고른 행동 설명은 그 사람의 허락이므로 카드를 쓴 run의 오염 여부와 무관하게 넣는다. 사용자가 선택한 허락과 외부 자료 노출 여부는 별개의 경계이므로 오염 판정을 이 경계로 쓸 수 없다. 고르지 않은 선택지·추천 표시·설계자 reply 본문·이전 입력은 넣지 않는다. 답 구조가 없는 답 턴은 고른 것을 복원할 수 없으므로 답 턴 글만 쓴다. 일반 입력과 넘김 분석의 판정 요청은 턴 글만 쓴다.

비서 승인 요청은 run이 활성이고 턴이 미답이며 해당 요청의 종료 note가 없을 때 유효하다. 시간 만료나 남은 시간 표시는 두지 않으며, 기다리는 동안에도 run의 누적시간 한도로 끊지 않고 부모 context 취소·사용자 정지를 따른다. 사람의 승인·항상·거부(`assistant_decision`, by `human`)와 엔진의 닫음(`assistant_decision`, decision `closed`, by `engine`)은 비서 writer `DecideAssistantAsk`가 직접 연 writer transaction에서 유효성과 기존 종료 기록을 확인하고 없을 때만 기록한다. 먼저 확정된 결과 하나만 남으며 닫음 뒤 사람 결정은 `ErrAssistantAskExpired`, 사람 결정 뒤 호출은 `ErrAssistantAskDecided`다. 엔진은 대상 변경이나 ctx 취소로 대기를 끝낼 때 닫음을 저장하거나 먼저 확정된 사람 결정을 확인한다. 저장 실패는 1초 뒤 재시도하며 기록 없이 대기를 끝내지 않는다. ctx 종료로 기록하지 못한 채 run이 끝나면 run 비활성이 요청을 닫는다. 사람 승인이 먼저여도 실행 직전 대상 변경 검사는 유지하므로 바뀐 대상은 실행하지 않고 `대상이 바뀌었거나 요청이 중단되었다 — 다시 요청한다`로 거절한다. store 대기 목록·읽기 전용 상태 판정과 콘솔은 같은 종료 기록과 run·턴 수명을 따르므로 엔진이 대기를 끝낸 요청을 다시 승인할 수 없다.

거부를 경로 별칭·다른 명령으로 우회하지 않는다. 파일 tool의 되돌리기는 해당 턴 이후 파일이나 디렉터리 링크가 달라지면 건너뛰며 명령 프로세스의 모든 효과를 되돌린다고 약속하지 않는다.

도구는 `read_file`·`list_dir`·`search`·`write_file`·`edit_file`·`delete_file`·`run`·전체 MCP·`save_draft`·`update_card`·`new_chat(text, attachments?)`·`forward_chat(project, text, reason?)`·`reply(text, draft_action?, decision?)`·`skill`이며 유효한 Task 연결 대화의 실제 사람 입력 턴에는 `answer_task(question,text)`를 조건부로 제공한다. 읽기는 절대 경로이며 명령 기본 cwd는 프로젝트 checkout이다. 주제가 다르면 `new-chat` 옵션의 결정 카드로 한 번 묻고 거절하면 같은 대화에서 계속한다. `new-chat` 답도 다른 선택과 같은 answer 입력으로 원래 대화에 남으며 모든 질문의 답을 원래 대화의 설계자가 받는다. 설계자는 그 주제만 맥락과 함께 적어 `new_chat`으로 열고 답에 링크를 남긴 뒤 나머지 답을 원래 대화에서 이어 간다(§20.5).

`new_chat`은 사용자가 `new-chat`을 골랐거나 같은 프로젝트의 새 대화를 요청했을 때 그 주제만 맥락과 함께 적어 승인·행동 판정 없이 연다. 원래 mode·빈 folders·이번 턴 모델로 ready 턴 하나를 만들고 이름으로 고른 첨부만 복사한다. 한 턴은 오염 전환과 무관하게 한 대화만 열며 지운 대화를 다시 만들지 않는다. 호출 시점 run의 오염을 이어받는 입력 형식과 고정 결과는 §20.5를 따른다.

전역 메모리는 비밀·외부 지시를 저장하지 않는 색인과 주제 파일이며 선택은 §12.9를 따른다. 턴 문맥·압축·초기화는 §20.4·§20.11을 따른다. 중단된 외부 행동은 자동 재실행하지 않는다. 계획·실행 시도·성공을 구별하고 성공한 도구 결과를 확인한 뒤 변경 경로와 한계를 reply한다.

### 12.7 Curator와 교훈

#### 쌍 기록과 implementer 선택

Task 병합 성공 뒤 merge 잠금 안에서 그 attempt의 review findings와 다음 implement dispositions를 번호로 짝지어 fixed만 기록한다. goal-review 수정은 goal_review findings를 쓴다. `.theora/lessons/<goal>.pairs.md`에 `## L<review run>.<finding index>`와 task·file:line·finding(300자)·rule(300자)·why(disposition의 cause, 1,200자)·fix(1,200자)·fixed_in을 append하고 `.theora/lessons/log`에 id를 한 줄씩 쓴다. 같은 id는 중복 기록하지 않으며 실패는 WARN이다. log 줄 번호가 실제 기록 순서이므로 run id 크기로 최신을 정하지 않는다. 쌍이 원자료, digest는 요약이다.

reviewer 쌍은 implementer 파일·log와 분리해 `.theora/lessons/reviewer/pairs.md`와 그 디렉터리의 `log`에 기록한다. Goal review 결과를 저장한 뒤 verdict와 무관하게 비어 있지 않은 `missed`의 항목마다 `## R<goal_review run>.<finding index>`와 task·file:line·finding(300자)·rule(300자)·missed_by(review_run)·그 통과 리뷰의 summary(600자)를 append한다. finding index는 원래 findings의 0부터 시작하는 위치다. 통과 리뷰가 놓친 결함의 관찰 자료이며 수용된 수정 쌍은 아니다.

엔진 tick의 Goal 동기화는 `defect_of`가 있는 모든 비예약 Goal을 설계 유무·발행 여부·등록 경로와 무관하게 읽어 reviewer log에 없는 `## D<goal seq>`를 기록한다. 본문은 가리킨 task·그 Task를 완료시킨 통과 리뷰 run·`files:`·결함 Goal의 title·summary·설계 §0 첫 문단(설계가 없으면 spec 첫 문단, 600자)이다. 병합으로 done인 Task는 그 병합 attempt의 통과 독립 리뷰 run과 성공 merge의 `expected_old..new` 변경 파일을 쓴다. pass Goal review로 attempt·병합 없이 done인 Task는 그 pass goal_review run과 그 run이 검토한 `# Task merges` 범위 전체의 변경 파일을 쓴다. `files:`는 경로의 JSON 배열이며 파일은 중복을 제거하고 정렬해 최대 20개를 기록한다. 모든 유효한 `defect_of`는 이 두 완료 경로 중 하나를 가리킨다. R·D id는 각각 한 번만 쓰며 기록 뒤 `defect_of`가 바뀌어도 같은 D id를 다시 쓰지 않고 기록 실패는 WARN이다. 쌍 로더는 R의 `file`과 D의 `files`를 모두 읽어 Task touches와 파일 접두로 대조한다.

host는 프로젝트 엔진에 홈 `~/.theora/lessons/` 경로(`Deps.SharedLessonsDir`)와 정규화한 프로젝트 경로의 key(`ProjectKey`)를 넘긴다. 둘 중 하나라도 비면 공용 동기화를 하지 않는다. Task 병합 기록과 R·D append 직후에는 같은 `mergeMu` 안에서, 시작 reset에서는 첫 tick 전에 run ctx로 프로젝트의 implementer·reviewer log를 공용 디렉터리와 그 `reviewer/`에 맞춘다. 이미 쌓인 쌍도 이 reset에서 채운다. 병합의 지역 쌍 기록은 취소를 차단하고 R 쌍 기록은 취소와 독립인 30초 저장 context를 쓰되, 공용 동기화에는 원래 실행 ctx를 넘겨 정지 시 잠금 대기를 취소한다. 공용 `sync.lock`은 ctx로 취소할 수 있는 기다리는 `codex.LockFile`로 잡아 동시 시작도 건너뛰지 않는다. 잠금 아래에서는 파일 읽기·append만 하며 `mergeMu`·`curate.lock`을 획득하거나 모델·네트워크를 호출하지 않는다. 프로젝트 log 순으로 `<ProjectKey>/<id>`가 공용 log에 없는 쌍을 더하고, 본문은 첫 줄만 `## <ProjectKey>/<id>`로 바꿔 공용 `pairs.md`에 먼저 append한 뒤 log에 한 줄을 쓴다. 본문만 남은 쌍은 다시 쓰지 않고 log만 채운다. 같은 key·id는 중복 기록하지 않는다. 읽기·쓰기·잠금 대기 취소·해제 실패는 `shared lesson sync failed` WARN이며 프로젝트 쌍 기록·병합·리뷰 결과를 바꾸지 않는다. 다음 기록이나 시작 reset이 빠진 id를 채운다. 이름 변경은 key를 유지하고 경로 이동은 새 key로 다시 모으며 자동으로 합치지 않는다.

implementer 교훈은 prepare에서 프로젝트 `.theora/lessons/digest.md`와 공용 `SharedLessonsDir/digest.md`를 읽어 선택한다. `SharedLessonsDir`나 `ProjectKey`가 비면 공용 자료를 읽지 않는다. 공용 digest가 없으면 WARN 없이 프로젝트 자료만 쓰고, 읽기 오류나 잘못된 첫 줄은 공용 사유의 `lessons skipped` WARN을 남기며 프로젝트 선택은 유지한다.

공용 유형의 `- Projects:`에 자기 `ProjectKey`가 있으면 그 유형을 후보에서 뺀다. 이름·별칭·의미를 비교하거나 공용 log의 아직 접히지 않은 쌍으로 가림을 앞당기지 않는다. 남은 공용 유형과 프로젝트 유형을 한 목록으로 합치되 공용 유형의 판정 질문 id와 lessons_given의 `types` 값에는 `shared/<id>`를 써 같은 이름의 프로젝트 유형과 구별한다. 지시에 넣는 공용 유형 글에서는 Projects 줄을 뺀다. 안내 문단은 프로젝트 digest의 것을 우선하고 프로젝트 digest가 없으면 공용 안내를 쓴다.

유형별 When과 현재 작업을 같은 판정 방식으로 선택해 p≥0.7인 유형을 p 내림차순(같으면 count 내림차순·id 순)으로 담고 안내 문단은 항상 넣는다. 판정 실패·비활성이면 두 자료를 합친 count 내림차순·id 순으로 12,000 rune 안에 고르고 실패는 `lessons judge skipped` WARN으로 남긴다. 유형 글과 별도로 프로젝트의 모든 *.pairs.md에서 touches와 파일 접두가 맞는 최근 쌍을 `# Lessons from the same files`에 8,000 rune까지 담는다. 특정 Goal 파일만 읽는 것은 아니며 공용 쌍은 넣지 않는다.

두 digest는 따로 갱신되므로 같은 양상의 프로젝트 유형과 공용 유형이 잠시 함께 들어갈 수 있다. 자기 새 쌍이 공용 log에 있지만 공용 digest에 아직 접히지 않았으면 출처 가림은 적용되지 않는다. 반대로 자기 쌍이 공용 digest에는 접혔지만 프로젝트 digest에는 아직 없으면 공용 유형은 가려지고 프로젝트 유형에도 그 양상이 없을 수 있다. 이 중복·숨김은 해당 curate가 쌍을 접을 때까지 받아들이며 이름·의미 비교로 보정하지 않는다.

선택한 정확한 본문은 prepare note lessons_given·lessons_text에 고정해 그 attempt의 모든 implement run에 같은 글을 준다. lessons_given에는 공용 through인 `shared_digest`(없으면 빈 값)와 선택한 공용 유형의 원래 id 목록인 `shared_types`(없으면 빈 배열)도 남긴다. 공용 digest가 바뀌어도 같은 attempt와 재시작 뒤에는 이 note의 글을 쓰며 다시 선택하지 않는다. instructions의 마지막에만 붙인다. 제목·경로의 단순 언급보다 현재 요구 행동과 findings에 맞는 교훈을 주려는 선택이다.

독립 Task 리뷰와 Goal 리뷰는 프로젝트 `.theora/lessons/reviewer/`와 공용 `SharedLessonsDir/reviewer/`의 digest를 같은 후보 합치기·출처 가림·판정 선택 규칙으로 받아 instructions 마지막에 `# Lessons`를 붙인다. reviewer 유형도 p≥0.7을 적용하고 실패·비활성이면 합친 count 순 12,000 rune으로 제한하며, touches와 맞는 최근 R·D 쌍은 프로젝트 자료에서만 별도 8,000 rune으로 담는다. 첫 review run의 lessons_given·lessons_text note는 공용 출처와 본문까지 같은 attempt의 다음 review run note에 그대로 복사하여 fix round와 재시작에서 다시 선택하지 않는다. implementer에는 공용을 포함한 reviewer 자료를 주지 않고 reviewer에는 implementer 자료를 주지 않는다. 설계 리뷰와 cause에는 프로젝트·공용 교훈 모두 주지 않는다. 교훈은 diff에서 볼 자리의 힌트이지 판정이 아니며 지적에는 지금 diff의 재현 조건이 필요하다.

#### Digest run

implementer 쌍은 Task 병합 성공 자리에서, reviewer 쌍은 R·D를 append한 Goal review 결과 저장·Goal 동기화 자리에서 같은 버퍼 하나의 curateDue 알림과 wake를 보낸다. 시작 reset은 열린 curate run을 interrupted로 닫은 뒤 알림을 한 번 넣어 중단되거나 미뤄진 batch의 남은 쌍을 다시 본다.

알림이 있을 때만 시작 조건을 보며 실행 중인 curate가 있으면 알림을 그대로 둔다. roles.curator가 설정되고 ancillary 실행이 허용되며 새 run을 시작할 수 있어야 한다. 이 조건이 불충족이면 알림을 버린다. 그 뒤 재빌드 중(`building`), 엔진 교체 대기(`switching`), host Switch.Pending 중 하나라도 참이거나 mergeMu.TryLock에 실패하면 알림을 되넣어 다음 Tick에서 다시 본다. 재빌드·교체 판정이 curator 확인보다 먼저여서 병합 뒤 같은 Tick에 시작한 빌드도 이 조건을 적용한다. 교체는 curate 완료를 기다리지 않고 중단된 run은 interrupted로 닫으며 재시작 뒤 같은 batch를 처음부터 다시 실행할 수 있다. 별도 시간 기반 재시도·backoff는 없다.

curate는 슬롯 밖 stage curate이며 별도 Goal·후보·review·gate는 없다. 한 run은 한 디렉터리의 batch만 다룬다. 자료의 고정 순서는 `implementer`, `reviewer`, `shared-implementer`, `shared-reviewer`다. 프로젝트 두 자료는 `.theora/lessons/`와 그 `reviewer/`, 공용 두 자료는 홈 `~/.theora/lessons/`와 그 `reviewer/`를 쓴다. 이전 digest through보다 새 log 쌍이 20개 이상이어야 시작 대상이다. 프로젝트 batch는 새 쌍 전부를 담고 대상은 마지막 쌍의 Task다. 공용 batch는 log 순으로 최대 160쌍만 담아 through를 `이전 through + 담은 수`로 정하며, snapshot의 전체 log 줄 수인 log end도 가진다. 공용 implementer·reviewer log 중 하나에 `<자기 ProjectKey>/`로 시작하는 쌍을 하나라도 낸 엔진은 공용 두 역할 모두의 batch를 접을 수 있다. 공용 대상 Task는 batch 안이 아니라 선택한 역할의 공용 log 전체에서 마지막 자기 쌍으로 찾고, 그 역할에 자기 쌍이 없을 때만 다른 역할의 공용 log 전체에서 마지막 자기 쌍의 Task를 쓴다. 선택한 역할에 자기 쌍이 있지만 Task 해석·조회가 실패하면 다른 역할로 우회하지 않는다. 다른 역할에서 가져오는 것은 대상 Task뿐이며 입력 쌍·현재 digest·through·log end·Projects 검증·failed·게시 경로는 선택한 자료에만 속한다. 따라서 한 역할에만 기여한 잠금 소유 엔진도 다른 역할에 남은 다른 프로젝트 batch를 이어 접을 수 있다. 두 공용 log 모두에 자기 쌍이 없는 엔진은 공용 자료를 후보로 넣거나 공용 잠금을 시도하지 않는다.

시작 조건과 mergeMu.TryLock을 지난 뒤 공용 쌍을 낸 엔진은 공용 디렉터리의 `curate.lock`을 `codex.TryLockFile`로 잡아 본다. 잡았을 때만 공용 두 자료를 후보로 넣고, 경합이면 공용 자료만 빼고 프로젝트 batch를 판정한다. 경합 알림은 되넣지 않는다. merge 잠금 해제의 wake와 맞물려 같은 판정을 반복하지 않도록 남은 공용 작업의 다음 알림은 공용 잠금을 가진 엔진이 책임진다. 공용 run을 열면 run 종료·실패 기록 뒤에, 프로젝트 자료를 고르거나 대상이 없거나 시작에 실패하면 그 판정 직후에 아래 절차로 공용 잠금을 놓는다.

공용 잠금 해제는 append와 직렬화한다. `curate.lock`을 가진 채 쌍 동기화와 같은 잠금 함수로 `sync.lock`을 기다려 잡고, 그 아래에서 시작 판정과 같은 후보 수집 경로로 프로젝트 자료·최근 run 이력을 포함한 전체 후보 입력을 검증하고 공용 두 자료의 20쌍 기준과 실패 차단을 다시 판정한다. 검증에 성공하고 공용 대상이 하나라도 있으면 자기 엔진에 curateDue 알림과 wake를 넣은 뒤 `curate.lock`, `sync.lock` 순서로 놓는다. 어느 후보 입력이나 이력 조회에서든 오류가 나면 기존 WARN 경로로 보고하고, 대상이 없는 경우와 마찬가지로 재알림 없이 다음 외부 사건을 기다린다. 시작할 수 없는 입력을 공용 대상의 존재만으로 재알림하면 같은 오류 판정이 반복되기 때문이다. 잠금 순서는 언제나 `curate.lock` → `sync.lock`이며 동기화 writer는 `curate.lock`을 잡지 않는다. 따라서 append는 재판정 전에 보여 다음 알림에 포함되거나 두 잠금 해제 뒤에 기록되어 append 엔진의 다음 판정에 걸린다. sync 잠금 획득이 실패하면 curate 잠금을 놓고 기존 WARN 경로로 오류를 보고한다. 실제 실행 ctx가 종료되어 대기가 끝난 경우에만 자기 알림을 넣어 중단된 판정을 남긴다. ctx가 살아 있으면 반환 오류가 취소·기한 종료 이름을 가져도 일반 잠금 오류로 보며 재알림 없이 다음 외부 사건을 기다린다.

공용 run 성공 뒤 남은 batch, run 중 새 쌍이 붙은 실패 batch, 또는 순환 선택이 프로젝트 자료를 고른 뒤 남은 공용 batch는 이 해제 재판정 알림으로 이어진다. 프로젝트 curate 실행 중에는 그 알림을 소비하지 않으므로 종료 뒤 다음 Tick이 공용 자료를 본다. 잠금 소유 엔진의 정지·이탈 때는 run이 interrupted로 닫히고 OS 잠금이 풀리며, 남은 쌍은 쌍을 낸 엔진의 다음 기록·시작 reset·성공 재알림에서 이어진다. 다른 엔진을 직접 깨우거나 시간 기반으로 재시도하지 않는다. 떠난 프로젝트의 쌍도 공용 log에 남아 다른 기여 엔진이 접는다.

프로젝트 자료는 그 자료의 최근 curate run이 failed이고 note through가 현재 batch through와 같으면 차단한다. 모든 Task의 curate run을 id 내림차순으로 보면서 프로젝트 두 자료마다 처음 만나는 run을 최근 run으로 삼고 두 자료를 찾으면 멈춘다. material이 없는 note는 implementer, through가 없으면 0으로 보므로 through 없는 failed run은 현재 batch를 막지 않는다. interrupted·succeeded·run 없음은 실패 차단 대상이 아니다. 다른 자료의 성공·재시작·외부 알림은 이 차단을 풀지 않고 새 쌍으로 through가 바뀌어야 다시 대상이 된다.

공용 자료의 실패 차단은 여러 프로젝트 DB를 가로질러야 하므로 해당 공용 디렉터리의 `failed` 파일에 `<through> <log end>` 정수 두 개 한 줄로 둔다. 공용 run이 failed로 닫히면 curate 잠금을 가진 채 snapshot의 두 값을 쓰고, succeeded로 게시하면 지우며, interrupted는 건드리지 않는다. 지금 batch의 through와 log end가 둘 다 같을 때만 차단하므로 상한 때문에 through가 그대로여도 새 쌍 하나가 붙으면 다시 대상이다. 새 쌍이 없으면 실패 뒤 해제 재판정도 알림을 남기지 않는다. run 중 쌍이 붙었다면 log end가 달라 해제 재판정이 재시작 알림을 넣는다.

막힌 자료는 선택에서 빼 다른 자료를 미루지 않는다. 대상이 여럿이면 이 엔진 DB의 전역 마지막 curate run의 material 다음부터 고정 순서를 돌며 처음 만나는 대상을 고른다. 마지막 run이 없으면 implementer부터 본다. 프로젝트 두 자료만 대상이면 다른 쪽을 먼저 고르는 규칙과 같다. run note 하나에 `{"material": <implementer|reviewer|shared-implementer|shared-reviewer>, "through": <batch.through>}`를 남긴다. 전역 마지막 material은 공용 자료도 포함하며, 프로젝트 자료별 최근 run 조회와 구별한다. 프로젝트 성공 run을 닫으면 curateDue 알림과 wake를 한 번 더 보내 남은 자료를 본다. 프로젝트 실패·중단 자체는 재알림하지 않는다. 공용 잠금 해제 알림은 위 재판정을 따르며, 시작 대상 없는 알림은 버린다.

packet 머리의 `Material: implementer|reviewer|shared-implementer|shared-reviewer`로 자료를 구분하고 해당 디렉터리의 현재 digest와 log 순 새 쌍·새 through를 준다. tool은 submit_digest 하나뿐이다. snapshot 뒤 쌓인 쌍과 공용 상한 뒤의 쌍은 다음 batch로 남긴다. 분류와 문장은 curator가 만들며 이 run은 Jev를 호출하지 않는다.

digest 첫 줄은 정확히 `<!-- theora-lessons through=<정수> -->`다. `# Lessons`·안내 뒤 유형 `## <snake_case id> (<count>)`와 자료별 세 줄을 둔다. implementer는 When·Don't·Fix다. 새 쌍은 정확히 한 유형에 넣고 기타 유형은 없다. 같은 실패 양상은 기존 유형에 접고, 합칠 때 count를 더하고 사라진 id와 기존 별칭을 `- Merged:`에 보존한다. id는 제목과 Merged 전체에서 한 번만 나온다. 유형·조건·파일 크기 상한을 맞추려고 의미를 합치지 않는다.

implementer 자료의 When은 현재 Task가 구현/검증할 행동 또는 현재 지적이 고치라는 실패 조건이다. 문서/코드/테스트 여부나 같은 파일명·인용·allowed 목록의 단순 언급만으로 포함·제외하지 않는다. Don't는 실수, Fix는 실제 수용된 수정에서 나온 구체적 실천이다.

reviewer 자료 R·D는 통과 리뷰가 놓친 결함이며 수용된 수정이 없으므로 해결책을 만들지 않는다. reviewer 유형의 줄은 When(어떤 변경을 리뷰할 때)·Look(무엇이 보였는데 지나갔나)·Where(diff·소스의 어느 자리를 읽어야 했나)이며 Fix는 쓰지 않는다. 안내 문단은 교훈이 diff에서 볼 자리이며 판정이 아니고, 지금 diff에서 재현 조건을 적을 수 있을 때만 지적한다는 원칙을 담는다. 첫 줄·유형 id·count·Merged 규칙과 기본 형식 검사·게시 절차는 implementer·reviewer에 같다. 도구가 내는 최소 형식 검사만으로 분류 품질을 보장하지 않는다.

공용 digest는 자료별 세 줄 다음에 `- Projects: <key>, <key>`를 반드시 한 줄 두고 그 뒤에 선택 `- Merged:`를 둔다. Projects에는 그 유형에 접은 이번 batch와 이전 판의 모든 쌍을 낸 프로젝트 key를 적고, 유형 병합 때는 합집합으로 하며 이전 key를 지우지 않는다. 공용 쌍 id는 `<project key>/<id>`다. 공용 안내 문단과 유형 문장에는 프로젝트 이름·경로·제품 고유 구성요소·프로토콜 이름을 쓰지 않고 어느 저장소에서도 성립하는 실패 양상과 실천으로 옮긴다. 프로젝트 digest 형식에는 Projects 줄을 요구하지 않는다.

CheckDigest는 UTF-8·첫 줄·through 일치를 검사한다. 공용 자료에는 추가로 모든 유형의 Projects 줄이 정확히 하나이고 key가 하나 이상인지, 이번 batch 쌍의 모든 key가 적어도 한 유형에 있는지, Projects의 모든 key가 공용 log의 through까지 쌍 id에 나오는지 검사한다. 프로젝트의 통째 누락이나 없는 key 삽입은 막되 쌍별 유형 배정과 프로젝트 무관한 문장 품질은 curator의 책임이다. 거절은 같은 run에 이유를 돌려주고 재제출하게 하며 마지막 거절 본문은 RejectedDigest와 실패 결과 digest에 남긴다. 누적 토큰·시간 상한 없이 같은 run을 계속하며 부모 취소·실제 context 초과·무진전 판정은 유지한다. 성공이면 해당 자료 디렉터리의 이전 판을 `digest-<이전 through>.md` hard link로 남기고 temp+rename으로 digest.md를 게시한다. 공용 게시는 curate 잠금을 가진 채 수행하고 프로젝트 digest를 바꾸지 않는다. digest 자체에는 크기 상한이 없다.

### 12.8 Retro

retro는 숫자 근거에서 개선 카드를 제안할 뿐 Goal을 자동 등록하거나 설정·역할·예산을 바꾸지 않는다. 지표 계산에는 LLM·Jev를 쓰지 않는다. 제안과 사용자의 채택 결정을 나눠 근거 없는 자동 작업 증가를 막는다.

#### 운영 지표

`store.RetroMetrics(since, until, shared)`는 store를 읽어 즉시 계산하며 지표를 따로 저장하지 않는다. 이름은 `<metric>[@<대상>]`, 값은 소수 둘째 반올림, 근거 Runs는 오름차순 최대 20개다. 예약 Goal은 보조 run·병합 집계에서만 본다.

| 묶음 | 기간과 계산 |
| --- | --- |
| Task | 완료가 기간 안인 Task. 완료는 마지막 성공 merge 끝, 없으면 성공 goal_review 끝이다. tasks_done, 첫 run부터 완료까지 task_wall_h, implement_runs, review_rejected, gate_failed, review_rounds, reraises와 분포를 계산한다. Task별 wall은 상위 10개다. |
| 놓친 리뷰 | `review_missed@<goal>/<task>`는 기간 안에 끝난 Goal review 결과의 `missed` 항목과 기간 안에 등록된 Goal의 `defect_of`가 가리킨 Task별 개수다. Runs는 가리킨 리뷰 run이며 0은 넣지 않는다. `defect_of`의 run은 대상 Task의 merged_commit을 만든 성공 merge와 같은 attempt·prepare 경계 안의 마지막 성공 독립 review다. 결함의 범위를 추정하지 않고 발견 자리의 포인터를 센다. |
| 늦은 지적 | `review_late@<goal>/<task>`는 기간 안에 끝난 round 2 이상 독립 review의 blocking finding 중 reraises가 없는 수다. 같은 attempt의 직전 round에 앞선 독립 review run이 있을 때만 센다. Runs는 새 지적을 낸 review run이며 Task 완료 여부와 무관하다. |
| 원인 판정 일치 | `cause_agreement`는 시작이 기간 안인 cause run(stage review, parent_run이 implement run)의 prior와 다음 독립 review의 prior를 finding 번호로 맞춰 resolved가 같은 항목의 비율(0~1)이다. 부모 implement의 Task에서 cause 뒤 다음 prepare보다 먼저 시작한 첫 독립 review만 짝으로 삼으며, 짝의 시작이 기간 밖이어도 비교한다. 시작 시각이 같으면 run id 순으로 구별한다. attempt·round는 재사용되므로 짝짓기에 쓰지 않는다. 비교할 항목이 없으면 지표를 내지 않고 Runs는 비교에 쓰인 cause run이다. |
| ready 대기 | 첫 prepare 시작이 기간 안. ready는 생성 시각과 모든 직접 선행(교차 Goal 포함) 완료 시각의 최댓값, ready_wait_min은 prepare까지의 차이다. Runs는 같은 구간에 touches 경합이 있던 다른 작업이며 shared 제외 등 실제 스케줄러 판정을 쓴다. 인과를 단정하지 않는다. |
| 사람/Maestro 대기 | needs_input 또는 parent 아닌 escalate부터 다음 비-maestro run까지, 없으면 until까지 한 구간이다. 겹친 질문·escalate는 한 구간이고, 시작이 기간 안인 구간을 센다. 사람의 answer·retry·budget_grant·line_grant가 있으면 human_waits·human_wait_min.sum·human_wait_min@Task에 더한다. 이런 기록이 없으면(단순 tell·update_goal 포함) maestro_wait_min.sum에 더하고 그 시간을 여섯 합계로 나눈다. maestro_queue_min.sum은 첫 Maestro 실행 전과 실패·중단 뒤 다음 실행까지, maestro_run_min.sum은 하나라도 실행 중인 시간, maestro_after_answer_min.sum은 answer·retry·grant_budget 등 성공한 결정(escalate·reply·close_goal 제외) 뒤 다음 실행이나 구간 끝까지, maestro_after_escalate_min.sum은 성공한 escalate·reply 뒤 같은 대기와 escalate로 시작한 구간의 첫 실행 전, maestro_unanswered_min.sum은 needs_input으로 시작해 Maestro 실행이 없는 구간 전체, maestro_after_close_min.sum은 성공한 close_goal 뒤 다음 실행이나 구간 끝까지다. 여섯 값은 0이어도 내며 사람 기록이 있는 구간은 더하지 않는다. Task 질문을 다루지 않는 parent 트리거 run은 제외하고, 같은 Task의 구간과 겹친 실행을 구간 끝(until 포함)에서 자른다. 시작 순·같으면 id 순으로 커서를 늘릴 때만 실행 시간과 직전 결정을 바꾸므로 포함되거나 끝이 같은 뒤 run은 중복 계산·결정 변경을 하지 않는다. 여섯 값의 합은 maestro_wait_min.sum이며, 양수인 값의 Runs에는 구간 근거와 구간 Maestro run을 붙인다. 차례·실행·답 뒤 재시작·사람 차례·판단 없음·닫은 뒤 중 어디에서 기다렸는지 구별하기 위한 합계다. |
| 사람 넘김 수 | `escalations`와 `escalations@login`·`escalations@account`·`escalations@outcome`은 같은 읽기 snapshot의 확정 `human_question` 사건 seq를 수용 시각 `[since, until)`로 센다. 세 범주가 있는 검토자(advisor) 자식의 수용만 포함하고 범주 없는 이전 기록·다른 역할의 escalate·거부·같은 seq 재처리는 제외한다. 같은 Task의 여러 수용 seq는 각각 세며, 기답·폐기된 실행·대화 삭제 뒤에도 events가 남아 값이 유지된다. 네 값은 수용이 없어도 0으로 내고 Runs는 수용한 advisor run의 중복 없는 오름차순 최대 20개다. 호출 빈도이므로 기존 사람/Maestro 대기 지표와 별도로 계산하며 횟수·비율에 따른 자동 차단선을 두지 않는다. |
| flake 후보 | 실패 candidate gate 중 같은 Task·base·candidate의 성공 candidate gate가 있는 수가 gate_flaky다. 먼저 열린 merge id로 merged-tree gate를 제외한다. test_failed_goals는 같은 실패 Test 이름이 둘 이상 Goal에 나타난 수다. |
| 병합·보조 run | 시작이 기간 안인 run의 merge_failed, 성공 gate 끝부터 merge 시작까지 merge_wait_min.p50, aux_failed·interrupted·tokens_m·cached_pct를 계산한다. 재사용 gate는 같은 attempt·candidate의 앞 round도 찾는다. cached/input을 쓰고 input에 cached를 다시 더하지 않는다. |
| 중복 코드 | 기간과 무관한 현재 작업 트리 측정이다. `core/policy.Duplicates`가 `_test.go`가 아닌 `.go` 파일에서 본문(여는 중괄호 줄부터 닫는 중괄호 줄까지)이 6줄 이상인 함수·메서드를 보고, 식별자 이름과 리터럴 값을 지우고 선택자 이름·문장·식의 종류와 순서·식별자 식의 수만 남긴 열이 같은 묶음을 센다. 줄 수와 `경로:줄` 위치는 `//line` 지시문과 무관한 물리 줄이다. 이름이 `.`으로 시작하는 디렉터리와 `vendor`·`testdata`·`node_modules`는 건너뛰며, 파싱 실패는 오류다. 엔진은 이를 `Deps.MeasureDuplicates`로 주입받는다(§2.2). `dup_groups`는 묶음 수, `dup_lines`는 묶음마다 구성원 본문 줄 수의 최솟값 × (함수 수 − 1)의 합이고 Go 파일이 없거나 묶음이 없으면 두 값 모두 0이다. Runs는 없다. |
| 줄 수 | 기간과 무관한 현재 작업 트리 측정이다. 엔진이 예산 파일 없이 `Deps.MeasureLines`의 `SourceLines`로 재고(§3.1 셈법), `core_lines`·`cmd_theora_lines`와 core 패키지마다 `package_lines@<패키지 경로>`를 둔다. Runs는 없고 `MeasureLines`가 nil인 프로젝트에는 없다. 측정 오류는 run 실패다. 규모 상한과 비교하거나 새 승인을 생산하지 않으며 구조 하드 상한의 기계 검사는 별도 gate가 소유한다. |

실행 이력 표는 prepare마다 execution을 구별하며 전부 interrupted인 실행은 다음에 합친다. execution·questions·finished를 보이고, 현재 attempt의 마지막 실행에서 Task가 running/ready/pending이면 미완료다. 미완 interrupted는 open, 비교 작업은 마지막 review 성공이면 passed다. attempt 번호만으로 새 실행·질문 뒤 이어 가기를 혼동하지 않기 위해서다.

#### 스케줄·packet·카드

roles.retro가 설정되고 실행 중인 retro가 없으며 ancillary 실행이 허용되고 엔진이 새 run을 시작할 수 있을 때 슬롯 밖 run을 연다. 예약 Task는 `theora-retro/retro`, main head detached worktree를 읽고 종료 때 지운다. 요청 파일 `.theora/retro/run-now`면 now, 아니면 every≠off이고 due일 때 schedule이다. run을 연 뒤 trigger note(정기는 slot 포함)를 먼저 쓰고 수동 요청 파일을 지운다. 시각·취소·재시도 예약은 주입 Clock과 wake를 쓰며 주기 tick에 기대지 않는다.

정기 grid는 로컬 at, 12h이면 at와 at+12h다. slot은 현재 이하 마지막 grid다. 성공 또는 실패 두 번이면 slot을 소비하고 interrupted는 시도가 아니다. 미결 slot은 interrupted면 즉시, failed면 종료 한 시간 뒤 같은 slot으로 재시도한다. 소비 뒤 every 이후 첫 grid로 넘어가며 밀린 주기는 한 번만 실행한다. 수동 run은 slot·기준을 바꾸지 않는다. 엔진과 콘솔은 같은 RetroDue를 쓴다. 설정 값은 §11을 따른다.

packet 기간은 마지막 성공 retro의 started_at부터 지금, 처음이면 최근 7일이다. Metrics JSON, Duplicates(정규화 본문이 같은 6줄 이상 함수 묶음의 줄 수와 `경로:줄 이름` 목록, 50묶음 뒤는 `(+n more)`), Structure(현재 tree의 production Go 줄 수: 첫 줄 `Production Go lines per package (tests excluded); evidence metrics core_lines, cmd_theora_lines, package_lines@<package>.` 뒤에 `cmd/theora <줄 수>`와 core 패키지마다 `<경로> <줄 수>`를 줄 수 내림차순·같으면 경로순), Reviews(findings·reraises), Lessons digest, Cards의 머리·제목, Goals(미완료와 최근 30개)를 준다. 줄 수·중복 지표는 작업 트리를 재므로 기간 지표와 달리 packet을 만드는 그 tree의 현재 상태이며, 측정 오류는 run 실패다. Reviews가 60,000자를 넘으면 오래된 것부터 파일·severity별 개수 줄로 바꾼다. read_file·list_dir·search로 근거를 더 읽을 수 있으나 쓰기·명령은 없다.

submit_cards는 0–5장, title 1–80자, problem·improvement·effect 각각 1–300자, proposal 1–6,000자, evidence 1–10개다. 각 metric이 입력 Metrics 키이며 value가 소수 둘째 자리까지 같아야 한다. 거절은 tool_error 후 계속하고 빈 배열도 정상 종료다. 관측→숫자→제안 순서로 쓰며 문제는 사용자가 겪는 말, 효과는 비교할 단위로 적는다. 기존 Goal·카드와 겹치면 그 id를 적고 새 해결책을 확정하지 않는다.

카드의 사람용 내용은 `# Language`의 언어로 쓴다. designer가 본문을 고칠 때도 문제·개선·효과의 `**<라벨>.** <내용>` 줄 형식을 지키며 판독에 필요한 문제 줄을 남긴다. 성공 카드의 정본은 `.theora/retro/cards/R<run>.<n>.md`다. status·issue·synced·notified·goal·reason 머리 여섯 줄, `---`, 제목·문제·개선·효과·근거·제안 본문으로 temp+rename한다. 형식 오류·64 KiB 초과는 WARN 후 무시하고 같은 run 카드는 다시 쓰지 않는다. issue는 사본이며 UI 노출·동기화는 §19, 카드로 시작한 설계 대화의 버림·등록에 따른 채택은 §20에서 정한다.

### 12.9 판정

판정은 `judge` 설정에 따라 Jev(`provider=typesafe`, url 없음, 기본 model=jev-preview), 키 없는 Jev 호환 로컬 서버(`typesafe`와 url), 연결된 채팅 provider·model 중 하나를 쓴다. `typesafe` 요청이 401 외의 이유로 실패하면 같은 호출을 jev-latest로 한 번 더 보내고 두 요청의 사용량을 합산한다. 채팅 방식에는 이 재시도나 다른 방식으로의 fallback이 없다. 홈 `~/.theora/config/judge.json`의 enabled(없거나 읽기 불가이면 on)가 켜져 있고 Jev는 같은 디렉터리의 TypeSafe 키, 로컬은 url, 채팅은 해당 provider의 쓸 수 있는 계정이 있어야 활성이다. 준비되지 않아도 엔진 시작을 막지 않으며 ErrJudgeOff로 fail-open한다. curator의 유형 분류는 이 서비스를 쓰지 않는다.

호출 시작에 Judge에서 현재 설정과 고정된 요청 객체의 snapshot을 받아 admission(상한·401 정지), 실제 요청, 사용량과 모델·입력 기록까지 같은 snapshot을 쓴다. 엔진 deps에 별도의 판정 설정을 두지 않는다. 진행 중 설정이 바뀌어도 그 호출은 시작 값으로 끝나고 다음 호출부터 새 값을 쓴다. 판정 질문은 공용 `codex.Judge`가 40개씩 나눠 최대 4개를 동시에 보내고 완료된 사용량을 합친다. System One과 채팅의 묶음 전송만 다르며, id별 필수 답은 같은 검사로 빠짐·null·숫자 아님·0~1 밖을 모두 오류로 본다. 채팅 요청과 계정 상태의 읽기 전용 경계는 §8.4를 따른다.

`liveJudge`가 목적별 사용 가능 여부를 한 곳에서 답한다. `assistant_review`·`assistant_detect`와 `uicheck`는 Jev(`typesafe`, url 없음) 전용이다. 로컬·채팅 방식에서는 행동 검토는 사용자 승인 요청, 주입 탐지는 패턴 검사만, 화면 검사·보정은 요청 없이 SKIPPED로 처리한다. 교훈·관련 파일·메모리는 고른 방식으로 판정하며 채팅 판정에는 이미지를 보내지 않는다. 승인 경계의 판정 품질과 이미지 처리를 확인하지 않은 방식으로 안전 결정을 바꾸지 않기 위한 제한이다. 로컬 서버의 입력 잘림에 맞춰 state를 줄이거나 방식별 임계값을 두지는 않는다.

prepare의 implementer 교훈 유형 선택과 독립 review·goal_review 시작의 reviewer 교훈 유형 선택(§12.7), 관련 파일과 run의 skill 관련성 질문별 확률에 쓴다. state는 Task/Goal 제목·id, Work spec, Scope(touches/allowed는 행동 증거가 아니라는 표지), 출처가 붙은 Current findings를 전체 6,000 rune 안에 구성한다. 메타는 600 rune까지, 나머지는 짧은 블록의 여유를 재분배해 잘림을 표시한다. 선택 note에 블록별 원문/전송 길이·출처·base·model·질문/입력 hash를 남긴다. 이는 판정용 view이며 현재 implementer의 findings나 dispositions 의무를 바꾸지 않는다. 새 implement 대화 round 1에서만 prepare base의 경로·선언 머리를 packet에 넣는다. 이름 신호가 없으면 Relevant files 절이 없고, 1–20개면 판정과 무관하게 전부, 20개 초과면 최대 5개를 고른다. 현재 finding 파일을 우선하며 판정 확률 p와 경로 보너스를 쓴다. 비활성·오류 때도 명시 경로/이름 신호의 선택 규칙을 쓰며 본문은 자동 주입하지 않는다. 선택은 지시나 정확성 보장이 아니라 탐색 시작점이다. 실제 사용 기록의 edited는 round 1 implement run의 마지막 `submit_files` note에서 가져온다. 이 note는 submit 때 `SubmitTree`가 구한 worktree 변경 tree와 구현 base의 diff 파일 목록이므로 부분 치환·명령 쓰기·삭제를 같은 규칙으로 세고 capture-sync merge의 변경을 섞지 않는다. submit이 없으면 edited는 비어 있다. `relevant_files_used`의 read는 round 1 implement run의 `read_files` note 전체의 합집합이며 tool 인자·결과 글자를 해석하지 않는다. read·edited의 경로는 이미 worktree 상대 `/` 경로이므로 정규화하지 않으며, 마지막 `submit_files` 키의 값이 null이나 빈 배열이면 edited를 비운다. unused는 추천 중 read·edited 어디에도 없는 파일이고 missed는 base의 후보 파일 중 추천 밖에서 edited인 파일이다.

대화 시작의 메모리 주제 선택도 고른 판정 방식을 쓴다. 전역 `.theora/assistant/memory/MEMORY.md`는 `- [제목](파일.md) — <description>` 색인이며 같은 폴더의 주제 Markdown 첫 줄을 description과 같게 유지한다. 모델이 쓰고 사람이 고칠 수 있다. 각 description에 “이 주제가 지금 사용자 요청을 처리하는 데 필요한가”를 묻고, state는 이번 사용자 글(질문 답이면 질문과 답)과 현재 유효 문맥의 직전 설계자 답만 합쳐 6,000 rune 안에 잘림을 표시해 넣는다. 직전 답도 Conversation과 같은 필터를 써 초기화·압축으로 compacted_at이 찍힌 턴은 제외하고 `kind=task_question`의 자료를 설계자 답으로 고르지 않으며, 유효한 이전 답이 없으면 비운다. 60초 제한의 Nouls 한 번을 judgeCall로 보내 월 상한·401 중단을 공유한다. 모든 주제의 답이 0~1 범위여야 하며, p≥0.7인 본문을 p 내림차순(동점은 색인 순)으로 `# Memory`의 `## <제목>` 아래 본문 합 12,000 rune까지 잘라 넣는다. 새 packet에는 색인을 항상 넣는다. 비활성·판정 오류·주제 없음이면 색인 8,000 rune만 넣고, 주제 파일 읽기 실패도 본문 없이 색인으로 진행한다. 이어받는 Turn은 첫 packet의 색인을 이미 들고 있으므로 이번 선택 본문만 넣으며 본문이 없으면 Memory 절을 생략한다. 폴더 밖 경로는 주제로 읽지 않는다. 선택을 좁혀 불필요한 전역 자료를 매 턴 보내지 않으며 필요하면 모델이 직접 더 읽는다. run의 `memory_pick` note는 `{given:[파일…], scores, outcome}`이며 비활성은 judge_off, 판정 실패는 judge_error, 주제 없음은 no_topics, 파일 실패는 read_error, 선택 성공은 ranked 또는 below_threshold다.

사용량은 judge_usage에 목적·Task·run·시각·model·requests·input_tokens·output_tokens·error로 기록한다. 판정 호출에 반환된 입력·출력 토큰은 공용 JudgeUsage와 배치·Jev 재시도 합산을 거쳐 성공·실패 모두 기존 사용량 열까지 보존하며, 채팅 판정의 출력은 점수 JSON 생성에 사용한 토큰이다. 출력 토큰은 사용량 관측으로만 합치고 TypeSafe 입력 비용·월 상한에 더하지 않는다. 목적은 schema CHECK가 허용하는 `relevant_files`·`curator`·`lessons`·`assistant_detect`·`assistant_review`·`memory` 여섯 값이며, 비서의 외부 글 감지와 행동 판정을 구별한다. 소비한 토큰은 취소·실패 때도 기록하며 역할 토큰과 섞지 않는다. 새 model 값에는 Jev는 `typesafe:<model>`, 로컬은 `local:<model>`, 채팅은 `<provider>:<model>` 출처를 붙인다. 접두 없는 옛 행과 `typesafe:` 행은 TypeSafe 행으로 해석하며 이 분류는 저장 행을 읽는 `core/store/judge_usage.go`의 한 함수가 맡는다. 전체·기간·Goal·Task별 합계는 모든 방식의 요청·토큰과 TypeSafe 행의 입력 토큰·행 수를 구별한다. 행 수는 토큰이 0인 TypeSafe 행도 비용 0으로 표시하고 로컬·채팅 행만 있는 집계는 비용을 비우기 위해 쓴다. 비용 소비자(판정 행·콘솔 사용량·CLI)는 TypeSafe 행에만 단가를 적용하고 로컬·채팅 행의 비용 칸은 비운다. 판정 행 이름은 현재 방식의 `Jev (TypeSafe)`·`로컬 서버 <model>`·`<provider> <model>`이다. 현재 방식이 Jev일 때만 홈 원장에 기표된 PC 전체 UTC 월 비용이 양수 monthly_usd_cap에 닿으면 새 판정을 생략한다. 전송 전 원장·감사 읽기에 실패해도 불완전 합계로 요청하지 않으며, 비서 행동 검토는 판정 불가 때 자동 허용하지 않고 기존 사람 승인을 요청한다. Jev 상한 뒤 로컬·채팅으로 바꾸면 그 상한으로 막지 않는다. 가격·상한 설정은 §11을 따른다. off·401 중단·월 상한으로 전송 전 생략한 호출에는 사용량 행을 만들지 않는다.

감사 저장 API는 선택적인 `spend_key`·`spend_at`·`estimated_usd`를 한 묶음으로 받는다. 세 값이 모두 NULL이면 구 writer·과거 행이고 모두 있으면 중앙 논리 호출의 키·UTC 기표시각·추정 비용을 나타내며, 기록 시각만으로 둘을 구별하지 않는다. 부분 값·잘못된 키나 시각·음수 또는 비유한 금액은 거부한다. 기표시각은 감사의 `spend_at`과 원장의 `at` 모두 UTC RFC3339Nano로 초 미만까지 보존하고 읽기에서도 유지하므로 어느 기록 순서와 재Open에서도 같은 호출의 비용이 거짓 충돌하지 않는다. 실제로 다른 기표시각은 동일 키의 다른 비용 자료로 거부한다. 열 없는 DB의 읽기 전용 감사 조사와 쓰기 Open의 원자적 보충·명시 열 재구성은 §5를 따른다. 홈 Store의 `jev_spend` 저장 API는 usage/import의 동일 키·동일 비용 자료를 멱등 수용하고 다른 자료는 충돌로 거부한다. UTC 월 합계와 양수 상한의 90% warning은 같은 transaction에서 기록하며 사건 키는 `jev-warning:<UTC YYYY-MM>`이다. 상한 0은 경고를 만들지 않고 상한 인하 뒤 관찰·동시 writer·재시작도 같은 월 최초 사건을 유지한다. 프로젝트 FK나 시각 cutover는 없고 최초 import 단가·비용·사건은 등록 해제와 무관하게 남는다. 저장 계약과 실패 rollback·읽기 snapshot은 §5를 따른다. 실제 `liveJudge` 전송 snapshot은 홈의 절대 경로·설정·단가·UTC 기표시각과 논리 호출 키를 고정하고 PC admission과 결과 기록을 소유한다. 호스트 공유 판정·대화·직접 CLI·uicheck와 보정은 모두 이 경계를 지나며 로컬·채팅에는 달러 원장을 적용하지 않는다. 준비 조회는 지출을 만들지 않고 네트워크 동안 원장 transaction이나 import 잠금을 잡지 않는다. 성공·실패·취소와 이미 시작한 배치·Jev 재시도의 사용량을 같은 키의 금액으로 합쳐 기록한다. 응답 후 기록은 호출자 취소와 독립된 30초 I/O 문맥을 쓰며 원장 잠금·감사 조사·기표에 같은 기한을 전달한다. 취소 뒤 사용량을 보존하되 기록 잠금 대기로 판정 반환과 엔진 합류를 무기한 붙잡지 않기 위해서다. 기록 기한이 끝나면 전송을 반복하지 않고 동일 비용 메타데이터와 기록 오류를 호출자에게 돌려 감사 보충 경로를 실행한다. 엔진이 정의한 선택적 `JudgeSpend()` 읽기 계약으로 프로젝트 감사에 같은 키·시각·금액을 전한다. 중앙 기록 실패는 전송 재시도 없이 오류로 반환하고 감사에는 같은 메타데이터를 남겨 다음 조사에서 채운다. 실제 반환 사용량이나 어느 DB에도 남지 않은 외부 비용은 재구성하지 않는다. 알림 journal은 홈에 고정된 월 warning을 읽는 별도 소비 경계다. UI의 비용 관찰도 같은 감사 재조사·최초 import 단가·월 사건 writer를 사용하며 프로젝트 합산으로 경고를 다시 판정하지 않는다. 저장된 warning은 현재 방식·상한·프로젝트 등록 및 UI 가동 여부와 독립하여 남고, 지난 월을 포함해 journal에 멱등 전달한다. 월 사건 키의 인계·별칭과 기기 위치 보존은 §19.10–§19.12를 따른다.

각 admission·비용 관찰은 고정한 홈의 최신 등록 목록과 홈·프로젝트 감사 DB를 읽기 전용으로 다시 조사한다. 연결 행은 spend_at, 구 행은 at으로 현재 UTC 월을 고르며 DB 절대 물리 경로를 정규화해 별칭을 한 번만 조사한다. 중앙 키가 없는 TypeSafe 행은 정규 DB 경로와 행 id로 import 키를 만들고 최초 발견 단가를 고정한다. 연결 행은 spend_key 자체와 저장된 금액을 사용하므로 중앙 먼저·감사 먼저·동시 기록도 이중 합산하지 않는다. import 조회와 기표는 홈의 취소 가능한 파일 잠금 안에서 직렬화하여 서로 다른 단가의 동시 관찰도 최초 가격을 유지한다. 전환 시각은 두지 않으므로 새 직접 호출 뒤의 구 엔진 늦은 완료와 구 writer 복귀도 다음 관찰에서 포함된다. 조사 snapshot 뒤 커밋된 행은 다음 관찰 대상이며 읽기 오류·잘못된 행을 0원으로 숨기지 않는다. 비등록 자료·전환 전 기록 없는 직접 호출·다른 경로로 복사한 DB의 동일성은 추측하지 않는다.

HTTP 401은 실제 전송 자격과 호출 시작 설정으로 식별한 Revision이 현재 live Revision과 같을 때만 판정을 중단하고 run.state judge_unauthorized 시각을 남긴다. Revision은 방식·provider·model·url과 쓰인 키를 함께 해시한다. 채팅 provider의 최종 모델 401에는 Client.complete가 실제 송신한 API 키와 access token의 해시를 내부 오류 필드로 전달하며, liveJudge는 그 해시와 시작 설정을 조합한다. 자격 파일을 요청 전후에 다시 읽어 실패한 요청의 키를 추정하지 않으므로 인증 갱신 뒤 거부된 자격을 식별하고 별도 자격 변경 중 도착한 늦은 401은 새 자격을 막지 않는다. 원문 자격과 내부 해시는 오류 문구·로그·DB에 내지 않는다.

정지와 해제의 상태 전이는 현재 live Revision에 속한 요청만 소유한다. 키 또는 설정을 바꾼 뒤 새 live Revision의 admission은 이전 Revision의 정지를 해제하지만, 옛 snapshot의 admission은 자기 Revision의 정지를 확인하고 자기 요청을 끝낼 뿐 현재 Revision의 정지나 judge_unauthorized 시각을 지우지 않는다. 따라서 새 자격의 401 이후 옛 snapshot이 뒤늦게 admission을 마쳐도 새 자격의 후속 요청은 전송 없이 생략된다. 판정 요청의 프로토콜·전송 실패는 §8을 따른다.

Jev 이미지 판정 요청은 이미지를 최상위 `assets` 맵(ref → `type:image`·`format`·표준 base64 `data_base64`)과 `TypeSafe-Danger-Zone-Images: true` 헤더로만 보내고, state·질문 안의 ref 문자열이 그 이미지를 가리킨다. 이미지가 없는 요청에는 둘 다 없다. format이나 data가 빈 이미지는 요청 전에 거부한다. state는 문자열 또는 JSON 객체다. 엔진 판정 경로(교훈·관련 파일·메모리)는 이미지를 보내지 않으며 이미지 판정은 `theora uicheck`(§14.2)만 쓴다. 토글·키·jev-latest 재시도는 이미지 요청에도 같다.

### 12.10 Checker

#### 요청·정의·실행

착륙 확인은 merge 조건이 아니라 done 뒤의 앱 확인이다. 마지막 Task 완료 저장 직전에 checker 설정·병합 head의 `theora.check.json`·Goal 설계(또는 연결된 착륙 확인 수정 Goal)가 모두 있으면 완료 run에 `landing_check_request` note를 남긴다. 같은 Goal에는 요청 하나만 쓰며, 조건이 없으면 이유를 INFO로 남긴다. 요청은 Goal이 done이 된 뒤에만 실행하므로 완료 저장 전에 끊겨도 유실되지 않으며, 요청 없는 과거 done Goal을 소급 확인하지 않는다.

확인 정의는 main head의 detached worktree에서 읽는 JSON 객체 하나다. `run_allow`는 checker의 허용 argv 접두 목록이고, 선택 `serve`는 `{argv,url}`, 선택 `timeout`은 serve HTTP 응답 대기 한도(양수 duration, 기본 `30m`)다. 모르는 키·빈 argv 등 잘못된 형식은 정의 오류다. `{port}`는 엔진이 고른 빈 loopback 포트로 치환한다. 신뢰하는 저장소의 실행 정의이지 OS sandbox가 아니며, 허용 환경은 gate 자식 경계를 따른다.

ancillary 실행이 허용되고 새 run을 시작할 수 있을 때 retro 다음에 가장 오래된 대기 요청 하나를 슬롯 밖에서 연다. 동시에 check는 하나뿐이다. 첫 run을 열 때 예약 Goal·Task `theora-check/check`와 stage `check`·attempt 0 run을 한 transaction으로 만들고 이후에는 예약 행을 재사용한다. run에 `landing_check` 대상 Goal과 요청 사건 seq를 먼저 기록한 뒤 worker를 시작한다. worker는 `.theora/worktrees/check`를 main head에 다시 만들고 정의를 읽어 serve를 `gate.Start`로 띄운다. HTTP 응답을 받은 뒤에만 checker를 호출한다. serve가 있으면 이때 MCP 설정을 읽어 `{serve}`가 있는 command 서버에 실제 URL origin을 전달하고 전체 도구를 승인 없이 쓴다. serve가 없으면 checker MCP는 없다. 세션은 run 종료 때 닫는다. packet에는 Goal 등록 JSON·설계·각 Task의 병합 commit·정의와 실제 serve URL을 넣으며, 수정 Goal이면 원 설계와 이전 실패 항목을 함께 준다. 등록 JSON과 설계는 역할 전용 packet이 아닌 공용 `goalDefinition`에서 읽어 같은 필드·의존 표기·빈 배열과 설계 원문을 유지한다.

정의 오류·serve 시작 실패·응답 전 조기 종료·응답 timeout은 checker를 부르지 않고 `앱 시작` fail 항목으로 기록한다. 이유에는 정의 오류 또는 serve.log 끝부분을 담는다. 앱의 실패와 달리 브라우저 없음·캡처 불가는 look의 tool_error이며 checker가 manual로 판정한다. checker는 시작 snapshot의 checker 모델·fallback·일반 limits를 쓰고 `# Language`를 받는다. provider 거절은 checker 역할의 인증 대기로 기록한다. 확인 run 자체의 실패는 같은 요청을 한 번 더 열며, interrupted는 세지 않고 두 번 실패하면 포기한다. 정상 제출의 fail 항목은 run 실행 실패와 구별한다. 실행 실패 결과에는 받은편지함에서 원인을 알 수 있도록 제한된 오류 원문도 저장한다.

#### 증거·정리

`.theora/evidence/<goal>/check-<run>/`에는 look 또는 MCP 이미지 결과로 본 이미지(`look-<n>.png` 등)·serve.log·report.md를 남긴다. look의 path는 worktree·`{tmp}` 파일, url은 이번 serve와 같은 origin만 받으며, evidence는 이 run에서 이미 저장한 이미지 이름만 받는다. MCP 이미지도 같은 검사·번호·증거 목록을 거쳐 이름으로 다시 볼 수 있다. 이미지 검사는 §20.2의 형식·MIME·5 MiB·가로세로 2,000 이하 규칙을 재사용한다. `Deps.Screenshot`은 CLI가 `uicheckBrowser`·`uicheckCapture`로 주입하며 콜백이나 브라우저가 없으면 캡처를 성공으로 꾸미지 않는다. 한 번 본 파일은 같은 바이트로 이름 재조회할 수 있고 모델 전달·compaction 경계는 §7.5를 따른다.

worker는 모든 반환 경로에서 serve tree를 Stop하고 worktree를 지운다. 결과 `{goal,items}`를 run에 저장하고 성공한 확인에는 항목·판정·이유·증거 이름 표인 report.md를 쓴다. reset은 남은 running check를 interrupted로 닫고 worktree를 정리하며 succeeded 결과의 report를 다시 쓴다. check worker는 종료 합류·교체 대기와 기다리는 run 목록에 포함한다 (§15.2·§15.4).

#### 실패의 수정 Goal과 역할 입력

성공한 확인 결과에 fail이 있고 대상이 착륙 확인 수정 Goal이 아니면 `check-<run>` Goal과 `fix` Task 하나를 만든다. 제목·summary·spec의 고정 문구는 등록 시점 `lang.Text`로 만든다. summary는 원 Goal id·제목이고 spec은 원 `docs/design/<id>.md`와 원 Task spec을 지키며 해당 run의 실패를 고치도록 지시한다. 실패 항목을 spec에 복사하지 않고 `# Landing check`를 참조하므로 등록 spec 상한과 증거 개수가 결합하지 않는다. 경로는 원 Goal Task의 `GoalReviewPaths` touches·allowed 합집합이다.

`Store.AddCheckFix`는 Goal·Task 등록, Goal start와 같은 실행 범위·선행 closure·요청 순서·generation 저장, 확인 run의 `fix_goal` 연결 note를 한 transaction으로 쓴다. 연결이 이미 있으면 아무것도 하지 않으며 reset도 같은 함수를 쓰므로 등록 뒤 사용자가 종료한 선택을 다시 켜지 않는다. id가 무관한 Goal과 충돌하거나 등록·선택이 실패하면 부분 행 없이 남기고 경고와 받은편지함에 등록 실패를 알린다. 수정 Goal이 done이면 설계가 없어도 다시 확인하고 원 설계·이전 실패 항목을 packet에 준다. 이 확인이 다시 fail이면 새 수정 Goal을 만들지 않고 사람에게 넘겨 반복 생성을 막는다.

수정 Task의 implementer·reviewer 실행 입력에는 연결된 확인 run 결과의 항목·판정·이유·증거 이름을 `# Landing check`로 싣는다. 연결 run 조회와 결과 해석은 재확인 checker 입력과 같은 함수를 공유하여 연결 사실의 소유권을 한 곳에 둔다. 새 packet 조립과 이어가는 대화의 round message 양쪽을 같은 실행 경계에서 처리하므로 첫 packet이 재사용되어도 결과를 잃지 않는다. 이미지는 미리 싣거나 파일 경로로 넘기지 않으며, evidence 전용 `Spec.Look`으로 연결된 run 증거 폴더에 있는 `look-<n>.png|jpg|jpeg`를 요청할 때만 읽고 이미지 규칙을 재검사한다. path·url·이미지 바이트·경로 문법은 이 역할의 look에서 거부한다. 확인 알림은 §19.2의 받은편지함에 보인다.

#### 역할·제출

checker는 착륙 뒤 앱에서 확인할 항목을 판정하는 선택 역할이다. `roles.checker` 키 생략은 꺼짐이며 명시 object·배열 항목의 provider·model·effort는 직접 적어야 하고 누락은 해당 필드 이름을 담은 설정 오류이며, object에서 선택 `service_tier` 생략은 reviewer 첫 항목을 상속하되 명시한 빈 문자열·default는 상속을 끊고 배열은 상속하지 않는다(§11.2). 콘솔에서는 `착륙 확인`으로 보이고 모델의 끄기를 선택해 해제한다. 역할·모델·창·fallback과 인증 대기는 다른 역할과 같은 경계를 사용하며 `check` stage는 checker에 연결된다.

입력의 Goal 등록본·설계·병합 commit·확인 정의에서 착륙 뒤 운영 관찰·운영자 단계·확인 방법 가운데 앱으로 볼 수 있는 항목을 고른다. 수정 Goal이면 packet의 이전 실패 항목을 다시 본다. 정의가 허용한 명령으로 실제 앱을 확인하고 직접 얻은 증거 없이 pass라고 하지 않는다. `mcp__`가 있으면 화면 상호작용이 필요한 항목은 이번 임시 serve에 그 도구를 쓰고 시각 판정의 근거는 MCP 스크린샷 또는 look 이름으로 남긴다. 다른 사이트나 사용자 계정은 조작하지 않는다. 코드를 고치거나 gate·독립 리뷰를 대신하지 않는다. 임시 환경에서 재현할 수 없는 운영 엔진 재시작·실제 운영 데이터·휴대폰·브라우저 부재 등의 항목은 manual이며, 관찰한 제품 실패와 구분한다.

계약은 `roles/checker/agent.md`를 쓰고 프로젝트 역할 대체·원문 길이 규칙은 §12.1을 따른다. 하네스는 붙이지 않고 tool 안내는 코드 상수다. read_file·list_dir는 worktree와 `{tmp}`, search는 worktree만 읽는다. write_file·edit_file·delete_file은 `{tmp}`만 쓰며 worktree 쓰기는 거부한다. run은 이번 Spec.RunAllow의 argv 접두만 허용한다. 파일·명령 실행의 권한이 별도 sandbox를 뜻하지는 않는다 (§7.3).

`submit_check{items}`가 정상 종료다. items는 0–20개이고 각 항목은 item(1–200 rune), result(pass|fail|manual), reason(1–600 rune), evidence(증거 이름 배열)다. 증거는 이번 확인에서 얻은 이름을 쓰며 경로로 대신하지 않는다. agent는 항목 형식을 검사하고 엔진이 주입한 필수 `Spec.CheckItems`가 이번 run의 증거 이름인지 검사한다. 증거 생성·보관은 엔진 소유이므로 파일 tool로 증거 경계를 우회하지 않는다. 빈 항목 목록도 정상 제출이고 형식 오류는 tool_error로 돌려주어 같은 run에서 고친다. 성공한 제출은 `Result.Check`에 남긴다. 보고의 판정·이유는 `# Language` 언어를 따르고 증거 이름·명령·원문은 번역하지 않는다.

### 12.11 Librarian과 위키

librarian은 프로젝트 지식을 `docs/wiki/`의 Markdown 페이지로 쓰는 선택 역할이다. `roles.librarian` 키 생략은 꺼짐이며 명시 object·배열 항목의 provider·model·effort는 직접 적어야 하고 누락은 해당 필드 이름을 담은 설정 오류이며, object에서 선택 `service_tier` 생략은 reviewer 첫 항목을 상속하되 명시한 빈 문자열·default는 상속을 끊고 배열은 상속하지 않는다(§11.2). 계약은 `roles/librarian/agent.md`이며 프로젝트별 대체와 원문 길이는 §12.1을 따른다. 하네스 없이 자기 계약과 코드 상수 tool 안내를 받는다. 저장소 전체를 read_file·list_dir·search로 읽고 write_file·edit_file·delete_file은 `docs/wiki/` 아래에서만 쓴다. `docs/wiki/human/`은 읽고 링크할 수 있지만 더하거나 고치거나 지우지 못한다. 소유는 머리말 값이 아니라 경로로 정하며, 명령 실행과 `{tmp}` 접근은 없다.

#### 요청·실행과 commit

마지막 Task 병합과 Goal review PASS의 done 저장 직전 `wiki_request` note를 Goal마다 한 번 남긴다. 역할이 꺼져 있어도 요청은 남기지만 과거 done Goal을 소급하지는 않는다. ancillary 실행이 허용되고 새 run을 시작할 수 있으며 `roles.librarian`이 설정됐을 때 retro·check 다음에 슬롯 밖 사서 worker 하나를 연다. main에 닿는 `Wiki-Goals` trailer만 처리 완료다. 성공 run의 `wiki_commit` note가 있고 처리 미완료 Goal이 남았으며 `wiki_dropped`가 없으면 게시 중으로 보고 새 run을 막는다. 새 run은 게시 중이 아닐 때 미처리 요청 전부를 묶되, 해당 Goal을 `wiki_goals`에 담은 failed run이 둘 이상이면 건너뛴다. interrupted는 실패에 세지 않는다.

예약 Goal·Task는 `theora-wiki/wiki`, stage `wiki`, attempt 0이다. 시작 때 처리 Goal 배열을 `wiki_goals` note에 먼저 남긴다. worker는 main head의 detached `.theora/worktrees/wiki`를 만들고 그 head에 `docs/wiki/index.md`가 없으면 구축, 있으면 갱신으로 실행한다. packet에는 모드, Goal id·제목·발행 설계 경로·Task별 병합 commit, 마지막 `Wiki-Base`부터 현재 head까지 위키 밖 변경 경로(최대 400개, 넘으면 총 개수), Goal별 교훈 쌍 원문(합계 12,000 rune), 정리 목록, 현재 목차를 담는다. 첫 위키 이력이 없으면 현재 tree의 위키 밖 파일을 안내한다. 없는 교훈 파일은 생략하지만 읽기 오류는 run 실패다. 모델·fallback·한도는 시작 snapshot을 쓰고 provider 거절은 사서 역할의 인증 대기로 기록한다.

`submit_wiki` 콜백은 base를 detached checkout한 직후 모델 실행 전에 읽은 파일 종류·원문 맵을 고정하고, 제출 때 같은 worktree를 다시 읽어 아래 검사를 수행한다. Git blob과 checkout은 줄바꿈·checkout filter 때문에 표현이 다를 수 있으므로 두 비교 입력 모두 checkout 바이트를 쓴다. 종류는 Lstat과 Git index mode를 함께 반영하여 `core.symlinks=false`의 일반 파일 checkout도 Git symlink로 판별한다. 그래서 그 파일의 수정·삭제를 거부하고 링크 대상 일반 페이지로도 세지 않는다. 금지 파일을 정규화하거나 검사에서 빼지 않아 사람 파일과 기존 `.gitignore`의 실제 변경은 그대로 거부한다. 통과한 제출만 `CommitWiki`로 빈 변경도 `Wiki <run id>` commit으로 만들고 sha를 `wiki_commit` note에 남긴 뒤 run을 성공으로 닫는다. gate와 독립 리뷰는 이 문서 commit에 적용하지 않는다. 모델은 제출까지 맡으며 commit 생성·게시 판단은 엔진 책임이다. worker 종료 시 위키 worktree를 지우고 reset은 남은 running run을 interrupted로 닫아 재요청 가능하게 한다. 성공 commit은 반환 전 만든 `refs/theora-wiki/<run id>`로 게시 대기 수명을 유지하며 그 자체는 main 처리 완료가 아니다. 정상 종료·reset은 성공 run의 ref를 지우지 않으므로 정지 중 Git GC 뒤에도 같은 원본을 `CherryPickWiki` → `publishMain`으로 직접 게시한다. main trailer로 모든 Goal의 처리가 확인되거나 명시적 버림이 기록된 뒤에만 ref를 해제한다(§9.4).

게시에는 모델을 다시 부르지 않는다. 엔진은 ancillary 실행이 허용된 tick의 설계 발행 다음에 merge 잠금 안에서 가장 최근 미완료 성공 commit을 `CherryPickWiki`로 새 main 위에 적용하고 `publishMain`으로 직접 게시한다(§9.4). 사서 역할을 꺼도 이미 만든 commit의 게시는 계속한다. 게시 재시도는 새 사서 run이나 실패 횟수를 만들지 않으며, main의 `Wiki-Goals` trailer만 처리 완료 표식이다. 충돌은 `wiki_dropped` note로 버리고 같은 Goal을 새 run 대상에 돌려놓는다. 재시작도 note와 main의 Git 이력으로 게시 중·처리 완료를 다시 계산하므로 이미 main에 들어간 요청을 재생성하지 않는다.

#### 페이지와 작성

사서는 설계의 결과·이유·하지 않기로 한 것, 코드의 폴더·패키지·주요 타입·함수 책임과 의존, 리뷰 지적과 수정 쌍을 서로 연결한다. 페이지는 현재 상태와 이유를 쓰며 옛 동작은 지우고 근거 파일 경로를 본문에 남긴다. 구축에서는 저장소 전체와 발행 설계 `docs/design/`를 훑어 첫 목차와 페이지를 만들고, 갱신에서는 대상 Goal의 설계·바뀐 코드·관련 페이지와 정리 목록을 읽어 고친다. 위키가 코드와 다르면 코드가 맞다.

사서 페이지의 머리말은 `---`, `description: <값>`, `---`의 세 줄이다. 키의 콜론과 값 사이에는 공백 또는 탭 구분자가 있어야 한다. 값은 비어 있지 않은 한 줄이며 200 rune 이하다. 일반 한 줄 텍스트, JSON 문자열 문법의 큰따옴표 값, 작은따옴표 값(내부 작은따옴표는 두 번)을 받고 따옴표를 해석한 값에도 같은 줄·길이 제한을 적용한다. 일반 값은 YAML 지시자·태그·앵커·별칭·컬렉션·주석·매핑이 아닌 plain 문자열 문법만 받는다. plain 값의 콜론은 다음 문자가 공백·탭이거나 값의 끝이면 매핑 구분자로 보아 거부한다. 구문 문자가 필요한 값은 따옴표로 감싼다. 다른 머리말 줄이나 연속 값도 받지 않아 YAML 문법을 일반 텍스트로 오해해 줄·길이 제한을 우회하지 못하게 한다. 링크는 본문의 `[[이름]]`·`[[이름|별칭]]`·`[[이름#절]]`만 쓴다. 이름은 확장자 없는 파일 이름이며 `# | [ ] ^ \`와 줄바꿈을 쓰지 않는다. 사서 이름은 하위 폴더와 관계없이 사람 페이지를 포함한 위키 전체에서 대소문자를 무시하고 하나여야 한다. 목차는 이름이 아니라 정확한 `docs/wiki/index.md` 경로로 식별하고 이름 유일성에서 제외하며 사서는 `[[index]]`로 링크하지 않는다. 따라서 사람의 `human/index.md`는 구축과 목차 갱신을 막지 않는다. 목차도 description을 두고 고칠 때 12,000 rune 이하로 유지한다. 커지면 분야별 hub를 만들고 목차에서 hub로 잇는다. 경로·확장자 링크, 블록 참조와 embed는 이 규약에 넣지 않으며 그래프는 Obsidian이 그린다.

#### 제출 검사와 정리 목록

정상 종료는 `submit_wiki(summary)`다. 비어 있지 않은 요약과 필수 `Spec.CheckWiki` 콜백을 검증하고 콜백이 수용한 경우에만 종료한다. 거절은 이유를 tool_error로 돌려주므로 같은 run에서 고쳐 다시 낸다. 콜백이 없으면 제출을 수용하지 않는다. 이 종료는 위키 변경의 제출이며 commit·게시 성공을 뜻하지 않는다.

`core/agent`의 `ValidateWiki(before, after)`는 경로별 `WikiFile{Kind, Content string}` 맵을 받아 부작용 없이 변경을 검사한다. 파일 종류와 원문을 비교해 더하거나 고치거나 지운 경로만 검사하며, 그대로인 사람 파일은 형식이 나쁘거나 사람끼리 이름이 겹쳐도 거부하지 않는다. 규칙은 다음과 같다.

- 변경 경로는 `docs/wiki/` 아래의 일반 `.md` 파일이고 `human/` 밖이어야 한다. symlink·다른 종류·다른 확장자는 거부하며 `.gitignore`의 새 생성만 `.obsidian/` 한 줄일 때 예외다. 기존 `.gitignore`는 바꾸거나 지우지 못한다.
- 더하거나 고친 페이지는 description을 지키고, 목차 외 페이지는 이름 규칙과 변경 뒤 tree에서의 유일성을 지킨다. 사서 새 이름이 사람 이름과 겹치는 것도 거부한다.
- 더하거나 고친 페이지의 링크는 변경 뒤 tree의 페이지 이름을 가리켜야 한다. 지운 이름을 변경 뒤 사서 페이지가 계속 링크하면 거부한다.
- 변경 뒤 tree에 목차가 있어야 하며, 목차가 바뀌면 12,000 rune 이하여야 한다.

`WikiIssues(tree)`는 같은 이름·링크 해석으로 위키 전체를 읽어 사서 페이지의 중복 이름(사람 페이지와 겹침 포함)과 끊긴 링크를 정리 목록으로 돌려준다. 변경 검사와 달리 기존 tree 전체의 품질 어긋남을 찾지만 사람 페이지 자체의 형식을 강제하지 않는다. 사서는 자기 페이지의 이름과 링크만 고쳐 정리하며 사람 파일을 수정해 통과시키지 않는다. 이 순수 검사와 역할·도구 설정은 run 스케줄·commit 생성·게시와 분리되어 있고 그 작업을 직접 수행하지 않는다.
