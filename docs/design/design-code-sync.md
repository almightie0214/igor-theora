# 설계 문서와 코드를 서로 맞춘다 (design-code-sync)

문서가 맞는데 코드가 다르게 동작하던 곳은 코드를 고치고, 코드가 현재 동작인데 문서가 낡은 곳은 문서를 현재 코드대로 고쳐 DESIGN·브리프·역할 계약·TESTS.md가 지금 코드와 같은 말을 하게 한다.

## 0. 결과

사용자 요청(2026-10-24): "코드와 문서가 일치하는지 확인해줘." 확인 결과를 받은 뒤 "코드 결함 5건과 문서 불일치를 .theora/drafts에 Goal 초안으로 써줘."

결정(설계 세션, DESIGN과 가장 맞는 가장 단순한 선택):

- 문서가 정한 동작을 코드가 어긴 곳은 코드를 고친다. 그 밖의 불일치는 문서를 현재 코드대로 고친다(docs-current: 문서는 현재 동작과 이유).
- Maestro escalate의 Telegram 전송은 정해진 사양이다(사용자 결정). 진행 중 Task에서 tell 뒤 Maestro가 사람에게 넘긴 escalate도 Telegram으로 간다. 그래서 Telegram의 이 동작은 코드가 정본이고 §12.4·§19.1을 그대로 고친다. 받은편지함·브리핑과 Telegram이 공유하는 것은 막힘 넘김 판정(`TaskHandedOver`)과, 사람 면이 읽는 Maestro 알림에서 사람 대상이 아닌 escalate 내용을 빼는 원천 하나다. 막히지 않은 Task의 사람 넘김 수명을 새로 정의하지 않는다.
- `restart` 도구는 지금처럼 인자를 받지 않는다(문서를 고친다). `retry`의 `reason`은 선택이다(문서를 고친다).
- 설정 저장은 최상위 키 순서·들여쓰기를 다시 쓰는 현재 방식을 유지하고 문서를 고친다. 로더의 병합 의미(구조체 필드·map 원소·역할 상속)를 저장기에서 다시 흉내 내지 않는다. 같은 최상위 키가 대소문자만 달리 여러 번 나오거나 아는 키가 소문자 표기가 아니면, 저장은 파일을 바꾸지 않고 그 키를 알려 주는 오류로 끝난다. 값을 조용히 잃는 대신 사람이 한 번 정리하게 한다.

결과:

- 재빌드 판정과 로컬 main 전진 중 git 조회가 실패해도 엔진은 멈추지 않고 WARN을 남긴 뒤 1분 뒤 다시 판정한다.
- 받은편지함·Telegram(🧭·❓ 본문)·브리핑은 사람 대상(to human 또는 생략)이 아닌 Maestro escalate의 내용을 보이지 않는다. 같은 알림의 한도 도달은 그와 별개로 지금처럼 보인다. 이전 human escalate가 남아 있어도 최신 designer escalate의 본문은 사람에게 가지 않는다. Telegram은 사양대로 진행 중 Task의 Maestro human escalate도 보낸다.
- import 정책이 삭제된 `core/release`를 허용하지 않고 `cmd/affected`의 비표준 import를 거부한다.
- 설정 저장이 중복·비표준 표기 최상위 키가 있는 파일의 값을 잃지 않고(저장 거부), object 형식 역할의 빈 필수 값은 로드 오류다.
- 아래 §1의 문서 항목이 현재 코드와 같은 내용을 말한다.

확인 방법:

- 리뷰 전 필수(엔진 후보 gate 안의 완료 조건 테스트):
  - core/engine `TestRebuild`·`TestLocalMain`: head 조회 실패, binary revision `CommitExists` 실패, 로컬 main 조상 판정 실패에서 Tick이 오류 없이 돌아오고 WARN과 1분 재시도가 남는다. 1분 안에 다른 wake로 tick이 와도 같은 git 호출·WARN이 반복되지 않고, 1분 뒤 tick이 다시 판정한다.
  - core/store `TestMaestroNotices`, cmd/theora `TestTelegramNotices`·`TestConsoleInbox`, core/briefer `TestBriefPacket`: needs_input blocked에서 `human escalate H → designer escalate D`일 때 D의 본문이 콘솔 maestro 행·브리핑·Telegram 🧭·❓ 어디에도 없고 ❓는 needs_input 질문으로 간다. D와 한도가 함께인 notice는 한도만 보인다. blocked Task의 human escalate·한도, 답변 뒤 무알림, 진행 중 Task tell escalate의 Telegram 🧭 전송은 지금과 같다.
  - core/policy `TestRepositoryPolicy`: `core/release` import가 거부되고, release 시계 대상·사례가 없어지며, `cmd/affected`의 `modernc.org/sqlite`·`golang.org/x/sys` import가 거부된다.
  - core/config `TestConfigWrites`·`TestRoleConfiguration`: `limits`를 두 번 쓴 파일과 `ROLES` 표기 파일에 회고·모델·한도·비서·역할을 저장하면 오류이고 파일 바이트가 그대로다. 정상 파일 저장은 지금과 같다. object 형식 역할의 빈 provider·model·effort가 로드 오류다.
  - 문서 Task는 gate의 기존 문서 파싱 테스트(§5·§11 블록, TESTS.md 계약 대응, 역할 파일)가 통과한다.
- 착륙 뒤 운영 관찰(운영자, evidence `.theora/evidence/design-code-sync/`): 엔진 run.log에 재빌드 판정 git 오류로 엔진이 끝난 기록이 없고, 다음 감사에서 같은 항목이 다시 나오지 않는다.

## 1. 부족한 것

코드 결함(문서가 맞다):

1. 재빌드 판정의 git 오류가 엔진을 멈춘다. §15.3·§15.4는 head 조회 실패면 그 tick은 판정하지 않고 판정 git 오류는 종류별 1분 뒤 다시 시도한다고 정한다. `rebuild.go`의 `judgmentHead`가 `goalHead` 오류를 그대로 돌려주고 `checkBuildHead` → `checkRebuild` → `Tick`으로 올라가 엔진이 끝난다. `initRebuild`의 binary revision `CommitExists` 오류도 같다. `retryLater("build")`는 `rejectOlderHead`의 `IsAncestor` 오류와 `startBuild`의 `BuildChanged` 오류에만 쓰이고, `checkRebuild`는 `retryReady("build")`를 보는 `checkBuildHead`보다 먼저 `initRebuild`를 부른다.
2. 로컬 main 전진(`main_merge.go`의 `advanceLocal`)에서 `IsAncestor` 오류가 "local main is not behind tracking head"로 기록되어 git 오류와 정상 판정을 구별할 수 없다.
3. 사람 면이 읽는 Maestro 알림에 사람 대상이 아닌 escalate 내용이 섞인다. 콘솔(`console_inbox.go`), 브리핑(`briefer/packet.go`), Telegram(`telegram_notices.go`의 후보 수집과 `telegramQuestionCurrent`)은 각자 `MaestroNotices`를 읽고 `TaskHandedOver`로 거른다. `MaestroHandedOver`는 현재 막힘 뒤에 미소진 human escalate가 하나라도 있으면 참이고, `MaestroNotices`는 한도(`Limit`)와 최신 run의 escalate(`Action`·`Text`·`To`)를 한 notice에 독립적으로 담는다. 그래서 human escalate 뒤의 designer escalate 본문이 콘솔 maestro 행, 브리핑, Telegram 🧭와 ❓ 본문(`telegramTaskNotice`)으로 나간다. Telegram의 막히지 않은 분기만 `To`를 따로 본다. 또 DESIGN §12.4·§19.1은 세 면이 `TaskHandedOver` 하나만 공유한다고 적어, 진행 중 Task의 Maestro human escalate를 보내는 Telegram 사양을 적지 않는다.
4. import 정책이 삭제된 `core/release`를 허용한다. `core/policy/source_contract_test.go`의 `allowedImport` 방향표(engine → release, release → …)와 `checkClock` 대상, `contracts_test.go`의 release 사례와 `PolicyLineBudget` 로그에 남아 있다.
5. `allowedImport`가 `modernc.org/sqlite`·`golang.org/x/sys`를 어느 디렉터리에서나 먼저 통과시켜 §2.2의 "`cmd/affected`는 표준 라이브러리만"을 막지 못한다.
6. 설정 저장이 중복 최상위 키의 앞 값을 지운다. §11.1은 같은 객체 키가 여러 번 나오면 필드별로 합쳐 읽는다고 한다. `saveKeys`(limits.go), `SaveRetro`, `SaveShownModels`, `changeAssistant`, `encodeRoleChange`는 `map[string]json.RawMessage`로 읽어 마지막 값만 남긴다. 로더는 대소문자 구분 없이 키를 알아보지만 map은 `LIMITS`와 `limits`를 따로 두고, 저장은 소문자 키에만 쓴다. 로더의 병합은 타입마다 다르다: 구조체 필드는 합치고 map 원소(`models.capabilities` 등)는 바꾸며, 역할 상속(`parseKnown`의 `inheritRoles`)은 소문자 `roles`만 본다. 저장기가 이를 따로 재현하면 관계없는 저장이 다른 값을 바꾼다.
7. object 형식 역할의 빈 필수 값이 로드를 통과한다. §11.2는 빈 필수 값을 오류로 정하지만 `role_list.go`의 `UnmarshalJSON`은 배열 항목만 검사하고 `context.go`의 `validateRoleList`도 provider·tier·중복만 본다.
8. 감독 부모가 `nextChildBinary` 실패나 교체 바이너리의 실행 계약 조회 실패에 복귀하지 않고 exit 1로 끝난다(`parent.go`의 `superviseChildren`·`checkParentChild`). §9 하지 않는 것으로 돌린다.

문서가 낡았다(코드가 현재 동작이다):

9. §2: gate 출력 자르기를 `core/gate.Text`·`TextLimit`·64 KiB라 적는다. 실제는 `gate.Summary`(text.go)와 16 KiB 발췌, 캡처 1 MiB다.
10. §3:
    - 환경변수 예외로 `THEORA_LIVE` 라이브 테스트를 적지만 그 변수를 읽는 코드와 live 테스트는 없다. `THEORA_REBUILD_SKIP`(rebuild.go `initRebuild`)이 빠졌다.
    - 플랫폼 분기 예외 목록에 `core/gate/lowil_*.go`가 없다.
    - goroutine 위치 예외에 `core/agent/cache_refresh.go`의 유지 worker가 없다.
    - "build·vet·두 테스트 묶음·structurecheck가 60분 공유"에 affected 선택과 `uicheck`가 빠졌다.
    - 테스트 층 (1)이 `core/policy`를 fixture 없는 표 테스트라 하지만 policy 테스트는 임시 디렉터리 fixture와 저장소 읽기를 쓴다.
    - §3.4에 `TestContractSeparation`이 강제하는 AGENTS.md 규칙이 없다.
11. §6: gatetest argv를 `-timeout=45m`이라 적지만 실제는 `-timeout=45m0s`다. 60분 공유 범위에 affected 선택과 `uicheck`가 빠졌다.
12. §7:
    - `restart`가 `reason` 인자를 받는다고 적지만 스키마는 인자가 없고 인자를 거부한다(`maestro.go`).
    - `retry`의 `reason`이 필수처럼 적혀 있지만 선택이다.
    - 캐시 키 목록에 lane 키 `<goal>/<task>/a<n>/lane<i>`(lanes.go)가 없다.
    - `assistant_blocked` note는 원문 전체가 아니라 앞 16,000 rune이다.
13. §8: 캐시 키 목록에 lane 키가 없다(12와 같은 문장).
14. §9: `FastForwardTask`를 병합 API(merge_head.go)에 묶지만 정의는 `core/gitops/task_forward.go`다.
15. §13:
    - 쓰기 Sec-Fetch 목록에 없어진 `/assistant/*`가 있고 `/project/prefix`·`/execution/priority`가 없다(`consoleWriteFetch`, console_priority.go).
    - 민감 GET 목록에 없는 `/api/settings/budget`·`/api/assistant`가 있고 `/api/settings/cache`·`/api/assistant/avatar`·`/api/design` 전체가 없다(`consoleReadSite`).
    - Origin 규칙이 "로컬 비브라우저 요청만" Origin 생략을 허용한다고 하지만 `uiOriginAllowed`는 Host와 무관하게 Origin 없는 요청을 받고 로컬 두 Host의 origin을 서로 받는다.
    - 본문 상한 예외에 `/design/choice/answer`(16 MiB)와 `/settings/assistant/avatar`(1 MiB)가 없다.
    - 외부 전송 절에 주입 판별(`detectAssistant`)이 도구 출력 원문을 판정 서비스로 보낸다는 사실이 없다.
    - CSP를 모든 응답에 같다고 하지만 `/visual`은 sandbox CSP로 덮는다.
16. §14: 가짜 Git이 받는 형태에 `status --porcelain`이 없고, 링크한 파일이 실제 구현(`fake_git_test.go`)과 다르다.
17. §15:
    - 설정 다시 읽기가 한 파일 sha256이라 하지만 `settings_reload.go`는 자기·공용 두 파일의 hash를 합쳐 비교하고 `cache.keep_alive`도 다시 적용한다.
    - `codex.LockFile` 위치를 `lockfile_*.go`라 하지만 정의는 `core/codex/auth.go`다.
18. §4:
    - attempt 소모 규칙과 running→ready 표에 `conflict_unresolved`(transition.go의 비소모 분기)가 없다.
    - 로컬 main의 "뒤에 있지 않음" WARN은 upstream 모드에서만 남고 로컬 모드는 `local_main_diverged`가 맡는다.
19. §12:
    - Task 제목 상한을 40 rune이라 하지만 Task는 200 rune이고 40은 Goal이다(`spec.go`의 `parseIdentity`).
    - `judge_usage` 목적을 셋으로 적지만 schema CHECK와 기록은 여섯(`assistant_detect`·`assistant_review` 포함)이다.
    - gate 원문 설명에 `uicheck`가 없다.
20. §18:
    - GET 경로 표에 `/run`(`Theora-Execution-Control` 헤더)이 없다.
    - 엔진 관측 필드의 `binary_revision` 키는 없고 값은 `revision`으로 나가며, `pid`·`last_exit`·`next_ready`·`auth_paused`·`push_failed`가 목록에 없다.
    - POST Sec-Fetch 목록에 `/project/prefix`·`/execution/priority`가 없다.
    - `/api/settings?profiles=1`과 응답의 `design_model`·`retro_configured`가 없다.
    - "나머지 쓰기는 JSON 객체"와 "모든 응답 no-store"에 아바타 예외가 없다.
    - 키 확인의 400 변환에 upstream 400·404 workspace 오류가 없다.
21. §19: 받은편지함 kind 목록에 `maestro`가 없고, Telegram 표에 `issue-close:<seq>`와 `assistant-blocked` 알림이 없다.
22. §20: `/design/stop`이 wake를 반환한다고 하지만 응답은 `{chat, turn}`이다.
23. 브리프·계약:
    - OPERATOR-BRIEF·REVIEW-PROTOCOL·`roles/designer/agent.md`가 gate를 "affected 테스트·build·vet·structurecheck"로만 적는다.
    - OPERATOR-BRIEF가 금지어 출처를 없는 `source_test.go`로 적고 `recovery`·`settlement`를 빠뜨린다.
    - OPERATOR-BRIEF §6의 `THEORA_LIVE` live smoke가 없는 테스트를 가리킨다.
    - OPERATOR-BRIEF의 Task 크기(250줄)와 설계자 계약(300줄)이 다르다.
    - REVIEW-PROTOCOL이 자신을 가리키는 파일을 `roles/reviewer/agent.md`라 하지만 실제는 `roles/reviewer/theora.md`다.
    - IMPLEMENTER-BRIEF가 없는 live 테스트를 적는다.
    - `roles/briefer/agent.md`가 packet에 없는 release를 적는다.
    - README가 gate를 "build·vet·test와 구조·gofmt 검사"로 적어 `uicheck`가 없다.
24. `docs/README.md`가 Phase 1 큐인 `core/TASKS.md`(없는 §16 인용, 15,000줄 상한, base `core/p1`)를 두 번째로 읽게 하고 DESIGN을 "Phase 1 설계", IMPLEMENTER-BRIEF를 "PR 형식"이라 적는다. TASKS.md는 현재 동작이 아닌 기록이다.
25. TESTS.md:
    - 머리 문단이 "아직 1:1이 아니다, 이 Task에서는 바꾸지 않는다"라고 하지만 `tests_test.go`가 1:1을 강제한다. 과거 base·개수 기록도 남아 있다.
    - GateEnvironment가 core/gate가 하지 않는 임시 디렉터리 정리(실제 `engine/run_temp.go`)를 약속한다.
    - GateTestExecution이 하지 않는 "취소 때 자식 종료"를 약속한다(gate가 프로세스 트리를 끝낸다).
    - ConfigParsing이 무관한 §5.1을 인용한다.
    - LessonsFormat이 저장소 digest를 gate에서 거부한다고 하지만 fixture에만 적용된다.
26. `docs/code-structure-policy.md`의 절 번호가 §9에서 §11로 건너뛴다.
27. `ui-design-standard.md`:
    - 아이콘 표의 `clip`·`link`·`key`·`newchat` 쓰임이 실제와 다르다(첨부·새 대화는 `plus`, 계정 연결은 글자 버튼).
    - 테마 블록 "기본 토큰 12개"에 대부분 블록이 적지 않는 `--accent-ring`을 넣는다.

## 2. 설계

### 2.1 엔진 git 조회 실패

- 재빌드 판정의 git 호출은 초기화를 포함해 모두 `retryReady("build")` 뒤에서 한다. `checkRebuild`는 build 재시도 기한 전이면 초기화와 head 판정을 하지 않는다(교체 진행 판정은 지금처럼 한다).
- `judgmentHead` 오류와 `initRebuild`의 binary revision `CommitExists` 오류는 `retryLater("build")`와 `buildWarning`의 WARN으로 바꾸고 Tick에는 nil을 돌려준다. `initRebuild`가 실패하면 `buildChecked`를 세우지 않아 기한 뒤 다시 초기화한다. context 취소는 지금처럼 오류다.
- `advanceLocal`의 `IsAncestor` 오류는 "local main ancestry check failed"(exit_code 포함)로 기록하고 지금처럼 `retryLater("main")`을 건다.

### 2.2 사람 면의 Maestro 알림 원천

- store에 `HumanMaestroNotices(ctx, goalID)` 하나를 둔다. `MaestroNotices`와 같되 `Action`이 escalate이고 `To`가 human도 빈 값도 아닌(`To != "human" && To != ""`) notice만 `Action`·`Text`·`To`를 비운다. human·빈 값 escalate와 다른 action은 그대로다. `Limit`·`LimitSeq`·`RunID`는 그대로라 한도는 독립적으로 남는다.
- 사람 면의 `MaestroNotices` 호출 넷(콘솔 `console_inbox.go`, 브리핑 `briefer/packet.go`, Telegram 후보 수집과 `telegramQuestionCurrent`)을 이것으로 바꾼다. Telegram은 같은 원천을 써야 ❓ 질문 현재성 비교가 맞는다. 그 뒤의 거르기(`TaskHandedOver`, `consoleMaestroNotice`, `briefMaestroVisible`, Telegram의 blocked·막히지 않은 분기, `input:` 중복 생략, 키별 한 번 전송)는 그대로이며, Telegram 막히지 않은 분기의 `To` 검사는 원천이 대신하므로 지운다.
- `status`(`output.go`)는 운영자의 Maestro 기록 보기이므로 `MaestroNotices` 그대로다. `TaskHandedOver`·`MaestroHandedOver`의 bool 의미, ⛔·❓ 경로의 넘김 판정, 분석 대화의 `TaskHandover`도 바꾸지 않는다.
- §12.4·§19.1은 "막힘 넘김은 `TaskHandedOver`를 세 면이 공유하고, 세 면은 사람 대상이 아닌 escalate 내용을 뺀 Maestro 알림(`HumanMaestroNotices`)을 읽는다. Telegram은 추가로 막히지 않은 Task의 Maestro human escalate와 한도를 키별 한 번 보낸다(받은편지함·브리핑에는 넣지 않는다)"로 고친다.

### 2.3 import 정책

- `allowedImport`에서 release 방향, `checkClock`의 release 대상(그 디렉터리는 없다), release import·시계 사례와 `PolicyLineBudget`의 release 로그를 지운다. `core/release` import는 방향표에 없으므로 forbidden이고, 사례 `engine_release`를 forbidden import로 바꿔 둔다.
- sqlite·x/sys 통과는 `from != "cmd/affected"`일 때만 한다. 사례 `affected_sqlite`·`affected_xsys`가 forbidden import다.

### 2.4 설정 저장

- 저장 함수가 공유하는 최상위 읽기 하나를 둔다. 최상위 멤버를 토큰으로 읽어, 대소문자를 무시하고 같은 키가 두 번 이상이거나 아는 키가 정확한 소문자 표기가 아니면 그 키 이름을 담은 오류를 돌려준다. 그 밖이면 지금의 `map[string]json.RawMessage`와 같다. 병합은 하지 않는다.
- 다섯 저장 경로(`saveKeys`, `SaveRetro`, `SaveShownModels`, `changeAssistant`, `encodeRoleChange`)가 `json.Unmarshal(data, &fields)` 대신 이 읽기를 쓴다. 오류면 파일을 바꾸지 않는다(검증 실패와 같은 경로, 콘솔은 그 문구를 보인다). 쓰기는 지금처럼 `rawConfig`다.
- §11.6의 "모르는 키가 없으면 저장 범위 밖 바이트를 바꾸지 않는다"는 "다른 아는 키의 값 원문을 보존하고 최상위는 키 정렬·두 칸 들여쓰기로 다시 쓴다. 중복 최상위 키나 소문자가 아닌 아는 키가 있으면 저장하지 않고 오류다"로 고친다. 로드의 중복 병합 규칙(§11.1)은 그대로다.
- object 형식 `roles.<role>`도 배열 항목과 같은 빈 provider·model·effort 검사를 받는다.

### 2.5 문서 정합

- §1의 9–27은 현재 코드대로 고친다. 각 항목은 고치기 전에 이름으로 코드를 확인한다. 코드와 이 설계의 설명이 다르면 고치지 않고 응답에 적는다.
- TASKS.md는 지운다. `docs/README.md`는 DESIGN, REVIEW-PROTOCOL, IMPLEMENTER-BRIEF(submit 보고), OPERATOR-BRIEF, code-structure-policy 순으로 현재 문서만 안내한다.
- 문서에는 날짜·관측·옛 동작을 쓰지 않는다.

## 3. 하지 않는 것

1. 감독 부모의 교체 수용 실패 복귀(§1-8). 오늘자 `in-place-binary` 초안이 `nextChildBinary`·`runtime/next`를 지우고 교체를 이름 바꾸기로 다시 쓴다. 남는 실행 계약 조회 실패는 그 초안의 "중간 실패는 되돌리고 WARN 후 옛 `<bin>`" 규칙에 넣는다.
2. `docs/core/goals/*.json`·`docs/core/acceptance/` 같은 과거 기록 정리.
3. 설정 저장을 바이트 단위로 보존하는 편집기와, 저장기에서 로더의 중복 병합을 재현하는 것.
4. `THEORA_LIVE` live 테스트 신설.

## 4. Task

1. **`engine-git-retry` — 엔진 git 조회 실패를 1분 재시도로 돌린다** (약 40줄) — §2.1, DESIGN §15.3·§15.4·§4.3-6-5. 부족한 것: 1-1, 1-2, 1-18. 완료 조건 테스트: core/engine `TestRebuild`에 head 조회 실패·binary revision `CommitExists` 실패 사례(Tick nil, WARN, 1분 안 다른 wake의 tick에서 같은 git 호출·WARN 없음, 1분 뒤 판정), `TestLocalMain`에 `IsAncestor` 실패 사례(새 WARN 문구, "not behind" 없음, 1분 재시도). 변경 허용 경로: `core/engine/rebuild.go`, `core/engine/main_merge.go`, `core/engine/contracts_test.go`, `core/engine/contract_rebuild_worker_test.go`, `core/engine/contract_rebuild_git_test.go`(새 파일), `core/engine/contract_local_landing_test.go`, `core/engine/fake_git_test.go`, `core/engine/fixture_test.go`, `docs/core/design/04-execution.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `core/engine/rebuild.go`, `core/engine/main_merge.go`, `docs/core/design/04-execution.md`. deps: 없음.

   brief — 왜: git 조회 하나가 실패해도 엔진 전체가 끝나고, 로컬 main 판정 실패가 정상 판정으로 기록된다. 무엇을: 두 판정의 git 오류가 WARN과 1분 재시도가 되고 엔진은 계속 돈다. 어떻게: 재빌드 판정의 git 호출 전체를 기존 `retryReady("build")` 뒤에 두고 `retryLater`·`buildWarning`을 head 조회와 초기화 오류에도 쓰며, §4의 conflict_unresolved·로컬 모드 문장을 고친다.

2. **`handover-shared` — 사람 면이 사람 대상 Maestro 알림만 읽게 한다** (약 25줄) — §2.2, DESIGN §12.4·§19.1. 부족한 것: 1-3. 완료 조건 테스트: core/store `TestMaestroNotices`에 `HumanMaestroNotices` 사례(designer escalate의 내용이 비고 같은 notice의 한도는 남음, human·생략 escalate는 그대로); cmd/theora `TestConsoleInbox`·`TestTelegramNotices`와 core/briefer `TestBriefPacket`에 needs_input blocked의 `H → D`에서 D 본문이 콘솔 maestro 행·브리핑·🧭·❓ 어디에도 없고 ❓는 needs_input 질문으로 가며, D와 한도가 함께면 한도만 보임; 진행 중 Task tell escalate의 🧭 한 번 전송(사양 고정). 기존 답변 뒤 무알림·blocked 넘김 사례가 그대로 통과한다. 변경 허용 경로: `core/store/maestro_status.go`, `core/store/contract_maestro_notices_test.go`, `core/briefer/packet.go`, `core/briefer/contracts_test.go`, `cmd/theora/console_inbox.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_contract_test.go`, `cmd/theora/telegram_handover_contract_test.go`, `cmd/theora/console_inbox_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/design/12-roles.md`, `docs/core/design/19-notify.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `core/store/maestro_status.go`, `core/briefer/packet.go`, `cmd/theora/console_inbox.go`, `cmd/theora/telegram_notices.go`, `docs/core/design/12-roles.md`, `docs/core/design/19-notify.md`. deps: 없음.

   brief — 왜: 사람 면이 읽는 Maestro 알림에 designer escalate 내용이 섞여, 이전 human escalate가 남은 막힘에서 그 본문이 사람에게 나가고 DESIGN은 Telegram의 진행 중 escalate 전송 사양을 적지 않는다. 무엇을: 받은편지함·Telegram·브리핑은 사람 대상 escalate 내용과 한도만 보이고, DESIGN이 공유 판정과 Telegram 사양을 그대로 말한다. 어떻게: 사람 대상이 아닌 escalate 내용을 비운 store `HumanMaestroNotices` 하나를 세 면의 알림 원천으로 쓰고 기존 넘김 판정은 그대로 둔다.

3. **`policy-imports` — import 정책을 방향표대로 맞춘다** (약 20줄) — §2.3, DESIGN §2.2·§3.4. 부족한 것: 1-4, 1-5. 완료 조건 테스트: core/policy `TestRepositoryPolicy`의 `PolicyImports`에 `affected_sqlite`·`affected_xsys` forbidden, `engine_release`가 forbidden import; `PolicyNoDirectClock`에서 release 대상·사례가 없어진다. 변경 허용 경로: `core/policy/source_contract_test.go`, `core/policy/contracts_test.go`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `core/policy/source_contract_test.go`, `core/policy/contracts_test.go`. deps: 없음.

   brief — 왜: 삭제된 패키지가 정책에 허용으로 남고 `cmd/affected`의 표준 라이브러리 규칙을 막지 못한다. 무엇을: 정책이 §2.2 방향표와 같아진다. 어떻게: `allowedImport`·`checkClock`의 release 항목을 지우고 sqlite·x/sys 통과에서 `cmd/affected`를 뺀다.

4. **`config-save-merge` — 설정 저장이 중복 키 값을 잃지 않게 한다** (약 40줄) — §2.4, DESIGN §11.1·§11.2·§11.6. 부족한 것: 1-6, 1-7. 완료 조건 테스트: core/config `TestConfigWrites`에 `limits`를 두 번 쓴 파일과 `ROLES` 표기 파일에 회고·모델·한도·비서·역할 저장이 키 이름을 담은 오류이고 파일 바이트가 그대로이며, 정상 파일 저장 결과는 지금과 같다; `TestRoleConfiguration`에 object 형식 빈 provider·model·effort가 로드 오류. 변경 허용 경로: `core/config/`, `docs/core/design/11-config.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `core/config/roles.go`, `core/config/limits.go`, `core/config/retro.go`, `core/config/models.go`, `core/config/assistant.go`, `core/config/role_list.go`, `docs/core/design/11-config.md`. deps: 없음.

   brief — 왜: 같은 키가 두 번인 설정을 저장하면 앞 값이 사라지고 빈 역할 값이 run 시작에서야 드러난다. 무엇을: 저장이 값을 잃을 파일은 바꾸지 않고 오류로 알리며 빈 필수 값은 로드 오류다. 어떻게: 로더 병합을 흉내 내지 않고, 다섯 저장 경로가 중복·비표준 표기를 거부하는 최상위 읽기 하나를 쓰게 하고, 역할 object에 배열 항목 검사를 적용하고, §11.6 저장 문장을 현재 방식으로 고친다.

5. **`design-docs-core` — DESIGN 실행·보안 장을 코드에 맞춘다** (문서 약 80줄) — §2.5, DESIGN §2·§3·§6·§7·§8·§9·§13·§14·§15. 부족한 것: 1-9, 1-10, 1-11, 1-12, 1-13, 1-14, 1-15, 1-16, 1-17. 완료 조건 테스트: 기존 문서 파싱 테스트가 통과한다(§3.3상 문서 문장에 새 테스트를 두지 않는다). 변경 허용 경로: `docs/core/design/02-dependencies.md`, `docs/core/design/03-budgets.md`, `docs/core/design/06-gate.md`, `docs/core/design/07-agent.md`, `docs/core/design/08-providers.md`, `docs/core/design/09-git.md`, `docs/core/design/13-security.md`, `docs/core/design/14-checks.md`, `docs/core/design/15-engine.md`. touches: 같은 목록. deps: 없음.

   brief — 왜: 없는 식별자·옛 경로 목록·빠진 예외가 implementer와 reviewer를 잘못 이끈다. 무엇을: 해당 장이 현재 코드의 이름·수치·경로를 말한다. 어떻게: 항목마다 코드 이름을 확인하고 그 문장만 현재 동작과 이유로 고친다.

6. **`design-docs-console` — DESIGN 역할·콘솔·알림 장을 코드에 맞춘다** (문서 약 60줄) — §2.5, DESIGN §12·§18·§19·§20. 부족한 것: 1-19, 1-20, 1-21, 1-22. 완료 조건 테스트: 기존 문서 파싱 테스트가 통과한다. 변경 허용 경로: `docs/core/design/12-roles.md`, `docs/core/design/18-console.md`, `docs/core/design/19-notify.md`, `docs/core/design/20-design-chat.md`. touches: 같은 목록. deps: `handover-shared`.

   brief — 왜: 콘솔 경로·필드·알림 키 문서가 실제 응답과 달라 화면·보안 검토의 근거가 틀린다. 무엇을: 네 장이 현재 경로·필드·상한을 말한다. 어떻게: `handover-shared`가 고친 §12·§19 문장 위에서 나머지 항목을 코드 이름으로 확인해 고친다.

7. **`briefs-docs-sync` — 브리프·역할 계약·TESTS.md를 코드에 맞춘다** (문서 약 80줄) — §2.5, DESIGN §0·§3.3·§12. 부족한 것: 1-23, 1-24, 1-25, 1-26, 1-27. 완료 조건 테스트: 기존 `TestContractList`·`TestContractSeparation`·`TestRoleFiles`가 통과한다. 변경 허용 경로: `docs/core/OPERATOR-BRIEF.md`, `docs/core/REVIEW-PROTOCOL.md`, `docs/core/IMPLEMENTER-BRIEF.md`, `docs/core/TASKS.md`, `docs/core/TESTS.md`, `docs/core/ui-design-standard.md`, `docs/README.md`, `docs/code-structure-policy.md`, `README.md`, `roles/briefer/agent.md`, `roles/designer/agent.md`. touches: 같은 목록. deps: `engine-git-retry`, `handover-shared`, `policy-imports`, `config-save-merge`.

   brief — 왜: 운영·리뷰·구현 브리프와 역할 계약이 없는 테스트·파일·release를 가리키고 gate 구성을 틀리게 알려 준다. 무엇을: 브리프·계약·TESTS.md가 현재 gate와 코드를 말하고 낡은 TASKS.md가 없어진다. 어떻게: 앞 Task가 TESTS.md에 더한 계약 위에서 항목별로 고치고 TASKS.md를 지운다.
