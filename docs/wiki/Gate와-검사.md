---
description: gate 정의·실행 방식, 후보 검사와 프로젝트 gate와 병합 tree gate의 구분, affected 선택, 구조 검사기의 현재 구조
---

# Gate와 검사

병합에는 독립 리뷰 PASS와 검사 통과(또는 검사 정의 없음)가 모두 필요하다. 검사는 세 층이다. 어느 것이든 "정의 없음"은 통과가 아니라 검사 없음이다.

## 세 가지 검사

| 검사 | 언제 | 정의의 출처 | 실패하면 |
| --- | --- | --- | --- |
| 후보 검사(Task `checks` + base/candidate 회귀 검사) | review 단계에서 reviewer를 부르기 **전** | Goal 카드의 Task `checks`(최대 8 argv), 구현자가 `submit`에 선언한 `2a` 항목 | reviewer 없이 `gate_failed`, 출력이 다음 수정 round에 전달 |
| 프로젝트 gate | review PASS **뒤**, candidate에서 | attempt base의 `theora.gate.json` | `gate_failed`, 같은 대화의 수정 round |
| 병합 tree gate | 병합 직전 head와 후보를 합친 tree에서 | 병합 직전 head의 `theora.gate.json` | `merged_gate_failed`, 같은 Task의 수정 round |

- 자기 약화를 막기 위해 candidate gate는 후보가 고친 정의가 아니라 **attempt base**의 정의를 쓰고, 병합 tree gate는 병합 직전 head의 정의를 쓴다(`core/engine/stages.go`의 `loadGate`, `gate`). 정의 파일이 없으면 프로젝트 gate만 생략하고 후보 검사는 돈다(`roundGate`의 `gateAbsent`).
- 후보 검사 코드는 `core/engine/checks_stage.go`의 `runCandidateChecks`다. 회귀 검사는 base 쪽 worktree에서는 실패해야 하고(`ExpectFailure`, 라벨 `[base]`) candidate에서는 성공해야 한다(`gateBaseCommands`, `core/engine/run_temp.go`). 결과는 `candidateChecks`로 reviewer packet의 Candidate checks에 들어간다. 프로젝트 gate 결과는 review 뒤에 생기므로 reviewer packet에 없다.
- PASS 재사용: 같은 candidate에서 후보 검사 입력·보조물 digest가 같고 review도 통과했다면 다시 돌리지 않는다(`reviewPassedCandidate`).

## 정의: `theora.gate.json`

`core/config/gate.go`의 `ParseGate`가 읽는다: `commands`(필수, 각 항목은 argv 배열 또는 `{"argv":[…],"paths":[…]}` 객체)와 선택 `affected`(argv 하나). 모르는 키는 오류, 셸 해석 없음, `{affected}`가 있는데 `affected`가 없으면 오류다. 작업 디렉터리는 argv가 정하며(`npm --prefix web run <script>`), `npm --prefix … exec`은 호출한 디렉터리에서 돈다. 첫 실패에서 멈추고 취소 때 process tree 전체를 종료한다. gate·Task `checks`·landing check 명령에는 시간 상한이 없다(끝은 부모 취소가 낸다).

이 저장소의 gate(`theora.gate.json`)는 `npm --prefix web ci` → `npm --prefix web run build`(콘솔 `dist` 생성) → `go build ./...` → `go vet ./...` → `go run ./cmd/structurecheck -root .` → `go test {affected} -timeout=0` → `go run ./cmd/theora uicheck`이다. `go test`의 `-timeout=0`은 Go 기본 10분 상한을 끄는 값이다.

## 등록 때 실행 파일 확인

새 Goal을 등록하는 진입점은 gate 명령이 시작할 수 있는지 먼저 확인한다. 정의의 실행 파일·해석 문제는 Task로 고칠 수 없기 때문이다. 엔진은 gate 정의를 attempt base와 병합 직전 head의 commit에서 읽으므로(위 `loadGate`), 그 Goal의 Task가 gate 파일을 고쳐도 이미 정해진 base·head의 옛 정의로 돈다. 반대로 명령이 실행하는 코드·테스트의 결함은 Task가 고칠 수 있다.

- 검사는 `core/engine/gate_ready.go`의 `CheckGateRunnable(project)`다. `<project>/theora.gate.json`을 디스크에서 읽어 `config.ParseGate`로 해석하고, `Commands`와 `Affected`의 서로 다른 `argv[0]`을 `gate.LookPath`(`core/gate/gate.go`, `exec.LookPath`를 감싸 gate 실행과 같은 탐색을 쓴다)로 찾는다. 파일이 없으면 nil이라 등록은 그대로 된다.
- 경로 구분자가 있는 상대 경로(`./bin/tool`)는 확인하지 않는다. gate는 attempt worktree 기준으로 돌고 앞 명령이 만드는 파일일 수 있다. 이름과 절대 경로만 PATH 탐색으로 판정한다.
- 실패하면 `ErrGateUnrunnable`로 감싼 오류 하나에 못 찾은 이름을 모두 담는다. 읽기·해석 오류도 같은 sentinel이다. 문구는 "등록 전에 gate를 고친다"로 끝나며 번역은 `core/lang/*/cli.json`에 있다.
- 호출 위치와 거부 방식은 [[Goal-설계-대화#등록 전 gate 실행 파일 확인]]에 있다.
- **한계(제한적인 사전 검사):** 엔진은 `project.branch` commit에서 정의를 읽지만 이 검사는 checkout 파일을 읽는다. checkout이 다른 브랜치이거나 gate 파일에 commit 안 된 변경이 있으면 결과가 다를 수 있다. 호출한 프로세스(사용자 셸, 콘솔, 엔진)의 PATH로 찾으므로 엔진 프로세스의 PATH가 다르면 놓칠 수 있다. gate를 실제로 돌리지 않으므로 엔진 실행 보증이 아니다(`docs/core/DESIGN.md` §10).

설계자 쪽 규칙: `theora.gate.json`이 있으면 등록을 제안하기 전에 현재 main에서 `theora gate`를 실행해 시작 여부를 확인하고, 이미 이 PC에 있는 도구로 돌릴 수 있으면 사용자에게 묻지 않고 명령을 정해 실행으로 확인한다. 그 변경은 등록 전에 main에 들어가야 한다(`roles/designer/skills/draft.md`, `roles/designer/skills/sketch-review.md`, `docs/core/OPERATOR-BRIEF.md` §2 "검사").

## 실행: `core/gate`

- `gate.Run(ctx, dir, commands, Options)`가 명령을 차례로 실행해 `Report`를 만든다. `Options`에는 idle timeout, 출력 한도(출력 스트림당 1MiB), 허용된 환경변수만 덮어쓰는 `Env`, `Affected`/`Changes`/`All`/`TempDir`, 명령별 `Paths`·`Input`(`Changes`·`Packages`·`Units`)을 담는 `CommandOptions`, `Observe` 진행 콜백이 있다. `paths`(접두사 `dir/`, `**` glob, 부정 `!`)에 맞는 변경과 앞 실패 단위(`U`)가 모두 없으면 그 명령은 `no matching changes`로 skipped다. `{changed-file}`은 `M\t<경로>`·`D\t<경로>`·`U\t<경로>` 줄을 담은 임시 파일의 절대 경로로 펼친다.
- 자식 환경은 닫힌 이름 목록만 넘기고 비밀을 차단한다. Go 빌드 설정은 argv를 고치지 않고 `GOFLAGS`·`GOCACHE` 환경변수로 준다. Task 명령은 `gh` 설정과 Git 자격 도우미를 비운 환경(`task_env.go`)에서 돈다.
- 플랫폼 분기는 `process_unix.go`/`process_windows.go`/`process_other.go`와 `lowil_*.go`(Windows Low 토큰)에만 있다.
- 출력 요약(argv·exit·실패 발췌·`read_output` 참조)은 `core/gate/text.go`의 `Summary` 한 곳이 만든다.

## `{affected}` 선택

`cmd/affected`(`main.go`, `packages.go`)는 stdin의 변경 경로에서 영향받는 Go 패키지를 골라 출력한다. 변경 파일이 속한 패키지와 그 패키지를 import하는 패키지(역의존)를 포함하고, 전체가 바뀌면 `./...`를 출력한다. 결과가 비면 그 명령은 skipped다. selector 실패는 gate 실패다. 엔진은 같은 attempt에서 base·정의·root·환경(run별 임시 경로 제외)이 같으면 앞 candidate gate 결과를 명령마다 재사용한다(`core/engine/gate_skip.go`의 `planCommandReuse`, 프로세스 메모리에만 두며 저장하지 않는다): 통과(skipped 포함) 명령은 `prior..candidate`, 단위로 덮인 실패 명령은 `prior..candidate`에 그 단위(`Options.Packages` 또는 `U\t<경로>`)를 더한 입력, 덮이지 않은 실패·미실행 명령은 `base..candidate`를 쓴다.

## 수동 실행

`theora gate [--all] --project <경로>`(`cmd/theora/gate.go`)는 현재 tree의 gate를 설정 파일 없이도 실행하고 명령별 argv·exit·stdout·stderr를 출력한다. `--all`은 `{affected}`를 `./...`로, `{changed-file}`을 추적 파일 전체(`M`)로 채우고 `paths`를 무시한다. `--all`이 아닐 때는 merge-base·index·작업 트리·미추적 경로 중 작업 트리에 없는 경로를 `D`로 적는다. 모두 통과하면 exit 0, 명령 실패는 1, 파일 없음은 `검사 없음`과 exit 0, 잘못된 형식은 2다. 파일 없음의 exit 0은 검사 통과 증거가 아니다.

## 구조 검사기

gate의 세 번째 명령이 `cmd/structurecheck`(구현은 `internal/structurecheck`)다. Go source의 logical line, cyclomatic complexity, nesting을 AST로 재고 production 600줄·테스트 900줄·함수 100줄·복잡도 15·중첩 4의 하드 상한과 `go/format` 일치를 판정한다. 규칙과 판정 우선순위는 [[개발-규칙과-문서]]에 있다.

검사 대상 파일은 검사기가 디렉터리를 훑어 고르지 않고 git 규칙으로 받는다. `cmd/structurecheck/main.go`의 `checkWorktree`가 `gitops.WorktreeFiles`로 목록을 받아 `structurecheck.Check(root, paths)`에 넘기고, `Discover`(`internal/structurecheck/discovery.go`)는 그 목록의 `.go`만 읽는다. 목록은 `git ls-files -z --cached --others --exclude-standard` 결과 중 작업트리에 있는 것이라 `.gitignore`가 가리는 `node_modules`·`.venv`·`target`·`dist` 같은 의존성·빌드 산출물은 언어와 무관하게 빠진다. 이 이름 목록은 검사기에 없다. Git이 추적하는 파일은 무시 규칙에 걸려도 대상이어서 추적 중인 소스를 `.gitignore`로 검사에서 숨길 수 없고, 무시된 미추적 파일은 capture가 후보 commit에 넣지 않으므로 대상이 아니다. root가 Git 작업트리가 아니면 목록 실패이므로 파일 0개로 통과하지 않고 discovery 실패(exit 2)다. `vendor`·`testdata` 자동 예외, symlink 처리(디렉터리 symlink는 따라가지 않음, root 밖을 가리키는 파일 alias는 discovery 실패)는 그대로다. 정책 본문은 `docs/code-structure-policy.md`의 "Source discovery"이고 목록 함수는 [[Git-경계#작업트리 파일 목록]]에 있다.

## 실패 항목

후보 검사·후보 gate·병합 뒤 gate는 끝날 때 명령별 원문 결과(`Report`)에서 실패 항목(`gate.FailureItems`, `core/gate/go_output.go`)을 한 번 만들어 run 결과의 `failure_items`에 저장한다. 실패한 Go 테스트는 패키지별 말단 이름이, 그 밖의 실패는 argv·exit·출력 원문의 SHA-256이 식별자(`key`)다. 기대한 base 실패와 잘린 출력은 항목이 아니다. 엔진의 되풀이 판정과 회고의 테스트별 실패 지표(`core/store/retro_runs.go`의 `gateMetrics`)는 이 저장된 항목만 읽는다 → [[맴돌기-판정#gate 실패 항목]].

## 로그와 확인

gate 명령 결과는 run의 `tool_result` 이벤트로 남고 진행 상황은 `runs.progress`에 갱신된다(`gateEvents`). 구현자는 `read_output`으로 잘린 출력을 읽는다([[에이전트-루프]]). 착륙 뒤 검사 통과를 실사용 확인으로 넓히지 않는다 — 운영 관찰은 [[개발-규칙과-문서]]의 확인 방법을 따른다.

흐름 속 위치는 [[Attempt-단계와-병합]]을 본다.
