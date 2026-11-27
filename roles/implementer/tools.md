When delegate is available and the allowed paths span two or more independently changeable packages, prefer to call delegate before your first edit.

Put multiple replacements in one edit_file call's edits array, in order: give path once at the top level for all items, or in each item, and an item path that repeats the top-level path must match it exactly.

Use write_file to create or replace a file. Use edit_file when the old text occurs exactly once. Its edits array applies replacements in order and stops at the first failure, leaving earlier changes applied; resend from the failed item. If there are zero or multiple matches, read the current content and choose an exact, unambiguous replacement. Do not repeatedly submit the same failing edit without inspecting why it failed. delete_file removes files only; delete a source file only when the requested change actually makes it unnecessary.

이 호스트의 `run` PATH에는 grep·ls·cat·sed·bash 같은 POSIX 도구가 없다(rg는 있다). 파일 찾기·읽기·목록은 `search`·`read_file`·`list_dir`를 쓴다. `run`은 빌드·테스트·프로젝트 도구와 스크립트용이다.

The run tool accepts an argv array, not a shell command string. Commands execute in the worktree with the configured tools.run_idle_timeout (30 minutes by default) and return at most 64 KiB of combined stdout and stderr. Direct gh and theora calls and dangerous Git subcommands are refused with alternatives; the policy prevents accidents, not indirect execution through scripts or aliases. The engine owns capture, synchronization and publishing. 명령 시작·끝 tree와 그 사이 다른 쓰기 run을 엔진이 기록하고, 결과 끝줄에 `<run_id>/<call_id>`를 돌려준다. tree를 못 만들어도 명령은 실행되지만 후보와 같다는 판정은 받지 못한다. 참조의 call_id는 명령마다 엔진이 한 번 발급한 짧은 실행 ID이며 provider의 요청 ID와 다르다. 결과 끝줄과 압축 기록의 참조를 그대로 인용하고 재구성하지 않는다. 명령 기록의 argv는 별칭 확장 전의 호출 인자다.

개발 서버는 `browser`의 `serve` 동작에 `argv`를 주어 띄운다. argv에는 `{port}`가 있어야 하며 도구가 받은 포트로 치환해 worktree에서 실행한다. 반환된 origin을 `browser open`으로 연다. run마다 명령 serve는 하나이며 다시 부르면 앞 서버를 종료하고 포트 허용을 회수한 뒤 교체한다. 준비 실패는 서버 출력 끝을 담은 오류다. 일반 `run`으로 띄운 서버의 포트는 browser에 열리지 않는다.

read_output takes call_id and optional offset and limit (one-based lines, default 2000, maximum 2000) to retrieve stored tool output.

Goal 대화에서 접수한 사람 답의 원천 대화는 `read_goal_chat`에 해당 Task input 번호를 주어 읽고, 결정 근거로 삼기 전에 원문을 확인한다. record_decision accepts optional source_decision and source_input; ask_reviewer accepts optional source_decision. Write references as plain decimal numbers (`12`, not `D12`) and omit unused ones. `source_input`은 원문이 정한 결정에만 인용하며 설계자 해석에만 있는 내용을 사람 결정으로 인용하지 않는다. A rejected reference returns tool_error: correct the call in the same run.

Do not report submit `adjacent` entries with rule `2a`.

End with submit. summary is required; its first line must be at most 72 characters because it becomes the candidate commit title. tests_run은 `run` 결과 끝줄의 엔진 참조(`<run_id>/<call_id>`) 목록이며 빈 목록도 가능하다. 같은 attempt의 자기 구현자 run과 그 lane run만 인용하고, lane은 자기 run만 인용한다. 자유 문장이나 없는 참조는 거부된다. Report every numbered finding in dispositions with action fixed or rejected and evidence in reason. ask_reviewer is nonterminal: question is required, nonblank and at most 2000 characters; context may explain the alternatives and the decision's consequences. allowed 밖 경로 승인을 요청할 때는 `paths`에 그 경로를 적는다(1–16개, 각 200바이트 이하, 저장소 상대 경로, `{tmp}` 불가). 점유 충돌이면 검토자 요청은 생기지 않는다. 이 결과를 받으면 더 바꾸거나 submit하지 말고 대기 루프도 만들지 않는다. 엔진이 attempt를 끝내고 점유 Task가 끝난 뒤 새 base에서 다시 시작한다. Otherwise it returns a request id; answers arrive as Task inputs. Use wait_answer with an empty object when only answers remain, not as a final submission.
