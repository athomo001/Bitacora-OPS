-- LDAP con reglas (diseño aprobado por el dueño 2026-12-16, spec/20): un grupo
-- del dominio corresponde a un departamento de la Bitácora. El dominio dice
-- quién entra y de qué departamento es; áreas, nivel y jefatura se siguen
-- decidiendo acá.
--
-- Conexión: url admite varios servidores, uno por línea (se usa el primero que
-- responde). ldap:// va siempre con StartTLS, así que el interruptor sobra. Un
-- filtro o atributo vacío usa el del tipo de directorio (flavor).
ALTER TABLE ldap_config
  ADD COLUMN flavor TEXT NOT NULL DEFAULT 'ad' CHECK (flavor IN ('ad', 'openldap', 'other')),
  ADD COLUMN group_base_dn TEXT NOT NULL DEFAULT '',
  ADD COLUMN id_attr TEXT NOT NULL DEFAULT '',
  -- true = solo entra por el dominio quien está en un grupo con regla.
  ADD COLUMN require_rule BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN sync_enabled BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN last_sync_at TIMESTAMPTZ,
  ADD COLUMN last_sync JSONB,
  DROP COLUMN start_tls,
  ALTER COLUMN user_filter SET DEFAULT '',
  ALTER COLUMN username_attr SET DEFAULT '',
  ALTER COLUMN name_attr SET DEFAULT '',
  ALTER COLUMN email_attr SET DEFAULT '';
UPDATE ldap_config SET
  flavor = CASE WHEN lower(username_attr) = 'samaccountname' THEN 'ad' ELSE 'openldap' END;
UPDATE ldap_config SET
  user_filter = CASE WHEN user_filter = '(sAMAccountName={usuario})' THEN '' ELSE user_filter END,
  username_attr = CASE WHEN username_attr = 'sAMAccountName' THEN '' ELSE username_attr END,
  name_attr = CASE WHEN name_attr = 'displayName' THEN '' ELSE name_attr END,
  email_attr = CASE WHEN email_attr = 'mail' THEN '' ELSE email_attr END
WHERE flavor = 'ad';

CREATE TABLE ldap_rules (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  -- Identidad fija del grupo (objectGUID o entryUUID): sigue al grupo aunque lo
  -- renombren o lo muevan. Sin ese dato, su DN.
  group_id TEXT NOT NULL UNIQUE,
  group_dn TEXT NOT NULL,
  group_name TEXT NOT NULL,
  department_id UUID NOT NULL REFERENCES departments(id) ON DELETE CASCADE,
  -- Dónde queda quien entra: un área con su nivel, o por ubicar (sin área).
  area_id UUID REFERENCES areas(id) ON DELETE SET NULL,
  level_id UUID REFERENCES levels(id) ON DELETE SET NULL,
  -- Personas habilitadas en el grupo la última vez que se leyó.
  members INT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_ldap_rules_department ON ldap_rules(department_id);

ALTER TABLE users
  -- Identidad fija en el directorio: la cuenta sigue vinculada aunque a la
  -- persona la cambien de carpeta (cambia su DN).
  ADD COLUMN ldap_guid TEXT,
  -- El departamento que dicen las reglas del dominio.
  ADD COLUMN ldap_department_id UUID REFERENCES departments(id) ON DELETE SET NULL,
  -- Espera que la jefatura de ese departamento (o un admin) le ponga áreas y nivel.
  ADD COLUMN ldap_pending BOOLEAN NOT NULL DEFAULT false;
CREATE UNIQUE INDEX uq_users_ldap_guid ON users(ldap_guid) WHERE ldap_guid IS NOT NULL;
CREATE INDEX idx_users_ldap_pending ON users(ldap_department_id) WHERE ldap_pending;
