# Certificados de HTTPS

Copia acá el certificado y su llave en PEM: `cert.pem` y `key.pem`, o los nombres que pongas en `TLS_CERT_FILE` y `TLS_KEY_FILE`. Caddy los usa con `HTTPS_MODE=both` u `only` en el `.env`; con `off` (por defecto) la app queda solo por HTTP aunque estén. Guía: [docs/instalacion.md](../docs/instalacion.md#https-con-un-certificado-propio).

Para usar otra carpeta, pon su ruta en `TLS_DIR` (`.env`). Git ignora los `.pem` y `.key`, así que no se suben al repositorio.
