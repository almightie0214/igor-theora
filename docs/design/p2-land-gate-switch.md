# 착륙 gate 끄기 설정 (p2-land-gate-switch)

이 파일이 이 Goal의 설계 정본이다.

## 0. 관측 (2026-10-11)

착륙(p2-goal-branch 4-3)은 Goal마다 main 동기화 뒤 전체 gate(`theora.gate.json`: build·vet·`go test ./... -count=1`·structurecheck)를 다시 돌린다. 각 Task는 이미 같은 전체 gate를 통과했다. 2026-10-10 이후 gate run 119번, 평균 231초이며, 새 흐름의 첫 착륙(p2-publish-ahead, land run 2260)은 Goal과 무관한 git flake(`core/engine` exit 128)로 착륙 gate에서 실패해 fix Task가 생기고 Goal이 막혔다.

**결정 (사용자, 2026-10-11).** 착륙 gate를 일단 뺀다. 문제가 많아지면 다시 넣는다. 그래서 지우지 않고 설정으로 끈다.

## 1. 설정

`limits.land_gate`(bool, 기본 `true` — 설계의 기본 동작은 그대로). `false`면 착륙 run의 1단계(gate)를 건너뛴다: gate 명령만 돌리지 않는다(착륙 worktree는 그대로 정확한 candidate로 만든다 — Goal review의 reviewer가 그 checkout을 읽는다. 2026-10-11 설계 담당 정정, needs_input run 2321), land run result의 `gate`는 `"skipped"`, 이벤트 note `{"land_step":"gate","skipped":true}`. 0단계(sync)·2단계(Goal review)·3단계(ff push)는 그대로다. Goal review packet의 gate 줄은 "착륙 gate 꺼짐(limits.land_gate=false), Task gate 결과만 있다"로 쓴다. 이 키는 §17.46의 settings 다시 읽기로 다음 land run부터 적용된다. 운영 설정은 이 Goal이 착륙한 뒤 운영 세션이 `false`로 둔다.

## 2. Task

1. **`land-gate-switch`** (약 60줄). 완료 조건 테스트: `TestConfigLandGateDefaultTrue`(키가 없으면 true, false 허용), `TestLandSkipsGateWhenDisabled`(false면 Host.Gate 호출 0, result gate `skipped`, review·push는 그대로), `TestLandRunsGateByDefault`(기존 동작), `TestSettingsReloadLandGate`(바뀐 값이 다음 land run에 적용). 변경 허용 경로: `core/config/config.go`와 그 테스트, `core/release/run.go`·`text.go`(review packet의 gate 줄)와 그 테스트, `core/engine/release.go`(adapter가 설정을 넘김)·`settings.go`(필요하면)와 그 테스트, DESIGN §11 설정 예시와 키 설명(`docs/core/DESIGN.md` 또는 분할 뒤 §11을 담은 `docs/core/design/` 파일 — `TestConfigDefaultsMatchDesign`이 파싱한다), `docs/design/p2-goal-branch.md` 4-3 1단계에 한 문장.
