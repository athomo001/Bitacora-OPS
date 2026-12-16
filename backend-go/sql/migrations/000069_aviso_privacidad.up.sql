-- Quién aceptó el aviso de privacidad, cuándo y qué versión del texto. Antes
-- solo quedaba en el navegador: no había prueba.
CREATE TABLE privacy_acceptances (
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  -- Año y mes del texto aceptado (PRIVACY_VERSION en el login).
  version TEXT NOT NULL,
  accepted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, version)
);
