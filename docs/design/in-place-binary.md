# 재빌드 바이너리를 같은 자리에서 바꾼다 (in-place-binary)

엔진이 Theora를 다시 빌드하면 새 바이너리가 부모가 실행한 그 경로(`theora.exe`)에 들어가고, 새 자식과 UI도 늘 그 경로에서 뜬다. 바이너리는 빌드할 때 자기 revision을 안에 담으므로 옆 파일로 정체를 적지 않는다. 버전별 바이너리나 백업은 남기지 않는다. 감독 부모는 프로세스 감독만 하고 프로젝트 DB·worktree·Maestro는 만지지 않는다.

## 0. 결과

사용자 요청(2026-10-24):

- "재빌드 할때마다 바이너리가 교체되는건 좋은데, 위치가 달라지는건 의도된 게 아니야." "백업 바이너리 파일들은 어차피 git이 있어서 버전별로 생성할 수 있으니 굳이 남길 필요가 없지 싶어."
- "theora를 설치하게끔 해야하나...? 그냥 실행한 바이너리가 있는곳을 설치 위치로 놓으면 어떨까." 설치 단계는 없고 `<bin>`은 실행한 바이너리다. 이후 PC에 Theora는 하나이므로("애초에 theora를 멀티구동시킬 생각이 없는데") 바이너리는 관례상 홈 `~/.theora/theora.exe`에 둔다.
- 착륙 때 엔진이 한 번 꺼지는 것에 "theora가 갱신되면 당연히 엔진이 리빌드되니까 그렇게 되겠지."
- 감독 부모에 대해 "엔진이 예기치 않은 문제로 닫혀도 재기동시켜주는 기능을 가져가려면 부모 엔진이 필요한거 아닌가?" 이어서 "방향은 네 말대로 부모는 감독만, 작업은 엔진으로, 가상 상황의 장치는 제거." 반복 실패 처리는 "b. 대신 성공한 경우에는 성공했다고 알려줘야 해"(알리고 계속 재시도, 회복도 알림).

이 Goal은 설정과 등록 목록을 홈 `~/.theora`에 두는 `theora-home`과 엔진 하나가 모든 프로젝트를 돌리는 `one-engine`의 전제다.

관측(2026-10-24):

- 이 PC의 엔진·UI는 `I:\project\igor-theora\.theora\runtime\theora-<head 12자>.exe`에서 돈다. 재빌드는 `-buildvcs=false`로 head마다 새 파일을 만들고 정체를 옆 `.revision` 파일(head와 크기·mtime)로 적는다. 부모는 `runtime/next`로 다음 경로를 찾는다.
- 부모(`runParent`·`superviseChildren`)는 프로세스 감독 외에 프로젝트 작업을 한다.
  - 냉기동마다 프로젝트 Store를 열어 백업·계약 활성화·선택 초기화를 한다(`writeParentControl`, `coldParentControl`).
  - 자식을 띄울 때마다 프로젝트 DB의 실행 계약을 읽어 바이너리 지원을 확인한다(`checkParentChild`).
  - 교체 자식이 빠르게 실패하면 프로젝트 DB에 수정 Goal을 등록·선택한다(`addStartupGoal`).
  - 자식이 짧은 간격에 3번 끝나면 Maestro에 다시 띄울지 묻는다(`parentFailures.ask` → `engine.MaestroOnce`, 한 시간 2번, `restart` 도구).
- parent 기록은 `run.state`의 `parent` 키이고, 엔진 자식은 시작 때 읽은 그 값을 메모리에 들고 `run.state` 전체를 다시 쓴다(`assembleRunDeps`의 `ParentState`, `writeRunState`). 한 파일을 두 프로세스가 통째로 쓴다.

결과:

- **부모는 프로세스 감독만 한다.** 부모의 일은 자식 띄우기·기다리기, 예기치 않은 종료 뒤 재기동, 교체 요청 처리, 빠른 실패 복귀, 정상 종료, 자기 기록 쓰기다. 프로젝트 Store·worktree·Maestro는 만지지 않는다.
- **프로젝트 작업은 엔진(자식)이 한다.**
  - 냉기동: 사람이 켠 부모는 자식에게 냉기동 표시를 내부 자식 인자(`run --child`의 인자)로 넘긴다. 환경 변수는 쓰지 않는다(§3.2의 환경 변수 예외는 그대로다). 자식은 그 표시가 있으면 지금의 냉기동 절차(백업·계약 활성화·선택과 자동시작 비우기·generation)를 하고 자기 상태에 그 부모 pid의 냉기동 완료를 쓴다. 부모는 그 기록을 본 뒤의 launch(자동 교체·실패 재시도)에는 표시를 넘기지 않으므로, 첫 자식이 도중에 죽으면 다음 자식이 마저 한다.
  - 실행 계약 지원: 자식이 시작할 때 자기가 그 DB 계약을 지원하는지 스스로 확인한다(`checkChildExecution`). 부모는 DB를 읽지 않는다.
  - 교체 실패의 수정 Goal: 빠른 실패 복귀 때 부모는 자기 기록에 실패 사실(`replace_failed`: 실패 revision, 종료 코드, stderr 끝 8 KiB, 시각)만 쓴다. 복귀해 뜬 빌드 엔진(아래)이 시작할 때 그 기록을 읽어 자기 프로젝트에 지금과 같은 수정 Goal(`replace-<head 12자>`)을 등록·선택한다. 등록은 id로 중복을 막으므로 자식은 부모 기록을 지우지 않는다. 부모는 다음 교체가 빠른 실패 구간을 넘기면 `replace_failed`를 비운다.
- **기록은 쓰는 프로세스마다 파일이 하나다.** 부모는 `.theora/data/parent.state`만 temp+rename으로 쓰고, 엔진은 `run.state`에 자기 키만 쓴다. `run.state`에는 parent 키가 없고, 엔진은 parent 기록을 메모리에 들고 다시 쓰지 않는다. 읽는 쪽(콘솔·자식·CLI)은 두 파일을 따로 읽는다. 한 파일을 두 프로세스가 통째로 덮는 일이 없으므로 한쪽의 갱신이 다른 쪽의 옛 snapshot에 묻히지 않는다.
- **반복 실패는 알리고 계속 다시 띄운다.** 부모는 지금처럼 자식이 끝날 때마다 10초 뒤 다시 띄운다. 짧은 간격에 3번 끝나면 자기 기록에 `restart_failing`(시작 시각, 횟수, 마지막 종료 코드, stderr 끝)을 쓰고, 그 뒤 자식이 빠른 실패 구간을 넘겨 돌면 `restart_failing`을 지우고 `restart_steady`(시각)를 쓴다. UI가 그 기록 변화를 받아 받은편지함 행과 Telegram으로 `엔진이 반복해서 멈추고 있습니다`(횟수·종료 코드·stderr 첫 줄)와 `엔진이 다시 정상으로 돕니다`를 한 번씩 보낸다. 받은편지함의 실패 행은 회복되면 빠진다.
- **부모 Maestro 상담은 생성 경로 끝까지 없앤다.** 호출(`parentFailures.ask`), 실행(`engine.MaestroOnce`, maestro_once.go, maestro.go의 분기), packet(`agent.MaestroSpec.EngineFailure`와 `BuildMaestroPacket`의 `# Engine failure` 분기), 도구(`agent`의 `MaestroOnce` 분기와 `restart`), 저장(`Store.RecordMaestroTrigger`가 새 `parent` 쓰기를 받지 않음)을 지운다. 이미 저장된 parent trigger run을 지표에서 빼는 읽기 규칙은 남기고, 그 검사는 과거 기록을 SQL로 직접 넣어 준비한다.
- **바이너리가 자기 revision을 안다.** 재빌드는 빌드 head를 링크 시점 값으로 넣는다(`-ldflags -X`). `BinaryRevision`은 그 값을, 없으면(사람이 직접 빌드) 내장 VCS 값을 돌려준다. 실행 중인 프로세스의 revision은 경로의 파일이 바뀌어도 변하지 않는다. `theora version`은 이 revision도 출력한다. `.revision` 옆 파일은 없다.
- **`<bin>`은 프로세스가 시작할 때 한 번 정한 진입 경로다.** 부모는 시작할 때 `os.Executable()`을 EvalSymlinks해 `<bin>`을 정하고, 자식에는 launch 인자로 넘긴다. UI는 자기가 시작할 때 정한 값을 콘솔 값으로 들고 있다. 그 뒤에 `os.Executable()`을 다시 부르지 않는다.
- **빌드는 빌드 엔진이 한다.** 재빌드가 켜지는 엔진(실행 바이너리 revision이 자기 저장소에 있는 소스 프로젝트 엔진)이 빌드 엔진이다. 빌드는 `<bin>` 옆 `<bin>.build`로 하고, `<bin>.build version`이 빌드 head를 출력하면 `<bin>.lock` 아래에서 `<bin>.new`로 이름을 바꿔 후보로 게시한다. 실패하면 `.build`만 지운다. `.new`는 언제나 마지막 성공 빌드다. 빌드 엔진은 시작할 때 남은 `.build`·`.new`를 지우고, 교체를 요청하지 않고 끝날 때(halt 재시작 포함) `.new`를 지운다. 다른 엔진·부모·UI는 이 두 파일을 건드리지 않는다.
- **교체는 부모가 이름을 바꿔서 한다.** 빌드 엔진은 교체를 결정하면 정리 뒤 exit 3한다. 부모는 `<bin>.lock`을 잡고, `<bin>.new`가 있으면 그 revision을 `<bin>.new version`으로 확인한 뒤 `<bin>`을 `<bin>.old-<옛 revision 12자>`로, `<bin>.new`를 `<bin>`으로 옮기고 `<bin>`으로 새 자식을 띄워 자기 기록에 설치된 revision(`installed`)을 쓴다. `.new`가 없으면 `<bin>`을 그대로 다시 띄운다. 중간 실패는 이미 옮긴 것을 되돌리고 WARN 후 옛 `<bin>`으로 다시 띄운다.
- **빠른 실패 복귀도 이름 바꾸기다.** 교체 자식이 빠른 실패 구간에 끝나면 부모는 실패한 `<bin>`을 `<bin>.failed-<새 revision 12자>`로, 방금의 `<bin>.old-*`를 `<bin>`으로 되돌리고 `installed`를 고친다. 실패 head 건너뛰기는 경로가 아니라 실패 revision으로 판정한다.
- **`<bin>` 계열의 게시·이름 바꾸기·되돌리기·정리는 `<bin>.lock` 아래에서 한다.** 같은 `<bin>`을 여러 부모(프로젝트별 엔진)가 실행하므로 이 파일들을 바꾸는 일은 하나의 OS 잠금으로 직렬화한다. 교체하는 부모는 `<bin>.lock`을 잡고(기다림) 빠른 실패 구간이 끝나거나 복귀를 마칠 때까지 쥔다. 정리는 `<bin>.lock`을 기다리지 않고 잡아 보고(`codex.TryLockFile`), 잡으면 모든 `.old-*`·`.failed-*`의 삭제를 시도하고 실패한 것은 남긴다. 잡지 못하면 건너뛴다. 정리는 실행 중 이미지 삭제의 OS별 결과에 기대지 않는다. 부모는 시작할 때와 교체·복귀를 마칠 때 정리를 시도한다.
- **기다리지 않는 잠금.** core/codex 내부의 한 번 시도(`tryLockFile`)를 `codex.TryLockFile(path) (release, acquired, err)`로 공개하고, `codex.LockFile`은 그 위의 대기 루프로 남긴다.
- **UI도 같은 경로에서 다시 뜬다.** UI 자동 교체 준비는 부모 기록의 `installed`가 UI 자기 revision과 다르고 그 자손일 때다. 자동 교체와 수동 재시작은 시작 때 정한 `<bin>`을 띄운다.
- **부모 호환 검사는 하나다.** 자식 시작 검사(`checkChildExecution`)가 DB 실행 계약 지원과 함께 부모 기록의 `protocol`(감독 전용 부모 = 1, 같은 자리 교체 = 2)을 본다. 어느 쪽이든 모자라면 자식은 아무 작업도 시작하지 않고 `run.state`에 `parent_restart_required`를 남긴 뒤 exit 0한다. 옛 부모는 exit 0을 정상 종료로 처리하므로(`parentExit`) 복귀·수정 Goal 등록 없이 끝난다. 콘솔은 엔진 꺼짐과 함께 `엔진을 다시 켜야 합니다`를 보인다.
- **새 사람용 문구는 번역 표와 함께 들어간다.** 이 Goal이 더하거나 바꾸는 화면·Telegram·받은편지함·CLI 문구는 등록된 `ui-language`의 규칙대로 `lang.Text` id로 쓰고, 같은 Task에서 `core/lang`의 en·ja·zh-Hans·zh-Hant 표에 함께 넣는다. `TestLanguageTables`가 빠진 번역을 검사한다.
- **전환은 운영자가 모든 Theora 프로세스를 다시 켜는 절차다.** 옛 UI와 다른 프로젝트의 옛 엔진은 자식 교체로 바뀌지 않으므로 자동 전환 코드는 두지 않는다.

확인 방법:

- 리뷰 전 필수:
  - `TestParentSupervise`(cmd/theora, 가짜 실행기·임시 폴더):
    - 부모는 어떤 프로젝트 Store도 열지 않는다(Store 열기 hook이 불리지 않음).
    - 냉기동 부모의 첫 자식이 냉기동 절차를 하고 완료를 기록하며, 그 뒤의 재시도 자식은 표시를 받지 않는다. 첫 자식이 절차 도중 끝나면 다음 자식이 표시를 받아 마저 한다.
    - 자식이 짧은 간격에 3번 끝나면 부모 기록에 `restart_failing`이 생기고 부모는 계속 다시 띄우며, 다음 자식이 빠른 실패 구간을 넘기면 `restart_failing`이 지워지고 `restart_steady`가 생긴다. Maestro 호출은 없다.
    - 부모가 기록을 바꾼 뒤 자식이 `run.state`를 써도 부모 기록은 그대로다.
    - 빠른 실패 복귀 뒤 부모 기록에 `replace_failed`가 남고, 복귀해 뜬 빌드 엔진이 수정 Goal을 한 번 등록한다. 같은 실패로 다시 떠도 Goal은 하나다.
    - 지원하지 못하는 DB 계약이나 protocol 부족이면 자식은 작업을 시작하지 않고 `parent_restart_required`를 남기고 exit 0하며, 부모는 복귀·Goal 등록 없이 끝난다.
  - `TestTelegramNotices`·`TestConsoleInbox` 표(cmd/theora): `restart_failing`이 생기면 받은편지함 행과 Telegram 알림이 한 번 나가고, `restart_steady`가 생기면 회복 알림이 한 번 나가며 실패 행이 빠진다.
  - core/engine `TestMaestro`·core/agent 계약 표에서 parent trigger·`restart`·`# Engine failure` 행이 빠진다. core/store `TestRetroMetrics`에서 SQL로 넣은 과거 parent trigger run을 지표에서 빼는 행은 남고, `RecordMaestroTrigger`의 `parent`는 거부된다.
  - `TestInPlaceBinary`(cmd/theora, 가짜 실행기·임시 폴더):
    - 교체 요청 뒤 새 자식이 같은 `<bin>`으로 뜨고 부모 기록의 `installed`가 새 revision이다. 같은 부모에서 두 번 연속 교체해도 성공한다.
    - 후보 A가 교체를 기다리는 동안 다음 빌드 B가 실패하면 `.new`는 A로 남고 교체는 A로 한다.
    - 교체 자식이 빠르게 실패하면 `<bin>`이 옛 바이너리로 돌아오고 `installed`가 옛 revision이며, 다음 launch에 실패 head 건너뛰기가 붙는다.
    - `.new`가 없는 exit 3은 같은 `<bin>`을 다시 띄운다.
    - 교체한 부모가 `<bin>.lock`을 쥔 빠른 실패 구간에는 다른 부모의 정리가 건너뛰어 `.old-*`가 남고 복귀 rename이 성공한다. 구간이 끝난 뒤의 정리는 삭제를 시도하고, 삭제가 실패한 파일(가짜 파일 시스템이 실패를 돌려줌)을 남긴 채 오류 없이 끝나며, 남은 파일은 다음 정리 시도에서 지워진다.
    - 빌드 엔진이 아닌 엔진·부모·UI는 `.build`·`.new`를 건드리지 않고, 빌드 엔진의 시작은 남은 `.build`·`.new`를 지운다.
    - UI의 준비 판정은 시작 때 revision과 부모 기록의 `installed`로 하고, 교체 뒤 UI·부모의 재시작은 시작 때 정한 `<bin>`을 띄운다.
  - core/codex `TestAuthentication` 행: `codex.TryLockFile`은 쥔 잠금에 즉시 `acquired=false`를 돌려준다.
  - core/engine `TestRebuild` 표: 빌드 명령이 revision을 링크 값으로 넣고, `.build` 성공만 `.new`로 게시하며 실패는 `.new`를 건드리지 않는다.
  - 기존 `TestEngineParent`, `TestUILifecycle`이 새 규칙으로 통과한다. 새 production 식별자는 core/policy 금지어 검사를 통과한다.
- 착륙 뒤 운영자 단계(evidence `.theora/evidence/in-place-binary/`): 두 Task가 착륙할 때마다 엔진이 `엔진을 다시 켜야 합니다`로 한 번 꺼진다. 다른 프로젝트 엔진이 켜져 있으면 콘솔에서 끄고, UI를 끈 뒤 다시 켠다. `same-path-replace` 착륙 때는 이 PC의 바이너리가 프로젝트 안 runtime의 버전별 이름에서 돌므로, 착륙한 head를 `go build -ldflags "-X …=<head>" -o C:\Users\user\.theora\theora.exe ./cmd/theora`로 빌드해 그 파일로 UI를 띄우고 엔진을 켠다(설치 프로그램은 없다). 새 바이너리로 엔진을 켜기 전, 옛 부모·자식·UI가 모두 끝난 상태에서 옛 방식이 만든 산출물을 지운다: 각 프로젝트 `.theora/runtime/`의 `theora-*.exe`, `theora-*.exe.revision`, `theora-parent-*.exe.bak`, `next`(관측 2026-10-24: igor-theora runtime에 버전별 exe 650개 약 16.6 GB, `.revision` 546개). 지우기 전에 목록과 크기를 evidence에 남긴다. 이후 Theora 착륙 한 번 뒤 엔진 pid의 실행 파일 경로가 같고 runtime에 새 `theora-<head>.exe`가 생기지 않으며, 홈에는 `theora.exe` 하나와 진행 중 교체의 `.old-*`·`.failed-*`만 있다.

## 1. 부족한 것

1. 빌드 산출 경로가 head마다 다르고 정체가 옆 파일이다. `rebuild.go`의 빌드 명령(`-buildvcs=false`)이 `.theora/runtime/theora-<head 12자>`로 빌드하고 `.revision`을 쓰며 `gate.BinaryWithin`이 runtime 안인지 검사한다. `BinaryRevision`·`revisionBesideExecutable`·`BinaryRevisionOf`가 그 옆 파일을 매 호출 읽는다.
2. 빌드 산출과 교체 후보가 같은 파일이다(`collectBuild`·`checkBuildHead`의 마지막 성공 유지가 경로별 파일에 기대어 있다).
3. 부모가 다음 자식을 경로로 받는다. `superviseChildren`이 exit 3에 `nextChildBinary`로 `runtime/next`를 읽고 `parentReplacement.accept`·`checkReplacement`가 그 경로의 `.revision`을 확인한다. 자식은 `ErrRestartInto{Binary}`로 next를 쓴다.
4. 복귀와 건너뛰기가 경로를 정체로 쓴다(`replacementFailed`, `parentReplacement`의 `skipBinary`).
5. 옛 파일 정리가 없다.
6. 실행 경로를 필요할 때마다 다시 구한다. 콘솔은 조회 함수(`newConsoleControl`의 `executable`)를 들고 재시작 때 부르고, 부모·자식·`childHaltBinary`도 그때그때 `os.Executable()`을 부른다. UI 교체는 next 경로와 그 옆 revision을 본다(`consoleUIUpdate.ready`, ui_lifecycle.go; `/ui/restart`, console_lifecycle.go; `consoleNextReady`·`consoleEngine`, console_snapshot.go).
7. halt 재시작이 runtime 경로 검사와 next를 쓴다(`childHaltBinary`).
8. 부모가 프로젝트 작업을 한다: 냉기동(`writeParentControl`·`coldParentControl`), 실행 계약 확인(`checkParentChild`), 수정 Goal 등록(`addStartupGoal`), Maestro 상담(`parentFailures.ask`, parentOptions의 `once`·`deps`).
9. 부모 기록과 엔진 상태가 한 파일이고 둘 다 통째로 쓴다(`writeParentState`의 `parent` 키, 엔진의 `ParentState` snapshot과 `writeRunState`). 읽는 쪽도 `run.state`의 `parent` 키를 본다(`readRunState` 소비자: 콘솔, `checkParent`, `checkChildExecution`, `projectBusy`, UI).
10. 부모 Maestro 상담의 생성 경로가 남는다: core/engine `maestro_once.go`와 `maestro.go`의 분기, core/agent `MaestroOnce`(maestro.go·loop.go·types.go)와 `restart` 도구, `maestro_packet.go`의 `EngineFailure` 분기, core/store `RecordMaestroTrigger`의 `parent` 허용(지표 검사 `retroWaitMaestros`가 이 API로 과거 기록을 준비).
11. 부모 호환 검사가 실패를 오류로 끝낸다. `checkChildExecution`이 부모 실행 계약 부족을 오류로 돌려주므로 옛 부모는 빠른 실패 복귀와 `addStartupGoal`을 한다. 교체 방식을 알릴 부모 기록 필드도 없다. 검사는 `startRun`에서 `runEngine` 전에 불린다.
12. 반복 재기동 실패와 회복을 알리는 길이 없다(Telegram 후보 `telegramCandidates`, 받은편지함 `consoleActionInbox`).
13. DESIGN §7.2·§7.3(`restart` 도구), §10.5, §12.4(parent trigger), §15.1·§15.2(부모의 냉기동·Maestro 질의)·§15.4·§15.6, §18, §19와 TESTS.md가 위 동작을 정본으로 적는다.

## 2. 설계

- 부모 기록 파일 `parent.state`의 필드는 `PID`, `Revision`, `Protocol`, `Installed`, `Restarts`, `LastExit`, `ColdStart`(냉기동 표시를 넘긴 부모 pid), `ReplaceFailed`, `RestartFailing`, `RestartSteady`다. 엔진 상태에는 `ColdDone`(냉기동을 마친 부모 pid)을 더한다.
- `<bin>`은 부모·UI가 시작할 때 한 번 정해 값으로 들고 다니며, 자식은 부모가 넘긴 값을 쓴다.
- revision 링크 값은 core/engine의 패키지 변수 하나다. 빌드 명령은 `go build -ldflags "-X <그 변수>=<head>" -o <bin>.build ./cmd/theora`, 확인은 `<bin>.build version` 출력에 head가 있는지다.
- `ErrRestartInto`는 경로 없는 교체 요청이다. 게시·이름 바꾸기·되돌리기·정리는 parent.go와 rebuild.go가 같은 `<bin>.lock` 함수를 쓴다.
- 냉기동 절차(`coldParentControl`의 프로젝트 몫)와 `addStartupGoal`은 자식 시작 경로로 옮긴다.
- `gate.BinaryWithin`의 runtime 검사, `runtime/next`, `nextChildBinary`, `.revision` 읽기·쓰기, `checkParentChild`의 DB 읽기를 지운다.

## 3. 하지 않는 것

- 버전별 바이너리 보관·롤백 목록.
- 부모 자신의 자동 교체, 옛 UI·다른 프로젝트 엔진의 자동 전환.
- 같은 바이너리를 빌드하는 엔진이 둘인 경우(같은 commit의 clone 둘)의 방어. 그런 운영이 보이면 그때 정한다.
- 설정·자격·등록 목록 위치 변경(`theora-home`).
- 쓰기가 막힌 폴더의 자동 교체.

## 4. Task

### parent-supervise

부족한 것 8–13의 부모 몫. 부모를 프로세스 감독만 하게 하고, 냉기동·계약 확인·수정 Goal 등록을 자식으로 옮기며, 부모 기록을 자기 파일로 나누고, Maestro 상담을 끝까지 지우고, 반복 실패·회복을 알린다. 부모 protocol 1. 변경 허용 경로:

- `cmd/theora`
- `core/engine/maestro.go`
- `core/engine/maestro_once.go`
- `core/engine/types.go`
- `core/engine/run_state.go`
- `core/engine/contracts_test.go`
- `core/engine/contract_main_merge_test.go`
- `core/engine/contract_run_state_test.go`
- `core/agent/maestro.go`
- `core/agent/loop.go`
- `core/agent/types.go`
- `core/agent/contract_run_limits_test.go`
- `core/lang`
- `core/agent/maestro_packet.go`
- `core/store/maestro.go`
- `core/store/contract_retro_metrics_test.go`
- `docs/core/design/07-agent.md`
- `docs/core/design/12-roles.md`
- `docs/core/design/15-engine.md`
- `docs/core/design/18-console.md`
- `docs/core/design/19-notify.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §7.2·§7.3, §12.4, §15.1·§15.2·§15.6, §18, §19.1·§19.2. 완료 조건: `TestParentSupervise`, `TestTelegramNotices`, `TestConsoleInbox`, core/engine `TestMaestro`, core/agent 계약, core/store `TestRetroMetrics`, `TestLanguageTables`가 통과한다. 생산 코드 추가는 약 220줄(냉기동·계약 확인 이동 약 70, 기록 분리 약 60, 실패·회복 알림 약 50, 수정 Goal 이동 약 20, protocol 약 20)이고 상담 경로 삭제로 순감이 크다.

### same-path-replace

부족한 것 1–7과 13의 교체 몫. `parent-supervise` 뒤. 부모 protocol 2. 변경 허용 경로:

- `core/engine/rebuild.go`
- `core/engine/types.go`
- `core/engine/contract_rebuild_worker_test.go`
- `core/engine/contract_rebuild_pending_test.go`
- `core/engine/contracts_test.go`
- `core/gate/binary.go`
- `core/codex/auth.go`
- `core/codex/lockfile_unix.go`
- `core/codex/lockfile_windows.go`
- `core/codex/contract_authentication_test.go`
- `cmd/theora`
- `docs/core/design/10-cli.md`
- `docs/core/design/15-engine.md`
- `docs/core/design/18-console.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §10.5, §15.1·§15.2·§15.4·§15.6, §18. 완료 조건: `TestInPlaceBinary`, core/engine `TestRebuild`, core/codex `TestAuthentication`, 기존 `TestEngineParent`·`TestUILifecycle`이 통과한다. 생산 코드는 약 250줄(게시·이름 바꾸기·되돌리기·정리 약 110, 빌드·revision 링크 값 약 60, `<bin>` 고정 전달 약 30, UI 판정 약 30, protocol 약 20, 삭제 다수)로 본다.
