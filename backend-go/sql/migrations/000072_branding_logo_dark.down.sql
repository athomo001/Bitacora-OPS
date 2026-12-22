ALTER TABLE app_branding
  DROP CONSTRAINT chk_branding_logo_dark_size,
  DROP COLUMN logo_dark, DROP COLUMN logo_dark_type, DROP COLUMN logo_dark_name;
