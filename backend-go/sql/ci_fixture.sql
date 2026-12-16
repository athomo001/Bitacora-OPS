-- Datos mínimos que algunas pruebas de integración esperan encontrar en la
-- base (en desarrollo salen del seed). Solo para el CI y bases de prueba.
INSERT INTO app_config DEFAULT VALUES ON CONFLICT DO NOTHING;
INSERT INTO organizations (name, code) VALUES ('Cliente de prueba', 'ci-cliente');
INSERT INTO users (username, email, full_name, password_hash) VALUES
  ('ci-analista', 'ci@test.local', 'Analista CI', 'x'),
  ('ci-analista-2', 'ci2@test.local', 'Analista CI 2', 'x');
INSERT INTO territorial_units (kind, name, code, path) VALUES ('country', 'Chile', 'ci-cl', 'ci_cl');
WITH t AS (
  INSERT INTO teams (name, slug, kind, area_id)
  SELECT 'Guardia SOC', 'ci-guardia-soc', 'oncall', id FROM areas WHERE code = 'soc' RETURNING id
)
INSERT INTO rotation_cycles (team_id, start_day_of_week, start_time_utc) SELECT id, 1, '12:00' FROM t;
INSERT INTO escalation_policies (territorial_unit_id) SELECT id FROM territorial_units WHERE code = 'ci-cl';
INSERT INTO checklist_templates (name) VALUES ('Checklist CI');
INSERT INTO work_shifts (name, start_time, end_time) VALUES ('Turno CI', '08:00', '20:00');
