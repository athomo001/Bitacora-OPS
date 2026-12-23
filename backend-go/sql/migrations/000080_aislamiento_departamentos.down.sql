DROP TABLE organization_departments;
ALTER TABLE organizations DROP COLUMN all_departments;

-- Volver a «sin filas = todo»: las filas «todo» se quitan.
DELETE FROM management_scopes WHERE department_id IS NULL AND area_id IS NULL;
DROP INDEX idx_management_scopes_all;
ALTER TABLE management_scopes DROP CONSTRAINT management_scopes_one_target;
ALTER TABLE management_scopes ADD CONSTRAINT management_scopes_check CHECK ((department_id IS NULL) <> (area_id IS NULL));
