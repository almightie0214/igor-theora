CREATE TABLE IF NOT EXISTS studio_lane_messages (
 sequence INTEGER PRIMARY KEY AUTOINCREMENT,
 run_id TEXT REFERENCES studio_runs(run_id),
 project TEXT NOT NULL DEFAULT '',
 goal TEXT NOT NULL DEFAULT '',
 task TEXT NOT NULL DEFAULT '',
 requirements_revision TEXT NOT NULL DEFAULT '',
 target TEXT NOT NULL DEFAULT '',
 body TEXT NOT NULL,
 timeline_sequence INTEGER REFERENCES studio_run_evidence(sequence),
 command TEXT NOT NULL,
 kind TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('waiting','invocation_received','rejected')),
 invocation TEXT NOT NULL DEFAULT '',
 reason TEXT NOT NULL DEFAULT '',
 CHECK((task='' AND run_id IS NOT NULL) OR (project<>'' AND goal<>'' AND task<>'' AND requirements_revision<>''))
);
CREATE UNIQUE INDEX IF NOT EXISTS studio_run_message_command ON studio_lane_messages(run_id,command) WHERE task='';
CREATE UNIQUE INDEX IF NOT EXISTS studio_task_message_command ON studio_lane_messages(project,goal,task,command) WHERE task<>'';
CREATE TABLE IF NOT EXISTS studio_message_boundaries (
 run_id TEXT NOT NULL REFERENCES studio_runs(run_id),
 invocation TEXT NOT NULL,
 requirements_revision TEXT NOT NULL DEFAULT '',
 requirements TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(run_id,invocation)
);
CREATE TRIGGER IF NOT EXISTS studio_message_boundaries_no_update BEFORE UPDATE ON studio_message_boundaries BEGIN SELECT RAISE(ABORT,'immutable message boundary'); END;
CREATE TRIGGER IF NOT EXISTS studio_message_boundaries_no_delete BEFORE DELETE ON studio_message_boundaries BEGIN SELECT RAISE(ABORT,'immutable message boundary'); END;
CREATE TRIGGER IF NOT EXISTS studio_lane_messages_no_delete BEFORE DELETE ON studio_lane_messages BEGIN SELECT RAISE(ABORT,'durable message receipt'); END;
CREATE TRIGGER IF NOT EXISTS studio_lane_messages_transition BEFORE UPDATE ON studio_lane_messages
 WHEN OLD.state<>'waiting' OR NEW.state NOT IN ('invocation_received','rejected') OR NEW.sequence<>OLD.sequence OR (OLD.run_id IS NOT NULL AND NEW.run_id IS NOT OLD.run_id) OR NEW.command<>OLD.command OR NEW.kind<>OLD.kind OR NEW.body<>OLD.body OR NEW.project<>OLD.project OR NEW.goal<>OLD.goal OR NEW.task<>OLD.task OR NEW.requirements_revision<>OLD.requirements_revision OR NEW.target<>OLD.target OR NEW.timeline_sequence IS NOT OLD.timeline_sequence
 BEGIN SELECT RAISE(ABORT,'immutable message receipt'); END;
CREATE TABLE IF NOT EXISTS studio_message_targets (
 sequence INTEGER PRIMARY KEY AUTOINCREMENT,
 message_sequence INTEGER NOT NULL REFERENCES studio_lane_messages(sequence),
 command TEXT NOT NULL,
 target TEXT NOT NULL,
 expected_selection TEXT NOT NULL,
 UNIQUE(message_sequence,command)
);
CREATE TRIGGER IF NOT EXISTS studio_message_targets_no_update BEFORE UPDATE ON studio_message_targets BEGIN SELECT RAISE(ABORT,'immutable target selection'); END;
CREATE TRIGGER IF NOT EXISTS studio_message_targets_no_delete BEFORE DELETE ON studio_message_targets BEGIN SELECT RAISE(ABORT,'immutable target selection'); END;
