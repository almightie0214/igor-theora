---
description: 리뷰 지적과 수정 쌍에서 얻은 교훈을 깨진 가정, 소유 경계, 지켜야 할 불변식 중심으로 묶어 정리한다
---

# 리뷰 교훈

리뷰 지적과 수정을 "무엇이 틀렸나"가 아니라 **어떤 가정이 깨졌고 현재 코드가 어떤 경계에서 지키는가**로 정리한다. 항목 id(`L…`)는 교훈 자료의 식별자이고 `fixed_in` run은 생략했다. 관측한 사실은 교훈 자료의 서술이며 이 위키가 직접 다시 실행한 것은 아니다. 코드 위치는 현재 파일에서 확인했다. 원칙(원인에서 고치고 같은 원인을 공유하는 형제 경로도 함께 고친다)은 `AGENTS.md`를 본다 ([[project-overview]]).

> 이 페이지는 사서 작업 중 파일을 잘못 덮어써서 일부 절의 항목을 복원하지 못한 상태다. 아래에 남은 항목은 덮어쓰기 전에 읽은 내용을 옮긴 것이고, 이 목록에 없는 과거 항목(특히 콘솔 제스처·입력부·보드 화면 계열)의 원문은 git 이력의 이전 판본에 있다. 다른 위키 페이지가 가리키는 `L…` id 중 여기 없는 것은 그 판본을 본다.

## 테스트 대기와 근거 전달 ([[gate-and-quality-rules]])

- **L226.0 — 제출 메모가 원인 판정까지 전달된다고 가정하지 않는다.** 교훈 자료에 따르면 원인 판정 packet에는 dispositions의 Reason/Cause만 전달되어, 별도 notes나 summary의 일회성 재현 근거가 누락됐다. 판정에 필요한 실행 범위와 결과는 실제 전달되는 소유 필드에 담아야 한다. 자료가 구분한 과거 실행과 현재 후보의 대응은 현재 HEAD에서 새로 실행했다는 뜻이 아니다.
- **L226.1 — 안쪽 helper 표시만으로 바깥 fixture의 실패 줄까지 건너뛰지 않는다.** `newUIShutdown`·`uiExitFixture`와 같은 준비 대기 래퍼에도 `t.Helper()`가 필요하다. 같은 형태의 `awaitScopeResponse`도 표시한다 (`cmd/theora/ui_lifecycle_contract_test.go`, `cmd/theora/console_chat_scope_test.go`). 교훈 자료는 임시 재현을 기록하며, 이 위키는 다시 실행하지 않았다.

## 포털 계정과 응답 투영 ([[providers-and-accounts]])

- **L18008.0 — 공통 행과 외부 응답은 같은 계약이 아니다.** `consoleAccount`의 `portal` 필드는 설정의 계정 행에 있지만, `consoleQuotas`는 필요한 필드만 새 행으로 구성해 `/api/quotas`에 내보낸다 (`cmd/theora/console_accounts.go`, `cmd/theora/console_settings.go`). 교훈 자료는 포털 필드가 양쪽에 있다고 가정한 문서와 형제 설명을 실제 투영에 맞게 수정했다고 기록한다. 이 위키는 검사를 다시 실행하지 않았다.

## 실패 판단과 새 실행 ([[fresh-attempt]])

제공된 리뷰 자료의 수정 쌍을 현재 코드와 대조했다. 아래 검사 결과는 자료의 서술이며 이 위키는 다시 실행하지 않았다. 실패 선택이 판정에서 재시도·분할로 줄어든 뒤의 교훈은 맨 아래 "재시작·실패 선택·Git 저널 축소" 절에 있다.

- **L17119.0 / L17934.0 / L17947.0 — 종료 근거와 현재 설정·요청 존재는 다르다.** 당시 gate/review의 round 판정을 `attempt_end`에 고정하고 원문을 검증하는 것이 수정이었다. `attempt_end` 기록은 `core/engine/attempt.go`의 `rounds`에 남아 있지만, 과거 소진 blocked를 보완해 요청을 만들던 `attemptAdviceRound`·`QueueAttemptAdvice`는 `cleanup-engine-restart`의 실패 선택 축소로 사라졌다(소진 실패가 blocked가 아니므로 보완할 대상이 없다). 남은 원칙은 종료 사실을 원천에서 고정하고 오늘의 설정으로 재분류하지 않는 것이다.
- **L17119.1 / L17119.2 — 자식이 읽을 근거와 자식의 수명은 부모가 보장해야 한다.** history에 gate 참조를 적는 것만으로 자식의 `read_output` 권한이 생기지 않는다. `advisorOutput`(`core/engine/advisor_output.go`)은 실패 판단의 유효 source와 같은 실행의 주 gate를 확인해 원문을 제공한다. 자식 결과 저장 거부 시 `closeAdvisorError`·`Store.FailAdvisor`는 열린 행에 종료와 사용량을 기록하되 이미 확정된 결과를 덮지 않는다 (`core/engine/advisor_end.go`, `core/store/advisor.go`). 일반 결정·질문의 격리는 유지된다.
- **L17406.0 — 정지 관측과 job 수거 사이에 새 start가 들어올 수 있다.** 당시 수정은 `choiceReturned`·`choiceStart`가 source와 종료 job 세대를 보존하고 새 명령의 권한을 재검사하는 것이었다. 그 재입장 제어(`core/engine/attempt_choice.go`)는 `cleanup-engine-restart`에서 지워졌고, 지금은 정지된 선택 작업이 `ErrTaskInputStopped`로 interrupted가 되고(`returnAttempt`의 `answerExecution`) 다음 시작의 `resume`이 `PendingAttemptChoice`로 같은 source를 다시 잡는다.
- **L17890.0 — attempt 번호는 실행 신원이 아니다.** reopen/retry 뒤 같은 번호로 옛 대화·계획·캐시·round를 읽을 수 있었다. `Store.Runs`의 명시 attempt 조회가 최신 reopen 경계(당시는 retry도)를 적용하고 `loadModelTurn`이 현재 실행 자료만 쓴다 (`core/store/runs.go`, `core/engine/model_turn.go`; 이전 attempt 대화를 잇는 `bindTalk`는 사라졌다). 전체 tree 이력 조회와 같은 실행의 interrupted prepare는 별도로 유지한다.
- **L17934.1 — 준비 단계 설명을 활성화 뒤 현행 규칙으로 남기지 않는다.** 모델 회전·분할을 켤 때 기능 소유 절만 고치면 형제 DESIGN 절에 비활성 설명이 남을 수 있다. 자료는 `docs/core/design/08-providers.md`·`docs/core/design/12-roles.md`의 설명을 활성 소비 규칙과 대조했다고 기록한다. 위키도 계획과 현재 코드를 구분해야 한다.

## 결정 원천과 화면 문맥 ([[decision-view]])

- **L17010.0 — 읽기 불변성은 조건을 일으킬 실제 자료로 관찰한다.** 빈 방과 임의 note만으로는 질문 해소나 읽음 쓰기를 검출하지 못한다. `cmd/theora/console_decisions_contract_test.go`는 미답 사람 질문과 unread Task 턴을 준비하고 목록·상세 조회 전후 질문과 원천 행을 비교한다.
- **L17221.0 — 검증과 소비의 이름 해석을 맞춘다.** JSON 디코더의 Unicode 접기와 `ToLower`가 같다는 가정은 틀렸다. `core/agent/decision.go`의 공통 참조 검증은 `EqualFold`를 써 부모·lane 결정과 검토 질문의 원시 참조 검증을 일치시킨다.
- **L17268.0 / L17424.0 — 숨은 요소의 오프셋은 보관할 위치가 아니다.** `54-decision-tab.js`는 숨은 패널 재그리기를 미루고, `55-decision-list.js`와 `table.js`는 실제 가시성을 확인한 뒤 위치를 측정한다. 조회 성공·실패와 재노출이 같은 경계를 지난다.
- **L17424.1 — 복귀 대상과 새 탐색의 명시 대상은 다르다.** 목록의 `returnSeq`를 모든 Task 주소로 전파하면 다른 Task가 이전 D를 상속한다. `02-route.js`의 `taskAddress`는 명시 D만 받고 목록은 복귀용 신원을 따로 보관한다. 교훈 자료의 검사 결과를 이 위키가 다시 실행한 것은 아니다.

## 제스처 새로고침과 포커스 ([[console-mouse-gestures]])

이 절의 항목은 복원하지 못했다. 현재 동작은 [[console-mouse-gestures]]와 [[console-pull-refresh]]에 있고 교훈 원문은 git 이력의 이전 판본에 있다.

## Git 게시와 회귀 테스트 경계 ([[git-and-publishing]])

- **L268.0 — 등록 순서는 완료 순서가 아니다.** Goal update로 최종 검토 뒤에 등록된 Task가 실제로는 검토 수정 commit보다 먼저 병합될 수 있다. issue 닫기 문구는 `core/engine/goal_issue.go`에서 `latestGoalMerge`의 조상 관계 판정을 재사용한다. 교훈 자료는 성공·닫기 실패 양쪽의 실제 닫기 인자를 검사했다고 기록하며, 이 위키는 테스트를 다시 실행하지 않았다.

- **L14300.0 / L14318.0 / L14373.0 — 회귀 테스트는 실제로 실행되고 요구를 단언해야 한다.** 링크 fixture가 부모 디렉터리와 바깥 저장소를 잘못 가정해 전 플랫폼에서 skip되거나 실패했고(`core/gitops/smoke_fixture_test.go`, `cmd/theora/project_clone_contract_test.go`), path 대상의 목록 단언이 add와 같은 절대값(빈 목록)이라 Linux에서 틀렸다. 링크 생성 실패는 probe 링크까지 실패할 때만 skip하고, 목록은 호출 전후 동일 비교로 단언하며, 링크 없는 `file` 행을 더해 권한 없는 플랫폼에서도 거부 경계가 실행된다. 잘못된 객체 ID 테스트는 PATH를 비워도 `Repo`에 저장된 실행 파일 경로가 남는다는 사실을 놓쳐 `commitID` 제거를 검출하지 못했으므로, 실행 파일을 없는 경로로 지정하고 사전 거부와 실행 오류를 구분한다. 자료에 따르면 Linux 실행은 그 환경에서 확인되지 않았다.
- **L14349.0 — 최종 전환 뒤 중간 계약 문장이 DESIGN에 남지 않게 한다.** §11·§13의 독립 설명이 엔진 ref 게시·landing 보존·이전 hosting 조건을 계속 적고 있었다. 해당 정본 문장을 직접 고쳐 단일 upstream 게시, 모르는 `project.landing` 키 제거, `GitHubRepo` 선판정과 `not_github`를 적었다.

## 구현 명령·Task Git 상태 ([[implementer-commands]], [[task-git-state]])

`free-commands`의 `task-git-state`·`command-setting`·`drop-task-approval`·`drop-command-records`·`goal-review` 검토에서 나온 교훈이다. 검증 실행 결과는 교훈 자료의 서술이며 이 위키가 다시 실행하지 않았다. **아래 중 abort 의도·prepare 이동 note를 다루는 L14893.0·L14911.0의 코드(`sourceAbortState`, `cleanCaptureAbort`, `findCaptureAbort`, `validateCaptureEntry`)는 `cleanup-engine-restart`가 Git 의도 저널과 함께 지웠다. 지금 코드에서 유효한 것은 일반 원칙과 L15187.0의 `readTaskState`다** ([[task-git-state]]).

- **L14893.0 — 같은 abort 앞뒤 상태를 새 전이로 취급하지 않는다.** `core/engine/capture_sync.go`의 `sourceAbortState`는 각 note에 최종 디스크 상태를 적용한 뒤에도 뒤따르는 같은 abort의 전 상태를 새 capture 전이로 읽어, 중단을 반복하면 정상 tree를 이상 상태로 판정했다. 상태 해석 소유 지점에서 직전 검증된 동일 의도와 그 결과 상태를 함께 비교하게 고쳤고, `validateCaptureEntry`와 prepare의 `sourceTransitions`가 같은 경계를 쓴다. 동일 반복 뒤의 다른 HEAD·`MERGE_HEAD`는 거부하고 현장을 보존한다.
- **L14911.0 — 효과 없는 prepare 중단이 앞선 abort 탐색을 끊지 않는다.** `cleanCaptureAbort`가 최신 run의 stage 연속성만 근거로 삼아 빈 prepare가 한 번 중단되면 유효한 capture abort 탐색을 멈췄고 정상 source 이어받기가 막혔다. 기록 선택 위치(`findCaptureAbort`)가 prepare의 실제 tree 이동 note가 있는지(`prepareTreeRecorded`)를 대조하고, 없으면 앞선 abort 의도를 계속 찾는다. `cleanAdoptSource`를 공유하는 제자리·번호 변경 경로가 모두 해당한다.
- **L15187.0 — 진행 중 작업 신호 하나가 그 작업 전체를 대표하지 않는다.** `core/gitops/task_state.go`의 `readTaskState`가 `CHERRY_PICK_HEAD`만 보고 `--no-commit` 다중 cherry-pick의 sequencer 상태를 놓쳐 capture를 허용했다. `sequencer`의 존재와 내용을 같은 해시 방식으로 목록에 더했고 `TaskState`·`TaskMoveState`와 엔진의 제출·재진입·이동 경계가 함께 고쳐진다. 불일치 시 capture·push 없이 현장을 보존하는 것이 계약이다.
- **L15022.0 — 사람에게 가는 입력 오류도 선택 언어로 번역한다.** limits 검증(현재 `cmd/theora/console_limits.go`의 `limits`, 당시에는 `console_write.go`)이 `run_idle_timeout` 오류를 영어 원문으로 돌려줬다. 누락/null과 파싱 실패·비양수의 두 반환 경로를 합쳐 `lang.Current()` 번역을 적용하고 `core/lang/<code>/settings.json`에 네 언어를 더했다. 설정 writer의 내부 오류와 일반 JSON decode 오류는 별도 경계라 바꾸지 않았다.
- **L15086.0 — 기능을 폐지하면 일반 설명 문장도 같이 고친다.** `docs/core/design/07-agent.md` §7.3의 일반 run 설명이 폐지된 사람 승인 경계를 남겼다. 도구 표와 전용 설명만 동기화한 것이 원인이었고, 남은 승인 대상이 비서임을 명시했다. 아직 존재하는 슬롯(§15.4)은 후속 Task 범위로 유지했다.
- **L15144.0 / L15155.0 — 과거 요청 제외는 한 조건식을 모든 조회가 공유하고, 행마다 전체 note를 다시 훑지 않는다.** 당시 `core/store/maestro_status.go`의 `HumanMaestroNotices`가 Task 전체의 넘김 bool과 선택된 run의 현재성만 보고 과거 명령 요청의 연결을 놓쳤다. 공통 조건 `noTaskCommandSQL`이 `MaestroHandedOver`·`MaestroHandover`와 사람용 알림 조회에 같이 쓰였다(이 파일과 함수는 이후 조율자 제거로 사라졌고 아래 일반 원칙만 남는다). 처음 구현은 run id를 JSON에서 비교해 알림 행마다 전체 note를 탐색했으므로(DESIGN §5 상관 조회 금지), Goal·Task 범위의 runs와 run별 note 인덱스 결합으로 후보를 먼저 거르게 바꿨고 일반 알림에서는 이 판정을 생략한다. 자료는 `EXPLAIN`이 `SCAN`에서 인덱스 검색으로 바뀌었다고 적는다.

## 구현 판단 기록·후보 도구·스킬 ([[implementation-decisions]], [[agent-assets]])

`decide-and-record`의 `decision-record`·`candidate-save`·`candidate-use`·`asset-review`·`asset-publish`·`scope-by-decision`·`goal-review` 검토에서 나온 교훈이다. 검증 실행 결과는 교훈 자료의 서술이며 이 위키가 다시 실행하지 않았다.

- **L14976.0 — 디렉터리 판정은 mode 전체로 한다.** `inspectAssetPath`가 `IsDir`만으로 일반 디렉터리를 인정해, `ModeIrregular`가 결합된 Windows junction을 받아 후보 소유 루트를 벗어날 수 있었다. 공통 `assetModeAllowed`(`core/agent/assets.go`)가 mode 전체를 보고 `matchAsset`의 디렉터리 순회에도 적용된다. 저장·계약/홈 충돌·기존 후보 재사용·note 실패 정리가 모두 이 경계를 쓴다. 실제 링크 fixture는 `core/agent/boundary_test.go`에 있고 자료는 Windows 실행에서 링크 mode `?rw-rw-rw-`를 관찰했다고 적는다.
- **L15054.0 — 미완성 표식은 위치까지 포함해 차단한다.** `.asset-` 접두 이름이면 어디서든 접근을 막아 완성된 도구 안의 정상 파일(`.asset-config.json` 등)까지 거부했다. `assetStageParent`/`assetStagePath`(`core/agent/asset_paths.go`)가 `writeAsset`이 실제로 staging을 만드는 위치(`tools/<name>` 또는 `skills/<role>/<name>` 바로 아래)만 막고, `{assets}`·`{tools}` 읽기·목록·argv·홈 도구가 같은 검사를 쓴다.
- **L15084.0 — 재진입 복원은 진입 분기가 아니라 진입 전체 앞에 둔다.** manifest 복원이 `selectLaterEntry` 안에만 있어 코드 예산 승인 뒤 재진입 등 다른 길이 후보 없이 검토했다(예산 승인 뒤 재진입 길은 이후 `drop-budget-answer-reentry`에서 없어졌다). 당시 `selectRestartEntry`(`core/engine/restart_stages.go`)가 모든 분기 앞에서 `loadAssetCapture`를 불렀다. 이 파일은 지워졌고 지금은 재시작이 capture부터 다시 하므로 새 capture가 고정 결과로 교체한다([[task-lifecycle]]).
- **L15284.0 — 보존할 판본의 identity와 현재 후보의 identity는 다르다.** `reviewAssetNotes`(`core/engine/asset_review.go`)가 digest까지 중복 키에 넣어 같은 작성자의 수정 전 후보가 최종 게시 대상에 남았다. owner/kind/role/name의 마지막 note로 교체하게 했고 부모 이어가기·합류 lane의 skill/tool에 모두 적용된다. 과거 후보·snapshot 파일은 보존한다.
- **L15284.1 — 최초 검토가 받은 고정 자료는 후속 수정 검토에도 이어진다.** `goalFixReview`가 findings 설정만 하고 최초 Goal 검토의 관련 Task 자료를 연결하지 않아 지적한 후보가 수정 검토 입력에서 사라졌다. `goalReviewAssetFiles`로 수집 책임을 분리해 최초·수정 검토가 공유하고, 현재 수정 후보와 역사 자료의 읽기 루트만 합치되 게시용 manifest는 분리한다 (`core/engine/goal_assets.go`).
- **L15151.0 — 후보를 먼저 고르고 그 뒤에 이력을 읽는다.** `publishAssets`가 완료 Task의 전체 대화와 소비된 snapshot을 매 tick 읽은 뒤 요청을 판정했다. `Store.PendingAssetRequests`(`core/store/asset_requests.go`)가 요청과 후보별 결과를 먼저 선별해 tick과 reset이 그 결과만 소비한다. 모두 소비된 요청은 snapshot·잠금 전에 제외된다.
- **L15151.1 — 파일이 있다는 것은 영속 결과가 있다는 것이 아니다.** 게시 테스트가 홈 파일 존재만 확인해 결과 note 기록과 done 전 소비 금지를 검증하지 못했다. `TestAssetPublication`이 결과 note의 후보 index, 검토 candidate·manifest·done commit, 중복 방지, done 전 요청의 reset/tick 미소비를 단언한다. 자료는 결과 note 쓰기 제거 변이가 `asset results: [], want [published]`로 실패함을 확인했다고 적는다.
- **L14976.1 / L15024.0 / L15084.1 / L15134.0 — 약속이 깨지면 실패하는 구조로 테스트를 짠다.** 입력 검증과 완료 뒤 note 실패만 보면 staging 쓰기·rename 실패가 비어 있었고(`writeAsset`/`writeAssetFiles`에 실행별 쓰기·rename 경계를 주입해 두 실패가 기존 후보 보존과 성공 note 부재를 단언), reset 직후 파일 완결을 같은 호출 재처리가 가렸고(`checkDecisionReset`이 reset 직후 상태를 먼저 단언), PASS·대화 재사용 제한을 제거해도 통과하는 후보 변경 테스트였고, `missing_check` 사례가 pass 사례를 그대로 실행했다(실제 누락 제출의 검토 입력과 base tree 미생성을 단언). 모두 정상 경로가 비정상 경로를 대신 통과시키는 구조가 원인이었다. 자료는 각 변이를 임시로 넣었을 때 해당 단언이 실패하고 원복 뒤 통과했다고 적는다 (DESIGN §3.3).

## 채팅 대기 ([[chat-standby]])

- **L16049.0 — Task admission을 떼어 내면 채팅 자신의 재시도 제어도 같이 사라진다.** 채팅 시작에서 전역 `canStart`를 뺀 뒤 `core/engine/designer.go`의 `startDesigner`가 `PauseDesignQueue`만으로 자기 실패 턴의 재선발이 막힌다고 가정했다. 그러나 `core/store/design_delivery.go`는 미완료 run에 연결된 턴을 일부러 계속 후보로 삼아, unavailable·계정 소진·rejected 뒤 같은 턴이 즉시 다시 요청됐다. 저장 계약은 바꾸지 않고 원인 경계에 대화별 `chatWait`를 두었다. `provider.go`의 실제 요청 관측과 `designer.go`의 agent 수준 거부가 대기를 기록하고, `designer_stop.go`의 수거가 `chatMu` 소유자에게 넘기며, `startDesigner`가 그 턴에만 조건을 적용한다. 일반 입력·결정 답이 같은 경로다(반복 incomplete는 이후 자격 거절이 아니라서 이 경로에서 빠졌다, 아래 L174.0). 자료에 따르면 수정 전 여섯 행이 즉시 재요청으로 실패했고 수정 뒤 `TestChatStandby`가 통과했다. 이 위키는 실행하지 않았다 ([[chat-standby]]).

## 자격 거절과 요청 거부의 경계 ([[providers-and-accounts]], [[chat-standby]])

- **L174.0 — 인증 대기를 일으키는 입력을 가정한 테스트는 분류를 좁히면 틀린다.** `core/engine/contract_compare_test.go`의 `caseCompareAuthModels`는 종료 경로(implement-finish·review-finish)의 자격 대기를 반복 `incomplete` 응답으로 일으킬 수 있다고 가정했는데, 반복 incomplete가 `internal_error`가 되면서 기대한 `provider_rejected`가 나오지 않았다. 자료에 따르면 fixture를 실제 자격 오류인 401 `ErrProviderRejected`로 바꾸었고, 요청 observer가 먼저 만든 인증 대기를 지운 뒤 `fail`을 호출해 `authNotified`의 조기 반환으로 종료 경로 검증이 사라지지 않게 했다. 기존 paused 및 `authRole()==arm` 모델 사슬 단언은 유지됐고 같은 원인의 다른 기대는 검색으로 더 찾지 못했다고 한다. 분류 규칙을 바꾸면 그 규칙을 "입력"으로 쓰던 형제 테스트(`caseCompareAuthModels`, 채팅 대기 행)를 함께 찾아야 한다.
- **L174.1 — 훅이 분류하지 않은 4xx의 기대 타입도 같은 규칙을 따른다.** `core/claude/contract_claude_authentication_test.go`의 `checkClaudeHeadersAndRejection`이 HTTP 400을 `ErrProviderRejected`로 기대했으나 후보 동작은 `ErrRequestRejected`다. 기대 타입을 `ErrRequestRejected`로 고쳤고 401 자격 거절 사례의 기대는 유지했다. 자료에 따르면 `Status`, `Body`, 호출 1회, 접근·refresh 토큰이 `Body`·`Error`에 나오지 않는다는 단언은 모두 보존했고 production 변경은 필요하지 않았다. 두 항목 모두 allowed 밖 테스트 경로를 Task input 승인과 결정 기록으로 넓혔다고 자료는 적는다. 이 위키는 테스트를 실행하지 않았다.

## 채팅 입력부 ([[console-chat-composer]])

- **L14544.0 — 가변 열이 고정 요소의 예산을 먼저 가져가게 두지 않는다.** PC 입력 grid가 작성 열 최소 폭을 0으로 두고 프로젝트 열을 `auto`로 두어 긴 프로젝트 이름이 작성 공간을 소진했다. 당시 `38-design.css`의 `--entry-min`이 고정 첨부·동작·수정 제어, 간격, textarea·모델의 최소 몫을 작성 열 하한으로 확보해 프로젝트·모델 트리거가 먼저 줄어들게 했다. 이후 입력부가 두 상태 grid로 바뀌어 그 변수는 없고, 지금은 작성 열 `minmax(28px,1fr)`·프로젝트 `minmax(0,auto)`·모델 `min-width:0`이 같은 원칙을 맡는다. 자료는 시각 배치를 실측하지 않았다고 적는다 ([[console-chat-composer]]).
- **L14774.0 — 모드가 같다는 것이 현재 DOM이 초기화됐다는 뜻은 아니다.** `24-models.js`의 `syncModelMode`가 controller 모드만 비교해 대화 이동·새 대화·재진입으로 교체된 새 입력부에 오른쪽 공간 예약을 적용하지 않았다. 마지막으로 초기화한 menu(`modelModeMenu`)와 비교해 새 DOM마다 예약·숨김을 다시 적용한다. 자료는 이 비교를 제거하면 예약 단언이 실패함을 확인했다고 적는다.

## 설계 발행 제거 뒤의 선언 정리 ([[git-and-publishing]])

- **L18313.0 — 소비자를 지우면 그 소비자가 쓰던 인터페이스 선언도 함께 본다.** 설계 발행 경로를 지우고도 `core/engine/git_contract.go`의 `Git` 인터페이스에 호출 없는 `PrepareGoalDesign` 선언이 남았다. 선언을 지웠고, 구현 `Repo.PrepareGoalDesign`은 `CherryPickWiki`(`core/gitops/wiki.go`)가 직접 쓰므로 남겼다. 호출이 없는 선언과 아직 쓰는 구현을 구별한 것이다 ([[git-and-publishing]]).
- **L18282.1 — 승인된 범위 밖 변경에는 승인과 별도로 결정 기록이 필요하다.** 허용 범위 밖 테스트 파일 변경이 승인만 받고 기록되지 않아, 승인 범위의 파일 목록을 담은 결정을 뒤늦게 남겼다. 이 위키는 그 결정 기록을 읽을 수 없어 내용은 확인하지 못했다.

## 저장소 정리: usage 표와 지운 상태의 소비자 ([[usage-table]], [[domain-tables]], [[storage-sqlite]])

`cleanup-store`의 교훈이다. 아래 검사 결과는 교훈 자료의 서술이며 이 위키는 다시 실행하지 않았다.

- **L18405.0 — 정리 Task는 기존 표현을 재사용해 순감소로 끝내야 한다.** 새 `usage` writer가 저장소 안에 이미 있는 표현(`SampleUsage`·행 조회 보조)을 쓰지 않고 전용 타입·변환 함수·시나리오별 준비 반복을 더해 diff가 +198행 순증가가 되었다. 지금 `core/store/usage.go`는 owner 재귀 CTE와 `json_each`를 쓰는 `INSERT … SELECT` 한 문장(`insertEventUsageSQL`)이 응답·시도·갱신 행을 모두 만든다. 자료는 후보 diff가 순감소로 바뀌었고 설계 예산보다 작은 이유는 의존 Task가 `model_usage.go`를 이미 줄였기 때문이라고 기록한다. 같은 원인이 엔진 테스트에도 있어 판정 행 테스트를 기존 표(`caseJudgeOutputUsage`)에 합쳐 중복 준비를 없앴다.
- **L18405.2 — 리팩터된 기록자의 분기는 실제 호출 경로에서 확인한다.** 엔진 판정 행 테스트가 `codex:chat` 설정만 준비해 `judgeRecord`의 `IsJev()` → `Cost(input)` 분기를 지나지 않았다. 기존 표에 Jev 설정 차원을 더해 `estimated_usd`가 비용 계산값과 같은지 같은 단언으로 본다. 자료는 그 분기를 무력화한 변이에서 Jev 행만 실패했다고 적는다.
- **L18440.0 — 여러 사실을 열 하나로 줄이면 쓰는 쪽과 집계하는 쪽이 그 값의 의미를 함께 정해야 한다.** 판정 행 `provider`를 `settings.Provider`로 쓰면 로컬 서버(`Provider="typesafe"` + URL)도 `typesafe`로 저장돼 무료 호출에 비용이 붙었다. 이전 집계는 `ModelID()`의 `local:` 접두로 구분했다. `judgeRecord`가 `strings.Cut(ModelID(), ":")`의 접두를 쓰고 `model`은 `settings.Model`로 남긴다. 실제 `judgeCall` 경로로 provider `local`·`estimated_usd` NULL·TypeSafe 행 0을 검사하는 로컬 서버 케이스를 엔진 계약에 더했고, 저장소 fixture는 writer가 쓰는 값만 쓴다. 집계는 여전히 `provider='typesafe'` 기준이다 (`core/engine/judge_usage.go`, `core/store/usage.go`).
- **L18440.1 — 저장 단위를 바꿀 때 fixture 편의를 위해 기대값을 바꾸지 않는다.** `judge_usage` 행 하나가 호출 다섯 번이던 경우를 `usage` 행 하나로 바꾸며 두 프로젝트의 요약을 구분하던 requests 7과 99가 모두 1로 붕괴했고 기대값을 1로 바꾸었다. fixture를 호출 수만큼의 행(7행, 99행)으로 준비하고 기대값 7을 되돌렸다(`cmd/theora/usage_api_test.go`). 다른 프로젝트를 읽으면 99가 나와 실패한다.
- **L18440.2 — 지운 상태의 소비자(화면 문구·번역·fixture)를 함께 정리한다.** 서버가 `unknown_n`을 보내지 않게 됐는데 사용량 분석 화면이 `m.unknown_n??0`으로 "미확인 0"을 항상 보여 주었다. 화면 문구를 "확인 n/N · 미제공 · 자료 이상"으로 바꾸고, 생산자가 없는 `unknown` 사유 이름과 네 언어 `usage.json`의 키를 같이 고쳤다. 로그 요약(`console_log_summary.go`)이 여전히 쓰는 `log.json` 키는 남겼다 ([[usage-analysis]]).
- **L18440.3 — 공용 뷰로 묶을 때 쓰지 않는 필드와 틀린 주석을 남기지 않는다.** `usageReport.judge` 설정 포인터는 값만 넣고 읽는 곳이 없었고 타입 주석의 빈 값 조건도 틀렸다. 필드와 임포트를 지우고 "TypeSafe 행이 없는 Goal은 빈 cost"라는 실제 동작으로 고쳤다 (`cmd/theora/console_usage.go`).
- **L18440.4 — 무관한 문자열 상수의 재포맷은 diff 잡음이다.** `cache_stats.go`를 다시 쓰면서 참조가 없는 `runsCacheAdd` 문자열의 들여쓰기까지 바꾸어 원래 판본으로 되돌렸다. 지금 `cache_stats.go`의 실제 변경은 `CacheStats` SQL과 `cacheCostRows`·`cacheHitResults` 상수뿐이다.
- **L18440.5 — 아직 살아 있는 표의 동작 검증은 삭제 Task가 오기 전까지 지우지 않는다.** 읽기 이전 Task가 `judge_usage` fixture를 `usage` 행으로만 바꿔 아직 쓰이던 `AddJudgeUsage`의 `run_id` NULL·`error` 보존 확인을 지웠다. 자료는 그 확인을 되살렸다고 적는다. 이 표와 writer는 이후 `drop-old-usage-stores`에서 사라졌다.
- **L18500.0 — 좋은 조건이 전체 집계 서브쿼리를 줄여 주지 않는다.** `designTurns`가 턴 조건이 좋으니 `usage` 전체 `GROUP BY` 조인도 좋다고 가정해 매 조회마다 모든 run의 사용량을 물질화했다. `designTurnColumns`를 `run_id=t.run_id` 상관 SUM으로 바꾸고 단건·채팅 경로의 계획이 `usage_run`을 쓰는지 확인하는 검사를 두었다(`core/store/contract_design_turns_test.go`). 전체 집계가 의미인 `AttemptLedger`·`RetroMetrics`는 그대로다.
- **L18527.0 — 지운 표를 가리키는 죽은 항목을 남기지 않는다.** 사용량 패널이 `70-screen.js`에서 지운 `judge_usage` 표를 갱신 신호로 여전히 구독했고 `console_rows_test.mjs`의 겹친 읽기 테스트도 일어날 수 없는 그 신호를 넣었다. 구독 목록에서 지우고 테스트 입력을 실제 표(`quota_observations`)로 바꿔 겹친 읽기 합류 단언을 유지했다. 판정 기록은 이미 구독하는 `usage` 신호로 갱신된다. 범위 밖 벤치마크의 같은 전제는 후속 항목으로 남겼다고 자료는 적는다.

## 엔진 정리: 캐시 유지 워커 삭제와 마지막 정리 검토 ([[roles-and-agent-loop]], [[worktree-build-cache]])

`cleanup-engine`의 `cache-refresh-bounded`와 `goal-review` 검토에서 나온 교훈이다. 아래 검사 결과는 교훈 자료의 서술이며 이 위키는 다시 실행하지 않았다.

- **L18641.0 — 지우는 워커와 무관한 테스트 사례라는 가정은 남는 경로에서 깨진다.** `syncTaskCaches` 워커를 지우며 `core/engine/contract_cache_refresh_test.go`의 `"tool kept"` 사례까지 함께 삭제했다. 그 사례는 implement 도중 submit 도구 실행(`core/engine/submit_scope.go`)이 `core/agent/loop.go` `executeCall`의 `keepCache` 구간에서 만드는 in-run Refresh와, 그 응답이 `runCacheSnapshot.read`→`applyRefresh`를 거쳐 다음 라운드의 캐시 판정(`hit_5_60`·유지 토큰·gap 301)의 기준이 되는 경로를 지키는 테스트였다. 두 경로는 워커가 지워진 뒤에도 남는다. 삭제한 사례를 원래 기대값(`hit_5_60`, 9000, refreshes 1, Refresh 기록의 `Usage.Input==10000`·`Cache.Result==""`)과 함께 되살렸고(`cacheHistoryClock`·`cacheSubmitGit`·`advanceCacheRead`) `applyRefresh`의 응답 갈래(`RefreshRequest`·`RefreshTarget`·`RefreshAt` 설정)를 일시적으로 끄면 `RoundCache/tool_kept`가 `want result=hit_5_60 kept=9000 gap=301`로 실패함을 확인했다고 자료는 적는다. 워커가 만든 Refresh를 기대하던 `"round kept"` 사례는 지운 채로 두었다. 규칙은 "지키는 production 코드가 남아 있는 테스트는 지우지 않는다"이다 — 이전 `L18254.0`의 "동작 단위" 원칙과 같은 뿌리다.
- **L18641.1 — 남은 사례의 입력을 편의를 위해 바꾸지 않는다.** 복원하는 동안 `"no ttl judgment"` 사례의 구현자 응답에서 `Known.CachedInput`이 빠져 "알 수 없음" 응답으로 바뀌어 있었다. 원래 입력(`Usage{Input:10000, CachedInput:0, Output:3}`에 `Known` 세 값 참)으로 되돌리고 공통 `CacheTTL` 5m·Usage를 먼저 정한 뒤 이 사례가 `CacheTTL`·`CachedInput`만 비우는 구조로 두었다. 기대값(`gap_5_60`, `Kept=false`, gap 301)은 그대로다.
- **L18641.2 — 명시적 삭제 요청과 다른 설계 문장이 어긋날 때는 동작을 고치지 않고 후속 보고로 남긴다.** 설계 문장 "사람 답 대기는 `continueAnswerWait`가 유지한다"는 워커 삭제 뒤에도 그대로 성립한다고 가정했지만 `core/engine/answer_wait.go`의 `continueAnswerWait`는 엔진 재시작으로 in-run 대기가 이어질 때만 `startCache`를 부른다. 슬롯을 내놓은 `Paused`/`AnswerWait`에서는 `readAnswerCandidates`가 답을 기다릴 뿐 캐시를 유지하는 주체가 없다. Task의 명시 요청이 워커 삭제였으므로 production은 그대로 두고 후속 보고로 남겼다. 대기당 상한(공용 `keepCache`/`affordsRefresh`와 `cache refresh stopped: cost cap`)은 `contract_chat_cache_test`의 cost cap 사례가 계속 지킨다.
- **L18692.0 — 지운 실행 종류를 가리키는 읽기 쪽 필터와 주석도 같은 Goal에서 지운다.** `core/engine/budget.go`의 `currentAttemptRuns`가 attempt별 run을 모으면서 `run.Stage != "maestro"` 조건과 조율자 주석을 남겨, 하네스의 "호환 코드 없음"(옛 자료 판독 금지)과 코드와 어긋나는 주석 금지를 어겼다. 필터를 기대했던 전제("stage `maestro` 행이 섞여 들어온다")가 `core/store/schema.sql`의 stage CHECK에서 `maestro`가 빠진 뒤 더 이상 성립하지 않았다. 조건과 주석을 지웠고 같은 원인의 `endedMaestro` helper 이름을 `endedRun`으로 바꿨다. `git grep -i -E 'briefer|maestro|switch_on_merge|runtime_packet'`로 core·cmd의 비테스트 코드에 남은 곳이 화면 용어 번역과 과거 이력 문자열뿐임을 확인했다고 자료는 적는다(이 위키는 현재 검색으로 같은 결과를 확인했다: `core` 생산 코드에는 보고자·조율자 식별자가 없고 `core/lang/en/board.json`의 번역 항목만 남아 있다).
- **L18692.1 — 의존 방향표의 예외는 그 예외를 만들던 호출이 지워지면 함께 지운다.** `go-build-env`가 `core/agent/task_command.go`의 `config.GoBuildArgs` 호출을 지웠는데도 "agent→config는 GoBuildArgs 준비 한 용도"라는 허용이 정책 표와 그 표를 검사하는 사례에 남아 있었다. 단일 소유 지점인 `core/policy/source_contract_test.go`의 `allowedCoreImport`에서 `core/agent`의 허용 목록에서 `config`를 지웠고 `core/policy/contracts_test.go`의 `agent_config` 사례를 `forbidden import` 거부 행으로 바꿨다. 이 Task의 allowed paths에 `core/policy/`가 있어 후속이 아니라 이 자리에서 처리했다. 자료는 `go list`로 `core/agent`가 `core/config`를 import하지 않음을 확인했다고 적는다.

## 엔진 테스트 멈춤 감지 ([[engine-test-stall]])

- **L18823.0 — 변경 없는 후보는 Task 요구를 하나도 채우지 못한다.** `engine-test-stall/fixture-bubble`의 첫 시도는 후보 diff가 비어 있어(`core/engine/fixture_gate_test.go:17`의 `t.Deadline` 의존이 그대로) 마감 제거·반복 판정·bubble 판별·진입점 변환·skill 문서 요구가 모두 구현되지 않은 채였다. 이후 run 18827에서 `fixture_gate_test.go`의 마감 제거, `fixture_test.go`·`fixture_stall_test.go`의 활동 계수와 Cleanup 판별, 각 테스트의 독립 leaf bubble 진입점, 혼합 부모·간접 테이블·소켓 정리, skill 안내가 들어갔다고 자료는 적는다. 자료는 필수 checks가 통과했고 일시 probe 네 개가 시간 마감 없이 지정된 실패를 재현했다고 적으며 이 위키는 다시 실행하지 않았다. 현재 구조는 [[engine-test-stall]]에 있다.

## 반복 판정의 기억 키 ([[project-wiki]], [[engine-process]])

- **L18977.0 — 판정을 기억하는 키는 판정의 입력 전부를 덮어야 한다.** `cleanup-perf-verify/wiki-repeat-skip`의 첫 시도는 위키 시작 판정(`startWiki`)을 `(head, requests)` 쌍으로만 기억했고, 게시 대기 run이 있어서 시작하지 않은 판정까지 그 키로 기억했다. 그러나 이 판정은 게시 대기 run의 존재와 상태라는 세 번째 입력에도 달려 있다. 게시가 그 run을 올리거나 충돌로 `wiki_dropped`로 버려도 head와 `PendingWiki` 결과는 그대로여서, 잠금 때문에 게시가 미뤄진 tick에서 기억이 생기면 다음 tick에 버려진 Goal이 새 사서 run으로 돌아오지 않았다(DESIGN §16 반복 판정 예산과 [[project-wiki]]의 충돌 폐기 뒤 같은 Goal 재요청 계약). 현재 `core/engine/wiki.go`의 `startWiki`는 대기 run을 만나면 판정을 기억하지 않고 게시 job을 연다. 대기가 없고 완료됐거나 시작할 수 없을 때의 기억에는 `canStart`도 포함한다 ([[project-wiki]]). 자료는 `contract_wiki_publish_test.go`의 `conflict-after-lock` 행으로 실패를 확인했다고 적는다. 이 위키는 테스트를 다시 실행하지 않았다.

## 재시작·실패 선택·Git 저널 축소 ([[fresh-attempt]], [[task-lifecycle]], [[task-git-state]])

`cleanup-engine-restart`의 `failure-chooser`·`drop-task-retry`·`restart-from-capture`·`fresh-prepare`·`drop-git-journal`·`goal-review` 검토에서 나온 교훈이다. 아래 검사 결과는 교훈 자료의 서술이며 이 위키는 다시 실행하지 않았다. 코드 위치는 현재 파일에서 확인했다.

- **L18745.0 — 한 Task의 판독 오류가 엔진 초기화 전체를 막으면 안 된다.** 재시작 reset에서 선택 판독 오류가 그 Task에 격리되지 않고 Reset 전이로 넘어가, `checkAttemptTransition`(`core/store/tasks.go`)이 선택 전 소진 source를 가진 `Running→Ready` 일반 전이를 거부하면서 엔진 초기화가 실패했다. 당시 수정은 `resetRunningTasks`에서 Task별 오류를 경고만 남기고 다음 Task로 넘기는 것이었다. 이후 `restart-from-capture`가 Reset 전이와 그 판독 자체를 지워서, 지금 `resetRunningTasks`(`core/engine/reset.go`)는 `RunningTasks`마다 `interruptOpenRuns`만 하고 Task를 `running`으로 둔다. 선택 판독 오류는 시작 경로(`startTask`·`startReady`·`startPaused`의 `resume`)가 호출자에게 그대로 돌려줄 뿐 Reset을 시도하지 않는다. `checkAttemptTransition`의 거부는 남아 있어 선택 없이 소진 source가 지워지는 일반 전이는 여전히 막힌다 ([[fresh-attempt]]).
- **L18745.1 — 설계 동기화는 한 줄이 아니라 같은 계약을 서술하는 모든 줄이다.** `docs/core/DESIGN.md` §4.1의 소진 실패 줄만 고치고 받은편지함 행 목록(§19, 현재 `DESIGN.md` 241행 근처)에 폐기된 escalate·모델 순환 표현이 남아 있었다. 알림 이름을 `core/store/design_notices.go`의 `FailureChoiceNotices`와 `cmd/theora/cycle_notice.go`의 종류 `failure_choice`에 대조해 "실패 선택(재시도·분할) 알림"으로 고쳤다. 위키도 같은 계약을 말하는 형제 페이지를 함께 고쳐야 한다.
- **L18762.0 — 소비 표시는 새 대화로 복원하는 지점에서 되돌린다. 요청 경로에서 event를 스캔하지 않는다.** 재시작은 죽은 implement의 대화를 버리므로 그 run이 전달받은 Task 입력(`task_inputs.delivered_run`)을 큐에 돌려놓아야 한다. 처음에는 재전달 술어가 event를 훑어(DESIGN §16 요청마다 전체 스캔 금지 위반) 같은 attempt가 아닌 이전 입력까지 다시 전달할 수 있었다. 지금은 `Store.ReleaseTaskInputs(runID)`가 `delivered_run`만 되돌리고(`core/store/task_input_delivery.go`), 호출자는 `resume`(`core/engine/restart.go`) 하나이며 `attempt_choice` 분기가 아닐 때 마지막 root run이 implement이고 `succeeded`가 아닌 경우에만 부른다.
- **L18762.1 — 규칙이 메모리 구조물에 걸려 있으면 그 구조물을 지울 때 규칙이 사라진다.** "선택이 해제된 job 없는 `running` Task는 paused" 규칙(DESIGN §4.4)의 실행 지점이 `e.continued` 맵이었고, 맵을 지우면서 규칙도 사라졌다. 판정을 Task 행으로 옮겨 `stopIdleTasks`(`core/engine/task_stop.go`)가 `RunningTasks`를 돌며 job이 없고 선택이 해제된 Task를 `stoppedResult`→`applyCompleted`로 paused 처리한다.
- **L18762.2 / L18762.3 — 삭제 Task의 부수 정리.** (1) 삭제로 컴파일이 깨진 allowed 밖 테스트를 승인받아 치환하더라도 두 경로와 치환 내용(같은 `Transition`을 내는 `AttemptFailed`/`Interrupted`)을 결정 기록으로 남겨야 한다는 규칙은 L18282.1과 같다. (2) 유일한 production 소비자가 사라진 `attemptReturnEntry`와 호출자 없는 `reviewNotes`는 함께 지우고, 테스트 준비는 같은 판정을 하는 `resume`으로 옮겼다.
- **L18762.5 — 대조 실패는 값으로, 읽기 실패만 오류로 다룬다.** `resumeTree`(`core/engine/restart.go`)가 소유 확인을 `TaskState` 호출 뒤에 두어 `TaskState`가 돌려주는 대조 실패(등록·toplevel·branch 불일치)까지 "읽지 못함"으로 흘려, 일시 오류가 worktree 교체(salvage 뒤 삭제)로 이어지거나 반대로 불일치가 교체되지 않았다. 지금은 `Registration`이 돌려주는 등록 브랜치와 `.owner` 내용을 기록된 `a.branch`와 값으로 비교하는 `resumedTreeMismatch`를 `TaskState` 앞에 두어, 불일치는 `replaceResumedTree`로, `Registration` 읽기 실패는 오류로 남는다. 회귀는 `core/engine/contract_restart_test.go`의 `RestartOwnership`이다 ([[task-git-state]]).
- **L18785.0 — 삭제 범위는 줄 범위로 잡고, writer를 지우면 그것이 쓰던 note의 reader도 같이 지운다.** `recordSourceAbort`(writer)를 지우고도 `task_git_abort`/`source_abort` note를 해석하는 `sourceAbortState`·`applySourceAbort`·`matchesSourceAbort`가 남아 새 자료에는 절대 일치하지 않고 옛 DB note에만 반응하는 판독 코드가 되었다. 삭제 범위를 함수명 목록이 아니라 base의 줄 범위로 다시 잡았고, 같은 note를 읽는 `captureAbortNote`·`interruptedCaptureAbort` 등도 같은 원인이라 함께 지웠다. 지금 `core` 아래에 `task_git*`·`source_abort`·`sourceAbortState` 식별자는 없다.
- **L18878.0 — 열린 attempt는 항상 기록된 단계에서 이어간다는 규칙 하나가 분할을 놓쳤다.** `resumeEntry`가 run 행과 `pendingChoice`만 보고 판정해, 실패 선택이 분할로 이미 적용된 attempt(`AttemptSplit`이 `Running→Pending`, attempt 유지)와 중단으로 열린 attempt를 구별하지 못했다. 선행 Task가 끝나 `ready`가 된 원 Task가 죽은 worktree에서 capture부터 재개되어 다음 소진에서 분할만 되풀이할 수 있었다. 지금은 Task가 `Pending`·`Ready`이고 마지막 root가 소진 실패면 `""`(prepare)를 돌려주어 새 worktree에서 round 1 implement로 통합 의무를 구현한다. "소진 실패" 판정은 `core/store/attempt_advice.go`의 `ExhaustedFailure` 하나로 모아 store의 `attemptResetOwned`와 엔진의 `exhaustedRoot`가 같은 정의(`publication_unknown` 예외 포함)를 쓴다. 회귀는 `TestResumeEntry` 표의 `split prerequisite done prepares again` 등 세 행과 `RestartAfterSplit`이며 DESIGN §4.2에 계약을 적었다.

## 리뷰를 gate 앞에 둔 순서 ([[gate-reuse-and-task-checks]], [[task-lifecycle]])

`review-before-gate`의 `checks-in-review`·`goal-review` 검토에서 나온 교훈이다. 아래 검사 결과는 교훈 자료의 서술이며 이 위키는 다시 실행하지 않았다. 코드 위치는 현재 파일에서 확인했다.

- **L54.0 — 단계가 실패하는 모든 경로가 같은 최종화를 지나야 원인이 남는다.** `runCandidateChecks`(`core/engine/checks_stage.go`)가 명령 실행 뒤에만 `candidateChecks`를 만들어 `checkOptions`·`gateBaseCommands` 같은 준비 오류에서는 원인이 버려지고 `gate_failed`만 남았다. 지금은 함수 하나의 `defer`가 준비·실행·정리(`removeGateBase`) 오류를 모두 `gate.Summary`에 기록한다. 그래서 준비 실패의 원인도 다음 구현 요청에 가며 reviewer·프로젝트 gate에는 닿지 않는다. 회귀는 `TestAdjacentBaseCheck`의 `add_error`(저장된 원인)와 `prepare_feedback`(다음 구현 요청·두 review 결과)이다.
- **L54.1 — 근거의 소유자를 옮기면 그 근거를 읽던 소비자를 새 소유자에 이어야 한다.** 후보 검사가 gate에서 review로 옮겨 갔는데 `gradePacket`(`core/engine/grade.go`)은 이전 gate 출력 복원만 지운 채 새 근거를 연결하지 않아 심판 packet이 "실행한 검사가 없다"고 적었다. 지금은 같은 후보의 마지막 성공 review 결과(`reviewEvidence`)에서 `a.checks`를 복원한다. 별도 조회 판정이나 합성한 성공 결과는 만들지 않는다. `TestComparison/CompareGrade`가 심판 packet의 `Candidate checks`가 argv·exit 0·해당 review 출력과 이어짐을 본다.
- **L54.2 — 출력 읽기 권한은 출력이 생기는 단계가 바뀌면 같이 바뀐다.** 후보 검사 실패 출력이 review run에 쌓이게 되자 `advisorOutput`(`core/engine/advisor_output.go`)은 `gate-<run>-<n>`을 gate run에게만 허용해 실패 advisor가 이전 round의 검사 실패를 읽지 못했다. 지금은 같은 Task·attempt의 종료된 루트 `gate` 또는 `review` run을 허용하되 parent·finished 검사와 `Store.ToolOutput`의 gate 모양 검증은 그대로다. `TestAttemptAdvice`의 `failure_output_access` 표에 round 1 review 실패→round 2 gate source 사례와 review 경계 거부 행이 있다.
- **L54.3 — 순서를 바꾼 계약은 "하지 않은 일"을 관찰하는 테스트가 있어야 한다.** 리뷰 거절 뒤에 gate를 돌리지 않는다는 약속이 호출 횟수와 attempt만 보던 `ReviewRejectionThenPass`로는 구별되지 않았다. 지금은 gate가 round 2의 성공 하나뿐이라고 단언하며, 거절 반환 전에 `roundGate`를 부르는 변이를 넣으면 실패했다고 자료는 적는다.
- **L54.4 — 옛 순서가 남긴 분기는 생산자가 없으면 지운다.** `roundStages`에 gate→review 시절의 `entry == "gate"` 진입 분기와 읽히지 않는 대입이 남았으나 `resumeEntry`와 capture 경로가 그 값을 만들지 않아 지웠다. 지금 `roundEntry`는 진입값이 비었거나 `implement`면 implement를 돌린 뒤 `capture`로 시작하고, 그 밖의 값은 그대로 `roundStages`에 넘긴다. `roundStages`는 `capture`가 아니면 곧바로 review로 간다.
- **L54.5 — 검사를 다른 실행기로 옮기면 실행기 옵션도 옮겨야 한다.** 후보 검사가 gate 실행에서 분리되며 정의 `timeout`(60m) 전달이 빠져 실행기 기본값 30분이 되었다. `checkOptions`가 base 정의를 `loadGate`로 읽어 유효하면 그 `timeout`을 쓴다. 정의 부재(`gitops.ErrFileNotFound`)와 파싱 오류(`gateDefinitionError`로 감싼 것)는 실행기 기본값으로 두고 그 검증은 프로젝트 gate가 맡으며, Git 읽기 같은 다른 오류는 전파한다. `TestGateTaskChecks`의 `timeout_valid/absent/invalid`가 후보 검사와 gate가 받은 timeout을 단언한다.
- **L105.0 / L105.1 — 실행 주체를 옮겼으면 그 주체를 전제한 모든 계약 문장을 같이 옮긴다.** 엔진이 review에서 Task checks를 실행하게 된 뒤에도 `roles/designer/skills/draft.md`와 `roles/reviewer/agent.md`가 "구현자가 Task checks를 적힌 그대로 실행할 수 있어야 한다"고 요구했고, `docs/core/DESIGN.md` §4.1의 round 단계 나열도 옛 순서였다. 지금은 엔진 실행·후보 revision에 묶인 결과 전달을 기준으로 쓰고 반복·전체 범위 검사가 구현자 `run` 허용 여부와 무관하게 Task `checks`에 들어갈 수 있다고 적는다. §4.1은 capture·review·gate·merge다.
- **L105.2 — 경로를 옮기고 남은 인자는 호출이 하나뿐이면 지운다.** `candidateGateReport`(`core/engine/gate_run.go`)의 앞 검사 수 인자가 항상 0으로만 불려 지웠고, 시작 위치는 selector 유무로만 정한다.
