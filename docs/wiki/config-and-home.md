---
description: 홈 ~/.theora 디렉터리와 프로젝트 .theora 디렉터리의 파일 배치, 설정 로드·병합·기본값, 역할 설정, 언어 파일을 설명한다
---

# 설정과 홈 디렉터리

정본은 `docs/core/design/11-config.md`(§11)와 `03-budgets.md` §3.2의 "일반 운영 설정은 홈 한 파일"이다. 구현은 `core/config/`(`config.go`, `roles.go`, `role_list.go`, `limits.go`, `judge.go`, `assistant.go`, `mcp.go`, `contracts.go`)와 `core/lang/`이다.

## 두 개의 `.theora`

| 위치 | 담는 것 |
| --- | --- |
| 홈 `~/.theora/` (`config.HomeDir()`) | 일반 설정 `config/theora.json`, 자격 `config/<provider>-auth*.json`, `typesafe-auth.json`, `mcp.json`, 실행 중 즉시 적용하는 `accounts.json`·`credits.json`·`judge.json`, 기기 알림 구독과 VAPID 키 `config/push.json`, 등록 프로젝트 `projects.json`, UI 주소 `ui-changes.addr`, 언어 `language.json`, 상태 `data/`(parent.state, run.state, accounts.state, 기록된 알림 사건 키 집합 `push.json`, 홈 `core.sqlite3`), 계약 사본 `contracts/<digest>/`(내용 주소 폴더이며 `fileio.PublishFile`로 파일마다 한 번만 게시, [[file-replacement]]), 로그 `runtime/` |
| 프로젝트 `<project>/.theora/` | `config/theora.json`(**`project` 블록만**), `data/core.sqlite3`, `worktrees/`, `salvage/`, `outputs/`, `lessons/`, `retro/`, `compare/`, 선택 계약 `AGENTS.md`·`roles/` |

프로젝트 `.theora/`는 로컬 운영 자료라 commit하지 않는다. 환경변수로 동작을 바꾸지 않으며 예외는 `THEORA_REBUILD_SKIP`이다 ([[engine-process]], [[gate-and-quality-rules]]).

## 로드와 병합

`config.Load(projectFile)`은 프로젝트 파일의 `project`와 홈 `config/theora.json`의 `project` 밖 키를 합쳐 기본값(`config.Default`)을 채우고 검증한다. **모르는 키는 어디에 있든 로드 오류다.** 경고하고 버리던 처리(WARN `config unknown key`, `unknown.go`)는 없어졌다. 홈 설정 쪽은 `parseKnown`의 `DisallowUnknownFields` 디코딩이 최상위·중첩 키를 거부하고, 프로젝트 파일은 `ownSettings`가 `project` 멤버 하나만 허용해 그 밖의 최상위 키(예: `limits`)와 `project` 안의 모르는 키(예: `landing`)를 거부한다. 오류 문구에 거부된 키 이름이 들어간다 (`core/config/config.go`의 `ParseWith`, `core/config/unknown_contract_test.go`의 `checkConfigUnknownKeysRejected`). 삭제된 `limits.max_attempts`처럼 코드에서 사라진 필드가 파일에 남아 있어도 같으므로 필드를 없애는 변경은 운영 파일의 정리를 함께 요구한다 ([[fresh-attempt]]). 오타가 조용히 기본값으로 읽히지 않게 하는 쪽을 택했다. 엔진이 설정을 다시 읽을 때(`cmd/theora/settings_reload.go`의 `settingsReader.reload`)도 같은 `ParseWith`를 쓰므로 모르는 키가 든 새 판본은 오류로 돌아가고 reader는 이전 `current`와 `version`을 유지한다. 이 위키는 이 경로의 전체 시나리오를 실행해 확인하지 않았다. `project.path`는 설정에 쓰지 않으며 프로젝트 경로의 정본은 설정 파일의 위치다. 홈 설정이 없으면 기본값으로 읽고 첫 저장이 파일을 만든다. 존재하는 파일의 빈 값·잘못된 JSON·읽기 오류는 기본값으로 숨기지 않고 설정 오류다.

기본값(`core/config/config.go`의 `Default`): `limits.max_parallel_tasks` 2, `max_fix_rounds` 2, `compaction_percent` 50, `no_progress_window` 4, provider backoff 1m~30m, `shared_paths` `["docs/"]`, `tools.run_idle_timeout` 30m(구현 명령의 무출력 한도, 옛 `tools.run_allow`·`run_timeout`은 모르는 키라 로드 오류다, [[implementer-commands]]), 회고 매일 09:00, 대화 캐시 유지 10분. **`roles`는 기본값이 비어 있다.** `first-run-setup` Goal 이후 역할 기본이 codex로 채워지지 않으므로 `README.md`의 "기본 역할은 모두 codex"는 낡은 서술이다 ([[first-run-and-hosting]]).

## 역할 설정

`roles.implementer|reviewer`는 필수이고 `curator|retro|checker|librarian`은 선택(키 생략 시 꺼짐)이다 (`core/config/config.go`의 `Roles`). 값은 object 하나(길이 1) 또는 모델 사슬 배열이며 각 항목의 provider·model·effort는 직접 적어야 하고 기본값이나 부모에서 채우지 않는다. 홈 설정에 roles가 없으면 필수 두 역할은 모두 미설정이며 특정 provider를 요구하지 않는다. 상속은 설정 로드의 `inheritRoles` 하나가 소유하며 선택 역할의 부모는 **reviewer**다. 선택 역할은 키가 있을 때만 켜지며 `optionalRole`이 그때 reviewer 값을 바탕으로 읽는데, 실제로 이어받는 것은 object에서 생략된 `service_tier`뿐이다. 명시 tier(빈 값·`default` 포함)와 배열은 상속하지 않는다. 저장(`core/config/roles.go`의 `SaveRole`)도 같은 reviewer를 부모로 써서 저장→재Load가 값을 바꾸지 않는다. 키 생략이나 꺼짐은 reviewer 실행으로 바뀌지 않고 provider·model·effort를 채우지도 않는다. implementer와 reviewer는 서로 상속하지 않고 생략하면 미설정이다. 파일에 남은 `roles.briefer`와 `roles.maestro`는 다른 모르는 키처럼 로드 오류다. `Parse`와 `Load` 모두 오류 문구에 역할 이름이 들어간다(보고자와 조율자는 설정 역할이 아니다, [[roles-and-agent-loop]]; `core/config/settings_contract_test.go`의 `checkRemovedRoleKey`). 사용자가 파일에서 지워야 한다. 지워진 역할 이름으로 쓰는 저장은 `unknown role`로 거부되어 파일을 바꾸지 않는다 (`core/config/settings_contract_test.go`의 `checkRemovedRoleWrites`). 옛 `telegram.json`은 읽는 코드가 없다. 모델 창(`context_tokens`)은 역할 항목에 적지 않고 `models.capabilities`의 저장 능력 → provider 카탈로그 → 코드 표 순으로 run 시작·설정 다시 읽기 때 해석한다. 연결된 계정이 없는 provider 항목은 실행 사슬에서 빠진다. 설정 변경 적용 시점은 키마다 다르다. 열린 run은 시작 snapshot으로 끝나고 다음 run부터 새 값을 쓴다 (`core/config/roles.go`, `context.go`, 정본 §11.2, [[roles-and-agent-loop]], [[providers-and-accounts]]).

## 계약 출처

역할·하네스의 기본 출처는 빌드 소스 Theora checkout이 내장 FS의 모든 파일을 일반 파일로 가질 때의 `roles/`·`AGENTS.md`이고, 아니면 바이너리 내장 계약을 홈 `contracts/<digest>/`에 한 번 푼 것이다 (`core/config/contracts.go`, 루트 `contracts.go`의 embed). 프로젝트 `.theora/AGENTS.md`와 `.theora/roles/<role>/`가 있으면 우선한다.

## 언어

PC 전체의 언어는 `~/.theora/language.json` 하나이며 `core/lang`이 소유한다. `lang.Current()`는 캐시하지 않고 호출마다 읽는다. 지원 언어는 `ko`(원문), `en`, `ja`, `zh-Hans`, `zh-Hant`이고 표는 `core/lang/<code>/<area>.json`(예: `board.json`, `chat.json`)이다. 콘솔의 `t('…')`와 Go의 `lang.Text(…)` 리터럴 id는 `ko`를 뺀 모든 언어 표에 있어야 하며 자리표시자도 같아야 한다 (`docs/core/design/18-console.md` §18.2). 번역 문구를 바꾸는 Task는 `core/lang/` 폴더 전체가 아니라 바꾸는 **영역 파일**만 `touches`에 적는다. 그러면 다른 영역의 문구를 바꾸는 Task끼리 파일 대기 없이 함께 돈다. 이 규칙은 `roles/designer/theora.md`의 "Language tables" 문단에 있다 (`lang-touches` Goal, [[recent-goals]]). 확장된 경로가 50개를 넘길 때만 `core/lang/` 폴더를 적는다.
