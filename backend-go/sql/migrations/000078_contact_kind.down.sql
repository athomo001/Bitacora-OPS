UPDATE contacts SET notes = 'Lista de correo (legacy).' || COALESCE(E'\n' || notes, '') WHERE kind = 'list';
ALTER TABLE contacts DROP COLUMN kind;
