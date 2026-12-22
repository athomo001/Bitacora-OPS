#!/bin/sh
# Siguiente versión según los commits (Conventional Commits) desde la última.
# Uso: git log --format='%B%x00' v1.2.3..HEAD | sh siguiente-version.sh v1.2.3
#   «tipo!:» o «BREAKING CHANGE:» → mayor (en 0.x, menor: el 1.0.0 se publica a mano)
#   «feat:»                        → menor
#   cualquier otro                 → parche
set -eu

last=${1#v}
major=${last%%.*}
rest=${last#*.}
minor=${rest%%.*}
patch=${rest#*.}

msgs=$(tr '\000' '\n')

if printf '%s\n' "$msgs" | grep -Eq '^[a-z]+(\([^)]*\))?!:|^BREAKING[ -]CHANGE:'; then
  if [ "$major" -eq 0 ]; then
    minor=$((minor + 1)); patch=0
  else
    major=$((major + 1)); minor=0; patch=0
  fi
elif printf '%s\n' "$msgs" | grep -Eq '^feat(\([^)]*\))?:'; then
  minor=$((minor + 1)); patch=0
else
  patch=$((patch + 1))
fi

echo "v$major.$minor.$patch"
