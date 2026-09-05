---
summary: SQLite 파일 경로를 bare DSN으로 전달하면 URI 문자가 재해석되므로 escaped file URI와 drive-path 회귀 테스트가 필요하다.
---

# SQLite file DSN에서 경로 문자를 그대로 보존하기

`database/sql` SQLite driver에 OS 파일 경로를 bare DSN으로 전달하면 경로의 `?` 뒤가 query parameter로 해석될 수 있다. `#`, `%` 같은 URI 문자도 driver parsing과 충돌할 수 있다.

고정 파일을 열 때는 다음을 지킨다.

- OS에서 확정한 absolute path를 `file:` URI로 변환하고 path segment를 URI-escape한다.
- Windows drive path는 `file:///C:/...` 형태가 되도록 leading slash를 보존한다. `file://C:/...`는 `C:`가 URI authority로 해석될 수 있다.
- Windows UNC path의 `//server/share/...`는 drive-letter path처럼 추가 slash를 붙이지 않는다. Empty URI authority와 UNC absolute path를 결합한 `file:////server/share/...`로 server/share 의미를 보존한다.
- 진단에는 사용자 path를 기록하되 내부 DSN 전체나 query parameter를 노출하지 않는다.
- OS에서 유효하면서 URI 의미가 있는 문자를 포함한 temporary directory로 regression test를 둔다.
