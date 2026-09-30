# 프로젝트 폴더 연결

일반 로컬 UI는 **프로젝트 열기 → 폴더 선택 또는 최근 프로젝트 선택**으로 연결한다.
단일 로컬 사용자의 폴더 선택 화면에는 서버 인증·고급 연결을 제공하지 않는다. 같은 브라우저 안에서 드라이브·상위 폴더·하위 폴더를 탐색하고 현재 폴더를 선택한다.

Bridge는 `bridge_project_connections`에 물리 Git identity, Project key, 이름,
검증된 실행 설정과 최근 열기 시각을 저장한다. 연결 설정의 단일 writer이며 다른
owner의 lifecycle table은 수정하지 않는다. 신규 table만 멱등적으로 생성한다.
기존 프로젝트는 원래 key·역할·작업·target pin을 보존하며 폴더 교체·접근 불가를
자동 수선하거나 기존 기록을 삭제하지 않는다.

현재 실행 계약에 맞춰 첫 커밋과 현재 브랜치가 있는 일반 Git checkout 루트를
확인한다. 새 프로젝트는 `.theora/worktrees`, `.theora/scratch`와 현재 브랜치의
전용 `.theora/data/integration-<unique>` 저장소를 준비하고 pin을 저장한다.
실패한 초기화의 소유된 경로는 보존하고 재시도는 새 경로를 사용한다. 사용자 checkout에
직접 게시하는 대안은 checkout 보호·게시 정산 계약까지 바꿔야 하므로 채택하지
않았다. 기존 target을 덮어쓰거나 재열기를 이유로 새 pin을 만들지 않는다.
역할 계약·Go 도구는 trusted host 설정을 사용하며 Crew의 기본 초기화 API를 호출한다.
다른 프로젝트의 모델 배정·작업·승인·실행 결과를 복사하지 않는다.

`/api/projects/query`, `/api/projects/directories`, `/api/projects/open`은 기존 loopback
Host/Origin/인증 경계에서 처리한다. Open은 경로 또는 등록된 Project 중 하나만
받는다. Directories는 폴더 이름·경로만 읽고 등록하지 않는다. 돌아가기·닫기는 현재 프로젝트와 실행 상태를 바꾸지 않는다. 모든 프로젝트는 같은 Maestro → Bridge, listener와 owner DB를
사용한다. Project별 기존 API·Flow runner와 Maestro private 관측·복구를 연결한다.
전환은 초안·미확정 command를 프로젝트별로 보존한 뒤 페이지를 다시 열어 controller를
섞지 않는다. 표시 이름과 owner key는 구분하며 연결·전환·취소는 실행 요청이 아니다.

`TestProjectFoldersConnectReopenAndIsolate`는 정식 StartLocalAPI의 등록·재시작 복원,
한글·공백 경로, source 연결, 취소와 미등록 Project 거부를 검사한다.
`web/test-project-connections-browser.mjs`는 격리 데이터로 기동한 정식 Maestro →
Bridge에서 실제 HTTP로 최근 프로젝트 전환·복원, Goal 등록·격리와 desktop/320px를
검사한다. UI 전용 서버나 대체 transport를 사용하지 않는다. 저장된 역할 초안은 최신 Crew 설정을 받기 전 충돌 비교를 하지 않으며 기존 초안·미확정 command는 보존한다.
