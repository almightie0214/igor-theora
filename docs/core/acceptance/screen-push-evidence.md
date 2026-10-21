# screen-push 운영 evidence

## browser-board 시작 전 판본 확인 (2026-10-17)

설계 `screen-push` §2 `browser-board`의 spec 전제에 따라, `change-hub` 착륙 뒤 UI와 `theora run` 부모를 새 판본으로 다시 띄우고 모든 프로젝트의 부모·자식 판본을 확인했다.

- `change-hub`(T-573) merged_commit: `d57f8836e0306ef8bf1fc0574b55014991b5c172`
- 등록 프로젝트: `igor-theora` 하나 (`GET /api/projects`)
- UI: `theora-d57f8836e030.exe ui` (자동 교체)
- 부모 재시작: 콘솔 `POST /engine/stop` → `POST /engine/start` (18:16, 부모 pid 43156, 자식 pid 39068)

`.theora/data/run.state` 원문 값과 조상 확인:

```
parent=d57f8836e0306ef8bf1fc0574b55014991b5c172 child=d57f8836e0306ef8bf1fc0574b55014991b5c172
$ git merge-base --is-ancestor d57f8836e0306ef8bf1fc0574b55014991b5c172 <parent.binary_revision>
parent exit=0
$ git merge-base --is-ancestor d57f8836e0306ef8bf1fc0574b55014991b5c172 <binary_revision>
child exit=0
```

확인이 끝났으므로 `browser-board`와 `browser-log`를 시작한다. 부모 재시작으로 실행 선택이 초기화되어, 재시작 전 선택(console-standard, screen-push/screen-rows, tick-free-engine/manual-reload)을 다시 시작했다.

## T-575 일시정지 뒤 판본 재확인 (2026-10-18 01:13:48 +09:00)

운영자 요청으로 현재 판본을 다시 확인했다. `GET /api/projects`는 `igor-theora` (`I:\project\igor-theora`) 하나를 반환했고 `partial=false`, `registry_error=""`였다. 실행 중인 모든 `theora*.exe`도 이 프로젝트의 부모·자식·UI 세 프로세스였다.

`.theora/data/run.state`에서 읽은 값과 직접 실행한 검사 원문:

```text
project=I:\project\igor-theora
parent_pid=43156 parent_revision=d57f8836e0306ef8bf1fc0574b55014991b5c172
child_pid=17960 child_revision=f1dd80c1ab08ebee50d88042d7d414418803d8db
```

```powershell
git -C 'C:/work/igor-theora' merge-base --is-ancestor d57f8836e0306ef8bf1fc0574b55014991b5c172 d57f8836e0306ef8bf1fc0574b55014991b5c172
# 출력 없음, parent exit=0
git -C 'C:/work/igor-theora' merge-base --is-ancestor d57f8836e0306ef8bf1fc0574b55014991b5c172 f1dd80c1ab08ebee50d88042d7d414418803d8db
# 출력 없음, child exit=0
```

프로세스 조회 결과 부모 PID 43156은 `.theora/runtime/theora-d57f8836e030.exe run --project I:\project\igor-theora`, 자식 PID 17960은 `.theora/runtime/theora-f1dd80c1ab08.exe run --child --project I:\project\igor-theora`였고 자식의 ParentProcessId도 43156이었다. UI PID 17692는 `.theora/runtime/theora-f1dd80c1ab08.exe ui --project I:\project\igor-theora`였다.

부모·자식 모두 change-hub 병합 commit을 포함하므로 설계 §2의 판본 전제를 충족한다. `GET /api/project-board`에서 T-575는 `status=paused`, `execution.paused=true`, `active=false`, `active_run_id=0`이었다. 재시작·실행 선택·일시정지 상태 변경은 하지 않았다. 이번 재확인은 판본 점검이며 gate와 브라우저 동작 검사는 실행하지 않았다.
