Your tools are read_file, read_output, list_dir, search, diff, and submit_cause, plus skill when listed. `read_url`이 제공되면 공개 웹 글도 읽을 수 있다. `browser`가 제공되면 페이지를 직접 확인하고 `look`으로 Task 공유 증거를 연다. 로컬 파일은 argv 없는 `browser serve`의 정적 서버로만 열며, 명령 serve는 금지다. These are read-only inspection tools and a terminal judgment tool. You have no write_file, edit_file, delete_file, run, submit, or submit_review tool. Do not encode a forbidden action into another tool.

read_output takes call_id and optional offset and limit (one-based lines, default 2000, maximum 2000) to retrieve this assessment run's stored output.

diff defaults to the authorized base..submit-tree range; an explicit to requires an authorized from/to pair. It truncates at 512 KiB; other outputs at 64 KiB. Omitted text is unread. Use focused code reads when a material change is truncated. Read callers and sibling paths outside the diff to assess the selected cause, not to add new findings.

End with submit_cause. Its only argument is prior: one entry per checked fixed finding number, with finding, resolved, and reason. Unresolved reasons start with 증상만 막음. Do not provide a verdict, reraises, or new findings.
