-- Fase 6 del aislamiento por departamento (spec/16 §3.7.2 y §3.7.6): el admin
-- de departamento (una persona con rol usuario que administra la gente y los
-- grupos de las áreas de su departamento) y un pizarrón por departamento.

CREATE TABLE department_admins (
  department_id UUID NOT NULL REFERENCES departments(id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  PRIMARY KEY (department_id, user_id)
);
CREATE INDEX idx_department_admins_user ON department_admins(user_id);

CREATE TABLE department_notes (
  department_id UUID PRIMARY KEY REFERENCES departments(id) ON DELETE CASCADE,
  content TEXT NOT NULL DEFAULT '',
  last_edited_by UUID REFERENCES users(id) ON DELETE SET NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- El pizarrón de siempre pasa al departamento de SOC (si SOC tiene uno); el
-- global queda vacío para quien no está en ningún departamento.
INSERT INTO department_notes (department_id, content, last_edited_by, updated_at)
SELECT a.department_id, n.content, n.last_edited_by, n.updated_at
FROM admin_notes n JOIN areas a ON a.id = 'a0000000-0000-4000-8000-000000000001'
WHERE a.department_id IS NOT NULL AND n.content <> '';

UPDATE admin_notes SET content = ''
WHERE EXISTS (SELECT 1 FROM areas a WHERE a.id = 'a0000000-0000-4000-8000-000000000001' AND a.department_id IS NOT NULL);
