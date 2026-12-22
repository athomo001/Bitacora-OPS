-- Botón de patrocinio (como en Kudawiki): la identidad de esta instalación,
-- que el autor firma para quitar el botón, y los intentos fallidos de
-- desbloqueo. Una sola fila; una instalación nueva nace con otra identidad.
CREATE TABLE sponsor (
  id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
  instance_id TEXT NOT NULL CHECK (instance_id ~ '^[0-9a-f]{64}$'),
  unlocked_at TIMESTAMPTZ,
  failed_attempts INTEGER NOT NULL DEFAULT 0,
  locked_until TIMESTAMPTZ
);
-- 64 hexadecimales al azar (gen_random_uuid usa el generador seguro de Postgres).
INSERT INTO sponsor (instance_id) VALUES (replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', ''));
