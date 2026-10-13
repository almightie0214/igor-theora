# 고정 개발 fixture

`cases.json`은 jev-selection 설계 §6.1의 최소 계약 사례를 합성한 자료다.
점검 source: `dbe74401`. 원 prepare: 4108 (measure-notes), 4186/4192
(교훈 입력/단순 언급 대조). 두 Goal 수정의 원 run 번호는 unknown이다.
run-control/line-budget의 파일명, finding 문장, 후보 선언, digest는 모두
축약·합성했으며 실제 운영 DB/digest나 자격 자료에서 읽지 않았다.

라벨은 작업 요구로 먼저 작성한 계약 초안이며 fake 점수에 맞춘 정답이나
사람이 독립 확인한 품질 평가 라벨이라고 주장하지 않는다. `file_labels`와
`lesson_labels`는 공통 근거, 각 case의 같은 필드는 override다. 사람 확인과
독립 평가용 분리는 docs/evaluation/jev-selection.md의 절차를 따른다.
보류는 자료 부족을 나타내고 정확도 분모에서 제외한다.

4개 코드 후보 / 2개 교훈 유형으로 고정한다. 문서·테스트 파일은 후보 밖이다.
raw-boundary는 가산 0.5가 있어도 원점수 0.5 이하를 제외하는 계약용 점수다.
empty-capture는 빈 추천 뒤 두 후보를 성공한 쓰기로 바꾸고 실패 edit는 세지
않는다. 각 사례의 후보 밖 테스트 변경은 final diff/별도 열에만 포함한다.

기본 go test는 임시 fixture에서 끝난다. 선택적인 `-jev-evidence=<이름>`은
저장소 `.theora/evidence/<이름>/`에 fixture 원문과 실제 호출/note를 쓴다.
`-jev-python=python`은 외부 판정이 아니라 Python offline 검증만 실행한다.
fake export의 정밀도/recall은 계약 검사 결과이며 JEV 품질은 미검증이다.
