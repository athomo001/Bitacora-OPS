# Operación

Tareas de mantenimiento de un servidor con Bitácora Ops: respaldos, actualizaciones, monitoreo y solución de problemas.

- [1. Respaldos](#1-respaldos)
- [2. Restaurar](#2-restaurar)
- [3. Actualizar a una versión nueva](#3-actualizar-a-una-versión-nueva)
- [4. Monitoreo y logs](#4-monitoreo-y-logs)
- [5. Tareas de emergencia](#5-tareas-de-emergencia)
- [6. Problemas comunes](#6-problemas-comunes)

---

## 1. Respaldos

Todo se maneja en **Administración → Respaldos** y queda en la Auditoría.

### Tipos de copia

| Tipo | Qué contiene | Para qué |
| --- | --- | --- |
| **Completa** | Toda la base: datos y configuración. | Recuperarse de un desastre o mover la instalación entera. |
| **Delta operativo** | Solo lo del período elegido: bitácora, tickets (con sus imágenes y resolutores), checklists, cierres y escalamientos. Sin configuración. | Llevar la operación de un servidor a otro (por ejemplo, de un nodo de contingencia al principal). |
| **Exportación** | ZIP de bitácora, checklists, tickets o todo, en formato legible. | Entregar datos a alguien o archivarlos. No sirve para restaurar. |

Al **importar un delta**, lo nuevo se agrega y, si una fila ya existe, queda la versión más reciente. Si los dos servidores crearon tickets distintos con el mismo número, el importado entra con `-C` al final. Lo que apunta a un usuario o cliente que no existe en el destino se salta; la pantalla dice cuántos.

Las copias completas y delta se guardan **comprimidas (zstd) y cifradas**:

- **con frase:** la escribes tú, mínimo 12 caracteres, y sin ella no se abre (las copias anteriores con frases más cortas se siguen abriendo);
- **sin frase:** se cifra con la clave del servidor (`APP_ENCRYPTION_KEY`), y solo ese servidor (o uno con la misma clave) puede abrirla.

> **Para un desastre real usa frase.** Si pierdes el servidor y con él la `APP_ENCRYPTION_KEY`, una copia sin frase no se puede abrir en otro lado.

### Copias automáticas

En *Respaldos → Respaldos automáticos* se configura:

| Opción | Qué hace |
| --- | --- |
| Activados | Enciende o apaga las copias automáticas. |
| Cada (días) / A las | Frecuencia y hora. |
| Conservar (días) | Las copias automáticas más viejas se borran solas. |
| Frase de cifrado | Opcional. Se guarda cifrada. |
| Destino | Disco del servidor, carpeta de red SMB o montaje NFS. |
| Ejecutar prueba ahora | Hace una copia en el momento para comprobar la configuración. |

**Destinos y Docker.** La copia se escribe en una carpeta **dentro del contenedor** `bitacora-ops-app`:

- **Disco del servidor:** `BACKUP_DIR` (en el compose, `/backups` en el volumen `bitacora-backups`). En producción conviene montar una carpeta del servidor ([instalacion.md](instalacion.md#paso-4-publicar-los-puertos-y-guardar-los-respaldos-fuera-del-contenedor)).
- **SMB o NFS:** monta el recurso de red en el servidor, móntalo también en el contenedor (`volumes:`) y escribe esa ruta. La aplicación **no crea** carpetas de red: si la ruta no existe, falla a propósito, para no guardar en el disco local creyendo que va al NAS.

### Copia de la base con PostgreSQL (opcional, complementaria)

Una copia a nivel de base, independiente de la aplicación:

```bash
docker compose exec -T bitacora-ops-db pg_dump -U bitacora -Fc bitacora > respaldo-$(date +%F).dump
```

Se restaura con `pg_restore` sobre una base vacía. Úsala además de las copias de la aplicación, no en vez de ellas.

---

## 2. Restaurar

Desde *Respaldos → Historial*, en la copia elegida:

| Acción | Qué hace |
| --- | --- |
| **Validar** | Abre la copia (pide la frase si la tiene) y comprueba que esté sana, sin tocar nada. |
| **Descargar** | Baja el archivo `.enc`. |
| **Restaurar · combinar** (`merge`) | Agrega lo que falta y no borra nada. |
| **Restaurar · reemplazar** (`replace`) | Deja la base **igual que la copia**. Hay que escribir `RESTAURAR` para confirmar. **Antes, el sistema saca solo una copia de seguridad del estado actual.** |
| **Subir** | Sube un `.enc` de otro servidor. Se descifra con la frase para comprobarlo y queda en el historial como "Subido", listo para restaurar. |

```mermaid
flowchart LR
    A[Elegir copia] --> B{¿Tiene frase?}
    B -- Sí --> C[Escribir frase]
    B -- No --> D[Validar]
    C --> D
    D --> E{Modo}
    E -- combinar --> F[Agrega lo que falta]
    E -- reemplazar --> G["Escribir RESTAURAR"]
    G --> H[Copia de seguridad automática]
    H --> I[Base igual a la copia]
```

### Purgar (solo ambientes de prueba)

Borra todo y deja el sistema como recién instalado. Requiere dos cosas:

1. Encender **"Permitir purga"** en *Administración → Funcionalidades*.
2. Escribir la frase exacta **`PURGAR TODO`**.

Después vuelve el asistente `/setup`, que pide el **código** que muestra la pantalla al purgar: guárdalo. Si se pierde, define `BOOTSTRAP_ADMIN_*` y reinicia. Si ya estaba definido, el admin se crea solo, sin código.

---

## 3. Actualizar a una versión nueva

> [!IMPORTANT]
> **Si vienes de una versión anterior al 2026-12-23: los departamentos ya no comparten información** (migraciones `000080` a `000083`). Antes de actualizar, lee [qué ve cada uno](guia-de-uso.md#departamentos-qué-ve-cada-uno) y revisa la lista de abajo. Después de actualizar:
>
> 1. **Arma los departamentos** en *Administración → Áreas y niveles*. Un área sin departamento no comparte con nadie: si SOC y NOC tienen que ver los mismos turnos, escalamientos y checklists, ponlas en el mismo departamento.
> 2. **Ubica a todos en un área.** Quien no tiene áreas ya no ve tickets (salvo los que creó), inventario ni agenda. *Usuarios y grupos* lo marca con **Sin área**.
> 3. **Revisa el alcance de las CSM.** Las que no tenían alcance quedaron con «todo» para que nadie pierda acceso; acótalas en la pestaña **CSM** de cada departamento.
> 4. **Revisa qué departamentos atienden a cada cliente** (*Catálogos → Organizaciones*, columna Departamentos). Por defecto, todos.
> 5. **Lo que ya existía quedó en SOC**: incidentes, pools y RACI de escalamiento, turnos de trabajo (con sus checklists y cierres), historial de reportes y el pizarrón de la sala. Las políticas de SOC y NOC quedaron visibles para las dos. Cambia el área dueña de lo que corresponda a otro departamento (*Administración → Turnos*, *Escalamiento*).
> 6. **Vuelve a crear los enlaces de TV de Teletrabajo** eligiendo sus áreas: los anteriores, sin áreas, siguen mostrando a todos.
> 7. **Nombra a los admins de departamento** si los quieres (*Áreas y niveles → un departamento → Admins*). Los administradores actuales siguen viendo y administrando todo.
>
> La Bitácora pasa a ser solo del perfil Operativo de SOC y NOC (más el administrador y el auditor): TI y las demás áreas trabajan desde la Ticketera.

> **Si vienes de una versión sin el volumen `bitacora-backups`** (anterior al 2026-12-15): las copias antiguas están dentro del contenedor y se pierden al recrearlo. Descárgalas antes desde *Administración → Respaldos*, o con `docker cp bitacora-ops-app:/backups ./respaldos-antiguos` (si no existe, mira `BACKUP_DIR`).
>
> Desde esa versión, `docker compose` exige `POSTGRES_PASSWORD`, `JWT_SIGNING_KEY` y `APP_ENCRYPTION_KEY` en el `.env`, y la aplicación no arranca con los valores de ejemplo si `PUBLIC_BASE_URL` no es local. Si tu servidor usaba la `APP_ENCRYPTION_KEY` de ejemplo, al cambiarla hay que volver a escribir lo que estaba cifrado con ella (contraseña SMTP, MFA, tokens, contactos): planifícalo antes de actualizar.

```mermaid
flowchart LR
    A[Copia completa<br/>con frase] --> B[Bajar la imagen]
    B --> C[Levantar: la app<br/>migra la base]
    C --> D[Verificar]
```

```bash
# 1. Copia completa con frase (desde Administración → Respaldos) y, opcional, pg_dump.

# 2. Imagen nueva (la app sigue funcionando mientras tanto)
docker compose pull

# 3. Levantar: la app aplica sola los cambios de la base antes de atender
docker compose up -d

# 4. Verificar
curl -s http://127.0.0.1:8081/api/health/ready
docker compose logs bitacora-ops-app | grep migraciones   # qué versión aplicó
```

- **Las migraciones vienen dentro de la imagen.** Al arrancar, la app aplica las que falten (con un candado en Postgres: nunca dos a la vez) y recién entonces atiende. Si una falla, la app no arranca y el log dice cuál. La última de este repositorio es `000083_admin_departamento`.
- **Si cambió el `docker-compose.yml`** (lo dice la nota de la versión): baja el nuevo antes del paso 2. La configuración del proxy viene dentro de su imagen (`bitacora-ops-proxy`): no hay que copiarla.
- **Para migrar a mano** (por ejemplo, para revisar antes): `MIGRATE_ON_START=false` en el `.env` y [`migrate`](https://github.com/golang-migrate/migrate) `-path backend-go/sql/migrations … up`.
- **Volver atrás una migración:** `migrate … down 1` ejecuta el `down.sql` de la última. Algunas migraciones reordenan datos: prueba primero sobre una copia.
- **Volver atrás la versión completa:** baja las migraciones que agregó la versión nueva, vuelve al código anterior (`git checkout <tag>`) y reconstruye con `docker compose up -d --build`. Si algo sale mal, restaura la copia del paso 1.

### Versiones e imágenes publicadas

Cada cambio de código que llega a `main` con el CI en verde publica una **versión nueva** (`vX.Y.Z`, con su [release](https://github.com/athomo001/Bitacora-OPS/releases)) y su imagen `ghcr.io/athomo001/bitacora-ops:X.Y.Z` (también `X.Y` y `latest`). Lo hace `.github/workflows/imagen.yml`.

- **Qué número sube** lo dicen los commits desde la versión anterior: `feat:` sube la del medio (0.1.0 → 0.2.0); `fix:`, `refactor:` y el resto, la última (0.1.0 → 0.1.1); `feat!:` o `BREAKING CHANGE:`, la primera. Mientras la versión sea 0.x, un cambio que rompe sube la del medio: el **1.0.0** se publica a mano en *Actions → Imagen Docker → Run workflow*, escribiendo `1.0.0`.
- **Solo documentación** (los `.md`, `docs/`, la licencia) no publica nada.
- **`develop` es la rama inestable:** publica `develop` y `develop-<commit>`, sin versión ni release. Sirve para probar en un servidor de pruebas; en producción usa una versión.
- **Qué versión corre:** la última publicada (`latest`); `docker compose pull` la actualiza.

---

## 4. Monitoreo y logs

### Salud

| Ruta | Responde | Uso |
| --- | --- | --- |
| `GET /api/health/live` | `200` si el proceso está vivo. | Reiniciar el contenedor si no responde. |
| `GET /api/health/ready` | `200 {"status":"ready"}` si además llega a la base. | Monitoreo externo y balanceadores. |

```bash
curl -s -o /dev/null -w "%{http_code}\n" https://bitacora.ejemplo.cl/api/health/ready
```

### Logs

La aplicación escribe **un JSON por línea** en la salida estándar:

```bash
docker compose logs -f --since 30m bitacora-ops-app
```

```json
{"time":"2026-10-07T20:54:11.25Z","level":"INFO","msg":"bitacora-app escuchando","addr":":8080"}
{"time":"2026-10-07T20:54:11.20Z","level":"WARN","msg":"rate limit DESACTIVADO por RATE_LIMIT_DISABLED (solo desarrollo)"}
```

Filtra por nivel con `jq`:

```bash
docker compose logs --no-log-prefix bitacora-ops-app | jq -c 'select(.level=="ERROR")'
```

### Auditoría

Lo que hicieron los usuarios no está en el log sino en *Administración → Auditoría*, con filtros por evento, usuario, resultado y fecha, y exportación. Algunos eventos útiles:

| Evento | Qué registra |
| --- | --- |
| `auth.login.success` / `auth.login.fail` | Ingresos y fallos. |
| `backup.restore` | Restauraciones, con el modo y la copia de seguridad previa. |
| `escalation.view.contacts.read` | Quién consultó a quién llamar. |
| `guard.slot.created`, `guard.import` | Cambios en las guardias. |
| `report.shift.dispatch` | Envío de reportes de cierre. |

### Envíos fallidos

Los correos que no salen quedan con su causa:

- **reportes de cierre** en *Administración → Reportes de turno*,
- **correo de prueba** en *Administración → Correo*.

Las causas típicas son SMTP mal configurado o un turno sin destinatarios.

---

## 5. Tareas de emergencia

### Desbloquear el login

Tras 5 contraseñas malas, esa persona espera de 30 segundos a 15 minutos desde esa red. Tras 20 intentos **fallidos** en 15 minutos, la IP completa queda bloqueada (los ingresos correctos no cuentan). Para levantarlo antes:

1. Define `RATE_LIMIT_RESET_SECRET` en `.env` y ejecuta `docker compose up -d bitacora-ops-app`.
2. Llama a la ruta con el secreto:

```bash
curl -s -X POST http://127.0.0.1:8081/api/system/rate-limit-reset \
  -H "X-Rate-Limit-Reset-Secret: <secreto>" \
  -H 'Content-Type: application/json' \
  -d '{"scope":"login","key":"203.0.113.7"}'
```

| `scope` | Efecto |
| --- | --- |
| `login` | Con `key` (una IP) libera esa IP. Sin `key`, libera todas y también las pausas por persona. |
| `api` | Reinicia los límites de la API. |
| `all` | Ambos. |

Con el secreto vacío la ruta no existe (404). Déjalo vacío cuando no lo necesites.

### Un administrador olvidó su contraseña

- **Si el SMTP funciona:** "¿Olvidaste tu contraseña?" en el login.
- **Si no:** otro administrador la restablece desde *Usuarios y grupos*.
- **Si no queda ningún administrador con acceso:** restaura una copia, o pide ayuda a quien mantiene el servidor para hacerlo a nivel de base.

### Forzar el cambio de contraseña a todos

*Usuarios y grupos → Forzar cambio a todos*. En el siguiente ingreso, cada usuario debe elegir una contraseña nueva antes de seguir.

---

## 6. Problemas comunes

| Síntoma | Qué revisar |
| --- | --- |
| La app no abre | `docker compose ps`: los tres contenedores deben estar `Up` y la base `healthy`. Si falta Caddy, `docker compose up -d`. |
| La app se reinicia sola tras actualizar | Falló una migración: `docker compose logs bitacora-ops-app` dice cuál y por qué. |
| `ready` falla pero `live` responde | La app no llega a la base: revisa `bitacora-ops-db` y la contraseña. |
| Las pantallas no se actualizan solas | El proxy retiene los eventos SSE: `flush_interval -1` en Caddy. |
| No llegan correos | *Administración → Correo → Enviar prueba* muestra el error del servidor SMTP. |
| Un reporte de cierre no salió | *Reportes de turno*: suele ser un turno sin destinatarios. Agrégalos en *Turnos → Turnos de trabajo*. |
| "De guardia ahora" vacío | No hay guardia que cubra este momento. Revisa *Turnos → Guardias*: los huecos aparecen en rojo. |
| Un módulo desapareció del menú | Está apagado en *Módulos* o el usuario no lo tiene en su alcance (grupos de permisos). |
| Un complemento no carga | `COMPLEMENTS_PUBLIC_URL` debe ser alcanzable desde el navegador y distinto del origen de la app. |
| Respaldo automático "Última copia falló" | El detalle está en el historial. Si el destino es SMB/NFS, confirma que la ruta existe dentro del contenedor. |
| Tras cambiar `APP_ENCRYPTION_KEY`, el correo y el MFA fallan | Esos secretos se cifraron con la clave anterior. Vuelve a la clave anterior, o configura de nuevo el SMTP y que cada usuario reactive su MFA. |
