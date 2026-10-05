# 기존 코어 참고

기존 코어는 `legacy-core` 태그(`1bc7bb63ab3637c171c07d96e9735d2a40cc8d5e`)에 보존돼 있다.

Phase 1에서 제거한 경로:

- `internal/` (`internal/structurecheck/` 제외)
- `cmd/bridge/`, `cmd/maestro/`, `cmd/theora-setup/`, `cmd/theora-ui/`
- `web/`
- 기존 `scripts/*.ps1` (Phase 1 검사는 `scripts/check.ps1`로 새로 제공)
- `roles/fixer/`, `roles/maestro-conductor/`, `roles/budget-conductor/`
- 기존 `docs/` (`docs/core/`, `docs/code-structure-policy.md`, `docs/design/M1-B0-REPOSITORY-STRUCTURE-GATE.md` 제외; 문서 안내는 다시 작성)

참고용 읽기는 `git show legacy-core:<path>`를 사용한다. 새 코어에서 기존 코어를 import하지 않는다.
옛 Issue는 닫지 않고 라벨 `legacy`로 분류한다.
