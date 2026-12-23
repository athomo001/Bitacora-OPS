-- Tipo de contacto, como en el legacy: una persona o una lista de correo.
-- El ETL lo había dejado solo en las notas: "Lista de correo (legacy)." al
-- inicio (directorio) o "· lista de correo." (contactos de escalamiento).
-- Aquí pasa a ser el dato y se quita la línea automática del directorio.
ALTER TABLE contacts ADD COLUMN kind TEXT NOT NULL DEFAULT 'person' CHECK (kind IN ('person', 'list'));
UPDATE contacts SET kind = 'list',
  notes = NULLIF(btrim(regexp_replace(notes, '^Lista de correo \(legacy\)\.\s*', ''), E' \n'), '')
WHERE notes LIKE 'Lista de correo (legacy).%' OR notes LIKE '%· lista de correo.%';
