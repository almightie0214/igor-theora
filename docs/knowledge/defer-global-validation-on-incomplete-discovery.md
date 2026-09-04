---
summary: 불완전한 discovery 결과에는 전체 inventory를 전제로 하는 stale·존재 여부 검증을 적용하지 않는다.
---

# 불완전한 discovery와 전역 검증

Filesystem discovery가 오류 전까지의 항목을 보존하더라도 그 결과는 전체 inventory가 아니다. 따라서 아직 방문하지 않은 파일의 존재 여부, manifest target의 stale 여부처럼 **전체 집합을 전제로 하는 검증**을 partial inventory에 적용하면 거짓 finding을 만든다.

안전한 pipeline은 discovery failure 시 다음을 구분한다.

- 이미 수집한 source의 parse·metric 결과는 보존한다.
- 이미 판정 가능한 automatic classification inventory도 보존한다.
- 전체 source inventory가 필요한 manual target 존재 여부·stale 검증과 exception 적용은 유보한다.
- 결과를 `complete: false`로 표시하고 operational failure가 source finding보다 높은 exit 우선순위를 갖게 한다.

회귀 테스트는 정렬상 먼저 수집되는 정상 파일, 중간에서 discovery를 중단시키는 실패 항목, 그 뒤에 실제로 존재하면서 manifest가 가리키는 파일을 함께 배치해야 한다. 그래야 partial inventory를 complete inventory로 오인하는 버그를 직접 검출할 수 있다.
