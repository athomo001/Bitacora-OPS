-- Página de la organización donde se recupera o cambia la contraseña del
-- dominio. La Bitácora no la guarda: quien entra con el dominio va ahí.
ALTER TABLE ldap_config ADD COLUMN password_help_url TEXT NOT NULL DEFAULT '';
