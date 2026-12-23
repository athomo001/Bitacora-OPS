-- Fase 4 del aislamiento por departamento (spec/16 §3.7.6): los turnos y los
-- reportes enviados tienen área dueña y se ven dentro de su departamento.
-- Los checklists y los cierres de turno toman el área de su turno. Lo que ya
-- existe queda en SOC (como el escalamiento en 000081).

ALTER TABLE work_shifts
  ADD COLUMN area_id UUID NOT NULL DEFAULT 'a0000000-0000-4000-8000-000000000001' REFERENCES areas(id) ON DELETE RESTRICT;
CREATE INDEX idx_work_shifts_area ON work_shifts(area_id);

ALTER TABLE report_history
  ADD COLUMN area_id UUID NOT NULL DEFAULT 'a0000000-0000-4000-8000-000000000001' REFERENCES areas(id) ON DELETE RESTRICT;
CREATE INDEX idx_report_history_area ON report_history(area_id, created_at DESC);
