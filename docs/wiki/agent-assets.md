---
description: 구현자가 만드는 개발 도구·스킬 후보의 격리 저장, 제한된 읽기·실행, 독립 검토용 고정, done 뒤 홈 게시, 관련성 기반 스킬 선택의 구조와 이유
---

# 후보 도구·스킬과 공용 게시

설계 `docs/design/decide-and-record.md` §4–§6의 결과다. 구현자는 개발에 쓸 보조 도구와 스킬을 **제품 diff도 홈도 아닌 자기 소유 후보**로 저장하고, 독립 검토가 같은 바이트를 읽어 통과시킨 후보만 Task가 durable done이 된 뒤 홈 `~/.theora/`에 공유한다. 판단 기록은 [[implementation-decisions]]에 있다. 정본 절은 `docs/core/design/07-agent.md`·`12-roles.md`·`13-security.md`, 테스트 계약은 `docs/core/TESTS.md`의 `CandidateAssets`·`AssetAccess`·`AssetReview`·`AssetPublication`·`AssetRequests`·`SkillSelection`이다.

## 한눈에 보는 흐름

1. **저장** — `save_skill`/`save_tool`이 `<project>/.theora/agent-assets/<goal>/<task>/a<attempt>/<owner-run>/` 아래 완성 후보를 만든다.
2. **사용** — `{assets}`·`{tools}` 별칭으로 자기 후보와 홈 공용 도구를 읽고 `run`의 정확한 argv 인자로 실행한다.
3. **고정** — capture 단계가 후보 목록(manifest: 파일 경로와 파일별 digest)을 만들어 검토 packet에 붙인다. 후보 파일을 다시 복사하지 않고 저장 때 만든 그 디렉터리를 가리킨다.
4. **검토** — 같은 Git candidate라도 manifest digest가 다르면 이전 PASS·검토 대화를 재사용하지 않는다.
5. **게시 요청** — done 직전 검토·manifest를 가리키는 `asset_request` note를 남긴다.
6. **게시** — durable done 뒤에만 tick/reset이 후보 디렉터리를 다시 검증해 홈에 게시하고 후보별 `asset_result`를 남긴다. 후보 파일이 실제로 한 번 더 복사되는 곳은 이 홈 게시와 Goal 수정 검토의 합친 읽기 루트(아래)뿐이다 (`assets-copy-once`).

## 저장 (candidate-save)

- 도구 스키마는 구현자에게만 붙는다 (`core/agent/schema.go`의 `assetSchemas()`, `core/agent/role_tools.go`의 `acceptTerminal`). 검토자·원인 판정 등 다른 역할에는 없고 `Without`로 뺄 수 있다.
- `save_skill{role,name,description,body}`: 알려진 역할 이름, 기존 Skill 이름 규칙(`skillNameValid`), 한 줄 1–200 rune 설명, 1–16,000 rune 본문. `save_tool{name,description,files[{path,content}]}`: UTF-8 텍스트 묶음. 경로는 묶음 상대이며 중복·대소문자 별칭·절대 경로·`..`·`.git`/`.theora`/`go.mod`/`tool.json` 이름·Windows 금지 문자를 거부한다. `tool.json`은 엔진이 이름·설명·파일별 digest로 만들며 입력으로 덮을 수 없다 (`core/agent/assets.go`의 `parseAssetInput`, `toolFiles`, `assetFilePath`).
- 계약 스킬이나 내용이 다른 홈 스킬과 같은 이름이면 덮지 않고 충돌 오류다 (`skillConflict`). 같은 이름·같은 바이트는 통과한다.
- 완성 방식: 정렬한 경로+바이트의 SHA-256 `assetDigest`를 구하고, 소유 루트의 `skills/<role>/<name>/` 또는 `tools/<name>/` 아래 `.asset-*` staging에 모두 쓴 뒤 `<digest>` 이름으로 rename한다 (`writeAsset`, `writeAssetFiles`). 같은 digest가 이미 있으면 내용을 대조해 멱등 성공이다. 쓰기·rename 실패는 완성 후보로 노출되지 않는다. 성공하면 엔진이 확인한 `owner/kind/role/name/digest`를 note `asset_candidate`로 남기고, note 기록이 실패하면 방금 만든 후보를 지운다. 반환 문구에 skill 본문이 들어 있어 작성자는 그 run 안에서 바로 쓸 수 있다.
- 링크·특수 파일 거부는 `inspectAssetPath`/`assetModeAllowed` 한 곳이 mode 전체를 본다. 디렉터리 junction은 `ModeIrregular`가 섞여 일반 디렉터리처럼 보일 수 있어 `IsDir`만으로 판정하지 않는다 ([[review-lessons]]). 기존 후보 재사용(`matchAsset`)과 홈·계약 충돌 검사도 같은 함수를 쓴다.
- 소유자는 엔진이 정한다 (`core/engine/asset_candidates.go`의 `bindAssets`): 이어가는 부모 구현 run들은 그 attempt의 첫 `implement` run id를 공유하고, lane은 자기 run id를 쓴다. 모델 인자로 소유자·Task·홈 경로를 고를 수 없다. 새 attempt는 이전 후보를 자동으로 쓰지 못하고 다시 저장해 채택한다.

## 사용 (candidate-use)

- `read_file`/`list_dir`의 `{assets}/…`는 `Spec.AssetRoot`(구현자는 자기 소유자 후보 루트, 검토자는 attempt의 후보 루트 `…/a<attempt>/`) 안만, `{tools}`는 목록과 `{tools}/<name>/…`만 풀린다 (`core/agent/asset_paths.go`의 `assetPath`, `assetFileTool`). 구현자·검토자만 `{assets}`를 읽고, 쓰기 도구는 별칭에 대해 `assets are read-only`로 거부한다. 일회용 파일은 `{tmp}`, 제품 코드는 worktree에 둔다.
- `{tools}` 목록은 후보(구현자만, `candidate:<digest>`)와 홈(`home`) 도구를 이름·설명·출처로 보여 준다. 같은 도구에 후보 digest가 둘 이상이면 `{tools}/<name>/<digest>/…`로 골라야 한다 (`toolAssetDir`).
- `run` argv의 정확한 `{tools}/<name>/…` 인자만 실제 절대 경로로 확장하며(`expandAssetArg`, `core/agent/paths.go`에서 호출) 구현자·checker에게만 허용된다. 명령 실행기와 고정 Git 거부·무출력 한도는 그대로이며 이 확장은 그것을 우회하지 않는다 ([[implementer-commands]]).
- 완성 전 staging(`tools/<name>/.asset-*`, `skills/<role>/<name>/.asset-*`)만 접근·목록에서 막는다. 완성된 도구 내부의 `.asset-` 이름 파일은 정상 파일이다 — 위치와 무관한 접두 차단은 정상 후보를 거부했던 실수였다 (`assetStageParent`, `assetStagePath`).

## 검토용 고정 (asset-review)

- `captureForRound`(`core/engine/round_stages.go`)가 capture 전에 `freezeAssets`(`core/engine/asset_review.go`)를 부른다. 현재 attempt의 부모 구현 run 노트와, 부모 `submit` 결과 또는 과거 `ask_user` 도구 결과가 `## lane N run ID`로 **합류했다고 보고한 lane**의 노트에서 후보를 모은다. 같은 owner/kind/role/name은 **마지막 note로 교체**한다(옛 digest를 게시 대상으로 남기지 않지만 과거 후보 파일은 지우지 않는다).
- **새 복사본이 없다.** `freezeAssets`는 후보 디렉터리(`<owner>/tools/<name>/<digest>/` 또는 `<owner>/skills/<role>/<name>/<digest>/`)를 `collectReviewAsset`으로 읽어 파일 수·digest를 확인하고 파일별 sha256만 모은다. manifest는 후보별 파일 경로(`{assets}/<owner>/tools/<name>/<digest>/<파일>` 꼴, attempt 루트 기준)와 digest의 JSON이고 그 JSON의 sha256이 manifest digest이다. 예전에는 이 내용을 `…/a<attempt>/snapshots/<manifest digest>/`에 0400 파일로 다시 써서 검토용 사본을 만들었으나 지금은 그 경로도 사본 쓰기 코드도 없다. 저장 때 digest 이름으로 rename한 후보가 이미 내용 주소 디렉터리이기 때문이다. capture 결과에는 `asset_manifest`·`asset_root`(= attempt 후보 루트)·`asset_digest`, 검토 결과에는 `asset_digest`가 함께 기록된다 (`assetStageResult`).
- 검토 packet은 `# Asset manifest`와 결정 원문을 싣고(`reviewPacket`), reviewer의 `AssetRoot`가 attempt 후보 루트라 manifest 경로를 읽기 전용으로 열 수 있다. 읽기 전 `reviewAssetSnapshot`(이름만 남았고 파일 사본을 만들지 않는다)이 manifest digest·루트 위치(`assetRoot`가 기대 attempt 루트와 같은지)·파일 digest를 다시 대조해 바이트를 읽는다. 읽지 못한 후보를 PASS로 간주하지 않는다.
- PASS·검토 대화 재사용은 `(candidate commit, manifest digest)` 쌍에만 적용한다. `assetReviewPassed`(`core/engine/round_stages.go`)가 이전 검토의 `verdict=pass`와 `asset_digest` 일치를 요구한다(재시작 재개가 capture부터 다시 하도록 바뀌어, 이어가던 검토 대화를 재개하던 `reviewEntry` 갈래는 없다).
- 재시작: 예전에는 `selectRestartEntry`(`restart_stages.go`)가 모든 분기 앞에서 `loadAssetCapture`로 manifest를 복원했다. 이 파일과 중간 재개는 `cleanup-engine-restart`에서 없어졌고, 열린 attempt는 capture부터 다시 하므로 새 capture가 manifest를 다시 고정한다([[task-lifecycle]], [[review-lessons]]). `loadAssetCapture`(`core/engine/asset_publish.go`)는 게시 판정, Goal 검토 자료(`goal_assets.go`), 비교 심판 packet(`loadAssetCapture`+`reviewPacket`, `core/engine/grade.go`)이 쓴다.
- Goal 최종 검토: `goalReviewAssets`가 합쳐진 Task들의 결정과 manifest를 packet에 붙이되 파일을 모으지 않고, 읽기 루트를 Goal의 후보 루트 `…/agent-assets/<goal>`로 준다. Task별 manifest의 `{assets}/`는 `{assets}/<task>/a<attempt>/`로 바꿔 같은 디스크 배치를 가리킨다 (`goalReviewAssetFiles`). 검토가 수정을 요구해 이어지는 수정 Task의 검토에서는 `goalFixReview` → `goalFixAssets`가 같은 수집을 재사용해 "기존 Task의 고정 검토 자료"로 보여 주고, 이 경우에만 기존 Task 파일과 현재 수정 후보를 합친 읽기 루트(`…/goal-review/reviews/<digest>`)를 `WriteAsset`으로 새로 쓰고 `reviewAssetRoot`로 준다. 이 역사 자료는 현재 Task의 게시용 manifest에 들어가지 않는다 (`core/engine/goal_assets.go`의 `reviewAssetSpec`).

## 완료 뒤 공용 게시 (asset-publish)

- done 전환 직전 `applyCompleted`(`core/engine/scheduler.go`)가 `requestAssets`(`core/engine/asset_publish.go`)를 부른다. 성공한 마지막 검토가 PASS이고 manifest digest가 맞으며 완료 run의 candidate·commit이 일치(`assetCompletionMatches`)할 때만 `asset_request{candidate,commit,manifest,root,digest}` note를 쓴다. 맞지 않으면 오류라 done으로 가지 않는다. 같은 run의 같은 요청은 멱등, 다른 요청은 오류다.
- 게시는 `Engine.Tick`의 `publishAssets`(`scheduler.go`)와 `Reset`의 `resetAssetState`(decisions 완결 뒤 `publishAssets`)가 한다. **요청 선택은 store가 먼저 한다**: `Store.PendingAssetRequests`(`core/store/asset_requests.go`)가 done Task이며 `commit == merged_commit`이고 후보 중 하나라도 결과(`published`/`conflict`)가 없는 요청만 고르고 그 결과 note만 읽는다. 완료 Task의 전체 대화 이력을 매 tick 읽지 않게 하려는 경계다. 새 표·worker·타이머는 없다.
- `publishAssetRequest`는 요청에 적힌 manifest·루트·digest로 후보 디렉터리를 다시 검증한 뒤 홈 `assets.lock`(`codex.LockFile`, ctx 취소를 따름) 아래에서 결과 없는 후보만 게시한다. 스킬은 `<home>/skills/<role>/<name>.md`, 도구는 `<home>/tools/<name>/`다. 같은 내용은 `published`(멱등), 다른 내용이면 덮지도 개명하지도 않고 `conflict` 결과와 WARN을 남긴다. 후보마다 `asset_result{index,status}` note를 쓰므로 부분 성공 뒤 중단·rename 뒤 note 전 중단도 내용 동일성으로 남은 것만 완결한다. 후보 파일 변조나 I/O 오류는 성공 처리하지 않고 요청을 미소비로 둔 채 다음 tick/reset에서 다시 시도한다(WARN `asset publication pending`). done이나 main을 되돌리지 않는다.
- 후보 원본은 자동 삭제하지 않으며 worktree·출력 정리가 이 루트를 지우지 않는다. 과거 done Task는 요청이 없어 소급 게시하지 않는다.

## 스킬 선택 (skill-select)

- 목록 조립(`readSkills`, `core/agent/skills.go`): 선택된 역할 계약의 `skills/`(계약 출처 우선순위는 기존 `ContractPath`), 홈 `skills/<role>/`, 그 작성자의 후보를 합친다. 같은 이름은 먼저 읽은 쪽, 즉 **계약 > 홈 > 후보**가 이긴다. 형식이 잘못된 파일은 WARN으로 건너뛴다. 한 출처의 부재가 다른 출처를 막지 않는다. 20개 상한은 없다.
- 구현자의 후보 스킬은 엔진이 note에서 계산한 `SkillVersions`(이름→최신 digest, `core/engine/skill_select.go`)가 있는 것만, 그 digest로 읽는다.
- 선택은 `RequestFrame` 고정 전에 `selectGuidance`가 `Spec.SelectSkills`를 호출해 한다. 엔진 구현 `selectSkills`는 Task의 `judgeInput`(작업·범위·최신 지적)과 각 스킬 description을 판정 서비스의 기존 `judgeCall`(purpose `lessons`, `Judge.Nouls`)에 보내고 **p ≥ 0.7**을 이름순으로 남긴다. 외부에는 작업 자료와 description만 가며 본문·도구 소스·결정 원문은 보내지 않는다. 점수 누락·범위 밖 값, 판정 비활성·미지원·월 상한·401 중단·실패에는 유효 후보 전부를 이름순으로 넣고 사유를 note `skills`에 기록한다. 부모 ctx 취소는 오류로 전파한다(fail-open으로 덮지 않음). Task가 없는 run은 `SelectSkills`가 없어 전체를 쓴다 ([[judge-service]]).
- 고른 스킬의 이름·설명·본문은 run의 `RequestFrame`에 고정되어 run 중 바뀌지 않고, 새 run은 다시 고른다. lane과 비교 run은 각자 자기 run id로 `bindSkillSelection`을 건다 (`core/engine/lanes.go`, `compare.go`).

## 확인하지 못한 것과 주의

- 후보 사용은 free-task-run(고정 Git 거부·자격 제거·무출력 한도)에 기대며 그 보호를 재구현하지 않는다. 명령 정책은 [[implementer-commands]]를 본다.
- 착륙 뒤 운영 관찰(새 엔진·임시 프로젝트·임시 홈에서 후보 작성·검토·done·다른 프로젝트의 다음 run 로드)의 결과는 이 위키가 확인하지 못했다. 교훈 자료는 Windows 실행에서 링크 mode를 관찰했다고 적으며 다른 플랫폼의 링크 fixture 실행은 확인하지 못했다.
- 코드 위치 요약: 저장 `core/agent/assets.go`, 읽기 `core/agent/asset_paths.go`, 엔진 `core/engine/asset_candidates.go`·`asset_review.go`·`asset_publish.go`·`goal_assets.go`·`skill_select.go`, 저장소 `core/store/asset_requests.go`.
