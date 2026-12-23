-- Aislamiento por departamento, base (spec/16 §3.7, decisiones del dueño
-- 2026-12-23).

-- Alcance de la CSM explícito: una fila sin departamento ni área es «todo».
-- Sin filas ya no ve nada (antes, sin filas veía todo).
ALTER TABLE management_scopes DROP CONSTRAINT management_scopes_check;
ALTER TABLE management_scopes ADD CONSTRAINT management_scopes_one_target CHECK (department_id IS NULL OR area_id IS NULL);
CREATE UNIQUE INDEX idx_management_scopes_all ON management_scopes(user_id) WHERE department_id IS NULL AND area_id IS NULL;

-- Nadie pierde acceso al migrar: quien tiene perfil Gestión o está marcado
-- como CSM y no tenía alcance (veía todo) queda con «todo».
INSERT INTO management_scopes (user_id)
SELECT DISTINCT upg.user_id
FROM user_permission_groups upg
JOIN permission_groups pg ON pg.id = upg.permission_group_id AND pg.active
WHERE (pg.profile = 'gestion' OR 'csm' = ANY(pg.capabilities))
  AND NOT EXISTS (SELECT 1 FROM management_scopes s WHERE s.user_id = upg.user_id);

-- Clientes y departamentos: el catálogo es común; cada cliente es de todos
-- los departamentos o de los que lo atienden. Los de hoy quedan en «todos».
ALTER TABLE organizations ADD COLUMN all_departments BOOLEAN NOT NULL DEFAULT true;

CREATE TABLE organization_departments (
  organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
  department_id UUID NOT NULL REFERENCES departments(id) ON DELETE CASCADE,
  PRIMARY KEY (organization_id, department_id)
);
CREATE INDEX idx_organization_departments_department ON organization_departments(department_id);
