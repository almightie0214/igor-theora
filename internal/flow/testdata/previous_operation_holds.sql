DROP TRIGGER flow_execution_operation_insert_hold;
DROP TRIGGER flow_execution_operation_update_hold;
CREATE TRIGGER flow_execution_operation_insert_hold
 BEFORE INSERT ON flow_execution_operations WHEN NEW.state!='settled' AND EXISTS (
 SELECT 1 FROM flow_execution_operations o WHERE o.effect_key=NEW.effect_key AND o.state!='settled'
 AND (NOT EXISTS(SELECT 1 FROM flow_execution_operation_releases released
 WHERE released.project=o.project AND released.run_id=o.run_id AND released.operation_id=o.operation_id)
 OR ((NEW.operation_id LIKE 'process-%' OR NEW.operation_id='gate')
 AND (o.operation_id LIKE 'process-%' OR o.operation_id='gate'))))
 BEGIN SELECT RAISE(ABORT,'execution operation resource protected'); END;
CREATE TRIGGER flow_execution_operation_update_hold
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
