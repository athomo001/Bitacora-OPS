-- Fase 3 del aislamiento por departamento (spec/16 §3.7.6): el escalamiento
-- no se comparte entre departamentos. Decisiones del dueño (2026-12-23):
--
-- * Cada política la ve su área dueña y además las áreas marcadas de su
--   departamento: puede haber escalamientos solo de NOC que SOC no ve. Las de
--   SOC o de NOC (las de hoy y las nuevas) quedan marcadas para las dos; quien
--   la edita puede dejarla solo para su área.
-- * Incidentes, pools y RACI pasan a tener área dueña y se ven dentro de su
--   departamento. Todo lo que existe queda en SOC.
-- * Las ventanas de mantenimiento siguen compartidas.

CREATE TABLE escalation_policy_areas (
  policy_id UUID NOT NULL REFERENCES escalation_policies(id) ON DELETE CASCADE,
  area_id UUID NOT NULL REFERENCES areas(id) ON DELETE CASCADE,
  PRIMARY KEY (policy_id, area_id)
);
CREATE INDEX idx_escalation_policy_areas_area ON escalation_policy_areas(area_id);

-- Al crear una política de SOC o de NOC (desde la app, la ETL o un fixture)
-- queda marcada para las dos.
CREATE FUNCTION escalation_policy_default_areas() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO escalation_policy_areas (policy_id, area_id)
  SELECT NEW.id, a.id FROM areas a
  WHERE NEW.area_id IN ('a0000000-0000-4000-8000-000000000001', 'a0000000-0000-4000-8000-000000000002')
    AND a.id IN ('a0000000-0000-4000-8000-000000000001', 'a0000000-0000-4000-8000-000000000002')
  ON CONFLICT DO NOTHING;
  RETURN NEW;
END $$;
CREATE TRIGGER trg_escalation_policies_default_areas AFTER INSERT ON escalation_policies
  FOR EACH ROW EXECUTE FUNCTION escalation_policy_default_areas();

INSERT INTO escalation_policy_areas (policy_id, area_id)
SELECT p.id, a.id
FROM escalation_policies p
JOIN areas a ON a.id IN ('a0000000-0000-4000-8000-000000000001', 'a0000000-0000-4000-8000-000000000002')
WHERE p.area_id IN ('a0000000-0000-4000-8000-000000000001', 'a0000000-0000-4000-8000-000000000002')
ON CONFLICT DO NOTHING;

ALTER TABLE escalation_incidents
  ADD COLUMN area_id UUID NOT NULL DEFAULT 'a0000000-0000-4000-8000-000000000001' REFERENCES areas(id) ON DELETE RESTRICT;
CREATE INDEX idx_escalation_incidents_area ON escalation_incidents(area_id);

ALTER TABLE escalation_pools
  ADD COLUMN area_id UUID NOT NULL DEFAULT 'a0000000-0000-4000-8000-000000000001' REFERENCES areas(id) ON DELETE RESTRICT;
CREATE INDEX idx_escalation_pools_area ON escalation_pools(area_id);

ALTER TABLE raci_activities
  ADD COLUMN area_id UUID NOT NULL DEFAULT 'a0000000-0000-4000-8000-000000000001' REFERENCES areas(id) ON DELETE RESTRICT;
CREATE INDEX idx_raci_activities_area ON raci_activities(area_id);
