#!/bin/sh
# Arranque del proxy (lo monta docker-compose.yml). Lee HTTPS_MODE del .env,
# revisa que el resto de la configuración calce y elige qué bloques del
# Caddyfile se encienden. Si algo no calza, el proxy no levanta y el motivo
# sale en: docker compose logs bitacora-ops-proxy
#
#   HTTPS_MODE=off   (por defecto) solo HTTP.
#   HTTPS_MODE=both  HTTP y HTTPS a la vez, con el certificado de TLS_DIR.
#   HTTPS_MODE=only  solo HTTPS; los puertos HTTP redirigen a las URL https://.
set -eu

aviso() { echo "bitacora-ops-proxy: AVISO: $*" >&2; }
falla() { echo "bitacora-ops-proxy: ERROR: $*" >&2; exit 1; }

# esquema <url>: http, https o vacío si no es ninguno.
esquema() {
	case $1 in
	https://*) echo https ;;
	http://*) echo http ;;
	*) echo "" ;;
	esac
}

# puerto <url>: el puerto de la URL, o el de su esquema si no lo trae.
puerto() {
	hp=${1#*://}
	hp=${hp%%/*}
	case $hp in
	\[*\]:*) echo "${hp##*:}" ;;
	\[*) [ "$(esquema "$1")" = https ] && echo 443 || echo 80 ;;
	*:*) echo "${hp##*:}" ;;
	*) [ "$(esquema "$1")" = https ] && echo 443 || echo 80 ;;
	esac
}

# revisa_puerto <variable de la URL> <url> <variable del puerto> <puerto publicado>
# Solo avisa: un NAT o un balanceador delante pueden cambiar el puerto a propósito.
revisa_puerto() {
	[ -n "$4" ] || return 0
	p=$(puerto "$2")
	[ "$p" = "$4" ] || aviso "$1 usa el puerto $p, pero $3=$4. Si nada delante del servidor reenvía $p a $4, los enlaces y los complementos no van a abrir."
}

modo=$(printf '%s' "${HTTPS_MODE:-off}" | tr 'A-Z' 'a-z')
app_url=${PUBLIC_BASE_URL:-http://127.0.0.1:8081}
app_url=${app_url%/}
comp_url=${COMPLEMENTS_PUBLIC_URL:-http://127.0.0.1:8082}
comp_url=${comp_url%/}
cert=/etc/caddy/certs/${TLS_CERT_FILE:-cert.pem}
llave=/etc/caddy/certs/${TLS_KEY_FILE:-key.pem}

app=$(esquema "$app_url")
comp=$(esquema "$comp_url")
[ -n "$app" ] || falla "PUBLIC_BASE_URL debe empezar con http:// o https:// (vale «$app_url»)."
[ -n "$comp" ] || falla "COMPLEMENTS_PUBLIC_URL debe empezar con http:// o https:// (vale «$comp_url»)."

case $modo in
off)
	export CADDY_HTTP=http-app CADDY_HTTPS=sin-https
	if [ "$app" = https ] || [ "$comp" = https ]; then
		aviso "HTTPS_MODE=off pero las URL públicas usan https://: este proxy no atiende HTTPS. Está bien solo si otro equipo delante termina el TLS; si no, pon HTTPS_MODE=only o both."
	fi
	if [ -f "$cert" ]; then
		echo "bitacora-ops-proxy: hay un certificado en TLS_DIR, pero HTTPS_MODE=off: queda solo HTTP." >&2
	fi
	;;
both | only)
	[ -r "$cert" ] || falla "HTTPS_MODE=$modo necesita el certificado $cert (TLS_DIR=${TLS_DIR:-./certs}, TLS_CERT_FILE=${TLS_CERT_FILE:-cert.pem}): no existe o no se puede leer."
	[ -r "$llave" ] || falla "HTTPS_MODE=$modo necesita la llave $llave (TLS_DIR=${TLS_DIR:-./certs}, TLS_KEY_FILE=${TLS_KEY_FILE:-key.pem}): no existe o no se puede leer."
	# Una app abierta por HTTPS no puede cargar complementos por HTTP (contenido mixto).
	[ "$comp" = https ] || falla "HTTPS_MODE=$modo necesita COMPLEMENTS_PUBLIC_URL con https:// (por ejemplo https://<host>:${COMPLEMENTS_HTTPS_BIND_PORT:-8444}): el navegador bloquea complementos por HTTP dentro de una página HTTPS."
	export CADDY_HTTPS=https-app
	if [ "$modo" = only ]; then
		[ "$app" = https ] || falla "HTTPS_MODE=only necesita PUBLIC_BASE_URL con https:// (por ejemplo https://<host>:${HTTPS_BIND_PORT:-8443})."
		# El Caddyfile arma la redirección con estas dos, sin la barra final.
		export CADDY_HTTP=http-redirige PUBLIC_BASE_URL="$app_url" COMPLEMENTS_PUBLIC_URL="$comp_url"
	else
		export CADDY_HTTP=http-app
		[ "$app" = https ] || aviso "HTTPS_MODE=both con PUBLIC_BASE_URL en http://: los correos y enlaces llevan la dirección HTTP, y los complementos solo abren desde ella."
	fi
	;;
*)
	falla "HTTPS_MODE vale «${HTTPS_MODE:-}»; usa off, both u only."
	;;
esac

if [ "$app" = https ]; then
	revisa_puerto PUBLIC_BASE_URL "$app_url" HTTPS_BIND_PORT "${HTTPS_BIND_PORT:-}"
else
	revisa_puerto PUBLIC_BASE_URL "$app_url" HTTP_BIND_PORT "${HTTP_BIND_PORT:-}"
fi
if [ "$comp" = https ]; then
	revisa_puerto COMPLEMENTS_PUBLIC_URL "$comp_url" COMPLEMENTS_HTTPS_BIND_PORT "${COMPLEMENTS_HTTPS_BIND_PORT:-}"
else
	revisa_puerto COMPLEMENTS_PUBLIC_URL "$comp_url" COMPLEMENTS_BIND_PORT "${COMPLEMENTS_BIND_PORT:-}"
fi

echo "bitacora-ops-proxy: HTTPS_MODE=$modo (app $app_url, complementos $comp_url)" >&2
exec caddy run --config /etc/caddy/Caddyfile --adapter caddyfile
