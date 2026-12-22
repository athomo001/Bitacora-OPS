#!/usr/bin/env bash
# Pasa un respaldo del legacy (v1.x) a un respaldo de la 2.0, listo para subir.
# Ver docs/migracion-legacy.md.
#
#   scripts/migrar-legacy.sh <respaldo-legacy.zip>             ensayo: carga, muestra el reporte y lo deshace
#   scripts/migrar-legacy.sh <respaldo-legacy.zip> --generar   además deja el respaldo 2.0 en respaldos/etl-salida/
#
# Variables opcionales:
#   REPORT_HISTORY  skip (por defecto: no migra el historial de informes, pesa cientos de MB por sus
#                   imágenes) | slim (con las imágenes a 640 px) | keep (tal cual)
#   ETL_OUTPUT_PASSPHRASE / LEGACY_BACKUP_PASSPHRASE  frases de los respaldos, si las tienen
#
# Nunca toca la base "bitacora" ni el legacy: trabaja en la base de ensayo bitacora_etl.
# El paso final (subir y restaurar en la 2.0) es manual, desde la pantalla de Respaldos.
set -euo pipefail

ZIP="${1:-}"
ZIP="${ZIP//\\//}" # acepta rutas de Windows con \
MODE="${2:-}"
if [ -z "$ZIP" ] || [ ! -f "$ZIP" ]; then
  echo "Uso: $0 <respaldo-legacy.zip> [--generar]" >&2
  exit 2
fi
if [ -n "$MODE" ] && [ "$MODE" != "--generar" ]; then
  echo "Opción desconocida: $MODE (solo --generar)" >&2
  exit 2
fi
case "$ZIP" in
  *.zip | *.json) ;;
  *) echo "El respaldo debe ser el ZIP del legacy (o su data.json)" >&2; exit 2 ;;
esac

ZIP="$(cd "$(dirname "$ZIP")" && pwd)/$(basename "$ZIP")" # ruta absoluta, antes de cambiar de carpeta
cd "$(dirname "$0")/.."

# Los respaldos tienen datos personales: nunca dentro de una carpeta que git vea.
if git ls-files --error-unmatch "$ZIP" >/dev/null 2>&1; then
  echo "Ese respaldo está dentro del repositorio (git lo sigue). Sácalo de ahí antes de seguir." >&2
  exit 1
fi

set -a
# shellcheck disable=SC1091
. ./.env
set +a
: "${POSTGRES_PASSWORD:?falta POSTGRES_PASSWORD en .env}"
: "${APP_ENCRYPTION_KEY:?falta APP_ENCRYPTION_KEY en .env (debe ser la MISMA de la instalación donde se va a restaurar)}"
REPORT_HISTORY="${REPORT_HISTORY:-skip}"
DB_URL="postgres://bitacora:${POSTGRES_PASSWORD}@127.0.0.1:25432/${ETL_DB_NAME:-bitacora_etl}?sslmode=disable"

echo "== 1/3 Base de ensayo vacía y migrada"
scripts/etl-reset.sh

cd backend-go
ZIP_ABS="$ZIP"
REPORT="${TMPDIR:-/tmp}/etl-reporte-$(date +%Y%m%d-%H%M%S).json"

if [ "$MODE" = "--generar" ]; then
  OUT="../respaldos/etl-salida"
  mkdir -p "$OUT"
  echo "== 2/3 Carga real en la base de ensayo y respaldo 2.0 en respaldos/etl-salida/"
  go run ./cmd/legacy-etl -backup "$ZIP_ABS" -database-url "$DB_URL" -report-history "$REPORT_HISTORY" -report "$REPORT" -output-dir "$OUT"
  echo
  echo "== 3/3 Listo. Para tener los datos viejos en la 2.0:"
  echo "   Administración → Respaldos → arrastra el archivo .enc de respaldos/etl-salida/ → Restaurar · reemplazar"
  echo "   (pide escribir RESTAURAR; reemplaza TODO lo que haya en esa instalación)."
  echo "   La 2.0 destino debe tener la misma APP_ENCRYPTION_KEY que la de este .env."
else
  echo "== 2/3 Ensayo en seco (carga todo y lo deshace)"
  go run ./cmd/legacy-etl -backup "$ZIP_ABS" -database-url "$DB_URL" -report-history "$REPORT_HISTORY" -report "$REPORT" -dry-run
  echo
  echo "== 3/3 Ensayo terminado: nada se guardó. Revisa los descartes (líneas con ·)."
  echo "   Si está bien: $0 $ZIP --generar"
fi
echo "Reporte completo: $REPORT"
