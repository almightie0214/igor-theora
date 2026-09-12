CREATE TABLE IF NOT EXISTS studio_lane_messages (
 sequence INTEGER PRIMARY KEY REFERENCES studio_journal(sequence),
 run_id TEXT NOT NULL REFERENCES studio_runs(run_id),
 command TEXT NOT NULL,
 kind TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('waiting','invocation_received','rejected')),
 invocation TEXT NOT NULL DEFAULT '',
 reason TEXT NOT NULL DEFAULT '',
 UNIQUE(run_id,command)
);
CREATE TABLE IF NOT EXISTS studio_message_boundaries (
 run_id TEXT NOT NULL REFERENCES studio_runs(run_id),
 invocation TEXT NOT NULL,
 PRIMARY KEY(run_id,invocation)
);
CREATE TRIGGER IF NOT EXISTS studio_message_boundaries_no_update BEFORE UPDATE ON studio_message_boundaries BEGIN SELECT RAISE(ABORT,'immutable message boundary'); END;
CREATE TRIGGER IF NOT EXISTS studio_message_boundaries_no_delete BEFORE DELETE ON studio_message_boundaries BEGIN SELECT RAISE(ABORT,'immutable message boundary'); END;
CREATE TRIGGER IF NOT EXISTS studio_lane_messages_no_delete BEFORE DELETE ON studio_lane_messages BEGIN SELECT RAISE(ABORT,'durable message receipt'); END;
CREATE TRIGGER IF NOT EXISTS studio_lane_messages_transition BEFORE UPDATE ON studio_lane_messages
 WHEN OLD.state<>'waiting' OR NEW.state NOT IN ('invocation_received','rejected') OR NEW.sequence<>OLD.sequence OR NEW.run_id<>OLD.run_id OR NEW.command<>OLD.command OR NEW.kind<>OLD.kind
 BEGIN SELECT RAISE(ABORT,'immutable message receipt'); END;
