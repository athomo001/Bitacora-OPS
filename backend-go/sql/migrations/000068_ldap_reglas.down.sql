ALTER TABLE users DROP COLUMN ldap_pending, DROP COLUMN ldap_department_id, DROP COLUMN ldap_guid;
DROP TABLE ldap_rules;
UPDATE ldap_config SET
  url = split_part(url, E'\n', 1),
  user_filter = CASE WHEN user_filter <> '' THEN user_filter WHEN flavor = 'ad' THEN '(sAMAccountName={usuario})' ELSE '(uid={usuario})' END,
  username_attr = CASE WHEN username_attr <> '' THEN username_attr WHEN flavor = 'ad' THEN 'sAMAccountName' ELSE 'uid' END,
  name_attr = CASE WHEN name_attr <> '' THEN name_attr WHEN flavor = 'ad' THEN 'displayName' ELSE 'cn' END,
  email_attr = CASE WHEN email_attr <> '' THEN email_attr ELSE 'mail' END;
ALTER TABLE ldap_config
  ADD COLUMN start_tls BOOLEAN NOT NULL DEFAULT false,
  DROP COLUMN last_sync, DROP COLUMN last_sync_at, DROP COLUMN sync_enabled, DROP COLUMN require_rule,
  DROP COLUMN id_attr, DROP COLUMN group_base_dn, DROP COLUMN flavor,
  ALTER COLUMN user_filter SET DEFAULT '(sAMAccountName={usuario})',
  ALTER COLUMN username_attr SET DEFAULT 'sAMAccountName',
  ALTER COLUMN name_attr SET DEFAULT 'displayName',
  ALTER COLUMN email_attr SET DEFAULT 'mail';
UPDATE ldap_config SET start_tls = lower(url) LIKE 'ldap://%';
