ALTER TABLE raci_activities DROP COLUMN area_id;
ALTER TABLE escalation_pools DROP COLUMN area_id;
ALTER TABLE escalation_incidents DROP COLUMN area_id;
DROP TRIGGER trg_escalation_policies_default_areas ON escalation_policies;
DROP FUNCTION escalation_policy_default_areas();
DROP TABLE escalation_policy_areas;
