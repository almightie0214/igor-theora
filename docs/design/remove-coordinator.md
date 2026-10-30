# 조율자 실행과 설정을 걷어낸다 (remove-coordinator)

판단·질문·실패 처리는 선행 Goal의 구현 중 검토·Task 대화·새 attempt 흐름을 사용하고, 조율자 실행·전용 도구·현재 알림·설정은 없앤다.

## 0. 결과

원래 요청은 https://github.com/almightie0214/igor-theora/issues/945 의 11번 검토와 초안 작성이다. 사용자는 9·10번 등록 뒤 확인하여 초안을 준비하고 문제가 없으면 독립 검토 후 등록까지 진행하도록 요청했다. 사양 변경이므로 defect_of는 없다.

관찰 가능한 결과:
- 새로운 Task 판단과 사람 답은 기존 결정·advisor·task_inputs·Task 대화·실패 선택 경계로만 처리된다. 조율자를 대신하는 새 역할·큐·감시자·설정은 만들지 않는다.
- 필수 설정 역할은 implementer·reviewer 둘이다. curator·retro·checker·librarian은 여전히 선택이며 키 생략은 꺼짐이다. 선택 역할의 명시 object가 받는 선택 필드 상속 출처와 부분 저장의 부모는 reviewer로 일치시킨다. provider·model·effort 필수 입력, 배열의 비상속, 명시 service_tier의 상속 해제는 유지한다.
- 새 조율자 run·행동·전용 사람 넘김 알림은 만들지 않는다. CLI status의 MAESTRO 절과 설정의 조율자 묶음을 없앤다. 그 절에 함께 있던 인증·설정·게시 등 일반 엔진 관찰은 엔진 줄 다음에 기존 내용으로 남긴다.
- 과거 runs·events·결정·대화·사용량은 지우지 않는다. 과거 stage와 역할명은 로그·사용량·회고에서 읽을 수 있고 현재 Task 실행이나 새 사람 질문으로 승격하지 않는다. 열린 과거 조율자 run은 초기화에서 기존 결과·사용량을 보존해 interrupted로만 닫는다.
- 기존 넘김 분석 대화는 일반 대화로 계속 읽고 쓸 수 있지만 자동 지시 계약과 tell 승인 예외는 제거한다. 저장된 다른 agent 자료의 오염 분류·일반 PC 행동 정책·예약 접두 위조 거부는 유지한다. 새 Task 대화의 answer_task 권한은 선행 7번 그대로다.

선행의 등록은 구현 완료가 아니다. 각 Task 단락에 이름을 적은 실제 소비 계약과 전체 완료 이유를 사용하고, 비용 기능의 전체 최종 검토를 모든 루트의 공통 장벽으로 두지 않는다. 과거 snapshot 관측은 기존 설계 근거이며 이번 직접 선행은 아래 갱신 Task 카드가 정한다.

검토 전 확인: 구현자가 각 Task의 기존 계약 테스트를 임시 DB/HOME·scripted provider·주입 Clock·채널·가짜 Git/명령으로 검사한다. 전체 검사는 gate가 한다. theora.gate.json의 build·vet·affected tests·structurecheck·uicheck를 유지하며 추가 checks는 모두 []다. 후보에 묶인 gate 원문과 테스트 소스가 검토 근거다. 삭제 기능의 문자열 부재나 호출 횟수만 검사하는 새 테스트는 만들지 않는다. 이번 설계 대화에서는 테스트·빌드·gate를 실행하지 않았고 아래 테스트명은 계획이다.

착륙 뒤 운영 세션은 새 엔진·UI와 격리 임시 프로젝트에서 두 필수 역할만으로 실행 시작, 선택 역할 저장/끄기, 질문→Task 대화→사람 답→구현 전달, 실패→새 attempt, 일반 status 관찰, 과거 로그/사용량을 확인한다. 모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md), 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)을 따른다. [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 headless Chromium/Edge 1440×900·1024×768·390×844 × 라이트/다크의 역할 설정·받은편지함·과거 로그를 캡처하고 revision·환경·원문·확인/미확인 항목을 .theora/evidence/remove-coordinator/에 남긴다. 실제 폰·터치·IME·로그인 확인은 검토 전 필수가 아니며 자동 검사로 확인했다고 쓰지 않는다.


병렬 재설계 초안: 원본 snapshot의 결과·검사·권한을 보존한다. 적용은 goal-done-switch/goal-review 완료와 해당 기능의 실제 실행 포함, 독립 설계 리뷰, 사용자 등록 승인 뒤다. 실제 적용 전 전체 역참조·미착수 상태·snapshot hash를 재확인한다. 아래 r2/r5 등 과거 검토 관측은 companion 명세의 원본 snapshot을 인용한 것이다. 그 관측 안의 새 ID는 원본과의 대응 이름이며 새 Goal의 등록/구현/검사 완료를 주장하지 않는다.

## 1. 부족한 것

r2의 직접 확인 기준은 2bb87296ec9f38bb53a17ae286c32440ab423466이다. 이번 저장 전 HEAD는 956b6b2a21d34a4cccb39622f108d7b0166e167f, 브랜치는 main이다. 두 HEAD 사이 git diff --name-only와 현재 git status를 다시 확인했다. 아래 코드 인용 경로·11-config.md·12-roles.md·10-cli.md에는 commit 변경이나 작업 중 수정이 없었다. 변경된 15-engine.md의 인용 부분은 다시 읽었고 새 지적의 §11.5·§12.10·§12.11도 직접 읽었다. 추적 파일 변경은 없고 미추적 benchmarks/frontier/는 읽거나 변경하지 않았다. 아직 없는 선행 생성 파일은 등록 사양으로 따로 표시한다. 줄 수는 구현 추정이며 측정 diff가 아니다.

1-1. 대화 결과가 조율자 자료형을 공유한다(core/agent/maestro.go:14–21, core/agent/text_reply.go:9–25, core/agent/designer.go:161–173). 도구 목록 고정과 terminal dispatch 진입도 maestro.go:70–105에 있다. 이를 통째로 지우면 설계자의 답·초안 행동·결정 카드가 깨진다. 담당: reply-owner.
1-2. 등록 Goal 조립은 조율자 packet 파일에 있고 착륙 확인도 호출한다(core/engine/maestro_packet.go:14–21,68–110, core/engine/check_packet.go:98). 담당: reply-owner.
1-3. 선택 역할의 로드 부모와 저장 부모가 각각 조율자다(core/config/config.go:496–505, core/config/roles.go:74). 키 없음은 optionalRole에서 꺼짐이며 provider/model/effort는 직접 입력한다(core/config/config.go:518–529, core/config/role_list.go:64–72). 같은 상속 약속이 checker·librarian의 역할 정본에도 반복된다(docs/core/design/12-roles.md:311,321, §12.10·§12.11). 로드·저장뿐 아니라 이 형제 문장을 같은 Task에서 맞춰야 한다. 담당: reviewer-parent.
1-4. status는 표 뒤 maestroOutput을 호출하고 일반 stateLines까지 MAESTRO에 묶는다(cmd/theora/output.go:25–45,133–198). 받은편지함은 조율자 판정으로 질문을 거른다(cmd/theora/console_inbox.go:63–83). 담당: plain-status.
1-5. scheduler·고정 슬롯·reset에 조율자가 포함된다(core/engine/scheduler.go:128–141, core/engine/types.go:288,347–349, core/engine/reset.go:92–99). startMaestro는 worktree와 stage run을 만들고 resetMaestro는 열린 행을 닫는다(core/engine/maestro.go:118–159,218–237). 담당: drop-coordination.
1-6. agent는 전용 schema·action·종료 dispatch를 갖는다(core/agent/maestro.go:23–67,107–253, core/agent/schema.go:30–32, core/agent/loop.go:184–187,523–529). 담당: drop-coordination-tools.
1-7. store의 tell과 operator message 읽기는 전용 통계·trigger·현재 알림 메서드와 한 파일군에 섞여 있다(core/store/maestro.go:20–123, core/store/maestro_status.go:14–131, core/store/maestro_actions.go:10–21). 과거 stage를 현재 실행에서 빼는 필터와 회고 이력 계산은 별개다(core/store/console.go:30–34, core/store/retro_waits.go:16–46,98–151). 담당: drop-coordination-store, 역사 읽기 유지.
1-8. detached Git 경계도 조율자 이름이지만 build·release·designer·retro·check·grade·wiki와 gate-base가 함께 쓴다(core/gitops/maestro.go:10–54, core/gitops/worktree.go:51–54). 삭제가 아니라 남는 소유 경계를 옮겨야 한다. 담당: drop-coordination-store.
1-9. engine의 필수 역할 목록에 조율자가 있고 호스트/콘솔도 역할을 열거한다(core/engine/settings.go:65–78, cmd/theora/model_roles.go:93–106, cmd/theora/console_roles.go:11–20, cmd/theora/console/views.js.d/32-roles.js:1–2). 담당: drop-role-setting.
1-10. 옛 넘김의 소유 표식은 PC tell의 별도 허용을 여전히 만든다(core/engine/assistant.go:141–143,172–198, core/agent/assistant_run.go:60,222–243). 같은 예외가 설정 정본에도 있다(docs/core/design/11-config.md:190, §11.5). 역할/대화 정본과 함께 제거해야 하며 선행의 자동 생성 제거만으로 없어지지 않는다. 담당: plain-handover.
1-11. 현행 DESIGN은 조율자 계약 전체·status 절·필수 역할을 명시한다(docs/core/design/12-roles.md:92–126, docs/core/design/10-cli.md:195–199, docs/core/design/15-engine.md:125). 동작 변경 Task가 해당 절을 제자리에서 고친다. 사용자용 운영 문서 전체 재작성은 12번에 남기되 제거된 사용 지시는 좁게 정정한다. 담당: 각 Task의 정본 범위, 최종 안내는 drop-role-setting.

등록 사양 관찰: r2에서 조회한 G-461은 남는 blocked의 공통 큐 조율자 소비를 한시 유지하고, G-464는 실패 선택을 먼저 처리하며 G-465는 이후 예산 전용 실패/승인을 제거한다. G-456의 drop-telegram·drop-brief-run·drop-brief-role 카드도 공식 조회해 자동 넘김 생성·보고자 실행/설정 제거 범위를 확인했다. 이번 수정에서 이를 다시 실행 조회했다고 주장하지 않는다. 이 Goal은 해당 제거를 중복 구현하거나 되살리지 않는다. 이슈의 약 −1,600줄은 현재 측정값이나 완료 조건이 아니다.

## 2. 소유권과 선행 순서

reviewer-parent는 선택 역할 상속 보존을 약속한 telegram-to-push 전체 완료 뒤 시작한다. fresh-attempt는 구현 역할만 고정하므로 이 선택 역할 변경의 선행으로 두지 않는다. 상속의 실제 적용 시점은 앞당겨지지만 provider/model/effort·명시 service tier·배열·꺼짐은 보존하고 운영 설정 파일을 직접 편집하지 않는다. reply-owner와 plain-handover는 입력/실패 전체 흐름을 소비하므로 fresh-attempt 전체 리뷰 뒤다. plain-status는 budget grant/현재 한도 행 제거 상태를 소비하므로 unbounded-runs/drop-grants 뒤다. 비용 원장·설정 화면·예산 파일 제거 전체 완료는 이 준비의 입력이 아니다.

먼저 대화 결과와 등록 Goal 조립을 독립 소유로 옮기고, 선택 역할 부모·현재 알림·옛 대화 예외를 각각 정리한다. drop-coordination은 reply-owner·plain-status·plain-handover 뒤다. 이후 전용 agent 도구·store API를 제거하고 마지막 drop-role-setting은 reviewer-parent·store 제거 뒤 설정·호스트·엔진·콘솔 역할을 함께 지운다. 각 Task 뒤 build 가능한 main으로 끝나며 역할 설정 자료형을 성급히 삭제하지 않는다.

blocked_input·task_input·attempt_return 등 아직 없는 경로는 선행 등록 사양의 소유점이다. 구현자는 실제 base의 공통 입력·실패 경계를 먼저 읽고 조율자 전용 분기만 삭제한다. advisor·실패 선택·answer_wait·선택 세대·비교 arm 고정·캐시·gate·독립 검토는 유지한다. 딸린 변경은 DESIGN §3.5를 따르며 다른 결과/정책이 필요하면 결정권자에게 올린다.

## 3. 남는 경계와 실행 제거

### 3.1 대화와 등록 자료

core/agent/reply.go의 새 ReplyResult와 Result.Reply는 designer의 Action·Text·DraftAction·Decision만 소유한다. JSON action/text/draft_action/decision·카드 capability·초안 revision·저장 원문은 바꾸지 않는다. 기존 MaestroResult/Result.Maestro는 전용 실행 제거까지 그 실행에만 남기고 이후 삭제한다. 별칭·직렬화 전환 계층은 없다. textReply·대화 시작/이어받기·checkpoint·steered 결과와 최종 저장은 같은 결과형을 쓴다.

specTools·hasTool·acceptTerminal은 core/agent/role_tools.go로 이동한다. RequestFrame 고정·Without·MCP·skill·look 권한은 유지한다. registeredGoal·goalTaskDefinition과 조립 메서드는 core/engine/goal_definition.go로 옮기고 메서드는 goalDefinition으로 부른다. 착륙 확인과 실제 소비자를 함께 바꾸되 출력 JSON·등록 카드 의미는 유지한다.

### 3.2 현재 실행

drop-coordination은 startAncillary의 호출과 background 슬롯·인증 모델 선택·start/run/reset 전용 제어를 제거한다. packet/action/tell 대상 선정과 blocked_input의 한시 조율자 소비도 함께 제거한다. 남는 입력은 선행의 task_inputs 소비자가 소유하며 미전달 tell/사람 답을 임의 소진하지 않는다. gate/review/merge 입력은 다음 구현까지 보관한다.

과거 열린 조율자 run 정리는 reset의 역사 종료로 좁혀 남긴다. 읽기/종료 실패를 숨기지 않고 run id·result·usage를 유지해 interrupted로 닫는다. Task 상태·선택·attempt·질문을 새로 바꾸거나 결과 action을 재적용하지 않는다. 옛 detached worktree·운영 자료는 일괄 삭제하지 않는다. 새 역할·정책 비트·재시도 루프는 없다.

### 3.3 전용 tool과 역사 읽기

runtime 제거의 소스 병합과 실제 설치를 구별한다. drop-coordination을 switch_on_merge=true로 표시하며 tools/store/role-setting 삭제 Task는 그 runtime 제거 Task를 직접 선행으로 둔다. 편집 전과 재진입에 실제 엔진 R이 merged commit C를 포함한 관측을 확인하고 미포함/unknown이면 삭제를 진행하지 않는다. 기존 tools → store → role-setting 순서는 유지하며 이 안전 보완을 조건부 병렬화로 해석하지 않는다. 기본 역할 계약은 새 run마다 파일에서 읽히므로 설치 전 계약 삭제를 허용하지 않는다.

runtime 제거 뒤 Actions interface/Spec.Actions·MaestroResult/Result.Maestro·전용 schema/dispatch/packet·roles/maestro를 삭제한다. designer의 reply/save_draft와 advisor의 submit_advice는 유지하며 미지정 역할을 일반 구현 도구로 우회시키지 않는다.

store는 현재 알림·trigger 기록·조율 횟수·전용 action API를 제거한다. Tell·OperatorMessages 중 실제 선행 소비자가 쓰는 부분은 기존 task_input.go로 옮겨 의미를 유지하고 복제하지 않는다. 조율자 처리 표시는 더 쓰지 않되 기존 열/사건·원천 unique·구현 전달 위치는 직전 지원 판본과 역사 읽기를 위해 유지한다. runs.stage CHECK의 maestro와 원문 by·과거 역할 번역·로그/회고 읽기는 역사 지원이지 새 실행이 아니다. schema 재구성·DB 삭제는 없다.

core/gitops/maestro.go는 detached.go로 옮겨 남는 함수명을 실제 소유에 맞춘다. build/release/designer/designer-<chat>/retro/check/grade/wiki·gate-base·integration의 경로/owner 검증과 삭제 제한을 유지한다. maestro 이름의 새 detached 작업은 더 이상 사용하지 않는다. 사용자 checkout·소유 불명 worktree·외부 경로를 허용하지 않는다.

## 4. 설정·현재 표시·옛 대화

reviewer-parent는 로드와 부분 저장의 선택 역할 부모를 함께 reviewer로 바꾼다. 키 생략/꺼짐을 reviewer 실행으로 바꾸지 않고 provider/model/effort를 채우지 않는다. service_tier 생략만 기존 object 상속 규칙을 쓰고 명시 빈 값/default·배열은 유지한다. 저장→재Load의 의미와 writer/revision 충돌 시 파일 보존을 확인한다. 같은 Task에서 DESIGN §11.2·§11.6·§18.9뿐 아니라 §12.10의 checker·§12.11의 librarian 상속 출처 문장도 reviewer 첫 항목으로 맞춘다. 해당 두 역할의 다른 권한·실행·제출 규칙은 바꾸지 않는다.

마지막 역할 제거는 config.Roles·engine.Roles·검증·직렬화·카탈로그/계정 필터·호스트 setup_needed/reload·API·브라우저 순서를 함께 맞춘다. 구현자·검토자만 필수이며 선택 역할의 모델/계정 부재는 그대로 둔다. roles.maestro는 unknown-key 수집/WARN으로 읽고 다음 정상 설정 저장이 제거한다. 운영 설정 파일은 직접 고치지 않는다. 삭제 역할 저장은 기존 unknown role 실패로 다른 역할 초안/파일을 바꾸지 않는다.

status의 stateLines는 기존 엔진 줄 뒤에 새 제목 없이 남기고 표/--all/지정 Goal/오류 표시는 유지한다. 현재 조율자 notice/한도 행만 제거하며 사람 질문·Task 대화 링크·첫 모델 순환·Jev·인증·엔진 정지·회고·착륙 확인 등 현행 알림을 남긴다. 과거 로그의 역할명·도구 원문은 계속 읽는다. 모든 maestro 문자열의 부재를 요구하지 않는다.

옛 handover 대화는 입력/첨부/표식·오염 이력을 읽지만 Handover/Told callback·handoverTell 승인 예외·handover skill 자동 지시를 제거한다. 새 사용자 입력은 일반 PC 정책을 따른다. 예약 접두/자료 분류·시작/이어받기/압축의 오염 계승은 유지한다. 새 Task 대화의 확정 사람 답은 선행 answer_task로 접수하며 자동 추정하지 않는다. plain-handover가 DESIGN §12.6·§20.1·§20.3–20.4·§20.11과 함께 §11.5의 정확한 tell 승인 예외 문장도 같은 Task에서 제거한다. 기본 규칙 값·deny 우선·일반 ask/오염 판정은 변경하지 않는다.

## 5. 확인과 정본 갱신

각 Task가 지정 DESIGN 절을 같은 Task에서 현행 동작과 이유로 제자리 고친다. drop-coordination이 §12.4의 전용 계약을 삭제하며 다른 절은 재번호하지 않는다. 그 뒤 Task는 삭제된 §12.4를 필독 대상으로 삼지 않고 남는 §12.1과 자기 소유 절을 읽는다. 남는 약속은 실제 소유 절에 두고 DESIGN에 Goal 설계 링크·날짜·옛 동작·실행 관측을 넣지 않는다.

필요한 기존 계약 표를 보완하고 폐지된 전용 최상위 계약/표 줄만 명시적으로 지운다. Maestro·MaestroNotices·TaskHandedOver/한시 BlockedInput과 전용 RoleTools/Packet/언어/hand-over 허용 사례가 대상이다. Task 입력·사람 답·실패 선택·등록·로그·사용량·교체·설정 일반 계약은 유지한다. 동일 동작을 새 top-level 계약으로 중복하지 않는다. 영속 약속은 실패/중단/재Open의 실제 저장·요청으로 확인한다.

r2 자체 점검의 인용·삭제 절 참조 보완은 유지한다. r2 독립 검토(run 14922) 지적 1의 공통 원인은 동작을 설명하는 대표 절만 변경 Task에 배정하고 같은 약속의 형제 절을 빠뜨린 것이다. 이번 판본은 reviewer-parent의 읽기·spec·allowed·touches에 §12.10·§12.11 및 docs/core/design/12-roles.md를, plain-handover에는 §11.5 및 docs/core/design/11-config.md를 추가했다. 부족한 것 1-3·1-10과 §4·두 Task 단락/카드에 같은 배정을 명시했다. docs/core와 roles의 같은 상속/정확한 tell 예외 문장도 검색해 이미 배정된 §12.6·§20.3·설계자 계약/skill·기존 계약 표와 대조했다. 명시 tier·배열·오염·deny 보존과 §0 결과·8개 Task·의존 순서는 바꾸지 않는다. 다른 후속 Task나 일반 딸린 변경 규칙에 정본 동기화를 미루지 않는다. 이는 수정 제안이며 독립 검토 PASS나 구현 검사 통과가 아니다.

## 6. 제외

선행 Goal의 구현/사양 변경, 결정 화면, advisor/cause 통합, Goal 최종 검토 구조 변경, 사람 대기·모델/비용 기본값 변경, 새 도구/역할/표/큐/worker, 예산 파일·gate 정의 변경은 제외한다. 과거 실행/대화/표식·소유 불명 worktree 삭제, 운영 DB·자격·설정 변경도 하지 않는다. 운영 브리프·README·하네스 전체 재작성은 12번에 남기고 제거된 조율자 사용/권한 안내만 정정한다. 위키는 사서가 수정한다.

이번 선행 조정은 사용자 요청에 따라 소비 계약만 남기는 운영 카드 수정이다. 진행 중/완료 Task와 조건부 후보의 범위·권한·완료 검사·checks는 바꾸지 않는다. 변경된 Task는 아래 직접 선행·소비 계약을 따른다.

## 7. Task

width: tasks 8 chain 5 start 0 review-deps 3

위 width는 등록 카드와 core/graph/width.go의 정의에 따른 로컬 정적 대조이며 save_draft 실행 결과를 주장하지 않는다.

1. **`reply-owner` — 대화 답과 등록 자료의 소유를 분리한다** (수정 약 180줄, 순수 이동 별도). 읽기: 설계 §2·3.1·5–7, DESIGN §3·7.2·7.7·12.6·12.10·20.3–20.6. 부족: 1-1·1-2. 완료 조건 테스트: RunLimits·RoleTools·DesignConversation·DesignRegistration·DesignChoice·LandingCheck·GoalReview의 기존 표에서 호출 없는 답/도구 reply·카드/초안 행동·이어받기·checkpoint·steered·등록 JSON/설계를 실제 요청과 최종 저장으로 대조한다. 허용 경로: core/agent/reply.go, core/agent/role_tools.go, core/agent/maestro.go, core/agent/types.go, core/agent/designer.go, core/agent/text_reply.go, core/agent/contract_, core/engine/goal_definition.go, core/engine/maestro_packet.go, core/engine/check_packet.go, core/engine/designer.go, core/engine/designer_continue.go, core/engine/chat_checkpoint.go, core/engine/contract_, core/engine/draft_register_test.go, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/TESTS.md. touches: core/agent/reply.go, core/agent/role_tools.go, core/agent/maestro.go, core/agent/types.go, core/agent/designer.go, core/agent/text_reply.go, core/engine/goal_definition.go, core/engine/maestro_packet.go, core/engine/check_packet.go, core/engine/designer.go, core/engine/designer_continue.go, core/engine/chat_checkpoint.go, docs/core/design/07-agent.md, docs/core/design/12-roles.md. deps: fresh-attempt/goal-review. checks: [].
brief — 이유: 조율자 파일이 남는 역할의 자료도 소유한다. 결과: 대화와 등록 자료가 전용 삭제에 휘말리지 않는다. 방법: 기존 조립/검증을 의미 변경 없이 실제 소비자 경계로 옮긴다.

규칙: remove-coordinator 설계의 지정 절과 DESIGN §3을 읽고 지정 동작 절을 같은 Task에서 제자리 수정한다. ReplyResult/Result.Reply를 designer에만 연결하고 아직 남은 조율자 실행의 결과형은 이후 전용 제거까지 유지한다. JSON·카드 capability·등록 원자성·도구 권한을 바꾸지 않는다. 필요한 기존 계약 표만 보완하고 TESTS.md를 동기화한다. 전체 검사는 gate가 한다.

선행 소비 계약: 입력·질문·실패 판단의 실제 전체 흐름이 완료된 fresh-attempt 최종 리뷰 뒤 남는 designer 답과 Goal JSON 소유를 분리한다. 비용 원장·예산 파일 제거의 결과는 소비하지 않는다.

2. **`reviewer-parent` — 선택 역할의 상속 출처를 검토자로 바꾼다** (약 130줄). 읽기: 설계 §2·4·5–7, DESIGN §3·11.2·11.6·12.10·12.11·18.9, UI 디자인 표준·UI/UX 원칙. 부족: 1-3. 완료 조건 테스트: RoleConfiguration·ConfigWrites·ConsoleSettings에서 서로 다른 reviewer/maestro tier·네 선택 역할·키 없음/꺼짐·object/배열·명시 tier 해제·저장/재Load·revision 충돌/저장 실패를 검사한다. 같은 Task에서 §12.10의 checker·§12.11의 librarian 생략 service_tier 상속 출처도 reviewer 첫 항목으로 맞추며 명시 tier·배열·나머지 역할 권한은 유지한다. 허용 경로: core/config/config.go, core/config/roles.go, core/config/contracts_test.go, core/config/role_contract_test.go, core/config/files_contract_test.go, core/config/settings_contract_test.go, cmd/theora/console_roles.go, cmd/theora/console_account_roles_test.mjs, cmd/theora/console_write_contract_test.go, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/18-console.md, docs/core/TESTS.md. touches: core/config/config.go, core/config/roles.go, cmd/theora/console_roles.go, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/18-console.md. deps: telegram-to-push/goal-review. checks: [].
brief — 이유: 로드와 저장 부모가 다르면 재저장이 값을 바꾼다. 결과: 선택 역할의 꺼짐/명시 값은 지키고 선택 필드의 부모만 검토자가 된다. 방법: inheritRoles·SaveRole·기존 콘솔 설정 응답과 형제 역할 정본을 함께 맞춘다.

규칙: remove-coordinator 설계의 지정 절·DESIGN §3·두 UI 기준을 따른다. §11.2·§11.6·§12.10·§12.11·§18.9를 같은 Task에서 고친다. docs/core/design/12-roles.md의 checker·librarian 상속 출처 문장을 후속 Task로 미루지 않는다. 키 생략은 꺼짐, provider/model/effort는 직접 필수 입력이며 배열/명시 tier의 비상속을 유지한다. 아직 실행이 남은 조율자 설정은 여기서 삭제하지 않는다. 테스트는 기존 계약 표만 보완하고 전체 검사는 gate가 한다.

선행 소비 계약: telegram-to-push의 보고자 제거까지 기존 선택 역할 상속 보존 약속을 마친 뒤 네 선택 역할의 생략 service_tier 부모만 바꾼다. 구현 모델의 사슬/effort/tier를 고정하는 fresh-attempt와 다른 대상이다. 설정 재로딩에 따른 적용 시점이 앞당겨지며 provider/model/effort·명시 tier·배열·꺼짐과 운영 설정 파일은 보존한다.

3. **`plain-status` — 현재 알림과 상태에서 조율자 절을 뺀다** (약 240줄). 읽기: 설계 §2·4·5–7, DESIGN §3·10.1·10.5·15.6·18.3·19.1–19.3, 두 UI 기준. 부족: 1-4. 완료 조건 테스트: StatusOutput·ConsoleInbox·ConsoleSnapshot의 기존 표에서 일반 stateLines·필터/오류·현재 사람 질문/대화 링크·첫 순환·Jev/엔진/회고 알림을 실제 snapshot/이동으로 검사한다. 과거 조율자 행 fixture와 새 질문을 함께 넣어 이력 때문에 현재 질문이 가려지거나 중복되지 않음을 확인한다. 조율자 현재 알림 전용 기대만 폐지한다. 허용 경로: cmd/theora/output.go, cmd/theora/output_contract_test.go, cmd/theora/console_inbox.go, cmd/theora/console_snapshot.go, cmd/theora/console_inbox_contract_test.go, cmd/theora/console_inbox_dismiss_contract_test.go, cmd/theora/console_snapshot_contract_test.go, cmd/theora/console_route_inbox_test.mjs, cmd/theora/console/console.js.d/24-inbox.js, docs/core/design/10-cli.md, docs/core/design/15-engine.md, docs/core/design/18-console.md, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: cmd/theora/output.go, cmd/theora/console_inbox.go, cmd/theora/console_snapshot.go, cmd/theora/console/console.js.d/24-inbox.js, docs/core/design/10-cli.md, docs/core/design/15-engine.md, docs/core/design/18-console.md, docs/core/design/19-notify.md. deps: unbounded-runs/drop-grants. checks: [].
brief — 이유: 현재 알림과 일반 엔진 관찰이 조율자 표면에 묶여 있다. 결과: 필요한 사람 일과 상태는 그대로 보이고 전용 절만 없어진다. 방법: 기존 상태 출력·질문 원천·snapshot을 재사용한다.

규칙: remove-coordinator 지정 절·DESIGN §3·두 UI 기준을 따른다. 지정 CLI/관찰/알림 절을 같은 Task에서 고친다. 일반 엔진 stateLines를 버리거나 새 상태/제목을 만들지 않는다. Task 질문·순환·Jev/엔진 알림과 출처/숨김 동작을 유지한다. 모양은 착륙 뒤 §0대로 확인하고 전체 검사는 gate가 한다.

선행 소비 계약: drop-grants의 예산 승인/현재 한도 행 제거 상태와 선행 fresh-attempt의 완성된 질문/실패 계약을 소비한다. Jev 설정 UI·원장 전체 완료와 예산 파일 삭제는 이 상태 표기의 입력이 아니다.

4. **`plain-handover` — 옛 넘김 대화를 일반 정책으로 돌린다** (약 150줄과 전용 안내 삭제). 읽기: 설계 §2·4·5–7, DESIGN §3·11.5·12.6·20.1·20.3–20.4·20.11. 부족: 1-10. 완료 조건 테스트: AssistantPolicy·AssistantTurn·DesignConversation에서 과거 소유 표식/첨부가 있는 대화의 새 입력과 끊긴 턴 재진입을 일반 ask/allow/deny·오염 정책으로 검사한다. 저장된 첨부/턴·오염 계승과 선행 Task 대화의 사람 답 권한을 유지한다. 자동 tell 허용 전용 사례만 폐지한다. 같은 Task에서 §11.5의 정확한 tell 승인 예외도 §12.6·§20.3과 함께 제거하며 기본 규칙 값·deny 우선·일반 ask/오염 판정은 유지한다. 허용 경로: core/agent/assistant.go, core/agent/assistant_run.go, core/agent/contract_assistant_policy_test.go, core/agent/contract_role_files_test.go, core/engine/assistant.go, core/engine/contract_assistant_handover_test.go, core/engine/contract_, core/engine/contracts_test.go, roles/designer/agent.md, roles/designer/skills/handover.md, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md. touches: core/agent/assistant.go, core/agent/assistant_run.go, core/engine/assistant.go, roles/designer/agent.md, roles/designer/skills/handover.md, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/20-design-chat.md. deps: fresh-attempt/goal-review. checks: [].
brief — 이유: 생성 경로를 지워도 옛 소유 기록이 자동 실행 권한을 만든다. 결과: 옛 대화는 남되 일반 PC 정책을 따른다. 방법: 전용 callback/허용 분기/skill을 걷고 설정·역할·대화 정본을 함께 맞추며 자료·오염 판독을 유지한다.

규칙: remove-coordinator 지정 절·DESIGN §3을 따르고 §11.5·§12.6·§20.1·§20.3–20.4·§20.11을 같은 Task에서 고친다. docs/core/design/11-config.md의 tell 예외를 후속 Task로 미루지 않는다. 기본 규칙 값·deny 우선·과거 자료의 오염·예약 접두·일반 승인/거부는 유지한다. 새 Task 대화의 answer_task 권한과 사람 답 의미를 바꾸지 않는다. 역할 계약 길이 규칙과 TESTS.md를 유지하고 전체 검사는 gate가 한다.

선행 소비 계약: 완료된 Task 답/오염/실패 흐름을 가진 fresh-attempt 전체 리뷰 뒤 옛 Handover/Told와 tell 자동 권한 예외를 제거한다. PC의 일반 ask/deny·오염·확정 answer_task는 보존하며 비용 원장/예산 파일 제거는 입력이 아니다.

5. **`drop-coordination` — 조율자 실행과 한시 막힘 소비를 걷어낸다** (제어 수정 약 200줄, 전용 실행/packet/action 삭제 별도). 읽기: 설계 §2–3·5–7, 선행 advisor의 남는 blocked 소비·fresh-attempt의 실패 소유·unbounded-runs의 실패 분류, DESIGN §3·4.3-1·4.5–4.7·4.10·12.4·15.1–15.4. 부족: 1-5·1-11. 완료 조건 테스트: FreshAttempt·TaskInputDelivery·HumanAnswerWait·Restart·Rebuild·ProviderAdmission·GoalReview의 기존 표로 실패 판단/답/tell의 영속 전달·취소/합류·재시작·다른 Task 진행을 검사한다. Restart 표에는 과거 열린 조율자 run의 result/usage 보존·interrupted 종료·상태/선택 불변·저장 오류를 넣는다. Maestro·한시 BlockedInput의 전용 실행 계약은 폐지하고 공통 입력/실패 약속은 유지한다. 허용 경로: core/engine/maestro.go, core/engine/maestro_tell.go, core/engine/maestro_actions.go, core/engine/maestro_packet.go, core/engine/blocked_input, core/engine/task_input, core/engine/attempt_return, core/engine/scheduler.go, core/engine/reset.go, core/engine/provider.go, core/engine/types.go, core/engine/stages.go, core/engine/restart.go, core/engine/inherit.go, core/engine/contracts_test.go, core/engine/contract_, core/engine/role_language_contract_test.go, docs/core/design/04-execution.md, docs/core/design/12-roles.md, docs/core/design/15-engine.md, docs/core/TESTS.md. touches: core/engine/maestro.go, core/engine/maestro_tell.go, core/engine/maestro_actions.go, core/engine/maestro_packet.go, core/engine/blocked_input.go, core/engine/task_input.go, core/engine/attempt_return.go, core/engine/scheduler.go, core/engine/reset.go, core/engine/provider.go, core/engine/types.go, core/engine/stages.go, docs/core/design/04-execution.md, docs/core/design/12-roles.md, docs/core/design/15-engine.md. deps: plain-handover, plain-status, reply-owner. checks: [].
brief — 이유: 입력이 이전된 뒤에도 별도 실행 소유가 남는다. 결과: 공통 입력/실패 흐름만 돌고 과거 실행은 안전하게 닫힌다. 방법: scheduler·background 목록·전용 소비를 함께 제거하고 reset의 역사 종료만 남긴다.

규칙: remove-coordinator 지정 절·DESIGN §3과 지정 선행 Task 사양을 읽는다. 지정 실행·역할·프로세스 절을 같은 Task에서 고치며 §12.4의 전용 계약을 삭제하고 절 번호를 재번호하지 않는다. 새 실패/답 경로를 구현하거나 미전달 입력을 소진하지 않는다. 역사 종료의 읽기/쓰기 오류는 반환한다. 일반 취소/합류·교체·선택·비교·검사를 유지하고 전체 검사는 gate가 한다.

선행 소비 계약: runtime 제거 소스 병합과 실제 설치를 같은 것으로 취급하지 않는다. switch_on_merge=true로 표시해 조율자 runtime이 없는 판본을 후속 삭제 작업의 실행 경계로 삼는다.

6. **`drop-coordination-tools` — 조율자 도구와 역할 계약을 지운다** (약 240줄 삭제/수정, 계약 삭제 별도). 읽기: 설계 §3·5–7, DESIGN §3·7.2–7.3·7.7·12.1. 부족: 1-6·1-11. 완료 조건 테스트: RoleTools·RoleInstructions·RoleFiles·Packet·RunLimits·DesignRegistration의 남는 역할 요청/종료·권한·대화 답·초안 행동을 검사한다. 조율자 전용 tool/packet/언어 사례만 폐지한다. 허용 경로: core/agent/maestro.go, core/agent/maestro_packet.go, core/agent/types.go, core/agent/loop.go, core/agent/schema.go, core/agent/skills.go, core/agent/contract_, core/engine/role_language_contract_test.go, roles/maestro/, roles/implementer/agent.md, roles/reviewer/agent.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/TESTS.md. touches: core/agent/maestro.go, core/agent/maestro_packet.go, core/agent/types.go, core/agent/loop.go, core/agent/schema.go, core/agent/skills.go, roles/maestro/agent.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md. deps: drop-coordination. checks: [].
brief — 이유: 실행 없는 역할의 action/계약이 남으면 다른 역할과 권한이 섞인다. 결과: 실제 남은 역할의 도구와 ReplyResult만 쓴다. 방법: 전용 interface/schema/dispatch를 삭제하고 기존 도구 고정을 지킨다.

규칙: remove-coordinator 지정 절·DESIGN §3을 따르며 지정 agent/역할 절을 같은 Task에서 수정한다. 선행에서 삭제한 §12.4는 다시 요구하거나 복원하지 않는다. ReplyResult·공용 role_tools·advisor 도구·설계자 reply/save_draft는 유지한다. 폐지된 역할을 다른 역할 도구로 우회 노출하지 않는다. 전용 계약만 지우고 TESTS.md를 동기화하며 전체 검사는 gate가 한다.

선행 소비 계약: 직접 선행 drop-coordination의 merged commit C를 실제 실행 엔진 R이 포함한 원문을 편집 전과 재진입 때 확인한다. 미포함/unknown이면 roles/maestro 계약·dispatch/schema를 삭제하지 않고 준비 판본 활성화 필요를 보고한다. source HEAD나 선행 done은 대체 증거가 아니다.

7. **`drop-coordination-store` — 전용 저장 API를 걷고 역사 읽기를 남긴다** (수정/삭제 약 280줄, Git 파일 이동 별도). 읽기: 설계 §3·5–7, DESIGN §3·5.1–5.4·9.3·12.8. 부족: 1-7·1-8·1-11. 완료 조건 테스트: RunEvents·TaskLogs·UsageQueries·StoreOpen·RetroMetrics와 기존 Git 스모크의 detached 경계 표로 과거 maestro/result/by·사용량·미전달 입력·두 연결/재Open·일반 detached 작업과 경로/owner 거부를 검사한다. MaestroNotices와 조율자 전용 action/trigger 계약만 폐지한다. 허용 경로: core/store/maestro.go, core/store/maestro_actions.go, core/store/maestro_status.go, core/store/task_input, core/store/actions.go, core/store/runs.go, core/store/contract_, core/store/task_log.go, core/store/console.go, core/gitops/maestro.go, core/gitops/detached.go, core/gitops/worktree.go, core/gitops/smoke_, core/engine/reset.go, core/engine/contract_restart_test.go, docs/core/design/05-storage.md, docs/core/design/09-git.md, docs/core/design/12-roles.md, docs/core/TESTS.md. touches: core/store/maestro.go, core/store/maestro_actions.go, core/store/maestro_status.go, core/store/task_input.go, core/store/actions.go, core/store/runs.go, core/gitops/maestro.go, core/gitops/detached.go, core/gitops/worktree.go, core/engine/reset.go, docs/core/design/05-storage.md, docs/core/design/09-git.md, docs/core/design/12-roles.md. deps: drop-coordination-tools, drop-coordination. checks: [].
brief — 이유: tell·Git 경계와 과거 자료를 전용 API와 함께 지우면 안 된다. 결과: 남는 기능과 역사 조회만 유지한다. 방법: 기존 입력 소유로 옮기고 detached 경계를 이름/허용 대상에 맞춘다.

규칙: remove-coordinator 지정 절·DESIGN §3을 읽고 지정 저장/Git/회고 절을 같은 Task에서 고친다. Tell·OperatorMessages의 실제 사용을 먼저 대조하여 이동하고 역사 stage/by/필터·회고 읽기는 유지한다. 새 schema/표·운영 자료 삭제는 없다. 실제 Git은 기존 스모크 허용 파일만 쓰고 소유 검증을 약화하지 않는다. 전체 검사는 gate가 한다.

선행 소비 계약: 기존 tools 제거 뒤 순서는 유지한다. 추가 직접 선행 drop-coordination의 실제 R/C 포함도 확인한 뒤 전용 Store/Git API를 제거한다. 미포함/unknown이면 삭제를 진행하지 않는다. Tell/입력 소비·구 writer와 역사 읽기는 보존한다.

8. **`drop-role-setting` — 조율자 설정과 필수 역할 열거를 지운다** (약 230줄). 읽기: 설계 §2·4–7, DESIGN §3·1.1·11.1–11.2·12.1·15.5–15.6·18.9, 두 UI 기준. 부족: 1-9·1-11. 완료 조건 테스트: ConfigParsing·RoleConfiguration·ConfigWrites·ProviderAdmission·SettingsReload·ConsoleSettings에서 두 필수 역할만으로 시작·필수 누락/보완·열린 run snapshot·꺼진 선택 역할·unknown roles.maestro 로드/다음 저장·삭제 역할 쓰기의 파일 보존·다른 폼/포커스·409를 검사한다. settings 영역의 Goal 조정 키를 제거하되 과거 역할명 번역은 유지한다. 허용 경로: core/config/config.go, core/config/context.go, core/config/roles.go, core/config/contracts_test.go, core/config/role_contract_test.go, core/config/files_contract_test.go, core/config/settings_contract_test.go, core/config/unknown_contract_test.go, core/engine/types.go, core/engine/settings.go, core/engine/stages.go, core/engine/contract_, cmd/theora/run.go, cmd/theora/engine_host.go, cmd/theora/model_roles.go, cmd/theora/model_roles_test.go, cmd/theora/console_roles.go, cmd/theora/engine_host_contract_test.go, cmd/theora/settings_reload_contract_test.go, cmd/theora/console_write_contract_test.go, cmd/theora/console_account_roles_test.mjs, cmd/theora/console_account_setup.mjs, cmd/theora/console/views.js.d/30-models.js, cmd/theora/console/views.js.d/32-roles.js, core/lang/, docs/core/design/01-scope.md, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/15-engine.md, docs/core/design/18-console.md, docs/core/TESTS.md, docs/core/OPERATOR-BRIEF.md, README.md. touches: core/config/config.go, core/config/context.go, core/config/roles.go, core/engine/types.go, core/engine/settings.go, core/engine/stages.go, cmd/theora/run.go, cmd/theora/engine_host.go, cmd/theora/model_roles.go, cmd/theora/console_roles.go, cmd/theora/console/views.js.d/30-models.js, cmd/theora/console/views.js.d/32-roles.js, core/lang/en/settings.json, core/lang/ja/settings.json, core/lang/zh-Hans/settings.json, core/lang/zh-Hant/settings.json, docs/core/design/01-scope.md, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/15-engine.md, docs/core/design/18-console.md, docs/core/OPERATOR-BRIEF.md, README.md. deps: drop-coordination-store, reviewer-parent, drop-coordination. checks: [].
brief — 이유: 삭제한 실행을 필수 설정으로 요구하면 새 작업이 시작하지 못한다. 결과: 구현자·검토자와 네 선택 역할만 설정한다. 방법: 설정/호스트/setup_needed/콘솔의 동일 역할 목록을 함께 맞춘다.

규칙: remove-coordinator 지정 절·DESIGN §3·두 UI 기준을 읽고 지정 설정/역할/프로세스/화면 절을 같은 Task에서 고친다. settings의 ko 외 네 영역 파일을 touches로 유지한다. 과거 역할명 번역·일반 로그를 지우지 않고 제거된 사용 안내만 README/OPERATOR-BRIEF에서 정정한다. 운영 설정은 직접 변경하지 않는다. 남은 계약 표를 보완하며 전체 검사는 gate가 한다.

선행 소비 계약: 기존 reviewer-parent와 store 제거 뒤 순서는 유지한다. 추가 직접 선행 drop-coordination의 실제 R/C 포함도 편집 전·재진입에 확인한 뒤 필수 역할/설정을 제거한다. 미포함/unknown이면 진행하지 않고 운영 설정 파일을 직접 편집하지 않는다.

## 남은 작업의 책임 경계

입력·질문·실패 정책은 advisor/escalate-chat/fresh-attempt의 실제 계약을 재사용한다. 한도·예산과 비용 정책은 unbounded-runs가 소유한다. 이 Goal은 완료된 reviewer-parent를 보존하고 남은 조율자 실행·전용 도구·한시 소비를 한 번 제거한다. 같은 큐·판단자·알림 발신을 새로 만들지 않는다.

## 전체안과 함께 확인할 Goal

상위 결과와 책임 분할은 https://github.com/almightie0214/igor-theora/issues/945 이다. 2026-10-30 사용자는 완료 작업과 기존 Goal id를 보존하고 남은 사양·선행을 공동 수정하며, 등록 때 함께 확인할 Goal을 명시하도록 지시했다. 이 단락은 실행 선행을 추가하지 않는다.

책임: simplify-landing=upstream 착륙, simplify-exec-control=실행 선택, no-preempt=빈자리 배정, free-commands=Task 명령 승인 제거, telegram-to-push=알림 전송·구독·journal, decide-and-record=결정/개발 자산 기록, advisor=구현 중 판단·입력·대기, escalate-chat=사람 답 대화 접수, unbounded-runs=토큰/시간·규모 예산 폐지와 Jev 비용 정책, fresh-attempt=실패 뒤 모델/대화·분할·attempt 정책, decision-view=결정 조회·표시, remove-coordinator=남은 조율자 제거, operator-handbook=사람 규칙·등록 설계 문맥.

같이 확인할 현재 Goal id: simplify-landing, simplify-exec-control, no-preempt, free-commands, telegram-to-push, decide-and-record, advisor, escalate-chat, unbounded-runs, fresh-attempt, decision-view, remove-coordinator, operator-handbook.

완료 Task는 당시 계약의 착륙 증거로 읽으며 정의·commit·검증을 바꾸지 않는다. 예산 보존 같은 중간 계약을 전체안보다 우선시하여 뒤의 제거 Goal을 막지 않는다. 후속이 실제 소비하는 계약만 deps로 둔다. 단순한 파일 겹침·등록 순서·문맥 묶음은 deps가 아니다. 원본 fresh-perspective/no-run-limits/drop-maestro/operator-brief는 닫힌 역사이며 활성 대체 Goal로 작업을 중복 등록하지 않는다.

related_goals 지원 코드가 착륙하면 이 명시 목록 중 자기 자신을 뺀 id를 각 미완료 Goal의 관련 문맥으로 저장한다. 완료 Goal의 필드는 수정하지 않는다. 그 전에도 이 전체 책임표를 읽고 사양을 공동 대조한다.
