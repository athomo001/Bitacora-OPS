# backend-go

Servidor de Bitácora Ops: API REST + eventos en vivo (SSE), frontend embebido, origen aislado de complementos y tareas programadas, todo en **un binario Go**.

| | |
| --- | --- |
| Lenguaje | Go 1.27 |
| HTTP | `net/http` estándar (enrutador de Go 1.22+) |
| Base de datos | PostgreSQL 18 vía `pgx/v5`; consultas tipadas con `sqlc` |
| Migraciones | `golang-migrate` (`sql/migrations/`), se aplican aparte |
| Módulo | `github.com/athomo001/Bitacora-OPS/backend-go` |

## Carpetas

| Ruta | Qué hay |
| --- | --- |
| `cmd/server/` | El servidor. `main.go` arranca y apaga; `app.go` lee el entorno y arma las dependencias; `routes_*.go` registran **todas las rutas** por tema, con su nivel de acceso (`access.go`); `tasks.go` lanza las tareas programadas. |
| `cmd/territorial-seed/` | Genera la semilla territorial de un país ([guía](#semilla-territorial-territorial-seed)). |
| `internal/handler/` | Controladores HTTP por área. |
| `internal/<área>/` | Reglas puras (escalation, rotation, tickets…), seguridad (auth, crypto, ratelimit), correo (mailtpl), respaldos y más. Ver [arquitectura](../docs/arquitectura.md#3-backend-go). |
| `internal/repository/db/` | Código **generado** por `sqlc`. No se edita a mano. |
| `internal/web/dist/browser/` | Frontend compilado que se embebe (lo llena el Dockerfile o `scripts/sync-frontend.sh`). |
| `sql/migrations/` | Migraciones `NNNNNN_nombre.up.sql` / `.down.sql`. |
| `sql/queries/` | Consultas con anotaciones `sqlc`, una por área. |
| `sql/schema/0001_init_schema.sql` | Esquema completo (espejo de las migraciones) del que sale `docs/modelo-de-datos.md` (`cmd/er-docs`). `sqlc` tipa directo desde `sql/migrations`. |

## Comandos

```bash
go test ./...                      # pruebas
go vet ./...                       # análisis estático
gofmt -l .                         # archivos sin formatear
sqlc generate                      # regenerar internal/repository/db tras tocar sql/ (sqlc v1.31.1; sin instalarlo: imagen docker sqlc/sqlc:1.31.1)
go run ./cmd/server                # servidor (requiere variables, ver abajo)
```

Para correr el servidor fuera de Docker:

```bash
../scripts/sync-frontend.sh        # compila Angular y lo deja para embeber
set -a && . ../.env && set +a
DATABASE_URL="postgres://bitacora:${POSTGRES_PASSWORD}@127.0.0.1:25432/bitacora?sslmode=disable" \
HTTP_ADDR=":8090" COMPLEMENTS_ADDR=":8092" \
go run ./cmd/server
```

Variables de entorno: [configuracion.md](../docs/configuracion.md). Rutas: [api.md](../docs/api.md). Recetas (migración, consulta, ruta nueva): [desarrollo.md](../docs/desarrollo.md#3-recetas).

## Imagen Docker

`Dockerfile` (contexto: la raíz del repositorio) hace tres etapas:

1. compila Angular,
2. compila Go con el frontend embebido (`CGO_ENABLED=0`, binario estático),
3. lo copia a `gcr.io/distroless/static-debian13:nonroot`, sin shell y con usuario sin privilegios.

## Semilla territorial: `territorial-seed`

Genera el archivo de territorio (país → regiones → zonas) de cualquier país a partir del dataset abierto [dr5hn/countries-states-cities-database](https://github.com/dr5hn/countries-states-cities-database). El de Chile ya viene en `seed/territorial_units_chile.json`.

```bash
go run ./cmd/territorial-seed -in countries+states+cities.json -country CL -out ../seed/territorial_units_chile.json
```

| Parámetro | Requerido | Descripción |
|
