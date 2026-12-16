ALTER TABLE app_config
  ADD COLUMN audit_ttl_days INT NOT NULL DEFAULT 395,
  DROP COLUMN tickets_retention_years,
  DROP COLUMN entries_retention_years,
  DROP COLUMN audit_retention_years,
  DROP COLUMN setup_code_hash;
