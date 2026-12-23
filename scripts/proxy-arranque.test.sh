#!/bin/sh
# Prueba la imagen del proxy (proxy/Dockerfile) tal como se publica: corre su
# arranque con «caddy validate» en vez de «caddy run», para cada modo de
# HTTPS_MODE y los errores que debe atajar. Necesita docker y openssl.
# Uso, desde la raíz del repo: sh scripts/proxy-arranque.test.sh
set -eu
export MSYS_NO_PATHCONV=1 # Git Bash en Windows: no tocar las rutas de -v

imagen=bitacora-ops-proxy:prueba
docker build -q -f proxy/Dockerfile -t "$imagen" . >/dev/null
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
mkdir "$dir/con" "$dir/sin"
# Reemplaza a caddy: muestra qué bloques eligió el arranque y valida en vez de levantar.
printf '#!/bin/sh\necho "elegido: $CADDY_HTTP $CADDY_HTTPS"\nshift\nexec /usr/bin/caddy validate "$@"\n' > "$dir/caddy"
(cd "$dir/con" && openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=prueba" \
	-keyout key.pem -out cert.pem 2>/dev/null)
host=$(cd "$dir" && { pwd -W 2>/dev/null || pwd; })

fallas=0
revisa() { # <nombre> <exit esperado> <texto esperado>
	if [ "$code" = "$2" ] && printf '%s' "$salida" | grep -qF -- "$3"; then
		echo "ok   $1"
	else
		echo "FALLA $1 (exit $code, esperaba $2 y «$3»):"
		printf '%s\n' "$salida" | sed 's/^/     /'
		fallas=$((fallas + 1))
	fi
}
# caso <nombre> <exit esperado> <texto esperado> <carpeta de certs> <HTTPS_MODE> <app> <complementos>
caso() {
	salida=$(docker run --rm -v "$host:/t:ro" -v "$host/$4:/etc/caddy/certs:ro" \
		-e HTTPS_MODE="$5" -e PUBLIC_BASE_URL="$6" -e COMPLEMENTS_PUBLIC_URL="$7" \
		-e TLS_CERT_FILE=cert.pem -e TLS_KEY_FILE=key.pem \
		-e HTTP_BIND_PORT=8081 -e HTTPS_BIND_PORT=8443 -e COMPLEMENTS_BIND_PORT=8082 -e COMPLEMENTS_HTTPS_BIND_PORT=8444 \
		--entrypoint sh "$imagen" -c 'mkdir /tmp/b && cp /t/caddy /tmp/b/ && chmod +x /tmp/b/caddy && PATH=/tmp/b:$PATH sh /etc/caddy/arranque.sh' 2>&1) && code=0 || code=$?
	revisa "$@"
}

caso "off por defecto"          0 "elegido: http-app sin-https"      sin ""   http://h:8081  http://h:8082
caso "off valida el Caddyfile"  0 "Valid configuration"              sin ""   http://h:8081  http://h:8082
caso "off con certificado"      0 "queda solo HTTP"                  con off  http://h:8081  http://h:8082
caso "off con URL https avisa"  0 "otro equipo delante"              sin off  https://h:8443 https://h:8444
caso "both"                     0 "elegido: http-app https-app"      con both https://h:8443 https://h:8444
caso "both valida el Caddyfile" 0 "Valid configuration"              con both https://h:8443 https://h:8444
caso "both con app http avisa"  0 "los complementos solo abren"      con BOTH http://h:8081  https://h:8444
caso "only"                     0 "elegido: http-redirige https-app" con only https://h:8443/ https://h:8444
caso "only valida el Caddyfile" 0 "Valid configuration"              con only https://h:8443 https://h:8444
caso "puerto distinto avisa"    0 "usa el puerto 9443"               con only https://h:9443 https://h:8444
caso "puerto implícito 443"     0 "usa el puerto 443,"               con only https://h     https://h:8444
caso "both sin certificado"     1 "necesita el certificado"          sin both https://h:8443 https://h:8444
caso "only sin certificado"     1 "necesita el certificado"          sin only https://h:8443 https://h:8444
caso "only con app http"        1 "necesita PUBLIC_BASE_URL"         con only http://h:8081  https://h:8444
caso "both con complementos http" 1 "bloquea complementos por HTTP"  con both https://h:8443 http://h:8082
caso "modo desconocido"         1 "usa off, both u only"             con si   https://h:8443 https://h:8444
caso "URL sin esquema"          1 "debe empezar con http"            sin off  h:8081         http://h:8082

# docker-compose.produccion.yml usa el Caddyfile.produccion de la imagen (Let's Encrypt).
salida=$(docker run --rm -e PUBLIC_BASE_URL=https://bitacora.example.com -e COMPLEMENTS_PUBLIC_URL=https://complementos.example.com \
	"$imagen" caddy validate --config /etc/caddy/Caddyfile.produccion --adapter caddyfile 2>&1) && code=0 || code=$?
revisa "Caddyfile.produccion válido" 0 "Valid configuration"

[ "$fallas" = 0 ] && echo "proxy-arranque: todo bien" || { echo "proxy-arranque: $fallas casos fallaron"; exit 1; }
