-- Nuevo origen de contraseña «both»: el administrador entra con la contraseña de la Bitácora o con
-- la del dominio, la que sirva. Nunca se vincula (ldap_dn queda vacío), como «local».
ALTER TABLE users DROP CONSTRAINT users_auth_source_check;
ALTER TABLE users ADD CONSTRAINT users_auth_source_check CHECK (auth_source IN ('auto', 'ldap', 'local', 'both'));
