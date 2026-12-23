<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/img/logo-horizontal-dark.png" />
    <img src="docs/img/logo-horizontal.png" alt="Bitácora Ops" width="420" />
  </picture>
</p>

<h1 align="center">Bitácora Ops</h1>

<p align="center"><strong>Español</strong> · <a href="README.en.md">English</a></p>

<!-- Marca de autor en comentarios: Athan Espinoza -->

<p align="center">
  <strong>El turno, los tickets, las guardias y los clientes de tu SOC o NOC, en un solo lugar.</strong>
</p>

<p align="center">
  <a href="https://github.com/athomo001/Bitacora-OPS/actions/workflows/e2e.yml"><img src="https://github.com/athomo001/Bitacora-OPS/actions/workflows/e2e.yml/badge.svg?branch=main" alt="Pruebas punta a punta" /></a>
  <a href="https://github.com/athomo001/Bitacora-OPS/actions/workflows/seguridad.yml"><img src="https://github.com/athomo001/Bitacora-OPS/actions/workflows/seguridad.yml/badge.svg?branch=main" alt="Seguridad" /></a>
  <a href="LICENSE.md"><img src="https://img.shields.io/badge/licencia-BSL%201.1-blue" alt="Licencia BSL 1.1" /></a>
  <a href="https://github.com/sponsors/athomo001"><img src="https://img.shields.io/badge/Sponsor-GitHub%20Sponsors-ea4aaa?logo=githubsponsors&logoColor=white" alt="Sponsor en GitHub Sponsors" /></a>
</p>

<p align="center">
  <a href="#pantallas">Pantallas</a> ·
  <a href="#qué-hace">Qué hace</a> ·
  <a href="#instalar"><strong>Instalar</strong></a> ·
  <a href="#documentación">Documentación</a> ·
  <a href="#licencia">Licencia</a>
</p>

<a href="docs/img/pantallas/bitacora.webp"><img src="docs/img/pantallas/bitacora.webp" alt="Bitácora del turno con el detalle de una ofensa" /></a>

Para centros **SOC** (ciberseguridad) y **NOC** (red), y para las áreas que trabajan con ellos: **TI**, **Infraestructura** y **CSM**. Se instala en tu servidor con Docker y está hecha en **Go, Angular y PostgreSQL**.

> **Estado (diciembre de 2026):** en desarrollo, todavía sin una versión publicada. Lo hecho y lo que falta está en **[TAREAS.md](TAREAS.md)**.

---

## Pantallas

Todas las imágenes usan datos inventados. Haz clic en una para verla grande.

<table>
  <tr>
    <td width="50%" valign="top"><a href="docs/img/pantallas/ticketera.webp"><img src="docs/img/pantallas/ticketera.webp" alt="Lista de tickets con su SLA y el detalle de uno" /></a><br /><strong>Ticketera</strong><br />Incidentes y requerimientos con SLA, que se pausa mientras se espera al proveedor.</td>
    <td width="50%" valign="top"><a href="docs/img/pantallas/escalamiento.webp"><img src="docs/img/pantallas/escalamiento.webp" alt="Flujo de llamados de un servicio en tres niveles" /></a><br /><strong>Escalamiento</strong><br />A quién llamar y en qué orden. Cada intento queda registrado.</td>
  </tr>
  <tr>
    <td width="50%" valign="top"><a href="docs/img/pantallas/turnos.webp"><img src="docs/img/pantallas/turnos.webp" alt="Checklist de cierre y relevo del turno" /></a><br /><strong>Turnos y checklist</strong><br />El relevo con lo pendiente, las mantenciones y quién está de guardia.</td>
    <td width="50%" valign="top"><a href="docs/img/pantallas/mapa.webp"><img src="docs/img/pantallas/mapa.webp" alt="Mapa con tres localidades por revisar" /></a><br /><strong>Mapa</strong><br />Incidentes, mantenciones y tickets por localidad, sobre OpenStreetMap.</td>
  </tr>
  <tr>
    <td width="50%" valign="top"><a href="docs/img/pantallas/reportes.webp"><img src="docs/img/pantallas/reportes.webp" alt="Formulario de informe de incidente con la vista previa del correo" /></a><br /><strong>Reportes a clientes</strong><br />Se llena el formulario y el correo se arma al lado, listo para enviar.</td>
    <td width="50%" valign="top"><a href="docs/img/pantallas/inventario.webp"><img src="docs/img/pantallas/inventario.webp" alt="Lista de equipos y ficha de un firewall" /></a><br /><strong>Inventario</strong><br />Cada equipo con sus IP, responsables e historial de trabajos.</td>
  </tr>
</table>

<details>
<summary><strong>Ver más pantallas</strong>: agenda, guardias, equipo, gestión de clientes, temas y login</summary>

<br />

<table>
  <tr>
    <td width="50%" valign="top"><a href="docs/img/pantallas/agenda.webp"><img src="docs/img/pantallas/agenda.webp" alt="Calendario mensual con tareas de cada área" /></a><br /><strong>Agenda</strong><br />Tareas recurrentes por área, en días hábiles.</td>
    <td width="50%" valign="top"><a href="docs/img/pantallas/guardias.webp"><img src="docs/img/pantallas/guardias.webp" alt="Línea de tiempo de la guardia" /></a><br /><strong>Guardias</strong><br />Quién está, quién sigue y dónde falta gente.</td>
  </tr>
  <tr>
    <td width="50%" valign="top"><a href="docs/img/pantallas/mi-equipo.webp"><img src="docs/img/pantallas/mi-equipo.webp" alt="Personas del departamento con su estado y tickets" /></a><br /><strong>Mi equipo</strong><br />La gente del área, cómo está hoy y su carga.</td>
    <td width="50%" valign="top"><a href="docs/img/pantallas/actividad.webp"><img src="docs/img/pantallas/actividad.webp" alt="Mapa de calor de la actividad por hora y día" /></a><br /><strong>Actividad</strong><br />En qué horas y días trabaja el equipo.</td>
  </tr>
  <tr>
    <td width="50%" valign="top"><a href="docs/img/pantallas/gestion.webp"><img src="docs/img/pantallas/gestion.webp" alt="Ficha de un cliente con su estado y sus próximas acciones" /></a><br /><strong>Gestión de clientes</strong><br />Salud de cada cuenta, renovación, acciones y metas.</td>
    <td width="50%" valign="top"><a href="docs/img/pantallas/indicadores.webp"><img src="docs/img/pantallas/indicadores.webp" alt="Gráfico de cumplimiento del SLA y carga por área" /></a><br /><strong>Indicadores</strong><br />Cumplimiento del SLA por cliente y por área.</td>
  </tr>
  <tr>
    <td width="50%" valign="top"><a href="docs/img/pantallas/tema-claro.webp"><img src="docs/img/pantallas/tema-claro.webp" alt="Ticketera en tema claro" /></a><br /><strong>Tema claro</strong><br />La misma ticketera de día.</td>
    <td width="50%" valign="top"><a href="docs/img/pantallas/tema-rosa.webp"><img src="docs/img/pantallas/tema-rosa.webp" alt="Bitácora en tema rosa" /></a><br /><strong>Tema rosa</strong><br />Y en rosa.</td>
  </tr>
</table>

**Seis temas para la pantalla de login:**

<a href="docs/img/pantallas/login.webp"><img src="docs/img/pantallas/login.webp" alt="Los seis temas de login: moderno, CRT, InfoFlow, surrealismo, Windows 3.11 y Unix 89" /></a>

</details>

---

## Qué hace

| Pantalla | Para qué sirve |
| --- | --- |
| **Bitácora** | Registrar lo que pasa en el turno: entradas operativas, incidentes y ofensas, con etiquetas, cliente o servicio, imágenes y comentarios. Una entrada puede convertirse en ticket. |
| **Turnos y Checklist** | Abrir y cerrar el turno con su checklist. Al cerrar se envía un reporte por correo. También muestra quién está de guardia y la dotación del día. |
| **Escalamiento** | Saber a quién llamar según el servicio, el activo o la zona, y registrar cada intento (contestó, no contestó…). La app **no hace llamadas**: avisa por correo y deja constancia. |
| **Ticketera** | Incidentes y requerimientos ITIL con SLA, colas por área, derivar a otra área, tareas, resolutores, padre/hijo, unir duplicados y un enlace público con PIN para el cliente. |
| **Mapa** | Localidades, incidentes abiertos, mantenimientos y tickets sobre OpenStreetMap. |
| **Inventario** | Equipos de cada área con los datos de su tipo, varias IP, responsables e historial de cada trabajo. Carga por CSV y, si se activa, importación desde GLPI. |
| **Agenda** | Tareas de una vez o recurrentes en días hábiles, «Mis pendientes» y calendario con feriados. |
| **Notificaciones** | Campana, aviso emergente, resumen diario por correo y avisos que piden acuse de lectura. |
| **Mi equipo** | Para la jefatura de un área: su gente, cómo está hoy y su carga. |
| **Directorio** | Contactos internos y externos con sus canales (teléfono, WhatsApp, correo). |
| **Reportes** | Informes de incidente y boletines para clientes, con vista previa y envío por correo. |
| **Complementos** | Mini-aplicaciones propias embebidas en un origen aislado. |
| **Administración** | Usuarios, áreas, niveles y departamentos (con sus admins de departamento), guardias, turnos, checklist, escalamiento, ticketera, correo, notificaciones, agenda, organizaciones, territorio, inventario, equipos, marca, módulos, GLPI, respaldos y auditoría. |

La aplicación está en **español e inglés**. Tiene 3 temas (claro, oscuro y rosa), una fuente para dislexia (OpenDyslexic) y 6 temas de pantalla de login.

**Módulos.** Una instalación puede ser solo **SOC**, solo **NOC**, ambos, o **solo Ticketera**. Lo que está apagado no aparece en los menús.

**Áreas y perfiles.** Cada persona tiene un nivel (N1, N2, N3) en una o más áreas, y cada área tiene un perfil que decide qué ve: el perfil *Operativo* abre Bitácora, Turnos, Escalamiento y Reportes; *Resolutor* y *Gestión* trabajan desde la Ticketera, el Inventario y la Agenda. Nadie ve lo que no le sirve.

**Departamentos.** Las áreas se agrupan en departamentos (por ejemplo, CDC con SOC y NOC, y TI) y **los departamentos no comparten información entre sí**. Cada uno ve solo su Bitácora, escalamiento, turnos, checklists, Dotación, reportes enviados y pizarrón. Se comparten la Ticketera, la Gestión CSM, las guardias, el directorio y los clientes, y el inventario lo ven todos pero solo lo modifica su departamento dueño. Cada departamento puede tener su **admin de departamento**, que administra su gente y sus grupos. El administrador ve todo; el auditor, todo en solo lectura; quien no tiene áreas no ve nada.

> [!IMPORTANT]
> **Cambio importante (2026-12-23): aislamiento por departamento.** Si actualizas desde una versión anterior, cambia lo que ve cada persona: quien no está en ningún área deja de ver tickets, inventario y agenda; un área sin departamento no comparte con nadie (pon a SOC y NOC en el mismo departamento si deben ver lo mismo), y lo que ya existía de escalamiento, turnos, reportes y el pizarrón queda en SOC. Antes de actualizar lee **[qué hacer al actualizar](docs/operacion.md#3-actualizar-a-una-versión-nueva)** y **[qué ve cada uno](docs/guia-de-uso.md#departamentos-qué-ve-cada-uno)**.

Guía completa por pantalla: **[docs/guia-de-uso.md](docs/guia-de-uso.md)**.

---

## Instalar

> [!IMPORTANT]
> **¿Vas a instalarla en un servidor?** Sigue la **[guía de instalación](docs/instalacion.md#5-instalación-en-producción)**. Ahí están los secretos propios, los puertos, la dirección pública, HTTPS y los respaldos. Lo de abajo resume los pasos; la guía explica cada uno y qué hacer si algo falla.

Necesitas **Docker con Docker Compose v2** y nada más: la aplicación crea y actualiza las tablas sola al arrancar.

### En un servidor

```bash
# 1. Variables: copia el ejemplo y cambia TODOS los secretos (la app no arranca con los de ejemplo)
cp .env.example .env
openssl rand -hex 24      # POSTGRES_PASSWORD (solo letras y números: va dentro de una URL)
openssl rand -base64 48   # JWT_SIGNING_KEY
openssl rand -base64 32   # APP_ENCRYPTION_KEY  ← guárdala fuera del servidor

# 2. En .env, la dirección con la que entra la gente (no 127.0.0.1) y los puertos:
#    PUBLIC_BASE_URL=http://10.0.0.5:4400       APP_PORT=4400
#    COMPLEMENTS_PUBLIC_URL=http://10.0.0.5:4401 COMPLEMENTS_PORT=4401
#    CADDY_BIND_ADDR=0.0.0.0
#    HTTPS con el certificado de tu organización: HTTPS_MODE=only (o both) y TLS_DIR,
#    guía, sección 5, «HTTPS con un certificado propio».
#    Con dominio y Let's Encrypt: guía, sección 5, paso 3.

# 3. Bajar la imagen publicada y levantar (sin --build: no compila nada).
#    Al arrancar, la app crea las tablas que falten.
docker compose pull
docker compose up -d

# 4. Abrir la dirección de PUBLIC_BASE_URL → asistente /setup (módulos y primer administrador)
```

**Imagen publicada:** cada versión trae su imagen `ghcr.io/athomo001/bitacora-ops:X.Y.Z` ([releases](https://github.com/athomo001/Bitacora-OPS/releases)); `docker compose pull` baja la última.

**Para actualizar** a una versión nueva: `docker compose pull && docker compose up -d`. La app aplica sola los cambios de la base al arrancar (conviene un respaldo antes). Detalle en [docs/operacion.md](docs/operacion.md#3-actualizar-a-una-versión-nueva).

### En tu equipo (desarrollo)

```bash
cp .env.example .env        # los valores de ejemplo sirven tal cual
docker compose up -d --build
# http://127.0.0.1:8081 → asistente /setup
```

Para programar con el backend en tu máquina (`go run`) y correr las pruebas como el CI: **[docs/desarrollo.md](docs/desarrollo.md)**.

---

## Cómo está hecho

```mermaid
flowchart LR
    U[Navegador] -->|"HTTP :8081"| C[Caddy]
    U -->|":8082 complementos"| C
    C --> A["bitacora-ops-app<br/>Go + Angular embebido"]
    A --> D[("PostgreSQL 18<br/>bitacora-ops-db")]
    A -->|SMTP| M[Servidor de correo]
    A -.->|"opcional, solo lectura"| G[GLPI]
```

Son tres contenedores:

- **Caddy** es la única puerta de entrada.
- **bitacora-ops-app** es un binario Go que sirve la API y el frontend Angular compilado dentro del mismo binario. Las tareas programadas (reportes de turno, recordatorios, resumen diario, respaldos, importación desde GLPI) corren dentro del mismo proceso.
- **PostgreSQL 18** guarda los datos.

No hay Redis, ni colas, ni Kubernetes. Detalle en **[docs/arquitectura.md](docs/arquitectura.md)**.

| Pieza | Tecnología |
| --- | --- |
| Backend | Go 1.27, `net/http` estándar, `sqlc` + `pgx` (SQL tipado, sin ORM) |
| Frontend | Angular 22 (standalone, signals, zoneless), Angular CDK, pnpm |
| Base de datos | PostgreSQL 18, migraciones con `golang-migrate` |
| Proxy | Caddy 2 (en producción también termina HTTPS) |
| Seguridad | JWT con lista de revocación, bcrypt costo 12, MFA TOTP, AES-256-GCM para secretos en reposo, límite de intentos en Postgres, auditoría de toda escritura |
| Mapa | Leaflet sobre OpenStreetMap, servidor de mosaicos propio o sin fondo |

---

## Estructura del repositorio

| Carpeta | Qué contiene |
| --- | --- |
| [`backend-go/`](backend-go/README.md) | API en Go, migraciones SQL, consultas `sqlc` y herramientas de línea de comandos (ETL, comparador de escalamiento, semilla territorial, documento del modelo de datos). |
| [`frontend-v2/`](frontend-v2/README.md) | Aplicación Angular. |
| `seed/` | Datos opcionales para cargar, como la división territorial de Chile. |
| `scripts/` | Utilidades: compilar el frontend para correr Go en local y recrear la base de ensayo del ETL. |
| `docs/` | Esta documentación, decisiones de arquitectura (`adr/`) e historial (`history/`). |
| [`TAREAS.md`](TAREAS.md) | Lo hecho, lo que está en revisión y lo que falta hasta el corte. |
| `respaldos/` | Copias y datos del legacy para el ETL. **No se sube a git**: contiene datos personales. |
| `spec/` | Especificación interna de la reescritura. **No se sube a git.** |

---

## Documentación

| Documento | Para quién | Contenido |
| --- | --- | --- |
| [Guía de uso](docs/guia-de-uso.md) | Analistas y administradores | Qué hace cada pantalla y cómo se usa |
| [Instalación](docs/instalacion.md) | Quien instala | Desarrollo y producción, paso a paso |
| [Configuración](docs/configuracion.md) | Quien instala | Todas las variables de entorno, lo que se configura desde la app y cómo preparar GLPI |
| [Operación](docs/operacion.md) | Quien mantiene el servidor | Respaldos, actualizaciones, monitoreo y problemas comunes |
| [Arquitectura](docs/arquitectura.md) | Desarrolladores | Cómo se conectan las piezas, seguridad y permisos |
| [API](docs/api.md) | Desarrolladores e integraciones | Todas las rutas, quién puede usarlas y el formato de errores |
| [Modelo de datos](docs/modelo-de-datos.md) | Desarrolladores | Las tablas por dominio y cómo se relacionan (se genera desde el esquema) |
| [Desarrollo](docs/desarrollo.md) | Desarrolladores | Entorno local, pruebas, convenciones y cómo agregar cosas |
| [Decisiones (ADR)](docs/adr/) | Todos | Por qué se eligió cada cosa |
| [Changelog](docs/history/CHANGELOG.md) | Todos | Qué se construyó y cuándo |

---

## Licencia

Business Source License 1.1, ver [`LICENSE.md`](LICENSE.md). Los avisos de terceros (datos territoriales ODbL, fuentes y librerías) están en [`THIRD-PARTY-NOTICES.md`](THIRD-PARTY-NOTICES.md).
