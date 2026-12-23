// Package sql lleva las migraciones dentro del binario: la imagen las trae
// consigo y la app las aplica al arrancar (sin pasos aparte al actualizar).
package sql

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS
