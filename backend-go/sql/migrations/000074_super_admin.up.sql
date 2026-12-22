-- Super admin: administrador que además ve y configura el directorio (LDAP)
-- y entra con su contraseña local o la del dominio. Pocos; solo con rol admin.
ALTER TABLE users ADD COLUMN is_super_admin BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE users ADD CONSTRAINT users_super_admin_role_check CHECK (NOT is_super_admin OR role = 'admin');
