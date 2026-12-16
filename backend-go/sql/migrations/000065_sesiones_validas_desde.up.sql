-- Cambiar la contraseña cierra las demás sesiones: un token emitido antes de
-- esta marca deja de valer. NULL = nunca la cambió (valen todos).
ALTER TABLE users ADD COLUMN sessions_valid_from TIMESTAMPTZ;
