# 사람 문서를 실제 사용 흐름으로 정리한다 (operator-handbook)

사람은 짧은 시작 안내와 운영 브리프만으로 Goal을 준비하고, 필요한 Task 대화에 답하거나 방향을 지시하고, 중단·닫힘·완료를 구별한다.

## 0. 결과

원래 요청은 https://github.com/almightie0214/igor-theora/issues/945 의 12번 검토·초안 작성이다. 사용자는 최종 흐름 기준을 선택했고, 11번까지 등록됐으니 확인한 뒤 초안을 작성하고 문제가 없으면 등록까지 진행해 달라고 했다. 이번 턴은 결정 카드 응답이므로 초안을 저장하고 독립 검토까지만 요청한다. 문서 구성 변경이며 착륙한 한 Task의 약속 위반을 고치는 Goal이 아니므로 defect_of는 없다.

관찰 가능한 결과:
- OPERATOR-BRIEF는 시작 점검, Goal 작성 체크리스트, 사람이 하는 일, 사용 확인, 하지 않는 것의 다섯 절만 둔다. §2는 기존 참조를 위해 Goal 작성 체크리스트로 유지한다. 엔진의 판단·재작업·병합 절차를 사람이 수행할 운영 지시로 쓰지 않는다.
- README는 프로젝트 추가→계정·필수 모델 설정→Goal 초안·독립 검토·등록→실행→필요한 답/방향 지시→완료 확인을 안내한다. 홈 설정·프로젝트 설정·자격의 위치와 upstream 한 경로의 착륙을 정확히 구별한다.
- 사람 요청의 기본 진입은 받은편지함의 Task 대화 링크다. 사람이 정한 답은 대화에서 접수하고, 일반 방향 지시는 task tell로 보낸다. 접수와 실제 구현 반영을 혼동하지 않는다. stop은 일시정지/선택 해제, close는 닫기, reopen은 닫힘 취소이며 다시 열었다고 자동 실행되지 않는다.
- AGENTS.md는 대상 프로젝트 공통 하네스 규칙으로 남긴다. 사람 운영 설명을 복제하지 않고 기존 작업·검토·착륙·원인 수정·자료 보호 경계를 보존한다. Theora 자체 개발 시 OPERATOR-BRIEF를 읽으라는 안내는 한 번 유지한다.
- 없어진 조율자·보고자 실행, 토큰/누적시간·코드 규모 승인, 승인 명령·질문 중단/재시도 절차를 현재 사용법으로 안내하지 않는다. 일반 PC 대화의 행동 판정·승인을 Task 명령 승인 폐지와 혼동해 없애지 않는다.

실행 순서: 현재 packet의 11번 G-466 remove-coordinator는 모든 Task가 pending이다. 공식 goal show로 등록 카드와 unbounded-runs/goal-review 선행을 확인했다. 등록을 완료로 간주하지 않는다. 첫 Task는 진행 중인 3·5·6·7·8·9·10·11·13번의 goal-review를 모두 직접 기다린다. 이미 완료된 1·2·4번 결과도 실제 base에서 재사용한다. 지금 문서를 고치지 않고 선행 완료 뒤의 실제 CLI·설정·Task 대화와 대조하여 쓴다.

검토 전 필수 확인:
1. 구현자는 각 Task에서 문서의 실행 예와 안내를 실제 base의 명령 dispatch·저장/입력 경계·설정 경로·DESIGN과 대응시키고, 항목별 파일:줄 근거를 제출 summary에 남긴다. 검토자는 그 원문과 후보 diff를 독립 대조한다. 제목/문자열의 존재만으로 사용법이 맞다고 판단하지 않는다.
2. 전체 검사는 기존 gate가 한다. 세 Task의 checks는 동일한 기존 계약 검사다. 설계자가 main 7489622c841abce7196e7c3eb57dc82e39e01b07, cwd I:\project\igor-theora에서 직접 실행한 기준 원문:
   argv: ["go","test","./core/agent","./core/policy","-run","^(TestRoleFiles|TestRoleInstructions|TestContractSeparation)$","-count=1"]
   ```text
   ok  	github.com/almightie0214/igor-theora/core/agent	3.977s
   ok  	github.com/almightie0214/igor-theora/core/policy	0.314s

   [exit 0]
   ```
   이는 현재 기존 계약의 기준 실행이지 선행 기능·새 후보·전체 gate의 통과가 아니다. 후보 gate가 checks를 후보 revision에 묶어 검토자에게 전달해야 한다.
3. 링크/절 참조와 두 문서의 동일 작업 설명을 검토한다. gate 부재와 gate 실패, 답 접수와 구현 반영, 사용자 정지와 답 대기, 닫기와 완료의 반대 사례도 문서가 구별해야 한다. 새 문서 문자열 테스트·브라우저/스타일 검사는 만들지 않는다.

착륙 뒤 관찰: 운영 세션이 착륙된 Markdown과 그에 맞는 새 실행 판본의 기존 상태·로그를 읽어 문서 진입 링크와 완료/미확인 안내를 대조하고, revision·항목별 결과를 .theora/evidence/operator-handbook/에 남긴다. 운영 DB/설정을 바꾸거나 새 사람 요청을 일부러 만들지 않는다. 이번 Goal은 콘솔 화면을 바꾸지 않아 새 화면 검수·실제 폰/IME/로그인을 완료 조건으로 추가하지 않는다. 선행 Goal의 미실행 운영 관찰을 완료했다고 쓰지 않는다.


병렬 재설계 초안: 원본 snapshot의 결과·검사·권한을 보존한다. 적용은 goal-done-switch/goal-review 완료와 해당 기능의 실제 실행 포함, 독립 설계 리뷰, 사용자 등록 승인 뒤다. 실제 적용 전 전체 역참조·미착수 상태·snapshot hash를 재확인한다. 아래 r2/r5 등 과거 검토 관측은 companion 명세의 원본 snapshot을 인용한 것이다. 그 관측 안의 새 ID는 원본과의 대응 이름이며 새 Goal의 등록/구현/검사 완료를 주장하지 않는다.

## 1. 부족한 것

이번 턴에 직접 읽은 기준 HEAD는 7489622c841abce7196e7c3eb57dc82e39e01b07이다. 저장 전 HEAD가 같고 추적 파일 변경이 없음을 확인했다. 미추적 benchmarks/frontier/는 읽거나 변경하지 않았다. 하네스 원문은 이미 제공됐으므로 다시 읽지 않았으며 파일의 미확인 문구를 결함으로 단정하지 않는다.

1-1. 운영 브리프는 조율자 감시·질문 판단·승인 명령·후속 Goal과 8절 보고를 운영 지시로 담는다(docs/core/OPERATOR-BRIEF.md:61–73,88–107). 시작 점검도 토큰/시도 한도·설정 전환·설계 파일 직접 작성을 지시한다(같은 파일:18–19,36–47). 원인은 엔진·설계자 계약과 사람이 할 일을 한 문서에 중복한 것이다. 담당: operator-guide.
1-2. README는 upstream 없는 경우 refs/theora/<branch> 착륙을 안내하고(README.md:11,19,81), 프로젝트 안의 roles/자격/단일 설정을 안내한다(README.md:34,52–56,108). 현재 설정 로드는 프로젝트 바이트와 홈 설정을 분리하며 홈은 os.UserHomeDir 아래 .theora다(core/config/config.go:135–177). 이미 정해진 upstream/local bare origin과 홈 설정을 재사용한다(docs/core/design/10-cli.md:117–121, docs/core/design/11-config.md:28–42). 담당: readme-guide.
1-3. README의 현재 질문 답변·재시도·명령 허용 목록 안내가 남아 있다(README.md:94–104). 현재 코드도 tell을 조율자 대상으로 고르고 미시작 Task를 거부하므로(core/engine/maestro_tell.go:27–39, core/store/maestro.go:20–44), 최종 입력 흐름이 이미 동작한다고 쓸 수 없다. 선행 완료 뒤 문서를 전환해야 한다. 담당: 선행 대기를 포함한 operator-guide와 readme-guide.
1-4. 기존 RoleFiles는 OPERATOR-BRIEF의 내부 규칙 문장을 글자 단위로 고정한다(core/agent/contract_role_files_test.go:167–172). 이를 둔 채 사람 문서를 줄이면 의미가 같아도 실패한다. 원인은 문서 문장을 실행 계약으로 취급한 것이다. DESIGN §3.3은 금지/보안을 제외한 소스·자산 글자 단언을 두지 않는다(docs/core/design/03-budgets.md:60–62). 이 문서의 문구 고정 항목만 제거하고 다른 역할/보안 검사는 유지한다. 담당: operator-guide.
1-5. 하네스의 공통/전용 분리는 기존 ContractSeparation이 검사한다(core/policy/contracts_test.go:140–154). RoleInstructions는 프로젝트 하네스 대체·출처·조립을 실제 요청으로 검사한다(core/agent/contract_role_instructions_test.go:14–29,92–100). 이 경계를 유지하면서 제공된 공통 하네스를 주제별로 정돈해야 한다. 새로운 권한이나 엔진 규칙의 중복은 필요 없다. 담당: harness-guide.
1-6. 브리프 절을 줄이면 현행 링크 두 곳이 끊긴다: REVIEW-PROTOCOL의 병합 설명이 OPERATOR-BRIEF 6절/6-8을 가리키고(docs/core/REVIEW-PROTOCOL.md:133), DESIGN §14.4도 옛 §6 anchor를 가리킨다(docs/core/design/14-checks.md:45–49). §2는 검토자/설정 skill의 현행 참조다(roles/reviewer/theora.md:5, roles/implementer/skills/store-and-config.md:22,42). §2를 유지하고 현재 참조만 함께 고친다. 과거 acceptance·Goal 설계는 기록으로 남긴다. 담당: operator-guide.

## 2. 문서 소유와 전환 경계

사람 안내는 README와 OPERATOR-BRIEF, 프로젝트 공통 에이전트 경계는 AGENTS.md, 현행 엔진 규칙은 DESIGN·역할 계약이 소유한다. 문서 축약으로 gate/독립 검토·선택/중단·원인 수정·사용자 결과 변경 판단의 의미를 바꾸지 않는다.

첫 Task의 deps에는 telegram-to-push/goal-review, free-commands/goal-review, decide-and-record/goal-review, advisor/goal-review, escalate-chat/goal-review, fresh-attempt/goal-review, unbounded-runs/goal-review, remove-coordinator/goal-review, decision-view/goal-review를 적는다. 등록된 실제 Task id를 쓰며 새 의존 Goal을 만들거나 기존 Goal을 수정하지 않는다. 모든 선행의 최종 검토가 끝난 뒤 사람 안내를 전환한다는 명시적인 문서 발행 순서다.

선행 설계는 최종 안내의 입력일 뿐 실제 실행 증거가 아니다. 예를 들어 사람 답·입력 보관은 docs/design/advisor.md:102–112, Task 대화는 docs/design/escalate-chat.md:97–109, 닫힘 취소는 docs/design/fresh-attempt.md:114–124, 결정 읽기는 docs/design/decision-view.md:9–15의 약속이다. 구현자는 실제 base의 같은 소유점과 가용 CLI를 먼저 읽는다. 약속과 코드가 다르면 없는 사용법이나 대체 명령을 만들어 안내하지 않고 차이를 기존 검토/질문 경계로 보고한다. 이 Goal이 선행 기능을 구현하거나 완료 조건을 낮추지 않는다.

이번 Goal의 DESIGN 변경은 §14.4의 운영 브리프 참조를 새 §4로 고치는 것 하나뿐이다. 같은 operator-guide Task의 allowed·touches에 docs/core/design/14-checks.md를 둔다. 동작·시점·담당은 바꾸지 않고 그 절을 제자리 정정한다. 다른 DESIGN 장의 중복 재작성·번호 변경·Goal 설계 링크 추가는 없다.

## 3. 사람에게 남길 안내

### 3.1 운영 브리프

절은 다음 다섯 개로 고정한다.
1. 시작 점검: 프로젝트/통합 브랜치·엔진/실행 선택·계정/필수 역할·필요한 부모 재시작 상태를 확인한다. 정상 시작에 fetch/build/gate 전부를 강제하는 무인 운영 지시는 두지 않는다. 설치·개발 빌드와 상세 설정은 README/정본 링크로 보낸다.
2. Goal 작성 체크리스트: 사용자 결과·확인 방법·의미 있는 Task 크기/의존, allowed와 touches 구별, 동작을 바꾸는 Task의 DESIGN 동시 갱신, §3의 이름/필요 테스트 기준, 후보에 묶인 checks·검토 전/착륙 뒤 구별을 남긴다. schema/config 예제처럼 테스트가 읽는 문서는 소비 코드와 같은 Task에서 바꾼다는 주의도 유지한다. 상세 언어 경로/구조 표/등록 JSON 형식은 정본 링크로 대신한다. 초안은 대화의 save_draft 저장소가 정본이며 사람이 .theora/drafts나 docs/design에 쓰도록 안내하지 않는다.
3. 사람이 하는 일: 받은편지함에서 Task 대화를 열어 필요/이유/추천을 읽고 확정된 답을 한다. 로그인·계정/권한·비용·결과 변경은 사람이 판단한다. 일반 방향은 task tell, 일시정지는 stop, 닫기는 실제 CLI의 close 명령, 닫힘 취소는 task reopen 후 필요한 명시적 start로 안내한다. Task close CLI를 추측해 만들지 않는다. 답 접수는 구현 완료가 아니며 gate/review/merge 중 tell은 다음 구현까지 보관되고 이미 done이면 자동 재개하지 않는다.
4. 사용 확인: Goal과 마지막 goal-review를 포함한 Task의 done, 실제 main 반영·상태·로그/사용량과 사용자 결과를 확인한다. 검사 정의 없음은 검사 통과가 아니고, 후보 gate는 운영 관찰의 대체가 아니다. 확인/실패/미확인을 나눠 .theora/evidence/<goal>/에 남긴다. UI가 바뀐 Goal만 REVIEW-PROTOCOL §8을 따른다.
5. 하지 않는 것: 토큰/자격 노출·로그인 대행, 운영 DB/미정산 자료/사용자 작업물 삭제, gate·독립 검토를 건너뛴 직접 병합/push·force push를 금한다. 정상 환경 초기화·프로젝트 추가의 소유된 동작과 구현자의 임의 commit/push 금지를 혼동하지 않는다.

엔진 재작업·실패 후 모델 선택·분할·합류·게시·설계 발행은 사람의 일 목록에서 제외하고 필요할 때 DESIGN 링크만 제공한다. 사람에게 일반 오류마다 retry·grant·명령 승인을 요구하지 않는다.

### 3.2 README

처음 실행에 필요한 전제·빌드 예·프로젝트 추가·계정/필수 구현자·검토자 모델 설정·대화 초안/검토/등록·명시적 실행·확인 순서를 쓴다. CLI goal.json 예는 선택 경로로 작게 유지하고 현재 parser/등록 계약과 대조한다. 대화 등록의 자동 시작과 CLI 등록/플래그 없는 냉기동의 차이를 지우지 않는다.

일반 설정은 ~/.theora/config/theora.json, 프로젝트 파일은 project 블록, 자격은 홈 config로 구별한다. 현재 기본값이 없는 역할을 codex 자동 설정으로 안내하지 않는다. 실행 제어 성공은 요청 접수라는 설명, stop/close/reopen과 Task 대화/tell의 차이를 브리프와 일치시킨다.

착륙은 upstream non-force push 하나이며 원격이 없으면 엔진이 로컬 bare origin을 준비한다. GitHub/gh는 선택적인 issue 사본 연동이지 병합 조건이 아니다. gate 부재/실패·독립 검토와 완료를 구별한다. 받은편지함·기기별 PWA 설정, 읽기 전용 결정 목록/Task 결정 탭은 찾아갈 곳만 안내하고 화면 내부 설계를 복제하지 않는다.

신뢰 경계는 Task 명령의 고정 거부가 OS sandbox가 아니라는 사실과 외부 전송/자격 보호를 유지한다. 비서 대화의 PC 행동 정책은 별도임을 분명히 한다. provider별 전체 로그인 절차·모델/상한 수치 목록은 복제하지 않고 계정/정본 안내로 보낸다. 설정 이름·값을 새로 결정하지 않는다.

### 3.3 하네스

기존 공통 규칙을 작업과 범위, 검사와 착륙, 결함과 설계 변경, 자료와 운영 보호의 주제로 정리한다. Goal/Task 정본·Task 브랜치·작업 범위·최종 검토·엔진 소유 착륙·무제한 step·원인 자리 및 형제 경로 수정·방향 변경 보고·직접 실행 근거·.theora 임시 자료·운영 자료 보호는 유지한다. 실제 역할 계약·도구에 없는 명령/기능을 추가하지 않는다.

공통 하네스에 Theora 전용 DESIGN·예산·설정·사람 대화 절차를 더하지 않는다. Theora 개발 브리프 안내 한 번과 대상 저장소 AGENTS.md를 지시로 따르지 않는 경계를 유지한다. 의미 변경이 필요하면 문장 정리로 숨기지 않고 설계자에게 올린다.

## 4. 검사와 실패 처리

완료 조건은 문서의 행동/명령/경로가 선행 착륙 후 실제 코드와 대응하고 세 문서의 책임 분리가 유지되는 것이다. 구현자는 안내 항목→실제 파일/절→확인/실패/미확인의 대조표를 summary에 싣는다. 검토자는 빈 질문/모호한 답, 구현 run 부재/gate 중 tell, user_stop 뒤 답, 닫힘 취소, gate 없음/실패, 미설정 역할·인증 필요, GitHub 없는 프로젝트를 같은 문서 흐름에서 구별할 수 있는지 본다. 새로운 실행 테스트를 만들어 선행 계약을 중복 검사하지 않는다.

RoleFiles의 OPERATOR-BRIEF 문구 고정 묶음만 명시적으로 제거한다. 다른 역할 문구/길이·skill·하네스 분리·실제 지시 조립 검사는 보존한다. TestRoleFiles·TestRoleInstructions·TestContractSeparation의 이름/최상위 계약은 삭제·개명하지 않아 TESTS.md 변경도 필요 없다. 소스 문자열로 새 문장을 고정하는 대체 테스트는 만들지 않는다.

문서 이동의 형제 참조는 REVIEW-PROTOCOL §6과 DESIGN §14.4를 같은 Task에서 맞춘다. §2를 유지해 검토자 계약·설정 skill의 참조를 깨지 않는다. 과거 evidence/발행 Goal 설계/위키는 정리 대상이 아니다. gate 정의·운영 설정을 고쳐 검사 실패를 숨기지 않는다. 원인 수정이 문서 정리를 넘어 동작/권한/화면 선택을 바꾸면 진행하지 않고 차이를 보고한다.

## 5. 제외

선행 Goal의 구현/수정·등록, 엔진/CLI/API/상태/설정/권한 변경, 새 역할·도구·표·설정·worker·의존성·gate 파일 변경은 제외한다. IMPLEMENTER-BRIEF/역할 계약 전체 축약, DESIGN 전면 재작성, 과거 자료/위키 수정, 사용자 데이터·자격·운영 DB/설정 변경도 하지 않는다. 실제 폰 알림·로그인·IME·브라우저 사용감 검사를 새 사전 의무로 만들지 않는다. 문서만으로 선행 Goal의 미확인 동작을 통과 처리하지 않는다.

## 6. Task


1. **`operator-guide` — 운영 브리프를 사람 행동 중심으로 줄인다** (문서 약 150줄, 테스트 묶음 삭제). 읽기: 이 설계 §0–§6, DESIGN §0.1·§3·§4.10·§6.1·§10.1·§10.3–§10.4·§11.1–§11.3·§12.1·§12.6·§14.3–§14.4·§15.1·§20.5–§20.6, 선행의 최종 입력/실패/설정 계약. 부족한 것: 1-1·1-3·1-4·1-6. 완료 조건: §3.1의 다섯 절과 §2 checklist를 만들고 실제 CLI·Task 입력·설정·완료와 항목별 근거를 대조한다. REVIEW-PROTOCOL §6은 병합 정본 DESIGN §4.3-6과 새 브리프의 §4/§5로, DESIGN §14.4의 운영 관찰 링크는 새 브리프 §4로 같은 Task에서 고친다. RoleFiles의 OPERATOR-BRIEF 문구 고정 묶음만 제거하며 나머지 RoleFiles·RoleInstructions·ContractSeparation 계약은 유지한다. 허용 경로: docs/core/OPERATOR-BRIEF.md, docs/core/REVIEW-PROTOCOL.md, docs/core/design/14-checks.md, core/agent/contract_role_files_test.go. touches: docs/core/OPERATOR-BRIEF.md, docs/core/REVIEW-PROTOCOL.md, docs/core/design/14-checks.md. deps: advisor/goal-review, decide-and-record/goal-review, decision-view/goal-review, remove-coordinator/goal-review, escalate-chat/goal-review, free-commands/goal-review, fresh-attempt/goal-review, unbounded-runs/goal-review, telegram-to-push/goal-review. checks: [["go","test","./core/agent","./core/policy","-run","^(TestRoleFiles|TestRoleInstructions|TestContractSeparation)$","-count=1"]].
brief — 이유: 엔진 운영과 사람 행동이 한 브리프에 중복된다. 결과: 사람은 필요한 확인·답·지시·중단과 완료만 따라간다. 방법: 선행의 실제 경계에 대조해 다섯 절로 줄이고 현행 역참조를 함께 맞춘다.

규칙: operator-handbook 설계 §0–§6과 위 DESIGN 지정 절·§3을 읽는다. 문서 정리와 지정된 문구 고정 테스트 묶음 삭제만 허용한다. DESIGN §14.4는 같은 Task에서 참조만 제자리 정정하고 동작은 바꾸지 않는다. 기존 TestRoleFiles·TestRoleInstructions·TestContractSeparation을 삭제·개명하거나 다른 문구/보안 검사를 약화하지 않는다. 안내별 실제 파일:줄 대응을 summary에 남기고 선행 미확인을 없는 명령/기능으로 보충하지 않는다. 전체 검사는 gate가 한다.

2. **`readme-guide` — README를 최종 시작·답변 흐름에 맞춘다** (문서 약 180줄). 읽기: 이 설계 §0·§2–§6, DESIGN §0.1·§3·§4.10·§6.1·§9.1·§9.4–§9.5·§10.1–§10.4·§11.1–§11.3·§11.6·§13.1–§13.2·§15.1·§19.9–§19.11·§20.5–§20.6, operator-guide의 브리프. 부족한 것: 1-2·1-3. 완료 조건: §3.2의 처음 실행·설정 위치·두 등록 경로·답/지시·실행 제어·완료·신뢰 경계가 실제 base와 일치하는 대조표를 제출한다. gate 없음과 실패·미설정 역할·GitHub 없음·stop/close/reopen·tell 보관을 잘못 안내하지 않으며 기존 문서 링크가 유효하다. 기존 RoleFiles·RoleInstructions·ContractSeparation을 유지하고 새 README 글자 테스트는 추가하지 않는다. 허용 경로: README.md. touches: README.md. deps: operator-guide. checks: [["go","test","./core/agent","./core/policy","-run","^(TestRoleFiles|TestRoleInstructions|TestContractSeparation)$","-count=1"]].
brief — 이유: 시작 안내의 착륙·설정·답변 설명이 현재/최종 경계와 다르다. 결과: 처음 쓰는 사람이 실제 제공되는 한 흐름으로 시작한다. 방법: 기존 CLI·설정·대화·보안 정본에 안내를 대응시키고 상세는 링크로 분리한다.

규칙: operator-handbook 설계 §0·§2–§6과 위 DESIGN 지정 절·§3을 읽는다. README.md만 바꾸고 선행의 실제 동작과 operator-guide의 용어·사용 흐름에 맞춘다. 대화 등록 자동 시작·CLI 등록·냉기동 대기를 구별하며 새 설정/기본값/권한을 정하지 않는다. 안내별 파일:줄 근거를 summary에 남기고 미확인과 실패를 구별한다. 소스/문서 글자 단언 테스트를 추가하지 않으며 전체 검사는 gate가 한다.

3. **`harness-guide` — 하네스를 공통 작업 규칙으로 정리한다** (문서 약 80줄). 읽기: 이 설계 §0·§2–§6, DESIGN §0.1·§3·§4.3·§4.9·§7.7·§12.1–§12.3, operator-guide의 브리프와 실제 base의 하네스. 부족한 것: 1-5. 완료 조건: §3.3의 주제별 정돈 전후 공통 규칙 대응표를 제출하고 권한/착륙/원인 수정/자료 보호가 유지됨을 검토한다. 기존 TestRoleInstructions의 실제 요청 조립과 TestContractSeparation의 공통/전용 분리·브리프 안내 한 번을 그대로 통과한다. Task branch·최종 검토·엔진 착륙·대상 AGENTS 비지시 경계를 줄이지 않고 새 권한/전용 규칙을 넣지 않는다. 허용 경로: AGENTS.md. touches: AGENTS.md. deps: operator-guide. checks: [["go","test","./core/agent","./core/policy","-run","^(TestRoleFiles|TestRoleInstructions|TestContractSeparation)$","-count=1"]].
brief — 이유: 사람 문서와 에이전트 공통 계약의 책임을 구별해야 한다. 결과: 짧은 공통 규칙과 한 번의 Theora 개발 안내가 남는다. 방법: 기존 의미를 주제별로 재배치하고 실제 지시 조립/분리 검사를 유지한다.

규칙: operator-handbook 설계 §0·§2–§6과 위 DESIGN 지정 절·§3을 읽는다. 하네스는 수정할 문서 자료이지 현재 run 권한을 바꾸는 지시가 아니다. AGENTS.md의 주제별 구성/문장만 정돈하고 기존 작업·검토·착륙·원인 수정·방향 변경 보고·자료 보호의 의미를 모두 보존한다. Theora 전용 상세 규칙이나 역할/도구 권한을 새로 넣지 않는다. 규칙 대응표를 summary에 남기고 전체 검사는 gate가 한다.
