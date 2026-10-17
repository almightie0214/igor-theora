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
