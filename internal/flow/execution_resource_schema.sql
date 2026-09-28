-- Resource lifetime follows the execution slot, including quarantine. Slot
-- deletion is already guarded by exact Run/epoch/token and settled evidence.
CREATE TABLE IF NOT EXISTS flow_execution_resources (
 project TEXT NOT NULL, run_id TEXT NOT NULL, resources BLOB NOT NULL,
 PRIMARY KEY(project,run_id),
 FOREIGN KEY(project,run_id) REFERENCES flow_claims(project,run_id) ON DELETE CASCADE
);

-- An operation holds a shared effect only around actual execution. History and
-- unresolved effects survive the Run; even ordinary settlement cannot erase them.
CREATE TABLE IF NOT EXISTS flow_execution_operations (
 project TEXT NOT NULL, run_id TEXT NOT NULL, operation_id TEXT NOT NULL,
 effect_key TEXT NOT NULL, claim BLOB NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('active','settled','unknown')),
 PRIMARY KEY(project,run_id,operation_id),
 FOREIGN KEY(project,run_id) REFERENCES flow_runs(project,id)
);
-- Cleanup is immutable original-owner evidence, separate from effect settlement.
CREATE TABLE IF NOT EXISTS flow_execution_operation_releases (
 project TEXT NOT NULL, run_id TEXT NOT NULL, operation_id TEXT NOT NULL,
 effect_key TEXT NOT NULL, claim BLOB NOT NULL,
 receipt_digest BLOB NOT NULL CHECK(length(receipt_digest)=32 AND receipt_digest!=zeroblob(32)),
 PRIMARY KEY(project,run_id,operation_id),
 FOREIGN KEY(project,run_id,operation_id)
 REFERENCES flow_execution_operations(project,run_id,operation_id)
);
CREATE TRIGGER IF NOT EXISTS flow_execution_operation_release_source
 BEFORE INSERT ON flow_execution_operation_releases WHEN NOT EXISTS (
 SELECT 1 FROM flow_execution_operations o WHERE o.project=NEW.project
 AND o.run_id=NEW.run_id AND o.operation_id=NEW.operation_id
 AND o.effect_key=NEW.effect_key AND o.claim=NEW.claim
 AND (o.operation_id LIKE 'process-%' OR o.operation_id LIKE 'file-%'))
 BEGIN SELECT RAISE(ABORT,'execution cleanup source mismatch'); END;
CREATE TRIGGER IF NOT EXISTS flow_execution_operation_release_update
 BEFORE UPDATE ON flow_execution_operation_releases
 BEGIN SELECT RAISE(ABORT,'execution cleanup immutable'); END;
CREATE TRIGGER IF NOT EXISTS flow_execution_operation_release_delete
 BEFORE DELETE ON flow_execution_operation_releases
 BEGIN SELECT RAISE(ABORT,'execution cleanup immutable'); END;

-- Local conflict follows cleanup evidence; process dispatch also protects any
-- unresolved external effects. Replace the state-only index without row changes.
DROP INDEX IF EXISTS flow_execution_operation_hold;
CREATE INDEX IF NOT EXISTS flow_execution_operation_pending_key
 ON flow_execution_operations(effect_key) WHERE state!='settled';
CREATE TRIGGER IF NOT EXISTS flow_execution_operation_insert_hold
 BEFORE INSERT ON flow_execution_operations WHEN NEW.state!='settled' AND EXISTS (
 SELECT 1 FROM flow_execution_operations o WHERE o.effect_key=NEW.effect_key AND o.state!='settled'
 AND (NOT EXISTS(SELECT 1 FROM flow_execution_operation_releases released
 WHERE released.project=o.project AND released.run_id=o.run_id AND released.operation_id=o.operation_id)
 OR ((NEW.operation_id LIKE 'process-%' OR NEW.operation_id='gate')
 AND (o.operation_id LIKE 'process-%' OR o.operation_id='gate'))))
 BEGIN SELECT RAISE(ABORT,'execution operation resource protected'); END;
CREATE TRIGGER IF NOT EXISTS flow_execution_operation_update_hold
 BEFORE UPDATE ON flow_execution_operations WHEN NEW.state!='settled'
 AND NOT EXISTS(SELECT 1 FROM flow_execution_operation_releases released
 WHERE released.project=NEW.project AND released.run_id=NEW.run_id AND released.operation_id=NEW.operation_id)
 AND EXISTS (SELECT 1 FROM flow_execution_operations o
 WHERE o.effect_key=NEW.effect_key AND o.state!='settled'
 AND (o.project!=OLD.project OR o.run_id!=OLD.run_id OR o.operation_id!=OLD.operation_id)
 AND (NOT EXISTS(SELECT 1 FROM flow_execution_operation_releases released
 WHERE released.project=o.project AND released.run_id=o.run_id AND released.operation_id=o.operation_id)
 OR ((NEW.operation_id LIKE 'process-%' OR NEW.operation_id='gate')
 AND (o.operation_id LIKE 'process-%' OR o.operation_id='gate'))))
 BEGIN SELECT RAISE(ABORT,'execution operation resource protected'); END;
DROP TRIGGER IF EXISTS flow_execution_operation_slot_fence;
CREATE TRIGGER flow_execution_operation_slot_fence
 BEFORE DELETE ON flow_claims WHEN EXISTS (
 SELECT 1 FROM flow_execution_operations o WHERE o.project=OLD.project
 AND o.run_id=OLD.run_id AND o.state!='settled'
 AND NOT EXISTS(SELECT 1 FROM flow_execution_operation_releases released
 WHERE released.project=o.project AND released.run_id=o.run_id AND released.operation_id=o.operation_id))
 BEGIN SELECT RAISE(ABORT,'execution operation effects unresolved'); END;

-- A development submission releases its source slot only after atomically
-- replacing that slot-scoped reservation with this exact-destination hold.
-- The finalizer claim consumes the hold in the same transaction that installs
-- its ordinary slot-scoped resources, so no writer-admission gap exists.
CREATE TABLE IF NOT EXISTS flow_development_handoffs (
 project TEXT NOT NULL, source_run TEXT NOT NULL, task_id TEXT NOT NULL,
 graph_id TEXT NOT NULL, graph_revision INTEGER NOT NULL, destination_node TEXT NOT NULL,
 submission_digest BLOB NOT NULL CHECK(length(submission_digest)=32), resources BLOB NOT NULL,
 claimed_run TEXT,
 PRIMARY KEY(project,source_run),
 UNIQUE(project,task_id,destination_node),
 FOREIGN KEY(project,source_run) REFERENCES flow_runs(project,id),
 FOREIGN KEY(project,claimed_run) REFERENCES flow_runs(project,id),
 FOREIGN KEY(project,graph_id,graph_revision,destination_node)
 REFERENCES flow_nodes(project,graph_id,graph_revision,id)
);

CREATE TABLE IF NOT EXISTS flow_execution_operation_confirmations (
 project TEXT NOT NULL, run_id TEXT NOT NULL, operation_id TEXT NOT NULL,
 receipt_digest BLOB NOT NULL, current_claim BLOB NOT NULL,
 PRIMARY KEY(project,run_id,operation_id),
 FOREIGN KEY(project,run_id,operation_id)
 REFERENCES flow_execution_operations(project,run_id,operation_id)
);
