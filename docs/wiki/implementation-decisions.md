---
description: 구현자의 비종료 record_decision과 결정 파일, 경로 승인 대신 범위 검토, 지워진 현재 실행 revision 관측의 현재 구조와 이유
---

# 구현 판단 기록과 범위 검토

설계 `docs/design/decide-and-record.md` §2·§3·§7의 결과다. 구현자(implementer)는 Goal 안의 기술 선택과 필요한 경로 확장을 **종료하지 않고 기록한 채 계속**한다. 사전 경로 승인과 제출 거절은 없어졌고 판단은 독립 검토가 실제 diff와 함께 본다. 도구·스킬 후보는 [[agent-assets]]가 맡는다. 정본 절은 `docs/core/design/07-agent.md`(§7.3·§7.7)와 `12-roles.md`(§12)다.

## 왜 이렇게 했나

- 사전 경로 승인에 의존하면 범위 확장 질문과 제출 거절이 작업 진행을 막는다. 기록과 실제 diff를 함께 검토해 필요한 확장과 목적 밖 변경을 구별한다.
- 그래서 기록은 비종료 도구 하나로 하고, 범위는 **계획(allowed)**과 **필요성**을 구별해 검토자가 판단한다. 카드 검증과 스케줄러의 allowed·touches 선언은 그대로다.
- 사용자 소유 결과·화면·비용·환경·권한 변경은 기록으로 승인되지 않는다. 해결되지 않은 질문은 `ask_reviewer`로 보내고 사람의 결정이 필요한 경우 [[task-question-chat]]의 경로로 접수한다 (`core/agent/advisor.go`, `core/agent/packet.go`).

## record_decision

- 스키마 `decisionSchema`(`core/agent/decision.go`): `situation`·`choice`·`reason`(공백 금지)과 선택 `paths`. 경로 검사는 `CheckLanePaths`를 재사용한다. 구현자와 lane만 받으며 `Spec.RecordDecision`이 없거나 `Without`에 있으면 도구 목록에서 빠진다 (`core/agent/role_tools.go`의 `specTools`, `acceptTerminal`). 입력 오류와 `call ID` 누락은 `tool_error:` 결과로 돌려주고 run은 계속된다. 저장 실패는 성공으로 답하지 않고 run 오류가 된다.
- 엔진 쪽 소유 연결 `bindDecision`(`core/engine/decisions.go`)이 Goal·Task·attempt·round·작성 run·lane 여부를 붙인다. 부모 구현 run과 lane은 각자 자기 run으로 바인딩한다 (`core/engine/stages.go`의 `agentSpecWith`, `core/engine/lanes.go`).
- 저장은 `decisions` 표다 (`core/store/decisions.go`의 `RecordDecision`, 표 선언은 `schema.sql`). 예전의 events note `{"decision": …}`는 읽지도 쓰지도 않는다. `(run_id, call_id)`가 같고 내용도 같으면 같은 `D<id>`(`decisions.id`)를 돌려주고 내용이 다르면 오류다([[domain-tables]]). `decisionOwner`가 Task·attempt·round·lane의 소유를 대조하며 부모의 `advisor` 단계는 별도 `attemptDecisionOwner` 검증을 거친다. `Decisions`는 Task별 seq 순 조회, `DecisionTasks`는 reset 대상 목록이다.
- 파일 `.theora/decisions/<goal>/<task>.md`는 기록의 seq 순 렌더링(`renderDecisions`)이다. 같은 Task의 append·게시는 `<task>.lock`에 대한 `codex.LockFile`로 직렬화하고(`withDecisionLock`), 임시 파일 + `fileio.Rename`으로 완성한다(`publishDecisions`, Windows 일시 거부 재시도는 [[file-replacement]]). 디렉터리·파일이 링크나 일반 파일이 아니면 거부한다. `decisions` 기록 뒤 파일 게시가 실패하면 도구도 실패하고, 같은 호출 재처리와 `Engine.Reset`의 `resetDecisions`가 누락 파일을 완결한다.
- 검토 연결: `reviewDecisions`가 `PacketInput.Decisions`에 현재 Task의 원문을 넣고 reviewer packet이 `# Decisions` 절로 보인다. 이어가는 검토는 `RoundMessage`에도 붙는다. 다른 attempt의 기록은 이력이라고 표시한다 (`core/agent/packet.go`). Goal 최종 검토는 합쳐진 Task마다 결정 원문을 포함한다 (`core/engine/goal_assets.go`의 `goalReviewAssetFiles`).

## 경로 승인 대신 범위 검토 (scope-by-decision)

- 쓰기 알림(`core/agent/rules.go`의 `ruleState.after`)은 allowed 밖 쓰기에 "필요한 확장은 `record_decision`에 경로와 이유를 기록하고 진행하라"고 알릴 뿐 되돌리라고 하지 않는다.
- 제출 알림 `submitNotice`(`core/engine/submit_scope.go`)는 Task Git 검증, 제출 tree 조회, 관련 파일 note, 원인 판정(`checkCause`)만 한다. allowed 밖이나 adjacent 누락을 이유로 한 제출 거절은 코드에 없다.
- 검토 packet은 경로 밖 파일을 사실로 전달한다: `reviewPacket`(`core/engine/stages.go`)이 `OutsideAllowed`·`OutsideTouches`를 채우고, `writeAllowedChanges`(`core/agent/packet.go`)는 "경로 밖이라는 사실만으로 blocking이 아니다. 실제 diff와 결정을 목적에 대조한다"고 쓴다. 목적 밖 변경·다음 Task 선구현·사용자 결정 변경·검사/보안 위반은 여전히 검토자의 blocking 근거다.
- lane은 부모 Task allowed 밖 경로를 받을 수 있지만 lane끼리 겹칠 수 없고(`core/engine/lanes.go`의 `PrefixesOverlap` 검사), lane의 쓰기 허용은 자기 `paths`다(`fillAllowed(&spec, lane.paths)`). 열린 lane 소유 경로의 부모 쓰기 금지는 유지된다.
- 유지되는 것: 예산 파일 불변 점검, gate와 Task checks, 제출 구조, 독립 검토, 엔진 Git 소유, 테스트 삭제 보호. 코드 제공을 먼저 하고 계약(`roles/` 안내)을 나중에 바꾼 순서는 구 실행기의 거절 경로가 사라지지 않게 하려는 것이었다. 현재 `roles/implementer/agent.md`·`theora.md`와 `roles/tools.md`는 이미 `record_decision` 안내로 전환되어 있다(조율자 계약 `roles/maestro/`는 조율자가 없어지며 함께 사라졌다, [[roles-and-agent-loop]]).

## 현재 실행 revision 관측은 없다 (`drop-runtime-revision-gate`)

예전에는 `core/engine/runtime_packet.go`의 `addRuntimePacket`·`runtimePacket`이 Theora 저장소 Task의 구현자·검토자 입력 끝에 `# Engine revision` 절(실행 바이너리 revision과 직접 선행 `merged_commit`의 `included`/`not_included`/`unknown` 관측)을 붙였고, 같은 목적의 스케줄 쪽 짝이 `switch_on_merge` 선행의 후속을 새 바이너리에서만 시작하게 했다. 둘 다 지워졌다. `runtime_packet.go`와 `contract_runtime_packet_test.go`는 저장소에 없고 `switchDependencies`, Task 정의의 `switch_on_merge` 필드·열도 없다. 재빌드는 Goal이 done일 때만 일어나므로([[engine-process]]) 어떤 Task도 "실행 바이너리가 앞 Task의 병합을 포함하는가"에 기대지 않는다. `Deps.TheoraRules`는 지금 `# Theora repository rules` 절(`core/agent/skills.go`의 `addTheoraRules`)을 켜는 데 쓰인다. `attachTheoraRules`는 `MeasureLines`를 더 이상 설정하지 않고 저장소에 그 이름도 없다 ([[roles-and-agent-loop]]의 "저장소 전용 규칙").

## 확인하지 못한 것

설계가 요구한 착륙 뒤 운영 관찰(임시 프로젝트 두 개·임시 홈에서 결정·후보·검토·done과 다음 run 로드를 보고 `.theora/evidence/decide-and-record/`에 남기기)의 결과는 이 위키가 확인하지 못했다. 계약 테스트는 `core/engine/contract_decision_record_test.go`, `core/agent/contract_decision_record_test.go`, `core/store/decisions_test.go`(`TestDecisionRecord`)에 있다. `drop-runtime-revision-gate`를 설계한 `docs/design/cleanup-engine.md`는 읽지 못했으므로 위 설명은 현재 코드가 가진 부재(검색에서 해당 식별자가 없음)에서 확인한 것이다.

## 연결

- 결정의 명시 원천 연결과 콘솔 조회: [[decision-view]]
- 후보 도구·스킬의 저장·검토·게시: [[agent-assets]]
- run 단계와 재진입: [[task-lifecycle]], 역할·도구 목록: [[roles-and-agent-loop]]
- 이 Goal의 리뷰 교훈: [[review-lessons]]
