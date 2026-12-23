#!/bin/sh
# Base de prueba desde cero: todas las migraciones en orden y los datos mínimos.
# Uso: DSN=postgres://… sh sql/aplicar_migraciones.sh   (desde backend-go/)
set -eu
for f in sql/migrations/*.up.sql sql/ci_fixture.sql; do
  psql "$DSN" -v ON_ERROR_STOP=1 -q -f "$f"
done
# Registra la versión como lo hace golang-migrate: la app, al arrancar, ve la
# base al día y no intenta crearla de nuevo.
last=$(ls sql/migrations/*.up.sql | tail -n 1)
version=$(basename "$last" | cut -d_ -f1 | sed 's/^0*//')
psql "$DSN" -v ON_ERROR_STOP=1 -q -c "CREATE TABLE IF NOT EXISTS schema_migrations (version bigint NOT NULL PRIMARY KEY, dirty boolean NOT NULL); TRUNCATE schema_migrations; INSERT INTO schema_migrations VALUES ($version, false);"
