-- Interruptor general del correo: apagado, nada sale aunque haya servidor guardado.
ALTER TABLE smtp_config ADD COLUMN enabled BOOLEAN NOT NULL DEFAULT true;
