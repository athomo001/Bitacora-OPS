-- Entrar con el directorio caído (dueño, 2026-12-15): hash de la última
-- contraseña del dominio que el directorio aceptó. Solo se usa si el
-- directorio no responde, y por un tiempo limitado (auth_ldap.go).
ALTER TABLE users
  ADD COLUMN ldap_password_hash TEXT,
  ADD COLUMN ldap_password_verified_at TIMESTAMPTZ;
