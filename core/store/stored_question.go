package store

const storedQuestionSQL = `(child.stage IN ('implement','merge')
 AND CASE WHEN json_valid(q.payload) THEN q.payload->>'$.stored_question' END=1
 AND EXISTS(SELECT 1 FROM tasks t WHERE t.goal_id=child.goal_id AND t.id=child.task_id
 AND t.status<>'done' AND COALESCE(t.blocked_reason,'') NOT LIKE 'closed: %'))`

// Historical questions have no timed wait; their answer still admits the same execution.
var storedQuestionInputSQL = humanExecutionSQL(humanTaskSQL) + `SELECT i.id
 FROM execution_runs child CROSS JOIN events q ON q.run_id=child.id AND q.kind='note'
 JOIN task_inputs i ON i.goal_id=child.goal_id AND i.task_id=child.task_id AND i.source_question=q.seq
 WHERE ` + storedQuestionSQL + `
 AND CASE WHEN json_valid(q.payload) THEN json_type(q.payload,'$.human_question') END='object'
 AND i.kind='human_answer' AND i.delivered_run IS NULL`
