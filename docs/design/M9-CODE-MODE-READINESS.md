# M9 Astra code-mode 도구 실행 보완

사용자는 카탈로그 요청의 `client_version`을 `0.153.4`로 고정하고 도구 실행 지원을 계속하도록 지시했다. 고정값과 관련 문서는 같은 변경에 반영하며 버전 비교 실험을 반복하지 않는다. 정상 Theora 계정의 관측에서 Astra는 `code_mode_only`다. 기존 `codexObservedCapabilities`는 이를 text-only로 좁히고 encoder/decoder와 native loop는 JSON function call만 처리한다. 계정 부재나 이미 해결한 patch/process 결함으로 돌리지 않는다.

## Source 계약과 실행 경계

공식 Codex `rust-v0.153.4`, commit `3d2ee51ca2d5db578f328aa75e20aa22c0197c9a`의 다음 source를 wire/runtime 의미의 근거로 사용한다. 원 프로젝트의 lifecycle/schema/하네스를 복제하는 authority가 아니다.

- `codex-rs/core/src/tools/code_mode/execute_spec.rs`: freeform custom Tool, JavaScript source와 optional `// @exec:` pragma.
- `codex-rs/core/src/tools/code_mode/{execute_handler,wait_spec,response_adapter}.rs`: exec/wait, cell/result 및 하위 Tool 연결.
- `codex-rs/code-mode-protocol/src/description.rs`: fresh async JavaScript, `tools` bridge, 명시적 결과 출력과 cell 간 값 보존.
- `codex-rs/core/src/tools/spec_plan.rs`: code_mode_only의 하위 Tool 직접 노출 제한.
- `codex-rs/protocol/src/models.rs`, `codex-rs/tools/src/code_mode.rs`: custom call/output와 Tool 변환. 구현자는 필요한 정확한 타입·event를 pinned source와 현재 공식 Responses 계약에서 확인한다.

Studio는 기존 직접 HTTP model invocation과 자신의 실행 owner를 유지한다. Codex CLI/app-server/exec resume로 모델을 실행하는 우회는 금지한다. 일반 function 모델의 현행 경로는 정상 capability 경로이며 구계약 호환이나 code-mode 실패의 fallback이 아니다. code_mode_only를 direct로 거짓 표시하거나 regex로 JavaScript를 Tool call처럼 추출하지 않는다.

큐는 **M11-T10 → T11 → T12 → 미완료 M9-T01..T05**, 모두 `{solo}`다. T10 선행은 완료된 T09와 실제 catalog 진단이며 T01 완료가 아니다. AR은 T12에서 정지한다. T12의 독립 통합 검토·focused 검증·fresh 구조 gate·reviewed tree·non-force 게시·exact ref를 coordinator가 대조한 뒤 원 M9 준비와 실제 운영 입력을 연결한다. T10/T11 부분 구현을 Astra 운영 준비 완료로 표시하지 않는다.

### M11-T10

**Studio code-mode invocation과 custom Tool wire 계약** `{solo}`

대응 Issue: [#189](https://github.com/almightie0214/igor-theora/issues/189).

- Owner: Studio invocation/codec. 현재 `InvocationRequest`, native Tool 정의·mapping, `codex_encode*`, `codex_decode*`, terminal/mirror/private history와 catalog selection을 먼저 읽는다.
- 현재 계약에 function/custom 호출 종류와 raw code 입력을 정확히 표현한다. 관측 ToolMode를 immutable route/request에 연결하고 다른 모델/계정/관측의 mode를 빌리지 않는다. Canonical digest·context byte 계량·protected history/private continuation을 실제 wire에 맞춘다. JSON args와 freeform code, native name/call/item identity를 혼동하지 않는다.
- Freeform exec와 구조화된 wait 정의, custom input의 delta/done/completed output 및 custom output history를 순수 codec으로 연결한다. Event/optional 필드는 위 pinned source로 확인한다. Unknown Tool/name/event, malformed/oversized 입력, duplicate/inconsistent terminal 및 identity mismatch를 거부한다.
- Common parser/fixture/config/docs를 현재 계약 하나로 갱신한다. 구버전 request/receipt migration, 버전별 decode fallback은 금지한다. Function 지원은 현재 모델 동작으로 유지한다.
- Focused: raw JavaScript 보존·custom wire roundtrip, delta/done/mirror/terminal·truncation·중복 call 충돌, custom result/private history replay와 exact scoped mapping, context accounting. Assistant text를 code처럼 실행하는 shortcut을 거부한다.
- 실제 runtime/owner admission 없이 Astra Tool capability를 열지 않는다. T11/T12가 사용할 public seam을 명시하며 이 Task는 wire 계약/회귀를 완료한다.

### M11-T11

**Studio의 격리된 JavaScript cell과 하위 Tool 실행 정산** `{solo}`

대응 Issue: [#190](https://github.com/almightie0214/igor-theora/issues/190).

- Owner: Studio 실행·Tool/effect receipt. 선행 T10. Engine 실행, Tool 결합, cell 결과·중지 정산을 책임별로 분리하고 다른 owner table을 직접 쓰지 않는다.
- 표준 JavaScript async/await·Promise·control flow를 실제 지원하는 runtime을 선택·고정한다. 의존성/native binary/WASM·license, Windows 지원, CPU 중단/메모리 제한과 engine/host 경계를 근거와 함께 문서화한다. Runtime 선택·검증은 첫 구현 단계다. 부분 interpreter, 임의 문자열 변환, 새 공용 framework나 provider native harness로 대체하지 않는다.
- Cell에 Node/process/require/import/file/network/credential/host object를 직접 제공하지 않는다. OS process 요청은 기존 Studio `process.run` 위임만 사용한다. 단순 Node `vm`을 보안 격리로 주장하지 않는다. Prototype/async callback을 통한 host 탈출·import를 검증하며 Windows에서 격리/중단/메모리 제한을 보장하지 못하면 effect 전에 명시 거부한다.
- `tools`와 description에는 해당 Run의 Crew가 허용한 Tool만 노출한다. `workspace.read/write/patch`, `source.read`, 허용된 `process.run`은 기존 broker·approval·budget·Flow resource 검증을 통과한다. 별도 파일/process 실행기는 만들지 않는다. Reviewer read-only와 모델의 Run/Lane/invocation/approval/계정 identity 선택 금지를 유지한다.
- 하위 call identity는 Studio가 부모 invocation/cell·순서에 binding하여 durable intent 전에 고정한다. 동일 call/payload replay는 원 receipt를 재사용하고 payload 충돌은 거부한다. 여러 Promise도 같은 workspace의 mutation/process completion 경계를 지키도록 기존 단일 writer에 직렬 admission하며 Task scheduler를 새로 만들지 않는다.
- Fresh cell, 명시 `text` 결과, async 완료·yield·`wait`/terminate 상태를 제공한다. Helper의 지원 subset을 정확히 기술하고 미구현 image/audio/network는 광고하지 않는다. `store/load`는 Run/Lane에 한정된 파생값이며 history/authority 정본으로 사용하지 않는다.
- CPU 무한 loop, oversized allocation/output, rejected/unawaited Promise, 취소/timeout/engine crash, wait 응답 유실/reopen을 정산한다. JS 종료만으로 이미 dispatch한 하위 effect를 종료 처리하지 않는다. 새 호출을 fence한 뒤 기존 Tool/process/provider cancel/join/drain·unknown receipt를 유지한다. 불명확 cell/하위 mutation의 재시작 blind replay를 금지한다. 예산은 원 AgentRun lineage에 누적하고 숨은 step/cell cap을 넣지 않는다. 명시 output/자원 bounds는 별도다.
- Focused 실제 engine 회귀: await tools 호출·결과 계산, cell/Run isolation, 순차·동시 Promise, 권한 없는/Reviewer Tool 거부, host/import 탈출 방어, loop/메모리/output 제한, cancel/unknown/replay/reopen. Model 실호출 없이 local fixture로 검증한다.

### M11-T12

**Astra code-mode 운영 Implement/Fix/Review 연결과 독립 통합 판정** `{solo}`

대응 Issue: [#191](https://github.com/almightie0214/igor-theora/issues/191).

- Owner: Bridge는 composition, Studio는 model/Tool/runtime, Crew/Flow는 권한/실행 정본. 선행 T10/T11.
- 실제 ToolMode와 runtime availability를 immutable selection/manifest에 연결한다. code_mode_only에는 exec/wait와 허용 하위 Tool 계약을, direct 모델에는 현행 function 경로를 제공한다. Mode 미지원/engine 미설치·불일치는 구체적 no-dispatch reason이며 조용한 모델/mode 대체는 없다.
- 운영 CLI/session의 trusted engine 설정·startup preflight·coding process profile/scope approval과 Implement/Fix/Reviewer binding을 연결한다. Stub engine, fixture-only binding, model 대신 test code가 파일을 수정하는 경로로 완료하지 않는다. CLI bearer/exclusive data lease를 유지한다.
- Production native loop/Bridge session + local HTTP SSE model + 실제 격리 JS runtime + 임시 Git으로 code_mode_only 관측 → custom JavaScript → tracked source multi-file patch/승인 process → 결과의 후속 HTTP/history → findings/Fix → fresh candidate/Gate/독립 Review → exact local publication을 검증한다. Reviewer nested patch/process를 실제 거부한다. 같은 public entry point의 direct 모델 회귀와 mode mismatch/unavailable runtime을 확인한다.
- Nested receipt/cell/Run/Artifact 및 C/H/M/tree lineage, wait/취소/unknown/reopen을 대조한다. Wire/runtime/Bridge 연결을 독립 리뷰하고 material finding을 수정·재검토한다. T09/T08의 무관한 큰 suite/UI 병렬 검증은 재사용한다.
- T12 후 coordinator가 현재 source build와 정상 catalog 관측/설정으로 Astra route 준비를 대조한다. 실제 provider 실행은 M9의 명시 운영 입력·coding process/후보별 Gate owner receipt에 따르며 fixture 성공을 live 승인으로 합성하지 않는다.

## 공통 검증과 보존

각 Task는 영향에 맞는 focused 회귀, 독립 Reviewer, fresh checker build 성공 후 직접 실행, canonical stdout/stderr, exact reviewed tree와 non-force 게시/ref를 남긴다. Production 파일400 권장/600 hard, 함수60 권장/100 hard, complexity15/nesting4를 지킨다. Runtime·wire·effect 정산을 한 manager에 몰지 않으며 필요한 engine 의존성만 추가한다.

사용자의 고정값 변경은 이미 끝난 catalog 비교 실험을 반복하지 않는다. 새 도구 behavior/failure 회귀는 수행한다. Worker의 검증 산출물과 relay/coordinator의 PR/큐/Issue 마감 소유권을 구분한다. 원 T01/T09 attempt/error/stopped/salvage, 사용자 AGENTS, live3/미정산 effects를 보존한다. 새 계정 로그인은 완료됐지만 live budget/process 동의·receipt는 아직 미확정이다. 이 source 보완에서 inference, credential 복사, hold 해제, schema migration을 하지 않는다. M9-T05 이후 미등록 작업은 시작하지 않는다.
