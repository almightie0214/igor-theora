# Igor Theora 문서 안내

이 디렉터리는 Igor Theora의 현재 설계 authority다. 기존 Auto Relay, Igor-sir와 Igor-Thrago의 문서나 구현이 충돌할 경우 이 저장소의 현재 문서가 우선한다.

## 읽는 순서

1. [용어와 소유권](glossary-and-ownership.md)
2. [전체 아키텍처](architecture.md)
3. [Graph 실행 모델](graph-execution.md)
4. [Agent와 Studio Runtime](agents-and-runtime.md)
5. [Context, 컴팩션과 검색](context-and-compaction.md)
6. [Bridge와 Goal 작성](bridge-and-goal-authoring.md)
7. [Maestro](maestro.md)
8. [자가개선](self-improvement.md)
9. [외부 Plugin](plugins.md)
10. [Bootstrap 로드맵](bootstrap-roadmap.md)

## 구현 추적

- [Roadmap Issue #1](https://github.com/almightie0214/igor-theora/issues/1)
- Bootstrap critical path: Issues #2–#8
- Self-hosting 이후 확장: Issues #9–#14

## 문서 규칙

- 설계 문서는 현재 의도를 설명한다. 구현이 달라졌다면 문서를 먼저 또는 같은 변경에서 갱신한다.
- 실행 history, 실험 결과와 일회성 handoff를 normative 설계 문서에 섞지 않는다.
- 새로운 subsystem owner를 추가하기 전에 기존 Flow, Crew, Studio, Maestro, Bridge 또는 Plugin Manager에 귀속할 수 없는지 먼저 확인한다.
- 동일한 lifecycle을 여러 subsystem이 동시에 소유하지 않는다.
- legacy 이름인 Auto Relay, AR, Igor-sir, Igor-Thrago, ActorSession과 Attempt는 역사적 비교나 migration 설명에서만 사용한다.
- 내부 source는 Plugin이라고 부르지 않는다. Plugin은 외부에서 설치되는 확장만 의미한다.

## 현재 상태

현재 문서는 초기 architecture baseline이다. 아직 schema, package와 interface의 exact code shape를 고정하지 않는다. 첫 구현은 문서의 owner와 visible behavior를 보존하되 가장 작은 self-hosting loop부터 만든다.
