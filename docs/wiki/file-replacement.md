---
description: core/fileio가 파일 교체·한 번 게시·이름 바꾸기·대상 읽기를 Windows 일시 거부에 견디는 유한 재시도로 한 곳에 모은 구조와 호출부, 경계
---

# 파일 교체와 Windows 일시 거부

Windows에서는 다른 프로세스(백신, 색인기, 이미 연 읽기 핸들 등)가 대상 파일 핸들을 쥐고 있으면 `rename`·`link`·읽기가 잠깐 거부될 수 있다. Theora는 계정·상태·설정·계약 파일을 여러 프로세스(부모·엔진·UI)가 읽고 바꾸므로, 이 거부를 호출부마다 처리하지 않고 `core/fileio` 한 패키지가 맡는다. 근거는 `core/fileio/fileio.go`, `error_windows.go`, `error_other.go`, `fileio_test.go`와 `docs/core/DESIGN.md` §2·§3이다. 이 위키는 테스트를 실행하지 못했고, Windows 전용 동작은 코드를 읽어 확인한 범위다.

## 공개 함수 넷

| 함수 | 하는 일 |
| --- | --- |
| `Rename(old, new)` | `os.Rename`을 일시 거부일 때만 재시도한다. |
| `ReadFile(path)` | `os.ReadFile`을 같은 방식으로 재시도한다. 교체 중인 파일을 읽는 쪽이 쓴다. |
| `WriteFile(path, data, mode)` | 같은 폴더에 임시 파일(`.fileio-*`)을 만들어 chmod·쓰기·`Sync`·`Close`를 마친 뒤 `Rename`으로 덮는다. 부모 폴더가 이미 있어야 한다. |
| `PublishFile(path, data, mode)` | 같은 임시 파일을 완성한 뒤 `os.Link`로 새 이름에 건다. 이름이 이미 있으면(`os.ErrExist`) 아무것도 바꾸지 않고 성공이다. |

`WriteFile`과 `PublishFile`은 비공개 `writeFile(path, data, mode, publish)` 하나를 공유하고 마지막 게시 동작만 다르다. 그래서 읽는 쪽은 옛 내용 또는 완성된 새 내용만 보고, 게시에 실패해도 기존 파일은 그대로이며 임시 파일은 지워진다(`checkPreservation` 테스트가 단언).

## 재시도 규칙

- `retry`는 최대 9번 시도하고 사이에 10ms에서 시작해 두 배씩(상한 640ms) 쉰다. 쉬는 시간의 합은 10+20+40+80+160+320+640+640 = 1.91초라 `Rename` 주석이 "at most 1.91 seconds"라고 적는다. 끝내 실패하면 마지막 오류를 그대로 돌려준다.
- 무엇이 재시도 대상인지는 `transientError`가 정한다. Windows에서는 `ERROR_ACCESS_DENIED`와 `ERROR_SHARING_VIOLATION`(32)뿐이고(`error_windows.go`), 그 밖의 플랫폼에서는 항상 거짓이라 재시도 없이 한 번만 실행한다(`error_other.go`, `//go:build !windows`). 없는 파일(`os.ErrNotExist`)이나 다른 오류도 재시도하지 않는다.
- 이 플랫폼 분기가 DESIGN §3이 말하는 "OS 경계 파일에만 두는 플랫폼 분기"의 한 자리다. 테스트(`checkClassification`)는 OS 전용 파일 없이 `runtime.GOOS`로 기대값을 바꾼다.

## 임시 파일 정리의 결과 규칙

임시 파일 삭제(`os.Remove`)도 같은 재시도를 거친다. 삭제 오류는 게시가 **실패했을 때만** 원래 오류에 `errors.Join`으로 붙인다. 게시가 성공한 뒤 임시 이름에 남은 핸들 때문에 성공이 실패로 바뀌지 않도록 하기 위해서다(코드 주석, `checkCleanupResult`). 삭제 시점에 이미 없는 경우(`os.ErrNotExist`)는 무시한다.

## 호출부

DESIGN §3은 "파일 교체·이름 바꾸기와 그 대상 읽기는 `core/fileio`만 거친다"고 적는다. 현재 production 코드에서 `fileio`를 쓰는 곳은 다음과 같다.

- **`WriteFile`로 교체**: 홈·프로젝트 설정과 상태 — 역할 설정 저장(`core/config/roles.go`), 홈 언어 파일(`core/lang/language.go`), 엔진의 `run.state`(`core/engine/run_state.go`), 비서 index(`core/agent/assistant.go`), Codex 인증 파일(`core/codex/auth.go`), 설계 digest·MCP 상태(`core/engine/curator_spec.go`, `designer.go`), 홈 게시 도구·스킬(`core/engine/asset_publish.go`), 계정 파일·등록 프로젝트·UI 주소·비서 아바타·자식이 쓰는 프로젝트 `run.state` 등 `cmd/theora`의 파일들(`account_login.go`, `project_registry.go`, `change_hub.go`, `console_assistant_settings.go`, `child_start.go`).
- **`Rename`**: 실행 바이너리 교체와 게시 — 엔진 재빌드가 `<bin>.build`를 `<bin>.new`로 올리는 `publishBuild`(`core/engine/rebuild.go`), 부모가 `<bin>`을 `<bin>.old-<revision>`으로 옮기고 `<bin>.new`를 `<bin>`으로 바꾸는 `parentReplacement.accept`와 실패 시 되돌림(`cmd/theora/parent_binary.go`, [[engine-process]]), 앱 설치 복사본 게시(`cmd/theora/app_install.go`), 계정 로그인 임시 파일(`account_login.go`). 결정 파일은 `publishDecisions`가 자기 임시 파일을 만들고 마지막 이름 바꾸기만 `fileio.Rename`에 맡긴다(`core/engine/decisions.go`, [[implementation-decisions]]).
- **`PublishFile`(한 번 게시)**: 홈 `contracts/<digest>/`의 내장 계약(`publishContracts`, `core/config/contracts.go`, [[config-and-home]])과 비교 Goal의 `.theora/compare/contracts/<digest>/`(`publishCompareContracts`, `cmd/theora/compare.go`, [[compare-ab]]). 내용 주소 폴더라 이미 있는 파일은 같은 내용이므로 덮지 않는 것이 맞고, 열려 있는 읽기 핸들 때문에 교체가 거부되는 일도 피한다(`checkPublishOnce`는 이미 열린 파일이 있어도 같은 파일 그대로 성공함을 확인한다).
- **`ReadFile`**: 위 파일들을 읽는 쪽 — 홈 설정·계정·판정·자격(`core/config/config.go`, `mcp.go`, `cmd/theora/account_files.go`, `judge.go` 등), 상태 파일(`cmd/theora/state.go`, `execution_endpoint.go`, `push_state.go`, `quota_skip.go`), 포털 세션(`portal_file.go`), 콘솔 읽기(`console_*.go`), 홈에서 읽는 스킬(`core/agent/skills.go`의 `readSelectedSkill`, `source == "home"`일 때 `readSkillWith(file, fileio.ReadFile)`). 교체될 수 있는 파일을 읽는 자리에만 쓴다. 교체 대상이 아닌 파일(저장소의 `.gitignore`, `theora.gate.json` 등)은 아직 `os.ReadFile`을 그대로 쓰는 곳이 있다.

이 목록은 `fileio.` 호출을 검색한 결과이며 호출마다 의미를 모두 따라가 확인한 것은 아니다. 새 호출부를 더하면 그 파일이 교체될 수 있는지 먼저 판단한다.

## 의존 경계

`core/fileio`는 leaf 패키지다. 표준 라이브러리와 `golang.org/x/sys`만 쓸 수 있고 다른 core 패키지나 `modernc.org/sqlite`를 import하면 정책 테스트가 막는다(`core/policy/source_contract_test.go`의 `allowedImport`·`allowedCoreImport`, 사례는 `contracts_test.go`의 `fileio_*`). 반대로 `cmd/theora`, `cmd/theora/console`, 모든 `core/*`가 `fileio`를 import할 수 있다. 이 방향은 [[repo-map]]에도 있다.

## 확인하지 못한 것

- 정책 테스트는 import 방향만 검사한다. production 코드에서 `os.Rename`을 직접 쓰는 것을 막는 기계 검사는 `core/policy`에서 찾지 못했다. "`fileio`만 거친다"는 DESIGN 규칙은 현재 구현 방식과 리뷰로 지켜진다. 이 검색 시점에 production 코드의 `os.Rename`·`os.Link` 직접 호출은 보이지 않았다.
- 재시도 한도(1.91초)가 실제 Windows 환경의 거부 지속 시간에 충분한지는 이 자료에서 확인하지 못했다. 한도는 코드 상수이고 설정으로 바꿀 수 없다.
- Windows에서의 실제 실행 결과(`open_handle` 테스트가 열린 핸들을 닫아 재시도가 한 번 일어남을 기대하는 경로)는 이 위키가 실행하지 못했다.
