#!/bin/sh
# Base de prueba desde cero: todas las migraciones en orden y los datos mínimos.
# Uso: DSN=postgres://… sh sql/aplicar_migraciones.sh   (desde backend-go/)
set -eu
for f in sql/migrations/*.up.sql sql/ci_fixture.sql; do
  psql "$DSN" -v ON_ERROR_STOP=1 -q -f "$f"
done
