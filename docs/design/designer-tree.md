# 설계 채팅이 답하도록 designer worktree를 허용한다 (designer-tree)

이 파일이 이 Goal의 설계 정본이다.

## 0. 목적, 관측, 결정 (2026-10-13)

**목적.** 사용자 2026-10-13: 콘솔 `설계` 화면에서 보낸 메시지에 설계자가 답하지 않는다 ("설계자가 답하지 못했습니다 (internal_error)").

**관측.**

- design run 4118·4120이 모두 시작 같은 초에 `failed`·`internal_error`로 끝났고 토큰은 0이다. 결과 JSON의 `error`는 `empty branch requires the maestro, build, release detached worktree`다.
- `runDesigner`(`core/engine/designer.go`)는 designer-chat 설계 3-2대로 `.theora/worktrees/designer`를 `AddWorktree(ctx, path, "", base)`로 detached로 만든다.
- `AddWorktree`는 branch가 비면 `addMaestroTree`로 가고 `maestroPath`(`core/gitops/maestro.go:30`)가 경로 이름을 `maestro`·`build`·`release`로만 허용한다. designer-chat Goal은 이 목록을 바꾸지 않았고, engine 테스트는 fake Git을 써서 이 거부를 만나지 않았다.

**결정.** `maestroPath`의 허용 이름에 `designer`를 더하고 오류 문장도 맞춘다. 진짜 Git으로 designer detached worktree를 만들고 지우는 테스트를 더한다.

## 1. designer detached worktree를 허용한다 (`designer-tree`)

1. `core/gitops/maestro.go` `maestroPath`: 허용 이름에 `designer`를 더한다. 오류 문장은 `empty branch requires the maestro, build, release, designer detached worktree`.
2. 테스트 `core/gitops/maestro_test.go` `TestMaestroDetachedWorktreeOwnership`: 첫 블록과 같은 순서(`AddWorktree` → detached 확인 → `RemoveWorktree` → `.owner` 없음)를 `maestro`와 `designer` 두 이름에 대해 돈다. `integration`·`arbitrary` 거부 단언은 그대로 둔다.

**완료 조건.** gate exit 0. 위 테스트 통과. 변경 허용 경로: `core/gitops/maestro.go`, `core/gitops/maestro_test.go`. touches: `core/gitops/maestro.go`. deps: 없음.

## 2. 하지 않는 것

- 설계 화면의 모양 개선은 이 Goal이 아니다 (사용자 의견을 받아 따로 설계한다).
- 실패한 턴의 재시도 버튼은 이 Goal이 아니다. 고친 뒤에는 새 메시지를 보내면 된다.
