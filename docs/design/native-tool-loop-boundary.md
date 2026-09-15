# Provider-native Tool과 공통 Agent loop 경계

Studio의 `AgentExecutor.ExecutePreparedRun`은 준비된 공통 Invocation request와 durable Tool broker를 공통 Agent loop로 연결한다. Production OAuth route 연결은 이 문서의 범위가 아니며 [OAuth 작업 계약](M5-STUDIO-OAUTH-TASKS.md)의 T38에 남는다.

## 실행과 권한

- `InvocationTools`는 immutable Crew allowlist와 구현된 filesystem/source Tool schema의 교집합만 공개한다. `NativeTools` capability는 provider-native Tool 지원을 뜻하므로 별도로 유지한다.
- `ConsumeInvocationTurn`은 저장된 dispatch를 읽고 canonical event digest, 조립 결과, native mapping, Flow settlement와 기존 Tool effect를 확인한다. 새 turn은 첫 효과 전에 전체 호출을 검증한다. 거절은 receipt 없는 충돌이 아니라 원 응답에 연결한 처리 결과이며, 이미 있는 receipt는 현재 preflight로 다시 실행하지 않는다.
- text의 Tool 예시는 실행하지 않는다. 완료 text는 `LoopOutput`으로 별도 검증하며 Flow acceptance를 뜻하지 않는다.
- `InvocationDispatch`는 trusted composition port다. exact request의 reserve/dispatch와 adapter mapping 보존을 담당하며 retry나 Tool 실행 권한은 없다.
- 기존 broker의 intent/result journal이 replay를 처리한다. unknown effect는 후속 호출을 막고, 중단된 Agent Run은 기존 durable loop fence로 재실행을 막는다. native request digest는 legacy loop bytes를 바꾸지 않는 optional field로 고정한다.
- context/private continuation 구성과 encoded admission의 최종 결합은 T37 범위다. Agent loop는 vendor 분기나 private wire 해석을 하지 않는다.

## 검증 근거

- `native_loop_protocol_test.go`: partial/schema/terminal/effect 거부와 별도 역할 제출, 출처가 고정된 Anthropic fixture의 test-only 공통 의미 소비.
- `tool_processing_test.go`와 `invocation_turn_windows_test.go`: durable 거절·교정 입력, 다중 호출 preflight, receipt 우선 복원, Crew/schema/broker 구분.
- `agent_loop_windows_test.go`: 62회 호출의 진전·무진전 교정 Run, request 변경과 restart 재전송 방지.
- Studio suite 및 Bridge regression을 실행했다. 실제 OAuth 사용자 로그인이나 production 활성화의 증거는 아니다.

새 test 함수의 structure soft 경고(61–75 logical lines)는 각각 HTTP 왕복과 progress/restart의 단일 fixture lifecycle을 함께 보여주기 위해 유지한다. Production 함수는 soft/hard 상한 안에 있으며, exact-tree gate의 hard/blocking finding은 0이다. gate JSON/stderr/exit는 worker session의 `tmp`에 보존한다.
