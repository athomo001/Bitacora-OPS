# Instalación

Cómo levantar Bitácora Ops en un equipo de desarrollo y en un servidor de producción.

- [1. Qué se instala](#1-qué-se-instala)
- [2. Requisitos](#2-requisitos)
- [3. Instalación en desarrollo](#3-instalación-en-desarrollo)
- [4. Primer ingreso: el asistente /setup](#4-primer-ingreso-el-asistente-setup)
- [5. Instalación en producción](#5-instalación-en-producción)
- [6. Después de instalar](#6-después-de-instalar)
- [7. Problemas comunes](#7-problemas-comunes)

---

## 1. Qué se instala

```mermaid
flowchart TB
    subgraph host["Servidor (docker compose, proyecto bitacora-rewrite)"]
        caddy["bitacora-ops-proxy<br/>Caddy 2<br/>:8081 app · :8082 complementos"]
        app["bitacora-ops-app<br/>binario Go + Angular<br/>:8080 app · :8082 complementos"]
        db[("bitacora-ops-db<br/>PostgreSQL 18<br/>:25432 solo localhost")]
        caddy --> app --> db
    end
    user[Usuarios] --> caddy
```

| Contenedor | Imagen | Puerto en el servidor | Para qué |
| --- | --- | --- | --- |
| `bitacora-ops-proxy` | `caddy:2-alpine` | `127.0.0.1:8081` → app, `127.0.0.1:8082` → complementos | Único punto de entrada. En producción también termina HTTPS. |
| `bitacora-ops-app` | se construye con `backend-go/Dockerfile` | ninguno (solo red interna) | API + frontend. Corre como usuario sin privilegios en una imagen *distroless*. |
| `bitacora-ops-db` | `postgres:18` | `127.0.0.1:25432` | Base de datos `bitacora`, usuario `bitacora`. Datos en el volumen `bitacora-rewrite_bitacora-db-data`. |

> Los puertos se publican **solo en 127.0.0.1** a propósito: desde otra máquina no se llega hasta que configures el acceso en producción (sección 5).

---

## 2. Requisitos

| Para | Necesitas | Versión |
| --- | --- | --- |
| Correr la aplicación | Docker con Docker Compose v2 | reciente |
| Desarrollar el backend | Go | 1.27 |
| Desarrollar el frontend | Node.js y pnpm | Node ≥ 24.15, pnpm 12 |
| Regenerar consultas SQL | [`sqlc`](https://sqlc.dev) | reciente |

Para solo **usar** la aplicación basta con Docker. La imagen trae Go, Angular y las migraciones de la base.

---

## 3. Instalación en desarrollo

### Paso 1. Variables de entorno

```bash
cp .env.example .env
```

Los valores de ejemplo funcionan para desarrollo tal cual. Qué significa cada uno: [configuracion.md](configuracion.md).

### Paso 2. Levantar los contenedores

```bash
docker compose up -d --build
```

La primera construcción tarda varios minutos (instala dependencias de Angular y compila todo). Comprueba que quedaron arriba:

```bash
docker compose ps
```

```text
NAME             STATUS                  PORTS
bitacora-ops-app     Up 20 seconds           8080/tcp
bitacora-ops-proxy   Up 20 seconds           127.0.0.1:8081->80/tcp, 127.0.0.1:8082->8082/tcp
bitacora-ops-db      Up 30 seconds (healthy) 127.0.0.1:25432->5432/tcp
```

### Paso 3. Las tablas se crean solas

No hay que hacer nada: al arrancar, la aplicación crea las tablas que falten y recién entonces atiende. En una actualización aplica solo los cambios nuevos. Para verlo en el log:

```bash
docker compose logs bitacora-ops-app | grep migraciones
```

```text
{"time":"…","level":"INFO","msg":"migraciones aplicadas","desde":0,"hasta":78}
```

Si una migración falla, la aplicación **no arranca** y el log dice cuál fue. Así nunca queda funcionando con la base a medias (ver [Problemas comunes](#7-problemas-comunes)).

### Paso 4. Abrir la aplicación

Entra a **<http://127.0.0.1:8081>**. Con la base vacía, cualquier ruta lleva al asistente `/setup` (siguiente sección).

Para comprobar que responde sin abrir el navegador:

```bash
curl http://127.0.0.1:8081/api/health/ready
```

```json
{"status":"ready"}
```

---

## 4. Primer ingreso: el asistente /setup

El asistente aparece **una sola vez**, mientras no exista ningún administrador.

```mermaid
flowchart LR
    A["Entrar a la app"] --> B{"¿Ya hay<br/>administrador?"}
    B -- No --> C["/setup"]
    C --> D["Elegir módulos:<br/>SOC · NOC · Ticketera"]
    D --> E["Crear el primer<br/>administrador"]
    E --> F["/login"]
    B -- Sí --> F
```

1. **Módulos.** Marca SOC, NOC, Ticketera o cualquier combinación. Si marcas solo Ticketera, la instalación queda "solo Ticketera". Se pueden cambiar después en *Administración → Módulos*.
2. **Administrador.** Usuario, correo y contraseña del primer admin. Para esta cuenta la contraseña debe tener **al menos 12 caracteres**. El resto de los usuarios sigue el mínimo configurable (6 por defecto).

### Alternativa: crear el admin desde `.env`

En pruebas automáticas o ambientes desechables puedes saltarte el asistente. Si al arrancar la base no tiene administrador y están definidas estas variables, la aplicación lo crea y da el setup por hecho:

```dotenv
BOOTSTRAP_ADMIN_USERNAME=admin
BOOTSTRAP_ADMIN_EMAIL=admin@ejemplo.cl
BOOTSTRAP_ADMIN_PASSWORD=una-clave-de-12-o-mas
BOOTSTRAP_MODULES=both        # both | soc | noc | tickets
```

Si ya existe un administrador, estas variables **se ignoran**: no crean usuarios ni cambian claves. En producción déjalas vacías y usa el asistente.

---

## 5. Instalación en producción

Es la misma composición de desarrollo con cinco cambios: secretos propios, HTTPS, URLs públicas, respaldos fuera del contenedor y acceso desde la red.

### Paso 1. Secretos propios

Genera valores nuevos. **Nunca** uses los del ejemplo.

```bash
openssl rand -hex 24      # POSTGRES_PASSWORD (hex: va dentro de una URL)
openssl rand -base64 48   # JWT_SIGNING_KEY
openssl rand -base64 32   # APP_ENCRYPTION_KEY (exactamente 32 bytes en base64)
```

> **Guarda `APP_ENCRYPTION_KEY` en un lugar seguro fuera del servidor.** Con ella se cifran la contraseña SMTP, los secretos MFA y los respaldos automáticos sin frase. Si se pierde, esos datos quedan ilegibles.

### Paso 2. `.env` de producción

```dotenv
POSTGRES_PASSWORD=<generada>
JWT_SIGNING_KEY=<generada>
APP_ENCRYPTION_KEY=<generada>
PUBLIC_BASE_URL=https://bitacora.ejemplo.cl
COMPLEMENTS_PUBLIC_URL=https://bitacora.ejemplo.cl:8443
RATE_LIMIT_DISABLED=
RATE_LIMIT_RESET_SECRET=
BOOTSTRAP_ADMIN_USERNAME=
BOOTSTRAP_ADMIN_EMAIL=
BOOTSTRAP_ADMIN_PASSWORD=
```

- `PUBLIC_BASE_URL` es la dirección con la que los usuarios entran. Se usa en los enlaces de los correos (restablecer contraseña, enlace público de tickets).
- `COMPLEMENTS_PUBLIC_URL` debe ser **otro origen**: otro puerto u otro subdominio (por ejemplo `https://complementos.ejemplo.cl`). Así un complemento no puede leer la sesión de la aplicación.

### Paso 3. HTTPS y puertos

El repositorio trae `docker-compose.produccion.yml` listo (su `Caddyfile.produccion` viene dentro de la imagen del proxy): no hay que editarlo, toma las direcciones del `.env`. Agrega esta línea al `.env` y desde ahí todos los `docker compose …` de esta guía los usan solos (Docker Compose 2.24 o más nuevo):

```dotenv
COMPOSE_FILE=docker-compose.yml:docker-compose.produccion.yml
```

En Windows el separador es `;` en vez de `:`.

- Caddy obtiene y renueva el certificado solo (Let's Encrypt) y manda HTTP a HTTPS. El servidor necesita los puertos 80, 443 y 8443 abiertos y el dominio apuntando a él.
- **Red interna sin salida a internet:** Let's Encrypt no sirve. Usa el certificado de tu organización con `HTTPS_MODE` (más abajo, [HTTPS con un certificado propio](#https-con-un-certificado-propio)), sin `docker-compose.produccion.yml`.
- HTTPS no es solo por seguridad: sin él, el navegador admite 6 conexiones por sitio y con 6 pestañas abiertas la aplicación se queda esperando.

Si ya tenías tu propio `Caddyfile` y un `docker-compose.override.yml`, pueden seguir igual: este paso es para instalaciones nuevas.

**Sin dominio ni HTTPS** (por ejemplo, un servidor interno al que se entra por IP): no uses `docker-compose.produccion.yml`. Elige los puertos en el `.env`; tienen que coincidir con los de las URLs:

```dotenv
PUBLIC_BASE_URL=http://10.0.0.5:4400
COMPLEMENTS_PUBLIC_URL=http://10.0.0.5:4401
APP_PORT=4400
COMPLEMENTS_PORT=4401
CADDY_BIND_ADDR=0.0.0.0     # 127.0.0.1 = solo se entra desde el propio servidor
```

Pon la dirección con la que entra la gente, no `127.0.0.1`. Con ella se arman los enlaces de los correos, los enlaces públicos y el calendario, y desde ella se cargan los complementos. Con `127.0.0.1`, además, la app se comporta como en un equipo de desarrollo: acepta los secretos de ejemplo.

#### HTTPS con un certificado propio

Para un servidor interno con el certificado de tu organización (por IP o por un nombre interno), sin Let's Encrypt y sin `docker-compose.produccion.yml`. Se parte del ejemplo anterior por HTTP y se enciende HTTPS con una sola variable del `.env`:

| `HTTPS_MODE` | Qué queda |
| --- | --- |
| `off` (por defecto) | Solo HTTP. |
| `both` | HTTP y HTTPS a la vez, cada uno en su puerto. |
| `only` | Solo HTTPS. Los puertos HTTP no muestran la app: redirigen a las URL `https://` (quien tenga guardada la dirección vieja llega igual). |

1. **Deja el certificado y su llave en una carpeta del servidor**, en PEM. El certificado debe incluir la cadena intermedia y nombrar la IP o el nombre con que se entra (SAN). Por ejemplo:

   ```bash
   sudo mkdir -p /opt/certs/bitacora
   sudo cp cert.pem key.pem /opt/certs/bitacora/
   sudo chmod 750 /opt/certs/bitacora && sudo chmod 600 /opt/certs/bitacora/key.pem
   ```

   La llave puede ser de root con permisos `600`: el proxy corre como root. Para comprobar que la llave es la del certificado, los dos comandos deben dar lo mismo:

   ```bash
   sudo openssl x509 -in /opt/certs/bitacora/cert.pem -noout -pubkey | sha256sum
   sudo openssl pkey -in /opt/certs/bitacora/key.pem -pubout | sha256sum
   ```

2. **Configura el `.env`.** Ejemplo de solo HTTPS:

   ```dotenv
   HTTPS_MODE=only
   TLS_DIR=/opt/certs/bitacora
   TLS_CERT_FILE=cert.pem
   TLS_KEY_FILE=key.pem
   CADDY_BIND_ADDR=0.0.0.0
   HTTPS_BIND_PORT=9443
   COMPLEMENTS_HTTPS_BIND_PORT=9444
   PUBLIC_BASE_URL=https://10.0.0.5:9443
   COMPLEMENTS_PUBLIC_URL=https://10.0.0.5:9444
   HTTP_BIND_PORT=4400          # con only, solo redirige a PUBLIC_BASE_URL
   COMPLEMENTS_BIND_PORT=4401   # con only, solo redirige a COMPLEMENTS_PUBLIC_URL
   ```

   - Los cuatro puertos (`HTTP_BIND_PORT`, `HTTPS_BIND_PORT`, `COMPLEMENTS_BIND_PORT`, `COMPLEMENTS_HTTPS_BIND_PORT`) se publican en todos los modos: tienen que estar libres en el servidor (`ss -ltnp` muestra los ocupados).
   - Los puertos de las URL tienen que ser los publicados: el de `PUBLIC_BASE_URL` es `HTTPS_BIND_PORT` si la URL es `https://`, o `HTTP_BIND_PORT` si es `http://`. Lo mismo con los complementos. Si no coinciden, el proxy lo avisa en su log (puede estar bien si un NAT o un balanceador reenvía los puertos).
   - **Con `both`**, las dos direcciones funcionan, pero `PUBLIC_BASE_URL` decide cuál va en los correos y enlaces. Los complementos solo abren desde esa dirección, y su URL tiene que ser `https://`. Si la gente debe entrar por las dos, usa `only`.

3. **Levanta.** No hay archivos que copiar: la configuración del proxy viene dentro de su imagen y todo lo demás sale del `.env`.

   ```bash
   docker compose pull
   docker compose up -d
   docker compose logs bitacora-ops-proxy | head
   ```

   La primera línea del log dice el modo, por ejemplo `bitacora-ops-proxy: HTTPS_MODE=only (app https://10.0.0.5:9443, …)`. Si algo no calza, el proxy no levanta y el log dice qué corregir:

   | Mensaje | Qué hacer |
   | --- | --- |
   | `necesita el certificado …` o `necesita la llave …` | El archivo no está en `TLS_DIR` con ese nombre (`TLS_CERT_FILE`, `TLS_KEY_FILE`). |
   | `necesita COMPLEMENTS_PUBLIC_URL con https://` | Con HTTPS encendido los complementos van por HTTPS: `https://<host>:<COMPLEMENTS_HTTPS_BIND_PORT>`. |
   | `HTTPS_MODE=only necesita PUBLIC_BASE_URL con https://` | Cambia la URL a `https://<host>:<HTTPS_BIND_PORT>`, o usa `both`. |
   | `HTTPS_MODE vale «…»` | Solo valen `off`, `both` y `only`. |

4. **Prueba desde otro equipo**: `curl --cacert ca.pem -I https://10.0.0.5:9443` (con `ca.pem` la autoridad de tu organización) debe responder, y el navegador no debe mostrar aviso de certificado. Con un certificado de una autoridad interna, esa autoridad tiene que estar instalada en los equipos de los usuarios.

Para volver a HTTP basta `HTTPS_MODE=off` y URLs `http://` en el `.env`, y otra vez `docker compose up -d`.

### Paso 4. Carpeta de respaldos

En producción las copias quedan en `respaldos-app/`, junto al `docker-compose.yml`. La aplicación corre con el usuario sin privilegios `65532`. Dale la carpeta antes de arrancar:

```bash
mkdir -p respaldos-app && sudo chown 65532:65532 respaldos-app
```

> **Por qué importa:** sin el `chown` la aplicación no puede escribir las copias. Después de instalar, prueba con *Administración → Respaldos → Crear copia ahora* y revisa que el archivo aparezca en `respaldos-app/`.

### Paso 5. Levantar y configurar

```bash
docker compose pull        # baja la última versión publicada: no compila nada
docker compose up -d       # al arrancar, la app crea sus tablas
```

No uses `--build` aquí: obliga a compilar en el servidor aunque la imagen exista.

Entra a `https://bitacora.ejemplo.cl` y completa el asistente `/setup`.

---

## 6. Después de instalar

Orden recomendado. Todo se hace desde **Administración**:

| # | Dónde | Qué |
| --- | --- | --- |
| 1 | **Correo** | Servidor SMTP y remitente; envía un correo de prueba. Sin esto no salen reportes, avisos ni restablecimientos de contraseña. |
| 2 | **Marca** | Logo, favicon, nombre y fuente. |
| 3 | **Usuarios y grupos** | Usuarios, grupos de permisos, cargos y largo mínimo de contraseña (6 por defecto). |
| 4 | **Organizaciones y servicios** | Clientes, sus servicios y fuentes de log. |
| 5 | **Equipos** | Equipos internos, contratas y equipos de guardia con sus integrantes. |
| 6 | **Turnos** | Turnos de trabajo (horario y destinatarios del reporte de cierre) y las guardias. |
| 7 | **Checklist** | Plantillas de inicio y cierre de turno. |
| 8 | **Escalamiento** | Políticas y grupos de contacto. |
| 9 | **Respaldos** | Copia automática diaria y su destino. |

---

## 7. Problemas comunes

| Síntoma | Causa | Solución |
| --- | --- | --- |
| `bitacora-ops-app` se reinicia y el log dice `DATABASE_URL no configurada`, `JWT_SIGNING_KEY no configurada` o `APP_ENCRYPTION_KEY no configurada` | Falta la variable. | Defínela en `.env` y ejecuta `docker compose up -d`. |
| El log dice que la clave de cifrado es inválida | `APP_ENCRYPTION_KEY` no son 32 bytes en base64. | Genera una con `openssl rand -base64 32`. |
| `bitacora-ops-app` se reinicia y el log dice `no se pudo aplicar las migraciones` | Una migración falló al arrancar. | El log dice cuál y por qué. Corrige la causa y vuelve a `docker compose up -d`. |
| El log dice `la migración N quedó a medias (base "dirty")` | Una migración se cortó a la mitad. | Haz un respaldo, revisa qué alcanzó a hacer y marca la versión con `migrate … force N-1` ([golang-migrate](https://github.com/golang-migrate/migrate)); al reiniciar, la app la vuelve a aplicar. |
| El log dice `falta schema_migrations` | Base creada a mano, sin el registro de migraciones. | Marca la versión que tiene con `migrate … force <versión>`; la app sigue desde ahí. |
| No llega a `127.0.0.1:8081` | Caddy no está arriba (por ejemplo, después de reconstruir solo la app). | `docker compose up -d` (sin nombre de servicio) para levantar los tres. |
| La pantalla no se actualiza sola (hay que recargar) | El proxy retiene los eventos en vivo. | Agrega `flush_interval -1` en el `reverse_proxy` de la app. |
| Al probar, "demasiados intentos" frena el login | 5 contraseñas malas seguidas, o 20 desde la misma IP en 15 minutos. | En desarrollo: `RATE_LIMIT_DISABLED=true`. En producción: espera, o usa `RATE_LIMIT_RESET_SECRET` (ver [operacion.md](operacion.md#desbloquear-el-login)). |
| En Windows con OneDrive, el build falla con "invalid file request" en una carpeta nueva | OneDrive bloquea archivos que todavía está sincronizando. | Borra y vuelve a crear la carpeta, o pausa la sincronización mientras construyes. Después, `docker compose up -d`. |
| Los correos no salen | SMTP sin configurar o mal configurado. | *Administración → Correo → Enviar prueba*; el error aparece ahí. Los reportes fallidos quedan en *Reportes de turno* con su causa. |
