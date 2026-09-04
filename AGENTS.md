# AGENTS.md — Igor Theora repository contract

이 파일은 Igor Theora를 수정하는 모든 managed Agent와 direct development session이 먼저 따라야 하는 저장소 공통 계약이다. 역할별 `agent.md`와 Skill은 이 계약을 구체화할 수 있지만 약화하거나 우회할 수 없다.

상세하고 수치적인 정본은 [`docs/code-structure-policy.md`](docs/code-structure-policy.md)다.

## 저장소 방향

- Igor Theora는 기존 Auto Relay, Igor-sir 또는 Igor-Thrago의 compatibility layer가 아니다.
- 현재 설계 authority는 `README.md`와 `docs/`다. 과거 프로젝트의 이름·schema·lifecycle을 새 정본처럼 복사하지 않는다.
- 새 abstraction, owner, manager와 generic framework는 현재 Task의 실제 동작에 필요할 때만 추가한다.
- 구현 전 관련 설계 문서와 현재 source를 확인하고, 설계 의미가 바뀌면 같은 변경에서 문서를 갱신한다.

## 소유권 불변

- Flow만 Goal·Task·Graph·Node·Edge·NodeRun lifecycle을 변경한다.
- Crew만 Agent·Role Contract·Skill·Tool Authority 정본을 변경한다.
- Studio만 Room·Agent Lane·Context View·Model Invocation 실행 정본을 변경한다.
- Maestro만 Bridge process lifecycle과 exceptional incident orchestration을 지휘한다.
- Bridge와 Plugin은 위 subsystem의 정본 table을 직접 수정하지 않는다.
- 한 lifecycle에는 authoritative writer를 하나만 둔다. 다른 subsystem은 command, result, receipt 또는 projection으로 연결한다.

## 구조와 복잡도

수기 작성 production Go code의 기본 budget은 다음과 같다.

| 대상 | 권장 상한 | 하드 상한 |
| --- | ---: | ---: |
| 파일 logical lines | 400 | 600 |
| 함수·메서드 logical lines | 60 | 100 |
| 함수 cyclomatic complexity | — | 15 |
| 함수 nesting depth | — | 4 |

- 하드 상한을 넘는 새 코드나 증가분은 merge하지 않는다.
- 권장 상한을 넘으면 책임 단위 분리 또는 구체적인 유지 사유가 필요하다.
- 줄 수를 맞추기 위한 기계적 파일 분할, forwarding wrapper와 의미 없는 helper 추출은 허용하지 않는다.
- 결정, 상태 전이, persistence, 외부 부수효과와 presentation을 한 함수나 한 객체에 몰아넣지 않는다.
- `manager`, `common`, `utils`, `helpers` 같은 이름으로 관련 없는 책임을 모으지 않는다.
- 기존 over-limit 파일이 생긴 뒤에는 기능을 더 누적하지 말고, 해당 변경에서 줄이거나 선행 구조 Task를 만든다.
- generated·vendored code와 순수 fixture/static data만 좁은 예외가 될 수 있다. executable production logic의 예외는 관련 Issue, 이유와 제거 조건을 명시해야 한다.

## 역할별 적용

- Planner는 하드 상한을 넘길 가능성이 있는 작업을 소유권과 visible behavior 기준으로 나눈다.
- Implementer와 Fixer는 변경 뒤 구조 budget을 확인하고 위반을 숨기기 위해 파일만 쪼개지 않는다.
- Reviewer는 하드 상한, lifecycle owner 중복, god object, cross-subsystem direct write와 무의미한 분할을 blocking finding으로 다룬다.

## Bootstrap merge 정책

Bootstrap 동안 전체 test suite, CI와 별도 acceptance engine은 mandatory가 아니다. 그러나 구조 정책은 새 코어가 다시 거대한 절차형 코드로 굳는 것을 막는 저장소 계약이므로 예외가 아니다.

```text
independent Reviewer pass
+ structural complexity gate pass
+ reviewed tree identity
+ non-force integration
+ target ref confirmation
= bootstrap merge admission
```

기계적 checker가 아직 구현되지 않은 최초 Task에서는 Implementer와 Reviewer가 이 문서와 상세 정책을 직접 적용한다.

## 금지하는 구조

- 하나의 application/runtime manager가 Graph, Agent, Room, provider, Tool, Git과 process lifecycle을 모두 조정하는 구조
- subsystem store나 table을 다른 subsystem package가 직접 update하는 구조
- provider 오류 하나를 Goal·Task 전체의 즉시 terminal로 확산하는 구조
- 모든 대화, Tool call과 로그를 Graph Node로 만드는 구조
- 역할별 계약과 Skill을 무시하고 거대한 공통 prompt를 모든 Agent에게 주입하는 구조
- 내부 service와 adapter를 Plugin이라고 부르는 구조

작은 파일 자체가 목표는 아니다. **한 책임이 이해 가능한 크기로 유지되고, 실패와 변경의 영향 범위가 좁게 남는 것**이 목표다.
