# Imagen del proxy (ghcr.io/athomo001/bitacora-ops-proxy): Caddy con su
# configuración y el script de arranque adentro, para que en el servidor basten
# docker-compose.yml y .env. Se construye desde la raíz del repo:
#   docker build -f proxy/Dockerfile .
FROM caddy:2-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0

COPY Caddyfile Caddyfile.produccion /etc/caddy/
COPY scripts/proxy-arranque.sh /etc/caddy/arranque.sh

# HTTPS_MODE: off, both u only (ver el script). docker-compose.produccion.yml
# cambia este comando por Caddyfile.produccion (Let's Encrypt).
CMD ["sh", "/etc/caddy/arranque.sh"]
