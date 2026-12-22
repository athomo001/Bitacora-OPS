UPDATE users SET auth_source = 'local' WHERE auth_source = 'both';
ALTER TABLE users DROP CONSTRAINT users_auth_source_check;
ALTER TABLE users ADD CONSTRAINT users_auth_source_check CHECK (auth_source IN ('auto', 'ldap', 'local'));
