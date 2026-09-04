---
summary: AST visitor가 default traversal을 대체하면 모든 child field를 정확히 한 번 순회하는 회귀 테스트가 필요하다.
---

# 수동 AST traversal의 완전성

`ast.Visitor`에서 특정 node를 직접 순회한 뒤 `nil`을 반환하면 default walker가 그 node의 나머지 child field를 방문하지 않는다. 일부 field만 수동 순회하는 구현은 syntactically valid한 subtree를 조용히 누락해 정책 gate 우회를 만들 수 있다.

안전한 패턴은 다음과 같다.

- 해당 node의 모든 관련 child field를 명시적으로 열거한다.
- 공유 subtree(예: 여러 이름이 공유하는 `ValueSpec.Type`)는 한 번만 순회한다.
- index별 의미가 있는 subtree(예: `ValueSpec.Values`)는 기존 identity mapping을 유지한다.
- 마지막에 `nil`을 반환해 default traversal과의 중복 수집을 막는다.
- 회귀 테스트는 누락뿐 아니라 collection의 exact length와 identity 순서를 검증해 중복도 잡는다.
- parser 성공만으로 충분하지 않은 특이 fixture는 compiler/type checker로도 유효성을 확인한다.
