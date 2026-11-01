---
description: 리뷰 지적과 수정 쌍에서 얻은 교훈을 깨진 가정, 소유 경계, 지켜야 할 불변식 중심으로 묶어 정리한다
---

# 리뷰 교훈

리뷰 지적과 수정을 "무엇이 틀렸나"가 아니라 **어떤 가정이 깨졌고 현재 코드가 어떤 경계에서 지키는가**로 정리한다. 항목 id(`L…`)는 교훈 자료의 식별자이고 `fixed_in` run은 생략했다. 관측한 사실은 교훈 자료의 서술이며 이 위키가 직접 다시 실행한 것은 아니다. 코드 위치는 현재 파일에서 확인했다. 원칙(원인에서 고치고 같은 원인을 공유하는 형제 경로도 함께 고친다)은 `AGENTS.md`를 본다 ([[project-overview]]).

## 포털 계정과 응답 투영 ([[providers-and-accounts]])

- **L18008.0 — 공통 행과 외부 응답은 같은 계약이 아니다.** `consoleAccount`의 `portal` 필드는 설정의 계정 행에 있지만, `consoleQuotas`는 필요한 필드만 새 행으로 구성해 `/api/quotas`에 내보낸다 (`cmd/theora/console_accounts.go`, `cmd/theora/console_settings.go`). 교훈 자료는 포털 필드가 양쪽에 있다고 가정한 문서와 형제 설명을 실제 투영에 맞게 수정했다고 기록한다. 이 위키는 검사를 다시 실행하지 않았다.

## 실패 판단과 새 실행 ([[fresh-attempt]])

제공된 리뷰 자료의 수정 쌍을 현재 코드와 대조했다. 아래 검사 결과는 자료의 서술이며 이 위키는 다시 실행하지 않았다.

- **L17119.0 / L17934.0 / L17947.0 — 종료 근거와 현재 설정·요청 존재는 다르다.** `core/engine/attempt.go`가 gate/review의 당시 round 판정을 `attempt_end`에 고정하고 `attemptAdviceRound`(`core/engine/attempt_advice_end.go`)가 원문을 검증한다. 필드가 없는 과거 소진은 같은 blocked 사유·attempt·마지막 주 실행 source로만 보완하고 `QueueAttemptAdvice`가 요청 note와 전이를 함께 저장한다 (`core/store/attempt_choice_entry.go`). 명시된 null·모순·비소모 판정은 기존 요청이나 blocked만으로 덮지 않는다. 자료는 설정 변경 뒤 재처리와 과거 gate/review·명시값 오류의 회귀를 기록한다.
- **L17119.1 / L17119.2 — 자식이 읽을 근거와 자식의 수명은 부모가 보장해야 한다.** history에 gate 참조를 적는 것만으로 자식의 `read_output` 권한이 생기지 않는다. `advisorOutput`(`core/engine/advisor_output.go`)은 실패 판단의 유효 source와 같은 실행의 주 gate를 확인해 원문을 제공한다. 자식 결과 저장 거부 시 `closeAdvisorError`·`Store.FailAdvisor`는 열린 행에 종료와 사용량을 기록하되 이미 확정된 결과를 덮지 않는다 (`core/engine/advisor_end.go`, `core/store/advisor.go`). 일반 결정·질문의 격리는 유지된다.
- **L17406.0 — 정지 관측과 job 수거 사이에 새 start가 들어올 수 있다.** 정지를 이미 관측한 실패 판단이 수거 전 새 세대로 선택되면 일반 interrupted 전이를 쓰는 대신 `choiceReturned`가 source와 종료 job 세대를 보존하고 `choiceStart`가 새 명령의 권한을 재검사한다 (`core/engine/attempt_choice.go`, `core/engine/scheduler.go`). 자료는 요청 저장 전 틈과 human 질문·기한을 포함한 실제 stop→start 순서의 회귀를 기록한다.
- **L17890.0 — attempt 번호는 실행 신원이 아니다.** reopen/retry 뒤 같은 번호로 옛 대화·계획·캐시·round를 읽을 수 있었다. `Store.Runs`의 명시 attempt 조회가 최신 retry/reopen 경계를 적용하고 `bindTalk`와 `loadModelTurn`이 현재 실행 자료를 쓴다 (`core/store/runs.go`, `core/engine/inherit_talk.go`, `core/engine/model_turn.go`). 전체 tree 이력 조회와 같은 실행의 interrupted prepare는 별도로 유지한다.
- **L17934.1 — 준비 단계 설명을 활성화 뒤 현행 규칙으로 남기지 않는다.** 모델 회전·분할을 켤 때 기능 소유 절만 고치면 형제 DESIGN 절에 비활성 설명이 남을 수 있다. 자료는 `docs/core/design/08-providers.md`·`docs/core/design/12-roles.md`의 설명을 활성 소비 규칙과 대조했다고 기록한다. 위키도 계획과 현재 코드를 구분해야 한다.

## 결정 원천과 화면 문맥 ([[decision-view]])

- **L17010.0 — 읽기 불변성은 조건을 일으킬 실제 자료로 관찰한다.** 빈 방과 임의 note만으로는 질문 해소나 읽음 쓰기를 검출하지 못한다. `cmd/theora/console_decisions_contract_test.go`는 미답 사람 질문과 unread Task 턴을 준비하고 목록·상세 조회 전후 질문과 원천 행을 비교한다.
- **L17221.0 — 검증과 소비의 이름 해석을 맞춘다.** JSON 디코더의 Unicode 접기와 `ToLower`가 같다는 가정은 틀렸다. `core/agent/decision.go`의 공통 참조 검증은 `EqualFold`를 써 부모·lane 결정과 검토 질문의 원시 참조 검증을 일치시킨다.
- **L17268.0 / L17424.0 — 숨은 요소의 오프셋은 보관할 위치가 아니다.** `54-decision-tab.js`는 숨은 패널 재그리기를 미루고, `55-decision-list.js`와 `table.js`는 실제 가시성을 확인한 뒤 위치를 측정한다. 조회 성공·실패와 재노출이 같은 경계를 지난다.
- **L17424.1 — 복귀 대상과 새 탐색의 명시 대상은 다르다.** 목록의 `returnSeq`를 모든 Task 주소로 전파하면 다른 Task가 이전 D를 상속한다. `02-route.js`의 `taskAddress`는 명시 D만 받고 목록은 복귀용 신원을 따로 보관한다. 교훈 자료의 검사 결과를 이 위키가 다시 실행한 것은 아니다.

## 제스처 새로고침과 포커스 ([[console-mouse-gestures]])

- **L17362.0 — 실행 취소와 같은 화면 판정은 서로 다른 질문이다.** `console.js.d/21-gesture-actions.js`의 reload가 취소 세대와 `leavePage`의 `current`를 결합하면 Esc나 선호 적용으로 재로딩을 막는 동시에 확인창에서 이동했던 포커스와 선택의 복원도 막는다. 현재 실행 중단은 `AbortSignal`, 복원 가능 여부는 주소·탐색 세대·문서 표시로 나눈다. `console.js.d/22-header.js`의 공유 이탈 보호는 중단된 실행을 막으면서도 같은 화면의 포커스와 선택을 복원한다. `cmd/theora/console_mouse_gestures_test.mjs`에는 실제 포커스를 확인창으로 옮긴 뒤 취소하는 경계가 있다. 교훈 자료는 수정 전 실패와 수정 후 관련 검사 통과를 기록하며, 이 위키는 다시 실행하지 않았다.

## 위키 제출·commit·게시 ([[project-wiki]])

- **L13224.0 — 디렉터리 `git add` 성공은 모든 허용 파일이 stage됐다는 뜻이 아니다.** `core/gitops/wiki.go`의 `CommitWiki`가 `git add -A -- docs/wiki`만 믿으면 `.gitignore` 규칙에 가려진 새 페이지를 누락한 채 성공 commit과 처리 완료 표식을 만든다. 현재는 ignore를 적용하지 않은 미추적 파일 조회를 추가해 폴더와 규칙 출처를 가리지 않고 Markdown·엔진 `.gitignore` 누락을 commit 전에 거부한다. 기존 ignore와 Obsidian 설정을 강제로 추가하지는 않고 정상 빈 commit 경로는 유지한다.
- **L13251.0 — 허용 루트 판정에 별칭 정규화를 섞지 않는다.** `core/agent/wiki.go`의 `wikiWritable`이 금지 별칭용 소문자·끝 점/공백 정규화를 허용 루트 판정에도 적용해 실제로 다른 디렉터리를 `docs/wiki`로 간주했다. 정확한 `docs/wiki/` 접두 판정과 `human` 별칭의 보수적 거부를 분리했다. 이 판정을 공유하는 `checkFileWrite`(write/edit/delete 도구), 변경·삭제 감지, `WikiIssues`가 함께 고쳐졌다.
- **L13251.1 / L13313.0 — YAML 머리말은 접두 하나로 판정하지 않는다.** 첫 물리 줄만 값으로 읽거나(`wikiHeader`), `description:` 접두만으로 키 경계를 인정하거나, 콜론 뒤 부분 문자열만 보는 `wikiPlain` 때문에 여러 줄 값·태그·앵커·매핑·끝 콜론이 통과했다. 머리말 전체 구조 검사와 따옴표/plain 해석을 분리하고, plain 값은 제한 문법을 위치 기반으로 스캔하며, 해석한 값의 개행·Unicode 줄 구분자·길이를 검사한다. 키 뒤 공백/탭 구분자를 요구한다. 목차와 일반 페이지가 같은 경로를 쓴다.
- **L13590.0 — Git blob과 checkout 바이트는 같은 표현이 아니다.** 제출 비교가 Git blob과 checkout을 섞으면 `eol=crlf`·`core.autocrlf=true`에서 손대지 않은 사람 파일과 `.gitignore`가 변경으로 판정된다. `core/engine/wiki.go`의 `executeWiki`가 모델 실행 전 base checkout의 `WikiWorktree` 맵을 고정하고 제출 뒤 같은 API의 맵과 비교한다. 파일별 예외나 정규화는 두지 않는다.
- **L13685.0 — Lstat의 일반 파일이 Git의 일반 파일은 아니다.** `core.symlinks=false` checkout에서는 Git symlink가 일반 파일로 보인다. `gitops.WikiWorktree`가 index mode와 Lstat을 함께 반영해 종류를 판별하고, 이름·링크 대상 목록과 gitlink 디렉터리 처리를 같이 고쳤다. `CommitWiki`는 stage 뒤 변경 전후 Git mode도 검증한다.
- **L13685.1 — 게시 대기 원본은 worktree 수명과 분리해 Git 참조로 붙든다.** commit을 SHA로만 돌려주면 정상 `git gc` 뒤 게시가 영구 정체될 수 있다. `CommitWiki`가 반환 전에 `refs/theora-wiki/<run id>`로 고정하고, main trailer로 처리 확인 또는 명시 버림이 확정된 뒤에만 `ReleaseWiki`로 푼다. 정상 종료·reset은 성공 run의 ref를 유지하고 실패·중단 run의 ref는 정리한다. 게시는 upstream push 하나뿐이라 재시도도 같은 원본을 쓴다 ([[git-and-publishing]]).

## 로컬 origin과 upstream 보장 ([[git-and-publishing]])

`simplify-landing`의 `local-origin`·`goal-review` 검토에서 나온 교훈이다. 검증 실행 결과는 교훈 자료의 서술이며 이 위키가 다시 실행하지 않았다.

- **L14236.0 — 엔진 소유 경로도 링크를 따라가면 프로젝트 밖이다.** `AttachLocalOrigin`이 프로젝트만 `physicalPath`로 확인하고 `.theora/origin.git`을 그대로 붙이면 `os.Stat`과 `git -C`가 링크를 따라 바깥 bare 저장소에 게시할 수 있다. `core/gitops/local_origin.go`의 `localOriginPath`·`localOriginPart`가 두 부분의 Lstat 종류와 해석 결과를 함께 검사하고 bare 초기화 뒤 한 번 더 해석한다. add·path·엔진 참가가 모두 이 경계를 지나므로 한 자리 수정으로 막힌다.
- **L14236.1 — 주소가 같다고 초기화가 끝난 것은 아니다.** 명시 branch fetch는 FETCH_HEAD만 갱신할 수 있는데 추적 ref를 확인하지 않고 remote 완료 키를 쓰면 `ensureUpstream`이 재초기화를 건너뛴다. `publishFirstHead`가 push → fetch → `RemoteHead`가 첫 head와 같은지 확인한 뒤에만 완료 키를 쓰고, 사용자가 정한 다른 fetch 설정은 지우지 않고 거부한다.
- **L14349.1 — 허용하던 입력을 새 경계가 좁히지 않는지 본다.** origin 생성이 프로젝트의 객체 형식 대신 Git 기본값을 쓰고 `PushCommit`이 공통 `commitID` 앞에 40자 제한을 중복해 SHA-256 저장소가 참가하지 못했다. `localOriginBare`가 `--show-object-format`을 따르고 `PushCommit`은 공통 검증만 쓴다.
- **L14236.2 — 번역 검사가 수집하는 문자열의 모양을 가정하지 않는다.** `TestLanguageTables`가 직접 문자열 리터럴만 수집해 상수 기반 `errRunUpstreamIncomplete`와 add 안내 키의 누락을 놓쳤다. `cmd/theora/language_contract_test.go`의 `languageConstantIDs`가 상수 키를 같은 누락·자리표시자 검사에 넣는다.
- **L14300.0 / L14318.0 / L14373.0 — 회귀 테스트는 실제로 실행되고 요구를 단언해야 한다.** 링크 fixture가 부모 디렉터리와 바깥 저장소를 잘못 가정해 전 플랫폼에서 skip되거나 실패했고(`core/gitops/smoke_fixture_test.go`, `cmd/theora/project_clone_contract_test.go`), path 대상의 목록 단언이 add와 같은 절대값(빈 목록)이라 Linux에서 틀렸다. 링크 생성 실패는 probe 링크까지 실패할 때만 skip하고, 목록은 호출 전후 동일 비교로 단언하며, 링크 없는 `file` 행을 더해 권한 없는 플랫폼에서도 거부 경계가 실행된다. 잘못된 객체 ID 테스트는 PATH를 비워도 `Repo`에 저장된 실행 파일 경로가 남는다는 사실을 놓쳐 `commitID` 제거를 검출하지 못했으므로, 실행 파일을 없는 경로로 지정하고 사전 거부와 실행 오류를 구분한다. 자료에 따르면 Linux 실행은 그 환경에서 확인되지 않았다.
- **L14349.0 — 최종 전환 뒤 중간 계약 문장이 DESIGN에 남지 않게 한다.** §11·§13의 독립 설명이 엔진 ref 게시·landing 보존·이전 hosting 조건을 계속 적고 있었다. 해당 정본 문장을 직접 고쳐 단일 upstream 게시, 모르는 `project.landing` 키 제거, `GitHubRepo` 선판정과 `not_github`를 적었다.

## 구현 명령·Task Git 상태 ([[implementer-commands]], [[task-git-state]])

`free-commands`의 `task-git-state`·`command-setting`·`drop-task-approval`·`drop-command-records`·`goal-review` 검토에서 나온 교훈이다. 검증 실행 결과는 교훈 자료의 서술이며 이 위키가 다시 실행하지 않았다.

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
- **L15084.0 — 재진입 복원은 진입 분기가 아니라 진입 전체 앞에 둔다.** manifest 복원이 `selectLaterEntry` 안에만 있어 코드 예산 승인 뒤 재진입 등 다른 길이 후보 없이 검토했다. `selectRestartEntry`(`core/engine/restart_stages.go`)가 모든 분기 앞에서 `loadAssetCapture`를 부른다. capture 재진입은 이전 근거를 복원하고 새 capture가 고정 결과로 교체한다.
- **L15284.0 — 보존할 판본의 identity와 현재 후보의 identity는 다르다.** `reviewAssetNotes`(`core/engine/asset_review.go`)가 digest까지 중복 키에 넣어 같은 작성자의 수정 전 후보가 최종 게시 대상에 남았다. owner/kind/role/name의 마지막 note로 교체하게 했고 부모 이어가기·합류 lane의 skill/tool에 모두 적용된다. 과거 후보·snapshot 파일은 보존한다.
- **L15284.1 — 최초 검토가 받은 고정 자료는 후속 수정 검토에도 이어진다.** `goalFixReview`가 findings 설정만 하고 최초 Goal 검토의 관련 Task 자료를 연결하지 않아 지적한 후보가 수정 검토 입력에서 사라졌다. `goalReviewAssetFiles`로 수집 책임을 분리해 최초·수정 검토가 공유하고, 현재 수정 후보와 역사 자료의 읽기 루트만 합치되 게시용 manifest는 분리한다 (`core/engine/goal_assets.go`).
- **L15151.0 — 후보를 먼저 고르고 그 뒤에 이력을 읽는다.** `publishAssets`가 완료 Task의 전체 대화와 소비된 snapshot을 매 tick 읽은 뒤 요청을 판정했다. `Store.PendingAssetRequests`(`core/store/asset_requests.go`)가 요청과 후보별 결과를 먼저 선별해 tick과 reset이 그 결과만 소비한다. 모두 소비된 요청은 snapshot·잠금 전에 제외된다.
- **L15151.1 — 파일이 있다는 것은 영속 결과가 있다는 것이 아니다.** 게시 테스트가 홈 파일 존재만 확인해 결과 note 기록과 done 전 소비 금지를 검증하지 못했다. `TestAssetPublication`이 결과 note의 후보 index, 검토 candidate·manifest·done commit, 중복 방지, done 전 요청의 reset/tick 미소비를 단언한다. 자료는 결과 note 쓰기 제거 변이가 `asset results: [], want [published]`로 실패함을 확인했다고 적는다.
- **L14976.1 / L15024.0 / L15084.1 / L15134.0 — 약속이 깨지면 실패하는 구조로 테스트를 짠다.** 입력 검증과 완료 뒤 note 실패만 보면 staging 쓰기·rename 실패가 비어 있었고(`writeAsset`/`writeAssetFiles`에 실행별 쓰기·rename 경계를 주입해 두 실패가 기존 후보 보존과 성공 note 부재를 단언), reset 직후 파일 완결을 같은 호출 재처리가 가렸고(`checkDecisionReset`이 reset 직후 상태를 먼저 단언), PASS·대화 재사용 제한을 제거해도 통과하는 후보 변경 테스트였고, `missing_check` 사례가 pass 사례를 그대로 실행했다(실제 누락 제출의 검토 입력과 base tree 미생성을 단언). 모두 정상 경로가 비정상 경로를 대신 통과시키는 구조가 원인이었다. 자료는 각 변이를 임시로 넣었을 때 해당 단언이 실패하고 원복 뒤 통과했다고 적는다 (DESIGN §3.3).
- **L15596.0 — 대역의 확인 실패가 테스트가 기다리는 신호까지 막지 않게 한다.** 병합 gate 대역 `mergedCheck.Run`(`core/engine/contract_merge_gate_test.go`)이 실패 가능한 `WorktreeHead` 확인을 끝낸 성공 경로에서만 callback(`g.after`)을 불러, callback이 소유한 진입 신호(`close(entered)`)까지 head 확인 성공에 종속됐다. head 조회가 실패하면 신호가 오지 않아 테스트가 계속 멈춘다. 공용 소유 지점에서 callback을 `before`로 바꿔 head 조회보다 먼저 호출한다. 호출마다 한 번만 실행되고, 두 소비자 `checkMergedCacheWait`(`contract_answer_cache_test.go`)와 `caseMergedGateRerunRecordsTree`가 함께 바뀌었다. head 조회 오류는 `t.Error`로 기록하고 그대로 반환한다. production이나 공용 대기 함수는 우회하지 않았다. 자료는 필수 `TestRestart`와 `MergeGate`·`AnswerContinuation`·`TaskAttempt`·`TaskStop`·`Rebuild` 검사 및 engine 구조 검사가 exit 0이었다고 적는다 ([[gate-and-quality-rules]]의 대역 규칙).

## 실행 선택 ([[exec-control-selection]])

- **L14537.0 — 주석은 잠금의 실제 소유 범위를 추적해 쓴다.** 냉기동 reset은 자식 호스트가 `execution-control.lock` 아래에서 하고, 콘솔 쪽 호출자는 비교 Goal 제어(`goalStop`)뿐이다. 계약 관련 주석을 바꾸면서 이 소유와 호출 범위를 따라가지 않아 `cmd/theora/console_lifecycle.go`는 reset 소유자를, `child_start.go`는 잠금 범위를 틀리게 적고 있었다. 지금 `startExecutionEngine`의 주석은 자식이 reset 잠금을 필요로 하므로 UI가 대기 중 그 잠금을 쥐면 안 된다고 하고, `lockExecutionControl`의 주석은 냉기동 reset과 콘솔 비교 Goal 제어를 직렬화한다고 쓴다. 호출자는 `engine_host.go`의 `resetColdStart`와 `goal_stop.go`다 ([[engine-process]]).
- **L14714.0 — "변화 없음"이 "이미 일치"는 아니다.** 최초 활성화를 없앤 뒤 옛 DB의 미선택 비교 Goal은 시작 요청을 받아도 선택되지 않았다. 공용 writer `SetGoalStopped`(`core/store/goal_stop.go`)가 `goals.stopped`가 안 바뀌었으면 arm 선택도 일치한다고 가정했기 때문이다. 비교 선택 writer `selectCompareGoal`(`core/store/execution.go`)이 미완료 arm의 `execution_selected`를 직접 읽어(`mismatch`), 명시적 시작·종료에서 불일치를 generation과 함께 원자 저장한다. 같은 writer를 쓰는 CLI·HTTP가 함께 고쳐지고 반대 방향(stop 불일치)도 같다. Open이나 참가만으로는 비교를 선택하지 않는다. 자료는 CLI·HTTP 회귀와 양방향·쓰기 실패 store 검사가 통과했다고 적는다 ([[compare-ab]]).

## 엔진 교체 ([[engine-process]])

- **L16049.0 — Task admission을 떼어 내면 채팅 자신의 재시도 제어도 같이 사라진다.** 채팅 시작에서 전역 `canStart`를 뺀 뒤 `core/engine/designer.go`의 `startDesigner`가 `PauseDesignQueue`만으로 자기 실패 턴의 재선발이 막힌다고 가정했다. 그러나 `core/store/design_delivery.go`는 미완료 run에 연결된 턴을 일부러 계속 후보로 삼아, unavailable·계정 소진·rejected 뒤 같은 턴이 즉시 다시 요청됐다. 저장 계약은 바꾸지 않고 원인 경계에 대화별 `chatWait`를 두었다. `provider.go`의 실제 요청 관측과 `designer.go`의 agent 수준 거부가 대기를 기록하고, `designer_stop.go`의 수거가 `chatMu` 소유자에게 넘기며, `startDesigner`가 그 턴에만 조건을 적용한다. 일반 입력·결정 답·반복 incomplete가 같은 경로다. 자료에 따르면 수정 전 여섯 행이 즉시 재요청으로 실패했고 수정 뒤 `TestChatStandby`가 통과했다. 이 위키는 실행하지 않았다 ([[chat-standby]]).
- **L16049.1 — 공통 Wake가 호스트 순회를 기다리면 엔진 쪽 독립 wake도 소용없다.** `cmd/theora/engine_host.go`의 `Wake`가 `h.wake`만 올려서 교체 판정(`engine_host_replace.go`의 `decide`)이 프로젝트 관리 잠금을 기다리는 동안 외부 채팅 wake가 프로젝트 엔진에 닿지 않았다. 원인인 공통 `Wake`가 전용 `wakeMu` 아래 시작된 엔진 snapshot(`wakeProjects`)을 읽어 직접 전달하도록 고쳤고, `startProjects`가 발행하고 `leave`가 제거한다. 교체 판정·확정은 기존 잠금 아래 둔다. 같은 `h.Wake`를 쓰는 endpoint·quota·등록·forward 경로가 함께 해결된다. 자료는 fanout 제거 판별에서 `chat stop waited for host switch query`로 실패했다고 적는다 (`cmd/theora/host_chat_wake_test.go`).
- **L15559.0 — 새로 만든 조회도 기존 판정의 오류 경계 안에 둔다.** `switch_on_merge` 후속의 바이너리 포함 판정(`core/engine/rebuild.go`의 `switchDependencies`)이 `IsAncestor`의 일시적 Git 오류를 치명적 admission 조회처럼 반환해 Tick이 엔진 종료로 이어졌다. 재빌드 판정의 오류는 WARN 후 1분 예약 재시도라는 계약(DESIGN §15.3·§15.4)이 이미 있었고 그 소유 지점에 `retryReady`/`retryLater`/`buildWarning`을 적용했다. 재시도 키는 선행별(`build-dependency:<goal>/<task>`)이라 같은 원인의 같은 Goal·교차 Goal 후속만 보류하고 독립 구현·진행 중 빌드는 유지한다. 기한 전 wake는 조회도 경고도 반복하지 않고, 오류가 풀려도 바이너리에 포함되지 않았으면 후속은 계속 기다린다. 자료는 `TestRebuild`의 두 행이 원래 반환으로 되돌리면 실제 Tick 오류로 실패하고 수정 뒤 통과했다고 적는다. 이 위키는 그 테스트를 실행하지 않았다.

## worktree 빌드 캐시 준비 ([[worktree-build-cache]])

`worktree-build-cache`의 `shared-compile`·`goal-review` 검토에서 나온 교훈이다. 검증 실행 결과는 교훈 자료의 서술이며 이 위키가 다시 실행하지 않았다.

- **L16507.0 — 옵션 위치를 한 가지로 가정하지 않는다.** `core/config/go_build.go`의 `goBuildCommand`가 `-C`는 하위 명령 앞에만 오고 새 빌드 플래그는 항상 명령 바로 뒤에 넣어도 된다고 가정해, 명령 직후의 유효한 `-C`를 놓치고 잘못된 루트를 주입하거나 명령을 깨뜨렸다. 앞·직후 양쪽의 이동 인자를 같은 `goBuildDir`로 해석하고 실제 cwd와 옵션 시작 위치(`start`)를 반환하게 했으며, `GoBuildArgs`의 조합 위치와 `goLinkArgs`·`goCompiles(list)` 범위가 같은 시작 위치를 쓴다. 이 공통 소유 지점을 agent·engine gate/checks/2a·CLI native gate·재빌드가 모두 부르므로 호출부별 파서는 두지 않았다. 자료에 따르면 수정 전 모두 실패하던 일곱 행을 `TestGoBuildArgs`에 더했고 `TestGoBuildPaths`가 실제 Go 실행으로 post-command `-C`를 확인한다.
- **L16530.0 — 상속·저장된 옵션이 유효값을 바꾼다.** `GoBuildArgs`가 명시 argv만으로 컴파일 여부를 확정한 뒤에야 상속 옵션을 읽어, `GOFLAGS`로 `-export`·`-compiled`를 요청한 `go list`가 준비를 우회했다. 상속 옵션을 먼저 읽고 명시 argv가 덮어쓴 값으로 `goCompiles`를 판정하며, 명시 `false`로 끈 list는 원문을 돌려준다. 상속 옵션 읽기(`goInheritedArgs`)와 링크 검증은 분리됐다. `docs/core/design/11-config.md`와 `docs/core/TESTS.md`도 같은 유효 옵션 규칙으로 맞췄다.

## 독립 기능 파일 소유 전환 ([[feature-owned-files]], [[console-route-contract]])

`feature-owned-files`의 `read-route-contract`·`write-routes`·`goal-review` 검토에서 나온 교훈이다. 검증 실행 결과와 증거 해시는 교훈 자료의 서술이며 이 위키가 다시 실행하거나 원본 증거 파일을 읽지 않았다.

- **L16232.0 — 경로 소유를 옮기면 같은 판정을 설명하는 다른 문장도 같은 Task에서 옮긴다.** DESIGN §18.1–§18.3에는 경로 단일 소유를 반영했는데 같은 shell 보안 경계를 설명하는 §18.4의 자체 창 문장이 폐기된 판정식을 남겼다. 현재 `docs/core/design/18-console.md`는 서버 화면 실행과 자체 창의 `consoleShellPath`가 모두 기능 선언의 `shell` 정책을 소비한다고 쓰고, `/usage`의 HTML Accept·텍스트 응답과 `/visual`·API·정적 자산 제외를 유지한다고 적는다. 교훈은 함수명·판정식을 문서 전체에서 검색해 원인 문단까지 고치라는 것이다. 과거 설계 기록은 바꾸지 않는다.
- **L16469.0 — 경합 테스트는 관련 없는 조기 응답을 의도한 성공으로 읽지 않는다.** `cmd/theora/notice_watch_test.go`의 `checkPushWatchRegistration`이 HTTP가 일찍 끝나거나 거부돼도 다음 진입 신호가 온다고 가정했다. 잘못된 endpoint 요청은 `checkPushAPIMessage`로 전송 주소 오류의 신원을 확인하고 완료된 요청의 잠금 신호 누락을 즉시 실패로 보며, 정상 등록 쪽 `await`는 조기 응답의 상태·본문을 진단한다. 다른 watch 신호는 HTTP 완료를 전제하지 않는다. 자료는 변이 두 개가 각각 0.1초 안에 실패하고 원복 뒤 집중 검사가 통과했다고 적는다.
- **L16489.0 — 근거는 그것을 읽을 판정자가 받는 본문에 직접 싣는다.** R5의 "최종 코드 기반 경로 대기 감소" 검증이 설계 §4가 요구한 등록 전 예정값과 착륙 후 재대조 사이의 전체 경로 근거를 빠뜨렸다. 첫 보완은 summary 등에 참조만 넣었는데 원인 판정은 disposition 본문만 받으므로 아래 L16455.0과 같은 전달 경계 실수였다. 자료에 따르면 원문 카드·의존 edge·전달 manifest 값·재현 프로그램 정보를 disposition 본문에 직접 실어 보완했고 제품 코드·수용 조건은 바꾸지 않았다. 이 위키는 그 원본 파일을 읽지 못했다.
- **L16489.1 — 단일 경로로 바꾼 뒤 호출자가 없는 분배 함수를 남기지 않는다.** `console_compare.go`의 `consoleCompareWriteRoutes`와 `consoleGoalAddWriteRoutes`가 선언을 직접 연결하게 된 뒤에도 종전 `addConsoleGoal` 분배 함수가 7줄 남아 있었다. 원인 파일에서 지웠고 현재 `cmd/theora`에는 그 이름이 없다. 이전 action/configuration 분배 선언 참조도 검색해 같은 잔재가 없음을 확인했다고 자료는 적는다.

## 입력 활성화 검증 증거 ([[storage-sqlite]], [[engine-process]])

`human-input-activation`의 `enable-input` 검토에서 나온 교훈이다. 보고·판정 전달 경계에 관한 것이며 제품 코드는 바꾸지 않았다. (이 활성화 API·비트 자체는 이후 `cleanup-store`에서 사라졌다.) 교훈 자료의 서술이고 이 위키는 해당 증거 파일이나 실행을 직접 읽거나 다시 하지 못했다(자료가 가리킨 `.relay/evidence/...` 경로는 이 저장소 checkout에서 찾을 수 없었다).

- **L16455.0 — 증거를 부모가 가진 것과 판정자가 읽을 수 있는 것은 다르다.** 설계 §2는 활성화 전 사본 검증의 실행 원문(argv·cwd·exit·source revision·사본 식별)을 요약이 아니라 읽을 수 있는 run output 참조로 남겨 독립 검토자가 대조하게 한다(`docs/design/human-input-activation.md` 27행). 구현자는 발췌와 결정 요약만 제출했고 원래 실행 원문과 dirty tree 편집 기록의 읽을 수 있는 주소를 빠뜨렸으며, 첫 보완도 summary에만 상세 근거를 두었는데 원인 판정자는 Dispositions만 받는다. 또 `core/engine/cause_check.go`의 원인 판정 자식 spec은 `ReadOutput`을 자기 run id(`RunToolOutput(ctx, id, callID)`)로 제한하므로 부모의 `call_id`가 조회된다는 사실이 자식의 접근을 보장하지 않는다. 자료에 따르면 해결은 전달 경계에서 이루어졌다: 판정 전달(`disposition.reason`) 안에 worktree 상대 경로의 독립 원문 파일, 무결성 해시, 실행 구간별 줄 범위를 완결해 넣어 summary나 부모 run 조회에 의존하지 않게 했다. 교훈은 증거를 만든 쪽의 접근 범위가 아니라 그 증거를 읽을 역할의 접근 범위에서 주소를 점검하라는 것이다.

## 테스트 중복 제거와 gate 재사용 ([[gate-reuse-and-task-checks]])

`gate-test-once`의 `cmd-dom`·`engine-git`·`goal-review` 검토에서 나온 교훈이다. 실행 결과는 교훈 자료의 서술이며 이 위키가 다시 실행하지 않았다.

- **L16074.0 — 공유 준비 함수는 호출 소유 지점마다 파일을 쓰는지 확인한다.** `cmd/theora/console_table_contract_test.go`의 `consoleModuleDir`가 콘솔 자산 전체의 private 복사를 주는데, 읽기 전용 시나리오의 형제 호출 경로 일부가 계속 그것을 썼다. 준비 함수를 무조건 공유로 바꾸면 실제로 파일을 쓰는 사례의 격리가 깨지므로 모든 호출 지점의 자산 쓰기를 분류해, 읽기 전용 경로는 불변 `consoleReadRoot`로 옮기고 언어·worker·restart 쓰기, 동적 스크립트 작성, 사본 격리 검증만 private 사본으로 남겼다. 서버·DB·HOME과 개별 Node 프로세스의 mutable 상태는 공유하지 않는다. 경계는 `docs/core/TESTS.md`에 적혀 있다.
- **L16086.0 / L16135.0 — 함수 이름이 대응한다고 입력 상태와 관찰 결과까지 같은 것은 아니다.** engine의 가짜/실제 Git 이중 실행 계약을 지우면서 이전 소유권 대응표가 이름만 맞추고, committed/empty Salvage·`BaseTreeFiles`·`TaskState` 거부 입력·혼합 충돌 capture 뒤 blob 관측과 기대 head 불일치·dirty 병합 거부 뒤 HEAD·파일 원문 보존이 빠졌다. 원인 위치인 `core/gitops`의 기존 `TestCandidateCapture`·`TestTreeReads`·`TestOwnedWorktree`·`TestMergeHead`·`TestRepository`·`TestLocalBranchAdvance`에 합쳐 보충했고 production Git과 엔진의 가짜 경계는 바꾸지 않았다. 자료에 따르면 임시 변이(기대 head 검사 제거, dirty 원문 손실 등)가 새 단언에서 검출됐다. 삭제 전후는 이름이 아니라 입력·관찰 쌍으로 대조한다.
- **L16409.0 — "실제 Git을 대표하는 식별자"를 가정하지 않는다.** `core/policy/source_contract_test.go`의 `checkEngineGit`가 `RepoGit`·`gitops` 참조만 거부해, 기존 실행기(`gate.Run`·`RunCommand`·`Start`·`StartPipe`·`StartDesktop`)와 `CommandGate`를 통한 실제 Git 실행이 재발 방지 검사를 빠져나갔다. 그 소유 함수에서 이들을 함수 값·메서드·타입·import 별칭·dot import까지 거부하되 주입 `Run`과 gate 데이터 타입은 허용한다. 거부 행은 `core/policy/contracts_test.go`의 `checkEngineGitCases`에 있고, 자료는 수정 전 거부 행 10개가 `got <nil>`로 실패했다고 적는다.
- **L16409.1 — 소유권을 옮기면 현행 안내도 같은 일에서 고친다.** 실제 Git 검증을 gitops가 단독 소유하게 하면서 `docs/core/IMPLEMENTER-BRIEF.md`·`REVIEW-PROTOCOL.md`·`roles/implementer/skills/engine-tests.md`가 삭제된 fake/real 이중 실행과 예외 수를 계속 요구했다. 이중 실행 요구와 지워진 `TestFakeGitContract` 명령을 지우고 `os/exec` 허용 파일을 네 개로 맞췄다. 역사 설계 문서와 위키는 이 수정 범위가 아니었다.

## 설계 검토 입력 ([[deps-graph-width]], [[design-chat]])

- **L15716.0 — 설계자에게 보인 수치를 검토자도 쓸 수 있다는 가정은 packet이 검증한다.** 설계 계약은 검토자가 설계자의 주장 대신 `save_draft` 결과의 width 수치를 쓰게 했지만, 독립 검토 packet을 만드는 `core/engine/design_review.go`의 `designReviewPacket`이 저장 카드의 edges를 버리고 설계 Markdown과 답만 넘겨 검토자에게는 그 줄이 없었다. 원인 자리에서 고정된 `chat.Draft`의 tasks·edges를 `GraphWidth`에 넘겨 Goal id·초안 revision에 묶인 `# Graph width` 절을 추가했다. review/register 출처와 수정 뒤 재검토가 이 함수를 공유하므로 함께 해결됐고 PASS 재사용은 새 검토자 요청이 없어 바꾸지 않았다. DESIGN §12.3·§20.6, REVIEW-PROTOCOL, 검토자 계약의 근거 표현도 "엔진 계산 줄" 쪽으로 맞췄다. 자료에 따르면 `TestDesignRegistration`의 register 사례와 review→수정→재검토 사례가 실제 provider 요청에서 그 절을 확인하며, 수정 전에는 절이 비어 실패했다. 설계 Markdown에 일부러 다른 수치를 적어도 엔진 절이 이긴다. 이 위키가 테스트를 다시 실행하지는 않았다.

- **L17514.0 — 과거 등록 연결은 현재 판본의 등록 여부가 아니다.** `designLiveGoals`·`designDrafts`가 초안의 `GoalID`(과거 Goal 연결)를 "현재 revision이 등록됐다"로 읽어, 같은 대화에서 검토·등록한 뒤 새 판본을 저장하면 그 초안이 설계자 요청의 후보와 관련 Goal 문맥에서 빠졌다. 등록 writer는 연결과 `registered_run`을 남기고 새 저장은 revision·본문만 바꾼다. 소유 경계인 `core/engine/design_goal_context.go`의 `designLiveGoals`에서 `Revision != RegisteredRevision`으로 후보를 한 번 고르고 `# Draft`와 `# Related goals`가 그 목록을 함께 쓰며, 형제 `designDrafts`의 `GoalID` 필터는 제거됐다. 자료에 따르면 수정 전 좁은 회귀 검사는 r2 초안과 `related_goals` 누락으로 실패했고 `TestDesignInputSnapshot`·`TestDesignRegistration` 계열의 같은 대화 r1 등록→새 판본 사례가 이를 지킨다. 이 위키가 테스트를 다시 실행하지는 않았다 ([[related-goals-context]]).

## 화면 본문 조회 전환 ([[screen-demand-read]])

`screen-demand-read`의 `search-keys`·`search-view` 검토에서 나온 교훈이다. 검사 결과는 교훈 자료의 서술이며 이 위키가 다시 실행하지 않았다.

- **L18056.0 — 두 언어의 `lower`는 같은 함수가 아니다.** 서버 검색이 Go `strings.ToLower`로 검색어와 전체 문자열을 줄이면 브라우저 `toLowerCase()`로 걸러지던 기존 보드 결과가 보존되지 않는다(`İ`의 여러 코드 포인트 확장, 문맥에 따른 마지막 `Σ`). `cmd/theora/console_search.go`의 `consoleSearchLower`가 두 원인 위치를 하나로 통일해 `İ`→`i`+결합점, Cased/Case_Ignorable 문맥의 마지막 시그마를 처리한다. 모든 보드 검색 필드가 이 경계를 공유한다. 같은 소문자 정책을 쓰는 형제 서버 읽기(`consoleProjectBoard`·`consoleDone`·`consoleCompareCandidates`)는 유지 대상인 기존 정책이라 바꾸지 않았다. 자료에 따르면 계약 표에 문맥·확장과 비일치 대조를 넣어 수정 전 실패를 확인했고 입력 차단이나 특정 query 예외 없이 고쳤다.
- **L18088.0 — 새 읽기 범위는 화면 읽기 공통 소유점에 포함시킨다.** 외부 프로젝트를 선택해 검색하면 수동 새로고침이 그 검색을 다시 읽지 않았다. `70-screen.js`의 `readVisiblePanels`가 시작 출처·결정 목록·열린 상세만으로 충분하다고 가정해 보드 검색의 선택 출처(`state.project`)를 빠뜨렸기 때문이다. 이 공통 함수에 검색 중인 프로젝트를 더해 수동 갱신과 `visibilitychange` 복귀가 함께 고쳐졌다. 전체 프로젝트 검색·빈 q와 결정·Task·대화의 출처 경계는 유지된다. 자료는 수정 전 행에서 `36 !== 37` 회귀를 확인했다고 적는다.
- **L18088.1 — "이 요청이 현재 주소가 아니다"는 "검색을 더 읽을 필요가 없다"가 아니다.** 같은 검색을 유지한 채 상세를 열고 닫는 주소 변경이 진행 중 읽기를 취소할 때, `27-board-search.js`의 `loadBoardSearch` 최종화가 GET 주소의 `current=false`를 보충 의무의 끝으로 취급해 `boardSearchRounds`가 먼저 지운 `dirty`를 잃었다. 최종화에서 busy 소유권과 논리 key를 따로 검사해 같은 검색의 오래된 요청은 `dirty`를 복원하고 현재 주소에서 다시 읽는다. 성공·실패·취소 반환이 모두 이 자리를 지나고, 다른 key·화면의 폐기와 숨은 문서의 조회 보류는 그대로다. 자료는 상세 닫기 행의 `31 !== 32` 회귀와 보류 응답을 제어한 후속 GET 단언을 적는다.

## 판정 서비스 ([[judge-service]])

- **L12915.0 — 실패한 요청의 자격은 보낸 쪽이 알려 준다.** `cmd/theora/account_switch.go`의 `judgeComplete`가 송신 전에 읽은 자격 파일을 "실제 실패한 요청의 자격"으로 가정했지만, `Client.Complete` 내부의 갱신과 동시 `Reload`가 그 가정을 깨뜨린다. `core/codex/client.go`가 실제 송신한 키/토큰의 해시를 API 키 직접 401과 OAuth 최종 401에 붙여(`types.go`의 JSON 제외 `AuthRevision`) 전달한다. 모델 전송이 없는 토큰 교환 401은 빈 식별자다. 원문 자격과 해시는 오류·로그·DB에 내지 않는다.
- **L12915.1 — 정지와 해제의 소유권을 대칭으로 둔다.** `core/engine/judge_usage.go`의 `judgeAdmit`이 snapshot Revision이 저장된 정지 키와 다르기만 하면 정지를 해제해, 늦게 들어온 옛 snapshot이 새 설정의 401 정지를 풀었다. 이제 admission 키가 현재 live Revision과 같을 때만 다른 키의 정지를 해제하며 `judgeStop`의 현재 Revision 검사와 맞는다.
- **L12971.0 — 사용량 구조체는 모든 방식의 완전한 값을 담아야 한다.** Jev의 입력 전용 사용량을 모든 방식의 사용량으로 간주해 채팅 판정의 출력 토큰이 버려지고 기록이 항상 출력 0이었다. `core/codex/judge.go`(선언·응답 해석·배치 합산), `cmd/theora/judge.go`(chatBatch 변환·Jev 재시도 합산), `core/engine/judge_usage.go`(저장 행)에서 `OutputTokens`를 전달·합산하게 고쳤다. 교훈 자료의 이 항목은 중간에서 끊겨 있어 그 뒤 서술은 확인하지 못했다.

## 푸시 알림 ([[push-notifications]])

`telegram-to-push`의 `push-wire`·`push-devices`·`push-notices`·`notice-watch`·`push-device-ui`·`drop-telegram`·`goal-review` 검토에서 나온 교훈이다. 검증 실행 결과는 교훈 자료의 서술이며 이 위키가 다시 실행하지 않았다.

- **L14538.0 — 클라이언트 timeout과 keep-alive 끄기는 transport의 비동기 연결 수립을 끝내지 않는다.** `cmd/theora/push_wire.go`의 전송 소유점이 요청이 취소돼도 DNS·TCP dial과 TLS handshake가 요청과 분리된 transport context로 계속될 수 있다는 점을 놓쳤다. `pushConnections.connect`가 소유 context로 수립하고 `close()`가 늦은 시작을 막고 진행 중 수립을 합류한 뒤 연결을 닫는다. 가짜 dial을 넣은 실제 `http.Transport`와 `net.Pipe` TLS handshake로 취소·합류·10초 기한을 검사했다고 자료는 적는다.
- **L14683.0 — 같은 id·endpoint는 구독의 수명 신원이 아니다.** 늦게 온 만료(404·410) 응답이 같은 endpoint로 다시 등록한 새 구독을 지웠다. `push_devices.go`의 `expire`·`sent`가 flight 시작 때의 구독 값 전체와 현재 저장 값을 같은 잠금 안에서 비교하고, 만료·해제는 같은 기기의 형제 flight를 `cancelFlights`로 취소한다. 명시 해제는 반환 전에 합류한다.
- **L14683.1 — 이미 있는 원자 저장기를 다시 구현하지 않는다.** `push_state.go`의 `pushWrite`가 공용 `writeConfigJSON`의 임의 디렉터리 지원을 쓰지 않고 파일 교체 절차를 복제했다. 공용 writer 호출과 경로 없는 오류 변환으로 바꾸고, 설정·데이터 두 저장이 같은 경로를 쓰게 했다.
- **L14793.0 — 삭제 방지 표식은 "엔진이 만든 전달"의 증거가 아니다.** `newchat` 표식과 request_id만으로 전달 첫 입력을 판정해, 삭제 뒤 같은 접미의 사용자 입력이 알림이 될 수 있었다. 실제 생성 소유자인 `addInputChat`이 대상 chat·turn 출처(`delivery:`)를 같은 transaction에 기록하고 `DesignNotices`가 그 표식만 읽는다. 예약 접두 request_id는 일반 입력·선택 답·사전 조회가 중복 조회 전에 거부한다 ([[storage-sqlite]]).
- **L14793.1 / L14843.0 — 판정의 영향을 분리하지 못하는 테스트는 잘못된 구현도 통과시킨다.** 승인 결정과 턴 완료, 중복 출처의 임계 초과가 한 사례에 섞여 있었고, 예약 접두 사례는 일치하는 이전 요청이 없어 "기존 요청 우선 반환" 경계를 시험하지 못했다. 각 조건을 독립시키고(결정 직후 미답·활성 run 상태에서 재조회, 중복 출처만의 합 45%/중복 계산 90%), 실제로 일치하는 이전 행을 준비해 공개 경계가 거부하는지 확인했다 (`DESIGN §3.3`).
- **L14900.0 — 테스트에서만 쓰는 production 진입을 두지 않는다.** Telegram 검사용 감시 wrapper와 nil push/control 분기를 운영 코드에 남겼다. 감시 진입을 `consoleControl.watchNotices` 하나로 합치고 fixture가 실제 진입을 쓰게 했다.
- **L14900.1 / L14995.0 — 독립 진행·경합 검사는 "시작했다"가 아니라 "그 지점에 도달했다"를 신호로 기다린다.** 느린 A가 끝나기 전에 B가 저장을 마쳤는지, 홈 신호·등록이 같은 잠금에 닿았는지를 최종 위치만으로 추론했다. B 위치의 저장 성공 신호를 기다린 뒤에야 A를 해제하고, `noticeMu`를 `sync.Locker`로 표현해 테스트 래퍼의 Lock 진입으로 두 경로의 도달을 고정한다. 홈 신호·잠금을 제거하는 변이가 실패함을 자료가 확인했다.
- **L14935.0 — 긴 버튼 묶음은 휴대폰 넘침을 책임지는 공용 묶음에 둔다.** 기기 알림의 세 버튼이 짧은 저장·취소용 `key-actions`만 써 본문 밖으로 넘쳤다. `44-settings.js`의 묶음에 공용 `row`를 더했다. 자료는 정적 규칙 확인만 했고 화면 실측은 하지 않았다고 적는다.
- **L14995.1 / L14995.2 — 전용 계약을 지울 때 같이 들어 있던 일반 약속과 일반 설명을 남긴다.** 전용 Telegram 최상위 테스트 안의 받은편지함 검사까지 지워졌고, 채널 이름 삭제가 저장 대화 집계 규칙과 push 사건 범위 문장까지 바꿔 적었다. 일반 약속은 `TestConsoleInbox`와 `docs/core/TESTS.md`로 옮기고, DESIGN §15.2·§18.3·§18.4·§18.11·§19.1·§19.2·§19.11 문장을 실제 조회·수집 경로(`design_choices`·`design_unread`·`pushSystemNotices`, 당시에는 `consoleHandoverInbox`도 포함)와 대조해 고쳤다.
- **L15459.0 — 새 플랫폼 문구는 만드는 순간과 응답 순간에 선택 언어를 쓴다.** push 생성자(`pushJudgeNotice`, `pushStore.test`)가 문구를 한국어로 고정했고 HTTP 응답이 내부 영어 오류를 그대로 냈다. 생성자에 `lang.Current()`/`lang.Text`를 적용하고 `console_push.go`의 `consolePushJSON`을 모든 push 응답의 출력 경계로 삼았다(구독 baseline 실패·상태 파일 오류·공통 보안 거부 포함). 상태 코드·사건 키·저장된 journal 글은 유지한다. 번역 id는 `core/lang/<code>/notice.json`에 있다.

## MCP·증거 ([[mcp-and-landing-check]])

- **L13958.0 — 서버가 준 글과 엔진 소유 식별자를 같은 치환 대상으로 삼지 않는다.** MCP 환경값과 겹치는 증거 이름이 비밀 치환으로 변조되어 `submit_check`와 재열람이 실패했다. `core/agent/mcp.go`의 결합 후 전체 출력 치환과 `core/agent/look.go`의 메시지 이름 치환을 직접 고쳐, 서버 텍스트·오류만 가리고 엔진이 발급한 이름은 결과와 이미지 메시지에서 원문으로 유지한다. 서버 글과 이름을 걸치는 비밀, 출력 절단 경계도 처리했다.

## 비교 보고서 ([[compare-ab]])

- **L13793.0 — 표가 있다는 것과 값이 맞다는 것은 다르다.** 한 쌍이나 표 존재만으로는 중앙값·합 비율·실제 표시를 구별하지 못한다. `cmd/theora/compare_projection_contract_test.go`의 쌍 fixture와 `console_compare_contract_test.go`의 DOM 단언을 서로 다른 세 쌍·심판 사용량·미완료 쌍, 짝수 쌍, 변경 줄 다중 관측으로 고쳤다. 첫 값·평균·비율 평균·심판 비용 포함·화면 행 제거 변형이 각각 실패함을 확인했다고 자료는 적는다.

## 조율자 제거 ([[roles-and-agent-loop]], [[design-chat]], [[config-and-home]])

`remove-coordinator`의 goal-review 검토에서 나온 지적이다. 이 위키는 수정 뒤 검사를 다시 실행하지 않았다.

- **L18156.0 — 설정을 지우면 같은 약속을 설명하는 역할 자산도 맞춘다.** 구현자용 config skill(`roles/implementer/skills/store-and-config.md`)의 Config changes 절이 지워진 조율자의 상속 저장 규칙을 현행 지시로 남겼다. 원인 소유 문단을 현재 `inheritRoles`/`SaveRole` 계약으로 바꿨다: 선택 역할 생략은 꺼짐, reviewer의 object tier 상속, 명시 tier·배열은 비상속, 알 수 없는 역할 제거와 부분 저장·실패 시 파일 보존. 같은 원인의 `roles/advisor/agent.md` 조율자 언급도 지웠다. 근거는 DESIGN §3의 원인 소유·형제 경로 규칙이다.
- **L18156.1 — 소비자를 지울 때 딸린 번역도 형제 키까지 살핀다.** 넘김 자동 지시와 조율자 알림의 소비자를 지우면서 언어 표의 연결 항목이 남아 있었다. 처음 지적한 네 키 외에 같은 자동 처리의 형제 키(넘김 성공·실패 보고, `T-%d` 넘김 분석 제목, Telegram 넘김 답장 도움말)도 언어 파일 여덟 개에서 걷었다. 실제 이력 표시가 쓰는 `{0} 넘김 분석`과 `조율자`는 남겼고 과거에 저장된 원문은 고치지 않았다 ([[screen-terms]]).
- **L18156.2 — 독립 fixture도 응답 계약을 따라 간다.** 설정 화면의 역할 응답이 여섯 역할과 빈 `roles_inherited`로 바뀐 뒤에도 `cmd/theora/console_language_settings_test.mjs`가 지워진 `maestro`와 상속 출처를 준비했다. fixture 준비 지점을 실제 서버 응답에 맞췄고 단언은 바꾸지 않았다. 현재 서버는 `roles_inherited`를 빈 맵으로 내보낸다 (`cmd/theora/console_settings.go`).

## 화면 용어 ([[screen-terms]])

- **L14254.0 — 저장 시점 번역을 파싱·트리거 키까지 넓히지 않는다.** 넘김 대화 제목 줄 `T-%d 넘김 분석`을 `lang.Text`로 감싸면 비한국어 설정에서 저장 제목과 첫 턴 첫 줄이 번역본으로 저장된다. 이 줄은 화면의 제목 변환(`chatTitle`)이 알아보는 키다. 소유 지점이던 `cmd/theora/handover_chat.go`의 `openHandoverChat`(현재는 Telegram 경로와 함께 사라진 파일)이 제목 줄만 원문으로 저장하고 표시 번역은 `views.js.d/08-assistant-turn.js`의 `chatTitle`이 맡는다. retro 카드 접두는 처음부터 원문 저장이고 첨부 머리와 둘째 줄은 파싱 키가 아니라 번역해 저장한다. 근거는 DESIGN §20 "판정·파싱에 쓰는 저장 글은 원문 유지, 화면에서만 번역"과 §20.1이다.
- **L14266.0 — TESTS.md의 계약 문장은 그 이름의 top-level 테스트가 단언한다.** 계약 문장을 적은 이름과 실제 단언이 다른 테스트에 있으면 문장과 `Test<계약 이름>` 대응이 어긋난다. `/status` 실행 목록은 `LanguageNotice`(`checkNoticeDelivery`), 정지 알림은 `TelegramNotices`, 도움말의 `보고자`는 `TelegramConversation`이 직접 단언하도록 옮겼고 중복은 남기지 않았다(뒤의 Telegram 제거로 `TelegramNotices`·`TelegramConversation`과 `/status` 목록은 없어졌고 `LanguageNotice`는 받은편지함 정지 행을 단언한다). 근거는 DESIGN §3.3과 `docs/core/REVIEW-PROTOCOL.md`다. 자료는 `consoleRoleName` 제거·`보고자`→`담당자` 변이로 해당 테스트가 실패함을 확인했다고 적는다.

## 콘솔 ([[console-chat-composer]], [[console-chat-thread]], [[console-account-add]])

- **L13439.0 — 표시 갱신과 사용자의 탐색 의도를 구분한다.** `design.js.d/24-models.js`의 `markModelOption`이 항상 `scrollIntoView`를 실행해 슬라이더를 조작하는 동안 활성 옵션으로 스크롤되어 슬라이더가 화면 밖으로 갔다. `paintModelList(reveal)`·`markModelOption(reveal)`에 탐색 의도를 명시해 메뉴 열기·검색·키보드 목록 탐색만 스크롤한다. 근거는 UI/UX 원칙 11·12와 DESIGN §20.9다.
- **L13770.0 — 줄머리 표식은 접두를 뗀 뒤에 판정한다.** `cmd/theora/console_design.go`의 `designListPreview`가 인용·목록을 떼기 전의 원문 시작만 코드 표식으로 검사해, 인용(`>`)이나 목록(`-`) 안의 코드 펜스 시작 줄이 미리보기로 뽑혔다. 공백 정규화와 접두 제거를 먼저 하고 두 코드 표식을 건너뛰게 했다. 같은 변환을 시작·외부 출처의 답·오류·사용자 글이 모두 쓴다. 테스트(`console_design_contract_test.go`)도 실제 최신 queued 턴과 이전 답을 같은 대화에 두어 선택 순서(`ORDER BY id DESC`, 취소 제외)를 구별하게 고쳤다(L13770.1).
- **L14016.0 / L14135.0 / L14211.0 — CSS는 마크업이 아니라 실제 cascade로 대조한다.** 빈 미리보기 행의 44px 터치 영역 잘림, 대기 버튼의 `border:0`이 공통 `.small-label`에 덮임, 입력 줄 원형 모서리가 ID 기반 `46-controls.css` 규칙에 덮임은 모두 "내 선택자가 이긴다"는 가정이 깨진 사례다. 원인 소유 규칙(`.design-chat-preview`, `button.small-label`, `#design-attach/#design-send/#design-stop`)에서 특이도나 최소 높이를 고쳤고 브라우저 실측은 하지 않았다고 자료는 적는다 ([[console-chat-thread]]).
- **L14067.0 — DOM 소유 위치를 옮기면 그 노드를 겨냥한 반응형 규칙도 옮긴다.** 답 메타가 `.design-bubble-meta [data-fold-content]`로 이동했는데 휴대폰 한 줄 가로 스크롤 규칙이 옛 선택자에 남아 줄바꿈되었다. `38-design.css`의 휴대폰 규칙을 새 상세 줄에 연결했다.
- **L14130.0 — 표시 결정에는 그 표시를 약속한 모든 상태를 넣는다.** `30-send.js`의 `paintSend`가 작성값만 보고 보내기/중지를 정해, 첫 Esc의 중지 강조가 숨은 버튼에 적용되었다. 예고 상태(`stopPress`)를 같은 결정에 넣고 전환 시 포커스도 이었다.
- **L14151.0 / L14151.1 / L14151.2 — 비동기 작성값과 전송 잠금은 요청 수명이 소유한다.** 비활성 대화의 거절 복원이 처리 중인 첨부 저장을 못 보고 내용을 잃었고(`queueFiles`가 후행 저장을 기다리지 않음), 전송 잠금이 editor 교체로 초기화되는 bool이라 복원·화면 전환으로 우회되었으며, 미확인과 확정 거절이 같은 아이콘이었다. 저장 완료까지 `jobs`·`pendingFiles`를 유지하고, 잠금은 `requests` Map의 `sending`·`uncertain`으로 옮기며, rejected는 `alert`·uncertain은 `triangle`로 구별했다 ([[console-chat-thread]]).
- **L14238.0 — 고정 배치는 가시 영역 바닥이 입력부 바닥이라는 가정을 확인한다.** 휴대폰에서 textarea blur 뒤 셸이 내비를 흐름에 되돌려 docked 패널과 입력 줄 사이에 띠가 생겼다. `24-models.js`의 `syncDock`이 내비의 실제 높이를 `--dock-offset`으로 반영한다 ([[console-chat-composer]]).
- **L14544.0 — 가변 열이 고정 요소의 예산을 먼저 가져가게 두지 않는다.** PC 입력 grid가 작성 열 최소 폭을 0으로 두고 프로젝트 열을 `auto`로 두어 긴 프로젝트 이름이 작성 공간을 소진했다. 당시 `38-design.css`의 `--entry-min`이 고정 첨부·동작·수정 제어, 간격, textarea·모델의 최소 몫을 작성 열 하한으로 확보해 프로젝트·모델 트리거가 먼저 줄어들게 했다. 이후 입력부가 두 상태 grid로 바뀌어 그 변수는 없고, 지금은 작성 열 `minmax(28px,1fr)`·프로젝트 `minmax(0,auto)`·모델 `min-width:0`이 같은 원칙을 맡는다. 자료는 시각 배치를 실측하지 않았다고 적는다 ([[console-chat-composer]]).
- **L14774.0 — 모드가 같다는 것이 현재 DOM이 초기화됐다는 뜻은 아니다.** `24-models.js`의 `syncModelMode`가 controller 모드만 비교해 대화 이동·새 대화·재진입으로 교체된 새 입력부에 오른쪽 공간 예약을 적용하지 않았다. 마지막으로 초기화한 menu(`modelModeMenu`)와 비교해 새 DOM마다 예약·숨김을 다시 적용한다. 자료는 이 비교를 제거하면 예약 단언이 실패함을 확인했다고 적는다.
- **L14774.1 — 자식 auto popover의 light-dismiss 경계는 부모 표면 전체와 같지 않다.** 부모 설정의 강도·Fast를 포인터로 조작하면 오른쪽 목록이 닫혔다. 목록을 `popover=manual`로 바꾸고 부모 `onbeforetoggle`에서 닫아 두 표면의 수명을 모델 controller가 소유한다. 바깥 닫힘·Esc·부모의 빠른 재열림·비PC 전환을 함께 다뤘다.
- **L14804.0 — 모드 전환의 포커스 보존은 사라지는 모든 대상을 센다.** 처음에는 목록 안 포커스만 이었고 PC 전용 모델명·컨텍스트 읽기(`#design-context-read`) 포커스는 비PC 전환에서 잃었다. 이제 각각 검색칸·모델 버튼으로 잇는다. 같은 원인으로 숨는 다른 PC 요소는 CSS·템플릿 경로를 확인했다고 자료는 적는다.
- **L14626.0 — 공용 아이콘 세트에 없는 키를 가정하지 않는다.** 사진 뷰어의 이전·다음 버튼이 없는 `V.icons` 키를 참조해 기호 문자로 표시되었다. 존재하는 `V.icons.down`을 양쪽에 쓰고 `39-photo-viewer.css`에서 각각 회전한다. 같은 잘못된 키는 대화 모듈에서 더 없었다고 자료는 적으며 모양은 자동 단언하지 않는다 ([[console-photo-viewer]]).
- **L14708.0 — 요소를 소유한 쪽과 브라우저 API가 허용하는 대상은 같지 않을 수 있다.** Fullscreen API가 받지 않는 `dialog` 자체를 전체화면 대상으로 요청했다. dialog 안 `.photo-surface`를 native 소유자로 두고 요청·`fullscreenchange`·Esc/cancel·닫기·늦은 결과·CSS `:fullscreen`을 모두 그 표면에 맞췄다. 자료는 dialog 요청을 거부하고 연결된 표면을 수락하는 fixture로 성공·해제·거부·닫기·늦은 완료를 검사했다고 적는다.
- **L14708.1 — 하나의 제스처 변환을 두 단계로 나누어 제한하지 않는다.** 핀치의 배율 변경과 중심 이동 사이에 경계 제한·그리기가 끼어 손가락 아래 사진 지점이 밀렸다. `zoomPhoto`가 배율과 이동을 함께 계산한 뒤 한 번만 그리고, 휠·버튼·키보드는 이동량 0으로 같은 함수를 쓴다.
- **L14708.2 — 도구 버튼은 UI 표준의 버튼 유형을 따른다.** 사진 도구가 기본 크기 텍스트 버튼이었다. 네 도구가 `small-label`을 쓰고 나중에 선언된 공통 버튼 스타일보다 이기도록 터치 크기 선택자를 올렸다(`.small-label.small-label`). 실제 모양은 착륙 뒤 관찰 몫이다.
- **L15549.0 — 포커스 분류는 새 동작 종류를 모르면 부모 동작으로 합친다.** 말풍선 복사 버튼을 추가하자 `14-draw.js`의 `focusFoldKey`/`applyFolds`가 메시지 안 포커스를 펼침 중심으로만 나눠, 대기 글의 복사 버튼 포커스가 부모 대기 펼침으로 바뀌거나 버려졌다. 다음 Enter·Space가 복사가 아니라 펼침을 실행하는 문제다. 분류 소유 지점에서 복사 종류·식별자를 `copy:<종류>:<id>` 키로 따로 보존·복원했다. 또 `16-contents.js`의 `updateContents`와 `26-files.js`의 `renderQueue`가 stream 재부착(`mountStream`) 전에 복원해 후보 버튼을 찾지 못했으므로 두 호출을 `mountStream` 뒤로 옮겼다. 폭 전환·`paintPanels`의 `applyFolds`와 로컬 `paintLocal`도 같은 분류를 쓰는지 확인했다. 자료는 수정 전 세 포커스 단언이 실패함을 확인했고 대기열 결과를 상세 재조회 보류 상태에서도 검사해 뒤따르는 복원이 결함을 가리지 않게 했다고 적는다 ([[console-chat-thread]]).
- **L14829.0 — 소유권을 옮기는 콜백은 그 소유권에 딸린 모든 식별자를 옮긴다.** 새 대화 첫 수용 때 `showAccepted`의 `adopt`가 `chatID`만 채택하고 열린 뷰어의 `chat`·`source`를 빠뜨려 뷰어 복귀 조건이 어긋났다. 같은 콜백에서 함께 옮겼고 늦게 도착한 다른 대화의 수용은 기존 `active()` 검사가 막는다.
- **L14864.0 — 한 이름의 불리언이 여러 소유권을 뜻할 수 있다.** `14-draw.js`의 `sameChat`은 chat 0 작성값 유지를 뜻하는데 뷰어 정리에도 쓰여 출처가 바뀌어도 이전 출처의 사진이 남았다. 출처 갱신 지점에서 출처를 따로 비교해 `closePhoto(false)`를 부른다 ([[console-photo-viewer]]).
- **L15969.0 — 같은 특이도의 공용 규칙이 뒤에 오면 말풍선 전용 크기 제한을 덮는다.** 내 글 첨부 격자(`chat-media-layout`)에서 `38-design.css`의 말풍선 전용 미리보기 규칙과 뒤의 공용 `.design-file canvas`(`max-width:96px`)가 같은 특이도(0,1,1)라, 셀 상대 `max-width:100%`가 덮여 좁은 사진 격자에서 미리보기가 겹쳤다. 크기를 소유하는 선택자 `.design-bubble-files .design-file :is(img,canvas)`에 `.design-file` 경계를 넣어 (0,2,1)로 이기게 했고 좁은 폭 전용 회피 분기는 두지 않았다. 저장 `img`와 sending·uncertain·rejected 로컬 canvas가 같은 규칙을 쓰며 작성창·결정 카드의 공용 규칙과 사진 뷰어 규칙은 그대로다. 자료는 같은 tree의 TestConsoleChat·TestConsolePhotoViewer와 구조 검사 통과를 적고 브라우저 실측은 주장하지 않는다 ([[console-chat-thread]]).
- **L15215.0 — 공용 규칙의 쌓임 순서는 위치가 바뀌어도 따라온다.** PC 모델 목록의 결과 개수가 검색칸 배경 뒤에 가려졌다. 공용 `.menu-search`(`18-settings-menus.css`)의 sticky `z-index:2`가 flex 항목의 static 위치에서도 쌓임 순서를 만들어 입력 배경이 겹쳐 놓인 `#design-model-count` 위에 그려진다는 점을 놓친 것이다. 소유 규칙 `38-design.css`에서 `#design-model-side .menu-search`를 `position:static;z-index:auto`로 되돌리고 개수에 `z-index:1`을 명시했으며 공용·비PC 규칙은 바꾸지 않았다. 자료는 같은 tree의 TestConsoleChat·TestConsoleScreen·TestConsoleTheme 통과를 적고, 실제 브라우저 외형은 착륙 뒤 관찰로 남긴다 ([[console-chat-composer]]).
- **L16228.0 — 사용자 대상은 태그 이름이 아니라 의미 경계로 예외를 정한다.** 마우스 제스처의 "이미지는 기본 메뉴 유지" 예외가 `img`·SVG `image` 태그만 보아, canvas로 그리는 첨부 미리보기와 사진 뷰어의 실제 사진이 일반 영역으로 취급되어 제스처가 시작됐다. `21-mouse-gestures.js`의 `mouseNativeTarget` 선택자에 `[role="img"]`를 더했다(미리보기 `26-files.js`와 뷰어 `27-photo-viewer.js`의 canvas가 이 속성을 가진다). 자료는 console의 canvas 생산 경로를 검색해 다른 canvas는 표시하지 않는 가공 경로임을 확인했고, 실제 file input→미리보기→사진 뷰어 이벤트 경로와 그린 PNG 바이트까지 확인하는 테스트를 `TestConsoleMouseGestures`에 더했다고 적는다 ([[console-mouse-gestures]]).
- **L16228.1 — 입력 수명의 모든 이벤트를 같은 단계에서 받는다.** 문서 리스너가 시작·이동·종료·정리를 버블링으로 받는다고 가정해, 테마 샘플(`bindSample`)처럼 자손이 전파를 막는 영역에서 우클릭 시작을 놓쳐 기본 메뉴가 나왔다. 시작만 고치지 않고 pointerdown/move/up/cancel/lostpointercapture/contextmenu를 모두 문서 capture로 바꿨고(auxclick·keydown은 원래 capture), 샘플 컴포넌트는 고치지 않았다. 실제 `/settings/theme` 탐색 뒤의 샘플 본문에서 단순 우클릭 억제·U 이동과 같은 샘플 안 input/link 예외·OFF·왼쪽 입력을 구분해 검사한다 ([[console-mouse-gestures]]).
- **L16563.0 — 세로 흐름을 위한 공통 규칙을 새 가로 구조가 그대로 받지 않는지 본다.** 계정 추가 dialog의 가로 머리(`.account-heading`: 뒤로 버튼 + `h2`)가 `54-dialogs.css`의 `dialog h2{flex:none}`(세로 dialog의 제목 높이 보존용)을 받아 긴 공급자 이름이 줄어들지 않고 잘렸다. 공통 규칙을 건드리지 않고 원인을 소유한 `.account-heading`에서 버튼 `flex:none`과 제목 `flex:1;min-width:0`을 나눴다. 모든 공급자의 API/선택 제목이 이 머리를 함께 쓰므로 한 규칙이 함께 고친다. 일반 dialog `h2`와 휴대폰 제목의 내부 가로 스크롤 규칙은 그대로다. 자료는 같은 diff에서 `settingsBrowser`와 구조 검사 통과를 적고 CSS/px 자동 단언은 더하지 않았으며 실제 화면 관찰은 착륙 뒤 운영자 확인으로 남긴다 ([[console-account-add]]).
- **L16840.0 / L16902.0 — 대기 완료는 저장 성공이 아니며, 공유 상태의 정리 경로는 모두 최신 쓰기의 소유권을 확인한다.** 당김 새로고침의 이탈 보호가 `chatIdle()`의 대기 완료와 현재 입력창·첨부 유무만으로 충분하다고 가정했는데, `10-compose.js`의 저장 오류가 작성값 소유권까지 버렸고 비가시 첨부 writer(`26-files.js`)도 같았다. 그래서 화면을 떠난 뒤 실패한 첨부 저장이나 다른 빈 입력창으로 교체된 초안이 확인 없는 재로딩으로 이어질 수 있었다. 저장 소유 지점의 `storeCompose`가 두 writer를 모아 `pendingFiles` 항목의 글·바이트와 `unsaved`를 같은 스냅샷의 성공까지 유지하고 `chatIdle()`이 남은 `unsaved`를 포함한다. 뒤이어 거절 인계(`30-send.js`의 `restoreRequest` 비가시 경로)의 `finally`만 최신 미저장 값을 확인하지 않고 항목을 지우는 것이 발견되어, 해제 규칙을 `releaseCompose` 하나(`jobs`·`unsaved`·현재 항목 신원 확인)로 모아 세 경로가 모두 부른다. 자료는 실제 IndexedDB `tx.onerror`로 실패를 만든 검사와, 보내기·HTTP 400·A 저장 보류·재방문 B 입력·B만 저장 실패의 순서를 직접 제어한 회귀 행을 `TestConsolePullRefresh`에 더했다고 적는다. 이 위키는 실행하지 않았다 ([[console-pull-refresh]]).
- **L16840.1 — 가시성 판정은 시작 대상과 조상 경로를 구분한다.** `21-pull-refresh.js`의 `pullPathValid`가 모든 조상에 `checkVisibility()`를 요구해, 자기 CSS 상자가 없는 `display:contents` 조상이 낀 보이는 답 본문의 당김을 거부했다. 현재는 시작 대상에만 가시성을 요구하고 조상은 연결·부모 관계·`hidden`/`inert`·`display:none`·`scrollTop`으로 구분한다(contents는 경로에서 제거하지 않아 제거·비활성 취소도 유지). 자료는 실제 답 템플릿 일반 글에서 move 소비·정상 reload와 같은 조상의 none/hidden/inert 취소를 검사한다고 적는다 ([[console-pull-refresh]]).
- **L16840.2 / L16840.3 — 새 겹침 표시는 같은 컨테이너 자식들의 쌓임 순서와 간격 토큰을 대조한다.** 당김 표시(`53-pull-refresh.css`)의 `z-index:4`가 같은 stage의 전체 폭 Task·프로젝트 상세(`z-index:6`+배경) 아래에 가려졌고, `padding:6px 12px`가 간격 토큰 표준을 벗어났다. 표시 소유 규칙 한 곳에서 `z-index:8`과 `--sp-2`/`--sp-3`/`--sp-6`으로 고쳤다. 모양 자동 단언은 없고 실제 화면 가시성은 착륙 뒤 관찰로 남았다 ([[console-pull-refresh]]).
- **L13508.0 — flex 자식의 min-content가 부모 하한이 된다.** 모델 도구의 일반 flex min-content가 긴 모델 이름의 intrinsic 폭을 부모 하한으로 올려 모델 버튼 축소를 막았다. 부모 하한만 0으로 바꾸는 임시 수정은 자식의 최소 폭을 외부 flex 배분에 전달하지 못해 버렸고, 소유 지점인 모델 도구 내부에 최소 80px grid 트랙을 두는 방식으로 고쳤다고 자료는 적는다. 지금의 입력부는 별도 설정 줄과 `.design-model-tools`가 없는 구성이라(`console.css.d/38-design.css`에서 검색되지 않음) 이 CSS 자체는 남아 있지 않다. 원리, 즉 최소 폭은 내부 overflow가 아니라 바깥 폭 배분 단계에서 보장해야 한다는 점만 유효하다.

## 정리 작업의 삭제 경계 ([[config-and-home]], [[gate-and-quality-rules]], [[git-and-publishing]])

`cleanup-support`의 교훈이다. 아래 검사 결과는 교훈 자료의 서술이며 이 위키는 다시 실행하지 않았다.

- **L18254.0 — 삭제할 파일 안의 테스트가 모두 삭제 대상 동작의 테스트는 아니다.** 수동 예외 장치(`exceptions.go`·`manifest.go`)와 함께 `exceptions_test.go`를 파일 단위로 지우면서, 그 안에 있던 자동 예외 분류의 검증도 사라졌다. 남는 동작(`internal/structurecheck/automatic.go`의 invalid UTF-8 fail-closed, package 앞 표준 generated header 인정, vendor·중첩 testdata·generated의 parse 생략과 `fixtures/`의 일반 parse)의 테스트 세 개를 기대값 변경 없이 `internal/structurecheck/source_test.go`로 옮겼다. 지운 동작의 테스트만 지운다는 규칙은 파일이 아니라 동작 단위로 적용한다. 정책 digest 전용 테스트처럼 소비자와 함께 사라져 지킬 동작이 없는 경우만 삭제한다 ([[gate-and-quality-rules]]).
- **L18282.0 — 앞 케이스가 남긴 파일 상태에 기대는 거부 테스트는 빈 검사가 될 수 있다.** 프로젝트 파일의 `project` 밖 키 거부 케이스가 홈 공용 파일에 남은 앞 행의 오타 때문에 어떤 경우에도 실패했고, 단언이 `err == nil`만 보아 `ownSettings`를 지워도 통과했다. 지금 `core/config/unknown_contract_test.go`의 `checkConfigUnknownKeysRejected`는 공용 파일을 `{}`로 다시 쓰고, 두 프로젝트 파일 행을 표로 돌려 거부된 키 이름(`limits`, `landing`)을 오류에 요구하며 `Load`와 `ParseWith`를 모두 본다. 자료는 `ownSettings` 호출을 막아 이전 테스트가 통과하고 새 행이 실패함을 확인했다고 적는다 ([[config-and-home]]).
- **L18302.0 — 가로채기 지점이 계약의 경계에 실제로 닿는지 확인한다.** `cmd/theora/install_home_contract_test.go`의 혼합 실패(`context.Canceled` 결합) 보존 검사가 첫 `PrepareIntegration` 호출을 Tick 안으로 가정했지만 실제로는 Run→Reset에서 먼저 불려, 지키려던 분류 경계를 우회했다. 시작 chat pass의 `RemoteHead`에서 `errors.Join(context.Canceled, failure)`를 돌려주는 fixture로 바꿔 `designer.go`의 혼합 실패가 스케줄러의 `endRun`/`runFailure`를 지나게 했다. Tick 자체 분류는 `core/engine/contract_restart_test.go`가 따로 유지한다. 자료는 `runFailure`의 혼합 오류 보존을 임시로 빼면 두 사례가 실패했다고 적는다.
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

