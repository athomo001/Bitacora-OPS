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
