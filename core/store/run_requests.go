package store

// The handover lookup uses the same blocking run as the engine.
const requestBlockingSQL = `(SELECT CASE WHEN b.stage='gate' AND b.failure='merged_gate_failed' THEN
 COALESCE((SELECT m.id FROM runs m WHERE m.goal_id=b.goal_id AND m.task_id=b.task_id
 AND m.stage='merge' AND m.attempt=b.attempt AND m.round=b.round AND m.id<b.id ORDER BY m.id DESC LIMIT 1),b.id)
 ELSE b.id END FROM runs b WHERE b.goal_id=r.goal_id AND b.task_id=r.task_id
 AND b.stage!='maestro' AND COALESCE(b.failure,'')!='' ORDER BY b.id DESC LIMIT 1)`
