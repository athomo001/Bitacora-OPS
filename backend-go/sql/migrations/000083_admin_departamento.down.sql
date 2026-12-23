-- El pizarrón del departamento de SOC vuelve a ser el global.
UPDATE admin_notes n SET content = d.content, last_edited_by = d.last_edited_by, updated_at = d.updated_at
FROM department_notes d JOIN areas a ON a.department_id = d.department_id
WHERE a.id = 'a0000000-0000-4000-8000-000000000001';

DROP TABLE department_notes;
DROP TABLE department_admins;
