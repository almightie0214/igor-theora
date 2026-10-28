CREATE TABLE IF NOT EXISTS telegram_messages (
  key TEXT PRIMARY KEY, chat_id INTEGER NOT NULL, message_id INTEGER NOT NULL,
  goal_id TEXT, task_id TEXT, sent_at TEXT NOT NULL);
CREATE VIEW IF NOT EXISTS chat_marks AS
WITH parts AS (
  SELECT key, goal_id, task_id, sent_at,
    '[' || replace(json_quote(key), ':', '","') || ']' AS tokens
  FROM telegram_messages WHERE chat_id=0 AND message_id=0
), fields AS (
  SELECT *, json_array_length(tokens) AS n, json_extract(tokens,'$[0]') AS kind,
    json_extract(tokens,'$[1]') AS a, json_extract(tokens,'$[2]') AS b,
    json_extract(tokens,'$[3]') AS c, json_extract(tokens,'$[4]') AS d
  FROM parts
)
SELECT key, goal_id, task_id, sent_at AS at FROM fields WHERE
  (kind IN ('handover-chat','handover-told') AND n=2 AND CAST(CAST(a AS INTEGER) AS TEXT)=a AND CAST(a AS INTEGER)>0)
  OR (kind IN ('newchat','delivery') AND n=3 AND CAST(CAST(a AS INTEGER) AS TEXT)=a AND CAST(a AS INTEGER)>0 AND CAST(CAST(b AS INTEGER) AS TEXT)=b AND CAST(b AS INTEGER)>0)
  OR (kind='forward' AND n=5 AND a<>'' AND d<>'' AND CAST(CAST(b AS INTEGER) AS TEXT)=b AND CAST(b AS INTEGER)>0 AND CAST(CAST(c AS INTEGER) AS TEXT)=c AND CAST(c AS INTEGER)>0)
  OR (kind='handover' AND n=3 AND instr(a,'/')>1 AND instr(a,'/')<length(a) AND instr(substr(a,instr(a,'/')+1),'/')=0 AND CAST(CAST(b AS INTEGER) AS TEXT)=b AND CAST(b AS INTEGER)>0);
CREATE TRIGGER IF NOT EXISTS chat_marks_insert INSTEAD OF INSERT ON chat_marks BEGIN
  INSERT INTO telegram_messages(key,chat_id,message_id,goal_id,task_id,sent_at)
    VALUES(NEW.key,0,0,NEW.goal_id,NEW.task_id,NEW.at);
  SELECT CASE WHEN NOT EXISTS(SELECT 1 FROM chat_marks WHERE key=NEW.key)
    THEN RAISE(ABORT,'invalid chat mark') END;
END;
CREATE TABLE IF NOT EXISTS briefings (
  id INTEGER PRIMARY KEY AUTOINCREMENT, chat_id INTEGER NOT NULL, message_id INTEGER NOT NULL,
  text TEXT NOT NULL, created_at TEXT NOT NULL, run_id INTEGER, answer TEXT,
  answered_at TEXT, sent_at TEXT, error TEXT NOT NULL DEFAULT '', UNIQUE (chat_id, message_id));
