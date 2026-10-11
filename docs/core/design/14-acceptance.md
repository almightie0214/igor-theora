## 14. 완료 조건 (Phase 1)

1. `scripts/check.sh`(Linux)와 `scripts/check.ps1`(Windows)가 `core/p1` head에서 exit 0: build, vet, `go test ./... -count=1`, structurecheck exit 0, policy 테스트 (§16.6 이후로는 `theora gate` exit 0과 `go test ./core/policy/`).
2. `core/engine`의 오프라인 e2e 테스트가 `TASKS.md` P1-T07의 시나리오 전부를 통과한다.
3. `THEORA_LIVE=1`로 실제 Codex 계정에서 P1-T09의 Task가 `core/p1`에 병합되고, 그 run의 `events`가 `theora log`로 조회된다. 증거(명령, `theora status` 출력, merged commit hash, 토큰 사용량)를 PR에 남긴다.
4. `core/**` 합계가 15,000 logical lines 이하다.
5. 이 문서와 코드가 일치한다. 불일치가 있으면 둘 중 하나를 같은 PR에서 고친다.

