<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/img/logo-horizontal-dark.png" />
    <img src="docs/img/logo-horizontal.png" alt="Bitácora Ops" width="420" />
  </picture>
</p>

<h1 align="center">Bitácora Ops</h1>

<p align="center"><a href="README.md">Español</a> · <strong>English</strong></p>

<p align="center">
  <strong>Your SOC or NOC's shifts, tickets, on-call rotations and customers, all in one place.</strong>
</p>

<p align="center">
  <a href="https://github.com/athomo001/Bitacora-OPS/actions/workflows/e2e.yml"><img src="https://github.com/athomo001/Bitacora-OPS/actions/workflows/e2e.yml/badge.svg?branch=main" alt="End-to-end tests" /></a>
  <a href="https://github.com/athomo001/Bitacora-OPS/actions/workflows/seguridad.yml"><img src="https://github.com/athomo001/Bitacora-OPS/actions/workflows/seguridad.yml/badge.svg?branch=main" alt="Security checks" /></a>
  <a href="LICENSE.md"><img src="https://img.shields.io/badge/license-BSL%201.1-blue" alt="BSL 1.1 license" /></a>
  <a href="https://github.com/sponsors/athomo001"><img src="https://img.shields.io/badge/Sponsor-GitHub%20Sponsors-ea4aaa?logo=githubsponsors&logoColor=white" alt="Sponsor on GitHub Sponsors" /></a>
</p>

<p align="center">
  <a href="#screenshots">Screenshots</a> ·
  <a href="#what-it-does">What it does</a> ·
  <a href="#install"><strong>Install</strong></a> ·
  <a href="#documentation">Documentation</a> ·
  <a href="#license">License</a>
</p>

<a href="docs/img/pantallas/bitacora.webp"><img src="docs/img/pantallas/bitacora.webp" alt="Shift log with the details of an offense" /></a>

Built for **SOC** (security) and **NOC** (network) teams, and for the areas that work with them: **IT**, **Infrastructure** and **CSM** (customer success). It runs on your own server with Docker and is written in **Go, Angular and PostgreSQL**. *Bitácora* is Spanish for "logbook".

> **Status (December 2026):** in development, with no published release yet. [TAREAS.md](TAREAS.md) lists what is done and what is left. It replaces BitacoraSOC 1.x; see [Migrating from the legacy version](docs/migracion-legacy.md) to bring your data over.

---

## Screenshots

All screenshots use made-up data. The app is available in English and Spanish; these show the Spanish interface. Click one to see it full size.

<table>
  <tr>
    <td width="50%" valign="top"><a href="docs/img/pantallas/ticketera.webp"><img src="docs/img/pantallas/ticketera.webp" alt="Ticket list with SLAs and the details of one ticket" /></a><br /><strong>Ticketing</strong><br />Incidents and requests with SLAs that pause while you wait for a vendor.</td>
    <td width="50%" valign="top"><a href="docs/img/pantallas/escalamiento.webp"><img src="docs/img/pantallas/escalamiento.webp" alt="Three-level call flow for a service" /></a><br /><strong>Escalation</strong><br />Who to call and in what order. Every attempt is recorded.</td>
  </tr>
  <tr>
    <td width="50%" valign="top"><a href="docs/img/pantallas/turnos.webp"><img src="docs/img/pantallas/turnos.webp" alt="Shift closing and handover checklist" /></a><br /><strong>Shifts and checklist</strong><br />Handover with pending work, maintenance windows and who is on call.</td>
    <td width="50%" valign="top"><a href="docs/img/pantallas/mapa.webp"><img src="docs/img/pantallas/mapa.webp" alt="Map with three locations to review" /></a><br /><strong>Map</strong><br />Incidents, maintenance and tickets by location, on OpenStreetMap.</td>
  </tr>
  <tr>
    <td width="50%" valign="top"><a href="docs/img/pantallas/reportes.webp"><img src="docs/img/pantallas/reportes.webp" alt="Incident report form with an email preview" /></a><br /><strong>Customer reports</strong><br />Fill in the form and the email takes shape next to it, ready to send.</td>
    <td width="50%" valign="top"><a href="docs/img/pantallas/inventario.webp"><img src="docs/img/pantallas/inventario.webp" alt="Device list and the record of a firewall" /></a><br /><strong>Inventory</strong><br />Every device with its IPs, owners and work history.</td>
  </tr>
</table>

<details>
<summary><strong>More screenshots</strong>: schedule, on-call, team, customer management, themes and login</summary>

<br />

<table>
  <tr>
    <td width="50%" valign="top"><a href="docs/img/pantallas/agenda.webp"><img src="docs/img/pantallas/agenda.webp" alt="Monthly calendar with each area's tasks" /></a><br /><strong>Schedule</strong><br />Recurring tasks by area, on business days.</td>
    <td width="50%" valign="top"><a href="docs/img/pantallas/guardias.webp"><img src="docs/img/pantallas/guardias.webp" alt="On-call timeline" /></a><br /><strong>On-call</strong><br />Who is on, who is next and where you are short of people.</td>
  </tr>
  <tr>
    <td width="50%" valign="top"><a href="docs/img/pantallas/mi-equipo.webp"><img src="docs/img/pantallas/mi-equipo.webp" alt="People in the department with their status and tickets" /></a><br /><strong>My team</strong><br />The people in the area, their status today and their workload.</td>
    <td width="50%" valign="top"><a href="docs/img/pantallas/actividad.webp"><img src="docs/img/pantallas/actividad.webp" alt="Heat map of activity by hour and day" /></a><br /><strong>Activity</strong><br />Which hours and days the team is busiest.</td>
  </tr>
  <tr>
    <td width="50%" valign="top"><a href="docs/img/pantallas/gestion.webp"><img src="docs/img/pantallas/gestion.webp" alt="Customer record with its status and next actions" /></a><br /><strong>Customer management</strong><br />Account health, renewals, actions and goals.</td>
    <td width="50%" valign="top"><a href="docs/img/pantallas/indicadores.webp"><img src="docs/img/pantallas/indicadores.webp" alt="Chart of SLA compliance and workload by area" /></a><br /><strong>Metrics</strong><br />SLA compliance by customer and by area.</td>
  </tr>
  <tr>
    <td width="50%" valign="top"><a href="docs/img/pantallas/tema-claro.webp"><img src="docs/img/pantallas/tema-claro.webp" alt="Ticketing in the light theme" /></a><br /><strong>Light theme</strong><br />The same ticketing screen, in daylight.</td>
    <td width="50%" valign="top"><a href="docs/img/pantallas/tema-rosa.webp"><img src="docs/img/pantallas/tema-rosa.webp" alt="Shift log in the pink theme" /></a><br /><strong>Pink theme</strong><br />And in pink.</td>
  </tr>
</table>

**Six themes for the login screen:**

<a href="docs/img/pantallas/login.webp"><img src="docs/img/pantallas/login.webp" alt="The six login themes: modern, CRT, InfoFlow, surrealism, Windows 3.11 and Unix 89" /></a>

</details>

---

## What it does

| Screen | What it is for |
| --- | --- |
| **Shift log** | Record what happens during the shift: operational entries, incidents and offenses, with tags, customer or service, images and comments. An entry can become a ticket. |
| **Shifts and checklist** | Open and close the shift with its checklist. Closing it sends a report by email. It also shows who is on call and the day's staffing. |
| **Escalation** | Find out who to call for a given service, asset or zone, and record each attempt (answered, no answer…). The app **does not place calls**: it sends an email and keeps a record. |
| **Ticketing** | ITIL incidents and requests with SLAs, queues by area, transfers between areas, tasks, resolvers, parent/child tickets, duplicate merging and a public PIN-protected link for the customer. |
| **Map** | Locations, open incidents, maintenance and tickets on OpenStreetMap. |
| **Inventory** | Each area's devices with type-specific fields, multiple IPs, owners and a history of all work. CSV import and, if enabled, import from GLPI. |
| **Schedule** | One-off tasks or tasks that repeat on business days, a list of your pending work, and a calendar with public holidays. |
| **Notifications** | Bell, pop-up alerts, daily email digest and notices that require a read receipt. |
| **My team** | For area managers: their people, how they are doing today and their workload. |
| **Directory** | Internal and external contacts with their channels (phone, WhatsApp, email). |
| **Reports** | Incident reports and bulletins for customers, with preview and email delivery. |
| **Add-ons** | Your own mini-apps, embedded in an isolated origin. |
| **Administration** | Users, areas and levels, on-call, shifts, checklists, escalation, ticketing, email, notifications, schedule, organizations, territory, inventory, devices, branding, modules, GLPI, backups and audit log. |

The app is available in **Spanish and English**. It has 3 themes (light, dark and pink), a font for readers with dyslexia (OpenDyslexic) and 6 login screen themes.

**Modules.** An installation can be **SOC** only, **NOC** only, both, or **ticketing only**. Anything turned off does not appear in the menus.

**Areas and profiles.** Each person has a level (N1, N2, N3) in one or more areas, and each area has a profile that decides what they see. The *Operativo* (operations) profile opens the shift log, shifts, escalation and reports; *Resolutor* (resolver) and *Gestión* (management) work from ticketing, inventory and the schedule. Nobody sees screens they do not need.

Full guide to every screen: **[docs/guia-de-uso.md](docs/guia-de-uso.md)** (in Spanish).

---

## Install

> [!IMPORTANT]
> **Installing on a server?** Follow the **[installation guide](docs/instalacion.md#5-instalación-en-producción)** (in Spanish). It covers your own secrets, ports, the public address, HTTPS and backups. The steps below are a summary; the guide explains each one and what to do if something fails.

You need **Docker with Docker Compose v2**. Database migrations run with [`golang-migrate`](https://github.com/golang-migrate/migrate) or with its Docker image, with nothing to install.

### On a server

```bash
# 1. Variables: copy the example and change ALL the secrets (the app refuses to start with the example ones)
cp .env.example .env
openssl rand -hex 24      # POSTGRES_PASSWORD (letters and digits only: it goes inside a URL)
openssl rand -base64 48   # JWT_SIGNING_KEY
openssl rand -base64 32   # APP_ENCRYPTION_KEY  ← keep a copy outside the server

# 2. In .env, the address people use to reach it (not 127.0.0.1) and the ports:
#    PUBLIC_BASE_URL=http://10.0.0.5:4400       APP_PORT=4400
#    COMPLEMENTS_PUBLIC_URL=http://10.0.0.5:4401 COMPLEMENTS_PORT=4401
#    CADDY_BIND_ADDR=0.0.0.0
#    With a domain and HTTPS: guide, section 5, step 3.
#    And the version to run (see releases): BITACORA_VERSION=0.1.0

# 3. Pull the published image and start (no --build: nothing is compiled)
docker compose pull
docker compose up -d

# 4. Create the tables: the app does NOT migrate on its own (nobody can log in without this)
PGPASS=$(grep '^POSTGRES_PASSWORD=' .env | cut -d= -f2-)
docker run --rm --network bitacora-rewrite_bitacora-ops-net \
  -v "$PWD/backend-go/sql/migrations:/migrations:ro" migrate/migrate:v4.18.3 \
  -path=/migrations \
  -database "postgres://bitacora:${PGPASS}@bitacora-ops-db:5432/bitacora?sslmode=disable" up
docker compose restart bitacora-ops-app

# 5. Open the PUBLIC_BASE_URL address → /setup wizard (modules and first administrator)
```

**Published image:** every version ships its image `ghcr.io/athomo001/bitacora-ops:X.Y.Z` ([releases](https://github.com/athomo001/Bitacora-OPS/releases)). Without `BITACORA_VERSION` in `.env` there is no image to pull, and the server has to compile it with `docker compose up -d --build`, which takes several minutes.

**To upgrade** to a new version: back up the database, `git pull`, the new version in `BITACORA_VERSION`, `docker compose pull && docker compose up -d` and step 4 again. Details in [docs/operacion.md](docs/operacion.md#3-actualizar-a-una-versión-nueva).

### On your machine (development)

```bash
cp .env.example .env        # the example values work as they are
docker compose up -d --build
PGPASS=$(grep '^POSTGRES_PASSWORD=' .env | cut -d= -f2-)
migrate -path backend-go/sql/migrations \
  -database "postgres://bitacora:${PGPASS}@127.0.0.1:25432/bitacora?sslmode=disable" up
docker compose restart bitacora-ops-app
# http://127.0.0.1:8081 → /setup wizard
```

To develop with the backend on your machine (`go run`) and run the tests the way CI does: **[docs/desarrollo.md](docs/desarrollo.md)**.

---

## How it is built

```mermaid
flowchart LR
    U[Browser] -->|"HTTP :8081"| C[Caddy]
    U -->|":8082 add-ons"| C
    C --> A["bitacora-ops-app<br/>Go + embedded Angular"]
    A --> D[("PostgreSQL 18<br/>bitacora-ops-db")]
    A -->|SMTP| M[Mail server]
    A -.->|"optional, read-only"| G[GLPI]
```

There are three containers:

- **Caddy** is the only entry point.
- **bitacora-ops-app** is a Go binary that serves the API and the compiled Angular frontend from the same file. Scheduled jobs (shift reports, reminders, daily digest, backups, GLPI import) run in the same process.
- **PostgreSQL 18** stores the data.

There is no Redis, no message queue and no Kubernetes. Details in **[docs/arquitectura.md](docs/arquitectura.md)**.

| Part | Technology |
| --- | --- |
| Backend | Go 1.27, standard `net/http`, `sqlc` + `pgx` (typed SQL, no ORM) |
| Frontend | Angular 22 (standalone, signals, zoneless), Angular CDK, pnpm |
| Database | PostgreSQL 18, migrations with `golang-migrate` |
| Proxy | Caddy 2 (also terminates HTTPS in production) |
| Security | JWT with a revocation list, bcrypt cost 12, TOTP MFA, AES-256-GCM for secrets at rest, rate limiting in Postgres, audit log of every write |
| Map | Leaflet on OpenStreetMap, your own tile server, or no background |

---

## Repository layout

| Folder | Contents |
| --- | --- |
| [`backend-go/`](backend-go/README.md) | Go API, SQL migrations, `sqlc` queries and command-line tools (ETL, escalation comparator, territory seed, data model document). |
| [`frontend-v2/`](frontend-v2/README.md) | Angular app. |
| `seed/` | Optional data to load, such as Chile's administrative divisions. |
| `scripts/` | Utilities: build the frontend to run Go locally, and recreate the ETL rehearsal database. |
| `docs/` | Documentation, architecture decisions (`adr/`) and history (`history/`). |
| [`TAREAS.md`](TAREAS.md) | What is done, what is in review and what is left before the cutover. |
| `respaldos/` | Legacy backups and data for the ETL. **Not committed to git**: it contains personal data. |
| `spec/` | Internal specification of the rewrite. **Not committed to git.** |

---

## Documentation

The detailed documentation is in Spanish.

| Document | For | Contents |
| --- | --- | --- |
| [User guide](docs/guia-de-uso.md) | Analysts and administrators | What each screen does and how to use it |
| [Installation](docs/instalacion.md) | Installers | Development and production, step by step |
| [Configuration](docs/configuracion.md) | Installers | Every environment variable, what is configured from the app and how to prepare GLPI |
| [Operations](docs/operacion.md) | Server maintainers | Backups, upgrades, monitoring and common problems |
| [Architecture](docs/arquitectura.md) | Developers | How the parts connect, security and permissions |
| [API](docs/api.md) | Developers and integrators | Every route, who can use it and the error format |
| [Data model](docs/modelo-de-datos.md) | Developers | Tables by domain and how they relate (generated from the schema) |
| [Development](docs/desarrollo.md) | Developers | Local environment, tests, conventions and how to add things |
| [Migrating from the legacy version](docs/migracion-legacy.md) | Whoever runs the cutover | ETL, verification and escalation comparator |
| [Decisions (ADR)](docs/adr/) | Everyone | Why each choice was made |
| [Changelog](docs/history/CHANGELOG.md) | Everyone | What was built and when |

---

## License

Business Source License 1.1, see [`LICENSE.md`](LICENSE.md). Third-party notices (ODbL territory data, fonts and libraries) are in [`THIRD-PARTY-NOTICES.md`](THIRD-PARTY-NOTICES.md).
