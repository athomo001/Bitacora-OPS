# Configuración

Bitácora Ops se configura en dos lugares:

1. **Variables de entorno** (archivo `.env`). Son lo que el servidor necesita para arrancar: secretos, direcciones y carpetas. Se cambian editando `.env` y reiniciando.
2. **Administración** dentro de la aplicación. Ahí está todo lo demás: correo, marca, módulos, turnos, permisos y respaldos. Se guarda en la base, se cambia sin reiniciar y queda en la Auditoría.

- [1. Variables de entorno](#1-variables-de-entorno)
- [3. Lo que se configura desde la aplicación](#3-lo-que-se-configura-desde-la-aplicación)
- [4. Módulos y funcionalidades](#4-módulos-y-funcionalidades)

---

## 1. Variables de entorno

Docker Compose lee el `.env` de la raíz del repositorio y le pasa los valores al contenedor `bitacora-ops-app`. La plantilla es [`.env.example`](../.env.example).

### Obligatorias

Sin estas, el servidor no arranca y escribe en el log cuál falta.

| Variable | Tipo | Descripción |
| --- | --- | --- |
| `POSTGRES_PASSWORD` | texto | Contraseña del usuario `bitacora` de PostgreSQL. Compose arma con ella `DATABASE_URL`. Va dentro de una URL: solo letras y números (`openssl rand -hex 24`). |
| `JWT_SIGNING_KEY` | texto largo aleatorio | Firma las sesiones (JWT) y los accesos de los complementos. Si la cambias, todas las sesiones abiertas se cierran. |
| `APP_ENCRYPTION_KEY` | 32 bytes en base64 | Clave AES-256-GCM para los secretos guardados en la base: contraseña SMTP, secretos MFA y frase de los respaldos automáticos. Genérala con `openssl rand -base64 32`. **Cambiarla con datos cargados deja esos secretos ilegibles.** |

### Recomendadas

| Variable | Por defecto | Descripción |
| --- | --- | --- |
| `PUBLIC_BASE_URL` | `http://localhost` (en el compose: `http://127.0.0.1:8081`) | Dirección pública de la aplicación. Se usa en los enlaces de los correos (restablecer contraseña, enlace público de tickets, dotación compartida). |
| `COMPLEMENTS_PUBLIC_URL` | `http://127.0.0.1:8082` | Dirección pública del origen aislado de los complementos. Debe ser **otro origen** que la app (otro puerto u otro subdominio). |
| `HTTPS_MODE` | `off` | HTTPS con un certificado propio: `off` solo HTTP; `both` HTTP y HTTPS a la vez; `only` solo HTTPS, y los puertos HTTP redirigen a las URL `https://`. Con `both` u `only` el proxy revisa al arrancar el certificado, las URL y los puertos, y no levanta si algo no calza. Ver [instalacion.md](instalacion.md#https-con-un-certificado-propio) y la tabla de abajo. No aplica a `docker-compose.produccion.yml` (Let's Encrypt). |
| `HTTP_BIND_PORT` | `8081` | Puerto del servidor por el que se entra a la app por HTTP (con `HTTPS_MODE=only`, solo redirige). Si `PUBLIC_BASE_URL` es `http://`, debe ser su puerto. El nombre antiguo `APP_PORT` sigue valiendo si este no está. |
| `HTTPS_BIND_PORT` | `8443` | Puerto del servidor para la app por HTTPS (`HTTPS_MODE` en `both` u `only`). Si `PUBLIC_BASE_URL` es `https://`, debe ser su puerto. |
| `COMPLEMENTS_BIND_PORT` | `8082` | Puerto del servidor para los complementos por HTTP. Si `COMPLEMENTS_PUBLIC_URL` es `http://`, debe ser su puerto. El nombre antiguo `COMPLEMENTS_PORT` sigue valiendo si este no está. |
| `COMPLEMENTS_HTTPS_BIND_PORT` | `8444` | Puerto del servidor para los complementos por HTTPS. Con HTTPS encendido, `COMPLEMENTS_PUBLIC_URL` debe usar este puerto con `https://`: el navegador bloquea el contenido mixto. |
| `TLS_DIR` | `./certs` | Carpeta del servidor con el certificado propio y su llave (PEM). Se monta de solo lectura en el proxy. Solo se usa con `HTTPS_MODE` en `both` u `only`. |
| `TLS_CERT_FILE`, `TLS_KEY_FILE` | `cert.pem`, `key.pem` | Nombres del certificado (con la cadena intermedia) y de la llave dentro de `TLS_DIR`. |
| `CADDY_BIND_ADDR` | `127.0.0.1` | Dónde escucha el proxy: `127.0.0.1` solo el propio equipo; `0.0.0.0` toda la red. |
| `BACKUP_DIR` | En el compose: `/backups`, en el volumen `bitacora-backups` | Carpeta de las copias de seguridad. Sobrevive al recrear el contenedor; en producción conviene además una carpeta del servidor (ver [instalacion.md](instalacion.md#paso-4-publicar-los-puertos-y-guardar-los-respaldos-fuera-del-contenedor)). |

### Opcionales

| Variable | Por defecto | Descripción |
| --- | --- | --- |
| `HTTP_ADDR` | `:8080` | Dirección donde escucha la aplicación dentro del contenedor. |
| `COMPLEMENTS_ADDR` | `:8082` | Dirección del origen de los complementos dentro del contenedor. |
| `DATABASE_URL` | la arma el compose | Cadena de conexión a PostgreSQL. Solo hace falta definirla al correr el binario fuera de Docker. |
| `BACKUP_PASSPHRASE` | vacío | Frase para cifrar o abrir respaldos cuando la petición no trae una. Para copias nuevas, mínimo 12 caracteres. |
| `RATE_LIMIT_RESET_SECRET` | vacío | Secreto para `POST /api/system/rate-limit-reset`, la válvula de emergencia para desbloquear el login. Vacío = la ruta responde 404 (no existe). |
| `RATE_LIMIT_DISABLED` | vacío | `true`, `1`, `yes` o `sí` apaga los límites de intentos. **Solo funciona si `PUBLIC_BASE_URL` es local** (`localhost` o `127.0.0.1`); en cualquier otro caso se ignora y queda un error en el log. |
| `APP_VERSION` | vacío | Versión que se informa a los complementos por su API interna. |
| `MIGRATE_ON_START` | `true` | La app crea y actualiza las tablas al arrancar. `false` deja las migraciones a mano (`migrate … up`). |

### Administrador inicial automático

Solo se usan si la base **no tiene ningún administrador**. Si ya existe uno, se ignoran.

| Variable | Descripción |
| --- | --- |
| `BOOTSTRAP_ADMIN_USERNAME` | Usuario del primer administrador. |
| `BOOTSTRAP_ADMIN_EMAIL` | Su correo. |
| `BOOTSTRAP_ADMIN_PASSWORD` | Su contraseña, de al menos 12 caracteres. |
| `BOOTSTRAP_MODULES` | `both` (por defecto), `soc`, `noc` o `tickets` (instalación solo Ticketera). |

Si se **purga** la base desde Respaldos y estas variables están definidas, el administrador se vuelve a crear solo. Si no lo están, vuelve el asistente `/setup` y pide el **código** que se mostró al purgar. Si se perdió, define estas variables y reinicia.

### Ejemplo completo (producción)

```dotenv
POSTGRES_PASSWORD=Qm4m...generada
JWT_SIGNING_KEY=x9Jc...generada
APP_ENCRYPTION_KEY=dkbE1vL8G50ufsA0EsATSDDsu+F1LAhKNNykSrG9Z3w=
PUBLIC_BASE_URL=https://bitacora.ejemplo.cl
COMPLEMENTS_PUBLIC_URL=https://complementos.ejemplo.cl
RATE_LIMIT_RESET_SECRET=
RATE_LIMIT_DISABLED=
BOOTSTRAP_ADMIN_USERNAME=
BOOTSTRAP_ADMIN_EMAIL=
BOOTSTRAP_ADMIN_PASSWORD=
BOOTSTRAP_MODULES=both
```

> La `APP_ENCRYPTION_KEY` del ejemplo es la de desarrollo. En producción genera una propia.

---

## 3. Lo que se configura desde la aplicación

Todo esto está en **Administración** (solo administradores) y queda registrado en la Auditoría.

| Sección | Qué se configura |
| --- | --- |
| **Usuarios y grupos** | Usuarios y roles; en el panel de cada persona, su nivel en cada área, «Jefe» y permisos extra (los grupos se arman solos). También cargos, largo mínimo de contraseña, cuánto se guardan los datos, borrar los datos personales de una cuenta desactivada, forzar cambio de clave a todos y correos de cumpleaños. |
| **Áreas y niveles** | La gente de cada área: su ficha con Personas (nivel, Jefe, permisos extra), Guardias y Escalamiento; el perfil del área y los niveles N1, N2, N3. |
| **Turnos** | **Guardias** (línea de tiempo, rotación, quién debe estar siempre cubierto, día y hora de cambio, CSV), **turnos de trabajo** (horario, destinatarios del reporte de cierre, personas), **dotación programada** (correo periódico) y **recordatorios** por correo. |
| **Checklist** | Plantillas de inicio y cierre de turno, ítems y quién recibe las alertas de un ítem en rojo. |
| **Escalamiento** | Políticas por servicio, activo o zona; pasos y grupos de contacto. |
| **Avisos por cliente** | Alertas que aparecen al trabajar con un cliente y el catálogo de eventos del informe. |
| **Correo** | Servidor SMTP (con plantillas para Gmail, Microsoft 365 y otros), remitente y correo de prueba. Con el puerto 465 la conexión va cifrada desde el inicio (TLS directo); con los demás, por STARTTLS. |
| **Reportes de turno** | Formato y estado de los reportes de cierre enviados. |
| **Notificaciones** | Hora del resumen diario (08:00, días hábiles de la Agenda), lo que no se apaga, agrupación de avisos iguales y cuántos días guarda la campana. Los correos usan el SMTP de Administración → Correo. |
| **Agenda** | Horario hábil de la Agenda (días y horas; por defecto lunes a viernes de 08:00 a 20:00) y feriados por año. Los feriados de Chile vienen incluidos en la app (`backend-go/internal/agenda/holidays/`, un archivo JSON por país); para otro año o país se agregan ahí o a mano. |
| **Organizaciones y servicios** | Clientes, tipos de organización, servicios y fuentes de log. |
| **Territorio** (NOC) | Regiones, zonas y sitios; importación y activación masiva. Fondo del **Mapa**: OpenStreetMap público (necesita internet; su política solo permite uso bajo), un servidor de mosaicos propio (dirección con `{z}`, `{x}` e `{y}`) o sin fondo (silueta de los países, funciona sin internet). |
| **Inventario** | Tipos de equipo con sus campos y los tipos de responsabilidad (Configuración y sistema, Hardware, Energía y conectividad, Usuario, Mantención en terreno, y los que se agreguen). |
| **Equipos** | Equipos internos, contratas, guardias e integrantes; cobertura territorial (NOC). |
| **Marca** | Nombre, logo, favicon y fuente. |
| **Módulos** | SOC, NOC y Ticketera. |
| **Funcionalidades** | Interruptores de funciones opcionales (sección 4). |
| **GLPI** | Solo con `glpi_sync` encendida. Conexión (URL de `apirest.php`, App-Token, User-Token, validar TLS, tiempo de espera) y prueba; qué se trae (computadores, equipos de red), tipo de computador → tipo de equipo, área dueña, entidad → cliente o «No importar»; importación automática (apagada, cada noche a las 02:00 o cada 6 horas); «Revisar ahora» → «Importar» y el historial de importaciones. **Tickets de GLPI**: encendido, primera carga (días hacia atrás, 90 por defecto), cada cuánto (`5m`, `15m` o solo a mano), entidades que se traen con su cliente, grupo técnico → área, «Sincronizar ahora» y el historial de corridas. **Escribir en GLPI** (apagado por defecto): User-Token de un usuario de GLPI con permiso para crear tickets y seguimientos (cifrado, aparte del de solo lectura), tipo por defecto, cliente → entidad y área → grupo al crear, y la cola de envíos. |
| **Integraciones** | **Reenvío de eventos** a uno o varios SIEM: transporte (Syslog UDP, TCP o TLS con CA propia y mTLS, o HTTP con cabeceras), formato (JSON o RFC 5424) y qué recibe cada uno (auditoría desde un nivel, Bitácora, Escalamiento, Ticketera); «Probar». **Llaves de API** para la API de integraciones: permisos, clientes, área de sus tickets y vencimiento; revocar y ver sus llamadas. Los secretos se guardan con `APP_ENCRYPTION_KEY`. Detalle: [api-integraciones.md](api-integraciones.md). |
| **Respaldos** | Copias manuales y automáticas, destino, retención, restauración, exportación delta y purga. |
| **Auditoría** | Consulta y exportación del registro de eventos. |
| **Complementos** | Subir, publicar y administrar mini-aplicaciones. |

> Un módulo o funcionalidad apagado **desaparece** de los menús. No queda un aviso de "desactivado".

---

## 4. Módulos y funcionalidades

**Módulos** (*Administración → Módulos*). Definen qué tipo de centro es la instalación.

| Módulo | Qué habilita |
| --- | --- |
| **SOC** | Bitácora, turnos, checklist y escalamiento con enfoque de ciberseguridad (servicios y fuentes de log). |
| **NOC** | Lo mismo con enfoque de red: territorio, activos, cobertura de equipos y ventanas de mantención. |
| **Ticketera** | Tickets ITIL. Puede usarse sola. |

SOC y NOC son **áreas**: se encienden en *Administración → Áreas y niveles*. Cada usuario ve las áreas donde está ubicado (su nivel en cada área); Bitácora, Turnos, Escalamiento y Reportes los abre solo el perfil **Operativo** (SOC y NOC lo son por defecto).

**Funcionalidades** (*Administración → Funcionalidades*, tabla `system_features`).

| Código | Nombre | Para qué |
| --- | --- | --- |
| `native_tickets` | Ticketera nativa | La Ticketera. Se maneja desde *Módulos*. |
| `complements` | Complementos | Mini-aplicaciones embebidas. Apagada corta el menú, la administración y su API. |
| `allow_purge` | Permitir purga | Muestra "Purgar base de datos" en Respaldos. **Solo para ambientes de prueba.** |
| `zabbix_inbound` | Ingesta de alertas Zabbix | Reservada para después del corte. |
| `glpi_sync` | Sincronización con GLPI | Importa computadores y equipos de red desde GLPI al Inventario y trae sus tickets a la Ticketera (*Administración → GLPI*). Solo lee de GLPI. |

GLPI, los destinos de Integraciones y los servicios de complementos no pueden usar `localhost`, `127.0.0.1` ni direcciones `169.254.x.x`: escribe el nombre o la IP del equipo. En desarrollo (`PUBLIC_BASE_URL` local) `localhost` sí se puede.

**Preparar GLPI** (una vez): en GLPI, *Configuración → General → API*, prender «API REST» e «Inicio de sesión con token externo» y crear un cliente de API con la IP del servidor de la Bitácora (de ahí sale el App-Token). Crear un usuario de solo lectura con un perfil que vea Computadores y Equipos de red en todas las entidades (recursivo); su token sale de *Preferencias → Claves de acceso remoto*. Para traer tickets, el mismo perfil necesita además leer Tickets (todos, no solo los propios), sus seguimientos, tareas y soluciones (también los privados, para las notas internas), Grupos y Usuarios con su correo. La app toma las fechas de GLPI en la zona horaria de la Agenda; GLPI debe estar en la misma. Los tokens se guardan cifrados con la llave de la instalación.
