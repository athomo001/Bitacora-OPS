-- Logo para fondos oscuros: la app lo usa cuando el tema es oscuro.
ALTER TABLE app_branding
  ADD COLUMN logo_dark BYTEA,
  ADD COLUMN logo_dark_type TEXT,
  ADD COLUMN logo_dark_name TEXT,
  ADD CONSTRAINT chk_branding_logo_dark_size CHECK (logo_dark IS NULL OR octet_length(logo_dark) <= 2097152);
