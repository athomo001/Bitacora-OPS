-- ============================================================================
-- BitacoraSOC — Esquema PostgreSQL del núcleo obligatorio
-- Ver spec/02-alcance-y-roadmap.md sección 1 para qué queda dentro/fuera de
-- este alcance, y spec/01-arquitectura.md para el razonamiento de diseño.
--
-- `escalation_policies` usa tres columnas FK nullable con constraint
-- "exactamente una no-nula" en vez de un patrón polimórfico scope_type/scope_id,
-- para mantener integridad referencial real de Postgres en vez de validarlo
-- solo en la aplicación. Mismo patrón en team_members (user_id/contact_id).
-- ============================================================================

CREATE EXTENSION IF NOT EXISTS pgcrypto;  -- gen_random_uuid()
CREATE EXTENSION IF NOT EXISTS ltree;     -- territorial_units.path

-- ===== AUTH =====
CREATE TYPE user_role AS ENUM ('admin','user','auditor','guest');

CREATE TABLE users (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  username TEXT NOT NULL UNIQUE,
  email TEXT NOT NULL UNIQUE,
  full_name TEXT,
  phone TEXT,
  birthday DATE,
  avatar_url TEXT,
  -- Nunca texto plano (spec/10-armonizacion.md, pregunta directa del dueño).
  -- bcrypt (golang.org/x/crypto/bcrypt), costo 12 para hashes nuevos — ver
  -- 07-backend-arquitectura-go.md sección 6.5 para el razonamiento completo
  -- (por qué bcrypt y no Argon2id, migración directa de los hashes legacy
  -- costo 8 sin resetear contraseñas, y re-hash oportunista en login).
  password_hash TEXT NOT NULL,
  role user_role NOT NULL DEFAULT 'user',
  cargo_label TEXT,
  mfa_enabled BOOLEAN NOT NULL DEFAULT false,
  mfa_secret_encrypted TEXT,
  is_guest BOOLEAN NOT NULL DEFAULT false,
  guest_expires_at TIMESTAMPTZ,
  -- spec/10-armonizacion.md (barrido de gaps): el legacy bloquea todo endpoint
  -- salvo perfil-propio/logout mientras este flag esté en true (código
  -- `FORCE_SETUP_REQUIRED`) — se usa tanto para cuentas nuevas creadas por
  -- admin con contraseña temporal como para `POST /api/users/force-reset-all`
  -- (ver `04-contratos-api.md`). No estaba en el núcleo nuevo.
  must_change_password BOOLEAN NOT NULL DEFAULT false,
  failed_login_attempts INT NOT NULL DEFAULT 0,
  locked_until TIMESTAMPTZ,
  -- Gap real encontrado al implementar la Fase 4: POST /api/auth/forgot-password
  -- /reset-password (04-contratos-api.md) no tenían dónde persistir el token
  -- de reseteo. Mismo mecanismo que el legacy (`backend/src/routes/auth.js`,
  -- comentario "C5 — Reducido por seguridad"), investigado antes de diseñar
  -- (regla de oro): token de 32 bytes aleatorios enviado por correo, se
  -- guarda acá solo su hash SHA-256 (nunca el token crudo — un dump de esta
  -- tabla no debe alcanzar para resetear una contraseña), expira a los 5
  -- minutos (recortado a propósito por el legacy desde 1h original).
  reset_password_token_hash TEXT,
  reset_password_expires_at TIMESTAMPTZ,
  active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- Los tokens emitidos antes ya no valen (se marca al cambiar la contraseña, 000065).
  sessions_valid_from TIMESTAMPTZ,
  -- 000066: último intervalo de un código MFA usado (no sirve dos veces).
  mfa_last_step BIGINT
);
CREATE INDEX idx_users_role ON users(role) WHERE active;
CREATE INDEX idx_users_reset_token ON users(reset_password_token_hash) WHERE reset_password_token_hash IS NOT NULL;

-- spec/10-armonizacion.md (barrido de gaps): `failed_login_attempts`/`locked_until`
-- de arriba son bloqueo POR CUENTA (un usuario específico) — el legacy además
-- tiene un rate limit POR IP en `POST /api/auth/login` (5 intentos/15min,
-- `rate-limiter.js`), un control complementario y distinto: sin él, un
-- atacante puede probar contraseñas contra MUCHOS usuarios distintos desde la
-- misma IP sin disparar el bloqueo de ninguna cuenta individual (user
-- enumeration / password spraying). Se modela en Postgres (no en memoria del
-- proceso Go) específicamente para que el límite sea correcto en el clúster
-- HA de 2 nodos (`09-alta-disponibilidad-2-nodos.md`) — un atacante
-- alternando de nodo no debe poder duplicar su cupo de intentos. Volumen bajo
-- (solo intentos de login), así que el costo de una consulta a Postgres por
-- intento es insignificante.
CREATE TABLE login_rate_limits (
  ip_address TEXT PRIMARY KEY,
  attempt_count INT NOT NULL DEFAULT 1,
  window_started_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE token_denylist (
  jti UUID PRIMARY KEY,
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_token_denylist_expires ON token_denylist(expires_at);

CREATE TABLE api_keys (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,
  key_prefix TEXT NOT NULL UNIQUE,
  key_hash TEXT NOT NULL,
  scopes TEXT[] NOT NULL DEFAULT '{}',
  active BOOLEAN NOT NULL DEFAULT true,
  last_used_at TIMESTAMPTZ,
  expires_at TIMESTAMPTZ,
  created_by UUID REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- -----------------------------------------------------------------------------
-- Grupos de permisos atomizados (spec/10-armonizacion.md punto 1).
--
-- Reemplaza el patrón ad-hoc del legacy (`backend/src/routes/directory.js`:
-- `EDIT_ONLY_CARGOS`/`FULL_DIRECTORY_CARGOS`, dos Set() de strings de
-- `cargoLabel` normalizados a mano, comparados con texto libre y hardcodeados
-- en el código — un typo en el cargo de un usuario rompe el permiso en
-- silencio, y no hay forma de gobernarlo desde la GUI). No reemplaza `role`
-- (admin/user/auditor/guest seguirá gobernando privilegios de administración
-- del sistema) — es una capa adicional para acotar en qué módulo (SOC/NOC) y
-- con qué capacidades opera un usuario `role='user'`. Un usuario puede estar
-- en varios grupos a la vez (ej. "N1" + "CSM"); sus capacidades y su alcance
-- de módulo son la UNIÓN de todos sus grupos. `admin` siempre tiene todo,
-- sin pasar por grupos (mismo atajo que `isAdmin(req)` en el legacy).
-- El alcance de módulo de un grupo se cruza con `app_config.soc_module_enabled`/
-- `noc_module_enabled`: un grupo puede autorizar 'noc', pero si la instancia
-- nunca activó el módulo NOC, sigue sin aplicar (dos gates independientes).
-- -----------------------------------------------------------------------------
CREATE TYPE permission_group_module_scope AS ENUM ('soc', 'noc', 'both', 'none');

CREATE TABLE permission_groups (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  code TEXT NOT NULL UNIQUE,           -- Ej: 'n1', 'n2', 'csm', 'jefe_area'
  name TEXT NOT NULL,                  -- Ej: 'Analista N1'
  module_scope permission_group_module_scope NOT NULL DEFAULT 'both',
  capabilities TEXT[] NOT NULL DEFAULT '{}', -- Ej: '{directory:write, directory:delete, tickets:assign}'
  active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE user_permission_groups (
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  permission_group_id UUID NOT NULL REFERENCES permission_groups(id) ON DELETE CASCADE,
  assigned_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  assigned_by UUID REFERENCES users(id),
  PRIMARY KEY (user_id, permission_group_id)
);
CREATE INDEX idx_user_permission_groups_group ON user_permission_groups(permission_group_id);

-- ===== TERRITORIO / ORGANIZACIONES / ACTIVOS =====
-- spec/10-armonizacion.md: estos 4 valores son niveles ESTRUCTURALES genéricos
-- (profundidad en el árbol ltree), no terminología chilena hardcodeada — el
-- sistema no asume "región"/"comuna" en ningún punto del código ni del DDL.
-- Lo que SÍ es específico de cada país es cómo se LLAMA cada nivel ("Región"
-- en Chile, "Departamento" en Colombia/Perú, "Estado" en México/Brasil,
-- "Provincia" en Argentina/España) — eso se configura en
-- `app_config.territorial_kind_labels` (ver abajo), nunca en un ENUM ni en
-- código Go. Los DATOS (qué regiones/comunas/ciudades existen) tampoco se
-- hardcodean: se cargan vía `POST /api/territorial-units/import` (JSON
-- anidado, no CSV — es un árbol, no una lista plana; ver `04-contratos-api.md`
-- y la nota de armonización en `01-arquitectura.md` sección 4), incluido el
-- seed de Chile.
CREATE TYPE territorial_kind AS ENUM ('country','region','zone','site');

CREATE TABLE territorial_units (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  parent_id UUID REFERENCES territorial_units(id),
  kind territorial_kind NOT NULL,
  name TEXT NOT NULL,
  code TEXT NOT NULL UNIQUE,
  path LTREE NOT NULL,
  address TEXT,                     -- spec/10-armonizacion.md: preparar el terreno para mapas (OpenStreetMap/Leaflet) a futuro. Tiene sentido sobre todo en kind='site' (una región/zona no tiene una única dirección); no se restringe por CHECK porque cargar una dirección aproximada en una zona tampoco es un error de negocio real.
  latitude NUMERIC(9,6),
  longitude NUMERIC(9,6),
  active BOOLEAN NOT NULL DEFAULT true,
  CONSTRAINT chk_territorial_units_lat CHECK (latitude IS NULL OR latitude BETWEEN -90 AND 90),
  CONSTRAINT chk_territorial_units_lng CHECK (longitude IS NULL OR longitude BETWEEN -180 AND 180)
);
CREATE INDEX idx_territorial_units_path ON territorial_units USING GIST (path);

-- Organizaciones unificadas: clientes finales, empresas contratistas/terciarias,
-- carriers de enlace y nuestra propia operación interna.
-- Tipos configurables desde la migración 000013 (antes, enum fijo): el admin
-- crea, renombra y borra los suyos; los de sistema solo se renombran.
CREATE TABLE organization_types (
  code TEXT PRIMARY KEY CHECK (code ~ '^[a-z0-9_]{2,40}$'),
  name TEXT NOT NULL,
  description TEXT,
  is_client BOOLEAN NOT NULL DEFAULT false, -- se elige como cliente en tickets y escalamiento
  system BOOLEAN NOT NULL DEFAULT false,    -- lo usa la app: se renombra pero no se borra
  sort_order INT NOT NULL DEFAULT 100,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE organizations (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,
  code TEXT NOT NULL UNIQUE,
  type TEXT NOT NULL DEFAULT 'client' REFERENCES organization_types(code) ON UPDATE CASCADE,
  active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- Mandante a través del cual se atiende a esta organización ("GLOBEX vía Nexo").
  via_organization_id UUID REFERENCES organizations(id) ON DELETE SET NULL,
  CONSTRAINT chk_organizations_via_not_self CHECK (via_organization_id IS NULL OR via_organization_id <> id)
);
CREATE INDEX idx_organizations_type ON organizations(type) WHERE active;

-- Vista o alias para mantener compatibilidad semántica con 'clients' del núcleo
CREATE VIEW clients AS
  SELECT o.id, o.name, o.code, o.active, o.created_at
  FROM organizations o JOIN organization_types t ON t.code = o.type
  WHERE t.is_client;

CREATE TABLE services (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  organization_id UUID NOT NULL REFERENCES organizations(id),
  name TEXT NOT NULL,
  code TEXT NOT NULL UNIQUE,
  active BOOLEAN NOT NULL DEFAULT true,
  UNIQUE(organization_id, name)
);

-- -----------------------------------------------------------------------------
-- Fuentes de logs y orígenes tecnológicos de telemetría (desacoplado de clientes)
-- -----------------------------------------------------------------------------
CREATE TABLE catalog_log_sources (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  code TEXT NOT NULL UNIQUE,          -- Ej: 'fortinet_firewall', 'crowdstrike_edr', 'cisco_switch'
  display_name TEXT NOT NULL,         -- Ej: 'Firewall Perimetral Fortinet'
  category TEXT NOT NULL,             -- 'network', 'endpoint', 'identity', 'cloud'
  default_parser TEXT,                -- Parser o normalizador asociado
  active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_catalog_log_sources_cat ON catalog_log_sources(category) WHERE active;

-- =============================================================================
-- FASE 8 (DIFERIDO) — auditoría de alcance: ingesta Zabbix/webhook, "Tormenta de
-- Enlaces" y el dashboard /metrics se movieron al Backlog Post-Corte (ver 08-fase6-modulos-
-- diferidos.md sección "Integraciones"/"Reportes"). No se borran estas tablas
-- (otra sesión puede estar trabajando sobre ellas), solo se marcan como fuera
-- del corte inicial -- no construir en núcleo hasta que se retomen.
-- =============================================================================

-- -----------------------------------------------------------------------------
-- Plantillas de mensajes para redacción rápida asistida (Zabbix -> Cajón Bitácora)
-- -----------------------------------------------------------------------------
CREATE TABLE message_templates (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,                  -- Ej: 'Notificación Inicial Caída Enlace BGP'
  category TEXT NOT NULL,              -- 'incident_start', 'incident_update', 'incident_resolved'
  title_template TEXT NOT NULL,        -- Ej: '[ALERTA] Corte en {{.AssetName}} (Circuito: {{.CircuitId}})'
  body_template TEXT NOT NULL,         -- Markdown: 'Estimados,\nSe detecta corte en {{.AssetName}}...'
  suggested_severity TEXT NOT NULL DEFAULT 'critical',
  active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- -----------------------------------------------------------------------------
-- Reglas de integración y alertas en pantalla (Zabbix / Webhooks Inbound)
-- -----------------------------------------------------------------------------
CREATE TABLE alert_ingestion_rules (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  source_type TEXT NOT NULL,           -- 'zabbix', 'generic_webhook', 'prometheus'
  name TEXT NOT NULL,                  -- 'Zabbix - Caída Enlace Troncal'
  match_severity TEXT,                 -- 'Disaster', 'High', 'critical'
  match_host_pattern TEXT,             -- Regex o wildcard para hostname de Zabbix
  template_id UUID REFERENCES message_templates(id) ON DELETE SET NULL,
  play_sound BOOLEAN NOT NULL DEFAULT true,
  toast_priority TEXT NOT NULL DEFAULT 'high', -- 'normal', 'high', 'urgent'
  active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- =============================================================================
-- BANDERAS DE CARACTERÍSTICAS GOBERNADAS DESDE LA GUI WEB (Cero .env)
-- =============================================================================
CREATE TABLE system_features (
  code TEXT PRIMARY KEY,               -- 'native_tickets', 'zabbix_inbound', 'glpi_sync'
  name TEXT NOT NULL,
  description TEXT,
  is_enabled BOOLEAN NOT NULL DEFAULT false,
  config_payload JSONB NOT NULL DEFAULT '{}'::jsonb,
  updated_by UUID REFERENCES users(id),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TYPE itil_impact AS ENUM ('low', 'medium', 'high');
CREATE TYPE itil_urgency AS ENUM ('low', 'medium', 'high', 'critical');
CREATE TYPE itil_priority AS ENUM ('p1_critical', 'p2_high', 'p3_medium', 'p4_low');
CREATE TYPE ticket_status AS ENUM ('new', 'assigned', 'in_progress', 'pending_vendor', 'resolved', 'closed', 'cancelled');
CREATE TYPE ticket_type AS ENUM ('incident', 'service_request'); -- Distinción ITIL entre Incidente y Requerimiento
-- entry_scope se define acá (adelantado desde la sección BITÁCORA más abajo,
-- su lugar temático natural) porque tickets.scope ya lo necesita en esta
-- misma tabla — un CREATE TABLE no puede usar un tipo que todavía no existe.
-- Se reutiliza tal cual en entries/system_events/scheduled_alerts más abajo.
CREATE TYPE entry_scope AS ENUM ('soc','noc','general');

-- Investigación de buenas prácticas ITIL (spec/10-armonizacion.md punto 3), aplicadas
-- de forma acotada al dominio real (carrier/contrata es el cuello de botella típico
-- del NOC, no un caso de borde):
--   - SLA con pausa: al pasar a 'pending_vendor', el backend fija `sla_on_hold_since`;
--     al salir de ese estado, acumula el tiempo transcurrido en `sla_paused_seconds` y
--     limpia `sla_on_hold_since`. El vencimiento real de SLA = due_at + paused_seconds
--     acumulado — la espera de un tercero no debe contar como incumplimiento del equipo.
--   - Reapertura con ventana: si llega una nueva entrada de bitácora o comentario de
--     cliente sobre un ticket 'resolved' dentro de una ventana corta (ver
--     `app_config`, valor por definir en la Fase 10 del roadmap — legacy no tenía este concepto,
--     es una mejora nueva), se reabre (`reopened_count++`, vuelve a `in_progress`)
--     en vez de forzar un ticket duplicado.
--   - Deliberadamente NO se incorpora ahora: Problem Management (agrupar incidentes
--     recurrentes bajo un registro de causa raíz) ni encuesta CSAT post-cierre —
--     quedan como candidatos de Backlog Post-Corte (ver `08-fase6-modulos-diferidos.md`), no hay
--     evidencia de que el equipo chico los necesite para el corte inicial.
CREATE TABLE tickets (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  ticket_number TEXT NOT NULL UNIQUE, -- Ej: 'TKT-2026-00042'
  ticket_type ticket_type NOT NULL DEFAULT 'incident', -- Incidente (SLA rápido) vs Requerimiento (Planificado)
  scope entry_scope NOT NULL DEFAULT 'general',        -- 'soc', 'noc', 'general'
  client_id UUID NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
  asset_id UUID,                      -- Se vincula a assets(id) más abajo (ALTER TABLE, la tabla se crea después)
  service_id UUID REFERENCES services(id) ON DELETE SET NULL,
  assigned_team_id UUID,              -- Área resolutora (reutiliza teams única) — se vincula a teams(id) más abajo
  assigned_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  assigned_contact_id UUID,           -- Se vincula a contacts(id) más abajo
  status ticket_status NOT NULL DEFAULT 'new',
  impact itil_impact NOT NULL DEFAULT 'medium',
  urgency itil_urgency NOT NULL DEFAULT 'medium',
  priority itil_priority NOT NULL DEFAULT 'p3_medium',
  title TEXT NOT NULL,
  description TEXT NOT NULL,
  sla_response_due_at TIMESTAMPTZ,
  sla_resolution_due_at TIMESTAMPTZ,
  sla_on_hold_since TIMESTAMPTZ,        -- No nulo mientras status='pending_vendor': pausa el reloj de SLA (espera de contrata/carrier no es responsabilidad del equipo)
  sla_paused_seconds INT NOT NULL DEFAULT 0, -- Acumulado de todas las pausas anteriores, se suma al calcular vencimiento real
  first_responded_at TIMESTAMPTZ,
  resolved_at TIMESTAMPTZ,
  closed_at TIMESTAMPTZ,
  reopened_count INT NOT NULL DEFAULT 0,  -- Buenas prácticas ITIL: reabrir dentro de la ventana en vez de duplicar el ticket
  reopened_at TIMESTAMPTZ,
  public_tracking_token TEXT UNIQUE,                 -- Token seguro para vista de solo lectura del cliente
  public_tracking_enabled BOOLEAN NOT NULL DEFAULT true,
  public_tracking_pin TEXT,                          -- PIN opcional de 6 dígitos para protección reforzada
  created_by UUID REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_tickets_status ON tickets(status) WHERE status NOT IN ('closed', 'cancelled');
CREATE INDEX idx_tickets_type_status ON tickets(ticket_type, status);
CREATE INDEX idx_tickets_team ON tickets(assigned_team_id);
CREATE INDEX idx_tickets_client ON tickets(client_id);
CREATE INDEX idx_tickets_public_token ON tickets(public_tracking_token) WHERE public_tracking_enabled;

-- Comentarios e historial de seguimiento del ticket (con separación público vs interno)
CREATE TABLE ticket_comments (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  ticket_id UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  user_id UUID REFERENCES users(id),
  author_name TEXT NOT NULL,
  content TEXT NOT NULL,
  is_public BOOLEAN NOT NULL DEFAULT false,          -- true: visible para el cliente externo con token; false: nota interna
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_ticket_comments_ticket ON ticket_comments(ticket_id, created_at ASC);

-- -----------------------------------------------------------------------------
-- Tareas del ticket con registro de tiempo trabajado (equivalente a "Tareas"/
-- ITILTask de GLPI: content + actiontime, ver historial de conversación).
-- Deliberadamente SEPARADA de `ticket_comments`: un comentario es comunicación
-- ("le avisé al cliente"), una tarea es trabajo real medido en tiempo ("probé
-- OTDR en terreno, 45 min") — GLPI ya modela esto como dos entidades distintas
-- (ITILFollowup vs ITILTask) y no hay razón para conflacionarlas acá.
-- Ni el legacy ni una versión anterior de esta spec tenían nada de esto — el
-- enriquecimiento GLPI (`GET /api/glpi/tickets/:id/enrichment`) solo trae
-- título/cliente/técnico/estado, nunca tareas ni tiempo invertido.
-- -----------------------------------------------------------------------------
CREATE TABLE ticket_tasks (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  ticket_id UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users(id), -- Quién ejecutó el trabajo (a diferencia de ticket_comments.user_id, nunca nulo: una tarea sin autor no tiene sentido)
  content TEXT NOT NULL,                      -- Markdown: qué se hizo (ver convención global de Markdown en 04-contratos-api.md)
  time_spent_seconds INT NOT NULL CHECK (time_spent_seconds > 0), -- Tiempo real invertido, no la ventana de SLA (esa ya vive en tickets.sla_*)
  is_public BOOLEAN NOT NULL DEFAULT false,   -- Mismo criterio que ticket_comments: el detalle de trabajo interno no se expone en /p/tickets/:token por defecto
  performed_at TIMESTAMPTZ NOT NULL DEFAULT now(), -- Cuándo se hizo el trabajo (puede cargarse retroactivo, distinto de created_at)
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_ticket_tasks_ticket ON ticket_tasks(ticket_id, performed_at ASC);
CREATE INDEX idx_ticket_tasks_user ON ticket_tasks(user_id, performed_at DESC); -- Soporta "cuánto tiempo registró cada analista" para métricas/carga de trabajo (Backlog Post-Corte)

CREATE TYPE asset_type AS ENUM ('circuit','link','site','device');

CREATE TABLE assets (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  type asset_type NOT NULL,
  name TEXT NOT NULL,
  code TEXT NOT NULL UNIQUE,
  ip_address INET,                                      -- spec/10-armonizacion.md: "tener la IP, el nombre y el responsable" — INET nativo de Postgres (valida formato, soporta IPv4/IPv6, indexable)
  metadata JSONB NOT NULL DEFAULT '{}'::jsonb,           -- Catch-all extensible (serie, modelo, vendor, firmware...) — no se enumeran columnas rígidas para un inventario que todavía no se terminó de levantar; si un campo se vuelve de consulta/filtro frecuente, se promueve a columna propia después
  address TEXT,                                         -- Dirección física puntual del activo — opcional: si es NULL, la UI puede caer al `address`/lat/lng del `territorial_unit_id` (el sitio general) en vez de repetir el dato
  latitude NUMERIC(9,6),
  longitude NUMERIC(9,6),
  territorial_unit_id UUID NOT NULL REFERENCES territorial_units(id),
  client_id UUID REFERENCES organizations(id),          -- Cliente dueño del circuito
  contractor_id UUID REFERENCES organizations(id),      -- Empresa contratista responsable
  log_source_id UUID REFERENCES catalog_log_sources(id),-- Tecnología o fuente de logs
  parent_asset_id UUID REFERENCES assets(id),
  active BOOLEAN NOT NULL DEFAULT true,
  CONSTRAINT chk_assets_lat CHECK (latitude IS NULL OR latitude BETWEEN -90 AND 90),
  CONSTRAINT chk_assets_lng CHECK (longitude IS NULL OR longitude BETWEEN -180 AND 180)
);
CREATE INDEX idx_assets_territorial_unit ON assets(territorial_unit_id);
CREATE INDEX idx_assets_contractor ON assets(contractor_id) WHERE contractor_id IS NOT NULL;
CREATE INDEX idx_assets_log_source ON assets(log_source_id) WHERE log_source_id IS NOT NULL;
CREATE UNIQUE INDEX uq_assets_ip_address ON assets(ip_address) WHERE ip_address IS NOT NULL;

-- Nota de alcance (spec/10-armonizacion.md, pedido de "preparar esto para
-- usar OpenMaps/OpenStreetMap a futuro más fácilmente"): se guardan
-- coordenadas como NUMERIC simple, NO como tipo `geography`/`geometry` de
-- PostGIS. Alcanza y sobra para pintar pines en un mapa (Leaflet/OSM solo
-- pide {lat, lng} numéricos) sin sumar una extensión nueva de Postgres que
-- hoy nadie necesita (el DDL solo usa `pgcrypto` y `ltree`, ver cabecera de
-- este archivo) — si en algún momento se necesitan consultas espaciales
-- reales ("activos a 5 km de este punto"), ESE es el momento de evaluar
-- PostGIS, no antes (YAGNI, ver `06-frontend-arquitectura-y-ui.md` sección 7.3).

-- -----------------------------------------------------------------------------
-- Cobertura NO uniforme dentro de una misma localidad (spec/10-armonizacion.md
-- punto 1: "6 routers son de Calama pero no existe un técnico que vea los 6,
-- están repartidos entre 3 personas"). NO hace falta una tabla nueva: el
-- mecanismo ya existe en `escalation_policies` (definida más abajo en este
-- mismo archivo) al permitir el scope por `asset_id` además de por
-- `territorial_unit_id` — la
-- regla de precedencia (asset > territorial) se define y documenta en
-- `01-arquitectura.md` sección 4 punto 5 y en `04-contratos-api.md`
-- (`GET /api/escalation/resolve`), no en el DDL.
-- -----------------------------------------------------------------------------

-- Directorio centralizado único (reemplaza DirectoryContact, Contact y ExternalPerson).
-- Una persona pertenece a una organización (sea cliente, contratista o interno).
CREATE TYPE contact_scope AS ENUM ('internal', 'external');
CREATE TYPE contact_source AS ENUM ('manual', 'user_sync', 'csv_import');

CREATE TABLE contacts (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  position TEXT,
  specialty TEXT, -- Especialidad técnica: 'Fibra Óptica', 'Radioenlace', 'Clima', 'Energía', 'Supervisor'
  scope contact_scope NOT NULL DEFAULT 'external',
  source contact_source NOT NULL DEFAULT 'manual',
  is_favorite BOOLEAN NOT NULL DEFAULT false,
  email_encrypted TEXT,
  email_hash TEXT,
  phone_encrypted TEXT,
  phone_hash TEXT,
  notes TEXT,
  active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_contacts_org ON contacts(organization_id);
CREATE INDEX idx_contacts_specialty ON contacts(specialty) WHERE specialty IS NOT NULL;
CREATE INDEX idx_contacts_favorites ON contacts(is_favorite) WHERE is_favorite AND active;
CREATE INDEX idx_contacts_email_hash ON contacts(email_hash);
CREATE INDEX idx_contacts_phone_hash ON contacts(phone_hash);

-- Canales de contacto explícitos (llamada/WhatsApp/SMS/correo/otro), varios por
-- persona, con uno marcado preferido. Reemplaza el supuesto implícito de "todo
-- es email" del modelo legacy (EscalationRule.recipientsTo/CC). El valor va
-- cifrado igual que email/phone en contacts si es un teléfono/correo real.
CREATE TYPE contact_channel_type AS ENUM ('call','whatsapp','sms','email','other');

CREATE TABLE contact_channels (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  contact_id UUID REFERENCES contacts(id) ON DELETE CASCADE,
  user_id UUID REFERENCES users(id) ON DELETE CASCADE,
  channel_type contact_channel_type NOT NULL,
  value_encrypted TEXT NOT NULL,     -- número o correo cifrado (AES-256-GCM, mismo patrón que contacts)
  label TEXT,                        -- ej. "WhatsApp Cuadrilla Calama", "Celular de Guardia 24/7"
  preferred BOOLEAN NOT NULL DEFAULT false,
  active BOOLEAN NOT NULL DEFAULT true,
  CONSTRAINT chk_contact_channel_owner CHECK (
    (contact_id IS NOT NULL)::int + (user_id IS NOT NULL)::int = 1
  )
);
CREATE INDEX idx_contact_channels_contact ON contact_channels(contact_id) WHERE active;
CREATE INDEX idx_contact_channels_user ON contact_channels(user_id) WHERE active;
-- A lo sumo un canal preferido activo por dueño:
CREATE UNIQUE INDEX uq_contact_channels_preferred_contact ON contact_channels(contact_id) WHERE preferred AND active AND contact_id IS NOT NULL;
CREATE UNIQUE INDEX uq_contact_channels_preferred_user ON contact_channels(user_id) WHERE preferred AND active AND user_id IS NOT NULL;

-- ===== NÚCLEO NOC/SOC: TEAMS Y ESCALACIÓN =====

-- Capa organizacional sobre teams (empresa -> grupo de equipos -> equipos -> contactos).
-- No participa en la resolución de escalation_steps (que sigue apuntando a teams
-- concretos) -- es taxonomía/filtrado, para no duplicar el motor de resolución.
CREATE TABLE team_groups (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,
  slug TEXT NOT NULL UNIQUE,
  client_id UUID REFERENCES organizations(id), -- 'clients' es una VIEW: no se puede hacer FK a una vista
  active BOOLEAN NOT NULL DEFAULT true
);

-- audience distingue las dos aristas de la escalación: 'internal' (N2 / otra
-- area de la empresa) vs 'client' (contacto del lado del cliente) -- se expone
-- directo en /resolve y /notify para que alguien nuevo no tenga que adivinar.
CREATE TYPE team_audience AS ENUM ('internal','client');

CREATE TABLE teams (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  organization_id UUID REFERENCES organizations(id), -- Contrata o empresa a la que pertenece la cuadrilla/equipo
  team_group_id UUID REFERENCES team_groups(id),
  name TEXT NOT NULL,
  slug TEXT NOT NULL UNIQUE,
  kind TEXT NOT NULL DEFAULT 'escalation',  -- escalation | oncall | raci | contractor_field | noc_internal
  audience team_audience NOT NULL DEFAULT 'internal',
  active BOOLEAN NOT NULL DEFAULT true
);
CREATE INDEX idx_teams_org ON teams(organization_id);
CREATE INDEX idx_teams_team_group ON teams(team_group_id);
CREATE INDEX idx_teams_audience ON teams(audience) WHERE active;

-- Vínculo diferido de tickets: assets/teams/contacts se definen recién acá,
-- así que las FK de tickets.asset_id/assigned_team_id/assigned_contact_id se
-- agregan por ALTER (mismo patrón ya usado abajo para work_shifts↔checklist_templates
-- y escalation_action_logs↔entries) en vez de moverlas en el archivo — tickets
-- queda junto al resto del bloque ITIL para lectura, sin importar el orden real
-- de ejecución de este script.
ALTER TABLE tickets
  ADD CONSTRAINT fk_tickets_asset FOREIGN KEY (asset_id) REFERENCES assets(id) ON DELETE SET NULL,
  ADD CONSTRAINT fk_tickets_assigned_team FOREIGN KEY (assigned_team_id) REFERENCES teams(id) ON DELETE RESTRICT,
  ADD CONSTRAINT fk_tickets_assigned_contact FOREIGN KEY (assigned_contact_id) REFERENCES contacts(id) ON DELETE SET NULL;

CREATE TYPE recipient_type AS ENUM ('to','cc');
CREATE TYPE team_role AS ENUM ('primary','backup','lead');

CREATE TABLE team_members (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  team_id UUID NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
  user_id UUID REFERENCES users(id),
  contact_id UUID REFERENCES contacts(id),
  recipient_type recipient_type NOT NULL DEFAULT 'to',
  role_in_team team_role NOT NULL DEFAULT 'primary',
  priority INT NOT NULL DEFAULT 0,
  active BOOLEAN NOT NULL DEFAULT true,
  CONSTRAINT chk_team_member_exactly_one CHECK (
    (user_id IS NOT NULL)::int + (contact_id IS NOT NULL)::int = 1
  )
);
CREATE INDEX idx_team_members_team ON team_members(team_id) WHERE active;

CREATE TABLE team_coverage (
  team_id UUID NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
  territorial_unit_id UUID NOT NULL REFERENCES territorial_units(id) ON DELETE CASCADE,
  priority INT NOT NULL DEFAULT 0,
  PRIMARY KEY (team_id, territorial_unit_id)
);

CREATE TABLE escalation_policies (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  service_id UUID REFERENCES services(id),
  asset_id UUID REFERENCES assets(id),
  territorial_unit_id UUID REFERENCES territorial_units(id),
  active BOOLEAN NOT NULL DEFAULT true,
  CONSTRAINT chk_escalation_policy_one_scope CHECK (
    (service_id IS NOT NULL)::int + (asset_id IS NOT NULL)::int + (territorial_unit_id IS NOT NULL)::int = 1
  )
);
CREATE UNIQUE INDEX uq_escalation_policy_service ON escalation_policies(service_id) WHERE service_id IS NOT NULL;
CREATE UNIQUE INDEX uq_escalation_policy_asset ON escalation_policies(asset_id) WHERE asset_id IS NOT NULL;
CREATE UNIQUE INDEX uq_escalation_policy_territorial ON escalation_policies(territorial_unit_id) WHERE territorial_unit_id IS NOT NULL;

CREATE TYPE escalation_mode AS ENUM ('unique','pool','sequential');

CREATE TABLE escalation_steps (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  policy_id UUID NOT NULL REFERENCES escalation_policies(id) ON DELETE CASCADE,
  step_order INT NOT NULL,
  team_id UUID NOT NULL REFERENCES teams(id),
  mode escalation_mode NOT NULL DEFAULT 'unique',
  wait_before_escalate_minutes INT NOT NULL DEFAULT 0,
  UNIQUE(policy_id, step_order)
);

-- Trazabilidad inmutable de intentos de escalamiento: escudo del operador ante
-- incidentes donde la contrata o técnico no responde.
CREATE TYPE contact_attempt_result AS ENUM ('answered','no_answer','busy','unreachable','escalated_next_tier');

CREATE TABLE escalation_action_logs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  entry_id UUID,                                     -- Se vincula a entries(id) una vez creada la tabla
  policy_id UUID REFERENCES escalation_policies(id),
  step_order INT NOT NULL,
  contact_id UUID REFERENCES contacts(id),
  channel_type contact_channel_type NOT NULL,
  result contact_attempt_result NOT NULL,
  notes TEXT,                                        -- Comentarios del intento: "Sin tono, se escala a supervisor"
  operator_id UUID NOT NULL REFERENCES users(id),    -- Analista que ejecutó la acción
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()      -- Timestamp inmutable
);
CREATE INDEX idx_escalation_action_logs_created ON escalation_action_logs(created_at DESC);

-- Toma la idea de fondo de ClientEscalationRule (legacy: ventana con
-- blocking/no-blocking, precedencia por tipo -- ver clientAlertController.js),
-- pero NO es el mismo mecanismo: ClientEscalationRule es pull (se consulta al
-- generar un reporte, el usuario "acusa recibo" en readBy) y no bloquea ningún
-- envío automático porque ese envío no existe en el legacy. maintenance_windows
-- es el gate real de PRE-envío para POST /api/escalation/notify, que sí es
-- nuevo: si hay una ventana activa con suppress_notifications=true para el
-- scope del incidente, no se despacha; si es false, se anota en el cuerpo del
-- aviso. No incluye toda la UI de administración de ventanas recurrentes del
-- legacy (recurrencia semanal, feriados, canales) -- eso sigue diferido al Backlog Post-Corte.
CREATE TABLE maintenance_windows (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  service_id UUID REFERENCES services(id),
  asset_id UUID REFERENCES assets(id),
  territorial_unit_id UUID REFERENCES territorial_units(id),
  title TEXT NOT NULL,
  notes TEXT,
  starts_at TIMESTAMPTZ NOT NULL,
  ends_at TIMESTAMPTZ NOT NULL,
  suppress_notifications BOOLEAN NOT NULL DEFAULT false,
  priority INT NOT NULL DEFAULT 100, -- Desempate si dos ventanas activas aplican al mismo scope (idea del legacy ClientEscalationRule.priority, ver 08-fase6-modulos-diferidos.md); columna barata hoy para no migrar en caliente cuando llegue la recurrencia del Backlog Post-Corte
  created_by UUID NOT NULL REFERENCES users(id),
  active BOOLEAN NOT NULL DEFAULT true,
  CONSTRAINT chk_maintenance_window_one_scope CHECK (
    (service_id IS NOT NULL)::int + (asset_id IS NOT NULL)::int + (territorial_unit_id IS NOT NULL)::int = 1
  ),
  CONSTRAINT chk_maintenance_window_dates CHECK (ends_at > starts_at)
);
CREATE INDEX idx_maintenance_windows_service ON maintenance_windows(service_id, starts_at, ends_at) WHERE active;
CREATE INDEX idx_maintenance_windows_asset ON maintenance_windows(asset_id, starts_at, ends_at) WHERE active;
CREATE INDEX idx_maintenance_windows_territorial ON maintenance_windows(territorial_unit_id, starts_at, ends_at) WHERE active;

-- raci_assignments: dato desde la Fase 7 del roadmap (Motor de Escalación), sin UI de edición propia hasta el Backlog Post-Corte
CREATE TYPE raci_role AS ENUM ('responsible','accountable','consulted','informed');

CREATE TABLE raci_assignments (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  client_id UUID REFERENCES organizations(id), -- 'clients' es una VIEW: no se puede hacer FK a una vista
  service_id UUID REFERENCES services(id),
  asset_id UUID REFERENCES assets(id),
  topic TEXT NOT NULL,
  role raci_role NOT NULL,
  team_id UUID NOT NULL REFERENCES teams(id),
  active BOOLEAN NOT NULL DEFAULT true
);

-- ===== TURNOS UNIFICADOS =====
CREATE TABLE rotation_cycles (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  team_id UUID NOT NULL REFERENCES teams(id),
  start_day_of_week INT NOT NULL,
  start_time_utc TIME NOT NULL,
  duration_days INT NOT NULL DEFAULT 7,
  timezone TEXT NOT NULL DEFAULT 'America/Santiago',
  active BOOLEAN NOT NULL DEFAULT true
);

CREATE TABLE rotation_slots (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  cycle_id UUID NOT NULL REFERENCES rotation_cycles(id) ON DELETE CASCADE,
  team_member_id UUID NOT NULL REFERENCES team_members(id),
  week_start_date DATE NOT NULL,
  week_end_date DATE NOT NULL,
  is_paused BOOLEAN NOT NULL DEFAULT false,
  paused_reason TEXT
);
CREATE INDEX idx_rotation_slots_window ON rotation_slots(week_start_date, week_end_date);

CREATE TABLE rotation_overrides (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  cycle_id UUID NOT NULL REFERENCES rotation_cycles(id),
  original_team_member_id UUID REFERENCES team_members(id),
  replacement_team_member_id UUID NOT NULL REFERENCES team_members(id),
  start_date TIMESTAMPTZ NOT NULL,
  end_date TIMESTAMPTZ NOT NULL,
  reason TEXT NOT NULL,
  created_by UUID NOT NULL REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_rotation_overrides_window ON rotation_overrides(start_date, end_date);

CREATE TABLE work_shifts (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  rotation_cycle_id UUID REFERENCES rotation_cycles(id),
  name TEXT NOT NULL,
  start_time TIME NOT NULL,
  end_time TIME NOT NULL,
  timezone TEXT NOT NULL DEFAULT 'America/Santiago',
  shift_type TEXT NOT NULL DEFAULT 'regular',
  checklist_template_start_id UUID,
  checklist_template_end_id UUID,
  email_recipients TEXT[] NOT NULL DEFAULT '{}',
  active BOOLEAN NOT NULL DEFAULT true
);

-- ===== CHECKLISTS =====
CREATE TABLE checklist_templates (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,
  is_active BOOLEAN NOT NULL DEFAULT true,
  alert_nok_enabled BOOLEAN NOT NULL DEFAULT false,
  alert_nok_role_target TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE work_shifts
  ADD CONSTRAINT fk_work_shifts_checklist_start FOREIGN KEY (checklist_template_start_id) REFERENCES checklist_templates(id),
  ADD CONSTRAINT fk_work_shifts_checklist_end FOREIGN KEY (checklist_template_end_id) REFERENCES checklist_templates(id);

CREATE TABLE checklist_items (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  template_id UUID NOT NULL REFERENCES checklist_templates(id) ON DELETE CASCADE,
  parent_item_id UUID REFERENCES checklist_items(id),
  title TEXT NOT NULL,
  item_order INT NOT NULL DEFAULT 0
);

CREATE TYPE checklist_check_type AS ENUM ('inicio','cierre');
CREATE TYPE checklist_status AS ENUM ('verde','rojo');

CREATE TABLE shift_checks (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  checklist_template_id UUID NOT NULL REFERENCES checklist_templates(id),
  user_id UUID NOT NULL REFERENCES users(id),
  work_shift_id UUID NOT NULL REFERENCES work_shifts(id),
  check_type checklist_check_type NOT NULL,
  check_date TIMESTAMPTZ NOT NULL DEFAULT now(),
  has_red_services BOOLEAN NOT NULL DEFAULT false
);
CREATE INDEX idx_shift_checks_shift_date ON shift_checks(work_shift_id, check_date DESC);

-- Mejoras sobre el legacy investigadas en frontend/checklist.component.ts y
-- backend/utils/shift-report.js (spec: "mejoremos los checklist de inicio y
-- fin de turno"), no inventadas desde cero:
--   - `checklist_item_id`: el legacy solo guardaba `serviceTitle` como texto
--     suelto, sin FK a la plantilla — imposible cruzar "cuántas veces este
--     ítem exacto ha estado en rojo este mes" de forma confiable (solo por
--     coincidencia de texto). Se agrega la referencia real.
--   - `is_computed`: el legacy calcula en el frontend (`getAggregateStatus`,
--     regla "peor estado gana": si algún hijo es rojo, el padre es rojo; si
--     falta algún hijo, el padre queda pendiente) el estado de los ítems con
--     sub-items y limpia su observación — pero nunca persiste CUÁL estado fue
--     calculado vs. cuál fue tipeado a mano por el analista. Se guarda para
--     que el historial y el PDF puedan distinguirlos igual que la UI en vivo.
--   - `correlated_from_service_id`: el legacy correlaciona (`correlateBackendServices`,
--     por coincidencia de palabras clave) un ítem rojo sin observación con la
--     observación de otro ítem rojo del mismo check, pero SOLO al renderizar
--     el reporte de turno por correo — nunca se guarda, así que la bitácora y
--     el historial en pantalla no se benefician, solo el correo. Se persiste
--     al enviar el check para que toda vista (detalle, historial, PDF, correo)
--     lo muestre igual. No reemplaza la observación propia del ítem líder
--     (ver CHECK abajo) — es una sugerencia/vínculo adicional, no un atajo
--     para saltarse la explicación en items hoja.
CREATE TABLE shift_check_services (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  shift_check_id UUID NOT NULL REFERENCES shift_checks(id) ON DELETE CASCADE,
  checklist_item_id UUID REFERENCES checklist_items(id) ON DELETE SET NULL,
  service_title TEXT NOT NULL,
  status checklist_status NOT NULL,
  is_computed BOOLEAN NOT NULL DEFAULT false, -- true = estado derivado de sub-items (regla "peor estado gana"), no tipeado por el analista
  observation TEXT,
  correlated_from_service_id UUID REFERENCES shift_check_services(id),
  CONSTRAINT chk_red_requires_observation CHECK (is_computed OR status <> 'rojo' OR observation IS NOT NULL)
);
CREATE INDEX idx_shift_check_services_item ON shift_check_services(checklist_item_id) WHERE checklist_item_id IS NOT NULL;

-- ===== BITÁCORA =====
CREATE TYPE entry_type AS ENUM ('operativa','incidente','ofensa','checklist');
-- entry_scope: definido más arriba, antes de `tickets` (primer tipo que lo necesita).

CREATE TABLE entries (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id),
  entry_type entry_type NOT NULL,
  scope entry_scope NOT NULL DEFAULT 'general', -- Distinción de ámbito operativa: SOC, NOC o General
  content TEXT NOT NULL,
  tags TEXT[] NOT NULL DEFAULT '{}',
  service_id UUID REFERENCES services(id),
  asset_id UUID REFERENCES assets(id),
  work_shift_id UUID REFERENCES work_shifts(id),
  glpi_ticket_id TEXT,
  glpi_linked_at TIMESTAMPTZ,
  ticket_id UUID REFERENCES tickets(id) ON DELETE SET NULL, -- Enlace opcional a Ticketera Nativa ITIL
  image_url TEXT,                     -- Máximo 1 imagen por entrada (optimizada en WebP)
  image_hash TEXT,                    -- SHA-256 de la imagen para integridad
  image_size_bytes INT,               -- Tamaño optimizado (máx 2MB)
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_entries_created ON entries(created_at DESC);
CREATE INDEX idx_entries_scope ON entries(scope, created_at DESC);
CREATE INDEX idx_entries_tags ON entries USING GIN(tags);
CREATE INDEX idx_entries_fulltext ON entries USING GIN(to_tsvector('spanish', content));
CREATE INDEX idx_entries_glpi ON entries(glpi_ticket_id) WHERE glpi_ticket_id IS NOT NULL;
CREATE INDEX idx_entries_ticket ON entries(ticket_id) WHERE ticket_id IS NOT NULL;
CREATE INDEX idx_entries_has_image ON entries(created_at) WHERE image_url IS NOT NULL;

-- Enlazar auditoría de escalamiento con la entrada de bitácora
ALTER TABLE escalation_action_logs
  ADD CONSTRAINT fk_escalation_action_logs_entry FOREIGN KEY (entry_id) REFERENCES entries(id) ON DELETE SET NULL;

-- Comentarios cronológicos dentro de una entrada de bitácora (seguimiento de incidentes)
CREATE TABLE entry_comments (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  entry_id UUID NOT NULL REFERENCES entries(id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users(id),
  comment TEXT NOT NULL,
  is_system_generated BOOLEAN NOT NULL DEFAULT false, -- true si se generó por salto de escalación automática
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_entry_comments_entry ON entry_comments(entry_id, created_at ASC);

-- -----------------------------------------------------------------------------
-- Adjuntos y evidencias de bitácora almacenados en BD para replicación continua HA
-- -----------------------------------------------------------------------------
CREATE TABLE entry_attachments (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  -- Nullable desde la Fase 9 (migración 000005): la imagen simple de una
  -- entrada se sube antes de que la entrada exista (POST
  -- /api/entries/upload-image) y queda "huérfana" hasta que POST
  -- /api/entries la reclama.
  entry_id UUID REFERENCES entries(id) ON DELETE CASCADE,
  file_name TEXT NOT NULL,
  mime_type TEXT NOT NULL,
  size_bytes INT NOT NULL,
  file_data BYTEA NOT NULL,
  hash_sha256 TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT chk_attachment_size CHECK (size_bytes <= 5242880) -- Máx 5 MB por archivo
);
CREATE INDEX idx_entry_attachments_entry ON entry_attachments(entry_id);

-- -----------------------------------------------------------------------------
-- Registro ordenado de eventos del sistema (Buffer SSE con soporte Last-Event-ID)
-- -----------------------------------------------------------------------------
CREATE TABLE system_events (
  id BIGSERIAL PRIMARY KEY,
  event_type TEXT NOT NULL,                             -- 'entry_created', 'escalation_action', etc.
  scope entry_scope NOT NULL DEFAULT 'general',
  payload JSONB NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_system_events_created ON system_events(created_at DESC);


-- ===== GESTIÓN DE DOTACIÓN Y TELETRABAJO (NOC/SOC) =====
-- Resuelve la matriz semanal Lun-Vie de personal y ausencias
CREATE TYPE telework_condition AS ENUM (
  'telework',
  'office',
  'guardia',
  'vacation',
  'medical_leave',
  'medical_appointment',
  'training'
);

CREATE TABLE work_shift_assignments (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  assigned_date DATE NOT NULL,
  condition telework_condition NOT NULL DEFAULT 'office',
  notes TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE(user_id, assigned_date)
);
CREATE INDEX idx_work_shift_assignments_date ON work_shift_assignments(assigned_date);

-- Enlaces públicos de solo lectura con token criptográfico (Pantalla/TV de sala NOC sin login)
CREATE TABLE public_share_links (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  slug TEXT NOT NULL,                           -- ej. 'telework'
  token_hash TEXT NOT NULL UNIQUE,              -- SHA-256 del token para consulta segura
  is_active BOOLEAN NOT NULL DEFAULT true,
  created_by UUID NOT NULL REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_accessed_at TIMESTAMPTZ,
  -- 000059 (10h): nombre y alcance: las áreas (guardias, Ticketera) o el
  -- cliente (estado). Slugs: telework, guards, tickets, map, client.
  name TEXT NOT NULL DEFAULT '',
  area_ids UUID[] NOT NULL DEFAULT '{}',
  organization_id UUID REFERENCES organizations(id) ON DELETE CASCADE,
  CONSTRAINT chk_public_share_links_slug CHECK (slug IN ('telework', 'guards', 'tickets', 'map', 'client')),
  CONSTRAINT chk_public_share_links_client CHECK ((slug = 'client') = (organization_id IS NOT NULL))
);
CREATE INDEX idx_public_share_links_lookup ON public_share_links(token_hash) WHERE is_active;

-- spec/10-armonizacion.md (barrido de gaps): resumen periódico por correo de
-- la matriz de dotación/teletrabajo (`ShiftNotificationSchedule` legacy, ej.
-- "Reporte de Guardia" semanal a RRHH) — distinto de `scheduled_alerts`
-- (alertas EN PANTALLA con sonido, ya núcleo): esto es un envío de correo
-- periódico con lista de destinatarios/CC propia, no una alerta visual.
-- Dotación ya es núcleo (revertida desde el Backlog Post-Corte, ver `02-alcance-y-roadmap.md`),
-- así que este acompañante natural entra con ella.
CREATE TYPE notification_schedule_frequency AS ENUM ('weekly', 'monthly');

CREATE TABLE work_shift_notification_schedules (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,                    -- Ej: 'Reporte de Guardia RRHH'
  enabled BOOLEAN NOT NULL DEFAULT true,
  frequency notification_schedule_frequency NOT NULL DEFAULT 'weekly',
  day_of_week INT NOT NULL DEFAULT 1 CHECK (day_of_week BETWEEN 0 AND 6), -- 0=domingo
  send_time TIME NOT NULL DEFAULT '09:00',
  timezone TEXT NOT NULL DEFAULT 'America/Santiago',
  role_filter TEXT[] NOT NULL DEFAULT '{}', -- Vacío = todos; ej. '{N1,N2}' para filtrar la matriz enviada
  recipients TEXT[] NOT NULL DEFAULT '{}',
  cc_recipients TEXT[] NOT NULL DEFAULT '{}',
  last_sent_at TIMESTAMPTZ,
  created_by UUID NOT NULL REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_work_shift_notification_schedules_enabled ON work_shift_notification_schedules(enabled, frequency, day_of_week);

-- ===== CIERRE FORMAL DE TURNO Y DESPACHO =====
CREATE TABLE shift_closures (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id),
  shift_start_at TIMESTAMPTZ NOT NULL,
  shift_end_at TIMESTAMPTZ NOT NULL,
  closure_check_id UUID NOT NULL REFERENCES shift_checks(id),
  total_entries INT NOT NULL DEFAULT 0,
  total_incidents INT NOT NULL DEFAULT 0,
  services_down TEXT[] NOT NULL DEFAULT '{}',
  observations TEXT,
  -- spec/10-armonizacion.md punto 4: en el legacy, "pendientes para el siguiente
  -- turno" es solo una convención de uso (docs/03_OPERACIONES.md paso 3.2) que el
  -- analista escribe, si se acuerda, en su Nota Personal — privada y desconectada
  -- del cierre formal, así que el turno entrante no la ve a menos que la busque.
  -- Se sube a campo de primera clase del cierre para que el analista entrante la
  -- vea siempre al hacer su checklist de inicio (ver 04-contratos-api.md).
  pending_for_next_shift TEXT,
  -- Buenas prácticas de shift-handover investigadas (spec: "mejoremos los
  -- checklist... algo en internet que pueda ayudar"): un handover confiable
  -- no es solo que el saliente entregue, es que el entrante confirme que lo
  -- vio ("incoming lead acknowledgment" en checklists de handover NOC de
  -- referencia) — mismo principio que ya usa `readBy[]`/`acknowledgementRequired`
  -- de `ClientEscalationRule.js` legacy para ventanas de mantenimiento
  -- (ver `08-fase6-modulos-diferidos.md`), aplicado acá al relevo de turno.
  acknowledged_by UUID REFERENCES users(id),
  acknowledged_at TIMESTAMPTZ,
  -- KPIs livianos de salida de turno (mismo checklist de referencia NOC:
  -- "outgoing shift KPIs" — total resuelto, incumplimientos de SLA). Versión
  -- mínima aquí; el desglose completo con tendencias es el dashboard
  -- `/metrics` del Backlog Post-Corte (ver `08-fase6-modulos-diferidos.md`), esto no lo
  -- reemplaza, solo evita que el cierre de turno quede ciego mientras tanto.
  tickets_resolved_count INT NOT NULL DEFAULT 0,
  sla_breaches_count INT NOT NULL DEFAULT 0,
  sent_via TEXT NOT NULL DEFAULT 'none',        -- 'email', 'glpi', 'api', 'webhook', 'none'
  integration_name TEXT,                        -- Qué integración concreta se usó si sent_via='api'/'webhook' (paridad con ShiftClosure.js legacy)
  sent_status TEXT NOT NULL DEFAULT 'pending',  -- 'pending', 'success', 'failed'
  sent_error TEXT,                              -- Motivo si sent_status='failed' (paridad con ShiftClosure.js legacy)
  sent_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_shift_closures_user ON shift_closures(user_id, shift_end_at DESC);

-- ===== AUDITORÍA (append-only) =====
-- spec/10-armonizacion.md ("en legacy tengo módulos para saber literalmente
-- todo lo que hace el usuario... revisa si eso está en el spec"): el legacy
-- (`backend/src/utils/audit.js`) tiene ~118 eventos distintos de dominio
-- (`dominio.accion`, ver catálogo completo corriendo
-- `grep -rhoE "event: '[a-zA-Z_.]+'" backend/src` sobre el repo legacy) y un
-- helper único con más contexto del que el núcleo actual capturaba —
-- columnas agregadas para no perderlo al portar:
--   - `request_id`: correlaciona un registro de auditoría con logs/trazas de
--     ese mismo request.
--   - `user_agent`, `device_fingerprint`: el legacy ya los capturaba en cada
--     evento (huella de dispositivo, no solo IP).
--   - `ip_changed`/`previous_ip`: el legacy detecta cuando la IP de una
--     sesión activa cambia a mitad de camino (posible secuestro de sesión o
--     simplemente el analista cambió de red) y lo audita como `warn` sin
--     bloquear — ver `auth.js` legacy. No estaba en el núcleo nuevo.
--   - `source`/`source_id`: distingue eventos del núcleo (`'core'`) de
--     eventos originados por un complemento/plugin (Backlog Post-Corte) — columna barata
--     hoy para no migrar en caliente cuando el sistema de complementos exista.
CREATE TABLE audit_log (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  "timestamp" TIMESTAMPTZ NOT NULL DEFAULT now(),
  event TEXT NOT NULL,
  level TEXT NOT NULL DEFAULT 'info',
  actor_user_id UUID REFERENCES users(id),
  actor_username TEXT,
  actor_role TEXT,
  request_id TEXT,
  request_ip TEXT,
  request_path TEXT,
  request_method TEXT,
  user_agent TEXT,
  device_fingerprint TEXT,
  ip_changed BOOLEAN NOT NULL DEFAULT false,
  previous_ip TEXT,
  success BOOLEAN NOT NULL,
  reason TEXT,
  source TEXT NOT NULL DEFAULT 'core',
  source_id TEXT,
  metadata JSONB
);
CREATE INDEX idx_audit_timestamp_event ON audit_log("timestamp" DESC, event);
CREATE INDEX idx_audit_actor ON audit_log(actor_user_id, "timestamp" DESC);
CREATE INDEX idx_audit_request_id ON audit_log(request_id) WHERE request_id IS NOT NULL;
-- Inmutabilidad: se aplica en el repositorio Go (sin método Update/Delete expuesto)
-- y se refuerza con un rol de DB de solo INSERT+SELECT sobre esta tabla.

-- ===== NOTAS OPERATIVAS (Paridad Legacy) =====
-- Nota global de difusión para toda la sala (broadcast)
CREATE TABLE admin_notes (
  id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
  content TEXT NOT NULL DEFAULT '',
  last_edited_by UUID REFERENCES users(id),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Libreta privada personal por usuario (1:1 con autosave cada 3s)
CREATE TABLE personal_notes (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
  content TEXT NOT NULL DEFAULT '',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_personal_notes_user ON personal_notes(user_id);

-- Generaliza el mismo patrón de autosave de personal_notes a cualquier
-- formulario largo (bitácora, ítem de checklist, nota de escalación) para que
-- un reinicio del contenedor `bitacora-app` o un despliegue no pierda trabajo
-- en curso. Ver 09-alta-disponibilidad-2-nodos.md sección 9.2.
-- `draft_key` es una clave libre generada por el cliente, NO una FK: el
-- recurso final (ej. la entrada de bitácora) puede no existir todavía en el
-- momento del autosave.
CREATE TABLE entry_drafts (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  form_type TEXT NOT NULL,          -- 'entry', 'checklist_item', 'escalation_note'
  draft_key TEXT NOT NULL,          -- ej. 'new' o el id del recurso en edición
  content JSONB NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at TIMESTAMPTZ NOT NULL DEFAULT (now() + INTERVAL '7 days'),
  UNIQUE(user_id, form_type, draft_key)
);
CREATE INDEX idx_entry_drafts_user_expires ON entry_drafts(user_id, expires_at);

-- ===== ALERTAS Y RECORDATORIOS PROGRAMADOS DE SALA =====
CREATE TYPE scheduled_alert_type AS ENUM ('one_time', 'recurring');
CREATE TYPE scheduled_alert_target AS ENUM ('all', 'role', 'user', 'shift');

CREATE TABLE scheduled_alerts (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  title TEXT NOT NULL,
  message TEXT NOT NULL,
  alert_type scheduled_alert_type NOT NULL DEFAULT 'one_time',
  cron_expression TEXT,                -- Ej. '0 */2 * * *' (cada 2 horas) o '0 7 * * *' (a las 7 AM)
  scheduled_at TIMESTAMPTZ,            -- Para alertas puntuales de una sola vez
  target_type scheduled_alert_target NOT NULL DEFAULT 'shift',
  target_role TEXT,                    -- Ej. 'N1', 'N2', o NULL para todos
  target_user_id UUID REFERENCES users(id) ON DELETE CASCADE,
  scope entry_scope NOT NULL DEFAULT 'general', -- 'soc', 'noc', 'general'
  severity TEXT NOT NULL DEFAULT 'warning',     -- 'info', 'warning', 'critical'
  sound_alert BOOLEAN NOT NULL DEFAULT true,   -- Notificación sonora en el navegador
  suggested_template_id UUID REFERENCES message_templates(id) ON DELETE SET NULL, -- Plantilla a precargar en bitácora
  active BOOLEAN NOT NULL DEFAULT true,
  created_by UUID NOT NULL REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_scheduled_alerts_active ON scheduled_alerts(active, scheduled_at);
CREATE INDEX idx_scheduled_alerts_target ON scheduled_alerts(target_type, target_role, target_user_id) WHERE active;

-- ===== CONFIG (singleton) =====
CREATE TABLE app_config (
  id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
  shift_check_cooldown_hours INT NOT NULL DEFAULT 4,
  alert_nok_enabled BOOLEAN NOT NULL DEFAULT true,
  alert_nok_role_target TEXT[] NOT NULL DEFAULT '{N2}',
  audit_ttl_days INT NOT NULL DEFAULT 395,
  backup_retention_days INT NOT NULL DEFAULT 30,
  soc_module_enabled BOOLEAN NOT NULL DEFAULT false,
  noc_module_enabled BOOLEAN NOT NULL DEFAULT false,
  -- Etiquetas de la jerarquía territorial, editables por el admin durante el
  -- setup NOC o después — así "region"/"zone" (los kind técnicos del ENUM
  -- territorial_kind) se muestran con el nombre real del país de la
  -- instalación, sin tocar código. Default razonable para Chile (mercado
  -- inicial del proyecto), reemplazable por cualquier país.
  territorial_kind_labels JSONB NOT NULL DEFAULT '{"country":"País","region":"Región","zone":"Zona","site":"Sitio"}'::jsonb,
  setup_completed_at TIMESTAMPTZ,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- Regla de negocio (aplicada en el servicio, no como CHECK de DB): al completar
-- el setup inicial, al menos uno de soc_module_enabled/noc_module_enabled debe
-- quedar en true. Ver spec/01-arquitectura.md sección 5 y spec/05-historias-usuario.md HU-0.

CREATE TABLE smtp_config (
  id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
  host TEXT NOT NULL,
  port INT NOT NULL,
  username TEXT,
  password_encrypted TEXT,
  from_address TEXT NOT NULL,
  require_tls BOOLEAN NOT NULL DEFAULT true
);

-- ===== BACKUPS (metadata; el archivo vive en disco comprimido con zstd nivel 19) =====
CREATE TYPE backup_kind AS ENUM ('full', 'delta');

CREATE TABLE backup_runs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  kind backup_kind NOT NULL DEFAULT 'full',
  window_from TIMESTAMPTZ,                           -- Inicio de ventana temporal (solo para delta)
  window_to TIMESTAMPTZ,                             -- Fin de ventana temporal (solo para delta)
  records_count INT NOT NULL DEFAULT 0,              -- Total de registros operacionales incluidos
  started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  finished_at TIMESTAMPTZ,
  status TEXT NOT NULL DEFAULT 'running',            -- 'running', 'success', 'failed'
  file_path TEXT,
  file_size_bytes BIGINT,
  checksum_sha256 TEXT,                              -- Integridad SHA-256 para validación antes de ingesta
  compression_algorithm TEXT NOT NULL DEFAULT 'zstd-19',
  encrypted BOOLEAN NOT NULL DEFAULT true,
  triggered_by UUID REFERENCES users(id),
  error_message TEXT
);
CREATE INDEX idx_backup_runs_kind_started ON backup_runs(kind, started_at DESC);


-- Fase 6 (migración 000003): búsqueda sin tildes del directorio.
CREATE EXTENSION IF NOT EXISTS unaccent;

-- Migración 000008: respaldos automáticos y purga (Fase 13, pantalla aprobada).
ALTER TABLE backup_runs
  ADD COLUMN trigger_source TEXT NOT NULL DEFAULT 'manual'
    CHECK (trigger_source IN ('manual', 'auto', 'upload', 'pre_restore'));

CREATE TABLE backup_config (
  id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
  enabled BOOLEAN NOT NULL DEFAULT false,
  interval_days INT NOT NULL DEFAULT 1 CHECK (interval_days BETWEEN 1 AND 365),
  run_at TIME NOT NULL DEFAULT '03:00',
  timezone TEXT NOT NULL DEFAULT 'America/Santiago',
  retention_days INT NOT NULL DEFAULT 30 CHECK (retention_days BETWEEN 1 AND 365),
  destination_type TEXT NOT NULL DEFAULT 'local' CHECK (destination_type IN ('local', 'smb', 'nfs')),
  destination_path TEXT,
  passphrase_encrypted TEXT,
  next_run_at TIMESTAMPTZ,
  last_run_at TIMESTAMPTZ,
  last_status TEXT NOT NULL DEFAULT 'idle' CHECK (last_status IN ('idle', 'running', 'success', 'failed')),
  last_message TEXT,
  updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Migración 000009: administración de checklist y usuarios (pantalla aprobada).
ALTER TABLE app_config RENAME COLUMN shift_check_cooldown_hours TO shift_check_cooldown_minutes;
ALTER TABLE app_config ALTER COLUMN shift_check_cooldown_minutes SET DEFAULT 60;
ALTER TABLE app_config ADD CONSTRAINT chk_shift_check_cooldown_minutes CHECK (shift_check_cooldown_minutes BETWEEN 0 AND 1440);
ALTER TABLE users ADD COLUMN last_login_at TIMESTAMPTZ;

-- Migración 000010: remitente con nombre y última prueba de envío (Administración → Correo).
ALTER TABLE smtp_config ADD COLUMN from_name TEXT;
ALTER TABLE smtp_config ADD COLUMN last_test_at TIMESTAMPTZ;
ALTER TABLE smtp_config ADD COLUMN last_test_ok BOOLEAN;
ALTER TABLE smtp_config ADD COLUMN last_test_error TEXT;

-- Migración 000011: complementos (Fase 13b) y recordatorios de turno.

-- ===== Complementos =====
CREATE TYPE complement_source AS ENUM ('zip_static', 'manual');
CREATE TYPE complement_status AS ENUM ('active', 'maintenance', 'disabled');

CREATE TABLE complements (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  slug TEXT NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,40}$'),
  name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  description TEXT,
  icon TEXT NOT NULL DEFAULT 'extension',
  source_type complement_source NOT NULL,
  status complement_status NOT NULL DEFAULT 'active',
  entry_path TEXT NOT NULL DEFAULT 'index.html',
  base_url TEXT,
  internal_base_url TEXT,
  health_path TEXT,
  api_version TEXT NOT NULL DEFAULT 'v1' CHECK (api_version IN ('v1')),
  scopes TEXT[] NOT NULL DEFAULT '{}',
  allowed_collections TEXT[] NOT NULL DEFAULT '{}',
  connect_hosts TEXT[] NOT NULL DEFAULT '{}',
  -- TEXT[] y no user_role[]: pgx no codifica arreglos de un enum sin registrarlo.
  visible_roles TEXT[] NOT NULL DEFAULT '{}' CHECK (visible_roles <@ ARRAY['admin','user','auditor','guest']::text[]),
  visible_permission_group_ids UUID[] NOT NULL DEFAULT '{}',
  token_hash TEXT,
  token_issued_at TIMESTAMPTZ,
  artifact_sha256 TEXT,
  artifact_bytes BIGINT,
  artifact_files INT,
  published_at TIMESTAMPTZ,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Archivos publicados en la base, no en disco: HA de 2 nodos y respaldos.
CREATE TABLE complement_files (
  complement_id UUID NOT NULL REFERENCES complements(id) ON DELETE CASCADE,
  path TEXT NOT NULL,
  content_type TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  content BYTEA NOT NULL,
  PRIMARY KEY (complement_id, path)
);

-- ZIP subido para revisar y previsualizar antes de publicar; vence a las 24 h.
CREATE TABLE complement_uploads (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  filename TEXT NOT NULL,
  analysis JSONB NOT NULL,
  content BYTEA NOT NULL,
  uploaded_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at TIMESTAMPTZ NOT NULL DEFAULT now() + interval '24 hours'
);
CREATE INDEX idx_complement_uploads_expires ON complement_uploads(expires_at);

-- browser-state (clave fija) y el storage de la Runtime API (varias claves).
CREATE TABLE complement_storage (
  complement_id UUID NOT NULL REFERENCES complements(id) ON DELETE CASCADE,
  key TEXT NOT NULL,
  value JSONB NOT NULL,
  updated_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  updated_via TEXT NOT NULL CHECK (updated_via IN ('browser', 'runtime_api')),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (complement_id, key)
);

-- Entradas creadas por un complemento. Al eliminarlo se conservan (decisión
-- del dueño 2026-09-30): el FK queda en NULL y el nombre copiado sigue
-- mostrando "creada por <nombre> (complemento eliminado)".
ALTER TABLE entries ADD COLUMN owner_complement_id UUID REFERENCES complements(id) ON DELETE SET NULL;
ALTER TABLE entries ADD COLUMN owner_complement_name TEXT;
CREATE INDEX idx_entries_owner_complement ON entries(owner_complement_id) WHERE owner_complement_id IS NOT NULL;


-- ===== Recordatorios de turno por correo =====
CREATE TABLE shift_reminders (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  label TEXT NOT NULL CHECK (length(label) BETWEEN 1 AND 150),
  reminder_text TEXT NOT NULL CHECK (length(reminder_text) BETWEEN 1 AND 5000),
  frequency_type TEXT NOT NULL DEFAULT 'hours' CHECK (frequency_type IN ('hours', 'fixed')),
  interval_hours INT NOT NULL DEFAULT 4 CHECK (interval_hours BETWEEN 1 AND 24),
  fixed_times TEXT[] NOT NULL DEFAULT '{}',
  target_shift_ids UUID[] NOT NULL DEFAULT '{}',
  enabled BOOLEAN NOT NULL DEFAULT true,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Un envío por recordatorio, turno y bloque u hora: el UNIQUE evita el doble
-- envío con 2 nodos (el que inserta primero es el que envía).
CREATE TABLE shift_reminder_sends (
  reminder_id UUID NOT NULL REFERENCES shift_reminders(id) ON DELETE CASCADE,
  work_shift_id UUID NOT NULL REFERENCES work_shifts(id) ON DELETE CASCADE,
  trigger_key TEXT NOT NULL,
  recipients_count INT NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'sent' CHECK (status IN ('sent', 'failed', 'no_recipients')),
  error TEXT,
  sent_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (reminder_id, work_shift_id, trigger_key)
);
CREATE INDEX idx_shift_reminder_sends_recent ON shift_reminder_sends(reminder_id, sent_at DESC);

-- 000012: varios resolutores por ticket.
CREATE TABLE ticket_resolvers (
  ticket_id UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  added_by UUID REFERENCES users(id) ON DELETE SET NULL,
  added_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (ticket_id, user_id)
);
CREATE INDEX idx_ticket_resolvers_user ON ticket_resolvers(user_id);

-- 000014: varias imágenes por comentario de ticket (comentario del dueño #14).
-- Se suben antes de publicar el comentario (comment_id NULL) y el comentario
-- las reclama; en Postgres como entry_attachments (sin archivos locales, HA).
CREATE TABLE ticket_images (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  ticket_id UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  comment_id UUID REFERENCES ticket_comments(id) ON DELETE CASCADE,
  file_name TEXT NOT NULL,
  mime_type TEXT NOT NULL,
  size_bytes INT NOT NULL,
  file_data BYTEA NOT NULL,
  hash_sha256 TEXT NOT NULL,
  uploaded_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT chk_ticket_image_size CHECK (size_bytes <= 5242880)
);
CREATE INDEX idx_ticket_images_ticket ON ticket_images(ticket_id, created_at DESC);
CREATE INDEX idx_ticket_images_comment ON ticket_images(comment_id);

-- 000015: configuración del "Reporte de Turno" por correo, como el legacy
-- (WorkShift.emailReportConfig): secciones incluidas y plantilla del asunto.
ALTER TABLE work_shifts
  ADD COLUMN email_include_checklist BOOLEAN NOT NULL DEFAULT true,
  ADD COLUMN email_include_entries BOOLEAN NOT NULL DEFAULT true,
  ADD COLUMN email_subject_template TEXT NOT NULL DEFAULT 'Reporte SOC [fecha] [turno]';

-- 000016: aviso de dotación con el correo del legacy (ShiftNotificationSchedule):
-- semana informada y formato ('calendar' = grilla Lun–Vie; 'list' = guardias).
ALTER TABLE work_shift_notification_schedules
  ADD COLUMN target_period TEXT NOT NULL DEFAULT 'current_week' CHECK (target_period IN ('current_week', 'next_week')),
  ADD COLUMN email_format TEXT NOT NULL DEFAULT 'calendar' CHECK (email_format IN ('calendar', 'list'));

-- 000017: eliminar una organización la archiva: tickets y contactos conservan
-- su nombre; servicios, equipos y activos se resuelven antes.
ALTER TABLE organizations ADD COLUMN archived_at TIMESTAMPTZ;

CREATE OR REPLACE VIEW clients AS
  SELECT o.id, o.name, o.code, o.active, o.created_at
  FROM organizations o JOIN organization_types t ON t.code = o.type
  WHERE t.is_client AND o.archived_at IS NULL;

-- 000018: rediseño de escalamiento (#17, canvas v26 aprobado 2026-10-05).

-- Recordatorio del cliente bajo el flujo de llamados ("Llamar 3 veces y 1
-- minuto por cada llamada"): catalogLogSources.escalationLegend del legacy.
ALTER TABLE escalation_policies ADD COLUMN reminder TEXT;

-- Pools: grupo con nombre de personas de una empresa o área (TI-Nexo,
-- Redes-Nexo, Ciber-Nexo; una empresa puede tener varios) que se agrega a
-- un nivel como un solo integrante y se llama en orden: si uno no contesta,
-- el siguiente.
CREATE TABLE escalation_pools (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  organization_id UUID REFERENCES organizations(id),
  name TEXT NOT NULL,
  active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_escalation_pools_name ON escalation_pools(COALESCE(organization_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(name));

CREATE TABLE escalation_pool_members (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  pool_id UUID NOT NULL REFERENCES escalation_pools(id) ON DELETE CASCADE,
  contact_id UUID REFERENCES contacts(id) ON DELETE CASCADE,
  user_id UUID REFERENCES users(id) ON DELETE CASCADE,
  position INT NOT NULL DEFAULT 0,
  CONSTRAINT chk_pool_member_exactly_one CHECK ((contact_id IS NOT NULL)::int + (user_id IS NOT NULL)::int = 1)
);
CREATE INDEX idx_escalation_pool_members_pool ON escalation_pool_members(pool_id, position);

-- Un integrante de nivel puede ser un pool.
ALTER TABLE team_members ADD COLUMN pool_id UUID REFERENCES escalation_pools(id) ON DELETE CASCADE;
ALTER TABLE team_members DROP CONSTRAINT chk_team_member_exactly_one;
ALTER TABLE team_members ADD CONSTRAINT chk_team_member_exactly_one CHECK (
  (user_id IS NOT NULL)::int + (contact_id IS NOT NULL)::int + (pool_id IS NOT NULL)::int = 1
);

-- Incidentes: cada escalamiento pertenece a un evento ("Virus en RRHH 15:02"
-- no es lo mismo que "Phishing 16:31") enlazado a un ticket GLPI o interno.
CREATE TABLE escalation_incidents (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  service_id UUID REFERENCES services(id) ON DELETE SET NULL,
  asset_id UUID REFERENCES assets(id) ON DELETE SET NULL,
  territorial_unit_id UUID REFERENCES territorial_units(id) ON DELETE SET NULL,
  title TEXT NOT NULL,
  glpi_ticket TEXT,
  ticket_id UUID REFERENCES tickets(id) ON DELETE SET NULL,
  opened_by UUID NOT NULL REFERENCES users(id),
  opened_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  closed_by UUID REFERENCES users(id),
  closed_at TIMESTAMPTZ
);
CREATE INDEX idx_escalation_incidents_service ON escalation_incidents(service_id, opened_at DESC);
CREATE INDEX idx_escalation_incidents_asset ON escalation_incidents(asset_id, opened_at DESC);
CREATE INDEX idx_escalation_incidents_unit ON escalation_incidents(territorial_unit_id, opened_at DESC);

ALTER TABLE escalation_action_logs ADD COLUMN incident_id UUID REFERENCES escalation_incidents(id);
CREATE INDEX idx_escalation_action_logs_incident ON escalation_action_logs(incident_id, created_at);

-- Comentarios del historial forense de cada incidente.
CREATE TABLE escalation_incident_notes (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  incident_id UUID NOT NULL REFERENCES escalation_incidents(id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users(id),
  note TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_escalation_incident_notes_incident ON escalation_incident_notes(incident_id, created_at);

-- 000019: Marca (comentario del dueño #8, canvas v19/v20 aprobado): cómo se
-- presenta la app y sus correos. Viene de appConfig del legacy (appTitle,
-- logoUrl, faviconUrl, titleFont, incidentEmailPaletteKey, loginTheme).
-- Los archivos van en Postgres, como las imágenes de la bitácora (sin disco
-- local: respaldos y HA los llevan solos).
CREATE TABLE app_branding (
  id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
  app_title TEXT NOT NULL DEFAULT 'Bitácora Ops',
  logo BYTEA,
  logo_type TEXT,
  logo_name TEXT,
  favicon BYTEA,
  favicon_type TEXT,
  -- Favicon externo (el legacy permitía una URL); sin favicon sale del logo.
  favicon_url TEXT,
  -- Fuente del título: 'inter' (la de la app) o 'custom' (subida, woff2/ttf).
  title_font TEXT NOT NULL DEFAULT 'inter',
  font_file BYTEA,
  font_type TEXT,
  font_name TEXT,
  -- Paleta del "Reporte de Detección" (las 6 del legacy) y color del boletín.
  incident_palette TEXT NOT NULL DEFAULT 'cdc-verde',
  bulletin_color TEXT NOT NULL DEFAULT '#EF5350',
  -- Tema del login por defecto (el usuario puede elegir otro en su navegador).
  login_theme TEXT,
  version INT NOT NULL DEFAULT 1,
  updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT chk_branding_logo_size CHECK (logo IS NULL OR octet_length(logo) <= 2097152),
  CONSTRAINT chk_branding_favicon_size CHECK (favicon IS NULL OR octet_length(favicon) <= 524288),
  CONSTRAINT chk_branding_font_size CHECK (font_file IS NULL OR octet_length(font_file) <= 2097152)
);
INSERT INTO app_branding (id) VALUES (true);

-- 000020: Reportes (comentario del dueño #10) y Avisos por cliente (canvas
-- v18–v20 aprobado). Portado de routes/reports.js y clientAlertController.js
-- del legacy.

-- Historial de envíos: informe de incidente o boletín de seguridad, con el
-- correo tal como salió (html, con las imágenes en línea) y los campos del
-- formulario para "Usar como base" (sin imágenes).
CREATE TABLE report_history (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  kind TEXT NOT NULL CHECK (kind IN ('incident', 'bulletin')),
  title TEXT NOT NULL,
  subject TEXT NOT NULL DEFAULT '',
  organization_id UUID REFERENCES organizations(id) ON DELETE SET NULL,
  service_id UUID REFERENCES services(id) ON DELETE SET NULL,
  recipients TEXT[] NOT NULL DEFAULT '{}',
  cc_recipients TEXT[] NOT NULL DEFAULT '{}',
  html TEXT NOT NULL,
  payload JSONB,
  -- sent | failed | partial (boletín: algún lote por dominio falló) | legacy
  status TEXT NOT NULL DEFAULT 'sent',
  error TEXT,
  sent_by UUID REFERENCES users(id) ON DELETE SET NULL,
  sent_by_username TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_report_history_created ON report_history(created_at DESC);

-- Avisos por cliente (clientEscalationRules de tipo special_alert): un
-- mensaje que sale antes de enviar un reporte a ese cliente, en ciertas
-- ventanas horarias; si lo pide, hay que confirmar "Leí el aviso".
CREATE TABLE client_alert_rules (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
  name TEXT NOT NULL DEFAULT '',
  enabled BOOLEAN NOT NULL DEFAULT true,
  -- report (enviar) y/o copy-report (copiar el reporte), como el legacy.
  contexts TEXT[] NOT NULL DEFAULT '{report,copy-report}',
  timezone TEXT NOT NULL DEFAULT 'America/Santiago',
  priority INT NOT NULL DEFAULT 100,
  valid_from TIMESTAMPTZ,
  valid_to TIMESTAMPTZ,
  holiday_dates DATE[] NOT NULL DEFAULT '{}',
  -- [{mode, startTime, endTime, daysOfWeek, holidayOnly}] con los modos del
  -- legacy: always, outside_business_hours, between_hours, after_hour,
  -- before_hour, weekend_only, weekdays_only.
  time_windows JSONB NOT NULL DEFAULT '[{"mode":"always","startTime":"09:00","endTime":"17:00","daysOfWeek":[],"holidayOnly":false}]',
  channels TEXT[] NOT NULL DEFAULT '{}',
  message TEXT NOT NULL,
  requires_ack BOOLEAN NOT NULL DEFAULT true,
  updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_client_alert_rules_org ON client_alert_rules(organization_id) WHERE enabled;

-- "Leí el aviso": una vez por persona, ocurrencia (el día local, o la
-- vigencia si la regla tiene fechas) y contexto, como readBy del legacy.
CREATE TABLE client_alert_acks (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  rule_id UUID NOT NULL REFERENCES client_alert_rules(id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  occurrence_key TEXT NOT NULL,
  context TEXT NOT NULL,
  acked_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (rule_id, user_id, occurrence_key, context)
);

-- 000021: tipos de operación del informe de incidente.
CREATE TABLE report_operation_types (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL UNIQUE,
  info_default TEXT NOT NULL DEFAULT '',
  enabled BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 000022: la alerta NOK del checklist avisa por cargo (como el legacy).
ALTER TABLE checklist_templates ADD COLUMN alert_nok_cargos TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE checklist_templates DROP COLUMN alert_nok_role_target;

-- 000023: correos de cumpleaños.
ALTER TABLE app_config
  ADD COLUMN birthday_emails_enabled BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN birthday_emails_time TEXT NOT NULL DEFAULT '09:00' CHECK (birthday_emails_time ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
  ADD COLUMN birthday_emails_cc TEXT NOT NULL DEFAULT '',
  ADD COLUMN birthday_emails_last_date DATE;

-- 000024: personas del turno.
CREATE TABLE work_shift_members (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  work_shift_id UUID NOT NULL REFERENCES work_shifts(id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  -- 0 = domingo … 6 = sábado.
  weekdays INT[] NOT NULL DEFAULT '{1,2,3,4,5}' CHECK (weekdays <@ ARRAY[0,1,2,3,4,5,6] AND cardinality(weekdays) > 0),
  active BOOLEAN NOT NULL DEFAULT true,
  valid_from DATE,
  valid_to DATE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (work_shift_id, user_id)
);
CREATE INDEX idx_work_shift_members_shift ON work_shift_members(work_shift_id) WHERE active;

-- 000025: largo mínimo de contraseña (6 por defecto, como el legacy).
ALTER TABLE app_config
  ADD COLUMN password_min_length SMALLINT NOT NULL DEFAULT 6 CHECK (password_min_length BETWEEN 4 AND 64);

-- 000026: entrada de bitácora de cada incidente de escalamiento (HU-1t punto 2).
ALTER TABLE escalation_incidents
  ADD COLUMN entry_id UUID REFERENCES entries(id) ON DELETE SET NULL;

-- 000027: catálogo de eventos del informe de incidente (catalogEvents del
-- legacy, ~1.900: "Phishing detectado"…). Al escribir el nombre del evento,
-- Reportes sugiere del catálogo y rellena "Motivo" con su texto por defecto.
CREATE TABLE report_events (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,
  parent TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  motivo_default TEXT NOT NULL DEFAULT '',
  enabled BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_report_events_name ON report_events (lower(name));

-- 000028: unir tickets duplicados y tickets padre/hijo (pedido del dueño
-- 2026-10-07, canvas "Ticketera: unir y padre/hijo").
-- parent_id: un solo nivel (un padre no tiene padre; un hijo no tiene hijos),
-- lo valida el servidor. merged_into_id: el ticket que se unió a otro queda
-- cerrado apuntando al principal; su historial se movió a ese principal.
ALTER TABLE tickets
  ADD COLUMN parent_id UUID REFERENCES tickets(id) ON DELETE SET NULL,
  ADD COLUMN merged_into_id UUID REFERENCES tickets(id) ON DELETE SET NULL,
  ADD CONSTRAINT chk_ticket_parent_self CHECK (parent_id IS NULL OR parent_id <> id),
  ADD CONSTRAINT chk_ticket_merged_self CHECK (merged_into_id IS NULL OR merged_into_id <> id);
CREATE INDEX idx_tickets_parent ON tickets(parent_id) WHERE parent_id IS NOT NULL;

-- De dónde viene un comentario: '' (propio), 'parent:TKT-…' (copiado del
-- padre), 'child:TKT-…' (aviso de un hijo), 'merged:TKT-…' (de un ticket unido).
ALTER TABLE ticket_comments ADD COLUMN origin TEXT NOT NULL DEFAULT '';

-- 000029: guardias con hora exacta (pedido del dueño 2026-10-07, canvas
-- "Turnos: guardias (línea de tiempo)"). Antes un slot era de fecha a fecha
-- y el lunes de cambio quedaban dos personas de guardia todo el día; en el
-- legacy el cambio es a una hora (09:00). starts_at/ends_at mandan; las
-- columnas de fecha se mantienen (las leen el correo de dotación y Mi turno).
ALTER TABLE rotation_slots
  ADD COLUMN starts_at TIMESTAMPTZ,
  ADD COLUMN ends_at TIMESTAMPTZ;

UPDATE rotation_slots s SET
  starts_at = (s.week_start_date + time '09:00') AT TIME ZONE c.timezone,
  ends_at = ((CASE WHEN s.week_end_date > s.week_start_date THEN s.week_end_date ELSE s.week_start_date + 1 END) + time '09:00') AT TIME ZONE c.timezone
FROM rotation_cycles c
WHERE c.id = s.cycle_id;

ALTER TABLE rotation_slots
  ALTER COLUMN starts_at SET NOT NULL,
  ALTER COLUMN ends_at SET NOT NULL,
  ADD CONSTRAINT chk_rotation_slot_range CHECK (ends_at > starts_at);
CREATE INDEX idx_rotation_slots_range ON rotation_slots(cycle_id, starts_at, ends_at);

-- Guardias que nunca pueden quedar sin nadie (decisión del dueño: N1 y N2).
-- La línea de tiempo marca sus huecos en rojo.
ALTER TABLE rotation_cycles ADD COLUMN must_be_covered BOOLEAN NOT NULL DEFAULT false;
UPDATE rotation_cycles c SET must_be_covered = true
FROM teams t
WHERE t.id = c.team_id AND t.name IN ('Guardia N2', 'Guardia N1_NO_HABIL');

ALTER TABLE escalation_steps ADD COLUMN title TEXT;
ALTER TABLE teams ADD COLUMN deactivated_by_org BOOLEAN NOT NULL DEFAULT false;

-- Administración → Ticketera (pedido del dueño 2026-10-13: "todo lo de
-- tickets en una sección de admin, para configurarlo a gusto") y los avisos
-- por correo de spec/15-ticketera-avisos-correo.md.
--
-- ticket_settings es de una sola fila. Los valores por defecto son los que
-- antes estaban fijos en el código: respuesta 1 h; resolución 8 h (incidente)
-- y 72 h (requerimiento); "en riesgo" desde el 75 %; firma "Mesa de
-- Operaciones". Los avisos vienen apagados (decisión del dueño, spec/15 §11).
CREATE TABLE ticket_settings (
  id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
  -- SLA en minutos: incidentes por prioridad y requerimientos aparte.
  sla_p1_response_minutes INT NOT NULL DEFAULT 60 CHECK (sla_p1_response_minutes > 0),
  sla_p1_resolution_minutes INT NOT NULL DEFAULT 480 CHECK (sla_p1_resolution_minutes > 0),
  sla_p2_response_minutes INT NOT NULL DEFAULT 60 CHECK (sla_p2_response_minutes > 0),
  sla_p2_resolution_minutes INT NOT NULL DEFAULT 480 CHECK (sla_p2_resolution_minutes > 0),
  sla_p3_response_minutes INT NOT NULL DEFAULT 60 CHECK (sla_p3_response_minutes > 0),
  sla_p3_resolution_minutes INT NOT NULL DEFAULT 480 CHECK (sla_p3_resolution_minutes > 0),
  sla_p4_response_minutes INT NOT NULL DEFAULT 60 CHECK (sla_p4_response_minutes > 0),
  sla_p4_resolution_minutes INT NOT NULL DEFAULT 480 CHECK (sla_p4_resolution_minutes > 0),
  sla_request_response_minutes INT NOT NULL DEFAULT 60 CHECK (sla_request_response_minutes > 0),
  sla_request_resolution_minutes INT NOT NULL DEFAULT 4320 CHECK (sla_request_resolution_minutes > 0),
  at_risk_percent INT NOT NULL DEFAULT 75 CHECK (at_risk_percent BETWEEN 1 AND 99),
  public_signature TEXT NOT NULL DEFAULT 'Mesa de Operaciones' CHECK (length(trim(public_signature)) > 0),
  -- Avisos por correo (spec/15 §4).
  mail_enabled BOOLEAN NOT NULL DEFAULT false,
  mail_team_link BOOLEAN NOT NULL DEFAULT true,
  mail_skip_actor BOOLEAN NOT NULL DEFAULT true,
  mail_team_enabled BOOLEAN NOT NULL DEFAULT true,
  mail_backup_emails TEXT[] NOT NULL DEFAULT '{}',
  mail_client_enabled BOOLEAN NOT NULL DEFAULT false,
  mail_affects_rule TEXT NOT NULL DEFAULT 'p1p2' CHECK (mail_affects_rule IN ('p1p2', 'incidents', 'none')),
  mail_comment_batch_minutes INT NOT NULL DEFAULT 15 CHECK (mail_comment_batch_minutes IN (0, 5, 15, 30, 60)),
  mail_include_pin BOOLEAN NOT NULL DEFAULT false,
  -- Eventos encendidos ('team.created', 'client.resolved'…). Por defecto,
  -- los marcados "sí" en spec/15 §4.2 y §4.3.
  mail_events TEXT[] NOT NULL DEFAULT ARRAY[
    'team.created', 'team.assigned', 'team.resolver_added', 'team.sla_response_breached',
    'team.sla_resolution_breached', 'team.reopened', 'team.merged', 'team.client_changed',
    'client.opened', 'client.comment', 'client.resolved', 'client.reopened'
  ],
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO ticket_settings (id) VALUES (true);

-- En cada ticket (spec/15 §5): la marca, los destinatarios propios (NULL =
-- los del cliente) y cuándo ya se avisó cada SLA (se avisa una sola vez).
ALTER TABLE tickets
  ADD COLUMN affects_client BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN notify_to TEXT[],
  ADD COLUMN notify_cc TEXT[],
  ADD COLUMN sla_response_breach_notified_at TIMESTAMPTZ,
  ADD COLUMN sla_resolution_warn_notified_at TIMESTAMPTZ,
  ADD COLUMN sla_resolution_breach_notified_at TIMESTAMPTZ;

-- Cola de correos de la Ticketera (spec/15 §7): la acción del analista nunca
-- espera al correo; un despachador los envía con reintentos. 'waiting' es un
-- aviso de comentarios al cliente que junta los que lleguen en la ventana
-- (comments guarda cada uno: {"at": …, "text": …}).
CREATE TABLE ticket_mail_outbox (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  ticket_id UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  event TEXT NOT NULL,
  mail_group TEXT NOT NULL CHECK (mail_group IN ('team', 'client')),
  to_emails TEXT[] NOT NULL DEFAULT '{}',
  cc_emails TEXT[] NOT NULL DEFAULT '{}',
  subject TEXT NOT NULL DEFAULT '',
  html TEXT NOT NULL DEFAULT '',
  body_text TEXT NOT NULL DEFAULT '',
  comments JSONB NOT NULL DEFAULT '[]',
  status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'waiting', 'sent', 'failed', 'no_recipients')),
  attempts INT NOT NULL DEFAULT 0,
  last_error TEXT,
  send_after TIMESTAMPTZ NOT NULL DEFAULT now(),
  sent_at TIMESTAMPTZ,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_ticket_mail_outbox_due ON ticket_mail_outbox(send_after) WHERE status IN ('pending', 'waiting');
CREATE INDEX idx_ticket_mail_outbox_ticket ON ticket_mail_outbox(ticket_id, created_at DESC);

-- Áreas, niveles y perfiles (spec/16 §3, etapa 9a del dueño 2026-10-13).
-- Hasta acá la app conocía dos áreas fijas, SOC y NOC, en dos lugares:
-- qué existe (app_config.soc/noc_module_enabled) y quién ve qué
-- (permission_groups.module_scope). Ahora las áreas son un catálogo y un
-- grupo de permisos se asocia a una o varias. SOC y NOC quedan como áreas de
-- sistema con ids fijos (los respaldos anteriores a esta migración se
-- actualizan al restaurarlos con esos mismos ids). Para el usuario no cambia
-- nada: cada grupo queda con sus mismas áreas y el perfil Operativo.

CREATE TABLE areas (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  code TEXT NOT NULL UNIQUE CHECK (code ~ '^[a-z0-9_]+$'),
  name TEXT NOT NULL CHECK (length(trim(name)) > 0),
  -- active: el área existe en esta instalación (SOC/NOC: los antiguos
  -- soc/noc_module_enabled). Un área apagada no aparece en ningún menú.
  active BOOLEAN NOT NULL DEFAULT true,
  -- is_system: SOC y NOC; no se borran ni cambian de código.
  is_system BOOLEAN NOT NULL DEFAULT false,
  sort_order INT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO areas (id, code, name, active, is_system, sort_order) VALUES
  ('a0000000-0000-4000-8000-000000000001', 'soc', 'SOC', COALESCE((SELECT soc_module_enabled FROM app_config WHERE id), false), true, 10),
  ('a0000000-0000-4000-8000-000000000002', 'noc', 'NOC', COALESCE((SELECT noc_module_enabled FROM app_config WHERE id), false), true, 20);

-- Niveles: catálogo configurable, se combinan con el área ("N1 de Infra").
CREATE TABLE levels (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  code TEXT NOT NULL UNIQUE CHECK (code ~ '^[a-z0-9_]+$'),
  name TEXT NOT NULL CHECK (length(trim(name)) > 0),
  rank INT NOT NULL DEFAULT 0,
  active BOOLEAN NOT NULL DEFAULT true
);

INSERT INTO levels (id, code, name, rank) VALUES
  ('a0000000-0000-4000-8000-000000000101', 'n1', 'N1', 1),
  ('a0000000-0000-4000-8000-000000000102', 'n2', 'N2', 2),
  ('a0000000-0000-4000-8000-000000000103', 'n3', 'N3', 3);

-- Un grupo de permisos = área(s) + nivel + perfil (spec/16 §3.3). El perfil
-- decide qué pantallas tiene; los grupos que existen son Operativos.
ALTER TABLE permission_groups
  ADD COLUMN profile TEXT NOT NULL DEFAULT 'operativo' CHECK (profile IN ('operativo', 'resolutor', 'gestion')),
  ADD COLUMN level_id UUID REFERENCES levels(id) ON DELETE SET NULL;

CREATE TABLE permission_group_areas (
  permission_group_id UUID NOT NULL REFERENCES permission_groups(id) ON DELETE CASCADE,
  area_id UUID NOT NULL REFERENCES areas(id) ON DELETE CASCADE,
  PRIMARY KEY (permission_group_id, area_id)
);
CREATE INDEX idx_permission_group_areas_area ON permission_group_areas(area_id);

INSERT INTO permission_group_areas (permission_group_id, area_id)
SELECT id, 'a0000000-0000-4000-8000-000000000001'::uuid FROM permission_groups WHERE module_scope IN ('soc', 'both')
UNION ALL
SELECT id, 'a0000000-0000-4000-8000-000000000002'::uuid FROM permission_groups WHERE module_scope IN ('noc', 'both');

ALTER TABLE permission_groups DROP COLUMN module_scope;
DROP TYPE permission_group_module_scope;
ALTER TABLE app_config DROP COLUMN soc_module_enabled, DROP COLUMN noc_module_enabled;

-- 000034: perfil por defecto de cada área (los grupos que se arman solos al
-- ubicar a una persona por área y nivel).
ALTER TABLE areas
  ADD COLUMN default_profile TEXT NOT NULL DEFAULT 'resolutor'
  CHECK (default_profile IN ('operativo', 'resolutor', 'gestion'));
UPDATE areas SET default_profile = 'operativo' WHERE code IN ('soc', 'noc');

-- 000035: área dueña de cada guardia y de cada política de escalamiento (9e).
INSERT INTO areas (code, name, sort_order, default_profile)
SELECT 'ti', 'TI', (SELECT COALESCE(max(sort_order), 0) + 10 FROM areas), 'resolutor'
WHERE EXISTS (SELECT 1 FROM teams WHERE kind = 'oncall' AND name = 'Guardia TI')
ON CONFLICT (code) DO NOTHING;

ALTER TABLE teams ADD COLUMN area_id UUID REFERENCES areas(id) ON DELETE RESTRICT;
UPDATE teams SET area_id = 'a0000000-0000-4000-8000-000000000001' WHERE kind = 'oncall';
UPDATE teams SET area_id = (SELECT id FROM areas WHERE code = 'ti') WHERE kind = 'oncall' AND name = 'Guardia TI';
ALTER TABLE teams ADD CONSTRAINT chk_oncall_team_area CHECK (kind <> 'oncall' OR area_id IS NOT NULL);

ALTER TABLE escalation_policies
  ADD COLUMN area_id UUID NOT NULL DEFAULT 'a0000000-0000-4000-8000-000000000001' REFERENCES areas(id) ON DELETE RESTRICT;
CREATE INDEX idx_escalation_policies_area ON escalation_policies(area_id);

-- 000036: los módulos SOC/NOC (funciones) vuelven a app_config, separados de las áreas (gente).
ALTER TABLE app_config
  ADD COLUMN soc_module_enabled BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN noc_module_enabled BOOLEAN NOT NULL DEFAULT false;
UPDATE app_config SET
  soc_module_enabled = COALESCE((SELECT active FROM areas WHERE code = 'soc'), false),
  noc_module_enabled = COALESCE((SELECT active FROM areas WHERE code = 'noc'), false);

-- 000037: de dónde salen los mosaicos del fondo del Mapa (#24).
ALTER TABLE app_config
  ADD COLUMN map_tiles_mode TEXT NOT NULL DEFAULT 'osm' CHECK (map_tiles_mode IN ('osm', 'custom', 'none')),
  ADD COLUMN map_tiles_url TEXT NOT NULL DEFAULT '';

-- 000038: lugar del ticket (localidad; con activo, la del activo).
ALTER TABLE tickets ADD COLUMN territorial_unit_id UUID REFERENCES territorial_units(id) ON DELETE SET NULL;
CREATE INDEX idx_tickets_territorial_unit ON tickets(territorial_unit_id) WHERE territorial_unit_id IS NOT NULL;

-- 000039: tickets por área (cola que lo resuelve y área que lo pidió).
ALTER TABLE tickets
  ADD COLUMN area_id UUID NOT NULL DEFAULT 'a0000000-0000-4000-8000-000000000001' REFERENCES areas(id) ON DELETE RESTRICT,
  ADD COLUMN requested_area_id UUID NOT NULL DEFAULT 'a0000000-0000-4000-8000-000000000001' REFERENCES areas(id) ON DELETE RESTRICT;
CREATE INDEX idx_tickets_area ON tickets(area_id);
CREATE INDEX idx_tickets_requested_area ON tickets(requested_area_id);

-- 000040: inventario (tipos con campos, IP, responsables, historial, solicitudes).
-- Inventario (spec/16 §4.2, 9.2, diseño aprobado 2026-10-14).
--
-- Tipos de equipo con sus campos (los define el admin). `base_type` es el
-- asset_type de siempre, que sigue usando Escalamiento.
CREATE TABLE asset_kinds (
  code TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  icon TEXT NOT NULL DEFAULT 'category',
  base_type asset_type NOT NULL DEFAULT 'device',
  -- [{key, label, kind: text|number|list|date, options: [..]}], en orden.
  fields JSONB NOT NULL DEFAULT '[]'::jsonb,
  sort_order INT NOT NULL DEFAULT 100,
  active BOOLEAN NOT NULL DEFAULT true
);
INSERT INTO asset_kinds (code, name, icon, base_type, sort_order, fields) VALUES
('server', 'Servidor', 'dns', 'device', 10, '[{"key":"os","label":"Sistema operativo","kind":"text"},{"key":"os_version","label":"Versión","kind":"text"},{"key":"cpu","label":"CPU","kind":"text"},{"key":"ram_gb","label":"RAM (GB)","kind":"number"},{"key":"disk","label":"Disco","kind":"text"},{"key":"virtualization","label":"Virtualización","kind":"list","options":["Físico","VMware","Hyper-V","Proxmox","Nube"]}]'),
('computer', 'Computador', 'computer', 'device', 20, '[{"key":"os","label":"Sistema operativo","kind":"text"},{"key":"os_version","label":"Versión","kind":"text"},{"key":"cpu","label":"CPU","kind":"text"},{"key":"ram_gb","label":"RAM (GB)","kind":"number"},{"key":"disk","label":"Disco","kind":"text"}]'),
('network', 'Red', 'router', 'device', 30, '[{"key":"equipment","label":"Equipo","kind":"list","options":["Switch","Router","Firewall","Access point","Balanceador","Otro"]},{"key":"os","label":"Sistema (IOS / firmware)","kind":"text"},{"key":"os_version","label":"Versión","kind":"text"},{"key":"ports","label":"Puertos","kind":"text"},{"key":"poe","label":"PoE","kind":"list","options":["No","PoE","PoE+","PoE++"]},{"key":"role","label":"Rol","kind":"list","options":["Core","Distribución","Acceso","Borde"]},{"key":"stack","label":"Stack","kind":"text"},{"key":"mgmt_vlan","label":"VLAN de gestión","kind":"text"}]'),
('device', 'Dispositivo', 'memory', 'device', 40, '[{"key":"equipment","label":"Equipo","kind":"text"},{"key":"os","label":"Sistema (IOS / firmware)","kind":"text"},{"key":"os_version","label":"Versión","kind":"text"},{"key":"ports","label":"Puertos","kind":"text"},{"key":"role","label":"Rol","kind":"text"}]'),
('link', 'Enlace', 'settings_ethernet', 'link', 50, '[{"key":"carrier","label":"Proveedor","kind":"text"},{"key":"bandwidth","label":"Ancho de banda","kind":"text"},{"key":"service_id","label":"ID de servicio","kind":"text"},{"key":"media","label":"Medio","kind":"list","options":["Fibra","Cobre","Radio","Satelital","Celular"]}]'),
('circuit', 'Circuito', 'cable', 'circuit', 60, '[{"key":"carrier","label":"Proveedor","kind":"text"},{"key":"bandwidth","label":"Ancho de banda","kind":"text"},{"key":"service_id","label":"ID de circuito","kind":"text"}]'),
('site', 'Sitio', 'apartment', 'site', 70, '[{"key":"power_backup","label":"Respaldo de energía","kind":"text"}]'),
('other', 'Otro', 'category', 'device', 80, '[{"key":"description","label":"Descripción","kind":"text"}]');

-- De qué se encarga cada responsable (lista que el admin amplía).
CREATE TABLE responsibility_types (
  code TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  sort_order INT NOT NULL DEFAULT 100,
  active BOOLEAN NOT NULL DEFAULT true
);
INSERT INTO responsibility_types (code, name, sort_order) VALUES
('config', 'Configuración y sistema', 10),
('hardware', 'Hardware', 20),
('power', 'Energía y conectividad', 30),
('user', 'Usuario', 40),
('field', 'Mantención en terreno', 50);

-- Los equipos: área dueña, tipo, campos comunes y los del tipo. La localidad
-- pasa a ser opcional (un notebook no siempre tiene una). Los de hoy son del NOC.
ALTER TABLE assets
  ALTER COLUMN territorial_unit_id DROP NOT NULL,
  ADD COLUMN area_id UUID NOT NULL DEFAULT 'a0000000-0000-4000-8000-000000000002' REFERENCES areas(id) ON DELETE RESTRICT,
  ADD COLUMN kind_code TEXT REFERENCES asset_kinds(code) ON UPDATE CASCADE,
  ADD COLUMN model TEXT,
  ADD COLUMN serial TEXT,
  ADD COLUMN rack TEXT,
  ADD COLUMN rack_position TEXT,
  ADD COLUMN attributes JSONB NOT NULL DEFAULT '{}'::jsonb,
  ADD COLUMN created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT now();
UPDATE assets SET kind_code = type::text;
CREATE INDEX idx_assets_area ON assets(area_id);

-- Varias IP por equipo, cada una con su tipo (red, VIP, administración…).
CREATE TABLE asset_ips (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  asset_id UUID NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('network', 'vip', 'management', 'other')),
  address INET NOT NULL,
  note TEXT,
  sort_order INT NOT NULL DEFAULT 0
);
CREATE INDEX idx_asset_ips_asset ON asset_ips(asset_id, sort_order);
CREATE INDEX idx_asset_ips_address ON asset_ips(address);
INSERT INTO asset_ips (asset_id, kind, address) SELECT id, 'network', ip_address FROM assets WHERE ip_address IS NOT NULL;

-- Responsables: un área, una persona o una organización externa, con de qué se encarga.
CREATE TABLE asset_responsibles (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  asset_id UUID NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
  type_code TEXT NOT NULL REFERENCES responsibility_types(code) ON UPDATE CASCADE,
  area_id UUID REFERENCES areas(id) ON DELETE CASCADE,
  user_id UUID REFERENCES users(id) ON DELETE CASCADE,
  organization_id UUID REFERENCES organizations(id) ON DELETE CASCADE,
  sort_order INT NOT NULL DEFAULT 0,
  CONSTRAINT chk_asset_responsible_one CHECK ((area_id IS NOT NULL)::int + (user_id IS NOT NULL)::int + (organization_id IS NOT NULL)::int = 1)
);
CREATE INDEX idx_asset_responsibles_asset ON asset_responsibles(asset_id, sort_order);
CREATE INDEX idx_asset_responsibles_area ON asset_responsibles(area_id) WHERE area_id IS NOT NULL;

-- Historial de cada equipo: altas, cambios de ficha, trabajos, tickets, cargas.
CREATE TABLE asset_events (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  asset_id UUID NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('created', 'edited', 'work', 'ticket', 'import', 'deactivated', 'reactivated')),
  description TEXT NOT NULL,
  happened_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  ticket_id UUID REFERENCES tickets(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_asset_events_asset ON asset_events(asset_id, happened_at DESC);
INSERT INTO asset_events (asset_id, kind, description) SELECT id, 'created', 'Equipo existente antes del inventario.' FROM assets;

-- Solicitudes de desactivar o borrar: las decide el admin o la jefatura del área dueña.
CREATE TABLE asset_requests (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  asset_id UUID NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
  action TEXT NOT NULL CHECK (action IN ('deactivate', 'delete')),
  reason TEXT NOT NULL,
  requested_by UUID REFERENCES users(id) ON DELETE SET NULL,
  status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
  decided_by UUID REFERENCES users(id) ON DELETE SET NULL,
  decided_at TIMESTAMPTZ,
  decision_note TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_asset_requests_pending ON asset_requests(asset_id) WHERE status = 'pending';

-- 000041: Agenda (spec/16 §4.3, 9.3, diseño aprobado por el dueño 2026-10-14): un
-- solo motor para todo lo que "hay que hacer para una fecha" (informes de
-- N2/N3, trabajos recurrentes de Infra, acciones del CSM, pendientes sueltos).
--
-- Horario hábil de la Agenda: solo ordena vencimientos y avisos. No es el
-- horario de la oficina ni toca Turnos, guardias o escalamiento (24/7).
CREATE TABLE agenda_settings (
  id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
  -- 0 = domingo … 6 = sábado.
  work_days INT[] NOT NULL DEFAULT '{1,2,3,4,5}' CHECK (work_days <@ ARRAY[0,1,2,3,4,5,6]),
  day_start TIME NOT NULL DEFAULT '08:00',
  day_end TIME NOT NULL DEFAULT '20:00' CHECK (day_end > day_start),
  timezone TEXT NOT NULL DEFAULT 'America/Santiago',
  -- País de la lista de feriados incluida en la app (internal/agenda/holidays).
  holiday_country TEXT NOT NULL DEFAULT 'CL',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO agenda_settings DEFAULT VALUES;

-- Feriados (los configura el admin; se importan por año desde la lista
-- incluida y los regionales se agregan a mano).
CREATE TABLE holidays (
  day DATE PRIMARY KEY,
  name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 120),
  source TEXT NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'import')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- La tarea programada (plantilla). Responsable: una persona, un nivel del
-- área («N1 de Infra») o quien esté de guardia en una guardia del área.
CREATE TABLE agenda_tasks (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 200),
  description TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 5000),
  area_id UUID NOT NULL REFERENCES areas(id) ON DELETE RESTRICT,
  organization_id UUID REFERENCES organizations(id) ON DELETE SET NULL,
  assignee_kind TEXT NOT NULL CHECK (assignee_kind IN ('person', 'level', 'guard')),
  assignee_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  assignee_level_id UUID REFERENCES levels(id) ON DELETE RESTRICT,
  assignee_team_id UUID REFERENCES teams(id) ON DELETE RESTRICT,
  -- {kind: once|days|weekly|bizN|lastBiz|fixed, …} (internal/agenda.Recurrence).
  recurrence JSONB NOT NULL,
  -- Avisos: días hábiles antes del vencimiento (0 = el mismo día). Los envía
  -- el centro de notificaciones (9.5); el atraso se avisa siempre.
  warn_days INT[] NOT NULL DEFAULT '{0}',
  steps TEXT[] NOT NULL DEFAULT '{}',
  doc_url TEXT CHECK (doc_url IS NULL OR length(doc_url) <= 500),
  -- Se cierra sola al enviar este informe de Reportes al cliente de la tarea.
  report_kind TEXT CHECK (report_kind IN ('incident', 'bulletin')),
  active BOOLEAN NOT NULL DEFAULT true,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT chk_agenda_task_assignee CHECK (
    (assignee_kind = 'person' AND assignee_user_id IS NOT NULL) OR
    (assignee_kind = 'level' AND assignee_level_id IS NOT NULL) OR
    (assignee_kind = 'guard' AND assignee_team_id IS NOT NULL))
);
CREATE INDEX idx_agenda_tasks_area ON agenda_tasks(area_id) WHERE active;
CREATE INDEX idx_agenda_tasks_creator ON agenda_tasks(created_by);

-- Cada vez que toca: pendiente, hecha u omitida (con motivo). Atrasada es
-- una pendiente con el vencimiento pasado (se calcula, no se guarda).
-- user_id es quién la tiene; sin nadie, la ve el nivel ofrecido del área
-- (offered_level_id) o la guardia. absent_user_id: la tenía alguien que
-- quedó ausente en Dotación y volvió a su nivel.
CREATE TABLE agenda_occurrences (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  task_id UUID NOT NULL REFERENCES agenda_tasks(id) ON DELETE CASCADE,
  due_date DATE NOT NULL,
  moved_from DATE,
  status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'done', 'skipped')),
  user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  offered_level_id UUID REFERENCES levels(id) ON DELETE SET NULL,
  absent_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  steps_done INT[] NOT NULL DEFAULT '{}',
  note TEXT CHECK (note IS NULL OR length(note) <= 5000),
  link TEXT CHECK (link IS NULL OR length(link) <= 500),
  skip_reason TEXT CHECK (skip_reason IS NULL OR length(skip_reason) <= 500),
  closed_by UUID REFERENCES users(id) ON DELETE SET NULL,
  closed_at TIMESTAMPTZ,
  report_history_id UUID REFERENCES report_history(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (task_id, due_date)
);
CREATE INDEX idx_agenda_occurrences_pending ON agenda_occurrences(due_date) WHERE status = 'pending';
CREATE INDEX idx_agenda_occurrences_user ON agenda_occurrences(user_id) WHERE status = 'pending';

-- 000042: Notificaciones (spec/16 §4.5, 9.5, diseño aprobado por el dueño 2026-10-15)
-- y ventanas de mantenimiento ampliadas (§4.6).
--
-- La campana: el registro de todo lo que se le avisó a cada persona. Lo que
-- además sale como aviso emergente o del navegador se decide al crearlo,
-- según sus preferencias. Los avisos iguales se agrupan (count).
CREATE TABLE notifications (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  -- agenda.assigned | agenda.warn | agenda.due | agenda.late | agenda.handover | agenda.absence
  -- ticket.assigned | ticket.derived | ticket.comment | inventory.request | window | notice
  kind TEXT NOT NULL,
  title TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  -- Ruta de la app a la que lleva ("/agenda", "/tickets?id=…").
  link TEXT NOT NULL DEFAULT '',
  group_key TEXT,
  count INT NOT NULL DEFAULT 1,
  toast BOOLEAN NOT NULL DEFAULT false,
  browser BOOLEAN NOT NULL DEFAULT false,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  read_at TIMESTAMPTZ
);
CREATE INDEX idx_notifications_user ON notifications(user_id, updated_at DESC);
CREATE INDEX idx_notifications_unread ON notifications(user_id, group_key) WHERE read_at IS NULL;

-- Lo que fija el admin (decisiones del dueño 2026-10-15): resumen diario a
-- las 08:00 de los días hábiles de la Agenda, los atrasos y los avisos con
-- acuse no se apagan, la campana guarda 90 días.
CREATE TABLE notification_settings (
  id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
  digest_time TIME NOT NULL DEFAULT '08:00',
  locked_kinds TEXT[] NOT NULL DEFAULT '{agenda.late,notice}',
  group_minutes INT NOT NULL DEFAULT 15 CHECK (group_minutes BETWEEN 0 AND 240),
  retention_days INT NOT NULL DEFAULT 90 CHECK (retention_days BETWEEN 7 AND 730),
  last_digest_day DATE,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO notification_settings DEFAULT VALUES;

-- Lo que elige cada persona: {kind: {toast, email, browser}}; lo que no
-- está usa el valor por defecto de la app.
CREATE TABLE notification_prefs (
  user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  prefs JSONB NOT NULL DEFAULT '{}'::jsonb,
  digest BOOLEAN NOT NULL DEFAULT true,
  browser BOOLEAN NOT NULL DEFAULT false,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Avisos de la Agenda ya enviados por ocurrencia ("warn2", "due", "late"):
-- no se repiten.
CREATE TABLE agenda_occurrence_alerts (
  occurrence_id UUID NOT NULL REFERENCES agenda_occurrences(id) ON DELETE CASCADE,
  alert TEXT NOT NULL,
  sent_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (occurrence_id, alert)
);

-- Aviso con acuse de lectura (§4.5.1): ventana que solo se cierra con
-- «Leído». audience: {kind: people|level|area|all, ids: [...], areaId}.
CREATE TABLE notices (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 200),
  body TEXT NOT NULL CHECK (length(body) <= 10000),
  audience JSONB NOT NULL,
  publish_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at TIMESTAMPTZ,
  published BOOLEAN NOT NULL DEFAULT false,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT chk_notice_expires CHECK (expires_at IS NULL OR expires_at > publish_at)
);
CREATE INDEX idx_notices_publish ON notices(publish_at) WHERE NOT published;

CREATE TABLE notice_recipients (
  notice_id UUID NOT NULL REFERENCES notices(id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  read_at TIMESTAMPTZ,
  reminded_at TIMESTAMPTZ,
  PRIMARY KEY (notice_id, user_id)
);
CREATE INDEX idx_notice_recipients_pending ON notice_recipients(user_id) WHERE read_at IS NULL;

-- Ventanas de mantenimiento ampliadas (§4.6): además de servicio, activo o
-- zona, un cliente (todos sus servicios), un área o un equipo de la app.
-- Cerrar antes de tiempo queda registrado. agenda_task_id: la ventana se
-- creó desde una tarea de la Agenda y se mueve con ella.
ALTER TABLE maintenance_windows
  ADD COLUMN organization_id UUID REFERENCES organizations(id) ON DELETE CASCADE,
  ADD COLUMN area_id UUID REFERENCES areas(id) ON DELETE CASCADE,
  ADD COLUMN team_id UUID REFERENCES teams(id) ON DELETE CASCADE,
  ADD COLUMN agenda_task_id UUID REFERENCES agenda_tasks(id) ON DELETE SET NULL,
  ADD COLUMN closed_at TIMESTAMPTZ,
  ADD COLUMN closed_by UUID REFERENCES users(id) ON DELETE SET NULL,
  ADD COLUMN notified_start BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN notified_end BOOLEAN NOT NULL DEFAULT false,
  DROP CONSTRAINT chk_maintenance_window_one_scope,
  ADD CONSTRAINT chk_maintenance_window_one_scope CHECK (
    (service_id IS NOT NULL)::int + (asset_id IS NOT NULL)::int + (territorial_unit_id IS NOT NULL)::int +
    (organization_id IS NOT NULL)::int + (area_id IS NOT NULL)::int + (team_id IS NOT NULL)::int = 1
  );
-- Las que ya pasaron no se avisan al aplicar la migración.
UPDATE maintenance_windows SET notified_start = starts_at <= now(), notified_end = ends_at <= now();
CREATE INDEX idx_maintenance_windows_org ON maintenance_windows(organization_id, starts_at, ends_at) WHERE active;
CREATE INDEX idx_maintenance_windows_area ON maintenance_windows(area_id, starts_at, ends_at) WHERE active;
CREATE INDEX idx_maintenance_windows_team ON maintenance_windows(team_id, starts_at, ends_at) WHERE active;

-- 000043: importación de equipos desde GLPI (spec/16 §5.1, 9.6).
-- dueño 2026-10-15). Va detrás de system_features.glpi_sync. Se usa la API
-- clásica de GLPI (apirest.php, App-Token + User-Token), igual que el legacy.
--
-- Conexión y reglas de importación. Los tokens van cifrados (crypto.Box) y
-- nunca se devuelven. computer_types: tipo de computador en GLPI → tipo de
-- equipo de la Bitácora (lo que no está entra como «computer»). entities:
-- {"<id de entidad GLPI>": {"organizationId": uuid|null, "skip": bool}}.
CREATE TABLE glpi_config (
  id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
  api_url TEXT NOT NULL DEFAULT '',
  app_token_encrypted TEXT,
  user_token_encrypted TEXT,
  verify_tls BOOLEAN NOT NULL DEFAULT true,
  timeout_seconds INT NOT NULL DEFAULT 8 CHECK (timeout_seconds BETWEEN 2 AND 60),
  import_computers BOOLEAN NOT NULL DEFAULT true,
  import_network BOOLEAN NOT NULL DEFAULT true,
  area_id UUID REFERENCES areas(id) ON DELETE SET NULL,
  computer_types JSONB NOT NULL DEFAULT '{"Server": "server", "Virtual Machine": "server"}'::jsonb,
  entities JSONB NOT NULL DEFAULT '{}'::jsonb,
  -- off | night (cada noche, 02:00) | 6h (cada 6 horas)
  auto_mode TEXT NOT NULL DEFAULT 'off' CHECK (auto_mode IN ('off', 'night', '6h')),
  last_auto_at TIMESTAMPTZ,
  last_failure_notified_on DATE,
  last_test_at TIMESTAMPTZ,
  last_test_ok BOOLEAN,
  last_test JSONB,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO glpi_config DEFAULT VALUES;

-- Cada importación (manual o automática), con lo que hizo o por qué falló.
CREATE TABLE glpi_import_runs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  trigger TEXT NOT NULL CHECK (trigger IN ('manual', 'auto')),
  user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  finished_at TIMESTAMPTZ,
  ok BOOLEAN NOT NULL DEFAULT false,
  created INT NOT NULL DEFAULT 0,
  updated INT NOT NULL DEFAULT 0,
  deactivated INT NOT NULL DEFAULT 0,
  reactivated INT NOT NULL DEFAULT 0,
  skipped INT NOT NULL DEFAULT 0,
  unchanged INT NOT NULL DEFAULT 0,
  -- Bajas no aplicadas por el seguro (más del 10 % de lo importado).
  held_back INT NOT NULL DEFAULT 0,
  message TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_glpi_import_runs_started ON glpi_import_runs(started_at DESC);

-- De qué ítem de GLPI viene cada equipo: al reimportar se actualiza, nunca se
-- duplica. glpi_removed_at: se dio de baja porque desapareció de GLPI (si
-- vuelve, se reactiva solo; una baja hecha a mano no).
ALTER TABLE assets
  ADD COLUMN glpi_itemtype TEXT CHECK (glpi_itemtype IN ('Computer', 'NetworkEquipment')),
  ADD COLUMN glpi_id INT,
  ADD COLUMN glpi_removed_at TIMESTAMPTZ,
  ADD CONSTRAINT chk_assets_glpi_link CHECK ((glpi_itemtype IS NULL) = (glpi_id IS NULL));
CREATE UNIQUE INDEX uq_assets_glpi ON assets(glpi_itemtype, glpi_id) WHERE glpi_id IS NOT NULL;

-- Historial: los cambios que trae GLPI se ven como tales.
ALTER TABLE asset_events DROP CONSTRAINT asset_events_kind_check,
  ADD CONSTRAINT asset_events_kind_check CHECK (kind IN ('created', 'edited', 'work', 'ticket', 'import', 'glpi', 'deactivated', 'reactivated'));

UPDATE system_features SET description = 'Importa computadores y equipos de red desde GLPI al Inventario (Administración → GLPI).'
WHERE code = 'glpi_sync';

-- 000044: segunda etapa de áreas (spec/16 §6.1, 9.7).

-- ===== Flujos entre áreas =====
-- Un flujo es una tarea de la Agenda con pasos en orden, cada uno de un área
-- y responsable. Cada paso es una agenda_task con flow_id y su posición. Un
-- paso «al terminar el anterior» (flow_after) espera y recibe su fecha cuando
-- el anterior se cierra: flow_days días hábiles desde ese día. Uno «en
-- paralelo» vence flow_days días hábiles desde el inicio del flujo. El
-- primero vence el día del inicio. Puede ser de una vez o repetirse
-- (decisión del dueño 2026-10-15): cada vuelta es un agenda_flow_runs.
CREATE TABLE agenda_flows (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 200),
  organization_id UUID REFERENCES organizations(id) ON DELETE SET NULL,
  recurrence JSONB NOT NULL,
  active BOOLEAN NOT NULL DEFAULT true,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE agenda_tasks
  ADD COLUMN flow_id UUID REFERENCES agenda_flows(id) ON DELETE CASCADE,
  ADD COLUMN flow_position INT CHECK (flow_position BETWEEN 0 AND 19),
  ADD COLUMN flow_after BOOLEAN NOT NULL DEFAULT true,
  ADD COLUMN flow_days INT NOT NULL DEFAULT 0 CHECK (flow_days BETWEEN 0 AND 60),
  ADD CONSTRAINT chk_agenda_task_flow CHECK ((flow_id IS NULL) = (flow_position IS NULL));
CREATE UNIQUE INDEX uq_agenda_tasks_flow_position ON agenda_tasks(flow_id, flow_position) WHERE active AND flow_id IS NOT NULL;

CREATE TABLE agenda_flow_runs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  flow_id UUID NOT NULL REFERENCES agenda_flows(id) ON DELETE CASCADE,
  start_date DATE NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (flow_id, start_date)
);

-- 'waiting': el paso espera que termine el anterior (su due_date es el inicio
-- de la vuelta hasta que se libera). Las ocurrencias de un flujo son una por
-- paso y vuelta; las demás siguen siendo una por tarea y día.
ALTER TABLE agenda_occurrences
  ADD COLUMN flow_run_id UUID REFERENCES agenda_flow_runs(id) ON DELETE CASCADE,
  DROP CONSTRAINT agenda_occurrences_status_check,
  ADD CONSTRAINT agenda_occurrences_status_check CHECK (status IN ('pending', 'done', 'skipped', 'waiting')),
  DROP CONSTRAINT agenda_occurrences_task_id_due_date_key;
CREATE UNIQUE INDEX uq_agenda_occurrences_task_day ON agenda_occurrences(task_id, due_date) WHERE flow_run_id IS NULL;
CREATE UNIQUE INDEX uq_agenda_occurrences_flow_step ON agenda_occurrences(task_id, flow_run_id) WHERE flow_run_id IS NOT NULL;
CREATE INDEX idx_agenda_occurrences_run ON agenda_occurrences(flow_run_id) WHERE flow_run_id IS NOT NULL;

-- ===== Calendario en Outlook =====
-- Un enlace secreto por persona (suscripción ICS, solo lectura): sus
-- vencimientos y, si quiere, las ventanas de mantenimiento de sus áreas.
-- El token va cifrado (crypto.Box, para volver a copiarlo desde el Perfil) y
-- se busca por su hash. Va detrás de system_features.calendar_feed.
CREATE TABLE calendar_feeds (
  user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  token_hash TEXT NOT NULL UNIQUE,
  token_encrypted TEXT NOT NULL,
  include_windows BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_read_at TIMESTAMPTZ
);
INSERT INTO system_features (code, name, description) VALUES
  ('calendar_feed', 'Calendario en Outlook', 'Cada persona puede ver sus vencimientos de la Agenda en Outlook o Google Calendar con un enlace propio (Perfil → Calendario).')
ON CONFLICT (code) DO NOTHING;

-- ===== Resumen mensual de la jefatura =====
-- La foto de un mes cerrado por área (se guarda el primer día hábil del mes
-- siguiente, decisión del dueño 2026-10-15): lo enviado no cambia aunque
-- alguien reabra una tarea vieja.
CREATE TABLE monthly_summaries (
  area_id UUID NOT NULL REFERENCES areas(id) ON DELETE CASCADE,
  month DATE NOT NULL CHECK (extract(day FROM month) = 1),
  data JSONB NOT NULL,
  frozen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (area_id, month)
);

-- ===== Ventanas de mantenimiento que se repiten =====
-- La serie guarda la regla; las ventanas se generan 60 días hacia adelante
-- como ventanas normales (el escalamiento no cambia). Una que cae en feriado
-- se crea inactiva con holiday_name; si es urgente, la jefatura o el admin la
-- aplica igual y queda quién (decisión del dueño 2026-10-15). Saltar una vez
-- es dejarla inactiva.
-- rule: {kind: weekly|monthly, weekdays: [0..6], day: 1..31 | nth: 1..5 (5 =
-- la última) + weekday: 0..6, start: "HH:MM", end: "HH:MM"}; si end <= start
-- pasa la medianoche.
CREATE TABLE maintenance_window_series (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  service_id UUID REFERENCES services(id) ON DELETE CASCADE,
  asset_id UUID REFERENCES assets(id) ON DELETE CASCADE,
  territorial_unit_id UUID REFERENCES territorial_units(id) ON DELETE CASCADE,
  organization_id UUID REFERENCES organizations(id) ON DELETE CASCADE,
  area_id UUID REFERENCES areas(id) ON DELETE CASCADE,
  team_id UUID REFERENCES teams(id) ON DELETE CASCADE,
  title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 200),
  notes TEXT,
  suppress_notifications BOOLEAN NOT NULL DEFAULT true,
  priority INT NOT NULL DEFAULT 100,
  rule JSONB NOT NULL,
  valid_from DATE NOT NULL,
  valid_to DATE,
  timezone TEXT NOT NULL DEFAULT 'America/Santiago',
  active BOOLEAN NOT NULL DEFAULT true,
  created_by UUID NOT NULL REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT chk_window_series_one_scope CHECK (
    (service_id IS NOT NULL)::int + (asset_id IS NOT NULL)::int + (territorial_unit_id IS NOT NULL)::int +
    (organization_id IS NOT NULL)::int + (area_id IS NOT NULL)::int + (team_id IS NOT NULL)::int = 1),
  CONSTRAINT chk_window_series_dates CHECK (valid_to IS NULL OR valid_to >= valid_from)
);

ALTER TABLE maintenance_windows
  ADD COLUMN series_id UUID REFERENCES maintenance_window_series(id) ON DELETE CASCADE,
  ADD COLUMN series_day DATE,
  ADD COLUMN holiday_name TEXT,
  ADD COLUMN approved_by UUID REFERENCES users(id) ON DELETE SET NULL,
  ADD COLUMN approved_at TIMESTAMPTZ;
CREATE UNIQUE INDEX uq_maintenance_windows_series_day ON maintenance_windows(series_id, series_day) WHERE series_id IS NOT NULL;

-- 000045: avisos del legacy (checklist no realizado y guardia sin cubrir).
ALTER TABLE app_config
  ADD COLUMN checklist_missing_enabled BOOLEAN NOT NULL DEFAULT true,
  ADD COLUMN checklist_missing_time TEXT NOT NULL DEFAULT '09:30' CHECK (checklist_missing_time ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
  ADD COLUMN checklist_missing_team_id UUID REFERENCES teams(id) ON DELETE SET NULL,
  ADD COLUMN checklist_missing_cargos TEXT[] NOT NULL DEFAULT '{N2}',
  ADD COLUMN checklist_missing_last_date DATE,
  ADD COLUMN guard_reminder_enabled BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN guard_reminder_days_ahead INT NOT NULL DEFAULT 7 CHECK (guard_reminder_days_ahead BETWEEN 1 AND 60),
  ADD COLUMN guard_reminder_cargos TEXT[] NOT NULL DEFAULT '{N2}',
  ADD COLUMN guard_reminder_last_date DATE,
  ADD COLUMN guard_reminder_last_week DATE;

UPDATE app_config SET checklist_missing_team_id = (
  SELECT id FROM teams WHERE kind = 'oncall' AND name = 'Guardia N1_NO_HABIL' ORDER BY id LIMIT 1);

-- Qué guardias revisa el recordatorio. Las del legacy (N2, TI y N1 no hábil).
ALTER TABLE rotation_cycles ADD COLUMN remind_uncovered BOOLEAN NOT NULL DEFAULT false;
UPDATE rotation_cycles c SET remind_uncovered = true
FROM teams t
WHERE t.id = c.team_id AND t.name IN ('Guardia N2', 'Guardia TI', 'Guardia N1_NO_HABIL');

-- 000046: orden de los turnos de trabajo (legacy WorkShift.order).
ALTER TABLE work_shifts ADD COLUMN sort_order INT NOT NULL DEFAULT 0;

-- 000047: imagen propia del correo de cumpleaños.
ALTER TABLE app_config
  ADD COLUMN birthday_image BYTEA,
  ADD COLUMN birthday_image_type TEXT,
  ADD COLUMN birthday_image_updated_at TIMESTAMPTZ;

-- 000048: numeración de tickets configurable.
CREATE TABLE ticket_number_series (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 60),
  prefix TEXT NOT NULL CHECK (prefix ~ '^[A-Z0-9]{1,10}$'),
  year_format TEXT NOT NULL DEFAULT 'yyyy' CHECK (year_format IN ('none', 'yyyy', 'yy')),
  digits INT NOT NULL DEFAULT 5 CHECK (digits BETWEEN 3 AND 10),
  next_number BIGINT NOT NULL DEFAULT 1 CHECK (next_number >= 1),
  is_default BOOLEAN NOT NULL DEFAULT false,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_ticket_number_series_default ON ticket_number_series (is_default) WHERE is_default;
ALTER TABLE areas ADD COLUMN ticket_series_id UUID REFERENCES ticket_number_series(id) ON DELETE SET NULL;

-- 000049: RACI por cliente con actividades (tópico, actividad, notas); cada
-- letra R/A/C/I cuelga de la actividad y apunta a un equipo.
CREATE TABLE raci_activities (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  client_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
  topic TEXT NOT NULL DEFAULT '' CHECK (length(topic) <= 180),
  activity TEXT NOT NULL CHECK (length(trim(activity)) BETWEEN 1 AND 300),
  notes TEXT NOT NULL DEFAULT '' CHECK (length(notes) <= 2000),
  active BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE raci_assignments
  ADD COLUMN activity_id UUID NOT NULL REFERENCES raci_activities(id) ON DELETE CASCADE,
  DROP COLUMN client_id,
  DROP COLUMN service_id,
  DROP COLUMN asset_id,
  DROP COLUMN topic,
  DROP COLUMN active;
ALTER TABLE raci_assignments ADD CONSTRAINT uq_raci_assignment UNIQUE (activity_id, role, team_id);
CREATE INDEX idx_raci_activities_client ON raci_activities(client_id) WHERE active;
CREATE INDEX idx_raci_assignments_team ON raci_assignments(team_id);

-- 000050: GLPI en la Ticketera, fase 1 (10d.1, spec/18): tickets de GLPI
-- traídos solo para mirar (GLPI manda en ellos).
ALTER TABLE tickets
  ADD COLUMN source TEXT NOT NULL DEFAULT 'app' CHECK (source IN ('app', 'glpi')),
  ADD COLUMN glpi_id INT,
  ADD COLUMN glpi_date_mod TEXT,
  ADD COLUMN glpi_synced_at TIMESTAMPTZ,
  ADD COLUMN glpi_deleted BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN glpi_linked_only BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN glpi_group_id INT,
  ADD COLUMN glpi_group_name TEXT,
  ADD COLUMN glpi_technician TEXT,
  ADD CONSTRAINT chk_tickets_glpi_source CHECK ((source = 'glpi') = (glpi_id IS NOT NULL));
CREATE UNIQUE INDEX uq_tickets_glpi ON tickets(glpi_id) WHERE glpi_id IS NOT NULL;
ALTER TABLE ticket_comments
  ADD COLUMN glpi_id INT,
  ADD COLUMN glpi_kind TEXT CHECK (glpi_kind IN ('followup', 'task', 'solution')),
  ADD COLUMN glpi_time_seconds INT,
  ADD CONSTRAINT chk_ticket_comments_glpi CHECK ((glpi_kind IS NULL) = (glpi_id IS NULL));
CREATE UNIQUE INDEX uq_ticket_comments_glpi ON ticket_comments(ticket_id, glpi_kind, glpi_id) WHERE glpi_id IS NOT NULL;
ALTER TABLE glpi_config
  ADD COLUMN tickets_enabled BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN tickets_every TEXT NOT NULL DEFAULT '5m' CHECK (tickets_every IN ('off', '5m', '15m')),
  ADD COLUMN tickets_since_days INT NOT NULL DEFAULT 90 CHECK (tickets_since_days BETWEEN 1 AND 365),
  ADD COLUMN tickets_cursor TEXT,
  ADD COLUMN ticket_entities JSONB NOT NULL DEFAULT '[]'::jsonb,
  ADD COLUMN group_areas JSONB NOT NULL DEFAULT '{}'::jsonb,
  ADD COLUMN tickets_last_auto_at TIMESTAMPTZ,
  ADD COLUMN tickets_failure_notified_on DATE;
CREATE TABLE glpi_ticket_runs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  trigger TEXT NOT NULL CHECK (trigger IN ('manual', 'auto')),
  user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  first_load BOOLEAN NOT NULL DEFAULT false,
  started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  finished_at TIMESTAMPTZ,
  ok BOOLEAN NOT NULL DEFAULT false,
  created INT NOT NULL DEFAULT 0,
  updated INT NOT NULL DEFAULT 0,
  skipped INT NOT NULL DEFAULT 0,
  deleted INT NOT NULL DEFAULT 0,
  message TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_glpi_ticket_runs_started ON glpi_ticket_runs(started_at DESC);

-- 000051: Gestión CSM (spec/16 §4.4, 9.4).
-- Gestión CSM (spec/16 §4.4, 9.4; diseño aprobado por la CSM y el dueño
-- 2026-10-20, <https://claude.ai/artifact/MkPD5Eipnsgiy95BPQudob>). Las
-- acciones, recordatorios y deadlines son tareas de la Agenda: no hay un motor
-- aparte. Aquí se suma lo que la Agenda no tenía (tipo de acción, tarea clave,
-- ticket), los datos de la cartera, las metas con hitos y las plantillas.

-- Cartera (§4.4.2, §4.4.3): CSM a cargo, inicio del servicio, renovación y,
-- si el contrato lo pide, un objetivo de SLA propio (pregunta 4 del dueño).
ALTER TABLE organizations
  ADD COLUMN csm_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  ADD COLUMN service_start_date DATE,
  ADD COLUMN renewal_date DATE,
  ADD COLUMN sla_target INT CHECK (sla_target BETWEEN 50 AND 100);

-- Acciones (§4.4.1, §4.4.6): tipo (Reunión, Comité y Contacto cuentan como
-- contacto con el cliente), tarea clave (su atraso baja la salud) y el
-- ticket al que le da seguimiento.
ALTER TABLE agenda_tasks
  ADD COLUMN action_kind TEXT CHECK (action_kind IN ('meeting', 'committee', 'contact', 'report', 'other')),
  ADD COLUMN is_key BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN ticket_id UUID REFERENCES tickets(id) ON DELETE SET NULL;
CREATE INDEX idx_agenda_tasks_ticket ON agenda_tasks(ticket_id) WHERE ticket_id IS NOT NULL;
CREATE INDEX idx_agenda_tasks_org ON agenda_tasks(organization_id) WHERE organization_id IS NOT NULL;

-- Objetivo del SLA (95 %) y desde cuándo se usa la Gestión: los días sin
-- contacto de un cliente se cuentan desde aquí o desde el inicio de su
-- servicio, lo más reciente (§4.4.1), para que el día del corte no queden
-- todos en amarillo.
CREATE TABLE management_settings (
  id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
  sla_target INT NOT NULL DEFAULT 95 CHECK (sla_target BETWEEN 50 AND 100),
  started_on DATE NOT NULL DEFAULT CURRENT_DATE,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO management_settings DEFAULT VALUES;

-- Metas (§4.4.5): de un cliente (con área opcional), de un área o de una
-- persona. El estado se calcula: en curso, en riesgo (a mano o sola), por
-- confirmar (las que cuentan para el bono las confirma la jefatura), cumplida
-- o no cumplida (pasó la fecha).
CREATE TABLE goals (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 200),
  scope TEXT NOT NULL CHECK (scope IN ('client', 'area', 'person')),
  client_id UUID REFERENCES organizations(id) ON DELETE CASCADE,
  area_id UUID REFERENCES areas(id) ON DELETE CASCADE,
  person_user_id UUID REFERENCES users(id) ON DELETE CASCADE,
  -- Responsable: marca los hitos (en las de una persona, la persona).
  owner_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  -- Solo las de una persona: tipo y si cuenta para el bono (la app solo lo
  -- registra; no guarda montos ni calcula el bono).
  kind TEXT CHECK (kind IN ('certification', 'action', 'other')),
  -- Escalón (000058: también terciaria).
  bonus_rank TEXT CHECK (bonus_rank IN ('primary', 'secondary', 'tertiary')),
  due_date DATE NOT NULL,
  -- Plazo en días hábiles desde que se creó (si se dio así).
  estimate_biz_days INT CHECK (estimate_biz_days BETWEEN 1 AND 500),
  -- 000062: la CSM valida la certificación (antes se adjuntaba el certificado).
  validation_required BOOLEAN NOT NULL DEFAULT false,
  manual_risk BOOLEAN NOT NULL DEFAULT false,
  completed_at TIMESTAMPTZ,
  completed_by UUID REFERENCES users(id) ON DELETE SET NULL,
  -- Bono: la jefatura confirma antes de darla por cumplida (pregunta 6).
  confirmed_at TIMESTAMPTZ,
  confirmed_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- Alguien sin cuenta (000057): nombre y correo, solo como registro. Un
  -- trigger sobre users (link_goals_to_user) pasa la meta a la cuenta que se
  -- cree con ese correo.
  person_name TEXT CHECK (length(trim(person_name)) BETWEEN 1 AND 120),
  person_email TEXT CHECK (length(person_email) BETWEEN 3 AND 254),
  -- 000058: no lograda (la jefatura, con el motivo) o no hace falta (la
  -- regla de la persona); lograda sigue siendo completed_at/confirmed_at.
  outcome TEXT CHECK (outcome IN ('not_achieved', 'not_needed')),
  outcome_reason TEXT CHECK (length(outcome_reason) <= 300),
  outcome_at TIMESTAMPTZ,
  outcome_by UUID REFERENCES users(id) ON DELETE SET NULL,
  validated_at TIMESTAMPTZ,
  validated_by UUID REFERENCES users(id) ON DELETE SET NULL,
  CONSTRAINT chk_goal_scope CHECK (
    (scope = 'client' AND client_id IS NOT NULL AND person_user_id IS NULL AND person_email IS NULL) OR
    (scope = 'area' AND area_id IS NOT NULL AND client_id IS NULL AND person_user_id IS NULL AND person_email IS NULL) OR
    (scope = 'person' AND client_id IS NULL AND area_id IS NULL AND
      ((person_user_id IS NOT NULL AND person_name IS NULL AND person_email IS NULL) OR
       (person_user_id IS NULL AND person_name IS NOT NULL AND person_email IS NOT NULL)))),
  CONSTRAINT chk_goal_person_fields CHECK (scope = 'person' OR (kind IS NULL AND bonus_rank IS NULL))
);
CREATE INDEX idx_goals_client ON goals(client_id) WHERE client_id IS NOT NULL;
CREATE INDEX idx_goals_person ON goals(person_user_id) WHERE person_user_id IS NOT NULL;
CREATE INDEX idx_goals_person_email ON goals (lower(person_email)) WHERE person_email IS NOT NULL;

-- La regla de las metas de cada persona (000058); sin fila = «Todas cuentan».
CREATE TABLE goal_person_rules (
  user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  rule TEXT NOT NULL CHECK (rule IN ('any', 'primary', 'secondary')),
  updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Hitos: se marcan a mano o, enlazados a un ticket o a una tarea de la
-- Agenda, solos cuando el ticket se resuelve o la tarea se hace (y se
-- desmarcan si el ticket se reabre). done_by_name: quién lo cumplió tal como
-- se muestra («Camila» o el técnico de GLPI).
CREATE TABLE goal_milestones (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  goal_id UUID NOT NULL REFERENCES goals(id) ON DELETE CASCADE,
  position INT NOT NULL DEFAULT 0,
  name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 200),
  ticket_id UUID REFERENCES tickets(id) ON DELETE SET NULL,
  agenda_task_id UUID REFERENCES agenda_tasks(id) ON DELETE SET NULL,
  done_at TIMESTAMPTZ,
  done_by UUID REFERENCES users(id) ON DELETE SET NULL,
  done_by_name TEXT,
  done_source TEXT CHECK (done_source IN ('manual', 'ticket', 'task')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT chk_goal_milestone_link CHECK (ticket_id IS NULL OR agenda_task_id IS NULL)
);
CREATE INDEX idx_goal_milestones_goal ON goal_milestones(goal_id, position);
CREATE INDEX idx_goal_milestones_ticket ON goal_milestones(ticket_id) WHERE ticket_id IS NOT NULL;
CREATE INDEX idx_goal_milestones_task ON goal_milestones(agenda_task_id) WHERE agenda_task_id IS NOT NULL;

-- Historial de la meta (y su parte de la línea de tiempo del cliente).
CREATE TABLE goal_events (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  goal_id UUID NOT NULL REFERENCES goals(id) ON DELETE CASCADE,
  text TEXT NOT NULL,
  user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_goal_events_goal ON goal_events(goal_id, created_at DESC);

-- goal_evidence (el certificado adjunto) se quitó en la 000062.

-- Plantillas (playbooks): acciones con quién y cuándo, relativas a una
-- fecha: el día que se aplica, una fecha que se elige (la reunión) o la
-- renovación del cliente. Al aplicarla se crean tareas normales de la Agenda.
CREATE TABLE playbooks (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 120),
  description TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 300),
  anchor TEXT NOT NULL CHECK (anchor IN ('apply', 'date', 'renewal')),
  -- Las que vienen con la app (las pantallas las ofrecen por nombre).
  system_key TEXT UNIQUE CHECK (system_key IN ('onboarding', 'qbr', 'renewal')),
  active BOOLEAN NOT NULL DEFAULT true,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Una acción de la plantilla. assignee: el CSM a cargo del cliente, un
-- nivel de un área o una guardia. offset: cuántos días antes (negativo) o
-- después de la fecha; hábiles o corridos («90 días antes» de la renovación).
CREATE TABLE playbook_items (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  playbook_id UUID NOT NULL REFERENCES playbooks(id) ON DELETE CASCADE,
  position INT NOT NULL DEFAULT 0,
  name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 200),
  action_kind TEXT CHECK (action_kind IN ('meeting', 'committee', 'contact', 'report', 'other')),
  is_key BOOLEAN NOT NULL DEFAULT false,
  assignee TEXT NOT NULL CHECK (assignee IN ('csm', 'level', 'guard')),
  area_id UUID REFERENCES areas(id) ON DELETE CASCADE,
  level_id UUID REFERENCES levels(id) ON DELETE CASCADE,
  team_id UUID REFERENCES teams(id) ON DELETE CASCADE,
  offset_days INT NOT NULL DEFAULT 0 CHECK (offset_days BETWEEN -400 AND 400),
  offset_unit TEXT NOT NULL DEFAULT 'biz' CHECK (offset_unit IN ('biz', 'cal')),
  CONSTRAINT chk_playbook_item_assignee CHECK (
    (assignee = 'csm') OR
    (assignee = 'level' AND area_id IS NOT NULL AND level_id IS NOT NULL) OR
    (assignee = 'guard' AND team_id IS NOT NULL))
);
CREATE INDEX idx_playbook_items_playbook ON playbook_items(playbook_id, position);

-- Cada vez que se aplicó una plantilla a un cliente, y las tareas que creó.
CREATE TABLE playbook_applications (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  playbook_id UUID NOT NULL REFERENCES playbooks(id) ON DELETE CASCADE,
  client_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
  anchor_date DATE NOT NULL,
  applied_by UUID REFERENCES users(id) ON DELETE SET NULL,
  applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_playbook_applications_client ON playbook_applications(client_id, applied_at DESC);
ALTER TABLE agenda_tasks ADD COLUMN playbook_application_id UUID REFERENCES playbook_applications(id) ON DELETE SET NULL;

-- 000052: reenvío de eventos a un SIEM y API de integraciones (spec/19).
CREATE TABLE forward_destinations (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,
  enabled BOOLEAN NOT NULL DEFAULT false,
  transport TEXT NOT NULL CHECK (transport IN ('udp', 'tcp', 'tls', 'http')),
  host TEXT,
  port INT CHECK (port BETWEEN 1 AND 65535),
  url TEXT,
  format TEXT NOT NULL DEFAULT 'json' CHECK (format IN ('json', 'rfc5424')),
  batch BOOLEAN NOT NULL DEFAULT false,
  send_audit BOOLEAN NOT NULL DEFAULT true,
  audit_level TEXT NOT NULL DEFAULT 'info' CHECK (audit_level IN ('info', 'warn', 'error')),
  send_entries BOOLEAN NOT NULL DEFAULT false,
  send_escalation BOOLEAN NOT NULL DEFAULT false,
  send_tickets BOOLEAN NOT NULL DEFAULT false,
  ca_cert TEXT,
  client_cert TEXT,
  client_key_encrypted TEXT,
  header_names TEXT[] NOT NULL DEFAULT '{}',
  headers_encrypted TEXT,
  cursor_id BIGINT NOT NULL DEFAULT 0,
  lease_until TIMESTAMPTZ,
  lease_owner TEXT,
  next_attempt_at TIMESTAMPTZ,
  failures INT NOT NULL DEFAULT 0,
  failing_since TIMESTAMPTZ,
  down_alerted BOOLEAN NOT NULL DEFAULT false,
  last_sent_at TIMESTAMPTZ,
  last_error TEXT,
  last_error_at TIMESTAMPTZ,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Cola persistente (§3.3): cada evento queda aquí al registrarse; los
-- destinos avanzan su cursor. Se purga lo que ya pasaron todos y lo de más
-- de 7 días.
CREATE TABLE forward_outbox (
  id BIGSERIAL PRIMARY KEY,
  grp TEXT NOT NULL CHECK (grp IN ('audit', 'entries', 'escalation', 'tickets')),
  level TEXT NOT NULL CHECK (level IN ('info', 'warn', 'error')),
  event TEXT NOT NULL,
  payload JSONB NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_forward_outbox_created ON forward_outbox(created_at);

-- Cifras por día de cada destino: enviados y perdidos (más de 7 días en cola).
CREATE TABLE forward_stats (
  destination_id UUID NOT NULL REFERENCES forward_destinations(id) ON DELETE CASCADE,
  day DATE NOT NULL,
  sent INT NOT NULL DEFAULT 0,
  lost INT NOT NULL DEFAULT 0,
  PRIMARY KEY (destination_id, day)
);

-- Llaves de la API de integraciones (§4.1). La tabla ya existía sin uso:
-- se suman para qué sirve, clientes (NULL = todos), área de los tickets que
-- crea y la revocación.
ALTER TABLE api_keys
  ADD COLUMN description TEXT NOT NULL DEFAULT '',
  ADD COLUMN client_ids UUID[],
  ADD COLUMN area_id UUID REFERENCES areas(id) ON DELETE SET NULL,
  ADD COLUMN revoked_at TIMESTAMPTZ,
  ADD COLUMN revoked_by UUID REFERENCES users(id) ON DELETE SET NULL,
  ADD COLUMN revoke_reason TEXT;
CREATE INDEX idx_api_keys_created_by ON api_keys(created_by);

-- Registro de llamadas (§4.4), 90 días; incluye las de llave inválida.
CREATE TABLE api_key_requests (
  id BIGSERIAL PRIMARY KEY,
  api_key_id UUID REFERENCES api_keys(id) ON DELETE CASCADE,
  key_prefix TEXT,
  method TEXT NOT NULL,
  path TEXT NOT NULL,
  scope TEXT,
  status INT NOT NULL,
  latency_ms INT NOT NULL,
  ip TEXT,
  note TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_api_key_requests_key ON api_key_requests(api_key_id, created_at DESC);
CREATE INDEX idx_api_key_requests_created ON api_key_requests(created_at);

-- Reintentos seguros (Idempotency-Key), 24 horas. status 0 = en curso.
CREATE TABLE api_idempotency (
  api_key_id UUID NOT NULL REFERENCES api_keys(id) ON DELETE CASCADE,
  idem_key TEXT NOT NULL,
  request_hash TEXT NOT NULL,
  status INT NOT NULL DEFAULT 0,
  body BYTEA,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (api_key_id, idem_key)
);
CREATE INDEX idx_api_idempotency_created ON api_idempotency(created_at);

-- Marca «API · nombre de la llave» en lo que crea una llave.
ALTER TABLE entries
  ADD COLUMN api_key_id UUID REFERENCES api_keys(id) ON DELETE SET NULL,
  ADD COLUMN api_key_name TEXT;
ALTER TABLE tickets
  ADD COLUMN api_key_id UUID REFERENCES api_keys(id) ON DELETE SET NULL,
  ADD COLUMN api_key_name TEXT;

-- 000053: seguimiento de entradas de la Bitácora (10j).
ALTER TABLE entries
  ADD COLUMN follow_up_open BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN follow_up_closed_at TIMESTAMPTZ,
  ADD COLUMN follow_up_closed_by UUID REFERENCES users(id) ON DELETE SET NULL,
  ADD COLUMN follow_up_close_note TEXT;
CREATE INDEX idx_entries_follow_up_open ON entries(created_at DESC) WHERE follow_up_open;
CREATE INDEX idx_entry_comments_fulltext ON entry_comments USING GIN(to_tsvector('spanish', comment));

-- 000054: GLPI en la Ticketera, fase 2 (10d.2, spec/18 §4).
ALTER TABLE glpi_config
  ADD COLUMN write_enabled BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN write_token_encrypted TEXT,
  ADD COLUMN write_default_type INT NOT NULL DEFAULT 1 CHECK (write_default_type IN (1, 2)),
  ADD COLUMN client_entities JSONB NOT NULL DEFAULT '{}'::jsonb,
  ADD COLUMN area_groups JSONB NOT NULL DEFAULT '{}'::jsonb,
  ADD COLUMN write_failure_notified_on DATE;
ALTER TABLE tickets
  ADD COLUMN glpi_copy_id INT,
  ADD COLUMN glpi_copy_date_mod TEXT,
  ADD COLUMN glpi_copy_synced_at TIMESTAMPTZ;
CREATE UNIQUE INDEX uq_tickets_glpi_copy ON tickets(glpi_copy_id) WHERE glpi_copy_id IS NOT NULL;
ALTER TABLE ticket_comments
  ADD COLUMN glpi_push_state TEXT CHECK (glpi_push_state IN ('queued', 'sent', 'failed')),
  ADD COLUMN glpi_push_error TEXT;
ALTER TABLE entry_comments
  ADD COLUMN glpi_followup_id INT,
  ADD COLUMN glpi_push_state TEXT CHECK (glpi_push_state IN ('queued', 'sent', 'failed')),
  ADD COLUMN glpi_push_error TEXT;
CREATE TABLE glpi_outbox (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  kind TEXT NOT NULL CHECK (kind IN ('followup', 'solve', 'close', 'reopen')),
  glpi_ticket_id INT NOT NULL,
  ticket_id UUID REFERENCES tickets(id) ON DELETE CASCADE,
  ticket_comment_id UUID REFERENCES ticket_comments(id) ON DELETE CASCADE,
  entry_id UUID REFERENCES entries(id) ON DELETE CASCADE,
  entry_comment_id UUID REFERENCES entry_comments(id) ON DELETE CASCADE,
  content TEXT NOT NULL DEFAULT '',
  is_private BOOLEAN NOT NULL DEFAULT true,
  state TEXT NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'sent', 'failed')),
  attempts INT NOT NULL DEFAULT 0,
  next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  locked_until TIMESTAMPTZ,
  last_attempt_at TIMESTAMPTZ,
  last_error TEXT,
  glpi_item_id INT,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  done_at TIMESTAMPTZ
);
CREATE INDEX idx_glpi_outbox_due ON glpi_outbox(next_attempt_at) WHERE state = 'queued';
CREATE INDEX idx_glpi_outbox_created ON glpi_outbox(created_at DESC);

-- 000055: avisos de vencimiento de las metas (9.4).
CREATE TABLE goal_alerts (
  goal_id UUID NOT NULL REFERENCES goals(id) ON DELETE CASCADE,
  alert TEXT NOT NULL,
  sent_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (goal_id, alert)
);

-- 000056: notas internas del CSM (spec/16 §4.7.1).
CREATE TABLE client_notes (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  client_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
  author_id UUID REFERENCES users(id) ON DELETE SET NULL,
  author_name TEXT NOT NULL,
  content TEXT NOT NULL CHECK (length(trim(content)) BETWEEN 1 AND 5000),
  pinned BOOLEAN NOT NULL DEFAULT false,
  pinned_by UUID REFERENCES users(id) ON DELETE SET NULL,
  pinned_at TIMESTAMPTZ,
  edited_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_client_notes_client ON client_notes(client_id, pinned DESC, created_at DESC);

-- 000060: departamentos (spec/16 §3.5.1).
CREATE TABLE departments (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL CHECK (length(trim(name)) > 0),
  sort_order INT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_departments_name ON departments(lower(name));

ALTER TABLE areas
  ADD COLUMN department_id UUID REFERENCES departments(id) ON DELETE SET NULL,
  ADD COLUMN shares_team BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX idx_areas_department ON areas(department_id);

ALTER TABLE permission_groups
  ADD COLUMN department_id UUID UNIQUE REFERENCES departments(id) ON DELETE CASCADE;

CREATE TABLE management_scopes (
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  department_id UUID REFERENCES departments(id) ON DELETE CASCADE,
  area_id UUID REFERENCES areas(id) ON DELETE CASCADE,
  CHECK ((department_id IS NULL) <> (area_id IS NULL))
);
CREATE UNIQUE INDEX idx_management_scopes_dept ON management_scopes(user_id, department_id) WHERE department_id IS NOT NULL;
CREATE UNIQUE INDEX idx_management_scopes_area ON management_scopes(user_id, area_id) WHERE area_id IS NOT NULL;

-- 000061: grupos de equipos (inventario, pedido del dueño 2026-10-23).
CREATE TABLE asset_groups (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL CHECK (length(trim(name)) > 0),
  area_id UUID NOT NULL REFERENCES areas(id) ON DELETE RESTRICT,
  territorial_unit_id UUID REFERENCES territorial_units(id) ON DELETE SET NULL,
  address TEXT,
  latitude NUMERIC(9,6),
  longitude NUMERIC(9,6),
  rack TEXT,
  -- El cliente dueño de lo que hay en el grupo (opcional): sus equipos sin
  -- cliente lo toman.
  client_id UUID REFERENCES organizations(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT chk_asset_groups_lat CHECK (latitude IS NULL OR latitude BETWEEN -90 AND 90),
  CONSTRAINT chk_asset_groups_lng CHECK (longitude IS NULL OR longitude BETWEEN -180 AND 180),
  CONSTRAINT chk_asset_groups_coords CHECK ((latitude IS NULL) = (longitude IS NULL))
);
CREATE UNIQUE INDEX idx_asset_groups_name ON asset_groups(lower(name));

ALTER TABLE assets ADD COLUMN group_id UUID REFERENCES asset_groups(id) ON DELETE SET NULL;
CREATE INDEX idx_assets_group ON assets(group_id) WHERE group_id IS NOT NULL;

-- Mapa → capa Equipos: lo que afecta a cada equipo (tickets abiertos y
-- entradas de incidente de la Bitácora).
CREATE INDEX IF NOT EXISTS idx_tickets_asset ON tickets(asset_id) WHERE asset_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_entries_asset ON entries(asset_id, created_at DESC) WHERE asset_id IS NOT NULL;

-- 000063: complementos que agregan funciones a la app (10i, spec/11 §12).
ALTER TABLE complements
  ADD COLUMN manifest JSONB NOT NULL DEFAULT '{}',
  ADD COLUMN approved TEXT[] NOT NULL DEFAULT '{}',
  ADD COLUMN is_house BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN settings JSONB NOT NULL DEFAULT '{}',
  ADD COLUMN secrets_encrypted TEXT,
  ADD COLUMN integration_key_encrypted TEXT,
  ADD COLUMN hook_secret_encrypted TEXT;

-- La llave de la API de integraciones de un complemento con servidor
-- (§12.3): se crea al aprobar sus permisos de datos y cae con él.
ALTER TABLE api_keys ADD COLUMN complement_id UUID REFERENCES complements(id) ON DELETE CASCADE;
CREATE UNIQUE INDEX idx_api_keys_complement ON api_keys(complement_id) WHERE complement_id IS NOT NULL AND active;

-- Los ganchos a eventos reutilizan la cola de la 10b: el complemento es un
-- destino HTTP interno más, que recibe solo los eventos aprobados (events),
-- firmados con HMAC. No se muestra en Administración → Integraciones.
ALTER TABLE forward_destinations
  ADD COLUMN complement_id UUID REFERENCES complements(id) ON DELETE CASCADE,
  ADD COLUMN events TEXT[],
  ADD COLUMN hmac_secret_encrypted TEXT;
CREATE UNIQUE INDEX idx_forward_destinations_complement ON forward_destinations(complement_id) WHERE complement_id IS NOT NULL;

-- Tareas programadas aprobadas: la app llama POST <servicio>/hooks/schedule/<nombre>.
-- Un solo nodo la dispara (préstamo de 2 minutos, como el reenvío).
CREATE TABLE complement_schedules (
  complement_id UUID NOT NULL REFERENCES complements(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  next_run_at TIMESTAMPTZ NOT NULL,
  lease_until TIMESTAMPTZ,
  lease_owner TEXT,
  last_run_at TIMESTAMPTZ,
  last_status TEXT,
  PRIMARY KEY (complement_id, name)
);
CREATE INDEX idx_complement_schedules_due ON complement_schedules(next_run_at);

-- Seguimientos que deja un complemento (ADD_NOTE) o una llave de la API:
-- se firman «persona, con <complemento>». En los tickets va en
-- ticket_comments.origin como 'complement:<nombre>'.
ALTER TABLE entry_comments ADD COLUMN via TEXT;

-- Entrar con la cuenta del dominio (pendiente 10k, spec/20; decisiones del
-- dueño 2026-10-26). El directorio solo valida la contraseña: rol, áreas,
-- nivel y grupos siguen siendo de la Bitácora y LDAP nunca los escribe.
-- Va detrás de system_features.ldap.
--
-- Conexión: siempre con TLS (ldaps:// o StartTLS). La contraseña de la cuenta
-- de servicio va cifrada (crypto.Box) y nunca se devuelve. {usuario} en el
-- filtro se reemplaza por lo que se tipeó, escapado (RFC 4515). group_dn:
-- solo entran por LDAP los miembros directos de ese grupo (vacío = todos).
CREATE TABLE ldap_config (
  id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
  url TEXT NOT NULL DEFAULT '',
  start_tls BOOLEAN NOT NULL DEFAULT false,
  verify_tls BOOLEAN NOT NULL DEFAULT true,
  ca_pem TEXT NOT NULL DEFAULT '',
  bind_dn TEXT NOT NULL DEFAULT '',
  bind_password_encrypted TEXT,
  base_dn TEXT NOT NULL DEFAULT '',
  user_filter TEXT NOT NULL DEFAULT '(sAMAccountName={usuario})',
  username_attr TEXT NOT NULL DEFAULT 'sAMAccountName',
  name_attr TEXT NOT NULL DEFAULT 'displayName',
  email_attr TEXT NOT NULL DEFAULT 'mail',
  group_dn TEXT NOT NULL DEFAULT '',
  timeout_seconds INT NOT NULL DEFAULT 8 CHECK (timeout_seconds BETWEEN 2 AND 60),
  last_test_at TIMESTAMPTZ,
  last_test_ok BOOLEAN,
  last_test JSONB,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO ldap_config DEFAULT VALUES;

-- De dónde sale la contraseña de cada cuenta:
--   auto  = si la persona está en el directorio, vale la del dominio (y la
--           cuenta pasa a ldap la primera vez que entra); si no, la local.
--   ldap  = ya se vinculó (ldap_dn): solo vale la del dominio.
--   local = solo la de la Bitácora, nunca se vincula (el admin de emergencia).
-- El admin del setup y el de .env nacen local.
ALTER TABLE users
  ADD COLUMN auth_source TEXT NOT NULL DEFAULT 'auto' CHECK (auth_source IN ('auto', 'ldap', 'local')),
  ADD COLUMN ldap_dn TEXT,
  ADD CONSTRAINT chk_users_ldap_dn CHECK ((auth_source = 'ldap') = (ldap_dn IS NOT NULL));
CREATE UNIQUE INDEX uq_users_ldap_dn ON users(lower(ldap_dn)) WHERE ldap_dn IS NOT NULL;

INSERT INTO system_features (code, name, description) VALUES
  ('ldap', 'Entrar con la cuenta del dominio', 'Valida la contraseña contra el LDAP / Active Directory (Administración → LDAP). Las áreas se siguen manejando en la Bitácora.')
ON CONFLICT (code) DO NOTHING;

-- Entrar con el directorio caído (dueño, 2026-12-15): hash de la última
-- contraseña del dominio que el directorio aceptó. Solo se usa si el
-- directorio no responde, y por un tiempo limitado (auth_ldap.go).
ALTER TABLE users
  ADD COLUMN ldap_password_hash TEXT,
  ADD COLUMN ldap_password_verified_at TIMESTAMPTZ;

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

CREATE TABLE privacy_acceptances (
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  -- Año y mes del texto aceptado (PRIVACY_VERSION en el login).
  version TEXT NOT NULL,
  accepted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, version)
);

-- Decisiones del dueño (2026-12-16): código para reinstalar tras una purga y
-- cuánto se guardan los datos.
ALTER TABLE app_config
  -- SHA-256 del código que pide el asistente inicial después de una purga
  -- (NULL: instalación nueva, no lo pide).
  ADD COLUMN setup_code_hash TEXT,
  -- Años que se guardan; NULL = sin límite.
  ADD COLUMN audit_retention_years SMALLINT DEFAULT 1 CHECK (audit_retention_years BETWEEN 1 AND 20),
  ADD COLUMN entries_retention_years SMALLINT CHECK (entries_retention_years BETWEEN 3 AND 20),
  ADD COLUMN tickets_retention_years SMALLINT CHECK (tickets_retention_years BETWEEN 3 AND 20),
  -- Nunca se usó: lo reemplaza audit_retention_years.
  DROP COLUMN audit_ttl_days;

-- Logo de cada organización (para reconocer al cliente de un vistazo). Tabla
-- aparte: organizations se lee entera en muchos lados y el logo pesaría en
-- cada listado. Va en Postgres, como el de la marca: los respaldos lo llevan.
CREATE TABLE organization_logos (
  organization_id UUID PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
  logo BYTEA NOT NULL CHECK (octet_length(logo) <= 524288),
  logo_type TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Tipo de contacto, como en el legacy: una persona o una lista de correo.
-- El ETL lo había dejado solo en las notas: "Lista de correo (legacy)." al
-- inicio (directorio) o "· lista de correo." (contactos de escalamiento).
-- Aquí pasa a ser el dato y se quita la línea automática del directorio.
ALTER TABLE contacts ADD COLUMN kind TEXT NOT NULL DEFAULT 'person' CHECK (kind IN ('person', 'list'));
UPDATE contacts SET kind = 'list',
  notes = NULLIF(btrim(regexp_replace(notes, '^Lista de correo \(legacy\)\.\s*', ''), E' \n'), '')
WHERE notes LIKE 'Lista de correo (legacy).%' OR notes LIKE '%· lista de correo.%';

-- Historial de ediciones de una entrada: lo que decía antes de cada cambio,
-- quién la editó y si lo hizo un super admin. El tope (2) se cuenta aquí.
CREATE TABLE entry_edits (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  entry_id UUID NOT NULL REFERENCES entries(id) ON DELETE CASCADE,
  editor_id UUID NOT NULL REFERENCES users(id),
  by_super_admin BOOLEAN NOT NULL DEFAULT false,
  content_before TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_entry_edits_entry ON entry_edits(entry_id, created_at);

-- ===== 000080: aislamiento por departamento, base =====
-- Alcance de la CSM explícito: una fila sin departamento ni área es «todo».
ALTER TABLE management_scopes DROP CONSTRAINT management_scopes_check;
ALTER TABLE management_scopes ADD CONSTRAINT management_scopes_one_target CHECK (department_id IS NULL OR area_id IS NULL);
CREATE UNIQUE INDEX idx_management_scopes_all ON management_scopes(user_id) WHERE department_id IS NULL AND area_id IS NULL;

-- Clientes y departamentos: de todos o de los que lo atienden.
ALTER TABLE organizations ADD COLUMN all_departments BOOLEAN NOT NULL DEFAULT true;

CREATE TABLE organization_departments (
  organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
  department_id UUID NOT NULL REFERENCES departments(id) ON DELETE CASCADE,
  PRIMARY KEY (organization_id, department_id)
);
CREATE INDEX idx_organization_departments_department ON organization_departments(department_id);

-- ===== 000081: escalamiento por departamento =====
-- Áreas marcadas de cada política: la ven además de su área dueña (un trigger
-- marca SOC y NOC en las de esas dos áreas).
CREATE TABLE escalation_policy_areas (
  policy_id UUID NOT NULL REFERENCES escalation_policies(id) ON DELETE CASCADE,
  area_id UUID NOT NULL REFERENCES areas(id) ON DELETE CASCADE,
  PRIMARY KEY (policy_id, area_id)
);
CREATE INDEX idx_escalation_policy_areas_area ON escalation_policy_areas(area_id);

-- Incidentes, pools y RACI con área dueña (se ven dentro de su departamento).
ALTER TABLE escalation_incidents
  ADD COLUMN area_id UUID NOT NULL DEFAULT 'a0000000-0000-4000-8000-000000000001' REFERENCES areas(id) ON DELETE RESTRICT;
CREATE INDEX idx_escalation_incidents_area ON escalation_incidents(area_id);
ALTER TABLE escalation_pools
  ADD COLUMN area_id UUID NOT NULL DEFAULT 'a0000000-0000-4000-8000-000000000001' REFERENCES areas(id) ON DELETE RESTRICT;
CREATE INDEX idx_escalation_pools_area ON escalation_pools(area_id);
ALTER TABLE raci_activities
  ADD COLUMN area_id UUID NOT NULL DEFAULT 'a0000000-0000-4000-8000-000000000001' REFERENCES areas(id) ON DELETE RESTRICT;
CREATE INDEX idx_raci_activities_area ON raci_activities(area_id);

-- ===== 000082: turnos y reportes por departamento =====
-- Turnos y reportes enviados con área dueña; los checklists y cierres toman la
-- de su turno.
ALTER TABLE work_shifts
  ADD COLUMN area_id UUID NOT NULL DEFAULT 'a0000000-0000-4000-8000-000000000001' REFERENCES areas(id) ON DELETE RESTRICT;
CREATE INDEX idx_work_shifts_area ON work_shifts(area_id);
ALTER TABLE report_history
  ADD COLUMN area_id UUID NOT NULL DEFAULT 'a0000000-0000-4000-8000-000000000001' REFERENCES areas(id) ON DELETE RESTRICT;
CREATE INDEX idx_report_history_area ON report_history(area_id, created_at DESC);

-- ===== 000083: admin de departamento y pizarrón por departamento =====
CREATE TABLE department_admins (
  department_id UUID NOT NULL REFERENCES departments(id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  PRIMARY KEY (department_id, user_id)
);
CREATE INDEX idx_department_admins_user ON department_admins(user_id);

CREATE TABLE department_notes (
  department_id UUID PRIMARY KEY REFERENCES departments(id) ON DELETE CASCADE,
  content TEXT NOT NULL DEFAULT '',
  last_edited_by UUID REFERENCES users(id) ON DELETE SET NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
