-- Decisiones del dueño (2026-12-16): código para reinstalar tras una purga y
-- cuánto se guardan los datos.
ALTER TABLE app_config
  -- SHA-256 del código que pide el asistente inicial después de una purga
  -- (NULL: instalación nueva, no lo pide).
  ADD COLUMN setup_code_hash TEXT,
  -- Años que se guardan; NULL = sin límite.
  ADD COLUMN audit_retention_years SMALLINT DEFAULT 1 CHECK (audit_retention_years BETWEEN 1 AND 20),
  ADD COLUMN entries_retention_years SMALLINT CHECK (entries_retention_years BETWEEN 3 AND 20),
  ADD COLUMN tickets_retention_years SMALLINT CHECK (tickets_retention_years BETWEEN 3 AND 20),
  -- Nunca se usó: lo reemplaza audit_retention_years.
  DROP COLUMN audit_ttl_days;
