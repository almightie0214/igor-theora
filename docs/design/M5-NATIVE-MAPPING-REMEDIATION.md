# M5-T42 — Codex request의 scoped native mapping 충돌 거부

GitHub 추적: [#128](https://github.com/almightie0214/igor-theora/issues/128).

T34 추가 검토 F-T34-01을 해소한다. T41 뒤 T35 앞에 실행하며 담당은 Studio Codex request codec이다. T41 provider identity 정합성과 다른 native mapping 일대일 조건을 검증한다.

## 확인된 문제

고정 T34 `255bdfb241ceb1c2b197d313d21ce48e2ef6b9bb`의 `encodeCodexContent`는 각 StudioCall에 대응하는 mapping 하나만 찾는다. 동일 provider+source invocation 내 서로 다른 StudioCall이 같은 NativeCall 또는 NativeItem을 쓰는 충돌을 request 전체에서 검사하지 않는다. 유효한 common history의 두 호출이 그런 충돌을 가진 채 성공 인코딩되는 overlay 재현에서 두 negative subtest가 실패했다. 서로 다른 source invocation 간 같은 native ID 재사용 control은 PASS, actual go test exit 1/skip 0이다. 원본 evidence는 `.git/codex-orchestration/planning-sync-20260906/t34/probe`에 보존한다. HTTP 송신·Tool 실행 결함을 재현했다고 주장하지 않는다.

먼저 [T27/T34 호출 계약](M5-STUDIO-OAUTH-TASKS.md), [공통 invocation](../studio-invocation-protocol.md), T34 Codex codec 문서 및 `EncodeCodexInvocation`, `encodeCodexContent`, `ValidateNativeCallMappings`와 현재 history validation을 읽는다.

## 완료 조건

1. Request encoding 전 소비하는 native mappings가 동일 provider+source invocation 범위에서 StudioCall·NativeCall·NativeItem을 일대일로 연결하는지 검증하고 충돌·누락·모호한 mapping을 거부한다. 여러 source invocation의 합법적인 native ID 재사용은 허용한다. Native ID를 전역 Studio identity로 쓰거나 호출 ID를 임의로 새로 만들어 충돌을 숨기지 않는다.
2. 정상 historical ToolCall/ToolResult 역변환을 유지한다. 서로 다른 StudioCall의 동일 NativeCall 충돌과 동일 NativeItem 충돌을 별도 회귀로 고정하고, 서로 다른 source invocation의 재사용 control을 함께 통과시킨다. 기존 foreign provider/source invocation·duplicate Studio mapping·누락 identity/unknown effect 거부도 보존한다.
3. 기존 result-side mapping validator와 역할·범위가 다른 request history 검증을 구분한다. 필요하다면 책임이 분명한 작은 codec validator로 분리하되 단순 forwarding wrapper, generic identity registry, 새로운 owner/persistence/Tool 실행을 추가하지 않는다.
4. T41의 canonical provider 정합성을 유지한 상태에서 원 재현의 의미를 보존해 fix를 검증한다. 원 probe가 역사적 `codex` 표기를 쓰는 경우 provider만 T41 정본으로 바꾼 이유와 exact delta를 남기고 충돌 조건·기대 결과를 약화하지 않는다. Frozen T34 red evidence를 새 PASS로 덮어쓰지 않는다.
5. 관련 codec/invocation focused 회귀와 fresh exact-tree checker build/direct run의 stdout JSON·stderr·명시 exit 및 source hashes를 남기고 독립 검토를 받는다. 과거 meter/receipt/common·wire digest를 재작성하지 않는다. 전체 suite나 실제 provider 호출을 새 근거 없이 반복하지 않는다. 관련 codec 정본 문서에 native mapping scope를 명시한다.

T42에서 정지해 T33/T34/T41/T42 결합 후보의 두 finding 소멸·정상 회귀·독립 검토·구조 gate·non-force 게시·exact ref 확인을 마친 뒤 T35–T39로 이어간다. 마지막 실행 종료선 T39, 전체 M5 독립 검토와 사용자 마감 재승인, M6 자동 시작 금지는 유지한다.
