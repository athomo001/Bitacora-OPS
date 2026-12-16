-- Último intervalo de 30 s cuyo código MFA se usó para entrar: el mismo código
-- no sirve dos veces. NULL = nunca entró con MFA.
ALTER TABLE users ADD COLUMN mfa_last_step BIGINT;
