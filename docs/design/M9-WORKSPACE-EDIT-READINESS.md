# M9 기존 source 수정 경로 보완

M9-T01 준비 점검(#103)의 기준 `853aaefb3e25c16e262d293de23369ac10fc08db`에서 선정한 A/B/C/D는 기존 UI source와 test 파일을 수정해야 한다. `internal/studio/tool_workspace.go`의 `workspace.write`는 `O_EXCL` create-only이고, `tools.go`는 model `process.run`을 거부한다. `native_loop_protocol.go`에도 기존 파일 수정 Tool 계약이 없다. 운영 host/object staging 보완(PR183, PR184)과 별개의 제품 source 누락이며 AR harness 오류가 아니다.

원 M9-T01 attempt/error/salvage와 준비 문서는 보존한다. M8 및 M11-T05–T08의 검증을 재사용하고 같은 host 연결 누락을 다시 해결하지 않는다. Marker-only 새 파일로 기존의 실제 가치 있는 자기 source 목표를 대체하지 않는다.

## 실행 순서와 종료 경계

기존 M11 뒤에 아래 `{solo}` 보완을 추가하여 **M11-T09 → 미완료 M9-T01..T05** 순서로 실행한다. 선행은 완료된 T08과 이번 T01 준비 진단이며 T01 완료가 아니다. AR은 T09까지만 실행하고 coordinator가 독립 검토·focused 회귀·fresh 구조 gate·reviewed tree·non-force 통합·exact target ref를 대조한다. 그 뒤 원 준비 초안을 현재 source에 맞춰 대조하고 실제 live 입력을 확정하여 T01을 재개한다. T09 완료는 M9 준비나 live 승인 완료가 아니다. M9-T05 이후 미등록 작업은 시작하지 않는다.

### M11-T09

**Studio model Tool의 안전한 기존 workspace 파일 수정** `{solo}`

대응 Issue: [#185](https://github.com/almightie0214/igor-theora/issues/185).

- Owner: Studio의 Tool 실행·receipt. Crew의 immutable Tool authority와 Flow의 lifecycle은 기존 owner가 유지한다. Bridge는 현재 production model 경로를 소비하며 별도 편집 executor나 store writer를 만들지 않는다.
- 범위: `tool_workspace.go`, `tools.go`, `native_loop_protocol.go` 및 관련 현재 Tool 정의·role 권한·fixture·문서. M9 목표 A/B/C/D 자체는 이 Task에서 구현하지 않는다. 새 provider, process Tool, scheduler, UI 기능은 포함하지 않는다.
- 현재 계약 하나에 명시적인 기존 파일 수정 연산을 정의한다. 새 파일 생성 의미는 유지하며 두 연산을 구계약 호환 분기로 만들지 않는다. 정확한 API/Tool 이름은 현행 호출부를 읽고 결정한다. 기존 내용을 읽은 근거와 expected content digest 등 stale-write 방지 조건, 대상 relative path, bounded 새 내용을 검증하고 누락·불일치는 수정 전에 거부한다. 부분 읽기/truncation으로 전체 내용을 읽었다고 가정하지 않는다.
- 기존 hardlink inode를 truncate하거나 model process로 우회하지 않는다. Root-relative containment, symlink/reparse·parent replacement·hardlink·protected `.git`/Windows alias 경계를 유지하고 외부 파일/secret을 변경하지 않는 교체 방식을 구현한다. 검증과 교체 사이 경합 및 동일 파일 동시 수정의 보장 범위를 source와 test로 명시한다. 플랫폼에서 안전성을 보장할 수 없으면 effect 전에 fail closed한다. 기존 파일 mode 및 실패 시 원본 보존, scratch/temp residue의 소유·정산 경계도 명시한다.
- Crew allowlist·native schema/decode·직접 `DispatchTool` 검증이 같은 계약을 적용해야 한다. Implement/Fix에 필요한 권한만 정상 Crew 경로로 명시하고 Reviewer는 기존 read-only를 유지한다. `process.run`, Git ref mutation, runtime store 접근을 열지 않는다.
- Durable intent와 동일 call ID/payload replay, 다른 payload 충돌, crash/reopen 및 불명확한 effect 보존을 유지한다. 수정 전 확정 거부와 변경 가능성이 있는 실패를 구분하여 정상 stale-write 거부를 불필요한 unknown effect로 만들지 않고, 실제 불명확한 effect를 성공/무효과로 세탁하지 않는다. 승인되지 않은 복구·자동 overwrite·receipt 합성을 하지 않는다.
- 먼저 기존 파일 편집 실패를 보여 주는 focused 회귀를 추가한다. 수정 후 정상 읽기→수정→재읽기, stale digest/타 경로·Run 근거 거부, 빈/큰 파일과 output truncation, hardlink 외부 원본 보존, symlink/parent 교체·Windows path 거부, concurrent conflict, replay와 unknown 보존을 의미 있는 test로 검증한다. 권한 없는 symlink test는 SKIP을 명시하며 다른 assertions를 함께 숨기지 않는다.
- 실제 production native model loop와 개발 stage를 local HTTP model/임시 Git fixture로 연결해 **이미 추적 중인 파일**을 Implement 및 findings→Fix가 수정하고 해당 내용이 immutable commit/candidate와 exact local publication에 도달함을 확인한다. 외부 test code가 파일을 대신 수정하거나 prebuilt success/직접 SQL seed로 통과시키지 않는다. 기존 T08 병렬 refill/UI acceptance는 재사용하며 변경과 무관한 전체 suite를 반복하지 않는다.
- 현재 Tool·개발 실행 문서를 같은 변경에서 갱신한다. Production Go file 400 권장/600 hard, 함수 60 권장/100 hard, complexity 15, nesting 4를 지킨다. 독립 Reviewer와 fresh 구조 checker build/직접 실행의 canonical stdout/stderr, exact reviewed tree, non-force 통합·target-ref 확인을 남긴다. Worker는 구현/검증 산출물을 relay에 넘기고 relay/coordinator 소유 게시·큐·마감은 기존 경로가 수행한다.

## 보존과 후속 운영 입력

이 보완은 격리된 local fixture 기반 source 개발이다. 실제 provider dispatch, OAuth/계정 변경, live3 열기/복사/변환, hold/quarantine 해제, 과거 receipt 수정은 포함하지 않는다. Root의 사용자 AGENTS 변경과 원 attempt/salvage를 보존한다. 작은 숨은 step cap, 계약 버전별 compatibility/migration은 추가하지 않는다.

T09 후 M9-T01은 실제 physical source/target pin, 지원 account/model/capacity, budget 단위·누적 잔액, Crew/role 및 candidate별 profile 승인 입력을 구체화한다. 되돌릴 수 있는 준비는 먼저 끝내고 필요한 실제 동의만 정확한 실행안으로 확인한다. T39 read-only 또는 local fixture 승인을 실제 병렬 source write/process 권한으로 확대하지 않는다. 준비 초안의 A/B/C/D/E와 fallback, 실제 owner receipt가 정본이며 fixture PASS는 B7 실사용 성공이 아니다.
