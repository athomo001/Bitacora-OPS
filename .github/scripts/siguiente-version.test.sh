#!/bin/sh
# Prueba de siguiente-version.sh. Uso: sh .github/scripts/siguiente-version.test.sh
set -eu
dir=$(dirname "$0")
fail=0

check() { # check <última> <esperada> <mensajes…>
  last=$1 want=$2; shift 2
  got=$(printf '%s\000' "$@" | sh "$dir/siguiente-version.sh" "$last")
  if [ "$got" != "$want" ]; then
    echo "FALLA: $last + [$*] → $got (esperaba $want)"; fail=1
  fi
}

check v0.0.0 v0.0.1 "fix: algo"
check v0.0.0 v0.1.0 "fix: algo" "feat: otra cosa"
check v1.2.3 v1.2.4 "refactor: orden" "chore: deps"
check v1.2.3 v1.3.0 "feat(ldap): página de contraseñas"
check v1.2.3 v2.0.0 "feat!: cambia la API"
check v1.2.3 v2.0.0 "fix: x

BREAKING CHANGE: se quita /api/viejo"
check v0.4.2 v0.5.0 "feat!: rompe algo antes del 1.0"
check v1.2.3 v1.2.4 "Merge pull request #5" "docs: feat: no cuenta"

[ "$fail" -eq 0 ] && echo "siguiente-version: ok"
exit "$fail"
