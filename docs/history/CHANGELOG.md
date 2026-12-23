# Changelog

Registro de cambios relevantes del proyecto.

> Las entradas `[Rewrite]` registran avance de la reescritura Go/Angular especificada en `spec/` (ver `spec/02-alcance-y-roadmap.md`), fase por fase. No llevan número de versión de `package.json` porque documentan spec/decisiones/código de un sistema todavía no desplegado — el sistema en producción sigue siendo el de las entradas versionadas de abajo hasta el corte (Fase 14).

## [Rewrite] HTTPS con certificado propio: HTTPS_MODE - 2026-12-23

- **`HTTPS_MODE` en `.env`**: `off` (por defecto) solo HTTP, `both` HTTP y HTTPS a la vez, `only` solo HTTPS con los puertos HTTP redirigiendo a las URL `https://`. Usa el certificado de `TLS_DIR`, sin Let's Encrypt ([instalación](../instalacion.md#https-con-un-certificado-propio), [configuración](../configuracion.md)).
- **El proxy revisa la configuración al arrancar** (`scripts/proxy-arranque.sh`) y no levanta si algo no calza: falta el certificado o la llave, complementos por HTTP con HTTPS encendido, `PUBLIC_BASE_URL` sin `https://` con `only`, un modo desconocido o una URL sin esquema. Avisa, sin detenerse, si el puerto de una URL no es el publicado. El motivo sale en `docker compose logs bitacora-ops-proxy`.
- **Imagen propia del proxy** (`ghcr.io/athomo001/bitacora-ops-proxy`, misma versión que la app): trae adentro el `Caddyfile`, el `Caddyfile.produccion` y el script de arranque. En el servidor bastan `docker-compose.yml` y `.env`; la instalación y las actualizaciones son `docker compose pull` y `docker compose up -d`.
- **Al actualizar**: baja el `docker-compose.yml` nuevo una vez (ahora usa la imagen del proxy) y luego `docker compose pull && docker compose up -d`. **Cambia el comportamiento**: antes, un certificado en `TLS_DIR` encendía HTTPS solo. Ahora hace falta `HTTPS_MODE=both` u `only`; sin eso, queda solo HTTP. `docker-compose.produccion.yml` (Let's Encrypt) no cambia.
- **CI**: workflow `Proxy`, que prueba los tres modos y los errores con la imagen del proxy (`scripts/proxy-arranque.test.sh`) y lee los dos compose.

## [Rewrite] Aislamiento por departamento - 2026-12-23

**Cambio grande: los departamentos ya no comparten información** ([ADR 0014](../adr/0014-aislamiento-por-departamento.md), [qué ve cada uno](../guia-de-uso.md#departamentos-qué-ve-cada-uno)). Se comparten la Ticketera, la Gestión CSM, las guardias, el directorio y los clientes; el inventario lo ven todos y lo modifica su departamento dueño. Se hizo en seis fases:

1. **Bitácora**: solo el perfil Operativo de SOC y NOC, el administrador y el auditor. SOC ve SOC y General; NOC, NOC y General. TI trabaja desde la Ticketera.
2. **Base**: quien no tiene áreas no ve tickets (salvo los que creó), inventario ni agenda. Cada CSM tiene un alcance explícito («todo», o departamentos y áreas). Cada cliente dice qué departamentos lo atienden (Organizaciones, columna Departamentos).
3. **Escalamiento**: políticas, incidentes, intentos, pools y RACI por departamento; una política puede quedar solo para un área («También la ven»).
4. **Turnos, checklists, Dotación y reportes**: cada turno de trabajo tiene área dueña; checklists, cierres, relevo, la grilla de Dotación y el historial de reportes se ven en su departamento. Las guardias las ven todos. Los enlaces de TV de Teletrabajo eligen sus áreas.
5. **Inventario**: todos lo ven; crea, edita, importa y pide la baja el departamento del área dueña. Las áreas responsables de otro departamento solo **Registran trabajo**. Cada equipo muestra su departamento dueño.
6. **Admin de departamento y pizarrón**: el administrador nombra admins de cada departamento (Áreas y niveles → un departamento → Admins). Un admin de departamento ve en Administración solo Usuarios y grupos, con la gente de sus áreas: crea cuentas con rol usuario, las edita, las ubica en sus áreas y maneja los grupos de sus áreas; no cambia roles, no da de baja ni da permisos compartidos. El pizarrón de la sala es uno por departamento.

- **Al actualizar**: migraciones `000080` a `000083`. **Cambia lo que ve cada persona**: arma los departamentos (un área sin departamento no comparte con nadie: pon a SOC y NOC juntos), ubica en un área a quien no tenga y revisa el alcance de las CSM (las que no tenían quedaron con «todo»). Lo existente de escalamiento, turnos, reportes y el pizarrón quedó en SOC; las políticas de SOC y NOC, visibles para las dos; los clientes, en todos los departamentos. Los enlaces de Teletrabajo anteriores, sin áreas, siguen mostrando a todos: créalos de nuevo. Los administradores actuales siguen viendo todo. Pasos: [operación](../operacion.md#3-actualizar-a-una-versión-nueva).
- **API**: `PUT /api/departments/{id}/admins`; las rutas de usuarios, grupos, ubicación, áreas y niveles aceptan también al admin de departamento; `GET /api/users/me/capabilities` trae `departmentAdmin`; `GET/PUT /api/notes/admin` son por departamento ([api.md](../api.md)).

## [Rewrite] Repositorio nuevo: Bitacora-OPS - 2026-12-16

- El proyecto sigue en `github.com/athomo001/Bitacora-OPS`, con historial nuevo. El módulo de Go pasa a `github.com/athomo001/Bitacora-OPS/backend-go`.
- **Logo propio** en vectorial (`frontend-v2/public/brand/`): claro, oscuro y chico. Va en la pestaña, la barra lateral, el login y el README; si la instalación sube su logo en Marca, manda ese.
- Ejemplos, pruebas y muestras de correo usan nombres inventados.
- `.gitignore` más estricto (claves, bases, respaldos, planillas, correos, capturas de red) y una carpeta `privado/` para datos propios.
- El README muestra las pantallas, con datos inventados (`docs/img/pantallas/`), y tiene versión en inglés (`README.en.md`).
- `scripts/hooks/pre-commit`: detiene el commit si trae nombres de la empresa o de clientes (`docs/desarrollo.md` §4).
- Se quita `ISSUES.md`, el plan de trabajo del legacy.

## [Rewrite] Login sin bloqueos ajenos, plazos de los datos y código al reinstalar - 2026-12-16

- **Login**: 5 contraseñas malas ya no bloquean la cuenta. Esa persona espera 30 segundos desde esa red, y cada fallo más duplica la espera, hasta 15 minutos. Nadie puede dejar afuera a otro, y la respuesta es la misma exista o no el usuario. El límite por IP sube de 5 a 20 fallos cada 15 minutos, porque una oficina entera comparte IP.
- **Reinstalar tras una purga**: la pantalla muestra un código y el asistente lo pide. Antes, el primero que abriera la página quedaba como administrador. Con `BOOTSTRAP_ADMIN_*` en el `.env` no hace falta.
- **Cuánto se guardan los datos** (Administración → Usuarios y grupos): la Auditoría, 1 año. Entradas y tickets, sin límite; se puede elegir un plazo desde 3 años. Un ticket abierto no se borra nunca.
- **Borrar datos personales**: a una cuenta desactivada se le pueden borrar nombre, correo, teléfono y notas. Lo que hizo queda como «Persona eliminada».
- **Login**: los temas usan la fuente Geist en vez de Gotham, que es comercial.
- **Al actualizar**: migración `000070`. **La Auditoría de más de 1 año se borra al arrancar**; si la necesitas, descarga un respaldo antes.

## [Rewrite] Aviso de privacidad con registro, login más simple y límite por consulta - 2026-12-16

- **Aviso de privacidad**: queda guardado quién lo aceptó, qué versión y cuándo, y también en la Auditoría. Vale en cualquier equipo: ya no se pregunta de nuevo por cada navegador. El texto explica además qué se guarda en el navegador.
- **Login**: los temas Moderno y Surrealismo comparten un solo formulario. Decía que la sesión dura 2 o 4 horas; dura 8. El error de un intento anterior ya no queda a la vista al pedir el código de verificación. «¿Olvidaste tu contraseña?» funciona con teclado.
- **Base de datos**: una consulta que pasa de 60 segundos se corta, para que no frene a los demás. Respaldar, restaurar, purgar y pasar un delta no tienen ese límite.
- **Accesibilidad**: el CI revisa etiquetas y uso con teclado en cada pantalla (`pnpm run lint`). Se corrigió lo que encontró en Tickets, Entradas, Inventario y Mi equipo.
- **Código**: las rutas y las tareas programadas están separadas por tema en `cmd/server/`; antes eran una sola función de más de mil líneas.
- **Al actualizar**: migración `000069`. Todas las personas aceptan el aviso una vez más en su próximo ingreso.

## [Rewrite] LDAP con reglas - 2026-12-16

- **Reglas**: un grupo del dominio corresponde a un departamento de la Bitácora. Se busca el grupo escribiendo parte de su nombre y se elige. Quien entra queda por ubicar o directo en un área con su nivel. El dominio nunca quita áreas ni cambia niveles, jefaturas o roles.
- **Por ubicar**: a la jefatura del departamento le llega un aviso y le da áreas y nivel desde Mi equipo. También puede hacerlo un administrador.
- **Quién entra**: se puede exigir que la persona esté en un grupo con regla. Las cuentas «Solo local» entran igual.
- **Probar un usuario**: muestra si puede entrar y por qué, todos sus grupos, el departamento que recibe y sus áreas.
- **Sincronización** (apagada al inicio): cada hora ve quién llega, cambia de departamento o se va, y desactiva a quien ya no está habilitado en el dominio. Se detiene sin tocar nada si desactivaría a más del 10 % de las cuentas o si un grupo llega vacío.
- **Conexión**: varios servidores, uno por línea; tipo de directorio que completa lo técnico; `DOMINIO\usuario` al entrar. La prueba dice en qué paso falla y qué hacer, y solo se guarda una conexión que funciona.
- **Cuentas del dominio**: si mueven a alguien de carpeta, su cuenta sigue vinculada. Tras 4 contraseñas malas en 15 minutos la Bitácora deja de preguntar, para no bloquearle la cuenta del equipo. Si la contraseña venció, lo dice.
- **Al actualizar**: migración `000068`. `ldap://` usa siempre StartTLS (se quitó el interruptor). El «Grupo permitido» de antes sigue funcionando.

## [Rewrite] Letra más grande, foco visible y recorridos completos - 2026-12-16

- **Letra**: el texto de información mide 12 px o más, y las etiquetas e insignias, 11 px o más. El lint falla si alguien usa menos. El login queda aparte: sus temas imitan pantallas antiguas.
- **Teclado**: al avanzar con Tab se ve dónde estás en todos los botones, buscadores y días de la Dotación, en los tres temas.
- **Bitácora**: las entradas que crea el checklist dicen «Checklist» en la columna Tipo; antes mostraban un código interno.
- **Detalles**: íconos alineados en las pestañas de Gestión y casillas que ya no se aplastan cuando su texto ocupa varias líneas.
- **Pruebas de punta a punta**: en cada cambio, el CI abre un Chrome real, ingresa, crea una entrada y cierra un turno (`pnpm run e2e`).
- **Seguridad**: `SECURITY.md` explica cómo avisar de una falla sin publicarla.

## [Rewrite] Errores que se ignoraban y versiones fijas - 2026-12-15

- **Errores de la base**: cerrar sesión, recuperar la contraseña, cambiar la llave de un complemento, decidir una baja de equipo y reiniciar el límite de ingresos avisan si no se pudo guardar; antes respondían que todo había salido bien. El enlace de recuperación se gasta antes de cambiar la contraseña, así nunca sirve dos veces.
- **Log**: los guardados secundarios que fallan (notas, historial, marcas de envío a GLPI o por correo) dejan un error en el log del servidor: `no se pudo guardar un dato secundario`.
- **Versiones fijas**: las imágenes de Docker y las acciones del CI se fijan por su huella, no solo por su etiqueta. Dependabot propone las actualizaciones cada semana.
- **Login**: las animaciones del tema CRT usan las del navegador; se quitó `animejs`.

## [Rewrite] Conexiones a la base y Go 1.27.5 - 2026-12-15

- **Servidor**: con muchas solicitudes a la vez, crear checklists, tickets, entradas con ticket o rotaciones de guardia podía dejar el servidor esperando sin fin: cada una usaba dos conexiones a la base. Ahora usa una.
- **Go 1.27.5**: corrige 6 fallas de seguridad de la biblioteca estándar.
- **Pruebas**: las de solicitudes simultáneas usan siempre 4 conexiones, para que el problema salga en cualquier equipo. La de Gestión ya no depende de la hora del día.

## [Rewrite] Respaldos por partes - 2026-12-15

- **Respaldos**: crear, subir, validar, restaurar e importar un delta ya no cargan toda la base en memoria. Medido con 560 MB de imágenes: 34 segundos para crear la copia y menos de 150 MB de memoria; antes, con ese tamaño, no se podía crear. Un archivo cortado o alterado se rechaza, y una copia a medias nunca queda con nombre de copia buena.
- **Compatibilidad**: las copias anteriores se siguen abriendo. **Al revés no**: una copia nueva (`BITACORA-BKP-3` o `BKP-K2`) no se abre con una versión anterior. Con dos servidores, actualiza los dos antes de pasar un delta.
- **Espacio**: al restaurar, la base usa disco temporal parecido al tamaño de los datos de la copia.
- **Correo de tickets**: un comentario que entra justo cuando sale el correo que los junta ya no se pierde: va en ese correo o en el siguiente.
- **Privacidad**: al cerrar sesión se borran del navegador los borradores de reportes (si la sesión solo vence, se conservan). El aviso de privacidad aclara qué datos de contacto van cifrados.
- **Login**: los dos fondos pasan a WebP (de 1,8 MB a 132 KB).
- **Desarrollo**: queda un solo `sync-frontend`, en `scripts/`.

## [Rewrite] Directorio caído y admin de .env - 2026-12-15

- **LDAP**: el administrador definido en `BOOTSTRAP_ADMIN_USERNAME` entra con su contraseña de la Bitácora o con la del dominio, si allá existe el mismo usuario. Solo él. Con el directorio caído sigue entrando con la de la Bitácora. **Revisar al encender LDAP**: ese usuario tiene que ser el tuyo en el dominio, no uno genérico.
- **LDAP caído**: quien ya había entrado con su cuenta del dominio puede seguir entrando, con su última contraseña, hasta 30 días después de su último ingreso normal (migración `000067`; se guarda solo el hash). Cada ingreso así queda en la Auditoría.

## [Rewrite] Cambios simultáneos, dos servidores y prueba de restaurar - 2026-12-15

- **Turnos**: un doble clic ya no cierra dos veces un turno ni repite un checklist; el segundo intento responde 409.
- **Tickets**: dos cambios a la vez sobre el mismo ticket ya no se pisan. Varios comentarios juntos sobre un ticket resuelto lo reabren una sola vez. Si resolver desde la Bitácora no se puede, tampoco queda la nota.
- **Dos servidores**: las tareas que mandan correos, avisos o copias corren en uno a la vez (candados de PostgreSQL, una conexión más por servidor). Si ese servidor se cae, sigue el otro.
- **Correo de tickets**: cuando fallaba el envío del aviso que junta comentarios, el reintento salía sin texto. Corregido.
- **Delta**: incluye las imágenes y los resolutores de los tickets.
- **Pruebas**: respaldar, restaurar (unir y reemplazar), purgar y volver a restaurar en una base desechable; solicitudes simultáneas en turnos y tickets.

## [Rewrite] Correos, delta y hora de dotación - 2026-12-15

- **Reporte de turno**: si el servidor de correo falla, se reintenta durante una hora (cada minuto los primeros 5 y después cada 10) antes de darse por fallido. El botón de envío no espera.
- **Correo**: si el servidor rechaza una dirección, el correo sale para las demás. Los informes quedan como «parcial» con las direcciones rechazadas, y el escalamiento dice a quién no le llegó.
- **Envíos desde la pantalla**: informes, boletines, resúmenes, escalamiento y pruebas de correo ya no se cortan a los 15 segundos. Las notificaciones y la alerta de checklist en rojo salen en segundo plano. Subir imágenes y complementos también tiene más plazo.
- **Delta**: al importar, si la fila ya existe gana la más nueva. Un ticket distinto con un número ya usado entra con «-C». Lo que apunta a datos que no existen se salta y se informa.
- **Dotación**: la hora del aviso y el «hoy» de la vista para TV son los de Chile. Si el correo falla, queda en la Auditoría. **Revisar las horas configuradas**: si alguien las corrió para compensar, hay que volverlas a la hora real.
- **SIEM y GLPI**: los mensajes de error largos con tildes se guardan bien, así funcionan los reintentos y el aviso de destino caído.
- **Pruebas**: importar un delta y reintentar el reporte, contra la base; correo con una dirección rechazada.

## [Rewrite] Tercera tanda de la revisión de QA - 2026-12-15

- **Permisos**: las capacidades de un grupo (jefatura, Directorio, cambiar el cliente de un ticket) ya no levantan el solo lectura del auditor y del invitado. Las pantallas dejan de ofrecerles crear, comentar, cerrar o registrar en Bitácora, Ticketera, Turnos, Agenda y Escalamiento.
- **Cambio de cuenta**: al salir y entrar con otra cuenta en la misma pestaña, los permisos se piden de nuevo (antes quedaban los de la anterior hasta recargar).
- **Correo**: se admite el puerto 465 (TLS directo), además de STARTTLS.
- **Auditoría**: la reclasificación masiva y el renombre o borrado de etiquetas guardan el ámbito y las etiquetas que tenía cada entrada.
- **Imágenes**: cada persona puede subir hasta 200 al día entre Bitácora y Ticketera; después responde 429.
- **Conexiones salientes**: GLPI, el reenvío de eventos y los servicios de complementos no pueden apuntar a la propia máquina ni a los metadatos de la nube; la red interna sigue permitida. Con `PUBLIC_BASE_URL` local (desarrollo) la propia máquina sí se puede. **Al actualizar:** si GLPI o el recolector están configurados como `localhost` o `127.0.0.1`, cámbialos por el nombre o la IP del equipo.
- **Producción**: `docker-compose.produccion.yml` y `Caddyfile.produccion` dejan HTTPS listo con las direcciones del `.env`.
- **Pruebas**: el servidor completo contra la base, recorriendo cada ruta sin sesión y con cada rol, y el ingreso de punta a punta (credenciales, contraseña temporal, segundo paso, salida y cuenta inactiva).

## [Rewrite] Segunda tanda de la revisión de QA - 2026-12-15

- **Respaldos**: la frase pasa por Argon2id con sal y pide 12 caracteres en las copias nuevas (también `BACKUP_PASSPHRASE`). Las copias anteriores se siguen abriendo; una versión anterior de la app no abre las nuevas.
- **Correo**: «Exigir TLS» ahora corta si el servidor no ofrece STARTTLS (antes el correo salía sin cifrar). Todo envío tiene plazo: 15 s para conectar y 2 min en total.
- **Ingreso**: un código MFA sirve una sola vez (migración `000066`); el tiempo de respuesta ya no delata qué usuarios o correos existen.
- **Bitácora**: al editar una entrada, la Auditoría guarda lo que decía antes, completo, sin el tope de 10 KB (igual al borrarla). Se pueden vaciar servicio, equipo y etiquetas. Un ámbito o tipo inválido responde 400.
- **Usuarios**: al crear se validan rol y correo, y solo un duplicado real dice «ya existe».
- **Operación**: limpieza diaria de sesiones cerradas, límites de ingreso viejos e imágenes sin entrada; la marca de «enviado» de correos y GLPI se reintenta para no duplicar; la purga queda en la Auditoría; los CSV de Respaldos salen en la hora de la instalación; PostgreSQL anota las consultas de más de 1 s, sin sus valores.
- **Navegador**: compresión y caché de los archivos con hash, 404 en rutas de API inexistentes, título por sección y enlace «Saltar al contenido».
- **Imágenes**: se miran las dimensiones antes de abrirlas (tope de 40 megapíxeles).

## [Rewrite] Seguridad, operación y accesibilidad tras la revisión de QA - 2026-12-15

- **Sesiones e ingreso**: cambiar o recuperar la contraseña cierra las demás sesiones (migración `000065`); la verificación en dos pasos comparte el bloqueo de la contraseña; solo los ingresos fallidos cuentan para el límite por IP; el primer arranque es una sola transacción con candado.
- **Permisos**: auditor e invitado quedan de solo lectura en el servidor, salvo lo propio. El historial de Reportes pide perfil Operativo y la copia por período, analista o admin. Los tickets enlazados desde una entrada respetan el área.
- **Operación**: el compose exige los secretos en `.env`, guarda las copias en el volumen `bitacora-backups` y la app no arranca con secretos de ejemplo fuera de local. Las tareas programadas registran sus errores y un fallo grave en una ya no tumba la app. Respaldos e importaciones tienen 30 minutos de plazo.
- **Eventos en vivo**: ya no se cortan cada 15 segundos, traen latido y toda la pestaña comparte una conexión.
- **Datos**: el filtro por fecha de la Bitácora usa la zona de la instalación; todos los CSV neutralizan fórmulas.
- **Navegador**: cabeceras de seguridad con CSP. Contraste AA en los tres temas, filas que se abren con Enter o Espacio y ventanas que retienen el foco.
- **CI**: las pruebas de integración ahora corren (PostgreSQL 18 con todas las migraciones y Mailpit); se suman govulncheck, `pnpm audit`, gitleaks y Dependabot. Go 1.27.4.

## [Rewrite] Mapa de calor de actividad en Mi equipo (10f) - 2026-10-28

- Pedido del dueño: traer el «Mapa de calor: día vs hora» de las estadísticas del legacy, pero con todo lo que hacen los analistas y no solo las entradas, para ver cuánta actividad hay de noche y ajustar la dotación. Decisiones del 2026-10-28: va en **Mi equipo → Actividad**, con los mismos permisos que la Calidad (la jefatura sus áreas o su departamento, el admin y el auditor), y cuenta el trabajo operativo con filtro por tipo.
- Cuenta, a la hora real de cada acción (zona America/Santiago), lo que salió bien en la Auditoría: **Bitácora** (entradas, cambios, comentarios, seguimientos, resolver), **Correos** (escalamiento, informe de incidente, boletín, resumen mensual), **Escalamiento** (intentos de contacto, incidentes, acuse de avisos), **Tickets** (crear, comentar, tareas, asignar, mover) y **Turno y tareas** (checklist, cierre y acuse de relevo, tareas de la Agenda). Deja fuera los logins, las vistas y la configuración. Suma los nombres de eventos del legacy que trae el ETL (`entry.create`, `escalation.email.sent`, `shiftcheck.submit`…), así que la historia cuenta desde el corte.
- La pantalla: 7, 30 o 90 días o un mes; semana (lunes a domingo) × 24 horas con totales por día y hora; la noche (22:00–07:00) marcada en el encabezado; escala de un solo color relativa a la celda más activa. Cifras: acciones, de noche, fin de semana y hora más activa, y una lectura fija (sin IA) con el porcentaje nocturno, su punto más alto y quién concentra el trabajo nocturno. La tabla de personas va ordenada por trabajo nocturno; un clic deja solo a esa persona en el mapa.
- `GET /api/team/activity?area=|department=&days=7|30|90|month=YYYY-MM`. Sin migración: lee `audit_log` (índice por actor y fecha).
- Pruebas: contra la base (agrupa por día y hora local, suma los nombres del legacy, ignora lo fallido, los logins, otras áreas y lo que queda fuera del período; permisos y período inválido) y la pantalla (totales, lectura, orden por noche, filtros por tipo y persona, mes).

## [Rewrite] Recuperar contraseña avisa de las cuentas del dominio - 2026-10-27

- La recuperación por correo ya ignoraba las cuentas vinculadas al directorio (`spec/20`), pero quien tiene una veía «SOLICITUD RECIBIDA» y no le llegaba nada. Con LDAP encendido, la pantalla de recuperación de los seis temas del login suma «Si entras con tu cuenta del dominio, cambia la contraseña en el directorio de tu organización». Con LDAP apagado no aparece. No revela si el correo existe.
- `GET /api/auth/password-policy` (público) suma `domainAccounts`. El login lo consulta al abrir la recuperación, una vez por carga.
- Pruebas: la pantalla con LDAP encendido y apagado.

## [Rewrite] Complementos que agregan funciones a la app (10i) - 2026-10-26

- Pedido del dueño: que un complemento sume funciones a la Bitácora sin tocar el núcleo, como los plugins de GLPI (`spec/11` §12). Decisiones del 2026-10-26: entra todo §12.2, la barra superior y las páginas en Administración son solo para complementos «de la casa», la prueba es un informe en Reportes y el orquestador queda fuera. Diseño aprobado: <https://claude.ai/artifact/FwDwV5LL1txKrM6UZBQUEj>.
- **`complement.json`** (en el ZIP o servido por el servicio) declara páginas en Reportes, Turnos, la Ticketera, Escalamiento o Administración; pestañas en el ticket, la entrada, la ficha del cliente y la del equipo; acciones en «Más acciones» de la entrada y el ticket; la barra superior (32 px, una por instalación); su configuración; ganchos a eventos y tareas programadas; y los datos que lee o escribe. Sin el archivo, el complemento sigue siendo una pestaña en «Complementos».
- **Administración → Complementos**: la ficha suma las pestañas **Qué agrega** (cada cosa se aprueba o se quita por separado; lo nuevo de una versión queda «Esperando tu revisión» y la lista muestra «N por revisar»; «De la casa» habilita la barra y Administración) y **Configuración** (el formulario sale de los campos declarados; los secretos se guardan cifrados y no vuelven a la pantalla). Un servicio tiene «Leer de nuevo» para su `complement.json`.
- **Datos**: un complemento en el navegador pide `/api/v1` por el puente (`API_REQUEST`, solo lectura) y la app consulta como la persona que lo tiene abierto, con los permisos aprobados y las colas de sus áreas. Uno con servidor recibe su propia llave de la API de integraciones (con el nombre del complemento) y la pide, junto al secreto de firma y su configuración, con su token (`/api/internal/v1/credentials` y `/settings`). `ADD_NOTE` deja un seguimiento o un comentario interno firmado «persona, con <complemento>»; «Descargar PDF» manda `PRINT`.
- **Eventos y tareas**: los eventos aprobados van al servicio por la cola de la 10b, firmados con HMAC (`X-Bitacora-Signature`); el destino no aparece en Integraciones. Las tareas (`every` o `at` con días) las dispara un solo nodo y su último resultado queda en la ficha.
- **API de integraciones**: `GET /api/v1/clients` (`clients:read`) y `POST /api/v1/entries/{id}/comments`.
- **Modelo** (migración 000063): ver `spec/11` §13. Guía para quien hace complementos: `docs/complementos.md`, con un SDK de una página, el informe «Incidentes por cliente» listo para subir (`docs/complementos/informe-incidentes.zip`) y un servicio de ejemplo en Node.
- Pruebas: contra la base, un servicio de mentira de punta a punta (lee su `complement.json`, la barra pide «de la casa», aprobar crea la llave, el destino y la tarea, el evento llega firmado y solo el aprobado, la tarea se dispara y se reprograma, el seguimiento por la API, `ADD_NOTE`, `API_REQUEST` con y sin permiso, la configuración con su secreto, la versión nueva por revisar y quitar los datos revoca la llave); unitarias del `complement.json` y del análisis del ZIP; y las pantallas (la revisión en Administración, el puente del iframe y la barra en el shell).

## [Rewrite] Certificaciones validadas por la CSM - 2026-10-23

- Pedido del dueño: los certificados ya se guardan en otro sistema, así que una meta de certificación ya no pide subir el PDF o un enlace. En su lugar puede pedir la **validación de la CSM** («Pedir la validación de la CSM» al crearla, encendido por defecto).
- Con todos los hitos hechos, la meta queda «Falta la validación de la CSM», lo deja en su historial y avisa una vez en la campana a las CSM que la validan: perfil Gestión sin alcance, o con un área de la persona en su alcance. Esa CSM ve la meta y aprieta **Validar certificación**: se cumple sola, o pasa a «Por confirmar» si tiene escalón. Valida la CSM o el admin, nunca la persona ni su jefatura. Reabrirla borra la validación.
- Modelo (migración 000062): `goals.evidence_required` pasa a `validation_required`, más `validated_at` y `validated_by`. Las certificaciones que ya estaban cumplidas quedan validadas. Se quitan la tabla `goal_evidence` y las rutas `/api/goals/{id}/evidence…`; la acción nueva es `POST /api/goals/{id}/validate`.
- Pruebas: contra la base (sin validación no se cumple; la persona y su jefatura no validan; la CSM la ve, valida y queda esperando a la jefatura) y la pantalla (la CSM valida con los hitos hechos; «Validada por…»).

## [Rewrite] La Gestión funciona sin la Ticketera - 2026-10-23

- Pedido del dueño: la Gestión tiene que funcionar sin el módulo de tickets (habrá integraciones con GLPI, y sin integración igual se usa con clientes, metas e indicadores). Antes, con la Ticketera apagada, la pantalla no cargaba: pedía las áreas a `/api/tickets/scope`, que responde 403 sin el módulo. Ahora las áreas vienen en `GET /api/management/meta` (`areas`).
- Con la Ticketera apagada, la Gestión deja fuera todo lo de tickets, como el Mapa y el Resumen mensual: los tickets de antes no pintan la salud de la cuenta; sin columnas Tickets y Fuera de SLA en la cartera; sin «Tickets abiertos», SLA ni tiempos en la ficha; sin eventos de tickets en la línea de tiempo; Indicadores con «Tareas a tiempo» y «Atrasos abiertos» (sin tendencia del SLA, carga por área ni objetivo de SLA); sin SLA propio en Datos de la cuenta; hitos enlazados solo a tareas; el resumen del cliente (pantalla, PDF y correo) con las metas (`spec/16` §4.4).
- Pruebas: contra la base (con la Ticketera apagada: la salud sin el ticket fuera de SLA, la ficha sin tickets ni eventos de tickets, las áreas en la meta, indicadores sin carga, el resumen y su correo sin incidentes) y las pantallas (Clientes e Indicadores sin la Ticketera, sin pedir `/api/tickets/scope`).

## [Rewrite] Guardias desde el departamento, ubicación de los equipos en el mapa y grupos de equipos - 2026-10-23

- Pedido del dueño (tres puntos). **Guardias en el departamento**: en Mi equipo, con «Departamento X» elegido, vuelve la pestaña **Guardias** con el selector «Área de la guardia» (las áreas del departamento). Cada guardia sigue siendo de un área; a cada una solo se suma gente de esa área. Escalamiento sigue por área. Sin cambios en el servidor: la jefatura del departamento ya era jefatura de todas sus áreas.
- **Dirección y coordenadas del equipo**: en el formulario, sección nueva **Ubicación** con grupo, localidad, **dirección** y **coordenadas** (opcionales; un solo campo para pegar «-33.4489, -70.6693» tal como lo copia un mapa; si no se entiende, lo dice y no deja guardar). En la ficha, la sección Ubicación con **«Ver en el mapa»**. Los cambios quedan en el historial.
- **Mapa → capa «Equipos»** (morado): los equipos activos con coordenadas que la persona ve en el Inventario; los del mismo punto (un rack) son un solo pin con «N equipos». Al elegirlo, la lista de equipos con su enlace a la ficha del Inventario.
- **Grupos de equipos** (Inventario → **Grupos**): un rack o una sala con muchos equipos en el mismo lugar. El grupo guarda localidad, dirección, coordenadas y rack; al elegirlo en un equipo los toma (sin editarlos) y la posición sigue siendo del equipo. **Editar el grupo mueve a todos sus equipos** (una línea en el historial de cada uno); borrarlo los deja sin grupo y con la ubicación que tenían. «Ver sus equipos» filtra la lista. Lo crean y editan el área dueña del grupo y el admin.
- **CSV del inventario**: columnas nuevas `grupo`, `direccion`, `latitud` y `longitud` (también en la plantilla y la exportación). Un archivo sin esas columnas (plantillas de antes) no le borra el grupo, la dirección ni las coordenadas a un equipo que ya existe. La importación desde GLPI tampoco los toca.
- **Equipos de clientes en el mapa** (segundo pedido del mismo día): el grupo puede tener **cliente** (sus equipos sin cliente lo toman) y el Inventario filtra por **Cliente** o «Internos». En el Mapa, selector de cliente (el mapa se acerca a sus equipos) y los equipos en **verde**; pasan a **rojo** con un ticket abierto, un incidente de escalamiento abierto o una entrada de tipo incidente en la Bitácora (con seguimiento abierto o de las últimas 24 h), y a **ámbar** con un mantenimiento activo. **Al pasar el mouse** cerca del punto, una tarjetita dice qué pasó y por qué (ticket con su prioridad, incidente desde cuándo, lo último de la Bitácora con autor y hora). Los puntos afectados entran a «Sectores a revisar» y su panel enlaza al ticket, la entrada y la ficha de cada equipo.
- **Modelo** (migración 000061): `asset_groups` (con `client_id`) y `assets.group_id`, más índices de tickets y entradas por equipo; la dirección y las coordenadas ya existían en `assets`. Rutas nuevas `GET/POST /api/inventory/groups`, `PUT/DELETE /api/inventory/groups/{id}`, `GET /api/map/assets` y `?group=` en `GET /api/inventory` (`docs/api.md`).
- Pruebas: contra la base (coordenadas válidas e inválidas, el equipo toma la ubicación del grupo, mover el grupo mueve a sus equipos con historial, filtro por grupo, CSV con grupo y CSV viejo que no borra, el mapa respeta las áreas, borrar el grupo) y las pantallas (guardias del departamento por área, formulario con grupo, coordenadas pegadas, ficha con «Ver en el mapa», Grupos y la capa Equipos del mapa).

## [Rewrite] Borrar y unir áreas - 2026-10-22

- Pedido del dueño: un área sin gente ni datos se puede **borrar**; una con gente o datos se **une a otra área**, toda su gente y sus datos pasan allá y queda vacía para borrarla después.
- **Ficha del área → «Borrar o unir el área»**: muestra lo que tiene (personas, tickets, inventario, equipos y guardias, políticas, tareas, metas, ventanas, otros). Vacía: «Borrar área». Con datos: elegir el área destino y «Unir a …», con confirmación; al terminar dice cuántas personas pasaron y deja borrarla. SOC y NOC no tienen esta opción (sí reciben otras áreas).
- La gente pasa con su nivel (el de más rango si ya estaba en el destino) y su jefatura; si el destino comparte equipo, entra también a sus hermanas. Los datos pasan todos: tickets (área y área que pidió), equipos, inventario y responsables, escalamiento, ventanas, Agenda, metas, plantillas, llaves de API, GLPI, enlaces públicos y alcance de las CSM; las fotos del Resumen mensual de ambas se rehacen.
- Rutas `GET /api/areas/{code}/usage`, `DELETE /api/areas/{code}` y `POST /api/areas/{code}/merge` (`docs/api.md`). Sin migraciones.
- Pruebas: contra la base (con gente no se borra, SOC no se borra, la vacía sí; unir pasa la gente con su nivel y los equipos, y después se borra) y la pantalla (ver lo que tiene, unir y borrar).

## [Rewrite] Departamentos: agrupar áreas, su jefatura, áreas que comparten equipo y qué ve cada CSM - 2026-10-22

- Pedido del dueño: SOC y NOC casi siempre tienen el mismo jefe, y a veces un jefe ve varias áreas distintas bajo un nombre global (por ejemplo CDC: SOC, NOC, QA, Pentesting, Nube). Diseño aprobado en el canvas (v41) con sus decisiones: se llama **Departamento**; su jefatura es jefatura de todas sus áreas; se marcan las áreas que comparten equipo; lo que ve cada CSM se configura.
- **Administración → Departamentos y áreas**: los departamentos con sus áreas y las que no tienen. El departamento tiene tres pestañas: **Áreas** (agregar o sacar; sacar no toca a la gente), **Jefatura** (jefe de todas sus áreas, también de las que se agreguen después; cada área puede tener además su propio jefe) y **Comparten equipo** (las áreas con la misma gente: al guardar se igualan, con una vista previa de quién entra a qué área y con qué nivel). Renombrar y borrar (las áreas quedan sin departamento). Para mover un área: **arrastrarla** sobre un departamento (o sobre «Sin departamento») o elegirlo en el selector **Departamento** de la ficha del área; pasa directo de un departamento a otro.
- **Comparten equipo**: quien entra a una de esas áreas entra a todas con el mismo nivel, y quien sale de una sale de todas, se haga desde Usuarios y grupos, la ficha del área, Mi equipo o la carga por CSV. Las que no se marcan tienen su gente aparte.
- **Mi equipo**: la jefatura del departamento elige «Departamento CDC» y ve a toda su gente junta, con las áreas de cada persona (solo para mirar; para agregar o cambiar se elige un área), el **Resumen mensual** del departamento (cada persona una vez: tareas y tickets sumados, entradas y calidad de la persona) y la **Calidad** del departamento. El auditor ve la Calidad de los departamentos que usan la Bitácora.
- **CSM**: se marca por persona en Usuarios y grupos (permisos extra «CSM»; le da Gestión) y se asigna en el departamento, pestaña **CSM**: a todas sus áreas o a algunas. La CSM no es un área: sigue en su área de siempre.
- **Qué ve la CSM**: sin departamento, todo, como hasta ahora; con departamento, en Gestión ve los clientes que atienden sus áreas y los que tiene a cargo, en la ficha solo los tickets de sus áreas, y los indicadores, metas y notas con el mismo filtro.
- **Modelo** (migración 000060): `departments`, `areas.department_id` y `shares_team`, `permission_groups.department_id` (el grupo de jefatura del departamento) y `management_scopes`. Rutas nuevas en `docs/api.md`.
- Pruebas: el flujo completo contra la base (crear, áreas, jefatura, igualar al marcar, salir de una sale de todas, el panel no quita la jefatura, Mi equipo agrega a ambas, la vista del departamento, Resumen mensual y Calidad del departamento, alcance de la CSM, borrar) y las pantallas (Departamentos y áreas, Qué ve cada CSM, Mi equipo del departamento).

## [Rewrite] Puntaje de calidad por analista: Mi equipo → Calidad (10f) - 2026-10-22

- Primera parte de los reportes avanzados (10f), elegida por el dueño. Diseño aprobado en el canvas (v40) con sus decisiones: pestaña **Calidad** en Mi equipo; la ven la jefatura (sus áreas), el admin y el auditor (todas); las 7 reglas del legacy (`calculateUserQuality`) con sus mismos puntos, límites y estados.
- **Mejoras sobre el legacy** (elegidas por el dueño): el turno es el real, del checklist de inicio al de cierre (sin checklist se corta tras 9 horas sin registrar, así que un turno de noche no se parte a medianoche); «Solo al inicio y al final» pasa a **Tramos sin registros** (más de 4 horas seguidas dentro del turno) y «Solo apertura y cierre» a **Turnos sin entradas propias**; la copia se compara sin números, IP, fechas ni horas; una entrada corta con un dato concreto (IP, equipo, ticket, CVE o ticket, servicio o activo enlazado) no baja; el seguimiento de un mismo ticket o incidente no es ráfaga; el vocabulario se busca por palabra completa (en el legacy «ip» calzaba con «equipo»).
- No cuentan el checklist ni lo que entra por API o complementos. Se evalúa desde 10 entradas en el período; con menos, «Sin evaluar» con el motivo (vacaciones o licencia de Dotación, o pocas entradas).
- **La pantalla**: período de 7, 15 o 30 días o un mes (◀ mes ▶, hasta 12 atrás, para revisar el mes cerrado); cifras del área y la lectura del equipo en texto (reglas fijas, sin IA); la tabla por persona con puntaje, estado y lo que más baja; el panel de la persona con el desglose de 100 a su puntaje y ejemplos de sus entradas, y «Ver sus entradas en la Bitácora» (abre la Bitácora filtrada por autor y fechas); «Cómo se calcula el puntaje»; «Descargar PDF». Solo en áreas que usan la Bitácora (perfil Operativo).
- El auditor ve Mi equipo con solo la pestaña Calidad.
- **Descargar PDF** (Calidad, Resumen mensual e historial de checklists): al imprimir, el contenido quedaba aplastado en la columna de la barra lateral (la regla global de impresión perdía contra el estilo encapsulado del shell). Ahora ocupa todo el ancho.
- **Mi equipo → Agregar persona**: ahora parte en **«Alguien que ya existe»** (cuentas activas que no están en el área, con las áreas en que ya están) y deja «Persona nueva» como segunda opción. **«Dar de baja» se reemplaza por «Sacar del equipo»**: quita a la persona del área, su cuenta sigue activa y sus entradas quedan; dar de baja una cuenta queda para el admin. Rutas nuevas `GET /api/team/candidates`, `POST /api/team/people/{id}/join` y `DELETE /api/team/people/{id}`; se quitó `PATCH /api/team/people/{id}`.
- **Resumen mensual** (pedido del dueño): en SOC y NOC suma por persona las **entradas en la Bitácora** y el **puntaje de calidad** del mes, y en el total las entradas y el promedio, con la diferencia contra el mes anterior. Con la Ticketera apagada no aparecen sus columnas; en el correo (plantilla del legacy) la Bitácora va bajo el nombre o, sin Ticketera, en la columna de tickets. Las fotos de meses ya congelados se rehacen una vez para traer las columnas nuevas, y también cada vez que cambia la gente del área (quien entra aparece con su historial; quien sale ya no está).
- Backend: paquete `internal/quality` (cálculo puro) y `GET /api/team/quality`; `GET /api/team/areas` agrega `lead` y `quality` y acepta al auditor. Sin migraciones.
- Pruebas: las reglas y sus mejoras (unitarias), permisos, período, qué entradas cuentan, turno con checklist y vacaciones (integración), y la pestaña, Mi equipo del auditor y el menú (pantalla).

## [Rewrite] Enlaces públicos: guardias, Ticketera y Mapa en TV y estado para un cliente (10h) - 2026-10-22

- El dueño eligió cuatro vistas nuevas sin sesión y aprobó el diseño (<https://claude.ai/artifact/5DbgXPNMtdtocb1bhgBEoi>) con las propuestas: el enlace se ve una sola vez, el cliente no ve el título interno de los incidentes, la TV de la Ticketera muestra asunto y cliente, y el teletrabajo pasa a la pantalla nueva.
- **Administración → Enlaces públicos**: crear (qué muestra, un nombre y su alcance: áreas o cliente), **Cambiar enlace** (el anterior deja de abrir), apagar y borrar, con cuándo se abrió por última vez. La URL se muestra una vez al crearla o cambiarla: solo se guarda su SHA-256. Los tipos de un módulo apagado no se ofrecen. El enlace de teletrabajo sale de Turnos → Dotación y se maneja aquí (puede haber varios).
- **Guardias en TV** (`/p/v/…`, tema oscuro): por área, quién está de guardia ahora (nombre completo), hasta cuándo y quién sigue; la que debe estar cubierta y no lo está sale en ámbar. Sin teléfonos ni correos.
- **Ticketera en TV**: los abiertos de las áreas elegidas, primero el SLA que vence antes, con la cuenta regresiva (vencido en rojo, menos de 2 horas en ámbar, en pausa si espera al proveedor), y arriba cuántos hay abiertos, sin asignar, vencidos y por vencer.
- **Mapa NOC en TV**: el mapa con el fondo configurado, las localidades con incidente o mantenimiento y al costado la lista con el lugar y desde o hasta cuándo. Sin tickets.
- **Estado para un cliente** (tema claro): una frase con su estado, sus servicios uno por uno, los mantenimientos de los próximos 30 días y los incidentes resueltos de los últimos 7, sin títulos internos ni nada de otros clientes.
- Todas se actualizan solas cada minuto; si el servidor no responde, la pantalla sigue con lo último y lo dice. Un enlace apagado, borrado o de un módulo apagado muestra «Este enlace no está disponible».
- **Modelo** (migración 000059): `public_share_links.name`, `area_ids` y `organization_id`, con los tipos permitidos. Se quitó `POST /api/public-shares/telework`; las rutas nuevas están en `docs/api.md`.
- Pruebas: las cuatro vistas, cambiar, apagar y borrar, y que al cliente no le llegue nada interno ni de otro (integración); la pantalla de administración y las vistas (pantalla).

## [Rewrite] Cargas por CSV de usuarios, organizaciones, ventanas y entradas históricas (10g) - 2026-10-22

- El dueño eligió qué más se carga por CSV: usuarios, organizaciones con sus servicios, ventanas de mantenimiento y entradas históricas de la Bitácora. El legacy no tenía nada de esto más allá de lo que la 2.0 ya cargaba (directorio, guardias y dotación, catálogo de eventos, inventario, territorio y feriados).
- **«Cargar CSV»** en Administración → Usuarios y grupos, Administración → Organizaciones, Ventanas de mantenimiento y la Bitácora (solo el admin). Mismo flujo que el Inventario: plantilla, revisión fila por fila (nuevo, actualiza, sin cambios o no se carga, con el motivo) y «Cargar». El archivo no se guarda; las filas con error no entran y el resto sí. Lo que se deja vacío se mantiene.
- **Usuarios**: por usuario. Los nuevos entran con contraseña temporal, que se muestra una sola vez (y se puede descargar) y se cambia al entrar, como el alta de a uno. `areas` («SOC=N1; NOC») deja a la persona en esas áreas y niveles, con su jefatura y permisos extra. Nadie se quita a sí mismo el rol de admin. «Exportar lo que hay» baja los activos en el mismo formato.
- **Organizaciones**: por código, con tipo y mandante (otra organización ya existente o más arriba en el archivo). Con SOC, `servicios` («FW-NEXO=Firewall») agrega o renombra servicios, nunca borra; sin SOC la columna no aparece.
- **Ventanas de mantenimiento**: ventanas sueltas; `aplica_a` usa los nombres de la pantalla (`cliente:`, `area:`, `equipo:` y, según los módulos, `servicio:`, `activo:` o `zona:`). La ya cargada no se repite y la que ya terminó no entra. Las de un cliente le dejan al CSM la tarea «Avisar al cliente», como al programarlas a mano.
- **Entradas históricas**: las columnas del «Exportar CSV» de la Bitácora (un export vuelve a entrar), con su fecha y autor reales. Solo se agregan; la misma entrada (autor, minuto y texto) no se repite.
- Rutas en `docs/api.md` (`/api/users/import`, `/api/organizations/import`, `/api/maintenance-windows/import`, `/api/entries/import`, sus plantillas y los exports). Sin migraciones.
- Pruebas: los cuatro contra la base (crear, actualizar, sin cambios, errores, contraseña temporal, áreas y niveles, mandante, servicios, ventanas repetidas y vencidas, entradas repetidas) y el diálogo (revisión, carga, contraseñas y lo que muestra según los módulos).

## [Rewrite] Metas por persona: escalones, lograda o no lograda y regla - 2026-10-21

- El dueño pidió agrupar las metas por persona, poder decir que la secundaria no hace falta si se cumple la primaria (o al revés), guardar si una certificación se pasó o no, y que diga «meta» en vez de «bono». Diseño aprobado con sus seis propuestas: <https://claude.ai/artifact/H4hHG2qFqghk9GdgN3y4ir>.
- **Una fila por persona** en Gestión → Metas (Todas y Personas), con el resumen de sus metas; al abrirla, sus metas ordenadas por escalón: **Meta primaria**, **secundaria** y **terciaria** (nueva).
- **Lograda o No lograda**: la jefatura (o el admin) marca «No lograda» con el motivo; una vencida sin resultado también es no lograda. El dato queda en el historial.
- **Regla por persona**: Todas cuentan (por defecto), Basta una, Basta la primaria o Basta la secundaria. Al lograr la que pide, las demás quedan **No hace falta** con el porqué, sin avisos; si se reabre o se borra la lograda, vuelven a abrirse.
- «Cuenta para el bono» pasa a **Meta: Primaria · Secundaria · Terciaria · Sin escalón**; los textos dicen «lograda» en vez de «cumplida».
- **Modelo** (migración 000058): `goals.outcome`, `outcome_reason`, `outcome_at`, `outcome_by`, `bonus_rank` con `tertiary` y la tabla `goal_person_rules`.
- Pruebas: la regla, no lograda y no hace falta, quién puede cambiarlas y que no avisen (integración); la fila por persona, la regla y no lograda en pantalla.

## [Rewrite] Usuarios desactivados y eliminados - 2026-10-21

- El dueño preguntó qué pasa con un usuario enlazado en escalamiento u otros lados al bloquearlo o borrarlo. Revisión: «Eliminar» solo desactivaba, y desactivar no lo sacaba de ningún lado; el legacy, al bloquear, lo quitaba del Directorio y de los flujos de escalamiento.
- **Desactivar** (decisión del dueño: esconder y avisar): la persona deja de estar de guardia (panel de escalamiento, API, checklist, dotación y Mi equipo), sale de las tarjetas y los llamados de escalamiento, y su turno aparece «Pendiente · … desactivado» en Guardias, sin contar como cubierto (también para el aviso de guardia sin cubrir). Antes de desactivar, Usuarios muestra lo que tiene a su nombre (guardias con turnos por venir, escalamiento, pools, turnos, clientes como CSM, tickets abiertos, tareas, metas, equipos) y, ya desactivada, lo que sigue a su nombre para reasignarlo. No se borra nada: al reactivarla vuelve todo. Los avisos y las listas para elegir gente ya la ignoraban.
- **Eliminar** (decisión del dueño): borra de verdad, y de todos lados, a quien no tiene historial (sus membresías sin turnos se van con él); si tiene historial (entró alguna vez, escribió entradas o tickets…), queda desactivado. No se puede eliminar a uno mismo.
- El Directorio de la 2.0 no copia usuarios como contactos (los `user_sync` que trajo el ETL son listas y personas externas), así que no hay nada que limpiar ahí.
- Pruebas: guardia vigente, llamados, tarjetas y turnos con alguien desactivado, reactivar, y eliminar con y sin historial (integración); el aviso, Eliminar y el turno pendiente (pantalla).

## [Rewrite] Metas para cualquier usuario o para alguien sin cuenta, y «Sin área» en Usuarios - 2026-10-21

- El dueño vio que al poner una meta a una persona solo aparecía un usuario de prueba: la lista pedía estar en un grupo con área, y los usuarios cargados antes de que el ETL asignara grupos no tienen ninguno.
- **Administración → Usuarios y grupos** marca **Sin área** a quien no está en ningún grupo con área (no aparece en la Agenda, las metas ni Mi equipo); se ubica en «Áreas y nivel». No se cambian datos solos (decisión del dueño).
- **Nueva meta → Una persona**: el admin elige entre todos los usuarios activos (los que no tienen área salen «sin área»); la jefatura, entre la gente de su área. Con **Alguien sin cuenta…** se escribe nombre y correo, solo como registro: la ven quien la creó y el admin. Si después se crea un usuario con ese correo, la meta pasa a su cuenta con su historial.
- **Modelo** (migración 000057): `goals.person_name`, `goals.person_email` y el trigger `link_goals_to_user` sobre `users`.
- Pruebas: quién puede registrar a alguien sin cuenta, el correo repetido y el traspaso a la cuenta (integración); el diálogo y la marca en Usuarios (pantalla).

## [Rewrite] Gestión CSM: notas internas del CSM - 2026-10-21

- Diseño aprobado por el dueño con sus tres decisiones (`spec/16` §4.7.1): <https://claude.ai/artifact/TyqgmuG81PEdVxd39jvXFG>. Con esto queda completa la §4.7 (Comunicaciones).
- **Pestaña Notas** en la ficha del cliente, con cuántas hay: lo que el equipo de CSM debe saber de la cuenta (acuerdos, contexto, cómo trata el cliente un tema), con autor y fecha.
- **Solo las ve el perfil Gestión**: ni el admin ni las jefaturas de otras áreas. Tampoco salen en la línea de tiempo, en «Exportar resumen» ni en el reenvío a un SIEM; la Auditoría registra que existe una nota, sin el texto.
- Editar y borrar (con confirmación), solo el autor; queda «editada» con la fecha. **Fijar** o desfijar, cualquiera de CSM: la fijada va arriba. **Crear acción** abre «Nueva acción» con la primera línea de la nota.
- **Modelo** (migración 000056): `client_notes`.
- Pruebas: quién las ve, edita, fija y borra (integración) y la pestaña en la pantalla.

## [Rewrite] Gestión CSM: avisos de las metas y metas en el Resumen mensual - 2026-10-21

- Lo que quedó pendiente de la 9.4 (`spec/16` §4.4.5), ya definido en el diseño aprobado.
- **Las metas avisan como una tarea**: 5 y 1 días hábiles antes y el día que vencen, en horario hábil; y una vez si se vencen sin cumplirse. Llegan a la persona (o al responsable); la vencida, también a quien la creó. Usan los tipos de aviso de la Agenda, así se apagan o llegan por correo igual que los de una tarea. El enlace abre «Mis metas» (las de una persona) o Gestión → Metas.
- **Resumen mensual de Mi equipo**: columna **Metas cumplidas** por persona y en el total (las que cuentan para el bono, al confirmarlas; las de alguien de otra área no suman). En el correo van bajo el nombre de cada persona, porque la plantilla de lista del legacy tiene cinco columnas y no se le agrega otra.
- **Modelo** (migración 000055): `goal_alerts`, para que cada aviso salga una sola vez.
- Pruebas: la regla de qué aviso toca, a quién llega y las metas del resumen (unitarias), y la columna en la pantalla.

## [Rewrite] GLPI en la Ticketera, fase 2: de la app a GLPI (10d.2) - 2026-10-21

- Diseño aprobado por el dueño con las cinco propuestas de `spec/18` §4.8: <https://claude.ai/artifact/Pju4VRF871FM2jcSqSocG3>. El dueño pidió construirla sin esperar la prueba de la 10d.1 con su GLPI real («tengo un GLPI de pruebas, construye no más»); se probó contra el GLPI falso de las pruebas.
- **Comentar un `GLPI-…` desde la app** (con «Escribir en GLPI» encendido): sale como seguimiento, **privado** salvo «Visible para el solicitante», firmado «— Nombre (desde Bitácora Ops)». Cada comentario muestra si quedó enviado, en cola o si no se envió (con el motivo). Lo demás de un `GLPI-…` sigue de solo lectura.
- **Crear en GLPI** desde un ticket de la app: vista previa con la entidad del cliente y el grupo del área (los mapeos de la 10d.1 al revés), tipo, urgencia e impacto (baja 2, media 3, alta 4, crítica 5), título y descripción con el número `TKT-…`; el solicitante es la persona de la app si existe en GLPI con su correo. El ticket queda con **Copia en GLPI-…**: los comentarios **van y vuelven** (lo que escriban en GLPI llega «desde GLPI») y al resolver, cerrar o reabrir en la app la copia hace lo mismo.
- **Crear en GLPI** desde una entrada de la Bitácora: la entrada queda enlazada y el ticket llega a la Ticketera como `GLPI-…`. Sus seguimientos ofrecen **También en GLPI**.
- **Administración → GLPI → Escribir en GLPI**: interruptor (apagado por defecto), User-Token de escritura aparte del de solo lectura (cifrado; «Probar» no crea nada), tipo por defecto, a qué entidad y a qué grupo va lo que se crea cuando hay más de uno, y la **cola de envíos** con «Reintentar».
- **Sin bucles**: lo que la app escribe lleva la marca invisible del legacy (`<!-- bitacora-soc-sync -->`) y su número de GLPI; la sincronización no lo trae de vuelta. **Nada se pierde**: si GLPI no responde, el envío queda en cola y se reintenta hasta 24 horas; después avisa en la campana. Con dos nodos, envía uno solo.
- **Modelo** (migración 000054): escritura en `glpi_config`, la copia en `tickets`, el estado del envío en `ticket_comments` y `entry_comments`, y la cola `glpi_outbox`. Probada hacia adelante y hacia atrás.
- La Ticketera abre sus transacciones por la misma interfaz que el resto de los handlers (así las pruebas corren dentro de una transacción que se deshace).
- Pruebas: el GLPI falso ahora acepta escrituras solo con el token de escritura; una de integración de punta a punta (apagado de solo lectura, encender y probar, comentar privado y visible, GLPI caído y reintento, error permanente y «Reintentar», crear copia con entidad, grupo y solicitante, van y vuelven sin duplicar, resolver y reabrir la copia, crear desde una entrada y «También en GLPI»); unitarias de la marca, el HTML y qué errores no se reintentan; y las de la pantalla.

## [Rewrite] Seguimiento de entradas de la Bitácora (10j) - 2026-10-21

- Idea del dueño: una entrada con seguimiento, tres días después, no había cómo encontrarla. El seguimiento vivía solo dentro del detalle, la lista no lo mostraba y el buscador no miraba su texto. El legacy tampoco lo resolvía. Se construyeron los puntos 1 a 4 de la propuesta, directo en la Bitácora (decisión del dueño); «Seguir» con aviso en la campana queda para después.
- **En la lista**: junto al resumen, cuántos seguimientos tiene la entrada y cuándo fue el último («3 · hace 2 h»), en amarillo si sigue abierta.
- **En seguimiento hasta cerrarla**: el primer seguimiento (también los avisos que deja Escalamiento) deja la entrada **En seguimiento**. En el detalle, **Cerrar seguimiento** con una nota opcional de cómo terminó; un seguimiento nuevo la vuelve a abrir y **Poner en seguimiento** la abre sin escribir nada. Se ve quién la cerró, cuándo y la nota.
- **Filtro «En seguimiento»** junto a «Mías»: solo las abiertas, primero la que tuvo un seguimiento más reciente.
- **El buscador encuentra el texto de los seguimientos**, con su índice de texto completo.
- **Modelo** (migración 000053): `entries.follow_up_open`, `follow_up_closed_at`, `follow_up_closed_by` y `follow_up_close_note`. Al aplicarla parten abiertas solo las que tuvieron seguimiento en la última semana, para que no aparezca todo el historial. Probada hacia adelante y hacia atrás.
- Ruta nueva `PUT /api/entries/{id}/follow-up`; `GET /api/entries?followUp=open`. Auditoría `entry.follow_up.closed|opened` (también llegan al SIEM con el grupo Bitácora).
- Pruebas: una de integración (abrir con un seguimiento propio y uno de Escalamiento, orden del filtro, búsqueda en los seguimientos, cerrar con nota, reabrir con un seguimiento nuevo, poner en seguimiento sin escribir) y la de la pantalla.

## [Rewrite] Reenvío de eventos a un SIEM y API de integraciones (10b) - 2026-10-21

- Decisiones del dueño: **cualquier SIEM** (syslog y HTTP, sin código especial por producto), **cada destino elige** qué recibe, la API hace entradas, guardia y contactos, tickets e informe de incidente (se quita «listar usuarios» del legacy), y **las dos piezas juntas**. Diseño aprobado con las seis propuestas de `spec/19` §7: <https://claude.ai/artifact/Qra3CSJqouUWn4KkftWpkh>. En producción, el legacy no usa ninguna de las dos (0 destinos, 0 llaves).
- **Administración → Integraciones → Reenvío de eventos**: varios destinos por Syslog UDP, TCP o TLS (TLS 1.2+, certificado verificado siempre, CA propia y mTLS) o HTTP (`https://`, cabeceras propias, uno por evento o en lotes NDJSON), en JSON o RFC 5424. Cada uno recibe auditoría desde un nivel, Bitácora (con el texto completo), Escalamiento y/o Ticketera (incluido el SLA vencido y los tickets de GLPI que cambian). **Probar** manda `bitacora.test`. Cifras por destino: enviados hoy, en cola, perdidos en 7 días, último envío y último error.
- **Nada se pierde si el SIEM se cae** (el legacy tenía la cola en memoria, 1000 eventos): cada evento queda en la base al auditarse y cada destino avanza su cursor. Reintentos de 1 s a 5 minutos; espera hasta 7 días; aviso en la campana a los administradores a los 15 minutos y cuando vuelve. Con dos nodos envía uno solo (préstamo por destino). Los secretos (cabeceras, llave mTLS) van cifrados en la base, no en variables de entorno.
- **Llaves de API**: `bop_…`, se muestran una sola vez y se guarda su hash. Permisos `entries:read|write`, `oncall:read`, `tickets:read|write`, `reports:render|send`; clientes (todos o algunos), área de sus tickets y vencimiento (90 días, 1 año o nunca). Lo que crea una llave queda a nombre de quien la creó con la marca **API · nombre**, visible en la Bitácora y en el ticket. Si esa persona se da de baja, la llave se revoca sola. Registro de cada llamada (ruta, permiso, estado, ms, IP) por 90 días.
- **API de integraciones `/api/v1`**: descubrimiento, entradas (leer y crear), guardia vigente con contactos **descifrados** (el legacy los entregaba cifrados), tickets (listar, leer con comentarios públicos, crear, comentar; los `GLPI-…` no se comentan) e informe de incidente (armar y enviar con las mismas reglas de Reportes). `X-API-Key` y `Bearer` valen igual, con el mismo límite (600 cada 15 min por llave); `X-API-Version: v1`; `{data, meta}` y errores RFC 7807; paginación por cursor; `Idempotency-Key` para que un reintento no duplique.
- **Modelo** (migración 000052): `forward_destinations`, `forward_outbox`, `forward_stats`, columnas nuevas en `api_keys`, `api_key_requests`, `api_idempotency` y `api_key_id/api_key_name` en `entries` y `tickets`. Probada hacia adelante y hacia atrás.
- Rutas nuevas `/api/integrations/*` (admin) y `/api/v1/*` (llave). Auditoría: `config.forward.create|update|delete|test`, `apikey.create|revoke`, `ticket.sla_breached`. Aviso nuevo de la campana: `forward.down`.
- Manual para integradores: `docs/api-integraciones.md` (curl, n8n, Wazuh, Graylog, Splunk HEC, Elastic).
- Pruebas: el envío contra un SIEM de mentira por TCP, TLS con mTLS y HTTP (por evento, en lote y con falla a la mitad), el formato RFC 5424 y la clasificación; una de integración de punta a punta (destino, llave, entradas y tickets por la API con reintento seguro, el SIEM que recibe, el SIEM caído, el registro de llamadas, revocar y la llave de alguien dado de baja); y la pantalla.

## [Rewrite] Gestión CSM (9.4) - 2026-10-20

- La CSM y el dueño aprobaron el diseño rehecho con el feedback de la CSM: <https://claude.ai/artifact/MkPD5Eipnsgiy95BPQudob>. Las preguntas de `spec/16` §4.4.10 quedaron con sus propuestas: ven **Gestión** el admin, el perfil Gestión y las jefaturas; las metas las crean ellos mismos (las de una persona, la jefatura de su área o el admin); objetivo de SLA general de 95 % con uno propio por cliente si el contrato lo pide; una meta que cuenta para el bono la confirma la jefatura y queda en Auditoría.
- **Gestión → Clientes**: la cartera ordenada por lo que necesita atención, con **Todas / Mis cuentas** (se recuerda). La **salud** se calcula sola y dice el motivo bajo el color: rojo si hay un ticket abierto fuera de SLA o más de 60 días sin contacto; amarillo si van más de 30 días sin reunión o comité, o una tarea clave atrasada. Los días se cuentan desde el inicio del servicio o desde que se usa la Gestión, lo más reciente, para que el día del corte no queden todos en amarillo. La ficha muestra la renovación con **cuenta regresiva** (avisa a los 90, 60 y 30 días), las cifras del mes, tickets abiertos, acciones, metas, últimas comunicaciones y la **línea de tiempo**; sin nada abierto, **Cuenta al día** con accesos directos. **Datos de la cuenta**: CSM a cargo, inicio del servicio, renovación y SLA propio.
- **Exportar resumen**: SLA del período, tiempos medios, incidentes por área y metas. **Descargar PDF** o **Enviar por correo** (a los dominios válidos de Reportes) con la plantilla de lista del legacy; vista en `docs/correos/36-gestion-resumen-cliente.html`. El aviso de escalamiento pasa a ser el 37.
- **Acción de seguimiento**: una tarea de la Agenda con tipo (Reunión, Comité, Contacto, Informe, Otra), **clave** y ticket. Reunión, Comité y Contacto cuentan como contacto con el cliente; si una clave se atrasa, la cuenta pasa a amarillo. Se crea desde la ficha o desde el **panel del ticket** (solo para quien ve Gestión), que también lista las que ya tiene.
- **Metas** de un cliente, un área o una persona, con hitos. Un hito puede quedar **enlazado a un ticket** (se marca solo al resolverse, también los `GLPI-…`) **o a una tarea de la Agenda** (al hacerse). Estados: En curso, En riesgo (a mano, o sola con 10 días hábiles o menos y menos de la mitad de los hitos), Por confirmar, Cumplida y No cumplida. Una certificación puede pedir el **certificado** (archivo o enlace) y contar para el bono como primaria o secundaria: la jefatura la confirma. La persona las ve en **Agenda → Mis metas**; la jefatura, en **Mi equipo**, en la ficha de cada persona.
- **Indicadores** por cliente o por área (mes en curso, mes anterior o 90 días): tareas a tiempo, tickets en SLA, atrasos abiertos y tiempos de primera respuesta y resolución; gráfico del SLA mes a mes (6 meses, hasta 5 a la vez, con la línea del objetivo y tabla), quién está bajo el objetivo y la carga por área. El admin cambia el objetivo general.
- **Plantillas**: listas de acciones con área, nivel o guardia, tipo, clave y cuándo (días hábiles o corridos), relativas al día que se aplican, a una fecha o a la renovación. Al aplicarlas se crean tareas normales de la Agenda. Vienen tres: Incorporar un cliente, Revisión trimestral y Renovación.
- **Ventanas de mantenimiento**: una ventana con cliente le deja al CSM a cargo la tarea clave «Avisar al cliente» 2 días hábiles antes del inicio.
- **Modelo** (migración 000051): `organizations.csm_user_id/service_start_date/renewal_date/sla_target`, `agenda_tasks.action_kind/is_key/ticket_id/playbook_application_id`, `management_settings`, `goals`, `goal_milestones`, `goal_events`, `goal_evidence`, `playbooks`, `playbook_items` y `playbook_applications`. Probada hacia adelante y hacia atrás sobre la base de desarrollo.
- Rutas nuevas `/api/management/*`, `/api/goals/*` y `/api/playbooks/*` (ver `docs/api.md`). Auditoría: `management.client.update`, `management.summary.sent`, `management.window_notice.*`, `goal.*` (incluida `goal.bonus.confirmed`), `playbook.*` y `config.management.update`.
- Pruebas: salud, estados de una meta, fechas de las plantillas y duraciones (unitarias); una de integración de punta a punta (salud, metas con hitos enlazados, evidencia y confirmación, plantillas); y en el frontend la cartera, la ficha, la acción de seguimiento, el detalle de una meta y los indicadores.
- Corregido de paso: la ficha de un cliente se pedía dos veces al abrir Gestión.
- Quedan para después: aviso antes del vencimiento de una meta, metas cumplidas por persona en el Resumen mensual y las notas internas del CSM (`spec/16` §4.7).

## [Rewrite] Tickets de GLPI en la Ticketera (10d.1) - 2026-10-20

- Decisión del dueño: GLPI va antes que la Gestión CSM, porque hoy todos los tickets viven en GLPI y el semáforo y los hitos de la 9.4 los necesitan. Diseño aprobado: <https://claude.ai/artifact/6Dt6kJj7pWf3QPE5ZuxaVi>, con las propuestas de `spec/18` §5 (90 días, cada 5 minutos, notas internas visibles para quien ve el ticket).
- **Solo para mirar**: los tickets de GLPI llegan a la Ticketera como `GLPI-<número>` con la marca **GLPI** y «Abrir en GLPI». Se ven, se filtran (**Origen**: Todos, App, GLPI) y se enlazan desde la Bitácora, pero no se editan: cualquier escritura responde `409 glpi-readonly`. Sin enlace público y sin correos de la app; el SLA es el de GLPI.
- **Qué se trae**: los de las entidades marcadas (con sus hijas) asignados a un grupo técnico con área (el área decide la cola), y siempre los enlazados a mano por su número desde la Bitácora o Escalamiento. Con sus seguimientos, tareas (con tiempo) y solución; las notas internas de GLPI se ven en amarillo. Borrado o en la papelera de GLPI: sale de la cola, nunca se borra.
- **Administración → GLPI → Tickets de GLPI**: encender, primera carga (días), cada cuánto (5 o 15 minutos, o solo a mano), **Tus entidades** con su cliente (el mismo mapeo del inventario; una sin cliente hereda el de su madre), **Tus grupos técnicos** → área, **Sincronizar ahora** (en segundo plano) y las últimas corridas. Una corrida con errores no mueve el cursor; tres automáticas fallidas seguidas avisan en la campana a los administradores.
- **Modelo** (migración 000050): `tickets.source` y los campos `glpi_*`, `ticket_comments.glpi_kind/glpi_id/glpi_time_seconds`, la configuración de tickets en `glpi_config` y la tabla `glpi_ticket_runs`. Probada hacia adelante y hacia atrás sobre la base de desarrollo.
- Rutas nuevas `GET/PUT /api/glpi/tickets/config`, `GET /api/glpi/tickets/catalog`, `POST /api/glpi/tickets/sync` y `GET /api/glpi/tickets/runs`; `GET /api/tickets?source=app|glpi`. Auditoría: `config.glpi.tickets.update`, `glpi.tickets.sync`.
- Pruebas: el lector de GLPI contra el GLPI falso (búsqueda, ticket con sus seguimientos, HTML a texto) y una de integración de punta a punta (primera carga, sin cambios, cambio en GLPI, papelera, solo lectura y avisos por fallas).

## [Rewrite] RACI por cliente, como el legacy - 2026-10-20

- Estaba en el backlog post-corte, pero el legacy lo usa: en producción hay **12 actividades RACI** y **8 tienen una nota operativa** («Después de 17 horas el aviso es por canal de grupo de WhatsApp»). La 2.0 tenía el dato, pero ninguna pantalla lo mostraba. Decisión del dueño: falta para el corte.
- **Escalamiento → RACI** (analistas): botón junto a Mantenimientos. Por cliente, cada actividad agrupada por tópico con su responsable (R), aprobador (A), consultados (C), informados (I) y notas. Parte con el cliente del servicio que se está mirando. Un clic en un correo lo copia; el teléfono se puede marcar.
- **Administración → Matriz RACI** (admin): crear, editar y eliminar actividades. Validación: un solo aprobador y al menos un responsable. Cada letra puede ser una guardia o lista que ya existe, una persona del directorio o una persona nueva, que se crea en el directorio del cliente.
- **Modelo** (migración 000049): la actividad tiene su tabla (`raci_activities`: cliente, tópico, actividad, notas) y las letras cuelgan de ella. Antes cada letra guardaba «tópico — actividad» suelto; la migración lo separa, deja una sola letra repetida y descarta las que no tenían cliente (no había pantalla que las creara). Se probó sobre una copia de la base de desarrollo (12 actividades, 47 letras) y hacia atrás.
- **ETL corregido**: antes perdía las notas y juntaba tópico y actividad. Ahora los pasa tal cual. Probado con el respaldo de producción: 12 de 12 actividades, las 8 notas y las 47 letras.
- Rutas nuevas `GET/POST /api/raci`, `PUT/DELETE /api/raci/{id}` y `POST /api/raci/people`; se quitan `/api/raci-assignments` (sin uso). Auditoría: `raci.create`, `raci.update`, `raci.delete`, `raci.person`.
- `docs/operacion.md` decía que la última migración era la 000042; corregido a la 000049.

## [Rewrite] Tema Rosa con efecto 8-bit - 2026-10-19

- Pedido del dueño: el tema rosado cambia a una paleta pastel con un efecto 8-bit sutil, inspirado en imágenes de pixel art que él mandó. Diseño aprobado: <https://claude.ai/artifact/Y7xkYZWXpVWNE7dv6hENfc>. Decisiones del dueño: se sigue llamando **Rosa**, **reemplaza** al rosado anterior, la fuente pixelada **no** va en los nombres del menú y el fondo lleva cuadriculado. Oscuro, Claro y los temas del login no cambian.
- **Paleta** (`tokens.css`): crema, lila, frambuesa, menta, celeste y mantequilla, con texto ciruela. El contraste sube: el acento pasa de 4,2:1 a 7,5:1 y los estados quedan cerca de 7:1.
- **Efecto** (`styles/theme-pixel.css`, todo bajo `[data-theme="pink"]`):
  - **Pixelify Sans** en el nombre de la app, los títulos de página, de tarjeta y de diálogo, los encabezados de tabla y los atajos `Alt+N`. El texto de lectura sigue en Geist y los datos en JetBrains Mono. Con la fuente para dislexia, los títulos vuelven a OpenDyslexic. Los títulos que vienen dentro del markdown de un registro no cambian.
  - Bordes de 2 px con esquinas escalonadas y sombra dura en tarjetas, tablas y diálogos, y barra de título lila.
  - Botones con relieve, píldoras escalonadas, barras de progreso por bloques, corazón en el ítem activo del menú, fondo cuadriculado y foco punteado.
- **Carga**: la hoja del efecto se publica aparte (`theme-pink.css`, `inject: false`) y se agrega la primera vez que se elige Rosa, así que quien usa Oscuro o Claro no la descarga y el bundle inicial queda bajo los 500 kB.
- Pixelify Sans se auto-hospeda (`public/fonts`, licencia OFL), igual que Geist.

## [Rewrite] Documentación al día - 2026-10-16

- Revisión de la documentación: faltaban 8 rutas en `docs/api.md` (configuración de la Ticketera, avisos por correo de un ticket, muestras de correo); agregadas. Nueva prueba `api_docs_test`: compara las rutas de `main.go` con `api.md` en los dos sentidos y hace fallar el CI si alguna queda sin documentar.
- `docs/desarrollo.md` decía que la tabla de rutas «se regenera desde `main.go`», pero no hay generador: se escribe a mano. Corregido, y la prueba nueva está en la lista de pruebas que protegen convenciones.
- `docs/modelo-er-legacy-2.0.md`: agregado lo que el ETL trae desde hoy (avisos de checklist no realizado y de guardia sin cubrir, las guardias que revisaba y el orden de los turnos).

## [Rewrite] «Escalamiento» en toda la app - 2026-10-16

- Decisión del dueño: se dice **escalamiento** (está en el diccionario de la RAE; «escalación» es un calco del inglés). Cambiados los textos de pantalla, los mensajes de error, los pasos del ETL, el reporte del shadow-diff, `docs/operacion.md` y los comentarios. Se mantiene el correo «Recordatorio de escalación interna», que es la plantilla del legacy tal cual.

## [Rewrite] Numeración de tickets configurable y entrada vinculada visible - 2026-10-16

- Pedido del dueño: que el número no sea siempre `TKT-AAAA-NNNNN`. **Administración → Ticketera → Numeración**: prefijo, año (2026, 26 o sin año), dígitos (3 a 10) y próximo número (solo sube), con vista previa. Una **general** y otras que se asignan a las áreas; varias áreas pueden compartir una. Decisiones del dueño: numera el **área que pide** el ticket y el correlativo **nunca vuelve a 1**. Los tickets existentes conservan su número; la general sigue desde el último usado. Si un número ya existe (dos numeraciones con el mismo prefijo, un respaldo restaurado) salta al siguiente. En **Áreas y niveles** la ficha del área muestra su numeración (solo vista).
- Migración 000048 (`ticket_number_series`, `areas.ticket_series_id`); rutas `/api/config/ticket-series*`; `GET /api/areas` trae `ticketSeries`.
- **Entrada vinculada a un ticket:** la nota «Entrada de bitácora vinculada: <código>» ahora dice «Se vinculó una entrada de la bitácora» con **Ver la entrada**, que la abre en un popup sin salir del ticket (texto, imagen, etiquetas y seguimiento; «Abrir en la Bitácora» si hace falta trabajarla). La pestaña **Bitácora** del ticket abre el mismo popup.

## [Rewrite] Copiar el número de un ticket con un clic - 2026-10-16

- Pedido del dueño: en la Ticketera, un clic en el número (lista o encabezado del detalle) lo copia y muestra «Copiado» un momento, sin abrir el ticket.

## [Rewrite] Defang que sirve y entradas enlazadas a tickets - 2026-10-16

- **Defang IoCs** (reporte del dueño: «no sirve»): sin `http` no hacía nada (`www.algo.com` quedaba igual), y Bitácora y Reportes tenían dos versiones distintas. Ahora es una sola: `http/https/ftp`, dominios sueltos (por su terminación: `.com`, `.cl`, `.ru`…), correos e IPs con puerto. Los nombres de archivo no se tocan (`hola.zip`, `README.md`, `malware.exe`); las terminaciones que también son archivos (`.zip`, `.md`, `.py`…) solo cuentan con `www.` delante o dentro de un enlace. Dice cuántos indicadores neutralizó. En Reportes revisa todos los campos de texto, no solo origen, destino y evidencia.
- **Enlazar una entrada a un ticket desde su detalle** (pedido del dueño): sección **Ticket** con el interno (abre el ticket) y el de GLPI (abre su ficha si GLPI está configurado), **Enlazar ticket** (Interno o GLPI, por número) y quitar el enlace. Rutas `PUT /api/entries/{id}/glpi-ticket` y `DELETE /api/entries/{id}/ticket-link`; el detalle de la entrada trae `ticket`, `glpiTicketId` y `glpiTicketUrl`.

## [Rewrite] Imagen propia en el correo de cumpleaños - 2026-10-16

- Pedido del dueño: poder cambiar la ilustración del correo. En **Correos de cumpleaños**, **Cambiar imagen** sube una propia (PNG, JPEG, WebP o GIF, hasta 2 MB) y **Volver a la original** deja la de los hámsters. Se achica sola a 760 px; un GIF se deja igual para no perder la animación. La prueba y los envíos usan la que esté puesta. Queda en Auditoría.
- Migración 000047 (`app_config.birthday_image*`); rutas `PUT/DELETE /api/config/birthday-emails/image`.

## [Rewrite] Paridad con el legacy: arreglos chicos - 2026-10-16

- Decisiones del dueño 2026-10-16 (revisión de paridad con el legacy).
- **Borrar un checklist del historial:** solo el admin, con motivo; queda en Auditoría con todos sus servicios (`shiftcheck.delete`). El checklist de un cierre de turno no se borra. `DELETE /api/shift-checks/{id}`.
- **Auditoría:** junto a las categorías, un selector con los eventos que hay (con su cantidad) para filtrar por evento exacto, como el legacy. Categorías nuevas: Agenda y avisos, Inventario y Correo; los eventos de respaldo del legacy caen en Respaldos. `GET /api/audit-logs/events`.
- **Reemplazos de guardia:** un clic en un reemplazo de la línea de tiempo lo abre para cambiar quién reemplaza, las fechas y el motivo, o para borrarlo. Mismo permiso que crearlo. `PUT/DELETE /api/rotation-overrides/{id}`.
- **Directorio → Exportar CSV:** lo filtrado, con las columnas de la plantilla de importación (vuelve a entrar tal cual). Queda en Auditoría. `GET /api/directory/export`.
- **Turnos de trabajo:** flechas para cambiar el orden, que se usa en todas las pantallas. El ETL trae el orden del legacy. Migración 000046; `PUT /api/work-shifts/reorder`.
- **Eventos del catálogo:** importar desde un .csv o .json (lo que ya existe se salta). `POST /api/report-events/import`.
- **Fuentes de log:** se pueden borrar; si un activo la usa, se pide desactivarla. `DELETE /api/log-sources/{id}`.

## [Rewrite] Paridad con el legacy: filtros y etiquetas de la Bitácora - 2026-10-16

- Decisiones del dueño 2026-10-16: en la barra de filtros actual; sugerencias para todos y la administración de etiquetas solo para el admin.
- **Filtros:** «Mías» en la barra; en «Más filtros», autor y cliente. El cliente sale del servicio o del activo de la entrada, y en las entradas del legacy con un cliente de varios servicios, de su etiqueta `cliente:X`. La exportación a CSV respeta los mismos filtros.
- **Etiquetas:** al escribir se sugieren las que ya existen (sin distinguir mayúsculas, las más usadas primero), también en el filtro. **Administración → Etiquetas** (con SOC o NOC) muestra cada una con su uso y último uso, y el admin la renombra (si el nombre nuevo existe, se juntan; sirve para unir «SIEM» y «siem») o la borra de todas las entradas. Queda en Auditoría.
- Rutas nuevas `/api/entries/authors`, `/api/entries/tags` y `/api/admin/entry-tags*`; `GET /api/entries` acepta `author` y `client`.

## [Rewrite] Paridad con el legacy: avisos de turnos - 2026-10-16

- Revisión de paridad con el legacy (2026-10-16): faltaban dos correos. Decisiones del dueño: «igual al legacy».
- **Checklist no realizado:** a las 09:30 (configurable), si nadie hizo el checklist de inicio del día, un correo a quien está de guardia N1 no hábil y a los N2. Uno al día como máximo. Mismo HTML del legacy.
- **Guardia sin cubrir:** desde las 09:00, si la semana que empieza en 7 días (configurable) tiene una de las guardias marcadas (N2, TI y N1 no hábil, como el legacy) con un hueco, un correo a los N2 que además nombra las guardias. Una vez por semana revisada. Apagado por defecto, como el legacy.
- Se configuran en **Administración → Turnos → Avisos**. El ETL trae los ajustes del legacy (`checklistAlert*`, `escalationReminder*`) y marca las guardias que revisaba. Migración 000045; rutas `GET/PUT /api/config/shift-alerts`. Los dos correos están en la muestra de Administración y en `docs/correos/`.
- Login: el texto «Expiración: Analistas/Admin 4h | Invitados 2h» ahora dice «La sesión dura 8 horas» (no hay cuentas de invitado: decisión del dueño, no vuelven).

## [Rewrite] Carpeta de correos para soporte - 2026-10-16

- Pedido del dueño: cada tipo de correo en su propio archivo, para que soporte los revise sin buscar en el código. **`docs/correos/`** tiene un `.html` por correo (34: los de la Fase 12, todas las variantes de la Ticketera, los de la Agenda, el aviso con acuse, el resumen mensual y el aviso de escalamiento), cada uno con un comentario de qué correo es, su asunto y cuándo sale, y un `README.md` con la lista.
- Las imágenes van una vez en `docs/correos/img/`. El logo de la marca se llama siempre `logo-marca`: los correos reales leen la marca al enviarse, así que si se cambia el logo en Administración → Marca cambia en todos los correos; la carpeta se regenera después.
- **El logo va achicado en los correos:** `branding.Load` lo deja en 480 px de lado como máximo (PNG, sin recortar y con su transparencia; un SVG o un logo chico quedan igual) y lo guarda en memoria hasta que cambie. Un logo subido tal cual viajaba completo en cada correo: el de la instalación de prueba pasó de 2 MB a 62 KB. La app sigue mostrando el archivo original.
- La genera `backend-go/cmd/mail-previews` con el mismo catálogo que Administración → Correo → «Muestras de todos los correos», que ahora manda también los correos de la Agenda (resumen diario y aviso), el recordatorio de un aviso con acuse y el resumen mensual (18 en total).

## [Rewrite] Segunda etapa de áreas (spec/16 §6.1, 9.7) - 2026-10-16

- Diseño aprobado por el dueño el 2026-10-15. Decisiones: los flujos pueden repetirse; cada paso elige si espera al anterior (y se corre si el anterior se atrasa) o va en paralelo; el calendario en Outlook trae solo lo que está a nombre de la persona; el resumen mensual se congela al cerrar el mes; su correo usa la plantilla de lista del legacy (no hay uno mensual en el legacy); las ventanas que caen en feriado no se aplican, salvo urgencia aprobada por la jefatura.
- **Flujos entre áreas** (Agenda → Flujos): pasos en orden, cada uno con su área, responsable (persona, nivel o guardia), pasos internos y plazo en días hábiles. «Al terminar el anterior» espera y vence desde que el anterior se cierra (un omitido también libera al siguiente); «en paralelo» vence desde el inicio. El responsable recibe el aviso cuando su paso empieza. En Mis pendientes lo que espera va en «En espera», con a qué espera; la pestaña muestra cada flujo con sus pasos unidos por flechas y su estado. Se repiten con las recurrencias de la Agenda (una vuelta por fecha).
- **Calendario en Outlook** (Perfil → Calendario, funcionalidad «Calendario en Outlook»): enlace ICS secreto por persona, solo lectura, con sus vencimientos como eventos de todo el día «disponibles» y, si quiere, las ventanas de mantenimiento de sus áreas. Copiar, generar uno nuevo (invalida el anterior), desactivar y pasos para Outlook web, de escritorio y Google Calendar. Queda en Auditoría.
- **Resumen mensual** (Mi equipo → Resumen mensual): tareas a tiempo, atrasos que quedaron abiertos, omitidas, tickets resueltos dentro del SLA y días ausente, por persona y total del área, con la diferencia contra el mes anterior. El mes se congela el primer día hábil del mes siguiente. Enviar por correo (dominios válidos de Reportes) o descargar en PDF.
- **Ventanas que se repiten** (Escalamiento → Ventanas): cada semana (días y horario, también pasando la medianoche) o cada mes (día fijo o «el tercer domingo»), con vigencia y vista previa. Se generan 60 días hacia adelante y el escalamiento las respeta como cualquier ventana. Cada una se salta una vez; la de feriado no se aplica hasta que la jefatura o el admin pulsa «Aplicar igual» (queda quién). El ETL pasa las mantenciones del legacy con horario como series.
- Migración 000044 (`agenda_flows`, `agenda_flow_runs`, `agenda_tasks.flow_*`, estado `waiting` en `agenda_occurrences`, `calendar_feeds`, `monthly_summaries`, `maintenance_window_series` y la serie en `maintenance_windows`). Rutas nuevas `/api/agenda/flows`, `/api/users/me/calendar`, `/cal/{token}.ics`, `/api/team/monthly`, `/api/maintenance-windows/series*` (spec/04, docs/api.md).

## [Rewrite] Importación de equipos desde GLPI (spec/16 §5.1, 9.6) - 2026-10-15

- Diseño aprobado por el dueño el 2026-10-15. Decisiones: se traen computadores y equipos de red; importación manual con revisión y automática opcional; GLPI manda en sus campos; lo borrado o en la papelera de GLPI queda dado de baja, nunca se borra; un equipo de la app con la misma serie se salta y se puede vincular; si un equipo vuelve a GLPI se reactiva; la automática corre a las 02:00 o cada 6 horas; seguro contra bajas masivas del 10 %.
- **Administración → GLPI** (aparece con «Sincronización con GLPI» encendida en Funcionalidades): conexión con la **API clásica** de GLPI (`apirest.php`, App-Token + User-Token cifrados, como el legacy; la API v2 de GLPI 11 pide guardar usuario y contraseña) y **Probar conexión**, que si falla explica el error, la causa probable y el siguiente paso; tipo de computador de GLPI → tipo de equipo, área dueña de lo importado y entidad de GLPI → cliente o «No importar»; importación automática.
- **Revisar ahora → Importar:** muestra qué se crea, qué cambia (antes → después), qué se reactiva, qué se da de baja y qué se salta, y recién al importar guarda. Cada equipo guarda su ID de GLPI: al reimportar se actualiza, nunca se duplica.
- **GLPI manda en sus campos** cuando trae el dato: nombre, serie, marca y modelo, SO y versión, CPU, RAM, disco, IP de red, cliente (por entidad) y localidad (por ubicación, mismo nombre). Área, responsables, rack, otros datos e historial son de la Bitácora. Lo creado en la app nunca se toca.
- **Seguro:** una lectura que falla a medias no aplica nada; si no se puede leer un componente (por permisos), se importa sin ese dato. Si en una corrida desaparece más del 10 % de lo importado, la automática no da de baja y avisa en la campana a los administradores (aviso nuevo `glpi.import`, una vez al día).
- **Inventario:** los equipos importados muestran «GLPI #id», filtro **De GLPI**, aviso en la ficha con enlace «Abrir en GLPI», una nube en los datos que actualiza GLPI y los cambios en el historial como «GLPI».
- La administración abre una sección desde la URL (`/admin?section=glpi`), para el enlace del aviso.
- Migración 000043 (`glpi_config`, `glpi_import_runs`; `assets` con `glpi_itemtype`, `glpi_id` y `glpi_removed_at`; el historial admite `glpi`). Paquete `internal/glpi` y un GLPI falso para las pruebas (`internal/glpi/glpitest`). Rutas nuevas `/api/glpi/*` (spec/04, docs/api.md).
- Sigue en el backlog: tickets con GLPI (traer y enviar), impresoras, teléfonos y periféricos, y los webhooks de GLPI 11.

## [Rewrite] Notificaciones y ventanas de mantenimiento ampliadas (spec/16 §4.5–4.6, 9.5) - 2026-10-15

- Diseño aprobado por el dueño el 2026-10-15. Decisiones: resumen diario a las 08:00 de los días hábiles; formato del correo: la plantilla de lista de Dotación del legacy, sin diseñar uno nuevo; no se apagan los atrasos ni los avisos con acuse; las jefaturas envían avisos con acuse sin pedir el permiso; la campana guarda 90 días; los tres avisos de tickets están y cada persona los apaga; la ventana desde una tarea, solo para tareas de una vez.
- **Campana** en la barra lateral con las no leídas en vivo, panel con «No leídas / Todas», «Marcar todas leídas» y acceso a las preferencias. Los avisos iguales se agrupan. El evento en vivo solo lleva a quiénes les llegó: el contenido se pide a la API.
- **Aviso emergente** (abajo a la derecha, «Ver» y «Más tarde»), **notificación del navegador** opcional por persona y **popup de inicio de turno** con lo que vence hoy y lo atrasado.
- **Correo:** resumen diario solo a quien tiene algo, y al instante el atraso y los avisos antes del vencimiento. La plantilla de lista del legacy acepta otros encabezados; el correo de Dotación sale idéntico.
- **Qué avisa:** Agenda (asignada a ti, a tu nivel o a tu guardia; avisos N días hábiles antes; vence hoy; atraso solo al responsable; traspaso; a la jefatura por una ausencia), Tickets (asignado o resolutor, derivado a tu área, comentario en uno tuyo), Inventario (solicitud de baja a quien decide) y ventanas de mantenimiento de tu área al empezar y terminar.
- **Preferencias** en Mi perfil → Notificaciones (emergente y correo por tipo, resumen diario, navegador) y **Administración → Notificaciones** (hora del resumen, lo que no se apaga, agrupación, días que guarda la campana).
- **Avisos con acuse de lectura:** ventana que solo se cierra con «Leído», uno tras otro; a personas, un nivel de un área, áreas enteras o todos; ahora o programado; con fecha en que deja de aparecer. Quien lo envía ve el avance, quién falta y les recuerda por correo. Permiso nuevo `notices:send` (la jefatura de área ya lo tiene). El acuse queda en Auditoría y el texto en la campana.
- **Ventanas de mantenimiento:** también por cliente, área o equipo de la app (el escalamiento las respeta: cliente del servicio o del activo, área de la política o del activo, equipos de los llamados), «Cerrar ahora» para una en curso (queda quién la cerró), «Cancelar» para una programada, se ven en el calendario de la Agenda y se pueden crear desde una tarea de una vez (se mueven con ella).
- Migración 000042 (`notifications`, `notification_settings`, `notification_prefs`, `agenda_occurrence_alerts`, `notices`, `notice_recipients`; `maintenance_windows` con cliente, área, equipo, tarea de origen y cierre anticipado). Rutas nuevas `/api/notifications/*`, `/api/notices/*`, `/api/maintenance-windows/overview` y `/{id}/close` (spec/04).
- Queda para cuando vuelva la 9.4 (Gestión CSM, en validación): la tarea «avisar al cliente» que crea una ventana y las comunicaciones internas del CSM.

## [Rewrite] Agenda (spec/16 §4.3, 9.3) - 2026-10-14

- Diseño aprobado por el dueño el 2026-10-14. Decisiones: la Agenda aparece para todos los perfiles; omitir una ocurrencia lo pueden el responsable y quien la asignó, siempre con motivo; los feriados se importan desde un archivo incluido en la app (Chile 2026 y 2027) y los regionales se agregan a mano; en el cierre de turno una tarea se pasa a quien entra o se devuelve al nivel.
- **Agenda** (menú nuevo): **Mis pendientes** (lo propio, de mi nivel y de mi guardia; atrasadas, hoy, próximos 3 días hábiles, más adelante y lo cerrado hoy), **Calendario** (mes y semana, días no hábiles sombreados, filtros por área, cliente y «solo las mías») y **Gestión** (lo que asigné o, para la jefatura, todo su área: próxima fecha, últimas veces, estado e indicadores de 90 días).
- **Tareas**: responsable persona, nivel de un área o quien esté de guardia; una vez, cada N días, semanal, día hábil N, último día hábil o día fijo que se adelanta o posterga; avisos, pasos, cliente, enlace a documentación e informe de Reportes que la cierra. Las próximas fechas se ven al elegir. Se asigna a uno mismo y hacia abajo en el área; la jefatura a todo su área; Gestión y jefaturas también a otras áreas.
- **Ocurrencias**: tomar (las de un nivel o guardia), pasos, hecha con nota y enlace, omitir con motivo, traspasar, devolver al nivel y reabrir. Vencen a las 20:00 del día (fin del horario hábil). Enviar el informe ligado al cliente la cierra sola. Una ausencia de Dotación (vacaciones, licencia) devuelve la tarea al nivel de la persona. Un cliente desactivado pausa sus tareas recurrentes.
- **Cierre de turno**: el popup muestra las tareas propias abiertas que vencen hasta el siguiente día hábil, para quedárselas, pasarlas a quien entra en el próximo turno o devolverlas al nivel.
- **Administración → Agenda**: horario hábil (días y horas; por defecto lunes a viernes de 08:00 a 20:00) y feriados por año (importar, agregar, quitar). Cambiar feriados u horario rehace las ocurrencias que nadie empezó.
- Motor de fechas en `internal/agenda` (días hábiles, recurrencias, feriados incluidos por país). Las ocurrencias se generan 92 días hacia adelante cada 10 minutos y al leer; más allá, el calendario las proyecta.
- Migración 000041 (`agenda_settings`, `holidays`, `agenda_tasks`, `agenda_occurrences`). Rutas nuevas `/api/agenda/*` (spec/04).
- Queda para la 9.5 (centro de notificaciones): enviar los avisos que se configuran en cada tarea y avisarle a la jefatura cuando una ausencia devuelve una tarea al nivel.

## [Rewrite] Inventario (spec/16 §4.2, 9.2) - 2026-10-14

- Diseño aprobado por el dueño el 2026-10-14. Decisiones: localidad opcional; crean y editan el área dueña, las áreas responsables y el admin; dar de baja y borrar solo el admin y la jefatura del área dueña, y los demás lo piden; tipos de responsabilidad en una lista que el admin amplía; carga masiva por CSV sin guardar el archivo.
- **Inventario** (menú nuevo): lista por área (dueña o responsable) con filtros por tipo y búsqueda por nombre, código, IP o serie. Ficha con los **campos de su tipo**, **varias IP** con su tipo (Red, VIP, iLO/iDRAC, Otra), **responsables** (área, persona u organización externa), identificación, ubicación y otros datos.
- **Historial** automático: cambios de ficha, trabajos registrados, tickets resueltos con el equipo como lugar y cargas masivas. Pestaña Tickets.
- **Bajas:** admin o jefatura del área dueña dan de baja, reactivan o borran (no se borra un equipo con registros en bitácora o escalamiento). Los demás envían una solicitud con motivo; quien decide ve el número en el menú, en vivo, y acepta o rechaza.
- **Carga masiva por CSV:** plantilla por tipo, revisión fila por fila, alta o actualización por código, exportación en el mismo formato. El archivo se procesa en memoria y no se guarda.
- **Administración → Inventario:** tipos de equipo con sus campos (texto, número, lista, fecha) y tipos de responsabilidad.
- Un equipo sin localidad también puede ser el lugar de un ticket (no sale en el Mapa).
- Migración 000040 (`asset_kinds`, `responsibility_types`, `asset_ips`, `asset_responsibles`, `asset_events`, `asset_requests`; `assets.area_id`, tipo, modelo, serie, rack, posición y campos; la localidad pasa a ser opcional). Los activos de hoy pasan al área NOC, con su IP como «Red». Rutas nuevas `/api/inventory/*` (spec/04).

## [Rewrite] Tickets por área (spec/16 §4.1, 9.1) - 2026-10-14

- Diseño aprobado por el dueño el 2026-10-14. Decisiones: el área es un campo propio del ticket (no sale del equipo); al derivar, el ticket vuelve a Nuevo sin equipo ni resolutores; un Operativo SOC/NOC ve su cola y lo que su área pidió (ya no todos los tickets).
- **Ticketera**: pestañas **Cola de mi área**, **Pedidos por mi área** y **Todas las áreas** (admin y perfil Gestión). La lista muestra el área y «pedido por». Al crear se elige el **área que lo resuelve** (parte en la propia) y el equipo se ofrece entre los de esa área.
- **Panel**: filas **Área** (con **Derivar a otra área…**, motivo obligatorio, queda en la actividad) y **Pedido por**. Lo que pidió tu área se ve y se comenta, pero no se trabaja: sin cambiar estado, equipo, resolutores, lugar, tareas ni relaciones.
- El servidor hace cumplir lo mismo: un ticket de otra área responde 404, y uno que pidió tu área responde 403 a todo lo que no sea verlo o comentarlo. El Mapa cuenta solo los tickets visibles.
- Migración 000039 (`tickets.area_id`, `tickets.requested_area_id`): los tickets de hoy van a la cola del SOC, los de alcance NOC a la del NOC. Los respaldos anteriores se completan igual al restaurar. Rutas nuevas `GET /api/tickets/scope`, `PUT /api/tickets/{id}/area`; `GET /api/tickets?queue=mine|asked|all`; `POST /api/tickets` acepta `area`.

## [Rewrite] Lugar del ticket y tickets en el Mapa (#24, 7b) - 2026-10-14

- Diseño aprobado por el dueño el 2026-10-14. Decisiones: el lugar es una localidad **o** un activo; los tickets van en el Mapa con capa y color propios (azul). Por defecto: siempre opcional y no se muestra en el seguimiento público.
- **Ticketera**: campo **Lugar** al crear el ticket y fila **Lugar** en su panel (cambiar, quitar, «Ver en el mapa»), con un buscador de localidades y activos; con un activo, la localidad sale del activo. El cambio queda en la actividad. La lista muestra la localidad.
- **Mapa**: capa **Tickets abiertos** (azul) con la Ticketera encendida; manda el color más grave (incidente, mantenimiento, ticket) y la lista muestra todo. El detalle lista los tickets y abre cada uno.
- Migración 000038 (`tickets.territorial_unit_id`; los tickets con activo toman su localidad). Ruta nueva `PUT /api/tickets/{id}/place`; `POST /api/tickets` acepta `territorialUnitId`.

## [Rewrite] Mapa con OpenStreetMap (#24) - 2026-10-14

- Diseño aprobado por el dueño el 2026-10-14. Decisiones: entrada propia del menú (módulo NOC, perfil Operativo, `Alt+0`); «a revisar» = incidentes de escalamiento abiertos + ventanas de mantenimiento activas; la capa de activos queda para después.
- **Mapa**: las localidades del Territorio con coordenadas; en rojo las que tienen un incidente abierto (directo o sobre uno de sus activos), en ámbar las que están en mantenimiento. A la derecha, los sectores a revisar y el detalle de la elegida (equipos que la cubren, incidentes, mantenimientos y «Ver escalamiento»). Se actualiza cada 60 s solo con la pestaña a la vista.
- Lo liviano: **Leaflet 1.9.4** (~37 kB comprimido) se descarga solo al abrir un mapa; los puntos se dibujan en un único lienzo; sin PostGIS.
- **Administración → Territorio**: fondo del mapa (OpenStreetMap público, servidor propio o sin fondo con la silueta de los países) y «Sin ubicación», para ubicar con un clic las localidades sin coordenadas.
- Migración 000037 (`app_config.map_tiles_mode`, `map_tiles_url`). Rutas nuevas `GET /api/map/points`, `GET /api/map/units/{id}`, `GET/PUT /api/config/map-tiles`.

## [Rewrite] Áreas y niveles: la ficha de cada área - 2026-10-14

- Diseño aprobado por el dueño en el canvas (v39, "Ficha del área"): todo lo de la gente de un área en un solo lugar.
- **Administración → Áreas y niveles**: lista de áreas a la izquierda; cada una abre su ficha con **Personas** (nivel, Jefe y permisos extra, que se guardan al tocar; agregar a alguien existente o a una persona nueva con contraseña temporal; sacar del área), **Guardias** y **Escalamiento** del área, más su perfil y el interruptor de área activa. «Niveles» abre la lista de niveles.
- Rutas nuevas `GET/POST /api/areas/{code}/people` (spec/04).

## [Rewrite] Módulo y área son cosas distintas - 2026-10-14

- Pedido del dueño: el **módulo** SOC/NOC son las funciones (bitácora SOC, servicios, activos, territorio, escalamiento por servicio o zona) y se enciende en **Módulos**; el **área** SOC/NOC es la gente (personal, jefaturas, permisos) y se administra en **Áreas y niveles**. Apagar el área ya no apaga funciones, ni al revés.
- Migración 000036: los módulos vuelven a `app_config.soc_module_enabled` / `noc_module_enabled`, partiendo del estado que tenían. El ETL enciende el módulo SOC; los respaldos de entre 000033 y 000036 se actualizan al restaurar.

## [Rewrite] Módulos vuelve a encender SOC y NOC; panel por área más compacto - 2026-10-14

- Pedido del dueño: **SOC, NOC y la Ticketera se encienden y apagan en Administración → Módulos**, los tres con su interruptor (deshace el traslado de 9b a Áreas y niveles). El interruptor de SOC/NOC es el mismo `active` de su área; se mantiene la regla de que al menos uno quede encendido.
- Usuarios y grupos → panel de la persona: cada área en dos líneas (nombre, perfil y «Jefe»; debajo los niveles en una barra Fuera · N1 · N2 · N3).

## [Rewrite] Guardias y escalamiento por área (spec/16, etapa 9e) - 2026-10-14

- Diseño aprobado por el dueño en el canvas (v38, "Guardias y escalamiento por área").
- Migración 000035: cada guardia y cada política de escalamiento tiene **área dueña**. «Guardia N2» y «Guardia N1_NO_HABIL» quedan en SOC; «Guardia TI» pasa al área TI (se crea si falta); las políticas existentes, en SOC. El ETL y los respaldos anteriores siguen la misma regla.
- Cada área ve sus guardias y políticas; su **jefatura las edita** desde **Mi equipo**, con pestañas nuevas Guardias (guardias, integrantes, guardia nueva y la línea de tiempo) y Escalamiento (políticas y llamados). El admin ve todas y cambia el área dueña en Administración → Escalamiento.
- La gente de TI o Infraestructura ve **Turnos** (Guardias en solo lectura y Dotación de su área) y **Escalamiento** (solo sus políticas). El menú ahora respeta el perfil: Bitácora y Reportes solo para el perfil Operativo.
- Rutas nuevas `POST /api/guards`, `POST/DELETE /api/guards/{cycleId}/members`; `?area=` en guardias, políticas y Dotación (spec/04).

## [Rewrite] Usuarios por área y nivel: los grupos se arman solos - 2026-10-13

- Pedido del dueño («me complico»); diseño aprobado en el canvas (v36, "Usuarios por área y nivel").
- **Usuarios y grupos → panel de la persona**: una fila por área con su nivel («—» = fuera), «Jefe» por área, permisos extra y la vista previa del menú; se guarda todo junto. Una persona puede estar en varias áreas con un nivel distinto en cada una.
- Por debajo se arman o reutilizan solos los grupos («Infraestructura N1», «Jefatura Infraestructura», «Directorio: escribir»). Los grupos hechos a mano se respetan mientras sigan de acuerdo con lo elegido.
- **Áreas y niveles**: columna Perfil (el de los grupos que se arman solos); migración 000034 (`areas.default_profile`: SOC y NOC Operativo, las demás Resolutor). Los respaldos anteriores se actualizan al restaurar.
- Enlaces entre pantallas: «¿Falta un área? Créala en Áreas y niveles» y «Ir a Usuarios y grupos». Arreglos: «1 grupos» → «1 grupo»; el nombre del grupo ya no sale pegado a su código; aviso de jefatura sin áreas.
- Ruta nueva `GET/PUT /api/users/:id/placement` (spec/04).

## [Rewrite] Mi equipo: la jefatura de área (spec/16, etapa 9d) - 2026-10-13

- Diseño aprobado por el dueño en el canvas (v35, "Jefatura de área: Mi equipo").
- Capacidad nueva **«Jefatura de área»** (`area:lead`) en Usuarios y grupos → Grupos: el grupo es jefatura de sus áreas y ve **Mi equipo** en el menú (`Alt+9`).
- **Mi equipo**: personas activas, tickets abiertos, SLA vencidos y ausentes hoy; la gente del área con su grupo, cómo está hoy (Dotación y guardias), sus tickets abiertos y vencidos; por persona, su semana y sus tickets.
- La jefatura agrega personas (rol usuario, contraseña temporal que se muestra una vez), les cambia el grupo y las da de baja o reactiva. Solo grupos de sus áreas, nunca admin; no toca administradores ni a quien tiene grupos de otras áreas. Auditado (`team.person.*`).
- Rutas nuevas `/api/team/*` (spec/04). Sin migración: usa las tablas de 9a.
- Guardias y escalamiento del área para la jefatura: en 9e (decisión del dueño).

## [Rewrite] El perfil decide el menú (spec/16, etapa 9c) - 2026-10-13

- Solo los grupos con perfil **Operativo** abren SOC/NOC (Bitácora, Turnos y Checklist, Escalamiento, Reportes). Un grupo Resolutor o de Gestión con el área SOC ve los datos de esa área (tickets), no la bitácora. La regla la aplica el backend (`middleware.RequireModule` y `GET /api/users/me/capabilities`), y el menú la sigue solo: lo que se ve y lo que se deja pasar no pueden divergir.
- Resolutor y Gestión ven, por ahora, Tickets y Directorio; inventario, trabajos y metas se suman cuando existan (9.2–9.4). La vista previa del editor de grupos muestra eso.

## [Rewrite] Administración → Áreas y niveles y el editor de grupos (spec/16, etapa 9b) - 2026-10-13

- Diseño aprobado por el dueño en el canvas (v34, "Áreas, niveles y perfiles").
- **Administración → Áreas y niveles** (grupo Personas): crear áreas (el código sale del nombre), renombrarlas, encenderlas o apagarlas, con cuántos grupos usa cada una; SOC y NOC son de sistema. Niveles: crear, renombrar y ordenar.
- **SOC y NOC se encienden en Áreas y niveles** (propuesta del diseño): Módulos muestra su estado con un botón que lleva ahí y queda con el interruptor de la Ticketera. Se mantiene la regla de que al menos uno de SOC, NOC o la Ticketera quede activo, y el menú cambia al instante.
- **Usuarios y grupos → Grupos**: la tabla muestra áreas, nivel y perfil; "Editar" abre el panel con áreas (varias), nivel, perfil (Operativo, Resolutor, Gestión, con lo que ve cada uno) y la vista previa del menú. El alta de grupo usa el mismo panel. El perfil se guarda; el menú por perfil llega en 9c.
- Rutas nuevas: `/api/areas` y `/api/levels` (spec/04).

## [Rewrite] Áreas, niveles y perfiles: la base (spec/16, etapa 9a) - 2026-10-13

- **Migración `000033`**: tablas `areas` (SOC y NOC como áreas de sistema, con ids fijos), `levels` (N1, N2, N3) y `permission_group_areas`; `permission_groups` gana `profile` (operativo, resolutor, gestión; los existentes quedan Operativos) y `level_id`. `permission_groups.module_scope` pasa a las áreas del grupo y `app_config.soc/noc_module_enabled` al `active` de SOC y NOC; las columnas viejas se eliminan.
- Para el usuario no cambia nada: el acceso se calcula igual (`modules.EffectiveScope` sobre las áreas), Módulos y el asistente inicial encienden las áreas, y Usuarios y grupos mantiene su selector SOC/NOC/ambos/ninguno sobre las áreas del grupo.
- API de grupos: `areas`, `profile` y `levelId` en lugar de `moduleScope`. `GET /api/users/me/capabilities` suma `areas`.
- **Respaldos**: uno anterior a 000033 se actualiza al restaurarlo (las áreas salen de sus `module_scope` y de los interruptores). Después de restaurar o purgar se vuelven a sembrar los catálogos que siembran las migraciones si faltan; antes, purgar dejaba la Ticketera sin configuración y crear un ticket fallaba.

## [Rewrite] Correo: login con Office 365 y muestras de todos los correos - 2026-10-13

- **Arreglo — Office 365 rechazaba todos los correos** ("504 5.7.4 Unrecognized authentication type"): la 2.0 siempre iniciaba sesión con PLAIN y Office 365 solo ofrece LOGIN (el legacy, con nodemailer, elegía LOGIN). Ahora se usa el método que anuncia el servidor (PLAIN si está; si no, LOGIN), sin mandar la contraseña sin TLS.
- **Administración → Correo → Muestras de todos los correos**: manda un ejemplo de cada uno de los 14 correos de la app (prueba, informe, boletín, reporte de turno, checklist en rojo, recordatorio, dotación en calendario y lista, cumpleaños, recuperar y cambiar contraseña, 3 de la Ticketera) a hasta 5 buzones, para revisarlos en Outlook y Gmail (pendiente 4). Usa las mismas funciones que los envíos reales.
- **Reportes**: si falta un campo obligatorio, el aviso dice cuál ("Falta completar: Nombre del evento"), lo marca en rojo y lleva a él.

## [Rewrite] Administración → Ticketera y avisos por correo - 2026-10-13

- **Sección nueva Administración → Ticketera** (pedido del dueño: "todo lo de tickets en una sección, para configurarlo a gusto"), visible solo con la Ticketera encendida:
  - **General y SLA**: plazos de respuesta y resolución por prioridad (P1–P4) y para requerimientos, el umbral "en riesgo" del semáforo y la firma ante el cliente. Antes estaban fijos en el código; los valores por defecto son los mismos (1 h / 8 h / 72 h, 75 %, "Mesa de Operaciones").
  - **Avisos por correo** (spec/15, decisiones del dueño del mismo día): interruptor general, grupo Equipo (copia de respaldo, un interruptor por evento, no avisar a quien hizo el cambio) y grupo Cliente (solo tickets con "Afecta al cliente", P1 y P2 por defecto, comentarios juntados cada 15 min, sin PIN). Vienen apagados.
- **En cada ticket**: casilla "Afecta al cliente", "Avisar a" (Para/CC del escalamiento del cliente, editable solo para ese ticket) y "Correos enviados" con "Reenviar".
- **Envío**: cola `ticket_mail_outbox` con despachador cada 30 s, reintentos a 1, 5 y 30 min, y avisos de SLA una sola vez por ticket. Formato del aviso simple del legacy.
- Migración `000032`. El botón "Abrir el ticket" de los correos abre la Ticketera en ese ticket (`/tickets?id=…`).
- Prueba de punta a punta contra Postgres y Mailpit dentro de una transacción que se deshace: nunca sale un correo real.

## [Rewrite] Turnos: condiciones con rango, OL deja de ser guardia, Dotación en una vista y territorio en árbol - 2026-10-13

- **OL es "Charla/Capacitación", no una guardia** (como el legacy): el ETL y el CSV de guardias la cargan como condición `training` de Dotación. La migración `000031` convierte el equipo "Guardia OL" ya restaurado en días de Dotación (19 tramos → 24 días) y lo borra.
- **Asignar condiciones como el legacy:** en Administración → Turnos → Guardias, "Nueva asignación" ofrece en un solo selector las guardias (N1 No hábil, N2, TI) y las condiciones (Teletrabajo, Charla/Capacitación, Vacaciones, Trámite Médico, Licencia médica), con persona, desde y hasta. `POST /api/work-shifts/assignments` acepta `untilDate` (rango inclusive, máx. 1 año).
- **Dotación (TV):** muestra solo la semana actual (lunes a domingo). Queda una sola vista (la "Vista operativa"; se quitó la tabla repetida de abajo), editable con un clic por el admin, con "Hasta" para varios días. En los temas blanco y rosado las barras usan un tinte suave con texto del color de la condición.
- **Territorio en árbol (pendiente #23):** marcar una región marca todo lo que tiene abajo (el padre queda a medias si solo una parte está marcada); cada nodo se abre y cierra, las regiones arrancan cerradas y hay Expandir/Contraer todo.

## [Rewrite] Modelo de datos en docs - 2026-10-09

- **`docs/modelo-de-datos.md`**: diagramas entidad-relación de las 73 tablas, en 13 dominios, generados desde el esquema real (`backend-go/sql/schema/0001_init_schema.sql`, con todas las migraciones). El diagrama del spec (`spec/03a`) era del diseño original y le faltaban 23 tablas (pools, incidentes, avisos por cliente, eventos del informe, marca, complementos, permisos…); queda congelado como referencia.
- **Herramienta nueva `backend-go/cmd/er-docs`**: regenera el documento (`go run ./cmd/er-docs`). Falla si una tabla nueva no tiene dominio, y una prueba falla si el documento no coincide con el esquema, así no vuelve a quedar atrás. Los 13 diagramas pasan el parser oficial de Mermaid.
- **`docs/modelo-er-legacy-2.0.md`** (antes `spec/14`, que no estaba en git): correspondencia colección del legacy → tablas, al día con los llamados dentro de la política (000030) y las guardias con hora exacta (000029).
- Enlaces en `docs/README.md`, `arquitectura.md`, `desarrollo.md` (paso nuevo al agregar una migración) y `migracion-legacy.md`.

## [Rewrite] Equipos: llamados dentro de la política, acciones en lote y borrado - 2026-10-07

- **Problema (dueño):** al restaurar el respaldo del legacy, Equipos se llenaba de "ALFA · 1er Llamado", "ALFA · 2er Llamado"… (el ETL creaba un equipo por cada llamado), no se podían borrar, y los equipos de una organización desactivada seguían ahí. Diseño aprobado en el canvas (artboard "Equipos y llamados de escalamiento", v32).
- **Llamados dentro de la política** (migración `000030`):
  - Cada paso tiene título ("1er llamado") y avisa a sus propias **personas del Directorio** (o a un pool con nombre), o a un **equipo real** (guardia, contrata).
  - El grupo de personas de un paso (`teams.kind = 'step'`) no tiene organización, no aparece en Equipos y se borra con su paso (trigger).
  - La migración convierte los datos ya restaurados: 19 de 20 pasos pasaron a ser llamados propios; el que queda como equipo tiene un ticket asignado. Los equipos que compartían varios servicios se copiaron, uno por paso, para poder editarlos por separado. El primer paso del ETL se titula "Aviso por correo (PARA y CC)".
  - **Administración → Escalamiento:** tarjetas por llamado con nombre, personas (búsqueda en el Directorio y pools), o un equipo; modo con varias personas; espera; subir y bajar; quitar; agregar. Cada cambio se guarda al momento. La resolución muestra el título del llamado.
- **Equipos:**
  - Agrupados por organización, con filtro por tipo, búsqueda y qué usa cada equipo (políticas, RACI, guardias, tickets).
  - Selección por fila o por organización y acciones en lote: **Activar, Desactivar, Borrar**.
  - Borrar avisa antes qué se lleva y, si se confirma, borra en cascada (llamados, RACI, guardias con sus turnos y reemplazos, integrantes, cobertura). Los tickets quedan sin equipo y **los contactos del Directorio no se tocan**. "Solo desactivar" como alternativa. Las políticas que pierden un llamado se renumeran.
  - La lista va a todo el ancho; el detalle se abre al lado al elegir un equipo.
- **Organización desactivada → sus equipos también** (`teams.deactivated_by_org`): se ocultan (filtro para verlos) y al reactivarla vuelven solo los que ella apagó.
- **ETL:** crea los llamados así desde el principio. Con el respaldo de prueba, Equipos baja de 38 a 19 (avisos preventivos, guardias y RACI).
- **API:** `PUT /api/escalation/policies/{id}/steps/{stepId}`, `POST /api/escalation/policies/{id}/steps/reorder` y `POST /api/teams/bulk`. `POST …/steps` acepta personas o equipo y devuelve la política. `GET /api/teams` trae `usage`, `organizationActive` y `deactivatedByOrg`.
- **Verificación:**
  - Contra Postgres: 24/24 (agregar, editar, reordenar y borrar llamados; usar un equipo real; no se puede usar el grupo de otro llamado; org desactivada y reactivada; activar, desactivar y borrar en cascada; sin grupos huérfanos). Datos de prueba borrados.
  - Frontend: 261/261 pruebas; Go: todas en verde.
  - Capturas en ES/EN, claro y oscuro, sin scroll horizontal.
- **Canvas:** a pedido del dueño quedó solo con lo pendiente (v33). La versión completa está en `respaldos/canvas-v32-completo.html` y en el historial del artifact.

## [Rewrite] Documentación nueva - 2026-10-07

- README reescrito: qué hace, inicio rápido, cómo está hecho y un mapa de la documentación.
- Documentos nuevos en `docs/`, escritos a partir del código: `guia-de-uso.md` (cada pantalla y los roles), `instalacion.md` (desarrollo y producción con HTTPS, respaldos fuera del contenedor y problemas comunes), `configuracion.md` (todas las variables de entorno y lo que se configura en la app), `operacion.md` (respaldos, restaurar, actualizar, monitoreo, emergencias), `arquitectura.md`, `api.md` (las 277 rutas generadas desde `main.go`, con su nivel de acceso, autenticación, errores y límites), `desarrollo.md` (entorno, pruebas, recetas y convenciones) y `migracion-legacy.md` (ETL, comparador de escalamiento, semilla territorial y corte), más un índice en `docs/README.md`.
- READMEs propios para `backend-go/` y `frontend-v2/` (este último era la plantilla de Angular CLI).
- `.env.example`: `BOOTSTRAP_MODULES` documenta también `tickets`.
- Hallazgo para producción, ahora documentado: sin `BACKUP_DIR` en un volumen, las copias quedan dentro del contenedor y se pierden al recrearlo.

## [Rewrite] Turnos: guardias en línea de tiempo - 2026-10-07

- Pedido del dueño: la semana del legacy era fácil de leer ("quién viene próximo"), pero equivocarse era fácil. Diseño aprobado en el canvas (artboard "Turnos: guardias", v31). Ahora es la primera pestaña de Administración → Turnos, **Guardias**.
- **Hora exacta**: las guardias dejan de ser semanas por fecha y pasan a inicio y fin con hora (migración `000029`: `rotation_slots.starts_at/ends_at`, rellenadas a las 09:00 en la zona del ciclo). "De guardia ahora", Escalamiento y el traspaso de turno usan la hora exacta. El ETL toma la fecha y hora reales del legacy.
- **Arriba**, quién está ahora en cada guardia, hasta cuándo y quién sigue. **Al medio**, la línea de tiempo de 2 o 4 semanas, con la línea de "ahora". Las barras se ven en curso, próximas, pasadas o como reemplazo, y dos personas a la vez se apilan. **Abajo**, los próximos relevos y la revisión de las próximas 4 semanas, que lista los huecos y las guardias que chocan con vacaciones o licencias de Dotación, cada uno con un botón para arreglarlo.
- **N1 y N2 siempre cubiertas** (`rotation_cycles.must_be_covered`, configurable por guardia). Un tramo sin nadie se marca en rojo y se cubre con un clic.
- **Panel de guardia**: solo integrantes de esa guardia, con una nota (libre, en otra guardia, vacaciones). Duraciones rápidas: 1 semana, 2 semanas o 2 días. Antes de guardar avisa si la persona ya está en otra guardia, si tiene una ausencia en Dotación, si quedan dos a la vez y si deja un hueco antes o después. Una guardia ya creada ofrece "Reemplazo por unos días" sin cambiarla.
- **Generar rotación**: se marcan las personas, se ordenan, y se elige desde cuándo (por defecto, donde termina la última), cuánto dura cada una y cuántas crear. La vista previa avisa de ausencias y cruces.
- **Configuración por guardia**: siempre cubierta, día de cambio y hora de cambio, que se toma del turno de trabajo enlazado (Turnos de trabajo, como en el legacy; sin turno, 09:00).
- **CSV del legacy** (se mantiene por si acaso): misma plantilla `condicion,usuario,fechaInicio,horaInicio,fechaFin,horaFin`, que también acepta "Guardia N2". Las guardias van a la línea de tiempo y Teletrabajo, Vacaciones, Trámite Médico y Licencia van a Dotación. Informa los errores por fila y no envía correos.
- La tarjeta antigua de rotación queda en "Turnos y rotación" como "Ciclos y pausas de guardia (avanzado)".
- Probado contra Postgres, 21/21: crear, editar y borrar, persona de otra guardia rechazada, rotación A-B-A sin huecos, configuración con turno enlazado y restaurada, y CSV con un error de fila. También frontend 252/252 y capturas en ES/EN, claro y oscuro, y en móvil sin scroll horizontal.

## [Rewrite] Ticketera: unir tickets, padre/hijo y cambiar cliente - 2026-10-07

- Pedido del dueño; diseño aprobado en el canvas (artboard "Ticketera: unir y padre/hijo", v29). Investigado GLPI (padre/hijo solo informativo, no sincroniza), Zendesk, Freshservice y ServiceNow. Migración `000028` (`tickets.parent_id`, `tickets.merged_into_id`, `ticket_comments.origin`).
- **Unir duplicados** ("Unir con…"): pueden el admin o quien creó cualquiera de los dos; mismo cliente y no cerrados; motivo obligatorio. Se elige cuál queda (por defecto el más antiguo). Todo el historial del otro pasa al principal marcado "desde TKT-…": comentarios, tareas y tiempo, imágenes, resolutores, entradas de bitácora, incidentes de escalamiento e hijos. El otro no se borra: queda "Cerrado · Unido a…" sin acciones, y su enlace público muestra el avance del principal. No se deshace; auditado.
- **Padre/hijo** (un solo nivel; los hijos pueden ser de clientes distintos): "Crear hijo" (prellenado), "Hacer hijo de…", "Agregar existente", "Quitar padre". Padre → hijos: "También en los N hijos abiertos" al comentar (cada cliente lo ve en su ticket, ↑ Padre); esperar proveedor pausa el SLA de los hijos y retomar los retoma; resolver el padre pregunta si se resuelven los hijos abiertos con la misma solución. Hijos → padre: sus cambios de estado y comentarios públicos aparecen en el padre (↓ TKT-…), con avance "X / N resueltos"; cuando todos terminan, el padre propone resolverse. En la cola, los hijos van bajo su padre y el padre muestra "N hijos".
- **Cambiar cliente** (registrado mal): admin o el permiso nuevo **"Cambiar el cliente de un ticket"** (`tickets:change_client`), que se asigna por grupo (N2, N3…) en Usuarios y grupos. Motivo obligatorio; renueva enlace público y PIN (el enlace anterior da 404), quita el servicio si era del cliente anterior, nota interna y Auditoría.
- Probado contra Postgres: 27/27 (incluye permisos 403, un solo nivel, clientes distintos, ya unido, enlace público del unido y del cliente cambiado); frontend 239/239.

## [Rewrite] Cierre de pendientes del spec (todo menos el orquestador) - 2026-10-07

- **Evidencia del escalamiento en la bitácora (HU-1t punto 2)**: quedaba un "llega con la Fase 9" en el servidor y la pantalla nunca lo usaba. Ahora, al abrir un incidente de escalamiento se crea en la misma transacción su entrada de bitácora (tipo incidente, tag `escalamiento`, servicio/activo/zona y GLPI). Cada intento ("Nivel 1 · Persona · No contesta (llamada) — nota → pasa al nivel 2"), comentario, cierre y reapertura queda ahí como comentario de sistema. El incidente trae "Ver en la bitácora", y `/entries?entry=<id>` abre esa entrada. Migración `000026` (`escalation_incidents.entry_id`).
- **Eventos del informe (catalogEvents del legacy)**: decidido migrarlos. 1.858 de 1.863 (5 repetidos) pasan a `report_events` (migración `000027`, paso nuevo del ETL; verificación 102/102). En Reportes, "Nombre del evento" sugiere del catálogo mientras se escribe y, al elegir, rellena "Motivo" con su texto por defecto, como el legacy, sin pisar lo escrito a mano. En Administración → Avisos por cliente hay una tarjeta "Eventos del informe" con búsqueda, páginas, alta, edición, activar y borrar.
- **Lecturas sensibles auditadas** (decisión: sí, paridad con el legacy, con los mismos nombres de evento): ver a quién llamar (`escalation.view.contacts.read`), listar o buscar en el Directorio (`directory.central.list.view`, sin guardar lo buscado porque puede ser un teléfono o correo) y ver un contacto (`directory.central.detail.view`). Los reportes por usuario del legacy no existen en la 2.0.
- **Setup inicial**: traducido ES/EN y con la opción **Ticketera**; sola es la instalación "solo Ticketera" (`ticketsEnabled` en `POST /api/setup/bootstrap`; `BOOTSTRAP_MODULES=tickets` para el arranque por `.env`).
- **Dotación** (Turnos) traducida ES/EN, incluidas las condiciones. Territorio ya lo estaba.
- **Guardia actual con varias personas**: cuando un rol tiene 2 o 3 personas a la vez (como en el legacy), ahora se muestran todas en Administración → Turnos y todas salen marcadas "de guardia" en Escalamiento. Antes salía una. `GET /api/rotation-slots/current` agrega `currentMembers`.
- **Bundle inicial 459,7 → 381,9 kB**: los textos de cada pantalla viajan con su código (`core/i18n/packs/`). En la carga inicial queda solo lo del shell y lo compartido. Se quitaron 33 textos que ya no se usaban. Recorrido de todas las pantallas y secciones en ES y EN sin ninguna clave sin traducir.
- **Login 57 → 14 kB de CSS**: CRT queda en el componente y los otros 5 temas son hojas aparte que se cargan solo al elegirlos (sin destello). Capturas de los 6 temas antes y después idénticas, dentro del ruido del fondo animado.
- Limpieza: fuera el componente placeholder de la Fase 3 y sus comentarios; `tickets:assign` no se implementa (hoy cualquier analista con Ticketera toma y asigna, como se pidió en el comentario #13); `GET /api/audit-logs/events` fuera del contrato (nunca existió); el reporte NOC sigue con el formato del legacy (regla: no se diseñan correos nuevos).
- Datos de prueba: el incidente de prueba "Prueba E2E HU-1t (borrar)" quedó cerrado en la base de desarrollo, porque los intentos son inmutables por diseño; su entrada de bitácora sí se borró.

## [Rewrite] Territorio masivo y buscador en Escalamiento - 2026-10-07

- **Activar o desactivar varias zonas a la vez** (Administración → Territorio): casilla en cada fila y "Seleccionar todas" (con búsqueda, "las que coinciden"); Activar o Desactivar va en una sola llamada (`POST /api/territorial-units/bulk-active`, solo toca las que cambian, auditado `territorial_unit.bulk_active` con cuántas). Nunca borra.
- **Escalamiento: escribir para elegir.** El "Elegir…" pasa a ser un buscador: mientras se escribe se llena con lo más probable primero (empieza igual → empieza una palabra → contiene → código/IP), sin importar tildes; flechas + Enter para elegir, Esc cierra. Sirve en Servicio, Activo y Zona. La búsqueda aparte de la barra superior se quitó porque hacía lo mismo.
- Probado contra la base de desarrollo: desactivar y reactivar quedó igual (317 de 317 activas).

## [Rewrite] Largo mínimo de contraseña configurable - 2026-10-07

- Pedido del dueño: el admin lo fija en Administración → Accesos (tarjeta "Contraseñas"), entre 4 y 64; **6 por defecto**, como el legacy. Migración `000025` (`app_config.password_min_length`).
- El servidor lo exige en los tres lugares donde se fija una contraseña: cambio propio, recuperación por correo y alta de usuario (`400 weak-password` con el mínimo en el mensaje). Las contraseñas que ya existen siguen sirviendo. El cambio queda en Auditoría (`password_policy.update`, con el valor anterior).
- Mi perfil lee el mínimo del servidor (`GET /api/auth/password-policy`, público para que también lo use la recuperación) y no deja enviar una más corta. Probado contra Postgres: alta y cambio propio con 7 caracteres rechazados con mínimo 10; desarrollo quedó en 6.

## [Rewrite] Escalamiento: Servicio primero y el selector a la izquierda - 2026-10-07

- Pedido del dueño: Servicio es lo que más se usa, así que ahora es la primera pestaña y viene elegida si SOC está activo (con solo NOC sigue partiendo en Activo). El selector "Elegir…" pasa al lado izquierdo, al inicio del bloque, para no tener que cruzar la pantalla.

## [Rewrite] Mi perfil rehecho, con verificación en dos pasos - 2026-10-07

- Pedido del dueño ("el panel de usuario está bien feo"). Diseño aprobado en el canvas (artboard "Mi perfil"), tomado del perfil del legacy: identidad arriba (foto con botón de cámara, nombre, usuario, cargo, rol, correo y último ingreso) y tres pestañas.
- **Datos personales**: nombre, teléfono y cumpleaños; el correo se ve con candado (lo cambia un administrador).
- **Seguridad**: contraseña actual, nueva y repetir (como el legacy), con medidor y botón Ver; el mínimo lo fija el admin (ver la entrada de arriba). **Verificación en dos pasos (TOTP)**: el servidor ya la tenía pero no había pantalla. Activar → QR + clave para escribir a mano + código de 6 dígitos → activa; desactivar pide la contraseña (una contraseña equivocada no cierra la sesión).
- **Preferencias**: tema, idioma, letra para dislexia y pantalla de login con miniaturas.
- `app-modal` acepta `[wide]` para diálogos más anchos. Pruebas nuevas en `profile-dialog.spec.ts` (6).

## [Rewrite] E2E pendientes: Ticketera pública y Auditoría - 2026-10-06

- **Ticketera (Fase 10), 16/16 con Postgres**: una entrada con "crear ticket" lo crea con número; otra con ese número queda enlazada al mismo ticket; el SLA se pausa en "esperando proveedor" y al volver a "en curso" suma el tiempo pausado; el seguimiento público pide PIN (sin PIN o con uno incorrecto: 401), muestra solo los comunicados públicos (nunca las notas internas) y no expone correos. Datos de prueba borrados; la Ticketera de desarrollo quedó apagada como estaba.
- **Auditoría, 19/19 con ~22.000 eventos reales**: paginación (440 páginas), filtros por evento (por prefijo: `auth.login` agrupa éxito y fallo), nivel, resultado, texto y fechas, combinados, error claro con un filtro inválido, CSV filtrado y la pantalla (buscar y paginar). El `checklist.abandoned` de Mi turno aparece con su `checkId`.
- La página pública del ticket mostraba una "B" fija en la cabecera: ahora va el ícono de Marca (sin ícono, la inicial del nombre).

## [Rewrite] El logo del informe de incidente salía recortado - 2026-10-06

- Aviso del dueño: en el "Reporte de Detección" salía solo el escudo, no el logo de Marca completo (escudo + "Orion"). El contorno blanco del legacy (`branding.OutlinedLogo`) recortaba los logos a 1600 px de ancho y el de producción mide 3722 px: quedaba solo la parte izquierda. Ahora se **achica** a 1000 px de lado manteniendo la proporción, sin recortar. Prueba nueva con un logo ancho.

## [Rewrite] Ensayo de paridad 1 (Fase 14) con datos de producción - 2026-10-06

- ETL completo con el respaldo de producción del 25-09 → respaldo 2.0 de **29.482 registros** (`respaldos/`, fuera de git; reemplaza al del 30-09, que pasa a `respaldos/anterior-2026-09-30/`), restaurado en una 2.0 nueva y vacía levantada aparte (puerto 18081, base `bitacora_etl_restore`; la de desarrollo no se tocó).
- Resultado del checklist de paridad (`spec/12` §2.2): respaldo → restauración idéntico en 44 tablas; auditoría 21.786 = 21.786; rendimiento con volumen real 16–116 ms de mediana; calendario de guardias igual salvo deltas explicados; **shadow-diff de escalamiento 4 de 4 clientes sin diferencias**. El dueño entró con su contraseña del legacy en la 2.0 restaurada. Pendientes: la revisión del equipo SOC del shadow-diff y la ventana de rollback (día del corte).
- `escalation-shadow-diff`: nueva opción `-aviso-paso-1` para no comparar el aviso por correo a PARA/CC que el ETL pone como paso 1 (así avisaba el legacy antes de llamar); sin ella se comparaba todo desfasado un paso.

## [Rewrite] Modelo entidad-relación legacy ↔ 2.0 y dos huecos del ETL - 2026-10-06

- **Comentario del dueño #18**: `spec/14-modelo-er-legacy-2.0.md` con los dos modelos (Mermaid), la correspondencia colección → tablas con las cantidades del respaldo real, lo que no se migra y por qué, y lo que es nuevo en la 2.0.
- Al cruzar las 39 colecciones del respaldo con el ETL aparecieron **dos huecos**, ya corregidos:
  - **Historial de checklists** (`checks`, 339 con 4.976 servicios): no se migraba. Ahora va completo a `shift_checks` + `shift_check_services`; a los 215 checks viejos sin turno se les deduce por la hora (como el legacy) y la plantilla ya borrada se recrea inactiva con su nombre.
  - **Personas del turno** (`workShiftAssignments`): en el legacy los recordatorios de turno les llegan a las personas asignadas al turno (en producción, 2 en el Turno A, de lunes a viernes); la 2.0 los mandaba a los correos del reporte de cierre, que en producción están vacíos: **después del corte no le habrían llegado a nadie**. Ahora: tabla `work_shift_members` (migración 000024), los recordatorios van a esas personas los días marcados (sin personas, a los correos del turno), se editan en Administración → Turnos y el ETL las trae.
- El informe del ETL ahora **avisa si alguna colección con datos no se lee** ni está declarada como "no se migra", para que esto no vuelva a pasar. Con el respaldo real: ninguna.
- Pruebas: Go completo (incluye el aviso), frontend 220/220; ensayo del ETL completo contra el respaldo del 2026-09-25 sin descartes en esos pasos.

## [Rewrite] Correos de cumpleaños - 2026-10-06

- **Comentario del dueño #21**: el ratón de tres brazos del legacy se reemplaza por la ilustración del dueño (hámsters kawaii radiactivos con gorro de fiesta, `docs/cumple.jpg`), reducida a 760 px / 65 KB para correo y embebida en el binario.
- La 2.0 no enviaba felicitaciones: se porta `birthdayEmailScheduler` del legacy. Una vez al día, desde la hora configurada (hora de Chile), a cada usuario activo que cumple años según su perfil, con el correo del área en copia; queda en auditoría (`birthday.email.sent`). El correo es `buildBirthdayEmail` del legacy byte a byte (logo de Marca, nombre del sistema, "HAPPY BIRTHDAY" y el nombre), asunto "¡Feliz Cumpleaños <nombre>! 🎂".
- Administración → Usuarios y grupos (donde estaba en el legacy): encender, hora, correo del área en CC y "Enviarme una prueba".
- El admin también puede poner o borrar el **cumpleaños de cada persona** desde su panel en Usuarios y grupos (como el formulario de usuarios del legacy); antes solo lo ponía cada uno en su perfil. No acepta fechas futuras.
- Migración 000023 (`app_config.birthday_emails_*`). **ETL**: trae del legacy si estaba encendido, la hora y el CC.
- Pruebas: 2 casos de referencia del legacy, frontend 220/220, Go completo. Armado con la base de desarrollo sin enviar; encendido queda apagado en desarrollo (el SMTP es el de producción).

## [Rewrite] Logo de Marca a su tamaño en la barra - 2026-10-06

- Pedido del dueño: el logo de Marca salía diminuto (se encajaba en un cuadrado de 26 px y el de Orion es 3,2 veces más ancho que alto). Ahora va como en el legacy (`.sidebar-logo` de main-layout): solo el logo, con su proporción, hasta 52 px de alto y el ancho de la barra; en la barra angosta (móvil) va el ícono de la pestaña. Sin logo, sigue la inicial con el nombre.
- El escudo del "Reporte de Detección" es ese mismo logo de Marca (con el contorno blanco del legacy): cambiarlo o quitarlo en Administración → Marca cambia también los correos.

## [Rewrite] Solo la Ticketera, sin SOC ni NOC - 2026-10-05

- Pedido del dueño: Administración → Módulos ya no exige SOC o NOC; basta con uno de los tres (SOC, NOC o Ticketera). El servidor tampoco deja apagar la Ticketera si SOC y NOC están apagados; al guardar, lo que se enciende va primero.
- Con solo la Ticketera quedan **Ticketera, Directorio, Reportes y Administración** (decisión del dueño). Bitácora, Turnos y Checklist y Escalamiento desaparecen (menú, atajos y rutas directas, que llevan a la Ticketera), igual que en Administración Turnos, Checklist, Escalamiento y Reportes de turno; la app abre en la Ticketera. Si se apaga SOC/NOC con una de esas pantallas abierta, vuelve a la Ticketera.
- Probado en la app: solo Ticketera guarda (`200`), apagarla con los otros dos apagados da `400`, los tickets responden; con la instalación en solo Ticketera, `/`, `/entries`, `/shifts`, `/escalation` y Alt+1 llevan a `/tickets` y el menú muestra Ticketera · Directorio · Reportes · Administración. Frontend 217/217.

## [Rewrite] Correos con formato legacy: dotación, prueba SMTP y cambio de contraseña - 2026-10-05

- **Dotación en formato lista** ("Turnos de Escalamiento SOC", `buildEscalationScheduleEmail` del legacy, byte a byte contra su código): las guardias de la semana operativa (lunes 09:00 al lunes 08:59), primero Guardia N1, N2 y Especialista TI, más las condiciones de la matriz que pida la notificación (teletrabajo, charla, vacaciones, trámite médico, licencia); quien está de vacaciones o con licencia sale de las guardias, como en el legacy. Antes este formato no se enviaba.
- **Arreglo — calendario vacío**: el filtro de la notificación traía los códigos del legacy (`TELEWORK, OL…`) y la 2.0 lo usaba como filtro de cargo, así que "Activos Fuera de la oficina" (la notificación activa) habría salido sin nadie. Ahora el calendario incluye a todos, como el legacy, y los códigos sirven para el formato lista.
- Los dos formatos llevan el **logo de la marca en línea** (antes salía solo el nombre).
- Administración → Turnos → notificaciones: se elige el **formato** (Calendario / Lista de turnos) y, en lista, las **condiciones a notificar** (las del legacy). Sale el campo "Solo estos cargos".
- **Prueba SMTP** y **cambio de contraseña obligatorio**: ahora con las plantillas del legacy (HTML y texto, asunto con el nombre de la marca).
- **Alerta de checklist en rojo** ("Alerta checklist con items NOK", `buildNokChecklistEmailHtml` del legacy, byte a byte): cada servicio en rojo con su observación, analista, turno, tipo y cargos avisados; asunto "[Marca] Alerta NOK checklist <turno> (<tipo>)". Queda en auditoría (`shiftcheck.nok.alert.sent` / `.fail`).
- **Arreglo — la alerta no le llegaba a nadie**: en el legacy avisa por **cargo** (en producción: encendida para "N2"); la 2.0 tomaba "N2" como rol de la app. Ahora la plantilla elige uno o varios cargos (Administración → Checklist, con cuántas personas tiene cada uno; N2 por defecto) y el ETL copia la alerta del legacy a cada plantilla. Migración 000022 (`alert_nok_cargos`).
- Reportes: la vista previa se ensancha o angosta **arrastrando el divisor** (o con las flechas; doble clic la deja como estaba; recuerda el ancho). Se quitan los textos que hablaban de la app en vez de ayudar ("Así lo ve el cliente (formato legacy)" y similares en Reportes, Marca y Turnos).
- Pruebas: Go completo (incluye 2 casos de referencia del legacy para la lista), frontend 215/215. Con la base de desarrollo, armados sin enviar: los dos formatos de las dos notificaciones reales, con logo.

## [Rewrite] Reportes y Avisos por cliente - 2026-10-05

- **Comentario del dueño #10** (canvas v18–v20 aprobado; `/main/reports` del legacy): nuevo menú **Reportes** (Alt+8) para que los analistas armen y envíen el **informe de incidente** ("Reporte de Detección") y el **boletín de seguridad** en el formato del área, el mismo del legacy (el HTML lo arma el servidor). Mismos campos, con el **tipo de operación** que rellena "Información adicional" con su texto, evidencias con **Ctrl+V** o arrastrando (hasta 10), y el **aviso del cliente** antes de enviar con "Leí el aviso y revisé los destinatarios" (queda en auditoría).
- Nuevo respecto del legacy: **vista previa en vivo** (lo que ve el cliente), **borrador automático**, Para/CC **propuestos desde el escalamiento** del cliente o **desde el Directorio**, asunto y **saludo propuestos** (según la hora y el primer destinatario; el bloque del reporte no cambia), **Defang IoCs** (hxxp y `[.]`), **Copiar HTML / Markdown** (también pasa por el aviso del cliente), e **Historial** con el correo tal como salió, "Usar como base" y "Reenviar". Los boletines salen un correo por dominio con el CC compartido; un dominio ajeno a los del SOC bloquea el envío.
- **Administración → Avisos por cliente**: lista con interruptor, editor con cuándo se muestra (siempre, fuera de horario, entre horas, desde/hasta una hora, fines de semana, días hábiles; días, feriados, vigencia), mensaje en Markdown, al enviar y/o copiar, y si pide "Leí el aviso". Abajo, los **tipos de operación** del informe. La sección de Administración de reportes de turno pasa a llamarse "Reportes de turno".
- Reportes es del **núcleo** (decisión del dueño): sirve con SOC, con NOC o con ambos — un incidente de seguridad o la caída de un enlace se le avisan igual al cliente. Con solo NOC el reporte va sin el campo Servicio (los servicios son de SOC).
- Migraciones 000020 (`report_history`, `client_alert_rules`, `client_alert_acks`) y 000021 (`report_operation_types`). **ETL**: trae los avisos del legacy (`special_alert` de los clientes), el historial de envíos (los últimos 500, estado "Legacy") y ahora también `catalogOperationTypes` ("Ofensas", "Caza de Amenazas", con su texto).
- De paso: Bitácora y Tickets ya no dejan el autoguardado y la conexión en vivo abiertos si el operador se va de la pantalla antes de que termine de cargar (error NG0911).
- Pruebas: frontend 215/215 (Reportes, Avisos, menú con SOC apagado), Go completo. En la app con datos reales, sin enviar correos (el SMTP de desarrollo es el de producción; el envío final se interceptó en el navegador): Alt+8, propuesta de destinatarios del escalamiento, tipo de operación, Ctrl+V, Defang, vista previa con el logo, aviso de prueba con "Leí el aviso" y acuse registrado, dominio ajeno rechazado (`400`), Administración → Avisos por cliente; claro/oscuro, inglés y móvil sin scroll horizontal. Aviso de prueba borrado y SOC vuelto a apagar como estaba.

## [Rewrite] Administración → Marca - 2026-10-05

- **Comentario del dueño #8** (canvas v19/v20 aprobado): nombre visible, logo (arrastrar o elegir; png/svg/webp), favicon (por defecto sale del logo; o uno propio, o una URL https como el legacy), fuente del título (la de la app o una subida woff2/woff/ttf/otf, como customFonts del legacy), paleta del "Reporte de Detección" (las 6 del legacy), color del encabezado del boletín y tema del login por defecto. Vista previa de la barra, la pestaña y los encabezados de los correos.
- Se aplica en todas partes y **al instante en todas las pestañas** (SSE `config.branding.updated`): barra lateral (logo y nombre con la fuente del título), pestaña del navegador y favicon, login (nombre y tema por defecto; la preferencia del navegador manda), seguimiento público del ticket y **todos los correos** (reporte de turno, recordatorio, recuperación de contraseña, aviso de dotación), que antes decían "Bitácora Ops" fijo.
- Migración 000019 `app_branding` (archivos en Postgres, como las imágenes de la bitácora). Lectura pública (`GET /api/branding` y sus archivos), cambios solo admin y auditados.
- **ETL**: trae del legacy el nombre ("Bitácora Demo"), el logo (de `uploads/logos` del respaldo), el favicon externo, la paleta (`cdc-verde`) y el tema del login (`surrealism`). La fuente del título del legacy ("Monarchia Momentum") venía dentro del frontend, no en el respaldo: el reporte del ETL avisa que se sube en Marca.
- Pruebas: 3 nuevas del servicio (frontend 202/202), Go completo; en la app con los valores del legacy: pestaña, barra y login dicen "Bitácora Demo", logo de Orion, tema Surrealism, y la fuente Monarchia Momentum subida se ve en la barra. En desarrollo la marca quedó con esos valores.

## [Rewrite] Eliminar un ticket conserva la entrada de la bitácora - 2026-10-05

- **Comentario del dueño #20**: al eliminar un ticket se borra entero (comentarios, tareas, imágenes), pero la entrada de la bitácora que lo enlazaba se queda en el histórico. Antes quedaba sin enlace y sin rastro; ahora, en la misma transacción del borrado, recibe un comentario de sistema: "Ticket N eliminado por usuario el fecha hora: «título»". La auditoría (`ticket.deleted`) guarda también el título. El texto de confirmación lo explica.
- Probado contra la app real: ticket de prueba enlazado a una entrada, eliminado con `204`; la entrada queda con la nota (datos de prueba borrados y la Ticketera vuelta a apagar).

## [Rewrite] Escalamiento rediseñado: flujo de llamados, pools e incidentes - 2026-10-05

- **Comentarios del dueño #17 y #11** (canvas v23–v26, aprobado: "lo demás está excelente"). La pantalla era demasiado grande con políticas de muchos niveles. Ahora: **servicio y cliente destacados** (nombre grande, código, "a través de" el mandante); **barra de incidentes**; arriba el **flujo de llamados** del legacy (escalation-flow-preview) con tarjetas por nivel y **flechas en movimiento** (en curso resaltado, sin respuesta atenuado, pendientes en gris) y el **Recordatorio** del cliente; abajo **solo los contactos del nivel elegido** en filas compactas (nombre, teléfono, correo, Contestó / No contesta / … / Escalar en una línea). Tocar otro nivel lo muestra como vista previa con "Saltar a este nivel". Sale "Aviso por correo".
- **El flujo avanza solo**: "No contesta" (u Ocupado / Inalcanzable) pasa al nivel siguiente, como en la 2.0 (`escalation.Next`), y ahí ya se marca el resultado. El resultado de una persona ya no se arrastra a otro nivel donde también aparece.
- **Pools** (decisión del dueño): grupo con nombre de personas de una empresa o área — TI-Nexo, Redes-Nexo, Ciber-Nexo; una empresa puede tener varios — que se agrega a un nivel como un solo integrante y se llama en orden: si uno no contesta, el siguiente del pool; agotado, el nivel siguiente (motor y pantalla). Se configuran en Administración → Escalamiento → Pools de contactos (personas del Directorio, orden con flechas) y se agregan a un nivel desde Equipos. Migración 000018: `escalation_pools`, `escalation_pool_members`, `team_members.pool_id`.
- **Incidentes** (pedido del dueño: "a ALFA le llega un virus a las 3 pm no es lo mismo que un phishing a las 4:30"): cada escalamiento pertenece a un incidente con título, enlazado a un **ticket GLPI** (número) o a un **ticket interno**; cada uno tiene su propio avance e **historial forense con comentarios**; se cierra y reabre. Antes el "incidente" era solo una hora guardada en el navegador. Tablas `escalation_incidents`, `escalation_incident_notes` y `escalation_action_logs.incident_id`.
- **Recordatorio** por política (`escalation_policies.reminder`), editable en Administración → Escalamiento.
- **ETL**: la leyenda del legacy (`catalogLogSources.escalationLegend`: "Llamar 3 veces y 1 minutos por cada llamada" en ALFA, GLOBEX y SIGMA) pasa al Recordatorio, y los pasos tipo pool ("POOL de Nexo", "Pool Orion", "Pool llamados", "Aviso a N2") pasan a pools con nombre.
- Pruebas: Go completo (incluida la del motor con pools), frontend 199/199; en el navegador con ALFA · QRADAR: el pool de Nexo como un solo integrante, incidente con GLPI, "No contesta" avanza al nivel 2, comentario en el historial; Administración muestra el pool con sus personas en orden y el Recordatorio. En desarrollo el nivel "POOL de Nexo" de ALFA quedó convertido en el pool "TI-Nexo" y hay un incidente de prueba cerrado (los intentos son inmutables por diseño).

## [Rewrite] Eliminar organización con popup - 2026-10-05

- **Pedido del dueño** (canvas v21–v22 aprobado con ajustes): al eliminar una organización con datos ya no sale el error "no se puede eliminar: tiene 1 servicios, 1 equipos…". Se abre un popup con lo asociado y se resuelve ahí mismo: cada servicio, equipo o activo se **mueve** a otra organización, se **renombra** o se **elimina** si no tiene historial (entradas, tickets, mantenciones, rotaciones; si lo tiene, el botón queda apagado y lo explica). "**Todo de una**" mueve lo pendiente a la organización elegida y elimina. Cada decisión se puede deshacer; nada se guarda hasta "Eliminar", y todo va en una sola transacción.
- **Tickets** (decisión del dueño): se pueden mover si se quiere, uno por uno; si no, quedan en el histórico con el nombre de la organización. **Contactos**: no dependen de la organización (puede haber contactos de empresas con las que no se trabaja), se quedan en el Directorio con su empresa.
- Por eso eliminar **archiva** la organización (migración 000017 `archived_at`): sale de listas y selectores (y de la vista `clients`), libera su código, y tickets y contactos siguen mostrando su nombre. Sus grupos y asignaciones RACI se eliminan; quien la tenía como mandante queda sin mandante. Nuevo `GET /api/organizations/{id}/dependents`; `DELETE /api/organizations/{id}` acepta el plan del popup.
- Pruebas: 3 nuevas del popup (frontend 195/195), Go completo; contra la app real: un servicio con historial no se borra, si queda algo pendiente no se aplica nada a medias, y con el plan completo la organización sale de la lista, servicio y equipo pasan al destino y el contacto conserva su empresa (datos de prueba borrados).

## [Rewrite] Mi turno: barra de inicio y cierre más clara - 2026-10-05

- Pedido del dueño ("que se entienda que ahí se inicia y se cierra el turno"), opción elegida "Verbos + texto guía": la barra dice "Registra aquí el inicio y el cierre de tu turno" y los botones dicen lo que hacen (**Iniciar turno** / **Cerrar turno**, con "pendiente"). Hecho, pasan a lo que ocurrió y a qué hora con un check: "Turno iniciado · 08:05", "Cierre escrito · 19:58", "Turno cerrado · 20:10".

## [Rewrite] Correos con el formato del legacy: reporte de turno - 2026-10-05

- **Pedido del dueño**: los correos usan los formatos del legacy, que son el estándar del área. Nuevo paquete `internal/mailtpl`: las plantillas MJML del legacy compiladas con el mismo MJML y portadas a Go. Las pruebas comparan **byte a byte** contra HTML generado con el código real del legacy (`testdata/`): Reporte de Detección (incidente, 6 paletas), Boletín de Seguridad y **Reporte de Turno**.
- **Reporte de Turno**: el correo de cierre que mandaba la 2.0 (diseño propio con KPIs) se reemplazó por el del legacy (`utils/shift-report.js`): resumen OK / NO OK / entradas, entradas por tipo, checklist de entrada contra salida (REPARADO, causa relacionada por jerarquía o palabras clave) o en dos columnas si las plantillas difieren, y la bitácora del periodo. Los datos se juntan como en `loadShiftReportData`: checklist de cierre, el inicio más reciente del mismo turno y las entradas entre ambos (sin las de tipo checklist, que el legacy no tenía).
- **Configuración por turno** (migración 000015, como `WorkShift.emailReportConfig`): incluir checklist, incluir entradas y asunto con `[fecha]`, `[turno]` y `[hora]` (por defecto `Reporte SOC [fecha] [turno]`), con el nombre de la app adelante (`[Bitácora Ops] …`). Se editan en Administración → Turnos y el ETL los trae del legacy. El nombre de la app es fijo hasta que exista Administración → Marca.
- Pruebas: Go completo, frontend 192/192; correo armado con datos de desarrollo dentro de una transacción descartada y revisado en el navegador.
- **Recuperación de contraseña y recordatorio de turno**: plantillas del legacy (`buildPasswordRecoveryEmail`, `buildReminderHtml`) con sus asuntos (`Recuperación de Contraseña - Título`, `[Título] etiqueta`), comparadas byte a byte. Como el legacy, van con versión HTML y de texto (nuevo `Sender.SendAlternative`, multipart/alternative en quoted-printable porque el HTML tiene líneas de más de 998 columnas). Diferencia a propósito: en recuperación se escapan el nombre y el enlace.
- **Aviso de dotación** (migración 000016): el correo es el calendario "Personal Fuera de la Oficina" del legacy (grilla Lun–Vie con emojis, leyenda y nota de control), comparado byte a byte. El aviso elige la **semana que informa** (en curso o siguiente; mensual = desde el día 1) y el asunto es `[Título] nombre - Periodo Semanal: dd-mm-aaaa - dd-mm-aaaa`. El aviso real de producción ("Activos Fuera de la oficina", domingo 20:00, semana siguiente) queda igual; el ETL trae semana y formato. El formato **lista** (guardias N2/TI/N1) depende del rediseño de escalamiento (#17): esos avisos no se envían hasta entonces (el único en producción está apagado) y la pantalla lo indica.

## [Rewrite] Guía de formato e imágenes en tickets - 2026-10-03

- **Guía de formato (#9)** (canvas v17 aprobado, "Bitácora: ayuda de formato"): botón **Formato** en la redacción de la Bitácora, en los comentarios de tickets y en el popup de turno. Cada fila muestra lo que escribes y cómo se ve (renderizado con el mismo Markdown de la app); tocarla la lleva a "Pruébalo" y "Agregar a mi texto" la suma al final de lo escrito.
- **Imágenes en tickets (#14)** (canvas v17, "Ticketera: imágenes en comentarios"): cada comentario admite hasta 10 imágenes (png/jpg/webp, 5 MB c/u): arrastrar, pegar una captura con Ctrl+V o elegir. Se suben antes de publicar (`POST /api/tickets/{id}/images`, migración 000014 `ticket_images`, en Postgres como las de la bitácora) y el comentario las reclama con `imageIds`; las que nunca llegaron a un comentario se borran al día. Miniaturas en la actividad, pestaña **Imágenes** con todas y visor con anterior/siguiente, descarga y Esc. Las de comentarios **visibles al cliente** se ven en el seguimiento público (`GET /api/public/tickets/{token}/images/{id}?pin=`; solo los PIN incorrectos consumen intentos); las internas responden 404.
- **Arreglo**: la imagen de una entrada de la Bitácora no se veía en su detalle (`<img src="/api/attachments/…">` no lleva el token y respondía 401). Las imágenes protegidas se piden ahora por HttpClient (directiva `appAuthSrc`, con caché).
- Pruebas: frontend 192/192, backend completo; en el navegador, 2 imágenes subidas y comentadas, miniaturas y galería con el token, visor, el cliente las ve con PIN y una interna da 404 (ticket de prueba eliminado, Ticketera vuelta a apagar).

## [Rewrite] Popup de Inicio y Cierre de turno - 2026-10-03

- **Comentarios del dueño #6 y #6.1** (diseño aprobado en el canvas v16, artboard "Turnos: popup de Inicio y Cierre de turno"): Mi turno tiene arriba los botones **Inicio de turno** y **Cierre de turno**, con su estado (pendiente / hecho / cerrado), que abren un popup. Reutiliza el diálogo del legacy (`shift-report-template.util.ts` portado a `core/shifts/shift-report.ts` con sus reglas: una cifra 0-999, tickets con `// ticket, cliente, (severidad,) descripción` o pegados tal cual del CDC, la línea suelta bajo un ticket como su comentario `└`, texto libre) y muestra la vista previa de la entrada `#iniciodeturno` / `#cierredeturno`.
- **Inicio**: trae lo que dejó el turno anterior (pendientes para marcar, que quedan en la entrada como `- [x]` / `- [ ]`, servicios en rojo, mantenciones y "Confirmar relevo").
- **Cierre**: cifras calculadas por la app antes de cerrar (`GET /api/shift-checks/stats`, que además dice si ya se escribió el inicio o el cierre de ese turno), pendientes para el próximo turno y envío por correo. **El texto de cierre ya no queda bloqueado**: se guarda en la bitácora en cualquier momento; solo "Cerrar turno" (registro del cierre y reporte) sigue pidiendo el checklist de cierre, con un botón "Completar ahora" que lleva a él. El formulario de cierre al final de la página se reemplazó por el popup. "Seguir después" deja un borrador en el navegador.
- **Bundle inicial 498 → 435 kB**: los textos en inglés pasaron a `messages-en.ts` y se descargan solo al elegir EN (deuda conocida de spec/12 §6).
- Los diálogos oscurecen la pantalla de atrás (faltaba el color del fondo de CDK). Pruebas: 188/188 en el frontend; en el navegador, inicio guardado (el botón pasa a "hecho") y cierre sin checklist (texto guardado, "Cerrar turno" deshabilitado); las entradas de prueba se borraron.

## [Rewrite] Comentarios del dueño: tickets, mantenciones, organizaciones y permisos migrados - 2026-10-02

- **Cancelar ticket (#15)**: ya no es un estado de cierre. Un ticket mal creado lo **elimina un admin** (`DELETE /api/tickets/{id}`, auditado como `ticket.deleted`): se borra entero con comentarios y tareas; las entradas que lo enlazaban quedan sin enlace. `PATCH` a `cancelled` responde 400 y el botón "Cancelar ticket" desapareció.
- **Equipo resolutor (#13)**: opcional al crear (diálogo, desde Bitácora y al convertir una entrada); el selector ya no ofrece equipos de escalamiento/RACI ("ALFA · 2° llamado") y se puede elegir o cambiar después en el detalle. **Varios resolutores** (migración 000012 `ticket_resolvers`): quien toma el ticket queda como resolutor y se pueden sumar o quitar más (`/api/tickets/{id}/resolvers`, `GET /api/tickets/assignees`). El ámbito del ticket solo ofrece los módulos encendidos.
- **Mantenciones (#16)**: el analista también programa y cierra ventanas de mantenimiento (antes solo admin); la tarjeta pasó a un componente compartido que aparece en Administración → Escalamiento y en Escalamiento (botón "Mantenciones", con el servicio abierto ya elegido).
- **Organizaciones (#12)**: editar nombre, código, tipo y mandante en la misma fila, y eliminar con confirmación; si tiene servicios, contactos, tickets, equipos o activos no se borra y se explica qué tiene. **Tipos configurables** (migración 000013 `organization_types`; el enum fijo desaparece): de fábrica Cliente, **Mandante** (empresa que te contrata para atender a sus clientes), Interna y, con NOC, Contratista y Carrier; el admin crea, renombra y borra los suyos y marca si "cuenta como cliente" (elegible en tickets y escalamiento, `GET /api/organizations?clients=true`); los de sistema se renombran pero no se borran y para borrar uno en uso se elige a qué tipo pasan sus organizaciones. **"A través de"** (`via_organization_id`): GLOBEX se atiende a través de Nexo y el selector de cliente del ticket lo muestra "GLOBEX (vía Nexo)". Probado en el navegador con ese caso.
- **Permisos de los usuarios migrados (hallazgo)**: en la 2.0 un analista solo ve SOC si un grupo de permisos lo incluye, y el ETL no creaba ninguno: los analistas migrados no veían servicios ni escalamiento (parte de #11). Ahora el ETL crea un grupo SOC por cargo del legacy con los permisos de directorio que daba ese cargo (cualquier cargo crea/edita; N2, N3, jefe/gerente de área y arquitecto SIEM también eliminan) y asigna a cada analista. Respaldo convertido regenerado.
- Prueba de punta a punta contra la app real: 13/13 (ticket sin equipo, tomar, resolutores, analista no puede eliminar, admin sí, mantención por analista).

## [Rewrite] Comentarios del dueño: sesión, login, módulos, escalamiento y ETL - 2026-10-02

- **Seguridad (#2)**: con un token inválido o vencido guardado se veía la app completa (vacía). Ahora la guarda confirma la sesión con el servidor (`GET /api/users/me`) antes de mostrar el shell, y cualquier `401` de sesión (`missing-token`, `invalid-token`, `revoked-token`) borra el token y vuelve al login; una contraseña mal escrita (`invalid-credentials`) no cierra la sesión.
- **Login (#1)**: se entra con nombre de usuario **o correo** (sin distinguir mayúsculas en el correo; si un texto coincide con el usuario de uno y el correo de otro, gana el usuario). Los 6 temas tienen botón para ver la contraseña (faltaba en Windows 3.11 y Unix 89).
- **Módulos (#3, #4, #19)**: Administración → Módulos reúne SOC, NOC y **Ticketera** (sale de Funcionalidades). Encender o apagar un módulo llega **en vivo** a todas las pestañas (el evento `config.modules.updated` ya existía y nadie lo escuchaba); si apagan el módulo de la pantalla abierta, se vuelve a Bitácora. Sin NOC, Equipos no ofrece los tipos "Cuadrilla de contrata" y "NOC interno" (Equipos queda: la escalación SOC también usa equipos).
- **Escalamiento (#11, parte de #17)**: los servicios se muestran como "Cliente · Servicio" (había 4 "CiberVigilancia" iguales) y el código ya no aparece; con solo SOC los textos hablan de cliente y servicio, no de activos, zonas ni cuadrillas; los contactos que solo tienen correo ya no muestran botones de resultado de llamada.
- **ETL**: las entradas con cliente quedan en SOC con el servicio de ese cliente (960 de 966; las 6 de INDAP conservan la etiqueta `cliente:` porque ese cliente no viene en la exportación) en vez de "General" con una etiqueta; los códigos de servicio quedan legibles (`globex_qradar` en vez de `qradar_696993296a90fd3291f4b656`). Respaldo 2.0 regenerado en `respaldos/`.

## [Rewrite] Respaldos: frase opcional, se pide una sola vez, arrastrar y soltar - 2026-09-30

- **Frase opcional** (pedido del dueño): sin frase, el respaldo igual queda cifrado, con una llave propia de la instalación derivada de la llave de la app (cabecera `BITACORA-BKP-K1`), y solo se restaura en esa instalación. Con frase (mín. 8) sigue el formato `BITACORA-BKP-1`, que se abre en cualquier instalación. Aplica a manuales, automáticos (ya no exigen frase para activarse) y deltas.
- **La frase se pide una sola vez**: al subir una copia con frase, se valida y se guarda re-cifrada con la llave de la instalación; restaurarla o validarla después no la vuelve a pedir. El historial marca por fila si la copia pide frase (`needsPassphrase`) y los paneles solo muestran el campo cuando hace falta; si falta, el backend responde `passphrase-required`.
- **Arrastrar y soltar** el `.enc` sobre la zona de subida, además de elegirlo con el explorador.
- `legacy-etl -output-dir` ya no necesita `ETL_OUTPUT_PASSPHRASE` (opcional).
- **Unir sin "peros"**: una copia de otra instalación se une aunque choque con los datos actuales. Si una fila choca por otra clave única (mismo nombre de usuario, mismo código de organización…), se usa la existente y todo lo que la referencia en la copia se reapunta a ella; una referencia sin destino queda en NULL si se puede, o esa fila se salta (`skipped` en el resultado). Probado uniendo la copia de producción (23.633 registros) sobre un clon de la base de desarrollo: entra completa, el `admin` de producción se une al local y repetirlo no duplica nada.

## [Rewrite] ETL: ensayo con producción y salida en formato 2.0 - 2026-09-30

- `legacy-etl -output-dir` deja un **respaldo en formato 2.0** (el mismo de Administración → Respaldos, sin tocar ese código) para subirlo y restaurarlo en la 2.0: herramienta de implementación, de un solo uso.
- Migran también los **flujos de llamadas** por cliente (paso 1 aviso por correo a PARA/CC, luego las llamadas en su orden) y las **mantenciones programadas** con fecha (como ventanas de mantenimiento).
- **Ensayo con el respaldo automático de producción del 25-09**: 17 s; 12 usuarios, 966 entradas, 73 contactos, escalación con flujos de 4 clientes, RACI, guardias y dotación, auditoría completa; todo verificado. Restauración probada en una 2.0 nueva: 23.633 registros, conteos idénticos.
- `.gitignore` excluye respaldos del legacy y reportes del ETL (traen datos personales y llaves).

## [Rewrite] ETL del legacy, iteración 2 y respaldos ZIP - 2026-09-30

- **Respaldo tal como sale del legacy**: el ETL lee el ZIP directamente (`-backup`), automático o manual. Si `data.json` viene con contraseña (solo los manuales, cuando quien respalda la pone) la toma de `LEGACY_BACKUP_PASSPHRASE`; las llaves de los datos personales salen del keyring que trae el propio ZIP (el `.env` del legacy queda opcional). Probado con vectores generados por el código Node del legacy (contraseña correcta, equivocada, ZIP cortado).
- **Iteración 2**: equipos y políticas de escalación por servicio desde los contactos PARA/CC (modo "avisar a todos"), equipos de avisos preventivos, RACI (personas como contactos con su equipo y asignaciones R/A/C/I), guardias semanales (equipos de guardia con ciclo y semanas) y dotación diaria desde las asignaciones del legacy, y los complementos estáticos republicados con los archivos del ZIP. Las reglas de alerta recurrentes y el historial de reportes HTML no tienen equivalente en 2.0 y el reporte los lista.
- **Verificación**: ensayo con el ZIP del 15-09 usando solo sus llaves; la app 2.0 contra esa base resuelve la escalación de un servicio migrado con sus PARA y CC y correos legibles, lista 47 asignaciones RACI, el ciclo de guardia y los 2 complementos, que abren en el origen aislado.
- **Hallazgo**: el respaldo automático del legacy del 23-09 está cortado (sin el índice final del ZIP; no se puede restaurar); el ETL lo rechaza con un motivo claro.

## [Rewrite] ETL del legacy, iteración 1 - 2026-09-30

- **Contexto** (dueño): el legacy sigue en producción y el corte será cuando la 2.0 esté lista, sin fecha. El ETL se corre muchas veces sobre exportaciones frescas, nunca contra producción. Diseño y mapeo en `spec/13-etl.md`.
- **Herramienta**: `backend-go/cmd/legacy-etl` + `internal/legacyetl` + `scripts/etl-reset.sh`. Lee la exportación JSON completa del legacy, descifra sus datos personales (AES-256-GCM del legacy, llaves del `.env` y el keyring) y los vuelve a cifrar con la llave 2.0 usando las mismas funciones de la app (canales de contacto, índices ciegos). Carga en una base aparte `bitacora_etl`, vacía y migrada, en una sola transacción; IDs estables por documento; reporte por colección sin datos personales; verificación automática antes de confirmar.
- **Iteración 1**: usuarios (bcrypt tal cual), organizaciones, servicios, contactos del directorio y de escalación, personal externo, turnos, plantillas de checklist con sus ítems y su asignación a turnos, entradas, notas, SMTP, recordatorios, avisos de dotación, configuración y 15.314 eventos de auditoría.
- **Verificación**: ensayo real con la exportación del 23-09 cargado y verificado (75 canales descifrables, índices de búsqueda correctos); la app 2.0 levantada contra esa base responde 200 en 12 rutas y la búsqueda por correo encuentra los contactos. Tests de descifrado con un vector generado por Node, IDs, ObjectId en buffer, metadatos y nombres.
- **Hallazgo**: la exportación usada parece de pruebas o incompleta (servicios y guardias apuntan a clientes y usuarios que no vienen); hace falta una exportación de producción para los ensayos reales.

## [Rewrite] Fase 13b: complementos - 2026-09-30

- **Complementos** (spec/11) según el diseño aprobado del canvas v15. Un solo ítem "Complementos" (Alt+7) con una pestaña por complemento; aparece solo con la funcionalidad encendida y si el usuario ve alguno. Los estáticos se sirven desde un **origen aislado** (segundo puerto, `COMPLEMENTS_PUBLIC_URL`, en local `127.0.0.1:8082`): no pueden leer la sesión ni llamar a la API como el usuario. Los servicios se abren en su propia dirección.
- **Administración → Complementos**: lista con estado y quién los ve; ficha con estado (activo, mantenimiento, apagado), prueba de salud, archivos publicados, sitios externos autorizados, permisos en lenguaje claro, token de aplicación (se muestra una vez), visibilidad por rol y grupo, y eliminar escribiendo el identificador (las entradas que creó se conservan, marcadas). Alta por "Subir ZIP → Revisar → Vista previa → Publicado" o "Registrar servicio".
- **Backend**: análisis del ZIP en memoria (límites, rutas `..`, enlaces simbólicos, código de servidor, stack, sitios externos, WebAssembly/workers), archivos en Postgres con ETag, enlace de un solo uso canjeado por cookie acotada al complemento, CSP por complemento, `browser-state` y **Complement Runtime API** con las rutas y el formato del legacy (`/api/internal/v1/context`, `log-entry`, `query-general`, `storage`, `log`), token de aplicación con la librería JWT del núcleo (1 año, se revoca regenerándolo), circuit breaker de servicios (sondeo cada 30 s), hook de limpieza al eliminar. Todo auditado.
- **Corregido respecto de la spec al probarlo**: la CSP necesitaba `'unsafe-eval'` (DOOM no corre sin él); los sitios autorizados valen también para estilos, fuentes e imágenes; el enlace incluye `index.html` (un ejemplo del legacy saca su slug de la dirección); `visible_roles` es `TEXT[]` (pgx no codifica arreglos de enum). Detalle en spec/11 §11.
- **Verificación**: tests Go (análisis con los ZIP reales del legacy, firma, CSP, breaker, token de complemento que no pasa como sesión); 171 tests frontend; prueba por API contra Docker con los ejemplos del legacy sin modificar (**42/42, dos corridas**); navegador real (subir y publicar por la pantalla, vista previa, DOOM **jugando a 58 FPS**, aislamiento comprobado desde dentro del iframe, estado de `internal-db-local`, mantenimiento); `complement-stub` del legacy corriendo sin modificar contra la Runtime API. Pendiente: auditar la desconexión por exceso de mensajes y ensayar restaurar un respaldo con complementos.
- **Desarrollo**: Docker no podía leer carpetas recién creadas en OneDrive ("invalid file request"); recrearlas lo resolvió. Bundle inicial 487 kB (aviso a los 500): los textos ES/EN van en el bundle inicial; queda como deuda cargar el idioma no usado aparte.

## [Rewrite] Recordatorios de turno por correo y base de la Fase 13b - 2026-09-30

- **Decisiones del dueño** (spec/11 y spec/12 §4): complementos en un solo ítem con pestañas, servidos desde un segundo puerto; al eliminar uno sus entradas se conservan marcadas; los recordatorios de turno vuelven antes del corte. Diseño aprobado en el canvas v15 (artboards "Complementos: menú y administración" y "Administración: Turnos → Recordatorios").
- **Migración 000011**: tablas de complementos (`complements`, `complement_files`, `complement_uploads`, `complement_storage`, `entries.owner_complement_id/_name`, funcionalidad `complements`) y de recordatorios (`shift_reminders`, `shift_reminder_sends`). Probada subiendo, bajando y subiendo contra Postgres.
- **Recordatorios** (vuelven del checklist-admin del legacy): Administración → Turnos ahora tiene pestañas (Turnos y rotación · Dotación programada · Recordatorios). Cada recordatorio tiene nombre (va en el asunto) y texto, se envía cada N horas (un envío por bloque del día) o a horas fijas, a los turnos elegidos (ninguno = todos los activos), solo mientras el turno está en curso a su hora local. Van a los destinatarios del turno (los del reporte de cierre) y la pantalla avisa si un turno no tiene. "Probar" lo envía al correo del admin. Rutas `GET/POST /api/shift-reminders`, `PATCH/DELETE /api/shift-reminders/{id}`, `POST …/{id}/test` (admin, auditadas); tarea del planificador cada minuto. El registro de envíos tiene clave única por recordatorio, turno y bloque: con 2 nodos se envía una sola vez. Un fallo de correo queda registrado en el envío y en auditoría.
- **Arreglo global**: el interruptor (`.switch`) no tenía `position: relative`, así que en móvil su casilla invisible se salía de las tablas con scroll y estiraba la página hacia el lado (Turnos tenía 93 px de más).
- **Arreglo de desarrollo**: `RATE_LIMIT_DISABLED=true` en `.env` apaga el límite de intentos de login y de la API, solo si `PUBLIC_BASE_URL` es local (en un servidor real se ignora y lo avisa en el log).
- **Verificación**: tests Go de la regla "¿toca enviar?" (turnos que cruzan medianoche, 24 h, bloques en la zona del turno, tolerancia de horas fijas) y de validación/escape del correo; 160 tests frontend (3 nuevos); prueba real contra Docker: alta, validación, el planificador procesó el recordatorio en el bloque correcto, lo marcó "correo sin configurar" (sin SMTP en local), lo auditó y no lo repitió en la vuelta siguiente. Capturas oscuro/ES, claro/EN y 420 px sin scroll horizontal.

## [Rewrite] Escalamiento y Directorio según el diseño aprobado - 2026-09-30

- **Escalamiento** revisado contra el artboard "Despacho y escalamiento" y la ruta de escalación, y traducido ES/EN: dos columnas; a la izquierda los niveles de la política con una tarjeta por persona (teléfono, rol, guardia) y los resultados de la llamada manual **Contestó / No contesta / Ocupado / Inalcanzable**; a la derecha el aviso por correo y el **historial forense** del incidente. Las llamadas siguen siendo manuales desde el teléfono dedicado; la app solo registra el resultado.
- **Del artboard, nuevo**: **"Escalar (correo)"** en cada persona: registra `escalated_next_tier`, cierra el paso y envía el aviso por correo al **paso siguiente** de la política (antes el aviso siempre iba al primero). `POST /api/escalation/notify` acepta `stepOrder` opcional (sin él, primer paso como siempre; un paso que no existe → `400`); el paso queda en el registro de auditoría. Las ventanas de mantenimiento repetidas (scope y ancestro) se muestran una sola vez.
- **Directorio** re-vestido y traducido ES/EN: barra con búsqueda, Todos/Internos/Externos, organización y Favoritos; tabla densa (★, nombre con cargo y especialidad, teléfono y correo en monoespaciado que se copian con un clic, organización, ámbito y marca "Usuario" en los sincronizados); crear y editar en un **panel lateral** (antes un formulario sobre la tabla); importar CSV en una franja plegable; paginación 50/100/500. Eliminar y "Consolidar duplicados" piden confirmación en la página (antes `confirm()` del navegador). Los permisos no cambian: sin `directory:write` es solo lectura, eliminar requiere `directory:delete` y no aplica a contactos sincronizados.
- **Verificación**: 157 tests frontend (nuevos: escalar al siguiente nivel, confirmación de borrado en el directorio, panel de edición), test Go de `notifyStepIndex`; capturas contra el build con datos simulados (oscuro, claro/EN, panel abierto, 390 px) sin scroll horizontal.

## [Rewrite] Bitácora según el artboard "Shell principal" y últimos envíos de reportes - 2026-09-30

- **Bitácora** revisada contra el artboard y rehecha: filtro rápido de ámbito y tipo arriba (aplican al clic; solo los ámbitos SOC/NOC que aplican al usuario), búsqueda y "Más filtros" (tag y fechas), tabla densa con hora, ámbito, tipo, cliente/activo y la primera línea como resumen (sin marcas Markdown), y el **redactor fijo abajo** como en el diseño: ámbito, motivo con su explicación, cliente/log source (servicios SOC o activos NOC según el ámbito), texto, tags, evidencia, Ctrl+Enter y **Alt+N** para escribir. El detalle y las **notas** (pizarrón y libreta) pasan a un panel lateral; borrar pide confirmación en la página (antes `confirm()` del navegador). ES/EN.
- **Del artboard, nuevo**: "Crear ticket (incidente)" desde la misma entrada (el backend ya lo soportaba; pide equipo y cliente, o toma el cliente del servicio elegido) y **"Defang IoCs"** (URLs → hxxp(s) con `[.]`, IPv4 → `[.]`; no toca "v2.1" ni "archivo.txt"; idempotente). El resto de la entrada se conserva: vincular a un ticket existente, imagen pegada o adjunta, autosave del borrador.
- **Reportes**: lista "Últimos envíos" con los últimos 20 cierres de turno, su estado (enviado, falló, sin actividad, en cola), a quién se envió o el error. Nuevo `GET /api/reports/shift/recent` (admin).
- **Verificación**: 153 tests frontend (nuevos: defang, filtros rápidos, ámbitos por módulo, panel de notas); capturas contra el build con datos simulados (oscuro, claro con detalle, EN con notas, 420 px) sin scroll horizontal. Un test de login falló dos veces por tiempo (máquina cargada) y pasó al repetir sin cambios.

## [Rewrite] Administración completa re-vestida y traducida - 2026-09-30

- **8 secciones más** (Turnos, Escalamiento, Reportes, Organizaciones y servicios, Territorio, Equipos, Módulos, Funcionalidades) re-vestidas con los componentes del artboard "Administración" y traducidas ES/EN, con el mismo criterio que Correo. Nueva hoja global `styles/admin-kit.css` (tarjeta, campos, botones, tabla densa, pie de guardado, lista + detalle) para no repetir el CSS en cada sección. Las 12 secciones de Administración quedan en el diseño aprobado y en los dos idiomas.
- **Turnos**: ahora se pueden **editar** los turnos (antes solo crear): un turno creado sin destinatarios dejaba su reporte de cierre fallando para siempre. Aviso "Sin destinatarios" en la tabla. Nuevo `PATCH /api/work-shifts/{id}` (auditado) y validación de correos también al crear (antes se guardaba cualquier texto). Nombres de los días según el idioma; "Probar" una notificación de dotación ahora confirma a quién se envió.
- **Equipos**: lista + detalle; al agregar un miembro se elige **Para o CC** (el motor lo respeta al armar el correo, pero la pantalla siempre guardaba "Para").
- **Escalamiento**: lista de políticas + pasos de la elegida; borrar una política pide confirmación en la página (antes `confirm()` del navegador); cada modo de paso explica qué hace según el orden de llamada real del motor (guardia actual → principal → líder → respaldo, y por prioridad); usa el acceso a módulos del usuario.
- **Organizaciones**: filtro por tipo e interruptor para activar/desactivar también las **fuentes de log** (el backend lo permitía, la pantalla no).
- **Territorio**: búsqueda en la lista de unidades e interruptor para activar/desactivar; los formularios de nombres de niveles e importación (compartidos con el setup inicial) quedaron re-vestidos y traducidos.
- **Funcionalidades**: nombres traducidos; `zabbix_inbound` y `glpi_sync` se muestran como "Post-corte" y sin interruptor (se podían prender y no hacían nada).
- **Reportes**: el texto decía que el reporte va "a los usuarios activos"; en realidad va a los destinatarios de cada turno y no se envía si el turno no tuvo actividad. Corregido.
- **Verificación**: 147 tests frontend (2 nuevos de secciones + Correo), `go vet`/`gofmt`/tests del backend (nuevo `cleanRecipients`; el test de cobertura de auditoría incluye la ruta nueva); capturas de las 8 secciones en oscuro/ES y claro/EN contra el build con API simulada, sin scroll horizontal ni claves sin traducir. Bundle inicial 447 kB (aviso a los 500).

## [Rewrite] Administración → Correo re-vestida (primera sección de la tanda) - 2026-09-30

- **Pantalla**: re-vestida con los componentes del artboard de Administración (tarjetas, `seg`, `.switch`, pie "Cambios sin guardar / Guardado ✓" con Descartar, como Checklist) y traducida ES/EN. A la izquierda el servidor; a la derecha "Probar envío" y el resultado de la última prueba. Arriba, el estado: Sin configurar / Configurado · sin probar / Funciona · probado hace X / Falló la última prueba.
- **Recuperado del legacy**: proveedores con sus valores (Office 365, Gmail, Google Workspace, AWS SES, Mailgun, Elastic Email, Otro) que rellenan servidor, puerto y TLS, con la pista de cada uno; se reconoce el proveedor por el servidor guardado. **Nombre del remitente** ("Bitácora Ops <noc@empresa.cl>", codificado RFC 2047 con `net/mail`, sin posibilidad de inyectar cabeceras) y **última prueba** (fecha, resultado y el error del servidor tal cual).
- **Arreglos**: la prueba fallida mostraba solo "El envío de prueba falló" aunque el backend mandaba el motivo; ahora se ve el error real (ej. `535 5.7.139 … SmtpClientAuthentication is disabled`). La prueba usa lo guardado, así que con cambios sin guardar el botón se deshabilita y lo explica.
- **Backend**: migración 000010 (`smtp_config.from_name`, `last_test_at/ok/error`), `fromName` en GET/PUT (omitido se conserva, vacío se quita, máx. 100 sin caracteres de control), `test-send` registra el resultado.
- **Verificación**: 145 tests frontend (3 nuevos), tests Go de `fromHeader` (tildes codificadas, salto de línea no llega a la cabecera) y `validSenderName`; capturas oscuro/claro/EN contra el build. La migración no se corrió contra Postgres (Docker apagado).

## [Rewrite] Pantalla de Auditoría y módulos apagados sin menú - 2026-09-30

- **Auditoría** (Administración → Sistema), según el artboard aprobado: búsqueda libre (espera 300 ms tras dejar de escribir), nivel y resultado como desplegables, rango Hoy / 7 días / 30 días / fechas a mano, categorías (Acceso, Bitácora, Tickets, Turnos, Escalamiento, Directorio, Administración, Respaldos, Auditoría) que agrupan los dominios de evento, tabla densa con ícono de advertencia/error y de cambio de IP, detalle lateral (cuándo con zona horaria, quién, motivo, desde dónde e IP anterior, request, datos del evento), paginación 25/50/100 y "Exportar CSV" de exactamente lo filtrado. Toda filtración vuelve a la página 1 y descarta respuestas viejas. ES/EN.
- **Módulos apagados** (pedido del dueño: "si está desactivado, que no aparezca"): nuevo `ModuleAccessService` con la misma regla que `middleware.RequireModule` (encendido en la instalación y, si no es admin, dentro del alcance de su grupo). Administración → Territorio ya no aparece sin NOC (antes mostraba "El módulo NOC está desactivado…"); si era la última sección abierta, se abre Usuarios y grupos. Escalamiento ya no ofrece Activo/Zona a un analista cuyo grupo no incluye NOC (antes le saltaba el 403 "tu grupo no incluye el módulo").
- **Verificación**: 142 tests frontend (11 nuevos: categorías de todo el catálogo real de eventos, rangos, filtros → parámetros, export con filtros, menú sin Territorio), typecheck, stylelint y build; capturas contra el build real con API simulada (oscuro, claro filtrado, EN con rango a mano, 420 px), sin scroll horizontal.

## [Rewrite] Revisión de auditoría (Fase 13, tarea 3) y API de Auditoría con filtros - 2026-09-30

- **Revisión de `audit.Log()`**: de 108 rutas de escritura, 8 no auditaban. Se auditan ahora el borrado de pasos de escalación (`escalation.step.delete`), de cobertura de equipo (`team.coverage.remove`) y de canales de usuario (`user.channel.delete`), la configuración de MFA (`auth.mfa.setup`) y el despacho manual de reportes (`report.shift.dispatch`). Quedan exentos con motivo escrito el autoguardado de borradores y la libreta personal. Nuevo test `cmd/server/audit_coverage_test.go` (analiza `main.go` y el paquete `handler`): una ruta de escritura nueva sin auditoría rompe el CI.
- **Seguridad**: `POST /api/auth/mfa/setup` reemplazaba el secreto TOTP aunque el MFA ya estuviera activo, sin pedir contraseña; quien tuviera la sesión se quedaba con el segundo factor y el dueño de la cuenta perdía el acceso. Ahora responde `409 mfa-already-enabled` (hay que desactivarlo con la contraseña primero) y el intento queda auditado.
- **Cambio de IP en la sesión** (`07` §6.2): se detectaba pero solo se marcaba en el contexto, y se perdía en los GET (la mayoría). Ahora es un evento propio, `auth.session.ip_change` (warn), con la IP anterior.
- **API de Auditoría** (paridad legacy): `GET /api/audit-logs` y `/export` comparten filtros — dominios o eventos (`event=auth,setup`), nivel, resultado, actor, fechas y texto libre (actor, IP, ruta, evento, motivo; sin comodines) — con `pageSize` 1–200 y el total filtrado. Cada fila trae id, método y ruta. Exportar queda auditado (`audit.logs.export`, como el legacy).
- **Diseño**: sección Auditoría en el artboard de Administración del canvas (búsqueda, nivel, resultado, rango de fechas, categorías, tabla densa, detalle lateral, paginación, CSV de lo filtrado). Espera la aprobación del dueño antes de construir la pantalla.
- **Verificación**: `go build`/`vet`/`gofmt` y todos los tests del backend; el test de cobertura se probó en negativo (quitando una exención, falla). Las consultas nuevas no se han corrido contra Postgres (pendiente el E2E).

## [Rewrite] Seguimiento público del ticket y CI sin nada deprecado - 2026-09-30

- **Seguimiento público** (`/p/tickets/:token`, artboard "Ticketera: seguimiento público"): página sin login ni shell para el cliente. Si el ticket tiene PIN, lo pide primero (6 casillas sobre un único campo: se puede pegar y autocompletar; solo acepta dígitos; avisa si no coincide o si se superaron los intentos). Después, el estado en 3 pasos que entiende el cliente (Recibido / En atención / Resuelto) en vez de los 7 estados internos, un recuadro que explica el estado actual, "Actualizado hace…", y los comunicados públicos con el más reciente arriba, firmados "Mesa de Operaciones". Enlace inválido o desactivado → "Este enlace no está disponible". Se refresca sola cada minuto, `noindex`, tema claro/oscuro, ES/EN.
- **Bug**: el JSON público vivía en `GET /p/tickets/{token}`, la misma URL que se entrega al cliente, y el backend lo registraba antes que la SPA: abrir el enlace mostraba JSON crudo. Los datos pasan a `GET /api/public/tickets/{token}` (mismo handler, mismos límites de PIN); `/p/tickets/:token` queda para la página.
- **CI**: acciones en su versión vigente sobre Node 24 (`checkout@v7`, `setup-go@v7`, `setup-node@v7`, `pnpm/action-setup@v6`). El `.npmrc` de la raíz tenía opciones que pnpm 12 ya no reconoce (y npm marcaba como desconocidas): ahora `pmOnFail: error` en `pnpm-workspace.yaml`, y el CI instala exactamente la versión de `packageManager`. Fuera `@types/dompurify` (deprecado), Angular 22.1 → 22.2.
- **Verificación**: 131 tests frontend (6 nuevos), typecheck, stylelint y build; `go build`/`gofmt`/tests del handler; capturas contra el build real con la API simulada (claro, oscuro, PIN, 390 px en EN sin scroll horizontal, enlace inválido). Falta el E2E contra Postgres (Docker no estaba disponible).

## [Rewrite] Administración rehecha según el diseño aprobado (menú, Checklist, Usuarios y grupos) - 2026-09-28

- **Menú**: lista plana con íconos agrupada por tema (Personas, Operación, Catálogos, Sistema), como el legacy, con buscador de ajustes (Ctrl+K, sin tildes, Enter abre la primera coincidencia) y recuerda la última sección. Reemplaza el menú anidado con botón "Compactar". Complementos aparece marcado "13b".
- **Checklist (nuevo, del legacy checklist-admin)**: plantillas con editor de ítems y sub-ítems (agregar, subir/bajar con sus hijos, quitar; hasta 3 niveles; grupos calculados), en qué turno y momento se usa cada una, activa/inactiva, alerta NOK por correo a un rol (con cuántas personas tiene), vista previa como la ve el analista y la espera mínima entre checks (antes 1 h fija en el código; la columna `shift_check_cooldown_hours` existía pero nunca se leía). Una plantilla con historial no se borra: se desactiva; los ítems que se quitan dejan su nombre en el historial.
- **Usuarios y grupos**: tabla con rol, grupos, último acceso (nuevo `users.last_login_at`) y estado; panel con rol, grupos con casillas, MFA, forzar cambio de contraseña a una persona y activar/desactivar. Grupos con las capacidades como casillas de una lista cerrada — antes se escribían a mano y un error de tipeo se guardaba sin otorgar nada; ahora el backend lo rechaza.
- **Backend**: migración 000009 (espera en minutos, `last_login_at`), CRUD de plantillas en una transacción (conserva ids de ítems, reasigna turnos), `PATCH /api/users/:id` valida el rol, acepta `mustChangePassword` e impide que un admin se quite el rol o se desactive a sí mismo; test que obliga a que toda capacidad usada por una ruta esté en la lista cerrada.
- **Bugs de paso**: el test de Dotación tenía la fecha fija y se rompió al pasar la semana; Ticketera y Administración quedaban 32 px cortas abajo; las grillas en pantalla angosta se estiraban al contenido (scroll horizontal).
- **Verificación**: migración 000009 sube/baja/sube; 33/33 API y 25/25 pantalla contra Postgres 18 desechable; 125 tests frontend; `go test`/`vet`/`gofmt` limpios; capturas oscuro, claro + EN y 420 px sin scroll horizontal.

## [Rewrite] Fase 11 — "Mi turno" (relevo + checklist + cierre) según el diseño aprobado - 2026-09-27

- **Pantalla** (artboard "Turnos y Checklist: Mi turno"): la sección abre en **Mi turno**. Arriba el **relevo** en una sola vista: pendientes del cierre anterior como checklist Markdown, balance (entradas, incidentes, tickets resueltos, SLA incumplidos, qué quedó en rojo), mantenimientos de las próximas 4 h y guardia activa, con "Confirmar que revisé el relevo" (queda quién y cuándo; no bloquea). Al centro el **checklist**: turno detectado por la hora (incluido el nocturno que cruza medianoche) y momento por el último check del turno, ambos editables; puntos de avance; semáforo Verde/Rojo por hoja; grupos 🔒 calculados; observación obligatoria en rojo con contador de 1000; sugerencia "¿Misma causa que…? Usar esta obs." (misma regla que `checklist.Correlate`); el botón dice qué falta. En Cierre, el **cierre formal** (observaciones, pendientes en Markdown, correo a los destinatarios del turno) y su balance. A la derecha los últimos checklists y la guía rápida del legacy ("No volver a mostrar"). Nueva pestaña **Historial** (legacy checklist-history): totales, filtro por turno, detalle de rojos por fila, paginación y "Exportar PDF" por impresión del navegador. ES/EN.
- **Backend**: `GET /api/shift-checks` y el relevo devuelven nombres de usuario (`username`, `acknowledgedByName`) en vez de solo UUID.
- **Bugs encontrados**: el componente de Markdown tenía encapsulado emulado y ninguna de sus reglas llegaba al HTML inyectado (`[innerHTML]`) — ahora sin encapsulado, todo bajo `.app-markdown`; las listas de tareas ya no muestran viñeta + casilla. Interruptor sí/no unificado en `.switch` global (estaba duplicado en Respaldos).
- **Verificación**: 35/35 E2E contra Postgres 18 desechable (relevo con datos reales, confirmar, sugerencia reutilizada y correlación guardada, entrada en bitácora, inicio → cierre → cierre formal en `pending` para el despachador, historial, impresión sin barra, EN + tema claro, 420 px sin scroll horizontal), 110 tests frontend, `go test`/`vet`/`gofmt` limpios.

## [Rewrite] Fase 13 — Respaldos al nivel del legacy, con las mejoras del rewrite - 2026-09-27

- **Pantalla** (artboard "Administración: Respaldos"): automáticos (cada N días a una hora, retención, destino local/SMB/NFS, frase guardada cifrada, estado del planificador, "Ejecutar prueba ahora"); historial con validar, descargar, **restaurar** (unir sin duplicar o reemplazar todo con `RESTAURAR`) y eliminar con confirmación en la fila; respaldo manual, subir una copia, delta operativo con descarga inmediata, CSV (bitácora, checklists, tickets, todo en ZIP) y zona de peligro. ES/EN.
- **Purga** (decisión del dueño): solo con `system_features.allow_purge` (migración 000008, apagado por defecto) + frase `PURGAR TODO`; conserva catálogos, reinicia la programación, borra copias locales y recrea el admin del `.env`.
- **Backend**: `internal/backup` con foto `REPEATABLE READ`, restauración en orden de FK (tests del orden y de ciclos), secuencias al día, respaldo de seguridad antes de reemplazar, planificador en el tick de 1 minuto con retención. Migración 000008 (`backup_config`, `backup_runs.trigger_source`).
- **Bugs encontrados al verificar contra Postgres real**: (1) `TRUNCATE ... CASCADE` vaciaba también `backup_runs`/`backup_config`/`system_features` por sus FK a `users` — reemplazar borraba el respaldo de seguridad y purgar borraba el catálogo; ahora se resguardan en tablas temporales y se reinsertan. (2) `GET /api/backups/export/{kind}` chocaba con `/{id}/download` y el servidor no arrancaba (pánico del ServeMux, invisible para build y tests) → `?kind=`. (3) Guardar un destino de red inexistente lo "creaba" en disco local → ahora se rechaza.
- **Verificación**: 27/27 contra Postgres 18 real (conteos idénticos tabla por tabla tras reemplazar, unir dos veces sin duplicar, copia tomada con 40 escrituras concurrentes restaurable, retención, subida, CSV con BOM, purga), migración 000008 sube/baja/sube, 97 tests frontend, capturas oscuro/claro.

## [Rewrite] Fase 10 — Ticketera rehecha según el diseño aprobado - 2026-09-27

- **Pantalla** (artboard "Ticketera" del canvas aprobado): resumen de la cola (abiertos, SLA vencido, en pausa, resueltos hoy), filtros de un clic, tabla densa con prioridad/estado como pastillas del semáforo y barra de SLA, detalle fijo con los dos relojes, solo las transiciones válidas, actividad pública/interna (interno por defecto), trabajo con tiempos legibles, bitácora vinculada, enlace público y nuevo PIN. Nuevo ticket con cliente/equipo desde listas (nunca UUID) y prioridad ITIL en vivo. ES/EN completo.
- **Backend**: paquete puro `internal/tickets` (transiciones, matriz ITIL, relojes de SLA con pausa) con tests; `GET /api/tickets` con nombres, relojes, `allowedTransitions`, `openOnly` y resumen; detalle en camelCase (antes comentarios/tareas/entradas salían en snake_case y la UI no mostraba autores); `PATCH` rechaza saltos inválidos (409) y recalcula prioridad; primera respuesta registrada; `POST /api/tickets/:id/public-pin`; SSE `ticket.updated`.
- **Verificación**: 13/13 contra Postgres real (base desechable), 90 tests frontend, capturas en los 3 temas y EN.

## [Rewrite] Revisión de Fases 10-13: base visual y bugs corregidos - 2026-09-27

Revisión de lo construido en las Fases 10-13 contra el roadmap, los mockups de `spec/06` y el diseño aprobado "BitacoraSOC UI Base". Las fases siguen abiertas: faltan rehacer pantallas (ticketera, checklist/relevo, administración) y funcionalidades pendientes (restore de backups, página pública del ticket, filtros de auditoría).

- **Base visual (diseño aprobado)**: barra lateral con marca, atajos `Alt+N` visibles y pie con ES/EN, tema (oscuro/claro/rosa) y fuente OpenDyslexic; paleta completa por tema (incluye `--status-*-bg` y `--accent`). Se eliminó `--accent-cyan`, que nunca existió y dejaba botones sin fondo. "Mi perfil" pasa a modal. Traducción ES/EN con `I18nService` (por ahora shell y perfil).
- **Ticketera en el menú**: aparece como sección propia al activarse, en vivo (PATCH o SSE `system_feature.updated`), sin recargar.
- **Checklist**: las plantillas jerárquicas no se podían guardar (backend rechazaba hojas con padre, frontend inicializaba solo raíces); las hojas ya no parten en verde y el envío se bloquea hasta completar; correlación solo hacia atrás (antes quedaban enlaces circulares).
- **Cierre y relevo**: respuestas en camelCase (el relevo nunca mostraba pendientes); ventana según la hora de inicio y zona del turno (antes 8h fijas); `syncGlpi` se rechaza antes de crear el cierre; un check se cierra una sola vez; el reporte va a `work_shifts.email_recipients` vía scheduler (antes a todos los usuarios, dentro de la request) y `notifyEmail=false` se respeta.
- **Ticketera**: vista pública sin datos del técnico ni comentarios internos, PIN en tiempo constante y con tope por token (30/15 min); comentarios públicos desde la UI; alta de tickets unificada (estaba copiada 3 veces); crear/vincular desde la bitácora conserva la imagen, reabre tickets resueltos, usa la primera línea como título y respeta el módulo apagado (403).
- **Administración**: nuevo `GET /api/users/:id/permission-groups` (la pantalla borraba los grupos reales al primer cambio); descargas autenticadas de auditoría, respaldos y bitácora (los enlaces directos daban 401).
- **Backups**: el delta ahora incluye `shift_check_services` y `shift_closures`.
- **Calidad**: `lint:css` verifica que toda `var(--x)` exista y que los 3 temas tengan la misma paleta; bundle inicial de 566 kB a 362 kB (el shell arrastraba el login completo).
- **Verificación**: `go test ./...`, `go vet`, 81 tests frontend, build y lint en verde; 31/31 verificaciones de punta a punta contra Postgres 18 real en una base desechable; capturas con Playwright de los 3 temas, EN + dislexia, vista angosta y el checklist contra el backend real.

## [Rewrite] Fase 11 — Checklists y Cierre de Turno — avance inicial - 2026-09-24

- **Backend**: motor puro de roll-up “peor estado gana” con tests, plantillas activas, creación/listado de checks, alternancia inicio/cierre, cierre formal con KPIs de entradas/tickets, mantenimientos próximas 4h y confirmación del relevo.
- **Frontend**: la pestaña `Mi Turno` dejó de ser placeholder; permite seleccionar plantilla/turno, responder ítems hoja, registrar observaciones rojas, guardar el check y consultar/confirmar el handover.
- **Verificación**: `go test ./...`, `pnpm run build` y Stylelint del CSS de turnos en verde. El build mantiene el warning de presupuesto preexistente de `login.component.scss`.
- **Pendiente para cerrar la fase**: correlación por palabras clave, auditoría `checklist.abandoned` con debounce, alertas NOK por correo, despacho del cierre y resumen detallado de guardia por equipo.

## [Rewrite] Fase 12 — Notificaciones Programadas y Pulido de Correo — cierre de implementación - 2026-09-24

- **Scheduler**: ticker con apagado graceful que despacha cierres pendientes y horarios de dotación, con deduplicación por estado/fecha.
- **Reportes**: renderer HTML escapado más fallback texto plano, guardas contra turnos vacíos y estado persistido `pending/success/failed/skipped`.
- **SMTP**: `SendHTML` agregado sin alterar los envíos texto existentes; notificaciones de dotación migradas al formato HTML.
- **QA visual**: reporte revisado en desktop y viewport estrecho; se corrigió un overflow horizontal de 5 px en el contenedor del correo. Falta validación contra clientes reales Outlook/Gmail/Apple Mail.
- **Verificación**: `go test ./...`, `go vet ./...`, 58 tests frontend y Stylelint en verde.

## [Rewrite] Fase 13 — Backups, Auditoría Completa y Alta Disponibilidad — núcleo implementado - 2026-09-24

- **Backups**: snapshot completo `REPEATABLE READ`, cifrado AES-GCM por passphrase, compresión zstd-19, checksum SHA-256, historial, descarga y eliminación.
- **Delta**: exportación temporal de datos operacionales e importación idempotente con `ON CONFLICT DO NOTHING`.
- **Auditoría**: `GET /api/audit-logs/export` con filtros y límite de un año.
- **Frontend**: Administración incorpora las vistas desktop de Respaldos y Auditoría; se verificó build, tests y Stylelint sin introducir cambios en el lenguaje visual existente.
- **HA**: no se implementa el clúster opcional de dos nodos; la decisión queda documentada para continuar en single-node.
- **Verificación**: `sqlc generate`, `go test ./...`, `go vet ./...` y `git diff --check` en verde.

## [Rewrite] Fase 14 — ensayo de migración y corte - 2026-09-24

- **QA de desarrollo**: login real, shell/admin, activación de `native_tickets`, usuarios/grupos, temas, backup completo exitoso con 95 registros y evento `backup.created` visible en Auditoría.
- **Preparación**: `cmd/escalation-shadow-diff` queda como herramienta de paridad para export legacy + mapeo manual de scopes.
- **Estado**: no se declara corte completado. La validación final requiere snapshots productivos del legacy, 2-3 ensayos ETL, shadow-diff real, restore físico en base vacía, conteos tabla por tabla y rendimiento con volumen operativo.

## [Rewrite] Fases 10-11 — cierre de implementación - 2026-09-24

- **Fase 10**: entrada y ticket transaccionales (`createTicket`/`ticketNumber`), conversión y resolución de entradas, reapertura al comentar tickets resueltos, creación de tickets, comentarios y tareas desde Angular, y vínculo desde el cajón de Bitácora.
- **Fase 11**: entrada automática de checklist en Bitácora, correlación de servicios rojos, auditoría de abandono, alertas NOK SMTP configurables, cierre con despacho de correo y handover con guardia activa.
- **Integración deliberadamente fuera del corte**: `syncGlpi` responde `409 integration-unavailable`; GLPI continúa en Backlog Post-Corte.
- **Verificación**: migración `000006` aplicada en PostgreSQL de desarrollo; `go test ./...`, `go vet ./...`, build Angular, 58 tests frontend y Stylelint en verde. Falta la ronda end-to-end autenticada contra datos de negocio reales.

## [Rewrite] Fase 10 — Ticketing Nativo ITIL — avance inicial - 2026-09-24

- **Backend — núcleo de ticketera**: queries sqlc y `TicketsHandler` para listado, creación con correlativo anual atómico (`TKT-YYYY-XXXXX`), detalle, transición de estados, pausa SLA en `pending_vendor`, comentarios, tareas con tiempo trabajado y seguimiento público protegido por token/PIN.
- **Integración**: gate dinámico `native_tickets`, vínculo `POST /api/entries/:id/ticket-link` con comentario interno automático y rutas públicas/privadas registradas.
- **Frontend**: servicio y vista `/tickets` con búsqueda, listado, detalle y cambio de estado; navegación opcional añadida al shell.
- **Verificación**: `go test ./...`, `pnpm run build` y `pnpm exec stylelint src/app/features/tickets/tickets.css` en verde. El build mantiene el warning de presupuesto preexistente de `login.component.scss`.
- **Pendiente para cerrar la fase**: creación transaccional desde `POST /api/entries` (`createTicket=true`), conversión/resolución de entradas, formulario Angular de alta/comentarios/tareas y verificación end-to-end contra Postgres/browser.

## [Rewrite] Fase 1 — Decisiones y ADRs - 2026-09-22

- **Docs — Cierre formal de las 4 decisiones abiertas de la Fase 1** (`spec/02-alcance-y-roadmap.md`): (1) Rol de `Client.js` vs `CatalogLogSource.js` investigado en el código legacy real — `Client` no tiene uso activo en ningún controlador, solo lo tocan el dump genérico de backups y un script de migración ya ejecutado (`migrate-escalation-clients-to-log-sources.js`) que consolidó los `Client` existentes hacia `CatalogLogSource`; no se migra. (2) `system_features` vs `app_config.soc_module_enabled`/`noc_module_enabled`: conviven como mecanismos separados (decisión del dueño). (3) Lista de alcance "fuera del corte inicial" aprobada tal cual por el dueño. (4) 11 ADRs redactados en `docs/adr/0001` a `0011` (PostgreSQL sobre MongoDB, backend Go stdlib+sqlc sin chi/ent, corte único con rollback de 14 días, motor de escalación unificado, Docker Compose de 2 contenedores sin Kubernetes, ticketing nativo ITIL como núcleo con GLPI opcional, hashing de contraseñas bcrypt costo 12, rate limiting de login sin Redis, convivencia `system_features`/módulos, no-migración de `Client.js`, design system Geist Sans/paleta grafito).
- **Docs — `spec/00-mapa-mental.md` y `spec/README.md` actualizados** reflejando las 4 decisiones cerradas; checklist de salida de la Fase 1 en `spec/02-alcance-y-roadmap.md` marcado como cumplido. Fase 2 (Infraestructura Base) queda desbloqueada.

---

## [Rewrite] Fase 2 — Infraestructura Base — CERRADA - 2026-09-22

- **Backend — Repositorio Go inicial** (`backend-go/`, ver `docs/adr/0012-repo-monolito-carpetas-nuevas.md`): módulo `github.com/athomo001/Bitacora-OPS/backend-go` en Go 1.27, estructura `cmd/server/`, `internal/{repository,handler}/`, `sql/{schema,migrations,queries}/` según `spec/07-backend-arquitectura-go.md` sección 1. `go build`/`go vet` en verde.
- **Fix — 2 bugs reales en `spec/03-esquema-db.sql` que rompían la ejecución del DDL de corrido**, encontrados al aplicarlo por primera vez contra un Postgres 18 real: la tabla `tickets` declaraba FK inline hacia `assets`/`teams`/`contacts` (definidas más abajo en el archivo — Postgres no permite forward-reference en `REFERENCES` inline) y usaba el tipo `entry_scope` antes de su `CREATE TYPE`. Corregido con el mismo patrón de FK diferida (`ALTER TABLE ... ADD CONSTRAINT`) que el archivo ya usaba en otros 2 lugares, y adelantando el `CREATE TYPE entry_scope`. Verificado end-to-end: el DDL corre sin errores y crea 52 tablas + 1 vista. El conteo "~46 tablas" citado en 3 lugares de la spec (nunca antes verificado contra una corrida real) se corrigió a "~52".
- **Infra — `docker-compose.rewrite.yml`** (raíz del repo, separado del `docker-compose.yml` de producción legacy): 3 servicios — `bitacora-db` (Postgres 18 + `ltree`), `bitacora-app` (binario Go, sin puerto publicado al host), `caddy` (único punto de entrada, `127.0.0.1:8081`, `Caddyfile.rewrite`). Bug real encontrado al levantarlo por primera vez: la imagen `postgres:18` cambió su convención de volumen de datos (monta en `/var/lib/postgresql`, ya no en `/var/lib/postgresql/data`); corregido y documentado en el propio compose. Segundo bug real al agregar Caddy: sin `flush_interval -1` en el `reverse_proxy`, Caddy bufferea la respuesta y el streaming SSE en vivo queda completamente bloqueado — corregido y documentado en `Caddyfile.rewrite`.
- **Backend — Migraciones y capa de datos reales**: `sql/migrations/000001_init_schema.{up,down}.sql` aplicadas con el binario real de `golang-migrate` contra el contenedor (`migrate up` verificado, 53 tablas incluyendo `schema_migrations`); `sqlc` (`v1.31.1`) generando código tipado desde `sql/schema`/`sql/queries` sobre `pgx/v5`.
- **Backend — `GET /api/health/live` y `GET /api/health/ready`**: `ready` ejecuta `Queries.Ping()` (SQL real vía sqlc, no un simple TCP connect) con timeout de 2s. Verificado con `curl` a través de Caddy contra el contenedor real: `200 {"status":"ready"}`.
- **Backend — `internal/crypto`** (AES-256-GCM, desarrollado con TDD — round-trip, llave incorrecta, ciphertext alterado, nonce distinto por llamada): cifrado/descifrado explícito de secretos en reposo, reemplazando una referencia rota en la spec a un patrón `EncryptedString`/`Scan`/`Value` que nunca se había definido en ningún lado.
- **Backend — `internal/service/mail`**: envío SMTP real (`net/smtp`), verificado con un test de integración contra un catcher SMTP real (Mailpit) confirmando entrega leyendo su API HTTP. Endpoints HTTP (`GET/PUT /api/config/smtp`, `POST /api/config/smtp/test-send`) agregados a `spec/04-contratos-api.md` (gap real, no existían) y quedan para la Fase 4 (necesitan auth real).
- **Backend — `internal/eventbus`** (hub SSE genérico, TDD) + **`GET /api/stream/events`**: verificado de punta a punta contra el contenedor real — reposición vía `Last-Event-ID` tras un `docker restart bitacora-app` sin perder los eventos publicados antes/después del reinicio, y entrega en vivo de un evento publicado por el proceso mismo. Límite arquitectónico real documentado en `spec/09-alta-disponibilidad-2-nodos.md`: el hub es por-proceso, un evento insertado por otro nodo/proceso no llega en vivo, solo al reconectar.
- **CI — `.github/workflows/backend-go-ci.yml`**: build + vet + gofmt + test para `backend-go/`, activado por cambios en esa carpeta (corre localmente, no pusheado a GitHub todavía).
- **Cierre de fase**: único punto no resuelto (`stylelint`) es estructuralmente imposible antes de que exista `frontend-v2/` (Fase 3) — aceptado explícitamente como excepción, no como deuda escondida. Checklist de salida completo en `spec/02-alcance-y-roadmap.md`. Fase 3 (Frontend Shell y Design System) queda desbloqueada.

---

## [Rewrite] Fase 3 — Frontend Shell y Design System — CERRADA - 2026-09-22

- **Infra — Node.js actualizado a nivel sistema (autorizado por el dueño)**: Angular 22 exige Node ≥24.15.0/≥22.22.3/≥26.0.0; el equipo tenía 24.13.0. Se actualizó `OpenJS.NodeJS.LTS` a 24.19.0 vía winget. Incidente durante la actualización: el primer intento dejó Node completamente desinstalado a mitad de camino (falla silenciosa del MSI) — detectado de inmediato y corregido reinstalando antes de continuar.
- **Frontend — Proyecto Angular 22 inicial** (`frontend-v2/`): standalone, zoneless (sin `zone.js` en dependencias), pnpm. `src/styles/tokens.css` (paleta grafito/OLED + semáforo operativo de `spec/06-frontend-arquitectura-y-ui.md` sección 1.1) y `material-theme.scss` (tema de Angular Material pisado con esos tokens, no el azure/Roboto por defecto).
- **Fix — spec `06-frontend-arquitectura-y-ui.md`**: la sección 3 (navegación) dibujaba 6 secciones maestras (incluía "Métricas y Analítica"), contradiciendo las 5 ya cerradas en `spec/02-alcance-y-roadmap.md` y `spec/00-mapa-mental.md` (`/metrics` completo es Backlog Post-Corte). Corregido antes de construir el shell.
- **Fix — auto-hospedaje de fuentes real**: `ng add @angular/material` había inyectado `<link>` a `fonts.googleapis.com` (Roboto + Material Icons) en `index.html` por defecto, contradiciendo el mandato de "cero CDN externo de fuentes" ya vigente para Geist Sans/JetBrains Mono. Corregido: se sacaron esos `<link>` y se autohospedó también Material Icons (`public/fonts/MaterialIcons.woff2`, licencia Apache 2.0 incluida) — mismo patrón que Geist Sans/JetBrains Mono.
- **Frontend — Componentes base**: `app-button` (variantes, pisa `--mdc-*` de Material en vez de `!important`), `app-table` (`DenseTableComponent`, scroll virtual real con `cdk-virtual-scroll-viewport`), `app-modal` (chrome sobre CDK Dialog).
- **Frontend — `<app-markdown>`** (marked + DOMPurify, TDD): 4 tests — checklist `- [ ]`/`- [x]` renderiza como checkboxes reales, `<script>` inyectado sanitizado, atributo `onerror` inline sanitizado, Markdown básico renderiza.
- **Frontend — `LoginShellComponent`**: los 6 skins históricos (Modern, Cyber/Infoflow, CRT, Win 3.11, Unix 89, Surrealismo) sobre un único componente, conmutados por `[data-skin]` puro CSS. Verificado con un test que confirma vía `getComputedStyle` que al menos 5 de 6 skins resuelven un color de acento distinto.
- **Frontend — `ShellComponent`**: las 5 secciones maestras del núcleo con atajos `Alt+1`..`Alt+5`, rutas a un `PlaceholderComponent` compartido (no 5 componentes casi idénticos).
- **CI — `.stylelintrc.json`**: 3 reglas anti-AI-look de `spec/02-alcance-y-roadmap.md` sección 4 (`color-no-hex` fuera de `tokens.css`/`login-shell.css`, `declaration-no-important`, `::ng-deep` prohibido). Verificado que las 3 reglas realmente fallan ante una violación de prueba antes de confirmar que el código real pasa limpio. `.github/workflows/frontend-v2-ci.yml` agregado (stylelint + test + build).
- **Backend — `internal/web/spa.go`**: `//go:embed` sirviendo el build real de Angular con fallback SPA a `index.html`. `Dockerfile` rehecho con un stage `frontend-build` (Node) que compila `frontend-v2` y copia el resultado antes de `go build`; `docker-compose.rewrite.yml` movió su contexto de build a la raíz del repo. 2 bugs reales de tooling encontrados y corregidos en el camino: pnpm 12 bloquea `install --frozen-lockfile` sin aprobar scripts de build nativos (`ERR_PNPM_IGNORED_BUILDS`, resuelto con `pnpm-workspace.yaml`/`allowBuilds`), y el Dockerfile no copiaba ese archivo antes del install.
- **Cierre de fase**: verificado de punta a punta con `docker compose build --no-cache` desde cero + `curl` real a través de Caddy (`/` sirve Angular real, `/entries` cae a `index.html` vía fallback SPA). Checklist de salida completo en `spec/02-alcance-y-roadmap.md`. Fase 4 (Autenticación, Usuarios y Convención de Auditoría) queda desbloqueada.

---

## [Rewrite] Fase 4 — Autenticación, Usuarios y Convención de Auditoría — CERRADA - 2026-09-22

- **Fix — dependencia circular real en el roadmap**: la Fase 4 exigía poder loguearse como admin, pero el único endpoint que crea el primer admin (`POST /api/setup/bootstrap`) estaba asignado a la Fase 5. Corregido moviendo `GET /api/setup/status` + `POST /api/setup/bootstrap` a la Fase 4 (tarea 0), antes de implementar nada más.
- **Backend — `internal/auth`** (TDD, 17 tests): `password.go` (bcrypt costo 12 para hashes nuevos, `NeedsRehash` para verificar sin romper hashes legacy costo 8), `jwt.go` (HMAC-SHA256, JTI único, claim `Purpose`), `totp.go` (secreto + QR, verificación con ventana ±1 paso).
- **Fix — bug de seguridad real (bypass de MFA)**: sin un claim que distinguiera un JWT de acceso completo de un `tempToken` de MFA pendiente, este último habría sido aceptado igual por `RequireAuth`. Se agregó `Purpose` (`access`/`mfa_pending`) a los claims; `RequireAuth` rechaza cualquier token cuyo `Purpose` no sea `access`. Cubierto con test dedicado (`TestJWTIssuer_PreservaPurposeExplicito`).
- **Fix — gap de esquema real**: no existía dónde persistir el token de `forgot-password`/`reset-password`. Investigado el mecanismo del legacy (`backend/src/routes/auth.js`) antes de diseñar: token de 32 bytes aleatorios, solo se persiste su hash SHA-256, expira a los 5 minutos. Agregadas `reset_password_token_hash`/`reset_password_expires_at` a `users` en `spec/03-esquema-db.sql`, migración 000001 corregida in-place (todavía sin datos reales en producción).
- **Fix — gap real de integridad referencial**: `DELETE /api/users/:id` (borrado duro) rompería la FK de `audit_log.actor_user_id` en cuanto ese usuario apareciera en cualquier evento auditado. Resuelto como soft-delete (`active=false`), el mismo patrón que ya usa el resto del esquema.
- **Backend — `internal/audit`** (TDD): convención única `Logger.Log(ctx, event, level, result, metadata)` — actor y metadata de request se extraen de `context.Context`, nunca a mano en cada call site; sanitiza claves sensibles (`password`/`token`/`jwt`/`secret`), trunca metadata >10KB, nunca bloquea el flujo principal si falla la persistencia.
- **Backend — `internal/ratelimit`**: `LoginLimiter` (Postgres, 5 intentos/15 min por IP, correcto en HA multi-nodo) y `APILimiter` (en memoria por nodo, 300 no-autenticado / 1200 autenticado por 15 min).
- **Backend — `internal/middleware`**: `Metadata` (request ID/IP/UA), `Auth.RequireAuth` (JWT + denylist + usuario activo + detección de cambio de IP en sesión activa), `RequireNotForcedPasswordChange` (aplicado selectivamente por ruta en `main.go`, no vía introspección de `r.Pattern` — no está disponible para un middleware que envuelve el mux completo desde afuera), `RequireRole`.
- **Fix — endpoint faltante encontrado al revisar el checklist**: `GET /api/audit-logs` tenía las queries sqlc pero nunca se había escrito el handler HTTP. Agregado `AuditLogHandler` + ruta bajo `adminOrAuditor(...)`.
- **Backend — handlers nuevos**: `AuthHandler` (login, MFA setup/authenticate/disable, logout, me, change-password, forgot/reset-password), `UsersHandler` (list/create/patch/soft-delete/force-reset-all), `PermissionGroupsHandler` (CRUD + `GET /api/users/me/capabilities`, cruzado contra `app_config.soc/noc_module_enabled`), `SetupHandler`, `SystemHandler` (reset de rate limit con secreto de comparación constante).
- **Verificado con ejecución real contra el stack Docker completo**: bootstrap del primer admin + reintento `409`; login + `GET /api/users/me` con el JWT; 6 intentos fallidos desde la misma IP → `429`; 5 intentos fallidos sobre la misma cuenta → `423` (cuenta bloqueada) incluso con la contraseña correcta; grupo de permisos `moduleScope='soc'` reflejado en `GET /api/users/me/capabilities`; `force-reset-all` bloquea a los usuarios afectados de todo salvo el allowlist exacto del contrato (403 en capabilities, 204 en logout).
- **Frontend — `AuthService`/`tokenInterceptor`/`authGuard`** (Signals) + `LoginShellComponent` conectado de verdad (login + flujo de MFA en 2 pasos, mensajes de error) + logout real en `ShellComponent`.
- **Verificación más rigurosa de la sesión hasta ahora**: el flujo de login se probó con un navegador Chromium real (headless, Playwright) contra el stack Docker real — carga de `/login`, cambio de skin en vivo, error ante credenciales incorrectas, login exitoso, redirección al shell, JWT real en `localStorage`, logout real, guard de ruta sin sesión. Playwright se usó como herramienta de verificación puntual (instalado en el scratchpad, no en `frontend-v2/package.json`) — la spec no cierra ninguna decisión de framework de e2e testing todavía.
- **Cierre de fase**: checklist de salida completo (5 ítems) en `spec/02-alcance-y-roadmap.md`, todos verificados con evidencia reproducible. Fase 5 (Setup Modular y Territorio País-Agnóstico) queda desbloqueada.

---

## [Rewrite] Fase 5 — Setup Modular y Territorio País-Agnóstico — CERRADA - 2026-09-23

- **Backend — gate de módulos SOC/NOC real** (`internal/modules`, `middleware.RequireModule`, TDD): hasta esta fase `soc_module_enabled`/`noc_module_enabled` no bloqueaban nada. Ahora un endpoint de un módulo apagado responde `403 module-disabled` (también a admin) y un usuario sin el módulo en sus grupos `403 module-not-in-scope`. `GET /api/users/me/capabilities` usa la misma regla.
- **Backend — `PATCH /api/config/modules`**: `400` si ambos quedan en `false`; nunca borra datos (verificado: apagar y prender NOC deja las 317 unidades intactas). Auditado y publicado por SSE.
- **Backend — `system_features`** (`GET`/`PATCH /api/system-features/:code`): catálogo sembrado por la migración `000002_seed_system_features` (`native_tickets`, `zabbix_inbound`, `glpi_sync`, apagados). Sin POST/DELETE por diseño (ADR 0009).
- **Backend — etiquetas territoriales** (`GET`/`PATCH /api/config/territorial-labels`, merge parcial).
- **Backend — territorio** (`internal/territory`, TDD + `repository.TerritoryStore`): `POST /api/territorial-units/import` idempotente (upsert por `code`) y parcial (savepoint por nodo; la rama rota se reporta y se omite, el resto sigue), reubicación del subárbol ltree cuando un reimport mueve un nodo, respeto de correcciones manuales (`active`/`address`/coordenadas). También `GET` (paginado, `childCount`), `POST`, `PATCH /:id` y `GET /import/template`.
- **Datos — `seed/territorial_units_chile.json`** (1 país, 16 regiones, 300 ciudades) generado desde dr5hn/countries-states-cities-database con la herramienta nueva `backend-go/cmd/territorial-seed` (reutilizable para cualquier país). Atribución ODbL v1.0 en `THIRD-PARTY-NOTICES.md` y en pantalla.
- **Fix — spec `03b-guia-import-territorial.md`**: el esquema actual de dr5hn ya no trae `state_code` sino `iso2`/`iso3166_2`; mapeo corregido. Documentado también que el dataset trae ciudades principales, no todas las comunas.
- **Fix — spec `04-contratos-api.md`**: faltaba `PATCH /api/territorial-units/:id` (lo exigía HU-TERR-3); agregados también los `403` de módulo, `400 weak-password` del bootstrap y la paginación del listado territorial.
- **Frontend — wizard de setup** (`/setup`, guards `setupCompletedGuard`/`setupPendingGuard`, comodín `**`): módulos → cuenta admin → territorio (solo con NOC: etiquetas + import del seed o de un JSON propio). **Administración** real con pestañas Módulos / Funcionalidades / Territorio.
- **Fix — bug latente real en `app-button` (Fase 3)**: las variantes `primary`/`critical`/`text` no mostraban su texto (un `<ng-content>` por rama de `@switch`; Angular proyecta en una sola ranura). Corregido con proyección única vía `ng-template` + test de regresión que falla con el código anterior.
- **Seguridad — contraseña mínima de 12 caracteres para el primer admin**, en frontend y backend (`400 weak-password`).
- **Verificado**: 67 checks de API contra el binario local y contra la imagen Docker real construida desde cero; 27 pasos de navegador real (Chromium/Playwright) en 2 corridas sobre una base Postgres 18 vacía creada para la prueba; 27 tests de frontend, tests Go en verde, `gofmt`/`vet`/`stylelint` limpios.
- **Cierre de fase**: checklist de salida completo en `spec/02-alcance-y-roadmap.md`. Fase 6 (Organizaciones, Directorio y Equipos) queda desbloqueada.

---

## [v1.11.3] - 2026-08-31

### Enlace público de solo lectura para "Personal en Teletrabajo y Apoyo" (`/main/escalation/view`)

- **Feature (Backend/Frontend) — Un admin puede publicar la grilla semanal de teletrabajo/apoyo en una pantalla o TV sin sesión**: en la sección "🏡 Personal en Teletrabajo y Apoyo", junto a "Imprimir / PDF", el admin ahora tiene un botón "Generar enlace público" que crea una URL con token largo aleatorio (`/p/telework/<token>`, 256 bits). El panel muestra la URL lista para copiar, con acciones "Regenerar" (rota el token e invalida el anterior) y "Desactivar". El botón y el panel solo son visibles para `admin`.
  - La página pública (`GET /p/telework/:token`) es HTML autónomo servido por el backend: sin login, sin JS ni fuentes externas, muestra la **semana en curso** (Lun–Vie) con nombre + cargo + estado por día + leyenda, y se auto-refresca cada 10 minutos (`<meta http-equiv="refresh">`). **No expone teléfono ni email.**
  - La lógica de resolución de la grilla (prioridad Vacaciones/Licencia > Trámite Médico > Charla/Capacitación > Teletrabajo, solape de fechas, exclusión de roles guest/auditor, orden "con novedad primero") se portó a `backend/src/utils/telework-matrix.js`, alineada con `computeMatrixRows` del frontend y cubierta por pruebas (`telework-matrix.test.js`).
  - Modelo nuevo `PublicShareLink` (un registro por tipo de vista, `enabled`, `createdBy`, contador de accesos). Endpoints admin bajo `/api/escalation/admin/telework-public-link` (`GET` / `rotate` / `set-enabled`), protegidos con `authenticate` + `requireAdmin`.
  - Seguridad: la ruta pública vive fuera de `/api/` con su propio rate limiter (`publicShareLimiter`, 120 req/10 min por IP), valida el formato del token antes de tocar la BD y responde siempre la misma página "no disponible" (404) para token inexistente, mal formado o desactivado. `nginx.conf` (contenedor frontend) redirige `/p/` al backend en los bloques `:80` y `:443`, pasando `X-Forwarded-Host` para que la URL mostrada conserve host y puerto reales; `proxy.conf.json` hace lo mismo para el modo desarrollo. La URL pública puede fijarse con `PUBLIC_BASE_URL`/`FRONTEND_URL`.

### Reporte de turno por correo: checklist de entrada y salida en dos columnas cuando las plantillas difieren

- **Mejora (Backend) — Correo de fin de turno más corto y legible** (`shift-report.js`): cuando el checklist de inicio y el de cierre usan plantillas distintas, en vez de fusionar servicio por servicio (dejando media fila con "—") ahora se muestran como **dos listas compactas lado a lado** (Entrada | Salida), una línea por ítem. Si ambas plantillas coinciden se mantiene la tarjeta comparativa actual con el distintivo "REPARADO". En móvil las dos columnas se apilan. El texto plano del correo emite dos secciones equivalentes.

---

## [v1.11.2] - 2026-08-25

### Cumpleaños de usuarios configurable por el administrador (`/main/admin/users`)

- **Feature (Backend/Frontend) — El admin ahora puede fijar la fecha de nacimiento de cualquier usuario**: hasta ahora el campo `birthday` (usado por el envío automático de correos de cumpleaños) solo podía configurarse desde el propio perfil del usuario o durante el flujo obligatorio de primer ingreso (`force-setup`); si el usuario nunca lo completaba, el admin no tenía forma de arreglarlo. Se agregó el campo "Fecha de Nacimiento" al formulario de edición de usuario en Gestión de Usuarios (`users.component.ts`/`.html`), reutilizando el mismo control `input type="date"` y helper de formateo UTC que ya usa el perfil propio.
  - El endpoint `PUT /api/users/:id` (edición de usuario por admin) ahora valida `birthday` como fecha ISO 8601 igual que ya hacía `PUT /api/users/me`, y el valor queda incluido en el registro de auditoría `admin.users.update` (before/after).

---

## [v1.11.1] - 2026-08-24

### Nuevo formato de correo "Calendario" para las notificaciones de Personal Fuera de la Oficina / Escalamiento (`/main/admin/work-shifts`)

- **Feature (Backend/Frontend) — Formato de correo seleccionable por programación de notificación (Lista / Calendario)**: cada `ShiftNotificationSchedule` (ej. la programación "Activos Fuera de la Oficina") ahora tiene un campo `emailFormat` (`list` por defecto, retrocompatible con todas las programaciones existentes, incluidas las de turnos de Guardia). El formato **Lista** es la tabla tradicional sin cambios (`escalationSchedule.js`); el nuevo formato **Calendario** renderiza una grilla Nombre × Lunes-Viernes con roster completo del SOC, replicando el mismo layout que ya se usa para imprimir la "Programación SOC" desde Escalaciones (`escalation-simple.component.ts` → `printSection()`), incluyendo la resolución por prioridad de condiciones simultáneas (Vacaciones/Licencia Médica > Trámite Médico > Charla/Capacitación > Teletrabajo) y ordenando primero a quienes tienen alguna novedad esa semana.
  - Nueva plantilla MJML `backend/src/templates/email/outOfOfficeCalendar.js`: en vez de la fuente Material Icons usada en la impresión (no carga de forma confiable en clientes de correo, especialmente Outlook de escritorio), cada condición se representa con un emoji a color (🏠 Teletrabajo, 🎓 Charla/Capacitación, 🏖️ Vacaciones, 🤒 Licencia Médica, 🏥 Trámite Médico) más su etiqueta, manteniendo la misma paleta y familia visual que el correo de lista.
  - El formato Calendario está pensado para condiciones de Teletrabajo/Ausencias y siempre se envía en frecuencia semanal (una grilla Lunes-Viernes no aplica a un período mensual); el formulario de administración fuerza la frecuencia a semanal automáticamente al seleccionarlo.
  - El campo se propaga por todo el flujo existente sin romper compatibilidad: CRUD de programaciones, envío manual, envío de prueba y el cron de envíos automáticos (`escalationScheduleScheduler.js`).
- **Feature (Frontend) — Selector "Formato del correo" en el formulario de Notificaciones**: nuevo control Lista/Calendario en el formulario de creación/edición de programaciones, con nota aclaratoria sobre su alcance, y un indicador de formato configurado en cada tarjeta de la lista de programaciones existentes.

---

## [v1.11.0] - 2026-08-22

### Vínculo manual a ticket GLPI desde Nueva Entrada, copia (CC) de área en cumpleaños, sidebar responsivo y auditoría de consistencia visual en toda la Consola Administrativa

- **Feature (Backend/Frontend) — Vincular manualmente una entrada a un ticket GLPI existente al crearla** (`/main/entries`):
  - Nuevo campo opcional "Ticket GLPI" junto a "Hora del Evento" en el formulario de Nueva Entrada; si se completa, al subir la entrada se vincula automáticamente al ticket indicado y se envía su contenido como seguimiento (mismo mecanismo que "Vincular a ticket GLPI" en Todas las Entradas), sin bloquear la creación de la entrada si la vinculación falla (queda un aviso aparte).
  - Nuevo toggle de administrador **"Mostrar campo 'Ticket GLPI' en Nueva Entrada"** (`/main/admin/integrations` → GLPI), controlado por un campo nuevo `manualLinkFieldEnabled` en `GlpiConfig`, expuesto vía un endpoint público liviano (`GET /api/integrations/glpi/manual-link-field`, solo requiere sesión autenticada, no rol admin) para que cualquier analista pueda ver el campo sin exponer el resto de la configuración GLPI.
  - Este toggle es **independiente** del interruptor maestro "Habilitar GLPI": un admin puede activar el campo de vinculación manual sin encender el resto de la integración (despacho automático, importación entrante, etc.).
  - Si la entrada es de tipo `incidente`/`ofensa` y ya se indicó un ticket manualmente, se omite la creación automática de un ticket nuevo para evitar duplicados.
- **Bugfix (Backend/Frontend) — El panel de GLPI exigía Base URL/App-Token/User Token para guardar cualquier cambio, aunque "Habilitar GLPI" estuviera apagado**: tanto la validación del formulario (frontend) como una validación independiente en el backend (`applyGlpiConfigPayload`) exigían los campos de conexión sin considerar si la integración estaba realmente habilitada, impidiendo guardar ajustes no relacionados (como el toggle de vinculación manual) sin completar antes toda la conexión GLPI. Ambas validaciones ahora solo aplican cuando `enabled=true`.
- **Feature (Backend/Frontend) — Correo del área en copia (CC) en las felicitaciones de cumpleaños** (`/main/admin/users`):
  - Nuevo campo "Correo del área (CC)" en la tarjeta "Automatización de Cumpleaños", con autocompletado en vivo contra el Directorio de Contactos (o texto libre si el correo no está en el directorio).
  - Nuevo campo `birthdayEmailsCcAddress` en `AppConfig`; el correo de cumpleaños se sigue enviando siempre a quien cumple años, y si hay un correo de área configurado, se agrega en copia (CC) para que el área sepa que se envió.
  - Se rediseñó la tarjeta para que sea visualmente más compacta y el mensaje descriptivo se acortó.
- **Bugfix (Frontend) — El menú lateral principal no colapsaba en pantallas angostas, afectando toda la aplicación**: el `mat-sidenav` usaba `mode="side"` fijo (280px, siempre empujando el contenido) sin ninguna lógica responsive, por lo que en ventanas/celulares angostos el contenido quedaba con tan poco espacio horizontal que el texto se veía cortado en vez de envolver, en cualquier pantalla del sistema (no solo administración). Se agregó `BreakpointObserver` (`@angular/cdk/layout`) para que, por debajo de 960px de ancho, el drawer pase a modo overlay (`mode="over"`), arranque cerrado y se cierre automáticamente al navegar a otra sección.
- **Mejora (Frontend) — Rediseño de la Consola Administrativa** (`/main/admin`): se elimina el banner de título "Consola Administrativa" + subtítulo y la fila de botones de navegación independiente; se reemplazan por una barra de pestañas Angular Material con ícono + texto por sección (mismo patrón ya usado en `/main/escalation/view`), con scroll horizontal cuando no caben todas, ahorrando espacio vertical.
- **Bugfix (Frontend) — ID de Mongo crudo visible en la tabla de Recordatorios de Checklist** (`/main/admin/checklist`): cuando un recordatorio periódico de turno referenciaba un turno que ya no está activo (desactivado o eliminado), la columna "Turnos" mostraba el `ObjectId` crudo en vez de un texto legible (`shiftNameById` caía a `?? id`). Ahora muestra "Turno inactivo".
- **Bugfix (Frontend) — Auditoría de consistencia visual en 9 páginas de administración** (Checklist, Usuarios, Seguridad, EMAIL Config/SMTP, Clientes y Catálogos, Escalación —4 pestañas—, Integraciones, Apariencia, Complementos):
  - **Checkboxes desalineados de su campo relacionado**: en varios formularios, un `mat-checkbox` que habilita un campo dependiente (ej. "Avisar checklist no realizado" + "Hora límite"; SSO Google/Microsoft + Client ID) estaba apilado como bloque suelto en vez de ir en la misma fila centrado contra la altura del campo, o el campo dependiente se mostraba siempre visible en vez de solo cuando el checkbox está activo. Se agruparon en filas (`align-items: center`) y se aplicó revelado condicional (`*ngIf`) donde correspondía (SSO Google/Microsoft en Seguridad, checkboxes sueltos dentro del grid de campos en SMTP movidos a un grupo aparte).
  - **Botones de guardar sin envoltorio de acciones consistente**: varios formularios tenían su botón principal suelto directamente en el `<form>`, con `style=""` en línea para separarlo del contenido de arriba, en vez de usar la clase compartida `.form-actions`. Corregido en Seguridad (SSO), EMAIL Config (modo invitado) y Checklist (con ícono + spinner de guardado).
  - **Doble borde "caja dentro de caja"**: la barra de navegación rápida del asistente de Checklist ("1. Configuración / 2. Recordatorios / 3. Plantillas") tenía su propio borde y fondo alrededor de botones que ya traen su propio borde (`mat-stroked-button`); se quitó el borde/fondo del contenedor.
  - **Banner de advertencia con colores hexadecimales fijos**: en Directorio de Contactos, el aviso "Contacto sincronizado desde Usuarios" tenía una clase CSS incompleta (solo layout, sin color) parchada con `style="background-color:#fff3cd..."` en línea — no se adaptaba a los demás temas de la aplicación. Se completó la clase con los tokens de tema (`--state-warning`/`--state-warning-bg`) y se quitaron los estilos en línea (junto con otros 3 casos menores en el mismo archivo).
  - **Espaciados hardcodeados en vez de tokens del sistema de diseño**: ~130 valores de `gap`/`margin`/`padding` en px repartidos en 8 componentes usaban números sueltos (`8px`, `12px`, `16px`...) en vez de las variables `var(--space-1)` a `var(--space-6)` ya definidas en el proyecto, generando un ritmo de espaciado inconsistente entre pantallas. Normalizados a tokens (dejando intencionalmente sin tocar el padding interno de badges/chips y ajustes de alineación fina, que no son espaciado de layout).
  - **Título de pestaña con tamaño distinto al resto**: en Escalación, la pestaña "Matriz RACI" tenía `font-size: 1.8rem` en su título mientras las otras 3 pestañas (Flujo de llamadas, Flujo de Correos, Directorio) usaban `1.4rem`. Igualado a `1.4rem`.
  - **Texto pegado al borde del panel**: 2 de las 4 pestañas de Escalación (Flujo de llamadas, Flujo de Correos) tenían `padding-top` únicamente en su contenedor, sin margen lateral, mientras las otras 2 sí lo tenían. Igualado el padding en las 4.
  - **Columnas de altura desigual en Usuarios**: la tarjeta "Crear Nuevo Usuario" terminaba mucho antes que la columna lateral (dos tarjetas apiladas), dejando un hueco de fondo gris antes de la tabla de usuarios. Se cambió `align-items: start` a `stretch` en el grid de dos columnas para que ambas igualen su altura.
  - **Checkbox de MFA con HTML crudo y estilos en línea**: el checkbox "Habilitar Autenticación Multifactor (MFA/TOTP)" en Crear/Editar Usuario era un `<input type="checkbox">` nativo con `style=""` en vez de `<mat-checkbox>`, visualmente distinto a cualquier otro checkbox de la aplicación. Convertido a `mat-checkbox`.
- **Bugfix (Frontend) — Asterisco duplicado en 21 campos obligatorios** (Clientes y Catálogos ×6, Generador de Reportes ×10, Matriz RACI ×2, Checklist ×2, Directorio de Contactos ×1): Angular Material ya agrega automáticamente un asterisco al `mat-label` de todo campo con `Validators.required` (o atributo `required`); varias plantillas además escribían un `*` a mano en el texto del label, mostrando `Nombre **`. Se quitó el asterisco manual, dejando solo el automático de Material.
- **Docs — `AGENTS.md` actualizado a la realidad del proyecto**: la sección de documentación obligatoria apuntaba a una carpeta `spec/` que no existe en el repositorio; se corrigió para apuntar a `docs/` (arquitectura, despliegue, operaciones, API, módulos extra, seguridad, MongoDB). La sección de skills pasó de una mención genérica a un catálogo real de las 38 skills disponibles en `.agents/skills/`, agrupadas por uso.

---

## [v1.10.1] - 2026-08-21

### Soporte Markdown en la bitácora + formulario asistido de Inicio/Cierre de Turno (`/main/checklist`, `/main/all-entries`)

- **Feature (Frontend) — Soporte Markdown al ver una entrada**: el modal "Ver evento" de **Todas las Entradas** (`/main/all-entries`) ahora renderiza el contenido como Markdown (negrita, cursiva, listas, títulos, código, citas, tablas, enlaces) en vez de texto plano, vía `marked` + sanitización con `DOMPurify` (doble capa junto al sanitizador propio de Angular sobre `[innerHTML]`). El cajón de "Nueva Entrada" sigue siendo texto plano al escribir; el formato se aplica solo al visualizar. Por decisión explícita, un `#` sin espacio al inicio de línea (`#Hola`) también se trata como título igual que con espacio (`# Hola`) — necesario porque los hashtags de la bitácora (`#iniciodeturno`, `#cdc`, etc.) van sin espacio; un tag mencionado a mitad de texto no se ve afectado (la regla solo aplica a inicio de línea), pero un tag que va solo en su propia línea sí sale como título grande.
- **Feature (Frontend) — Formulario asistido de Inicio/Cierre de Turno**: nuevo panel "Plantillas de Turno" junto al formulario de "Nueva Entrada", con botones que abren un diálogo para armar el reporte de turno (métricas, tickets/incidentes, observaciones) siguiendo la plantilla estándar de traspaso de guardia. El texto armado se inserta en el cajón principal para revisión/edición antes de subir la entrada — el diálogo no crea la entrada directamente.
  - El cajón de tickets/incidentes acepta tanto el dump crudo que se copia tal cual de CDC/GLPI (número de ticket + tab/espacios + descripción) como el formato `// ticket, cliente[, severidad], descripción` para agregar más detalle por línea; los campos se separan por coma o punto y coma indistintamente. Una línea suelta escrita justo debajo de un ticket se adjunta como anotación de **ese** ticket en vez de crear uno nuevo o duplicarse.
  - El cajón de observaciones/novedades inserta el texto tal cual se escribe (sin forzar viñetas por línea), para que títulos y formato Markdown propios del usuario se rendericen correctamente al ver la entrada.
  - Los encabezados de cada sección de la plantilla ("Resumen de Gestión", "Tickets Activos", "Observaciones Generales", etc.) se generan como títulos Markdown (`##`).
  - El cajón de métricas quedó como un solo campo numérico por modo (Inicio: "Tickets totales CDC"; Cierre: "Incidentes gestionados (SOC)"), validado a enteros de máximo 3 dígitos sin separadores.
- **Mejora (Frontend) — Optimización de espacio en `/main/checklist`**: se eliminan los títulos redundantes "Checklist de Turnos" y "Nueva Entrada", se fusiona la descripción del panel de checklist en su título ("Formulario de Checklist Inicio/fin turno"), se quita el hint informativo del selector de Cliente/Log Source y se reducen márgenes/paddings entre secciones para que el botón "Subir" quede visible sin necesidad de hacer scroll.

---

## [v1.10.0] - 2026-08-20

### Saneamiento del sistema de temas + nuevo tema "Windows 95" con íconos pixel-art

- **Feature (Frontend) — Nuevo tema visual "Windows 95"**: se agrega una cuarta opción al selector de temas (junto a Light/Pastel/Cyberpunk), con paleta gris/azul marino clásica, botones y campos con bisel 3D, barra de título con degradado azul, esquinas cuadradas y scrollbar biselado. El mecanismo es 100% aditivo (variables CSS bajo `[data-theme="win95"]`, mismos nombres de token que los demás temas) por lo que no modifica el comportamiento de Light/Pastel/Cyberpunk.
- **Feature (Frontend) — Íconos pixel-art reales para el tema Windows 95**: 157 de los ~159 íconos Material que usa la aplicación se reemplazan por su equivalente pixel-art de `pixelarticons` (MIT license), solo bajo el tema Windows 95. Un servicio nuevo (`Win95IconSyncService`) sincroniza un atributo `data-icon` en cada `<mat-icon>` a partir de su texto sin tocar nunca el nodo que Angular controla, por lo que los íconos dinámicos (toggles, spinners de carga) se siguen actualizando con normalidad. Los íconos sin equivalente razonable simplemente conservan el glifo Material original (sin roturas visuales).
- **Bugfix (Frontend) — Colores hardcodeados que rompían el cambio de tema**: varios componentes tenían colores fijos en vez de usar las variables del tema, por lo que al cambiar de tema quedaban con combinaciones ilegibles (ej. texto claro sobre fondo claro). Corregidos: `work-shifts-admin` (el peor caso — referenciaba variables CSS que **no existían en ningún lado**, `--card-bg`/`--body-text`/`--soft-line`, cuyo valor de repliegue hardcodeado era lo único que se aplicaba siempre), `not-found`, `api-keys`, badges de severidad en `report-generator` y `reports`, e íconos de calendario (teletrabajo/capacitación/vacaciones/médico) en `escalation-simple` — estos últimos ahora usan 4 tokens nuevos (`--status-telework/-training/-vacation/-medical`) definidos en los 5 temas. Fuera de alcance a propósito: los 6 skins de la pantalla de login (sistema de temas independiente), el QR de 2FA y las secciones de impresión (intencionalmente fijas en blanco/negro).
- **Bugfix (Frontend) — Ronda de pulido del tema Windows 95 tras pruebas manuales**: contraste de texto negro sobre cabeceras oscuras (una regla global preexistente forzaba `color: var(--text-primary)` en encabezados, ganándole a cualquier color heredado del contenedor); etiquetas de campos de texto superpuestas con el borde (el bisel 3D no respetaba el "notch" donde Material posiciona la etiqueta flotante); íconos desalineados (se forzaba un tamaño fijo de 20×20 en vez de heredar el tamaño que cada componente ya definía); tipografía retro aplicada a toda la aplicación en vez de solo a títulos (Tahoma/MS Sans Serif es más ancha que Roboto y podía truncar texto en botones/tabs ajustados); y el bug más visible — la regla de bisel para botones (`button.mat-mdc-button-base`) hacía match también con `mat-icon-button` (comparten esa clase base), convirtiendo cada botón circular de solo-ícono (enviar/editar/eliminar) en un cuadrado beige biselado que tapaba el ícono. Ahora los botones de ícono quedan planos por defecto y solo muestran el bisel al pasar el mouse, como en Windows 95 real.

---

## [v1.9.1] - 2026-08-20

### Mejoras menores en Directorio de Contactos (`/main/escalation/directory`)

- **Mejora (Frontend) — Renombrado**: la sección se llamaba "Directorio Centralizado" en el menú lateral y "Fuente de Verdad de Contactos" en el título de la página; ambos pasan a llamarse **"Directorio de Contactos"** para mayor claridad.
- **Mejora (Frontend) — Campo "Empresa" del formulario de contacto como combobox**: al crear/editar un contacto, el campo "Empresa" ahora es un `mat-autocomplete` que sugiere las empresas ya registradas en el directorio (filtrando a medida que se escribe) para evitar duplicados por variaciones de escritura (ej. "EmpresaUno" vs "Empresa Uno"), sin dejar de permitir texto libre cuando la empresa todavía no existe.
- **Mejora (Frontend) — Filtro "Sin empresa"**: el desplegable de filtro por Empresa incorpora una opción "Sin empresa" que lista únicamente los contactos con ese campo vacío, para ubicarlos y completarlos sin tener que revisar la tabla fila por fila.

---

## [v1.9.0] - 2026-08-18

### Integración GLPI bidireccional: vincular entradas a tickets existentes e importación automática de tickets (GLPI → Bitácora)

- **Feature (Backend/Frontend) — Vincular una entrada de bitácora a un ticket GLPI ya existente**:
  - Nuevos endpoints `POST /api/entries/:id/glpi-link` (vincula y envía el contenido como seguimiento `ITILFollowup`) y `POST /api/entries/:id/glpi-sync` (reenvía una actualización al mismo ticket ya vinculado, sin crear tickets duplicados).
  - Nuevos campos `glpiTicketId` / `glpiLinkedAt` en `Entry`. El ticket creado automáticamente para entradas `incidente`/`ofensa` (modo `immediate`) ahora también se persiste en la entrada de origen — antes ese ID se descartaba después de crear el ticket.
  - En **Todas las Entradas** (`/main/all-entries`), cada entrada tiene un ícono para vincular/cambiar el ticket GLPI y, una vez vinculada, un ícono para reenviar la entrada actualizada como nuevo seguimiento.
  - `glpi-dispatch.js` se refactorizó para compartir el manejo de sesión GLPI (`initSession`/`killSession`) entre la creación de tickets y de seguimientos vía un helper `withGlpiSession`.
- **Feature (Backend/Frontend) — Importación automática de tickets GLPI hacia la bitácora**:
  - Nueva sección "Importación entrante" en el panel de configuración GLPI (`/main/admin/glpi`, solo modo API): mapeo de entidades GLPI → cliente/log source de la bitácora, con tipo de entrada por defecto (**operativa** o **incidente**) configurable y activable por entidad; selector de usuario para registrar las entradas importadas; intervalo de sondeo configurable (5 minutos por defecto); botón "Sincronizar ahora" para forzar un ciclo sin esperar al scheduler.
  - `glpi-inbound-sync.js` (nuevo) corre cada minuto vía `node-cron` y, por cada entidad mapeada y habilitada, trae tickets nuevos (crea la entrada original) y seguimientos nuevos de tickets ya importados (crea una entrada adicional enlazada al mismo ticket, sin reescribir historial).
  - Nuevo modelo `GlpiTicketLink`: lleva el cursor de sincronización por ticket (`lastSyncedDateMod`) de forma independiente a `Entry`, porque un mismo ticket puede generar varias entradas a lo largo del tiempo.
  - **Anti-loop**: todo seguimiento que la bitácora escribe en GLPI lleva un comentario HTML invisible (`GLPI_SYNC_MARKER`); la importación entrante lo detecta y lo descarta, evitando que un push genere un pull que genere otro push.
  - Los IDs de campo de búsqueda de GLPI (`date_mod`, `entities_id`, `itilcategories_id`, etc.) se resuelven en caliente vía `listSearchOptions/:itemtype` en vez de hardcodearse, para que el sondeo funcione en distintas versiones de GLPI (9.x-11.x) sin ajustes manuales.
  - Nuevo endpoint `GET /api/glpi/entities` (lista las entidades reales de la instancia GLPI configurada, para poblar el mapeo sin tener que copiar IDs a mano) y `POST /api/glpi/inbound/run-now` (ejecuta un ciclo de importación inmediato).
  - **Paginación**: si una entidad tiene más de 50 tickets (o un ticket más de 50 seguimientos) modificados en una misma ventana de sondeo, el importador pagina automáticamente hasta un tope de seguridad (500) y, si aun así no alcanza a cubrir todo, retoma exactamente donde quedó en el siguiente ciclo en vez de saltarse silenciosamente lo que sobró.
  - `routes/glpi.js` se depuró: las rutas `GET`/`PUT` duplicadas entre `/` y `/config` (el router se monta dos veces, en `/api/glpi` y `/api/integrations/glpi`) ahora comparten un único handler.
- **Tests (Backend)**: 17 pruebas unitarias nuevas para la lógica pura de la importación (`resolveEntryType`, `stripHtml`, `buildImportedContent`, y el merge de mapeos `mergeEntityMappings`, que preserva el cursor de sondeo de las filas existentes al editarlas).
- **Alcance explícitamente fuera de esta versión**: overrides de tipo de entrada por categoría GLPI (el modelo ya lo soporta, falta el editor en la UI) y webhook nativo de GLPI 11 (la importación es por sondeo periódico; el webhook queda pendiente de validar contra una instancia GLPI 11 real).

---

## [v1.8.2] - 2026-08-18

### Bugfix: contactos eliminados del Directorio o del panel de Usuarios seguían apareciendo en Escalamiento (`/main/escalation/view`)

- **Bugfix (Backend) — Un contacto eliminado del directorio general, o un usuario interno eliminado/desactivado desde el panel de Usuarios, seguía apareciendo en las Líneas de Escalamiento de múltiples clientes**:
  - Causa raíz: `CatalogLogSource.escalationFlow` guarda una **copia denormalizada** (`name`/`tel`) del contacto elegido al configurar cada paso de escalamiento (incluyendo pasos tipo "pool"), en vez de una referencia al contacto. Los manejadores de borrado (`deleteDirectoryContact`, `DELETE /api/users/:id`, desactivación de usuario) solo eliminaban el registro de `DirectoryContact`/`User`, sin limpiar esas copias en `escalationFlow` de cada cliente.
  - Se agregó `removeContactFromEscalationFlows` (`backend/src/utils/directory-sync.js`) que recorre todos los clientes y quita la copia del contacto de los pasos tipo "pool" (`contacts[]`) y limpia `contactName`/`contactTel` en pasos únicos.
  - Se conectó en los cuatro caminos que pueden hacer desaparecer un contacto: borrado desde el Directorio general (`directoryContactController.js`), borrado de usuario interno y desactivación de usuario interno (`routes/users.js`), y la purga masiva de contactos de usuario obsoletos (`purgeStaleUserDirectoryContacts`, usada por los endpoints de sincronización administrativa del directorio).

---

## [v1.8.1] - 2026-08-17

### Ajuste de layout en filtros de Logs de Auditoría (`/main/audit-logs`)

- **Mejora (Frontend) — El campo "Rango de fechas" quedaba solo en su propia fila, ocupando un ancho excesivo para lo que necesitaba mostrar**: se reordenaron los filtros en dos filas — "Buscar" ahora ocupa su propia fila completa junto a los botones de acción (Ver guía rápida / Buscar / Limpiar), y "Categoría", "Usuario", "Nivel" y "Rango de fechas" se agrupan juntos en la fila siguiente, aprovechando mejor el espacio horizontal disponible.

---

## [v1.8.0] - 2026-08-17

### Rediseño de filtros en Logs de Auditoría (`/main/audit-logs`): rango de fechas con calendario, filtro por usuario y más espacio para búsqueda

- **Feature (Frontend) — Fecha/Hora en formato 24 horas**: la columna "Fecha/Hora" de la tabla de auditoría mostraba la hora en formato 12h (AM/PM); ahora se fuerza formato 24h (`hour12: false`) para lectura sin ambigüedad.
- **Feature (Frontend) — Selector de rango de fechas con calendario único**: se reemplazaron los campos separados "Fecha inicio" / "Fecha fin" (inputs nativos `type="date"`) por un único calendario Material (`mat-date-range-picker`), que siempre parte mostrando el mes actual y permite seleccionar el rango completo (día inicio y día fin) en una sola interacción, en vez de abrir dos selectores independientes.
- **Feature (Frontend) — Filtro por Usuario en vez de "Evento"**: se quitó el desplegable de "Evento" (listado crudo de nombres técnicos de evento) y se agregó un filtro "Usuario" que lista a las personas reales por nombre (`UserService.getUsersList()`), filtrando por su ID (`actor.userId`).
- **Feature (Frontend) — Más espacio para "Buscar", se retira "Slug complemento"**: el campo dedicado "Slug complemento" fue eliminado para dar más ancho al campo "Buscar"; el backend ya incluía `sourceId`/`source` (el slug del complemento) dentro de la búsqueda general por texto, por lo que no se perdió cobertura de búsqueda.
- **Bugfix (Backend) — El filtro de rango de fechas no devolvía resultados del día actual en zonas horarias detrás de UTC (ej. `America/Santiago`)**:
  - Causa raíz: `buildDateRange` (`backend/src/routes/audit-logs.js`) parseaba `endDate` (formato `YYYY-MM-DD`) como medianoche UTC y luego aplicaba `end.setHours(23, 59, 59, 999)` en **hora local** del servidor. En una zona con offset negativo respecto a UTC, esto retrocedía el `$lte` calculado a un instante *anterior* al `$gte` de inicio de día, dejando el rango vacío o incompleto.
  - Se cambió a `end.setUTCHours(23, 59, 59, 999)` para que el fin de día quede siempre en la misma referencia horaria (UTC) usada al construir el inicio del rango, garantizando que `$lte >= $gte` sin importar la zona horaria del servidor. Afecta tanto al listado (`GET /api/audit-logs`) como a la exportación (`GET /api/audit-logs/export`).

---

## [v1.7.2] - 2026-08-11

### Mejora visual en reporte impreso de "Personal en Teletrabajo y Apoyo" (`/main/escalation/view`)

- **Fix (Frontend) — La fecha de la semana ("Programación SOC: Semana del...") se veía muy pequeña y poco visible en el PDF impreso**:
  - Se aumentó el tamaño de fuente de 11px a 15px, se puso en negrita y se resaltó la etiqueta "Programación SOC:" en color índigo para que la fecha se note a simple vista.

---

## [v1.7.1] - 2026-08-07

### Bugfixes en Notificaciones de Turnos (`/main/admin/work-shifts`): período no se guardaba y área de clic desalineada en botones de tarjeta

- **Bugfix (Backend) — El "Período de turnos a notificar" (`targetPeriod`: semana actual / semana siguiente) no se persistía al crear ni editar una notificación**:
  - Causa raíz: `createNotificationSchedule` y `updateNotificationSchedule` (`escalationController.js`) no leían `targetPeriod` desde el body de la petición, por lo que toda notificación nueva quedaba forzada al valor por defecto del esquema (`current_week`) y editar una notificación existente para cambiar el período no tenía ningún efecto persistente.
  - El envío programado (cron de los viernes) y el envío de prueba vía notificación guardada sí leían correctamente `targetPeriod` desde la base de datos; el dato simplemente nunca llegaba a guardarse, provocando que se enviara siempre la semana actual aunque el usuario seleccionara "Semana siguiente (próxima semana)".
  - Se agregó `targetPeriod` a la desestructuración y al payload de creación/actualización en ambos controladores.
- **Bugfix (Frontend) — Área de clic/hover desalineada ("corrida") entre los botones Editar y Eliminar de cada tarjeta de notificación**:
  - Causa raíz: los botones `mat-icon-button` se redujeron visualmente a 30px mediante estilos en línea, pero Angular Material conserva un touch target invisible de 48x48 centrado en el botón. Con solo 4px de separación entre "Editar" y "Eliminar", esos touch targets se solapaban, haciendo que el círculo de hover/ripple apareciera desplazado hacia el ícono vecino y que el clic pudiera activar el botón equivocado.
  - Se ajustó el touch target de Material al tamaño real del botón (`.schedule-item-actions` en `work-shifts-admin.component.scss`) y se aumentó la separación entre botones de 4px a 10px.

---

## [v1.7.00] - 2026-07-30

### Rediseño de "Personal en Teletrabajo y Apoyo" como grilla semanal (Lun-Vie) con íconos por día

- se realiza un cambio en la visualización de  del calendario, se realiza un calendario  diario  y mejora en la facilidad de la visualizacion.

## [v1.6.25] - 2026-07-29

### Rediseño de "Personal en Teletrabajo y Apoyo" como grilla semanal (Lun-Vie) con íconos por día, corrección del bug de asignaciones ocultas y PDF con íconos reales

- **Bugfix (Frontend) — Solo se mostraba 1 asignación por analista aunque tuviera varios días distintos en la semana (`/main/escalation/simple`, pestaña "Turnos SOC")**:
  - Causa raíz: `loadTeleworkStaff()` colapsaba todas las asignaciones de la semana de una persona en una sola "mejor" asignación por prioridad, por lo que un analista con, por ejemplo, teletrabajo el lunes y trámite médico el jueves solo mostraba uno de los dos estados.
  - Se reemplazó la tabla de una fila por persona por una **grilla semanal día por día**: cada celda resuelve independientemente el estado activo ese día específico (`buildTeleworkMatrix` / `computeMatrixRows`), permitiendo ver correctamente estados distintos en días distintos para la misma persona.
- **Nueva Grilla Semanal de Teletrabajo, Capacitación, Vacaciones, Licencias y Trámites Médicos**:
  - Columnas de Lunes a Viernes con ícono grande por estado (🏠 Teletrabajo, 🎓 Charla/Capacitación, 🏖️ Vacaciones, 🩹 Licencia Médica, 🏥 Trámite Médico) y celda en blanco para "En Oficina", con `matTooltip` mostrando el detalle de fecha/hora al pasar el mouse.
  - En la semana en curso, la grilla se recorta automáticamente desde el día actual en adelante (si se revisa un miércoles, se ven Miércoles-Viernes); al navegar a otra semana con los controles ya existentes, se ve completa.
  - El nombre queda con el cargo debajo en tamaño reducido (se removieron las columnas separadas de Contacto y Cargo para dar más espacio a los días); encabezados de día agrandados para mejor legibilidad.
  - El roster de esta grilla incluye únicamente usuarios internos del sistema; se excluyeron las asignaciones a contactos externos del Directorio de Escalación (`externalPersonId`), que no representan personal de la bitácora.
- **Reporte Impreso (PDF) Rediseñado (`printSection`)**:
  - La impresión ahora **siempre muestra la semana completa** (Lunes a Viernes), independiente de qué días se recortaron en pantalla.
  - Los íconos de estado se imprimen como íconos reales de Material Icons (cargando la fuente vía Google Fonts en la ventana de impresión y esperando `document.fonts.ready` antes de imprimir), en vez de la abreviación de texto usada previamente por falta de la fuente en el documento emergente.
  - Cada ícono incluye debajo una etiqueta de texto legible con el nombre del estado (Teletrabajo, Vacaciones, etc.), además de la leyenda general al pie de la tabla.
  - El encabezado y el rango de semana del PDF se generan directamente desde los datos del componente en vez de clonar el DOM de pantalla, evitando desincronizaciones entre lo mostrado en pantalla y lo impreso.
- **Corrección de bug visual de layout**: se removió un `display: flex` aplicado por error a celdas `<th>`/`<td>` de la grilla, que rompía su participación en la tabla HTML y hacía que los encabezados de día se apilaran verticalmente en vez de alinearse en fila.

---

## [v1.6.24] - 2026-07-22

### Bugfix crítico en Ventanas de Mantenimiento (error 400 al guardar), selector de cliente afectado y mejoras de UX en fecha/hora

- **Bugfix (Backend/Frontend) — Error 400 al registrar un Mantenimiento (`/main/escalation/view`, pestaña "Mantenimientos")**:
  - Causa raíz: el modelo `ClientEscalationRule` exigía `clientId` obligatorio, pero el formulario "Nuevo Mantenimiento" no tenía ningún campo para seleccionar cliente, por lo que Mongoose rechazaba siempre la creación/edición con un 400.
  - Se volvió opcional `clientId` en `ClientEscalationRule.js` (`null` ahora representa un mantenimiento **global**, aplicable a todos los clientes).
  - `evaluateClientAlert` (`clientAlertController.js`) fue ajustado para incluir también reglas de mantenimiento globales (`clientId: null`) al evaluar cualquier cliente, además de la regla específica del cliente.
  - Se agregaron validaciones explícitas de título y mensaje obligatorios en `createMaintenanceRule`/`updateMaintenanceRule` para devolver errores 400 legibles en vez de un error genérico de Mongoose.
- **Nuevo campo "Cliente Afectado" en el formulario de Mantenimientos**:
  - Selector con la opción "Todos los clientes" (mantenimiento global) o un cliente específico del catálogo.
  - Nueva columna "Cliente Afectado" en la tabla de mantenimientos registrados para visualizar el alcance de cada ventana.
- **Mejora de UX en Fecha/Hora de Inicio y Finalización**:
  - Reemplazo del campo único `datetime-local` (difícil de completar manualmente) por un selector de **Fecha** con calendario (`mat-datepicker`) más un campo de **Hora** independiente, siguiendo el mismo patrón ya usado en el módulo de Turnos SOC.
  - Validación en el frontend que impide guardar si la Fecha/Hora de Finalización es anterior o igual a la de Inicio.
- **Clarificación del checkbox "Activo e Inmediato" → renombrado a "Habilitado"**:
  - Se agregó un texto explicativo indicando que el checkbox solo enciende/apaga la regla manualmente y que la alerta de mantenimiento únicamente se muestra dentro del rango de Fecha/Hora configurado (eliminando la ambigüedad de si se activaba "de inmediato" al marcarlo).

---

## [v1.6.23] - 2026-07-20

### Optimización de estabilidad en logs de auditoría, prevención de falsos positivos en checklists y trazabilidad de acciones críticas de usuarios (edición/eliminación de entradas y turnos)

- **Prevención de falsos positivos en Checklist (Frontend)**:
  - Implementación de un retardo de 3 segundos antes de disparar el evento de auditoría `checklist.opened` en `ChecklistComponent`. Si el usuario navega a otra sección en menos de 3 segundos, se limpia el temporizador y no se registra apertura ni abandono (`checklist.abandoned`), eliminando falsos logs automáticos generados por el enrutamiento por defecto.
- **Reducción de ruido en Auditoría de Complementos (Backend & Frontend)**:
  - Remoción del registro de auditoría automático (`complement.list.view`) en el endpoint de consulta de complementos activos `GET /active`. Esto previene la generación masiva de registros a nombre del usuario en cada recarga del layout principal de la aplicación.
  - Ajuste en el formateo de logs de complementos sin identificador en el frontend para evitar mostrar la cadena `🧩 [desconocido] Evento de complemento` en el historial.
- **Trazabilidad de Acciones Críticas de Usuario (Backend)**:
  - Adición de auditoría a la actualización y eliminación de entradas de la bitácora (`PUT /api/entries/:id` y `DELETE /api/entries/:id`) mediante los eventos `'entry.update'` y `'entry.delete'`.
  - Implementación de auditoría para la creación (`workshift.create`), actualización (`workshift.update`), eliminación (`workshift.delete`) y reordenamiento (`workshift.reorder`) de turnos de trabajo en `routes/work-shifts.js`.
- **Ajustes de visualización y formateo de SMTP (Frontend)**:
  - Formateo dedicado para eventos de configuración de SMTP (`smtp.config.save.*`) para evitar que se confundan visualmente con envíos de correo en el panel de logs de auditoría.

---

## [v1.6.22] - 2026-07-14

### Reestructuración de tabla de impresión física en columnas separadas (Día y Situación), remoción de columnas de contacto/Hoy, subtítulo de fechas dinámico, optimización de emails de turnos, robustez en backups (solución a 502 Bad Gateway) y corrección de RangeError en scheduler

- **Módulo de Impresión Premium de Teletrabajo (`/main/escalation/simple`)**:
  - **División de Columnas de Situación:** Implementación de procesamiento dinámico del DOM en memoria (`tempDiv`) para insertar una nueva columna física "Día / Asignación" antes de la columna "Situación" en la versión de impresión.
  - **Destaque de Día a 15px:** Incremento a tamaño grande y vistoso del día de la semana y fecha (`15px` en negrita extra `800` y color negro puro) con el horario detallado abajo en tamaño pequeño (`11.5px`), optimizando el espacio horizontal en el PDF.
  - **Ocultamiento de Datos de Contacto y Spacer:** Remoción absoluta por reglas de impresión CSS de las columnas de Email, Teléfono, la columna Spacer de Hoy vertical izquierda y los badges individuales de Hoy en los nombres para garantizar confidencialidad y limpieza visual.
  - **Redistribución de Anchos (Nombre a 32%, Cargo a 16%, Día/Asignación a 34%, Situación a 18%):** Configuración al 100% de la hoja Carta/A4 para un aprovechamiento máximo de la página sin saltos ni recortes feos.
  - **Cálculo de Semana Dinámico en Subtítulo:** Lógica en JavaScript para determinar las fechas de inicio (lunes) y término (domingo) de la semana en curso de forma dinámica, inyectando el rango completo en el subtítulo del reporte de impresión.
  - **Remoción de Encabezados/Pies de Página Nativos:** Configuración de `@page { margin: 0 !important; }` para inhabilitar títulos y URLs automáticos del navegador, usando un padding simulado en el body para el margen de la página.
  - **Fix de Ligandos en Iconos de Material:** Inhabilitación física de iconos (`mat-icon`, `[role="img"]`) a tamaño cero y color transparente para prevenir la renderización literal de ligandos de texto del material design (como `date_range` o `school`).
- **Módulo de Notificación de Turnos (Backend)**:
  - **Rediseño de Email de Escalación:** Modificación de `escalationSchedule.js` para incrementar el ancho de la plantilla de correo a **880px** y elevar el tamaño y contraste de las fuentes para permitir una lectura óptima y fluida de los analistas de turno en cualquier cliente de correo.
  - **Bugfix del Scheduler (RangeError de V8 Intl):** Corrección del error en `escalationScheduleScheduler.js` donde el uso de la opción inválida `weekday: 'numeric'` en `toLocaleDateString` provocaba un RangeError en entornos Alpine Linux, bloqueando silenciosamente la ejecución recurrente de turnos cada minuto. Se reemplazó por la extracción de día mediante un objeto Date local (`santiagoDate`) basado en `toLocaleString` con timeZone.
- **Módulo de Respaldos de Base de Datos (MongoDB)**:
  - **Actualización del Manifiesto de Backups:** Inclusión de los nuevos modelos operacionales (`ShiftNotificationSchedule`, `ShiftReminder`, `ApiKey`, `AvisoLog`, `CustomFont`, y `ReportHistory`) en `backup-manifest.js` para garantizar un respaldo del 100% del estado del sistema.
  - **Bugfix de 502 Bad Gateway en Creación de Backup (`/api/backup/create`):** Adición de captura de error en el stream de escritura (`output.on('error', reject)`) para evitar que fallas del disco (ej: falta de espacio o problemas de permisos de escritura) lancen excepciones globales no controladas (`Unhandled 'error' event`) que crasheaban el backend e impedían a Nginx obtener respuesta.
  - **Logs de Trazabilidad:** Inyección de logs informativos detallados para diagnosticar el estado del proceso de backup paso a paso (base de datos temporal, compresión y finalización).
- **Entorno de Contenedores (Docker / Nginx)**:
  - **Compatibilidad y Estabilidad de Producción:** Reversión de la imagen base del frontend a `nginx:alpine` para garantizar compatibilidad absoluta de permisos y usuarios no-root (`USER nginx`) con el entorno de producción en Portainer.

---

## [v1.6.21] - 2026-07-13

### Filtros avanzados en búsqueda de entradas, exportación no paginada a CSV, corrección de cifrado en el directorio y reparación del envío de correos SMTP

- **Mejoras en Búsqueda de Entradas (`/main/all-entries`)**:
  - Incorporación de un selector de rango predefinido de fechas (3, 7, 15, 30, 60, 90 días, cualquier fecha y rango personalizado).
  - Implementación de controles interactivos condicionales para "Fecha desde" y "Fecha hasta" utilizando clics en calendarios cuando se escoge la opción de rango personalizado.
  - Adición de un selector de analista para acotar las entradas de la bitácora según analistas específicos.
  - Implementación de un botón interactivo "Descargar CSV" para exportar el reporte filtrado en tiempo real.
- **Exportación a CSV en el Backend**:
  - Creación del endpoint `/api/entries/export` que recopila, une (mediante `$unionWith` para checklists de turno) y entrega el reporte completo de entradas.
  - Soporte de descarga UTF-8 con prefijo BOM (`\uFEFF`) para compatibilidad directa y sin problemas de codificación al abrir con Microsoft Excel.
  - Registro automático del evento de exportación en la bitácora de auditoría (`entry.export`).
- **Bugfix de Doble Cifrado en el Directorio Global de Contactos (`/main/escalation/directory`)**:
  - Corrección del error que provocaba la visualización de datos cifrados con hashes / dos puntos (`:`) para usuarios internos del SOC.
  - Modificación de la función de cifrado (`encrypt`) en `encryption.js` para evitar encriptar cadenas que ya se encuentran cifradas bajo el esquema AES-256-GCM o legacy.
  - Ejecución de un script de migración nativa (`fix-double-encryption.js`) que analizó las colecciones de base de datos `directorycontacts` y `contacts`, corrigiendo exitosamente 13 registros de emails y teléfonos con doble cifrado de vuelta a cifrado simple descifrable.
- **Bugfix en el Módulo de Notificaciones y Envío de Correos Automáticos (SMTP)**:
  - Corrección de un error de alcance (`ReferenceError: subject/config is not defined`) en el bloque `catch` de la función `sendEscalationInternalReminderEmail` de `routes/smtp.js`.
  - Corrección de la importación del logger en `smtp.js` para resolver el error `TypeError: logger.error is not a function`.
  - Implementación de un resolvedor DNS personalizado (`lookup` con `family: 4`) en todas las instancias de Nodemailer para evitar errores de red inalcanzable (`ENETUNREACH`) asociados a la resolución IPv6 de Office 365.
  - Integración del helper centralizado `resolveTransportSecurityOptions` en las notificaciones automáticas en segundo plano (`sendChecklistEmail`, `sendChecklistAlertEmail` y `sendEscalationInternalReminderEmail`) para configurar correctamente STARTTLS (puerto 587) en vez de activar ciegamente TLS directo (`secure: true`).

---

## [v1.6.20] - 2026-07-09

### API Keys robustas, logs de auditoría en tiempo real, renderizador de MJML y envío SMTP de incidentes

- **Módulo de Gestión de API Keys**:
  - Panel administrativo completo con encriptación hash SHA-256 de credenciales y asignación selectiva de permisos (scopes) para integraciones externas (SOAR, Syslog parsers, etc.).
- **Auditoría de Consumo de API**:
  - Registro no bloqueante de logs de acceso en tiempo real (IP, método, endpoint, estado HTTP, fecha, clave consumida) con paginación interactiva en el panel del SOC.
- **API Externa de Incidentes y SMTP**:
  - Exposición de `/api/v1/templates/render` para procesamiento de plantillas MJML con soporte opcional para envío automático de alertas por correo mediante el SMTP del SOC pasándole `"sendEmail": true`. Se inyecta automáticamente el logo de Orion (`Sharp-processed`) y se autocompletan los campos de incidentes (ofensa, ticket, criticidad) provistos en el JSON.
- **Visualización de Logs de Auditoría Extendida**:
  - Diálogo detallado `AuditLogDetailDialogComponent` para leer logs extensos y metadatos JSON completos sin truncado.
  - Botón interactivo de expansión rápida en hover de la celda de detalle del log.
  - Funcionalidad de copiado rápido al portapapeles del objeto JSON de metadatos del evento.
- **Manuales de Integración y Postman**:
  - Creación del manual detallado de la API externa e incrustación de un panel interactivo paso a paso de uso con Postman y ejemplos de JSON Payload en el frontend del SOC.
- **Flujo de Correos y Servicios Estructurados**:
  - Reemplazo de las tablas planas gigantes de servicios y contactos por una interfaz compacta unificada bajo un único selector central de cliente.
  - Rediseño visual de los **Servicios de Escalación** del cliente en formato de chips interactivos con botones de borrado discreto.
  - Diseño de tarjetas de servicio independientes que agrupan los contactos asignados (PARA / CC).
  - Pre-rellenado automático e inteligente de cliente y servicio al agregar nuevos registros desde el panel contextual del cliente seleccionado.

---

## [v1.6.19] - 2026-07-07

### Mantenimiento de Contactos y Directorio Centralizado

- **Limpieza de Contactos obsoletos**:
  - Limpieza automática de contactos obsoletos en el directorio centralizado de contactos.
  - Pruebas y validaciones automáticas para el borrado de contactos de usuarios.

---

## [v1.6.18] - 2026-07-06

### Acordeón de Meses, Visibilidad Administrativa Completa, Lógica de Escalación Simple y Corrección de Zona Horaria

- **Acordeón de Meses e Interactividad**:
  - Implementación de un acordeón colapsable por mes para las pestañas "Próximo" y "Pasado" en `work-shifts-admin.component.ts` y `work-shifts-admin.component.html`.
  - Los meses aparecen colapsados por defecto para optimizar espacio en pantalla.
  - Incorporación de botones de control superior rápido para "Expandir todos los meses" y "Colapsar todos los meses".
  - Checkbox en el encabezado mensual que permite la selección masiva de asignaciones para un borrado rápido.
  - Diseño de celdas ultra compactas y clase `.toggle-month-btn` con `inline-flex` en `work-shifts-admin.component.scss` para centrar milimétricamente el icono de flechita y prevenir falsos clics.
  - Restricción del acordeón a la pestaña "En Curso" (se visualiza en su formato plano original).
- **Visibilidad Completa de Turnos**:
  - Remoción del filtro de prioridades restrictivas `resolverCondicionVisible` en la consulta administrativa de asignaciones en `work-shifts-admin.component.ts`. Ahora el administrador visualiza la totalidad de los turnos registrados (capacitaciones, trámites médicos, vacaciones, licencias médicas, teletrabajos) sin que se oculten por solapamientos.
- **Mejoras en Vista Simple de Escalación**:
  - Modificación de `loadTeleworkStaff` en `escalation-simple.component.ts` para consultar la lista de todos los usuarios del sistema. Los analistas activos que no posean turnos especiales asignados en la semana se listan automáticamente en el estado "En Oficina" por defecto.
  - Priorización en el procesamiento de turnos de "Charla/Capacitación (OL)" y "Teletrabajo (TELEWORK)" sobre guardias regulares de oficina para evitar que se pisen visualmente.
- **Corrección de Huso Horario en Scheduler**:
  - Actualización del planificador en `escalationScheduleScheduler.js` forzando el huso horario oficial chileno `America/Santiago` al calcular la hora (`currentTime`), día de la semana (`currentDay`), día del mes y al comparar el último envío diario (`alreadySentToday`), inmunizando el sistema ante la zona horaria UTC del servidor de backend.

## [v1.6.17] - 2026-07-03

### Personalización de Temas de Login por Usuario y Nuevos Temas Retro (Windows 3.11 y Unix Terminal 1989)

- **Selección de Temas de Login por Usuario**:
  - Se agregó el campo `preferredLoginTheme` en el esquema de Mongoose `User.js` de MongoDB y se expuso en la API de perfil (`PUT /api/users/me`) y autenticación (`POST /login`, `/mfa/authenticate`, `/sso/google`, `/sso/microsoft`).
  - Se integró un selector de temas flotante y premium (glassmorphism en SCSS/HTML) en la pantalla de login que permite alternar los temas en caliente y los almacena localmente (`localStorage`).
  - Se añadió la opción de personalización en la vista del Perfil del Analista (`profile.component.html` y TS) para persistir la preferencia en la base de datos de cada cuenta.
  - Refactorización de la lógica en `login.component.ts` para separar la inicialización y detención de animaciones y recursos específicos (Matrix canvas, glitches CRT, relojes) y evitar fugas de memoria o superposición de elementos al cambiar de tema en caliente.
- **Tema Windows 3.11 (Retro)**:
  - Nuevo diseño de inicio de sesión inspirado en Windows for Workgroups v3.11.
  - Implementación de un fondo verde azulado (Teal `#008080`), una ventana inactiva simulando el **Program Manager** de fondo y una ventana de diálogo activa **Welcome to Windows 3.11** en primer plano.
  - Creación del archivo de estilos `login-win311.scss` con tipografía monoespaciada, cajas grises tridimensionales biseladas en 3D clásico, botones clásicos de relieve e inputs hundidos.
  - Adaptación de los flujos de recuperación de contraseña y MFA bajo la misma estética de diálogos Clásicos de Windows 3.x.
- **Tema Unix Terminal (1989 - Retro CLI)**:
  - Nuevo diseño visual inspirado en la consola CLI plana clásica de Unix/Linux a finales de los 80s (Unix System V Release 3.1).
  - Implementación de un fondo negro puro y tipografía pixelada en fósforo ámbar (naranja retro) de gran luminosidad y legibilidad.
  - Técnica de **Input Espejo**: Se desarrolló un input real transparente que se posiciona de forma absoluta por encima del prompt, mientras que un span dinámico de texto espejo renderiza las letras escritas y desplaza matemáticamente de izquierda a derecha el cursor de bloque parpadeante retro (`_`).
  - Integración de contraseñas enmascaradas con asteriscos dinámicos que se expanden a medida que se tipea para mantener el cursor en la posición exacta.
  - Incorporación de un reloj de consola en tiempo real (`Console Time`) que se actualiza cada segundo y mantiene fijado el año 1989 para conservar la fidelidad de la experiencia retro.
- **Integraciones de Administración y Branding**:
  - Modificación de `AppConfig.js` y `LogoComponent` para soportar las nuevas opciones `win311` y `unix89` en la configuración general del branding que define el administrador por defecto.
  - Soporte e integración de las opciones en el panel de configuración de apariencia del administrador (`AdminAppearanceComponent`).

## [v1.6.16] - 2026-06-30

### Securización de Consola F12, Trazabilidad de Fallos de Checklist y Solución a Bloqueo Consecutivo

- **Securización Preventiva de Consola F12 en Producción**:
  - Silenciamiento automático de logs informativos (`console.log`, `console.info`, `console.debug`, etc.) en entornos productivos (`NODE_ENV=production`) para mitigar riesgos de fuga de información de usuarios, roles y payloads de checklists.
  - Decorador seguro para `console.error` que estructura los errores con metadatos útiles (timestamp, URL de falla, stack trace) y elimina preventivamente valores sensibles (como tokens o contraseñas) mediante patrones regex.
  - Carga temprana mediante inicialización en `main.ts` antes de instanciar Angular.
- **Auditoría Enriquecida de Checklist en el Servidor**:
  - Registro en la colección `AuditLog` de todas las validaciones de negocio fallidas al enviar checklists (servicios obligatorios omitidos, observaciones faltantes para estados en rojo, consecutividad bloqueada o cooldown no cumplido), así como de los errores 500 del servidor.
  - Humanización avanzada en la interfaz de usuario del SOC de estos nuevos eventos de fallo (`shiftcheck.submit.fail`, `shiftcheck.block.consecutive`, `shiftcheck.block.cooldown`), mostrando descripciones claras de los errores en el panel de auditoría.
- **Corrección de Bloqueo Inesperado de Checklists por Consecutividad (Bug de Usuarios Nuevos)**:
  - Modificación en la consulta del backend para restringir la validación de consecutivos (`inicio`/`cierre` alternados) a una ventana temporal de las últimas 18 horas.
  - Esto evita colisiones con checklists obsoletos de días pasados y resuelve de manera definitiva el bloqueo a usuarios nuevos en horarios no configurados (donde el turno se evaluaba como `null` y chocaba con registros vacíos históricos de otros analistas).
- **Corrección de Fallo de Construcción de Docker (BuildKit overlayfs)**:
  - Creación del archivo `.dockerignore` global en la raíz del proyecto para asegurar la exclusión del `node_modules` local del host (y otros directorios temporales de compilación) durante compilaciones con contexto general en Portainer/Compose.
  - Eliminación de la regla de exclusión de `.dockerignore` en el `.gitignore` de la raíz para permitir el control de versiones y distribución correcta de esta exclusión.

## [v1.6.15] - 2026-06-29

### Gestión Avanzada de Turnos, Cobertura N2, Pausas por Vacaciones y Borrado Masivo Seguro

- **Validación Inclusiva de Solapamientos**:
  - Se modificaron los operadores de colisión de turnos a inclusivos (`$lte` y `$gte` en backend, y `<=` y `>=` en frontend) para evitar superposiciones no detectadas en los límites de inicio/término de las asignaciones de guardia.
- **Pausa Automática por Vacaciones**:
  - Se añadió el campo `pausedByVacationId` en el esquema de Mongoose `ShiftAssignment` con su respectivo índice.
  - Al registrar o editar asignaciones de vacaciones (`ROLE_VACATION`), el sistema ahora pausa automáticamente las asignaciones regulares de menor jerarquía solapadas en lugar de eliminarlas físicamente, manteniendo la integridad del calendario.
- **Reactivación Automática de Turnos**:
  - Se implementaron restauraciones encadenadas al eliminar o modificar ausencias (vacaciones o licencias médicas), devolviendo los turnos previamente pausados a su estado activo (`isPaused: false`).
- **Borrado Masivo de Asignaciones**:
  - Nuevo endpoint `POST /api/escalation/admin/assignments/bulk-delete` en el backend.
  - Modificación de la UI del administrador con checkboxes de selección múltiple e incorporación de la acción de borrado masivo "Borrar Seleccionados (N)" con confirmación explícitamente.
- **Rotación y Retención de Backups por Cantidad**:
  - Se añadió el campo `localRetentionCount` al esquema de `backupConfig` en `AppConfig.js` para retención por cantidad máxima de respaldos (por defecto 10).
  - Se reescribió `cleanupOldLocalBackups()` en `backup-scheduler.js` para ordenar cronológicamente los backups de más nuevo a más antiguo y realizar la purga física de aquellos que excedan la cantidad máxima configurada, complementando la limpieza temporal por días de retención y previniendo el consumo excesivo de disco en el servidor.
- **Correcciones en Reporte y Envío de Correos Automáticos**:
  - **Múltiples Turnos por Analista**: Se eliminó la deduplicación del mapa `latestAssignmentByRole` en `sendEscalationScheduleInternal`, garantizando que si un analista tiene varios turnos de teletrabajo en la misma semana (ej. Miércoles y Viernes), aparezcan todos correctamente.
  - **Alineación de Periodo Semanal**: Se ajustó el periodo de cálculo semanal de Guardia de lunes 09:00 a lunes subsiguiente 08:59:59. Esto evita que turnos ya finalizados (ej. que terminen el lunes a las 08:59) se listen erróneamente en el reporte de la semana entrante que inicia a las 09:00.
  - **Protección de Privacidad de Ausencias**: Se implementó una exclusión automática para evitar que personas con licencias médicas o vacaciones activas figuren en los reportes de correos de guardia operativos o generales.
  - **Reporte Selectivo de Ausencias**: Se adaptó el filtro del correo de modo que, si el reporte fue configurado explícitamente para notificar "Vacaciones" o "Licencias Médicas" (ej: "Activos Fuera de la Oficina"), la interfaz sí incluya de manera oportuna dichos registros en el cuerpo del correo.
- **Identificación Visual por Colores en Panel**:
  - **Colores Llamativos**: Se implementó el método `getRoleBadgeStyle()` en el frontend que pinta con colores vivos y de alto contraste las distintas condiciones: **Rojo vivo** para Licencia Médica, **Naranja brillante** para Vacaciones, **Verde** para Teletrabajo y **Púrpura** para Trámite Médico, facilitando la identificación visual de las novedades en el panel de administrador.
- **Control Selectivo de Especialista TI (TI)**:
  - Se separó el rol `TI` (Especialista TI) del filtro "Guardia" en la UI de configuraciones, permitiendo al administrador elegir si desea o no informar este rol externo en los reportes de guardia.
  - Por defecto, el checkbox de "Especialista TI" en los formularios de notificaciones se inicializa apagado.
  - Se modificó la migración de datos legacy y se incorporó una rutina de limpieza automática que remueve el rol `TI` del schedule predeterminado "Envío General de Guardia".
- **Listado Semanal de Teletrabajo**:
  - Corrección en `loadTeleworkStaff()` en el frontend para evitar que las ausencias futuras de un analista bloqueen incorrectamente la visualización de su teletrabajo de la semana en curso.
- **Rediseño UI/UX de Asignaciones por Ciclos y Coberturas**:
  - **Pestañas de Ciclo de Vida**: Estructuración del listado en tres pestañas separadas según estado (`En Curso`, `Próximo` y `Pasado`) para focalizar la visualización y reducir la carga cognitiva del administrador.
  - **Consolidación Inteligente (Acordeones)**: Agrupación en el frontend de registros consecutivos del mismo analista (ej. múltiples filas individuales de teletrabajo) en un único acordeón expandible/colapsable con los límites del periodo consolidado, sin alterar los datos del backend.
  - **Enlace de Cobertura N2**: Si se presenta un turno de ausencia (Licencia médica o Vacación), la interfaz escanea y acopla visualmente una sub-fila de nivel secundario con la información del analista asignado en paralelo para el reemplazo en modo `N2`.
  - **Alertas de Guardia Descubierta**: Visualización destacada en rojo de alertas críticas de cobertura en caso de que una ausencia carezca de un reemplazo N2 activo en la misma franja horaria.
- **Optimización de Visualización Histórica**:
  - Limitación de la cantidad de registros históricos pasados a un máximo de 4 en la vista principal de `/main/admin/work-shifts` para mantener la interfaz de usuario limpia y enfocada en lo operacional actual y próximo.

## [v1.6.14] - 2026-06-26

### Corrección de Importación de CSV y Gestión de Solapamiento de Turnos

- **Importación Robusta de CSV de Turnos**:
  - Se optimizó el parseador de CSV en el backend para omitir correctamente aquellas líneas explicativas o comentarios que vienen envueltos en comillas dobles (por ejemplo, `"# Columna ""condicion"": ..."`), resolviendo el error `400 Bad Request` al cargar plantillas modificadas.
- **Sobrescritura Automática de Turnos en Conflicto**:
  - Se modificó la validación de colisiones de turnos para evaluar solapamientos de tiempo reales (usando operadores `$lt` y `$gt`) en lugar de coincidencias exactas de fechas.
  - Al registrar o importar asignaciones, el sistema ahora sobrescribe/actualiza automáticamente el registro conflictivo del mismo rol exclusivo en el mismo período, eliminando la duplicación en la base de datos.
- **Mejoras Visuales y de UX en la Gestión de Turnos**:
  - Se añadió un contenedor con scroll vertical de altura máxima (`max-height: 380px`) en las listas de proximidad ("Próximos Turnos a Iniciar" y "Turnos Próximos a Terminar") en la pantalla de administración para evitar que la UI se extienda innecesariamente.
  - Se solucionó un bug en el tooltip de conflictos visuales en el frontend donde no se mostraba el nombre del analista en conflicto por una variable local no definida.
  - **Alineación de Botones de Acciones**: Se corrigió el centrado geométrico estricto del elemento `mat-icon` dentro de los botones de acción de la tabla (`mat-icon-button`), alineando correctamente el círculo de hover y ripple sobre el icono. Se incrementó la separación (`gap: 12px`) entre los botones de "Editar" y "Eliminar" para prevenir pulsaciones accidentales de eliminación.

## [v1.6.13] - 2026-06-26

### Mejora en Automatización de Turnos, Formato de Correo Dinámico y Condición de Trámite Médico

- **Nueva Condición de Asignación: "Trámite Médico" (`MEDICAL_APPOINTMENT`)**:
  - Incorporada en el backend en los modelos `ShiftAssignment` y `ShiftNotificationSchedule`.
  - Integrada con comportamiento no exclusivo para coexistir con guardias normales sin reemplazo destructivo, manteniendo la independencia de la "Licencia médica" (`MEDICAL_LEAVE`) y su lógica compleja.
  - Soportada en el parser de importación/plantilla CSV de turnos mapeando `"Trámite Médico"`.
- **Sección Interactiva de Correo de Prueba**:
  - Añadida sección `🧪 Probar Envío de Correo` en el panel de control de turnos (`/main/admin/work-shifts`).
  - Permite disparar inmediatamente el envío de prueba a cualquier destinatario sin guardar la configuración en BD y sin alterar `lastSentAt`.
  - El frontend envía temporalmente el nombre y la selección de roles en tiempo real para que la prueba refleje exactamente el formulario en pantalla.
- **Rediseño del Formato de Correo de Turnos**:
  - **Cabecera Dinámica**: Se eliminó la repetición del nombre de la notificación en el encabezado superior derecho. Ahora se calcula una etiqueta de categorías agrupando los roles tradicionales en `"GUARDIA"` y el resto en sus nombres específicos (`TELETRABAJO`, `VACACIONES`, `LICENCIA MÉDICA`, `TRÁMITE MÉDICO`, `CHARLA/CAPACITACIÓN`) separados por `" / "`. Muestra `"CALENDARIO"` si no hay filtro activo.
  - **Badges de Asignación**: Se reemplazaron los badges de estado temporal `"EN TURNO"` / `"PRÓXIMO"` por badges dinámicos con el concepto real en el que estará el analista esa semana, implementando colores premium específicos (Verde para guardias, Azul para teletrabajo, Marrón para capacitaciones, Naranja para vacaciones, Rojo para licencias médicas y Púrpura para trámites médicos).
- **Mejoras Visuales y UX en Frontend**:
  - Iconos diferenciados para teletrabajo (`home`), charla (`school` 🎓), licencia médica (`healing` 🩹) y trámite médico (`local_hospital` 🏥).
  - Corregido el solapamiento visual e interferencia de clics (hitboxes) entre los botones "Modificar" y "Eliminar" en la tabla de asignaciones de turnos.

## [v1.6.12] - 2026-06-23

### Auto-Población de Empresa para Usuarios Internos desde Cliente Interno Configurado

- **Lógica de Sincronización Mejorada**: Se actualizó la función `syncUserAsDirectoryInternal()` en la ruta de usuarios para:
  - Obtener el `defaultLogSourceId` configurado en AppConfig (cliente/LogSource por defecto asignado en `/main/logo`).
  - Buscar el CatalogLogSource correspondiente y extraer su nombre (ej: "Orion", "Delta", "BeyondTrust").
  - Incluir automáticamente ese nombre como la empresa en la sincronización al DirectoryContact.
  - Esto sincroniza la información del cliente interno ya configurado en `/main/admin/catalogs` sin requerir campo adicional.
- **Integración Transparente**: Aprovecha la jerarquía existente:
  - Admin configura cliente interno en `/main/admin/catalogs` con `isInternal: true`
  - Asigna ese cliente como "Cliente / LogSource por Defecto" en `/main/logo`
  - Todos los usuarios internos creados/editados heredan automáticamente la empresa del cliente asignado
- **Sincronización Retroactiva desde Directorio**: Se añadió un flujo de re-sincronización para usuarios internos existentes.
  - Nuevo endpoint backend: `POST /api/directory/sync-users-to-directory`.
  - El botón **"Sincronizar y consolidar"** ahora ejecuta también esta etapa para empujar usuarios internos al directorio con la empresa vigente del cliente por defecto.
  - Esto corrige casos donde contactos internos antiguos quedaban con `EMPRESA` vacía (`-`) aun teniendo catálogos y branding correctamente configurados.
- **Nueva Condición Operativa OL (Charla/Capacitación)**:
  - Se agregó `OL` como condición válida de asignación en backend y frontend.
  - Se incorporó en formularios/filtros de asignación y en plantilla/importación CSV de turnos.
  - En la sección **🏡 Personal en Teletrabajo y Apoyo** se muestra con estado específico de capacitación/charla, indicando que la persona está fuera de oficina.
- **Beneficios**:
  - Single source of truth: solo un lugar donde vive la configuración (catálogos).
  - Sincronización automática sin campos adicionales.
  - Coherencia: usuarios siempre reflejan el cliente/empresa asignado globalmente.

## [v1.6.11] - 2026-06-23

### Corrección de Error 400 al Crear Usuarios de Forma Consecutiva

- **Fix de validación al crear usuarios (`POST /api/users`)**: Se corrigió un bug que provocaba `400 Bad Request` con mensaje genérico `Errores de validación` al crear un segundo usuario consecutivo desde la UI de administración. El problema se activaba cuando el campo `phone` quedaba en `null` tras un `reset()` del formulario y luego era reenviado al backend.
- **Normalización defensiva en frontend**: En el formulario de administración de usuarios se normaliza el teléfono antes de enviar la solicitud. Si el valor viene vacío o nulo, se omite del payload (`undefined`) para evitar validaciones falsas.
- **Compatibilidad endurecida en backend**: Se actualizaron validaciones en rutas de usuarios para aceptar `phone` nullable en:
  - `POST /api/users`
  - `PUT /api/users/:id`
  - `PUT /api/users/me`
  Esto evita rechazos cuando algún cliente legítimo envía `null` en lugar de string vacío.
- **Mejora de experiencia de error en UI**: Cuando el backend responde con `errors[]` de `express-validator`, ahora se muestra en snackbar el primer mensaje específico de validación (`errors[0].msg`) en vez de solo el mensaje genérico.

## [v1.6.10] - 2026-06-22

### Confirmación Visual Mejorada y Notificación de Cambio de Contraseña a Usuarios Internos

- **Diálogo de Confirmación Bonito con Botones (Sin alert() de JS)**: Se rediseñó el componente `ConfirmDialogComponent` en el frontend para ofrecer una interfaz visual moderna y clara, reemplazando cualquier dependencia a ventanas modales nativas de JavaScript (`alert`, `confirm`). El diálogo ahora incluye:
  - Ícono contextual en el encabezado (rojo con `warning` para acciones destructivas, azul con `help_outline` para confirmaciones normales).
  - Tipografía clara con adecuado espaciado y contraste (ancho mínimo 320px, máximo 460px).
  - Botones visibles: "Cancelar" (stroked) y "Confirmar" (raised, con colores diferenciados según criticidad).
  - Directiva `disableClose: true` en el modal para obligar al usuario a tomar una decisión explícita mediante botones, evitando cierres accidentales.

- **Actualización de Mensaje de Forzado Masivo de Contraseña**: El diálogo de confirmación para "Forzar Cambio Masivo" en `/main/admin/users` ahora comunica de forma clara que:
  - Se forzará el cambio de contraseña a TODOS los usuarios internos activos (roles admin, user, auditor).
  - Se enviará un correo de notificación a cada usuario informando que debe actualizar su clave en el próximo ingreso.
  - El botón de confirmación pasó de "Forzar Masivo" a "Sí, Forzar y Notificar" para dejar explícito el doble impacto (forzado + correo).

- **Envío Automático de Correos a Usuarios Internos**: Al ejecutar el endpoint `POST /api/users/force-password-change-all` (forzado masivo de contraseñas), el backend ahora:
  - Obtiene la lista de usuarios internos activos (excluyendo el admin que ejecuta la acción).
  - Envía un correo individual a cada usuario con asunto personalizado (p. ej., "[Bitácora SOC] Cambio obligatorio de contraseña") y cuerpo HTML amigable que explica la política de seguridad.
  - Registra métricas en auditoría: cantidad de usuarios notificados, correos exitosos y correos fallidos.
  - Devuelve un mensaje de resumen (p. ej., "Se ha forzado el cambio a X usuarios internos activos. Correos enviados: Y. Fallidos: Z.").
  - Utiliza el mismo servicio centralizado de email (`sendEmail()`) y contexto de auditoría (`sourceModule: 'users'`, `triggerType: 'admin-force-password-reset-all'`) para mantener trazabilidad completa.

- **Validaciones y Seguridad**:
  - Solo usuarios con rol 'admin' pueden ejecutar el forzado masivo (autorización `authorize('admin')`).
  - Los correos se envían únicamente a usuarios internos (admin, user, auditor) que estén activos y tengan email válido.
  - Fallos individuales de correo NO detienen el proceso masivo; se registran en auditoría y se reportan en el resumen.

## [v1.6.09] - 2026-06-21

### Obligatoriedad de Cumpleaños, Contraseña Forzada y Envío de Correo de Felicitaciones con CIDs

- **Forzado Masivo e Individual de Contraseña**: Se implementó una funcionalidad en el módulo de usuarios que permite obligar a un usuario de forma individual o de manera masiva (para todos los usuarios activos a la vez, excluyendo al administrador que ejecuta la acción) a realizar un cambio de contraseña y establecer su fecha de cumpleaños en el primer inicio de sesión, bloqueando la navegación mediante un panel completo de configuración obligatoria.
- **Envío de Correo de Cumpleaños**: Se programó un scheduler en el backend (`birthdayEmailScheduler.js`) para enviar de forma automática y diaria un correo estéticamente atractivo al usuario en el día de su cumpleaños (en su hora local definida).
- **Corrección de Imágenes Rotas en Correos mediante CIDs**: Se reestructuró la plantilla de correos de felicitación y el scheduler para leer e incrustar la ilustración kawaii de cumpleaños (`birthday_kawaii.png`) y el logotipo de branding personalizado del sistema directamente desde el sistema de archivos del servidor, adjuntándolos en el email como adjuntos en línea mediante **Content-ID (CID)** (`src="cid:..."`), lo cual previene que los clientes de correo externos bloqueen o muestren las imágenes rotas por URLs locales.
- **Optimización y Estabilidad del Scheduler**:
  - Se movió la ilustración kawaii al directorio de recursos estáticos del código de la app (`src/assets/branding/birthday_kawaii.png`) para evitar que se oculte por el volumen `/app/uploads` en Docker.
  - Se redujo el intervalo de revisión de cumpleaños de 5 a 2 minutos.
  - Se reinicia el bloqueo de envío de hoy (`lastBirthdayEmailsDate = null`) de forma transparente al guardar una hora de envío modificada o reactivar el servicio, permitiendo pruebas inmediatas en el mismo día.
- **Ajustes en UI de Administración**:
  - Se amplió la columna de configuración lateral de usuarios a **`340px`** en el frontend para evitar espaciados verticales comprimidos y mejorar el aspecto visual.
  - Se mantiene el control de hora siempre visible en la interfaz, inhabilitándolo de manera reactiva mediante `[disabled]` en lugar de usar `*ngIf`.

## [v1.6.08] - 2026-06-18

### Actualización de Motor de Paquetes a pnpm v11.7.0 y Dependencias Generales

- **Migración a pnpm v11.7.0:** Se actualizó el gestor de paquetes de `v11.0.0` a `v11.7.0` en los archivos de configuración del proyecto (`package.json` del frontend y backend, Dockerfiles de frontend, backend y complement-stub).
- **Habilitación de compilaciones con allowBuilds (pnpm v11):** Se estructuraron los archivos `pnpm-workspace.yaml` tanto en `frontend/` como en `backend/` reemplazando la directiva obsoleta `onlyBuiltDependencies` por la nueva propiedad `allowBuilds` nativa de pnpm v11, autorizando explícitamente los scripts de compilación para `sharp`, `unrs-resolver`, `@parcel/watcher`, `core-js`, `esbuild`, `lmdb` y `msgpackr-extract`.
- **Actualización de Dependencias:** Se ejecutó una actualización general de paquetes mediante `pnpm update` en el frontend (incluyendo actualizaciones de Angular CLI/build v20.3.29) y en el backend (actualizaciones de Mongoose, Helmet, Nodemailer, MJML y Multer), regenerando los archivos de bloqueo `pnpm-lock.yaml`.

## [v1.6.07] - 2026-06-18

### Prevención de Caché Web en Despliegues y Control Automático de Chunk Load Failures

- **Encabezados Cache-Control en Nginx:** Se añadieron y homologaron directivas de expiración y almacenamiento en caché en el archivo de configuración global de Nginx (`frontend/nginx.conf`). El archivo de entrada principal `index.html` se configuró con `Cache-Control "no-cache, no-store, must-revalidate"` en el bloque de servidor HTTP (puerto 80) e HTTPS (puerto 443), previniendo que los navegadores retengan el HTML antiguo tras despliegues de Docker. Los archivos dinámicos generados por la compilación con hashes únicos (`.js`, `.css`) se configuran para ser cacheados persistentemente con `Cache-Control "public, immutable"` por 1 año.
- **Global Error Handler en Angular para Carga de Chunks:** Se desarrolló un manejador global de excepciones (`GlobalErrorHandler` en `frontend/src/app/utils/global-error-handler.ts`) y se integró en la inicialización de la aplicación en `frontend/src/main.ts`. Este componente intercepta errores de tipo `ChunkLoadError` o fallos en importación dinámica de módulos (típicos de despliegues en caliente de contenedores donde los archivos hasheados antiguos son eliminados de disco) y fuerza de manera transparente una recarga limpia del navegador (`window.location.reload()`) para resolver el problema sin interrumpir ni cerrar la sesión autenticada activa (gracias al token JWT persistido en la cookie segura HttpOnly).

## [v1.6.06] - 2026-06-18

### Habilitación de Permisos de Directorio Central para Perfil N1 y Flexibilización de Contraseñas del Administrador

- **Escritura en Directorio para Analistas N1:** Se modificaron los permisos de acceso en el backend (`backend/src/routes/directory.js`) y en el frontend (`escalation-admin-simple.component.ts`) para permitir que los analistas con cargo N1 (`cargoLabel = 'n1'`) puedan crear, modificar e importar de manera masiva contactos en el Directorio Central. La funcionalidad de eliminación de contactos sigue estando restringida únicamente a perfiles de jerarquía superior (N2, N3, Jefe de Área, Gerente y Arquitecto SIEM), respondiendo con error `403 Forbidden` a nivel de API.
- **Eliminación de Mínimo de Contraseña para el Administrador:** Se removió la validación de longitud mínima de contraseña (`.isLength({ min: 6 })`) de los endpoints exclusivos de administración (`POST /api/users` y `PUT /api/users/:id`). Esto permite que el Administrador cree y edite usuarios asignándoles contraseñas de cualquier longitud (por ejemplo, un punto `.`), resolviendo la inconsistencia con la interfaz de usuario.

## [v1.6.05] - 2026-06-18

### Creación del Tema de Login "Surrealismo Digital"

- **Diseño Surrealista Lateral:** Se desarrolló una nueva interfaz de login (`'surrealism'`) inspirada en el arte digital. El panel de autenticación, verificación de MFA y recuperación se ubica en una barra lateral izquierda (sidebar) de altura completa (`380px` de ancho y `100vh`), manteniendo el resto de la pantalla totalmente libre y nítida para revelar la imagen de fondo con el monitor iluminado sobre la colina.
- **Optimización de Contraste y Legibilidad:** Se ajustaron los colores del cuadro de alertas e instrucciones de recuperación (`.info-alert-box`), el indicador de expiración del turno (`.session-info-text`) y el pie de página (`.surreal-footer`) mediante overrides del tema con `!important` para evitar la herencia oscura de componentes Material y garantizar una lectura de alto contraste.
- **Actualización en API y Configuración:** El backend (`AppConfig.js`, validación de rutas) y el frontend fueron adaptados para soportar y persistir el nuevo tema en el módulo de Branding del Administrador y de Apariencia General.

## [v1.6.04] - 2026-06-18

### Rediseño e Integración del Login Retro CRT a Pantalla Completa con Anime.js

- **Login CRT a Pantalla Completa:** Se modificaron los estilos del tema retro CRT para que el monitor analógico `.crt-monitor` abarque todo el viewport (`position: fixed; inset: 0`) con un bisel de 24px de ancho (8px en dispositivos móviles). La pantalla curvada `.crt-screen` ocupa ahora el 100% de la ventana, centrando el formulario con Flexbox.
- **Efectos de Tubo Catódico y Glitches Totales:** Se reconfiguraron los selectores de las animaciones en `login.component.ts` para apuntar a `.crt-screen`, permitiendo que el efecto de encendido inicial, la animación de colapso catódico de apagado al cambiar de vista y las distorsiones visuales por glitches afecten a todo el viewport del navegador.
- **Tipografía y Cursor Terminal:** Se importó la fuente `VT323` de Google Fonts y se estilizó un cursor terminal parpadeante en los inputs enfocados.
- **Actualización de Documentación Visual:** Se agregaron las capturas de los tres estilos de login (`13.1-Login.png`, `13.2-Login.png`, `13.3-Login.png`) al manual `docs/SCREENSHOTS.md` y se integró la primera de ellas en el `README.md` principal.

## [v1.6.03] - 2026-06-18

### Optimización de Fuentes, Contraste de Controles y Prevención de Desbordes en Cyberpunk y Dark

- **Corrección de Colores y Visibilidad en Datepicker (Calendario):** Se añadieron reglas de sobrescritura específicas para `.mat-datepicker-content` y `.mat-calendar` en los temas `cyberpunk` y `dark`. En Cyberpunk se aplica fondo negro puro con bordes y botones cian/amarillo, forzando texto de días en blanco (`#ffffff`) y el día seleccionado en fondo magenta (`#ff0055`) con texto negro para garantizar un contraste óptimo.
- **Ajuste de Contraste en Tags/Chips de Tablas:** Se añadieron overrides de estilos para `.mat-mdc-chip` y `.mdc-evolution-chip` en los temas `cyberpunk` y `dark` para prevenir la herencia de texto oscuro sobre fondo oscuro en las tablas, forzando bordes e indicación de brillo neón en cian y gris militar táctico.
- **Corrección del Fondo de Nueva Entrada:** Se reemplazó el color de fondo del bloque informativo `.entry-type-hint` en `entries.component.scss` utilizando la variable `--surface-muted` en lugar de `--hover-bg` (que era asignada al magenta chillón en Cyberpunk), neutralizando el fondo y asegurando la lectura de las pautas de entrada.
- **Prevención de Desbordes y Colapso de Iconos:**
  - Se añadieron propiedades de flexbox (`flex-shrink: 0` en `mat-icon` y `min-width: 0` en los contenedores de texto) en las cabeceras e items de `checklist.component.scss` para evitar que los títulos largos de checklist aplasten y recorten los iconos de estado de forma vertical.
  - Se redujeron las fuentes y el letter-spacing del sidebar en el tema Cyberpunk en `styles.scss` (a `0.78rem`/`0.82rem` and `0.01em`) para que las secciones colapsables como "Historial y Entradas" y "Complementos" no se solapen ni corten sus indicadores.
- **Creación de Nuevo Tema de Login 'Moderno / Split-Screen':** Se implementó un tercer tema de login independiente llamado `'modern'` con un diseño split-screen (pantalla dividida), panel izquierdo interactivo con soporte para login/MFA/recuperación, y panel derecho con fondo arquitectónico de alta resolución y reloj sincronizado. Se modificó el backend (`AppConfig.js`, validación de rutas en `config.js`) y el frontend para dar soporte completo a este nuevo tema sin alterar la maquetación cyberpunk clásica del tema `'infoflow'`. Adicionalmente, se corrigió el contraste y legibilidad de la caja de información en la pantalla de recuperación de contraseña forzando la visualización del texto en color cian neón sobre el fondo oscuro.

## [v1.6.02] - 2026-06-17

### Aislamiento de Previsualizaciones en Cyberpunk, Márgenes del Logotipo y Navegación por Teclado

- **Aislamiento de Previsualización de Informes:** Se agregaron reglas específicas de exclusión y reseteo en la hoja de estilos global para evitar que el contenedor `.html-preview` y sus elementos hijos hereden colores negros, scanlines o tipografías neón del tema Cyberpunk. Esto garantiza que las vistas previas de boletines de seguridad e informes de incidentes mantengan sus paletas de colores y estilos inline originales para su revisión fiel antes del envío a clientes.
- **Optimización de Márgenes del Logotipo en Sidebar:** Se modificó la cabecera `mat-toolbar` de la barra lateral para permitir una altura dinámica (`height: auto !important`) y un min-height de `84px !important`, aplicando un padding respirable de `16px 20px !important`. Se limitó la altura del logotipo `.sidebar-logo` a `52px !important` para que quepa de forma balanceada y sin recortes en ningún tema visual.
- **Navegación Táctica por Teclado en Escalamientos:** Se implementó una directiva de teclado en la vista de escalamientos (`/main/escalation/view`) para alternar pestañas (Turnos SOC, Contactos, Matriz RACI, Mantenimientos) de manera fluida utilizando las teclas de dirección izquierda/derecha (`ArrowLeft` / `ArrowRight`), previniendo capturas del evento si el foco del usuario se encuentra en un campo de texto interactivo.
- **Refinamiento Estético Cyberpunk Edgerunners:** Ajustes tipográficos generales, asignación de paleta amarillo Edgerunners (`#fcee0a`) y cian táctico (`#00f0ff`) para títulos y elementos activos, y corrección de contraste en los roles del pie del sidebar sobre fondos oscuros.

## [v1.6.01] - 2026-06-17

### Rediseño de Perfil, Carga de Avatar y Sincronización de Contacto Centralizado

- **Rediseño del Panel de Perfil:** Se reestructuró la página de perfil `/main/profile` a un layout responsivo moderno de dos columnas, ubicando una tarjeta de información rápida del usuario con su foto de avatar a la izquierda, y los paneles de edición de datos, cambio de contraseña y doble factor (MFA) a la derecha.
- **Subida de Avatar Física:** Se implementó el endpoint `PUT /api/users/me/avatar` para cargar imágenes de avatar y servirlas de forma estática en `/uploads/avatars/`. Las cargas están validadas mediante `multer` y la biblioteca `sharp` en el backend para verificar la firma de imagen e impedir desbordamiento de recursos (límite estricto de 2MB).
- **Sincronización del Teléfono en Directorio:** Se añadió el campo `phone` al formulario reactivo de actualización de perfil y en el endpoint `PUT /api/users/me` del backend. Cualquier cambio del número de teléfono se propaga síncronamente al directorio centralizado `DirectoryContact` a través de `syncUserAsDirectoryInternal()` mediante el hash de correo del usuario.
- **Barra Lateral Reactiva:** Se modificó el layout de la aplicación para suscribirse reactivamente al observable `currentUser$` de `AuthService`. Esto permite que el avatar circular pequeño (o el placeholder de iniciales de repuesto) en el menú lateral izquierdo se actualice instantáneamente sin recargar la página tras subir una nueva foto o modificar el nombre completo.

## [v1.6.00] - 2026-06-16

### Simplificación de Temas Visuales, Alta Disponibilidad y Extracción de Fuentes Tipográficas (Branding)

- **Extracción Automática de Fuentes Tipográficas:** Se diseñó e implementó un flujo completo para que los administradores suban archivos de fuentes físicas (`.ttf`, `.otf`, `.woff`, `.woff2`) en el panel de Branding. El backend analiza binariamente las cabeceras SFNT de la fuente y extrae de forma automática el nombre de la familia tipográfica real (`Font Family Name`) soportando codificación UTF-16BE (Windows/Unicode) y ASCII (Macintosh), eliminando la necesidad de que el usuario lo escriba a mano.
- **Gestión Visual de Fuentes Integrada:** Se integró el gestor de fuentes directamente debajo del selector de fuentes de la "Barra Superior" de forma colapsable en la tarjeta de Personalización, permitiendo instalar y eliminar fuentes en caliente con inyección dinámica de reglas `@font-face` en el DOM de la aplicación.
- **Simplificación de Temas Visuales:** Se eliminaron los temas "oscuro" (dark) y "sepia" del tipo `Theme` en los modelos de datos, en el listado de temas activos del servicio en el frontend y en los selectores de la barra superior del layout principal y de la edición de perfil. Esto reduce sobreingeniería y el peso de mantenimiento visual de hojas de estilo.
- **Guía de Réplicas (MongoDB Replica Set):** Se diseñó e implementó la guía técnica opcional `docs/07_MONGO_REPLICA_SET.md` para configurar MongoDB en alta disponibilidad (1 primario + 2 secundarios) con failover automático usando Docker Compose, enlazándola en el índice del README y en el manual de instalación.
- **Corrección de Solapamiento en SMTP:** Se reparó un error visual en el formulario de configuración SMTP (`main/admin/smtp`) donde el texto aclaratorio largo (`mat-hint`) de la contraseña se solapaba con el campo de entrada siguiente ("Email Remitente"). Se corrigió forzando que el subscript-wrapper de Angular Material sea relativo en el contenedor de ajustes, reservando espacio de forma dinámica e impidiendo el desbordamiento flotante.

## [v1.5.99-beta] - 2026-06-15

### Optimización de Rendimiento de PDF Nativo y Ajuste de Márgenes Físicos A4

- **Impresión Nativa y Alto Rendimiento:** Se eliminaron las librerías `jsPDF` y `html2canvas` del flujo y dependencias del frontend, las cuales provocaban bloqueos del navegador de hasta 4 minutos debido a conflictos de renderizado con los gradientes SVG dinámicos de `ngx-charts`. Se delegó la descarga del PDF al motor de impresión nativo del navegador (`window.print()`), logrando una generación instantánea, fluida y con texto/gráficos vectoriales 100% nítidos.
- **Simplificación del Flujo de Usuario:** Se removió el overlay de carga con barra de progreso (`.pdf-export-overlay`) del generador de reportes. El botón de exportación se unificó en un único botón de llamada a la acción: **"Generar PDF / Imprimir"**.
- **Ajuste de Altura y Márgenes Físicos Simétricos:** Se agregaron estilos CSS de impresión (`@media print`) en el componente de reportes para obligar a cada una de las 4 páginas lógicas del informe (`.report-pdf-page`) a ocupar la altura total del papel (`100vh`) y a aplicar un padding perimetral de respeto idéntico (`20mm` arriba/abajo y `15mm` a los lados).
- **Consistencia de Márgenes Globales:** Se anuló el padding de la hoja contenedora del reporte (`.print-report-sheet` a `padding: 0 !important;`) bajo `@media print` en los estilos globales, evitando duplicidad de espaciados y garantizando que cada sección empiece limpiamente en una nueva página A4 física sin cabeceras ni pies de página del navegador (gracias al margen cero en `@page`).

## [v1.5.98-beta] - 2026-06-15

### Ajustes de Visualización de Reportes Enviados y Encabezado en PDF

- **Gráfica de Torta (Reportes Enviados) alineada con su leyenda:** Se corrigió la inconsistencia visual entre segmentos de la torta y elementos listados en la leyenda del informe de período. Ahora la leyenda refleja la totalidad de clientes presentes en `mailClientsBreakdown` y se mantiene en el mismo orden del gráfico.
- **Numeración explícita de la leyenda:** Se añadió numeración correlativa en cada ítem para mejorar lectura rápida y trazabilidad visual en reportes ejecutivos impresos.
- **Conectores visuales del pie chart restaurados y reforzados:** Se reactivaron las etiquetas del pie (`labels=true`) y se mejoró el contraste/grosor de líneas conectoras y textos para que el vínculo segmento-etiqueta sea claramente visible en previsualización e impresión.
- **Redimensionamiento del bloque gráfico en informe consolidado:** Se incrementó el área de render del gráfico de torta dentro del bloque “Reportes Enviados” para evitar compresión visual y mejorar legibilidad.
- **Logo de encabezado en PDF ampliado:** Se ajustó el layout de impresión del encabezado del informe consolidado (`@media print`) aumentando de forma significativa el contenedor del logo, fallback y escala visual del branding para evitar apariencia subdimensionada.
- **Reglas de impresión depuradas para evitar contenido oculto residual:** Se reforzó el filtrado de elementos no imprimibles (`display:none`) para reducir riesgo de espacio fantasma en paginación al exportar a PDF.

## [v1.5.97-beta] - 2026-06-15

### Generador de Informe de Período Consolidado en PDF y Motor de Narrativa Heurística

- **Informe de Período en PDF (Impresión Web):** Se diseñó e implementó una sección en `/main/statistics` para configurar y generar informes consolidados por rango de fechas (con presets rápidos semanal, quincenal y mensual). Al presionar el botón "Imprimir / Guardar como PDF", se utiliza la vista de impresión del navegador mediante una hoja de estilos `@media print` altamente estilizada que remaqueta el informe en formato de documento ejecutivo multipágina A4/Carta, ocultando barras de navegación y botones interactivos.
- **Gráfica de Tendencia Consolidada en PDF:** Se integró un gráfico de líneas (`ngx-charts-line-chart`) sin animaciones y con dimensiones fijas (`840x220`) dentro del PDF de impresión para visualizar la distribución temporal y volumen diario de eventos (operativas, incidentes, ofensas) del período evaluado.
- **Remoción de Firmas de Cierre:** Se removió el bloque redundante de firmas de analista/coordinador en el pie del informe ejecutivo consolidado por requerimiento operativo.
- **Resolución de PDF en Blanco al Imprimir:** Se corrigió un fallo que provocaba que la previsualización de impresión saliera vacía (en blanco). La causa eran las propiedades restrictivas de altura (`height: 100vh`) y desbordamiento (`overflow: hidden`) del layout de la consola y contenedores de Angular Material (`mat-sidenav-container`, `.main-container`, `.content-wrapper`). Se solucionó forzando en `@media print` que todos los contenedores padres tengan altura automática, posición estática y desbordamiento visible.
- **Motor de Narrativa Heurística (Backend):** Se desarrolló el endpoint `GET /api/reports/period-summary` en el backend para agrupar métricas y redactar en español un análisis detallado en lenguaje humano de los acontecimientos del período. El motor heurístico analiza la distribución de bitácoras, usuarios más activos, tags recurrentes y checklists en estado NOK (con problemas) citando los diagnósticos de los operadores SOC y evaluando el estado operacional en tiempo real.
- **Correcciones y Compatibilidad de Tipado en Frontend:** Se implementó el casting de variables de bucles con pipe mediante `$any(...)` en la plantilla de estadísticas para asegurar la compatibilidad con el compilador estricto de Angular.
- **Parche de Consola en Login (`_rawValidators`):** Se corrigió un error de ejecución `TypeError` al iniciar sesión. Se reubicó la instanciación de los formularios reactivos de login, recuperación y MFA al inicio de `ngOnInit()` para evitar que se renderice la plantilla con controles `undefined` ante respuestas síncronas del endpoint de branding y logotipos.

## [v1.5.96-beta] - 2026-06-15

### Ajustes en Checklist, Consistencia de Condición en Turnos y Parche de Consulta de Entradas

- **Optimización de Checklist (/checklist):** Se centró el título "Nueva Entrada", se redujo la altura por defecto de la caja de texto (`textarea` a 7 filas) y se redujo el espacio en blanco vertical y paddings generales de los contenedores para evitar desplazamientos verticales (scroll) innecesarios en la pantalla. Además, se eliminó el encabezado redundante "TOP tags".
- **Consistencia visual en Turnos ("Condición"):** Se renombraron las etiquetas y cabeceras de la vista Gantt, filtros rápidos y formularios del panel de asignación semanal (`/main/admin/work-shifts`) para utilizar el término "Condición" en lugar de "Rol", reflejando adecuadamente la naturaleza mixta (roles técnicos y estados administrativos) de las opciones. La compatibilidad técnica con las variables de base de datos y la API se mantuvo intacta.
- **Plantilla CSV y Leyendas Explicativas:** Se actualizaron la plantilla CSV descargable de turnos y el procesador de importación del backend (`parseShiftAssignmentsCsv`). La plantilla incluye ahora leyendas explicativas de los valores válidos para el campo de condición (anteponiendo `#` para comentarios) y el backend ignora limpiamente estas líneas comentadas además de mapear de forma transparente la columna `condicion`/`condición` a `rol` internamente para retrocompatibilidad.
- **Resolución de Error 500 en Listado de Entradas:** Se corrigió un error `500 (Internal Server Error)` al consultar el listado de entradas (`GET /api/entries`) provocado por el paso de parámetros de paginación (`page` y `limit`) como strings en la etapa `$limit` de agregación de MongoDB. Se implementó el casteo explícito a enteros (`parseInt`) en el backend y se reinició el servicio para aplicar el parche.

## [v1.5.95-beta] - 2026-06-10

### Importación CSV de Directorio, Plantilla de Datos y Consolidación de Seguridad (SSO)

- **Importación Masiva de Directorio (CSV):** Se implementó la importación masiva de contactos del directorio en `/main/escalation/directory` a través de archivos CSV con parseo adaptativo de campos comunes y alias de idioma, previniendo sobreescrituras en contactos de sistema (`source === 'User'`).
- **Descarga de Plantilla CSV:** Se incorporó un botón "Plantilla CSV" interactivo en el frontend para descargar un CSV de muestra con formato BOM UTF-8 y codificación de columnas para evitar fallos de importación.
- **Consolidación del Panel de Seguridad:** Se reorganizó la configuración de SSO (Google y Microsoft) moviéndola desde el panel de Configuración General al panel de Seguridad (`/main/admin/security`), implementando un diseño premium de dos columnas simétricas (HTTPS y SSO).
- **Vinculación Inteligente de SSO:** Se optimizó la autenticación de SSO en el backend para realizar una búsqueda flexible (`$or` por email y username), vinculando de manera automática perfiles de usuario manuales preexistentes con sus correspondientes inicios de sesión de SSO y evitando cuentas duplicadas.
- **Optimización Estética de Tabla:** Se ajustó la altura y el espaciado vertical (`padding`) de la tabla del directorio, así como el tamaño de las fuentes, para brindar una presentación de datos más profesional y compacta.

## [v1.5.94-beta] - 2026-06-10

### Seguridad, Autenticación (MFA, SSO), Cifrado de Datos y Robustez en Turnos (QA-REMEDIATIONS)

- **Autenticación Multifactor (MFA TOTP):** Se implementó autenticación multifactor mediante TOTP (RFC 6238) desactivada por defecto. El administrador puede activarla por usuario en la sección de usuarios del sistema. En el primer inicio de sesión tras ser habilitado, se exige enrolamiento obligatorio por código QR y verificación posterior persistente en perfil y login.
- **Single Sign-On (SSO):** Se integró soporte nativo de SSO para Google y Microsoft Azure AD/Entra ID configurado con variables de entorno (`GOOGLE_CLIENT_ID`, `AZURE_CLIENT_ID`, `AZURE_TENANT_ID`).
- **Cifrado de Datos Personales (PII):** Los campos de contacto (correos y teléfonos) ahora se almacenan cifrados en base de datos con AES-256-GCM y se descifran transparentemente en el backend antes de enviarlos a la UI. Búsquedas deterministicas integradas vía hashes SHA-256.
- **Cifrado de Respaldos (Backups):** Se añadió opción de cifrar backups con AES-256-GCM y clave derivada por PBKDF2 mediante passphrase ingresada en UI, y descifrado transparente en caliente al importar.
- **Resiliencia ante Zip Slip:** Mitigación del hallazgo Zip Slip en importación/restauración de copias de seguridad mediante validación estricta de rutas relativas dentro del archivo ZIP.
- **Keyring de Cifrado Resiliente:** Clave persistente en `/secrets/encryption-keyring.json` que sobrevive a purgas de base de datos y permite descifrado multi-llave tras restauraciones.
- **Segregación de Checklists por Turno:** Se introdujo el campo indexado `shiftId` en Mongoose `ShiftCheck` y la lógica para admitir checklists concurrentes/segregados por turno, evitando bloqueos si ocurren en paralelo.
- **Restricción de Rol de Auditor:** Se aplicó la lista blanca `AUDITOR_GET_WHITELIST` en middleware, bloqueando la descarga de copias de seguridad, el envío de correos, y ocultando datos sensibles de contacto en directorios a los roles Auditor e Invitado.
- **Prevención de CSV Injection:** Las exportaciones de bitácoras ahora sanitizan celdas agregando comilla simple de escape en caracteres iniciales (`=`, `+`, `-`, `@`).
- **Validación de URL de Logos:** Control estricto con `isValidImageConfigUrl` para evitar SSRF o rutas inválidas al configurar logotipos.

## [v1.5.93-beta] - 2026-06-09

### Correcciones y Mejoras en Teletrabajo, Vacaciones y Permisos de Asignaciones

- **Ruta Pública de Asignaciones (`/assignments`):** Se añadió una nueva ruta GET `/api/escalation/assignments` accesible para analistas autenticados (sin requerir rol admin). Esto permite que la tabla operativa de "Personal en Teletrabajo y Apoyo" en `/main/escalation/view` cargue correctamente para todos los usuarios sin recibir un `403 Forbidden`.
- **Separación de Métodos en EscalationService:** Se creó el método `getAssignmentsAdmin()` que apunta a la ruta protegida `/admin/assignments`, reservado exclusivamente para la pantalla de administración de turnos. El método `getAssignments()` ahora apunta a la ruta pública, utilizada por el panel operativo.
- **Corrección de Permisos en `/main/admin/work-shifts`:** Los dos puntos de carga (`loadWeeklyAssignments` y `loadHistoricalAssignments`) del componente admin fueron actualizados para invocar `getAssignmentsAdmin()`, manteniéndose correctamente sobre la ruta protegida de administración.
- **Fila Completa en Rojo para Vacaciones:** La tabla de teletrabajo en `/main/escalation/view` aplica el estilo `row-vacation` (fondo rojo) a toda la fila cuando el analista está de vacaciones activas, haciéndolas visibles de inmediato.
- **Estado "Pronto Vacaciones" en Azul:** Se implementó la detección de vacaciones futuras (dentro de las próximas 2 semanas) mostrando el badge en azul con la etiqueta "Pronto Vacaciones". Las vacaciones que inician en más de 2 semanas no aparecen en esta lista, evitando ruido innecesario.
- **Orden de Prioridad en la Tabla:** El orden de aparición es fijo: Vacaciones (primero, rojo) → Pronto Vacaciones (azul) → Teletrabajo → En Oficina.

## [v1.5.92-beta] - 2026-06-09

### Gestión de Teletrabajo y Vacaciones en Administración de Turnos

- **Roles de Asignación Expandidos:** Incorporación de los roles de "Teletrabajo" (`TELEWORK`) y "Vacaciones" (`VACATION`) en el formulario de edición y en el selector de filtros de `/main/admin/work-shifts`.
- **Validación de Conflictos Adaptativa:** Se ajustaron las alertas de solapes de rol y disponibilidad locales para permitir que las asignaciones de "Teletrabajo" coexistan con turnos regulares. Asimismo, se omiten bloqueos locales al registrar "Vacaciones", permitiendo que el backend maneje el flujo de autoliberación.
- **Notificación de Autolimpieza de Vacaciones:** Se integró la captura de la respuesta del backend durante el guardado de Vacaciones, alertando al administrador mediante snackbars descriptivos cuando se liberan/eliminan automáticamente turnos normales del analista en ese mismo rango de fechas.
- **Visualización y Mapeo Amigable en UI/Gantt:** Se modificó la visualización en la tabla de asignaciones, diagrama Gantt de resumen semanal y tarjetas de proximidad para mostrar etiquetas formateadas en español ("Teletrabajo", "Vacaciones") en lugar de los códigos internos de BD y se agregaron sus respectivos carriles en el Gantt.
- **Guía de Importación CSV:** Se actualizaron los paneles de ayuda del frontend para notificar a los operadores que el importador CSV acepta "Teletrabajo" y "Vacaciones" como roles de asignación válidos.

## [v1.5.91-beta] - 2026-06-09

### Mejoras de Usabilidad en Filtro de Clientes y Tabla de Teletrabajo

- **Lógica declarativa de autocompletado libre de flags:** Se eliminaron los flags inestables de foco y se rediseñó el getter de clientes filtrados (`filteredClients`/`filteredRaciClients`). Ahora, si el término de búsqueda coincide exactamente con el cliente seleccionado (indicando que no hay cambios o que recién se abrió el panel), se despliega de inmediato la totalidad de los clientes activos del sistema. Esto elimina por completo el tener que presionar la "X" o borrar letras.
- **Rediseño a Tabla Escalable de Teletrabajo:** Se reemplazó el diseño de tarjetas por una tabla limpia (`excel-table`) con columnas de Nombre, Contacto, Cargo y Ubicación Actual. Esto soluciona la escalabilidad de visualización ante grandes volúmenes de personal (e.g. 50+ registros) y se agregaron insignias con código de colores HSL (`badge-status`) con iconos contextuales.
- **Mocks realistas integrados:** Se incorporaron 8 registros de prueba en `teleworkStaff` para simular la visualización a escala (incluyendo estados en oficina, en teletrabajo, vacaciones en color rojo de alerta y no asignados).

## [v1.5.90-beta] - 2026-06-09

### Corrección de legibilidad del HUD del Easter Egg (#bat)

- **Corrección de color y contraste del HUD:** Se solucionó un problema por el cual los números del minijuego de murciélagos (`#bat`) aparecían de color negro/gris oscuro (invisibles) debido a la regla global de estilos `p, span, label` en `styles.scss` que sobrescribía el color en cascada. Se implementó el color blanco directo con `!important` y se simplificaron las etiquetas `span` para evitar conflictos de especificidad CSS.
- **Fondo sólido para contraste:** Se reemplazó el fondo semitransparente por un fondo oscuro sólido (`#1e1e1e`) con borde visible (`#333333`), asegurando que las letras verdes dinámicas del fondo del Easter Egg no afecten la lectura de los contadores.

## [v1.5.89-beta] - 2026-06-09

### Auditoría de QA y UX/UI: Contraste, Aviso de Privacidad Dinámico, Rediseño Premium de Backups y Resolución de Backlog de QA

- **Contraste de Recuperación en Tema Matrix (QA-UI-064):** Ajustado el contraste del texto descriptivo del flujo de recuperación de contraseña bajo el tema `infoflow` a un color blanco puro (`#ffffff !important`) para asegurar una correcta lectura en pantallas oscuras.
- **Branding Dinámico en Aviso de Privacidad (QA-COMPLIANCE-PRIVACY-NOTICE):** Implementada la inyección en caliente del nombre del branding (`appTitle`) configurado en la base de datos en `/uploads/aviso-privacidad.html`, eliminando cualquier referencia estática a "Bitácora SOC".
- **Persistencia de Consentimiento de Privacidad:** El consentimiento aceptado ahora se almacena en `localStorage`, evitando que la casilla y link de aceptación aparezcan recurrentemente a los analistas después del primer login exitoso.
- **Rediseño Asimétrico Premium de Backups:** Rediseñada la vista de `/main/backup` bajo un layout asimétrico de dos columnas (65% principal / 35% lateral), eliminando la distribución simétrica repetitiva de IA. Se reemplazó el control de automatización clásico por `mat-slide-toggle` y se estilizó la zona de peligro y las tarjetas con sombreados y transiciones modernas.
- **Mejora del Huevo de Pascua (#bat):** Implementación de una mecánica de cacería interactiva para el Easter Egg de murciélagos en `EntriesComponent`. Ahora, hacer clic sobre un murciélago otorga una probabilidad del 35% de capturarlo con éxito (lo que remueve la instancia de la pantalla). Se integró un HUD Cyberpunk persistente en la parte superior central de la pantalla que se activa junto al minijuego para mostrar de forma nítida la cantidad de murciélagos activos, los intentos realizados y el total de capturas exitosas.
- **Solución a Texto Borroso (HD Text):** Se corrigió la borrosidad del texto del panel central causada por la aceleración 3D del navegador. Se removió la directiva `will-change: transform` de la transición de rutas (`router-outlet + *`) y se cambió el destino de `pageTransition` a `transform: none`, permitiendo el suavizado de fuentes subpíxel (ClearType). Se removió la animación redundante en `backup.component.scss`.
- **Límites de Recursos en Infraestructura (QA-INFRA-DOCKER-LIMITS-001):** Incorporación de límites estrictos de CPU y memoria RAM en `docker-compose.yml` para los contenedores de frontend, backend y base de datos, resguardando la estabilidad del servidor host.
- **Refactorización y Eliminación de Código Redundante:**
  - **Centralización de Cookies (QA-CODE-REDUNDANCY-001):** Creada la utilidad común `cookie-helper.js` para extraer tokens JWT desde cookies y cabeceras de autorización de forma centralizada.
  - **Helper de Parseo de Booleanos (QA-CODE-DUPLICATION-BOOLEAN-001):** Unificada la lógica de parsing de flags en `boolean-helper.js`.
  - **Helper de Rango Horario (QA-CODE-TIME-RANGE-001):** Centralizada la lógica de validación de horas que cruzan la medianoche en `time-helper.js`.
  - **Configuración de Zona Horaria (QA-CODE-CONFIG-003):** Centralizada la constante y formateador de la zona horaria `America/Santiago` en `date-utils.js`.
  - **Desacoplamiento de Lógica de Reportes (QA-CODE-SPAGHETTI-002):** Separadas las funciones auxiliares de limpieza de HTML y procesamiento de imágenes a `email-templates-helper.js`.
  - **SMTP Centralizado en Forgot-Password (QA-CODE-SMTP-001):** Refactorizado el flujo de olvido de contraseña para invocar al transporte centralizado de `utils/email.js`.
- **Seguridad y Trazabilidad (Backend):**
  - **Restricción de Directorio (QA-USERLIST-INFO-001):** Ocultos los campos sensibles de correo y teléfono en `GET /api/users/list` si el rol es de solo lectura (`guest` o `auditor`).
  - **Políticas de Contraseña Unificadas (QA-USERS-PASSWORD-POLICY):** Establecida una longitud mínima obligatoria de 6 caracteres para contraseñas de usuarios creados por administradores.
  - **Escritura de Notas Personales (QA-NOTES-GUEST-WRITE-BLOCKED):** Permitidas peticiones mutadoras de tipo `PUT /api/notes/personal` para invitados y auditores en su propia nota personal.
  - **Autorización en Historial y Envíos (QA-REPORTS-ACCESS-001, QA-REPORTS-HISTORY-AUTH):** Implementado el middleware de validación de rol `authorize('admin', 'user')` en creación de historial de reportes e incidentes.
  - **Prevención de Inyección de Fórmulas CSV (QA-REPORTS-CSV-INJECTION):** Sanitizadas las celdas en la exportación de bitácoras forzando una comilla simple inicial en valores que comiencen con `=`, `+`, `-` o `@`.
  - **DoS Payload Limits en Logos (QA-SERVER-DOS-001):** Limitado el parse de Express a 2MB con validación temprana de cabeceras en rutas de carga de logos y favicons.
- **Confiabilidad y Rendimiento (Backend & Frontend):**
  - **Manejo de Creadores Nulos (QA-ENTRIES-NULL-CREATOR-001):** Protegido el borrado y edición de entradas contra errores de pertenencia de creador nulo/huérfano en base de datos.
  - **Optimización de Autocompletado de Tags (QA-ENTRIES-TAGS-SUGGEST-PERF):** Reordenados los pipelines de agregación colocando `$match` antes del `$unwind` para evitar escaneos de colección completos (COLLSCANs).
  - **Resiliencia ante Fechas Corruptas (QA-ENTRIES-DATE-FORMAT-CRASH):** Añadido fallback robusto contra fechas nulas o corruptas durante la transformación local en `toChecklistEntryLikeRecord`.
  - **Caché Reactiva de Configuración (QA-FRONTEND-REDUNDANT-REQUESTS-001):** Implementado `shareReplay(1)` en `ConfigService` del frontend para evitar múltiples peticiones HTTP redundantes a `/api/config/logo`.
- **Animaciones Premium Globales (Frontend):**
  - **Transición de Rutas (QA-ANIM-ROUTE-001):** Agregada transición fluida fade-in y slide-up en el cambio de páginas en `router-outlet + *`.
  - **Transiciones de Selectores y Menús (QA-ANIM-OVERLAYS-002):** Implementada animación `@keyframes menuFadeIn` con escala vertical y opacidad en overlays de Material.
  - **Modales y Diálogos Elásticos (QA-ANIM-DIALOG-003):** Aplicada animación con curva de rebote sutil (`cubic-bezier(0.34, 1.56, 0.64, 1)`) en la apertura de modales.

## [v1.5.88-beta] - 2026-06-01

### Correcciones ortográficas y de redacción en correos y UI (UI-ORTHO-FIX)

- **Corrección de redacción de turnos de escalamiento:** Se reemplazó el término "Escalación" por "Escalamiento" en el asunto y cuerpo de las plantillas de correo (`Turnos de Escalamiento SOC`), normalizando su redacción y eliminando el término erróneo.
- **Correcciones ortográficas masivas en la UI:** Se corrigieron etiquetas de texto, placeholders, labels de formulario y snackbars en el frontend para agregar tildes y caracteres correctos (por ejemplo: `Configuracion` -> `Configuración`, `contrasenas` -> `contraseñas`, `telefono` -> `teléfono`, `informacion` -> `información`, `operacion` -> `operación`, `sesion` -> `sesión`, `categoria` -> `categoría`, `analisis` -> `análisis`, `minimo` -> `mínimo`).
- **Validación de empaquetado:** Se validó la compilación del frontend (`pnpm run build`) asegurando que los templates de Angular no tengan errores sintácticos tras los cambios.

## [v1.5.87-beta] - 2026-05-25

### Historial compartido en /main/reports y borrado solo admin

- **Historial global para todos los usuarios autenticados:** Se reemplazó el historial local por navegador (`localStorage`) por persistencia centralizada en backend, permitiendo que todos vean los reportes/boletines enviados por el equipo.
- **API de historial de reportes:** Se incorporaron endpoints `GET /api/reports/history` y `POST /api/reports/history` para listar y registrar elementos del historial compartido.
- **Borrado restringido a administradores:** Se agregaron `DELETE /api/reports/history/:id` y `DELETE /api/reports/history` protegidos con `authorize('admin')`, manteniendo la política de que solo admin puede eliminar historial.
- **Frontend alineado al backend:** El módulo de `Report Generator` ahora consume la API compartida para cargar, agregar y paginar historial (`Cargar Más`), en vez de usar almacenamiento local por usuario.
- **Validación técnica y despliegue:** Se verificó compilación y levantamiento de `backend` y `frontend` en Docker Compose tras los cambios.

## [v1.5.86-beta] - 2026-05-25

### Hora oficial del servidor en Gantt de Turnos (SHIFT-DASH-146)

- **Fuente de tiempo oficial (backend/NTP):** Se reforzó `GET /api/work-shifts/current` para entregar referencia temporal completa del servidor (`currentDateTime` y `currentTimestamp`) además de `currentTime` y `timezone`, evitando depender del reloj del navegador para la vista operativa.
- **Timeline semanal anclado al servidor:** El panel de administración de turnos semanales ahora calcula la línea de "Día Actual" y los estados (`Pasado`, `En Curso`, `Próximo`) usando hora oficial sincronizada desde backend.
- **Endurecimiento anti-manipulación local:** El frontend dejó de proyectar la hora con `Date.now()` del cliente y pasó a usar base oficial de servidor + reloj monotónico (`performance.now()`), reduciendo impacto de cambios manuales de hora en el equipo del operador.
- **Contrato tipado actualizado:** Se extendió `CurrentShiftResponse` en frontend para soportar los nuevos campos temporales oficiales sin romper compatibilidad con consumidores existentes.
- **Validación de despliegue:** Se verificó compilación y levantamiento de contenedores con `docker compose build backend frontend && docker compose up -d backend frontend` y rebuild posterior de frontend exitoso.

## [v1.5.84-beta] - 2026-05-25

### Simplificación del CSV de Asignación de Turnos (SHIFT-CSV-146)

- **Formato reducido del CSV:** La importación de turnos ahora usa únicamente `rol, usuario, fechaInicio, horaInicio, fechaFin, horaFin`, eliminando columnas técnicas innecesarias como `userType` y `notes`.
- **Resolución automática de usuario:** El campo `usuario` se resuelve internamente por `username` como primera opción; también acepta correo o nombre completo si coincide con un usuario interno o una persona externa.
- **Mapeo funcional de roles:** El rol visible `N1` se traduce automáticamente a `N1_NO_HABIL` en backend, manteniendo la semántica operativa sin obligar al usuario a conocer la nomenclatura interna.
- **Ejemplos y ayuda alineados a UX:** Se actualizaron las ayudas del panel y la plantilla descargable para mostrar usernames como ejemplo recomendado, evitando confusión con correos electrónicos.

## [v1.5.83-beta] - 2026-05-22

### Auditoría Exhaustiva de Documentación y Limpieza de Repositorio

- **Sincronización de Documentación API:** Se implementó un script automatizado para extraer endpoints directamente del router de Express, reconstruyendo la documentación maestra (`docs/04_DESARROLLO_Y_API.md`) con más de 100 rutas operativas validadas.
- **Consolidación Operativa UI:** Se estandarizó la nomenclatura en la documentación general (`03_OPERACIONES.md` y `SCREENSHOTS.md`) para coincidir de manera estricta con las etiquetas actuales de la UI.
- **Unificación de Entornos (`.env`):** Se eliminó la duplicidad de configuración entre la raíz y el backend. `backend/src/server.js` fue refactorizado para resolver automáticamente el archivo `.env` de la raíz del proyecto, permitiendo que un único archivo actúe como fuente de verdad absoluta tanto para la orquestación Docker como para la ejecución local de Node.js.
- **Depuración de Scripts Heredados (Clean-up):**
  - Se eliminaron fragmentos obsoletos de inicialización de BD (`seed-escalation-example.js`, `seed-services.js`, `seed-shift-roles.js`, `seed-work-shifts.js`) para consolidar la estrategia en el sembrado oficial (`seed.js` y `seed-admin.js`).
  - Se borraron scripts manuales de único uso que generaban ruido operativo (`add-orion.js`, `create-users.js`, `shift-dates.js`, `import-sanitized.js`).
  - Se removieron los scripts de migración `mongo8-migration` (y su documentación en `02_DESPLIEGUE_Y_CONFIG.md`), al considerarse un procedimiento puntual ya ejecutado y superado por la arquitectura nativa en Mongo 8.
- **Resiliencia de Easter Eggs:** Se restituyó y validó la dependencia funcional de `scripts/Bender.png` para los triggers de UI basados en el hashtag `#bender`.

## [v1.5.82-beta] - 2026-05-22

### Cierre de Auditoría de Seguridad: Mitigación de Hallazgos MEDIA (SEC-PENTEST-AUDIT-145)

- **Control de Sesiones (SEC-FIX-145-03):** Implementada lista negra de tokens (`TokenDenylist`) respaldada en MongoDB para invalidar de manera inmediata y centralizada los JWT tras el cierre de sesión, bloqueando accesos posteriores con tokens capturados.
- **Auditoría 403 (SEC-FIX-145-13):** Agregada trazabilidad forense explícita (`auth.authorize.fail`) cuando un usuario intenta acceder a endpoints para los que no tiene rol autorizado.
- **Rate Limit Multi-Réplica (SEC-FIX-145-07):** Reemplazado `MemoryStore` local por `rate-limit-mongo`, centralizando la prevención de abusos por fuerza bruta (login y API) en todos los nodos/contenedores del sistema.
- **CORS Estricto (SEC-FIX-145-06):** Eliminada la configuración permisiva global; el backend ahora valida el origen explícitamente (`ALLOWED_ORIGINS` y trusted hosts) independientemente del entorno.
- **Límite de Payload Global (SEC-FIX-145-08):** Reducido el límite del parser de cuerpos JSON/URL-encoded de 50MB a un valor razonable (2MB) globalmente para mitigar payload bombing, manteniendo 10MB dedicados para cargas de imágenes seguras.
- **Validación de Magic Bytes (SEC-FIX-145-09):** `multer` ahora es complementado por `sharp` y revisión de cabeceras binarias (para `.ico`) para validar la estructura interna de los archivos subidos, evitando bypass por spoofing de extensiones en logos y favicons.
- **Frontend Guards Robustecidos (SEC-FIX-145-05):** Eliminados los retornos estáticos incondicionales en los guards (`AuthGuard`, `AdminGuard`, `NotGuestGuard`), implementando validaciones front-end reales apoyadas en el estado de autenticación y RBAC del sistema.
- **Contenedor Nginx No-Root (SEC-FIX-145-12):** Modificado el `Dockerfile` del frontend para delegar los permisos al usuario nativo `nginx`, operando el demonio sin privilegios de sistema (`USER nginx`).

## [v1.5.81-beta] - 2026-05-22

### Ajustes en Destinatarios y Alineación del Panel de Contactos (UI-REPORT-REC-141)

- **Eliminación de campos de autocompletar redundantes:** Se removieron los inputs de autocompletar individuales ("Autocompletar destinatarios (Para)" y "Autocompletar CC") en Boletines e Incidentes dentro del generador de reportes, dejando la gestión completa de envíos rápidos a través de la barra lateral de contactos guardados.
- **Alineación del Directorio de Contactos en el Sidebar:** Se añadió estilo a `.newsletter-contact-meta` con `flex-grow: 1; text-align: left; min-width: 0;` para que la información del contacto se mantenga ordenada y unificada junto al checkbox y no se desplace forzadamente a la derecha.
- **Validación y Bloqueo de Solapamientos (Para vs CC):**
  - Se modificó `toggleIncidentContact` en el controlador para remover proactivamente a un contacto de la lista opuesta (Para <-> CC) al ser seleccionado.
  - Se implementó validación en `sendIncidentReport` que detiene el flujo de envío del reporte e informa el conflicto mediante `snackBar` si hay correos duplicados entre los destinatarios y las copias.
  - Se integró la advertencia dinámica en la UI y se bloqueó la interacción del botón "Enviar reporte por correo" en caso de conflicto.
- **Compilación del sistema:** Verificado el empaquetado de producción de toda la aplicación ejecutando `docker compose build --no-cache && docker compose up -d` de forma exitosa.

## [v1.5.80-beta] - 2026-05-21

### Reordenamiento de campos en Generador de Reportes de Incidentes (UI-REPORT-GEN-140)

- **Fila superior de 4 columnas al inicio:** Se ubicaron al comienzo del formulario de reporte los campos **Código Ticket**, **Ofensa**, **Tipo de operación** y **Fecha**, facilitando el flujo rápido de ingreso de datos clave.
- **Búsqueda de eventos reubicada:** Se movió la búsqueda de **Nombre de Ofensa/Evento** desde la fila completa del principio a la columna central de la segunda fila (junto a _Fuente / Log Source_ y _MRSC (Criticidad)_), sustituyendo la posición del campo _Ofensa_.
- **Limpieza de campos duplicados:** Se eliminaron las entradas duplicadas de _Código Ticket_, _Tipo de operación_ y _Fecha_ en la sección inferior de detalles adicionales, dejando únicamente los campos de origen, destino, reputación y carga de evidencia.
- **Estilos responsivos:** Se incorporó la clase `.row-four-cols` en el SCSS para adaptar la nueva fila de 4 columnas de forma fluida a todo tipo de pantallas (desktop, tableta y móviles).

### Nomenclatura y reorden de Catálogos en Admin (CAT-NOMEN-REORG-144)

- **Título principal actualizado:** en `/main/admin/catalogs` se cambió el encabezado a **"Administración de Clientes y Catálogos"** para reflejar el alcance real del módulo.
- **Etiqueta de navegación renombrada:** en la consola administrativa, el acceso lateral se actualizó de **"Catálogos"** a **"Clientes y Catálogos"**.
- **Pestañas reorganizadas en orden operativo:** el `mat-tab-group` quedó en el orden **Clientes**, **Tipos de Operación**, **Alertas y Mantenimientos**, **Tipo de Eventos**.
- **Renombre funcional de Eventos:** la pestaña **"Eventos"** se renombró a **"Tipo de Eventos"** y su encabezado interno también fue actualizado para mantener consistencia visual y semántica.

## [v1.5.79-beta] - 2026-05-21

### Ampliación de Timeline en Vista Resumen Semanal (SHIFT-GANTT-TIMELINE)

- **Timeline extendido de 7 a 10 días:** Se modificó la vista de resumen semanal (Gantt) para mostrar la semana actual completa + 3 días de la próxima semana, proporcionando mayor visibilidad anticipada de asignaciones próximas.
- **Mejor distribución visual:** La semana próxima ahora ocupa ~30% del espacio timeline en lugar de ~14%, permitiendo una mejor visualización de turnos y asignaciones en el corto plazo.
- **Mantención de funcionalidad:** Se preservó toda la lógica de cálculo de posiciones, colores de estado y línea del día actual, escalando proporcionalmente los 10 días en lugar de 7.

## [v1.5.78-beta] - 2026-05-20

### Mejoras en Selector de Asignación para Especialista TI (SHIFT-TI-SEL-136)

- **Fuente correcta del directorio centralizado:** Se corrigió el selector de rol Especialista TI (`TI`) para cargar contactos internos desde el **directorio centralizado** en lugar de limitarse a 3 usuarios del sistema. Ahora muestra 20+ personas reales con datos completos.
- **Visualización de nombre completo + teléfono:** Las opciones del dropdown ahora muestran formato `Nombre Completo • Teléfono` (ej: "Ana Pérez • +56912345678"), facilitando la identificación correcta de personas. Se agregó clase CSS `.option-phone` para estilos legibles en gris secundario.
- **Asignación directa desde directorio para TI:** Se modificó la lógica de validación en `saveWeeklyAssignment()` para permitir que TI asigne contactos internos del directorio sin buscar coincidencia en tabla de usuarios del sistema, evitando error "Asígnalo desde Analistas Internos (Usuarios)".
- **Organización visual mejorada:** Se separó visualmente "Personas Externas" de "Directorio Interno" en secciones distintas del selector cuando aplica, mejorando la experiencia de selección.

### Corrección de Barras de Progreso en Turnos Próximos a Iniciar (SHIFT-PROX-137)

- **Barras funcionales:** Se implementó cálculo de progreso para la sección "Próximos Turnos a Iniciar" utilizando la fórmula `progress = (tiempo restante hasta inicio) / (duración total) × 100`. Anteriormente estaban hardcodeadas a 0% y no se llenaban.
- **Consistencia visual:** Ambas secciones (Próximos a Terminar y Próximos a Iniciar) ahora aplican el mismo sistema de colores dinámicos: verde para >80%, amarillo para 50-80%, rojo para <50%.
- **Cálculo preciso:** El progreso refleja qué tan cercano está el turno a su inicio en relación a su duración total, proporcionando feedback temporal correcto al operador.

## [v1.5.77-beta] - 2026-05-21

### Migración y mejoras UX de Gestión de Turnos Semanales (SHIFT-MOVE-124 a SHIFT-NAV-135)

- **Migración de Turnos Semanales (SHIFT-MOVE-124):** Se migró la funcionalidad de turnos semanales desde Escalación hacia `/main/admin/work-shifts`, eliminando dependencias obsoletas y manteniendo total compatibilidad de datos.
- **Layout Dashboard en 2 Columnas (SHIFT-UX-125):** Rediseñado `/main/admin/work-shifts` con una estructura visual moderna de 2 columnas (panel central y editor lateral) adaptativa y con micro-animaciones premium.
- **Vista Resumen Semanal en Gantt (SHIFT-GANTT-126):** Implementado un timeline tipo Gantt para el resumen semanal, con visualización por rol/analista, colores según estado (En Curso, Próximo, Pasado) y una línea roja vertical destacada para el Día Actual con su fecha legible.
- **Tarjetas de Turnos por Proximidad (SHIFT-PROX-127):** Agregadas tarjetas de "Turnos Próximos a Terminar" y "Próximos Turnos a Iniciar" ordenadas cronológicamente, con barras de progreso y temporizador de cuenta regresiva/inicio.
- **Formato de Datos de Asignación (SHIFT-FORMAT-128):** Incorporado un bloque de ayuda contextual detallada que describe el formato esperado de datos de turnos para minimizar errores.
- **Editor de Asignación Lateral (SHIFT-EDITOR-129):** Creado un panel lateral para agregar y editar turnos, integrando validación estricta de solapes de horario, rangos de fecha inválidos, autocomplete desde el directorio y disponibilidad de analistas.
- **Acciones y Feedback de Persistencia (SHIFT-SAVE-130):** Añadido botón primario con estado de carga (loading) y notificaciones emergentes de éxito/error al guardar cambios, forzando la actualización instantánea de la interfaz.
- **Filtros Rápidos (SHIFT-FILTER-131):** Implementado un buscador y filtros interactivos por Persona y Rol para depurar la lista de asignaciones rápidamente sin recargas de página.
- **Tabla Detallada de Asignaciones (SHIFT-TABLE-132):** Diseñada una MatTable completa con columnas de Estado (con pills de color), Semana, Rol, Persona, Comentarios y Acciones (editar, eliminar).
- **Consistencia de Datos (SHIFT-DATA-133):** Garantizado que el timeline de Gantt, las tarjetas de proximidad y la tabla detallada se alimenten de la misma fuente de datos de asignación sincronizada.
- **Texto y Labels en Español (SHIFT-I18N-134):** Normalizados todos los textos, ayudas, estados y mensajes de validación de turnos a español neutro.
- **Integración con Navegación Global (SHIFT-NAV-135):** Pulida la integración visual de la vista de turnos con el shell, el menú lateral y la barra superior del sistema.
- **Optimización de Ancho de Pantalla y Legibilidad:** Ampliado el ancho máximo de la consola administrativa a 1750px y optimizado el tamaño de la tipografía del diagrama Gantt (incrementando las etiquetas y textos a 13px/14px) para aprovechar al máximo las pantallas de escritorio sin comprimir textos.
- **Compilación e Integración Docker exitosa:** Se validó la compilación del frontend dentro del contenedor Docker sin advertencias ni errores.

## [v1.5.76-beta] - 2026-05-20

### Consolidación y mejoras UX de Clientes, Escalación y Reportes (CAT-INT-115 a ESC-FLOW-123)

- **Cliente Interno Único (CAT-INT-115):** Implementada validación en base de datos, API de backend y formularios reactivos en frontend para impedir la activación de más de un Cliente Interno de forma concurrente.
- **Correo CC Global Obligatorio (CAT-INT-116):** Agregada configuración y validación estricta de múltiples correos electrónicos en formato CC global para el Cliente Interno. Se importó `MatError` y se definieron getters booleanos específicos en el componente `CatalogAdminComponent` para solucionar fallos en compilación estricta en producción.
- **Unificación de Nomenclatura a "Cliente" (CAT-UX-117):** Eliminada la terminología técnica "Log Source" / "Fuente de Logs" de la interfaz de administración de catálogos, sustituyéndola por la palabra funcional "Cliente".
- **Visualización Destacada (CAT-UX-118):** Se integró un badge con colores distintivos en la tabla de clientes para resaltar al Cliente Interno junto con sus correos de copia global configurados.
- **Selector Simplificado de Clientes (ESC-UX-119):** Removidos los campos redundantes (buscador de texto + combo) en Escalación Simple y reemplazados por un único campo autocomplete responsivo para seleccionar el cliente.
- **Carga de CC y Autocompletado de Contactos (ESC-DATA-120):** Automatizado el pre-llenado de los campos CC con los correos del Cliente Interno en el generador de reportes. Se integró `MatAutocompleteModule` para autocompletar rápidamente direcciones desde el Directorio Central en los campos destinatarios del Boletín y Reporte de Incidentes.
- **Optimización de Layout (ESC-LAYOUT-121):** Retirado el bloque obsoleto "Clientes (fuente única)" para maximizar el espacio vertical disponible y se ajustaron las tablas de servicios de escalación a un tamaño máximo contenido (`max-height: 250px`) con barras de desplazamiento y cabeceras fijas.
- **Reorganización y Limpieza de Pestañas (ESC-TABS-122):** Reordenadas y renombradas las pestañas a "Flujo de Correos" y "Flujo de llamadas". Se eliminó completamente la pestaña de "Turnos Internos" (migrada previamente a `/main/admin/work-shifts`), limpiando todas sus importaciones y referencias para mantener un empaquetado optimizado.
- **Secuencia y Estado de Configuración del Flujo (ESC-FLOW-123):** Añadida numeración de secuencia secuencial (`Paso 1`, `Paso 2`...) en cada elemento de la lista y se programaron badges de validación dinámica (`Configurado` / `Incompleto`) basados en si la tarjeta tiene los datos de contacto mínimos obligatorios para operar.
- **Estabilidad de Docker en Producción:** Verificado el empaquetado de producción de toda la aplicación ejecutando `docker compose build --no-cache && docker compose up -d` de forma exitosa.

## [v1.5.75-beta] - 2026-05-19

### Auditoria: clasificacion correcta para Escalacion y mayor cobertura de eventos

- **Correccion de clasificacion visual en `/main/audit-logs`:** acciones realizadas en Escalacion/RACI/turnos/flujo ya no aparecen como checklist por arrastre de eventos no representativos; ahora se muestran bajo categoria **Escalacion** con textos legibles.
- **Nuevos eventos de lectura auditables en Escalacion (backend):** se agrego trazabilidad explicita para vistas clave: `escalation.view.service.read`, `escalation.view.internal_shifts.read`, `escalation.view.contacts.read`, `escalation.view.raci.read`, `escalation.view.flow.read`, `escalation.admin.raci.read`, `escalation.admin.rules.read`, `escalation.admin.assignments.read`.
- **Etiquetas humanas para eventos de Escalacion (frontend):** la columna `Tipo / Razon / Detalles` ahora traduce esos eventos a descripciones operativas claras (por ejemplo, _Consulta de matriz RACI_ o _Consulta de reglas de escalacion_).

### Checklist y fallback de auditoria: legibilidad y semantica real

- **Checklist realizado visible como tal:** los eventos de envio/completitud (`shiftcheck.submit`, `shiftcheck.complete`, `checklist.complete`) ahora se presentan como **CHECKLIST REALIZADO** con metrica verde/rojo cuando existe.
- **Metadata enriquecida para checklist enviado:** se agrega `checklistName` en auditoria de `shiftcheck.submit` para identificar claramente que checklist se completo.
- **Fallback generico mejorado:** cuando un evento no tiene plantilla especifica, se humaniza el nombre del evento y se muestran detalles utiles de metadata, evitando mensajes ambiguos como "accion completada" sin contexto.

### Cobertura adicional de auditoria en Directorio y Complementos

- **Directorio centralizado:** se registran consultas de listado y detalle (`directory.central.list.view`, `directory.central.detail.view`) para dejar evidencia de acceso operativo.
- **Complementos:** se registran consulta de listado activo y detalle por slug (`complement.list.view`, `complement.detail.view`) para mejorar trazabilidad de uso.

## [v1.5.74-beta] - 2026-05-18

### Boletines: agrupacion por dominio con control operativo en UI

- **Nuevo modo de envio agrupado por dominio en `/main/report-generator`:** se incorporo opcion **"Unir destinatarios por dominio"** para boletines. Cuando esta activa, el backend agrupa destinatarios `Para` por dominio exacto y envia un correo por grupo; cuando se desactiva, el flujo vuelve a modo **1:1**.
- **Comportamiento por defecto seguro para reducir ruido de copia:** el selector queda habilitado por defecto (ON), minimizando copias repetidas en `CC` cuando existen multiples destinatarios del mismo dominio.
- **Sin `CCO` por diseno:** el flujo mantiene solo `Para` y `CC`, respetando el comportamiento operacional definido para el modulo.

### Validaciones de destinatarios reforzadas (Para vs CC)

- **Bloqueo explicito de correos repetidos entre `Para` y `CC`:** se agrego validacion en frontend y backend para impedir enviar si el mismo correo aparece en ambos campos.
- **Feedback inmediato al operador:** la UI muestra mensaje de error claro con la lista de correos en conflicto y deshabilita el boton de envio mientras exista inconsistencia.

### UX de envio y trazabilidad mas precisas

- **Etiqueta del boton dinamica por modo:** en Boletin, el CTA cambia entre **"Enviar boletines (por dominio)"** y **"Enviar boletines (1:1)"** segun el estado del selector.
- **Mensajeria de ayuda alineada al modo real:** se ajusto el texto de apoyo de `CC` para que sea correcto tanto en envios agrupados como en 1:1.
- **Conteo de resultados corregido en backend:** el resumen de envio ahora contabiliza exitos/fallos por destinatario real en `Para` usando metadatos `accepted/rejected` del transporte SMTP, evitando sobrecontar lotes agrupados como exito total cuando hay rechazos parciales.
- **Comentarios tecnicos actualizados:** se normalizaron descripciones del endpoint `POST /api/reports/newsletter/send` para reflejar comportamiento dual (1:1 o agrupado por dominio).

## [v1.5.73-beta] - 2026-05-18

### Hotfix UX en ayuda contextual del generador de reportes

- **Tooltip de destinatarios alineado a la guía rápida:** en `/main/report-generator` (modo Boletín), los tooltips de los botones `Para` y `CC` dentro de `Contactos guardados` y `Listas de correo` ahora respetan el estado de `Ver guía rápida`. Antes podían mostrarse aunque la ayuda contextual estuviera deshabilitada; ahora solo aparecen cuando la guía está activa.

### Documentación operativa sincronizada

- **README y screenshots actualizados:** se alinearon novedades recientes, referencias documentales y metadatos visuales de `docs/SCREENSHOTS.md` con el estado actual del producto.
- **Guías técnicas ajustadas a baseline real:** `docs/SETUP.md` y `docs/DEPLOY.md` se actualizaron para reflejar `Node.js 22 LTS+`, dependencia frontend Angular `20.3.18` y notas de migración Mongo aplicables a instalaciones históricas.
- **Runbook y troubleshooting corregidos:** se normalizaron referencias de acceso por puerto para entorno Docker y desarrollo local en `docs/RUNBOOK.md` y `docs/TROUBLESHOOTING.md`.
- **API y gobernanza al día:** se documentaron endpoints operativos vigentes (`GET /api/smtp/password`, `POST /api/system/rate-limit-reset`) y se actualizó la marca de vigencia en `docs/UI-GOVERNANCE.md`.

## [v1.5.72-beta] - 2026-05-14

### Migracion completa a pnpm 11 por seguridad y consistencia operativa

- **Estandar de gestor de paquetes unificado:** se migro el proyecto para operar con `pnpm` como gestor unico, eliminando el uso operativo de `npm`/`npx` en flujos de instalacion y ejecucion.
- **Version fijada y controlada:** se dejo `pnpm@11.0.0` como version objetivo para asegurar reproducibilidad entre entornos locales, CI y contenedores.
- **Guard de instalacion en `preinstall`:** se incorporo validacion del `user agent` para bloquear instalaciones fuera de `pnpm 11`, reduciendo riesgo de drift de dependencias.
- **Docker alineado a la politica de paquetes:** los `Dockerfile` pasan a preparar/usar `pnpm 11` via `corepack` y ejecutar `pnpm install --frozen-lockfile`.
- **Lockfiles por contexto de build:** se mantiene lockfile por paquete (`backend`, `frontend`, `Extras/complement-stub`) para preservar builds independientes y deterministas.
- **Documentacion y operacion actualizadas:** se ajustaron guias y convenciones internas para reflejar que la operacion oficial del repo es sobre `pnpm`.

## [v1.5.71-beta] - 2026-05-11

### SMTP: observabilidad real, diagnóstico útil y UX operativa

- **Clasificación explícita de bloqueo de autenticación por política (M365):** en pruebas SMTP se agregó categorización específica `smtp_auth_policy` para errores tipo `535 5.7.139`, separándolos de credenciales inválidas y evitando diagnósticos ambiguos.
- **Metadatos de auditoría SMTP más completos:** los eventos de prueba SMTP registran categoría de falla, código SMTP, resultado y contexto de destinatarios para facilitar análisis post-incidente.
- **Visibilidad del motivo técnico en UI de auditoría:** la vista de auditoría ahora muestra el motivo detallado (`reason`) en eventos de correo/SMTP y etiqueta explícitamente resultados de `SMTP TEST`.
- **Filtro de categoría `mail` ampliado:** el backend incluyó también eventos `.email.` en consultas de auditoría para no ocultar fallas reales de envío/prueba.
- **Revelado seguro de contraseña SMTP para administradores:** nuevo endpoint `GET /api/smtp/password` (solo admin) para ver la contraseña almacenada bajo demanda; se agregó trazabilidad de acceso en auditoría.
- **Diagnóstico frontend alineado al backend:** la pantalla de configuración SMTP reconoce y muestra `SMTP_AUTH_POLICY` con recomendación operativa específica.
- **Menos fricción en formulario SMTP:** se agregó opción para usar automáticamente el correo de `Usuario SMTP` como `Email Remitente`, evitando doble ingreso del mismo correo. Si está activa, el remitente se autocompleta y queda bloqueado para mantener consistencia; puede desactivarse para casos avanzados.

### Backup/Restore: evidencia explícita de restauración de secretos

- **Respuesta y auditoría de restore/import enriquecidas:** se añadieron campos `restoredUploads`, `restoredGlobal`, `restoredSecrets` y `keyringPresentAfterRestore` para verificar de forma explícita qué se repuso tras una recuperación.
- **Trazabilidad de restauración de keyring:** se dejó evidencia operativa de presencia de `encryption-keyring.json` después de restore/import, reduciendo falsos diagnósticos sobre pérdida de credenciales cifradas.

## [v1.5.70-beta] - 2026-05-11

### Hotfix SMTP post-restore: 400 al desactivar y diagnóstico incompleto

- **Restore completo de credenciales cifradas entre entornos:** se implementó `encryption-keyring.json` persistente en `/secrets` y fallback de descifrado multi-llave en `utils/encryption.js`. Con esto, al restaurar un backup completo (incluyendo `/secrets`) se pueden recuperar contraseñas SMTP e integraciones aunque cambie `ENCRYPTION_KEY` del entorno destino.
- **400 en `POST /api/smtp` al desactivar:** se corrigió validación interna que seguía exigiendo `password` aun con `isActive=false`.
- **Desactivación resiliente tras restore:** ahora el guardado en modo desactivado no bloquea por ausencia de contraseña descifrada y conserva la contraseña cifrada existente para una futura reactivación.
- **Auditoría detallada del guardado SMTP:** se añadieron eventos `smtp.config.save.attempt`, `smtp.config.save.rejected`, `smtp.config.save.success` y `smtp.config.save.error` para trazar intento, rechazo funcional (400), éxito y excepción con metadata de contexto.
- **Diagnóstico frontend más útil:** cuando backend responde `Errores de validación`, la UI muestra el campo/motivo concreto en lugar de solo `SMTP_UNKNOWN`.
- **Corrección de clasificación SMTP en UI:** errores de autenticación de proveedor (ej. `535 5.7.139 Authentication unsuccessful` de Outlook) ahora se clasifican como `SMTP_AUTH` en vez de `SMTP_THROTTLED`, evitando recomendaciones operativas incorrectas.

## [v1.5.69-beta] - 2026-05-11

### Hotfix backup/restore: Directorio Global y borrado previo real

- **Causa raíz identificada:** la colección `DirectoryContact` (fuente de `/main/escalation/directory`) no estaba incluida en `backup-manifest`, por lo que:
  - no se exportaba al crear backup,
  - no se restauraba al recuperar backup,
  - y tampoco se purgaba en `clearBeforeRestore`/factory reset.
- **Fix aplicado:** se agregó `directoryContacts` al manifiesto central de backup, unificando create/import/restore/purge sobre esa colección.
- **`clearBeforeRestore` robustecido:** la ruta de restore/import ahora normaliza flags booleanos (`true`, `"true"`, `1`, `"1"`, etc.) para evitar falsos negativos de limpieza previa.
- **Limpieza física alineada en import ZIP:** al importar con `clearBeforeRestore=true`, además de DB se limpia también el filesystem restaurable (`uploads`, `global`, `secrets`) antes de copiar.
- **Persistencia de carpeta global en Docker:** se agregó volumen `./.data/global:/app/global` para evitar pérdida del contenido físico de `global/` al recrear contenedores.
- **UX de recuperación mejorada en Directorio:** la acción `Sincronizar y consolidar`, cuando el directorio está vacío y el usuario es admin, reconstruye desde escalación antes de consolidar/sincronizar usuarios.

## [v1.5.68-beta] - 2026-05-11

### Backup y recuperacion operativa reforzada

- **Importacion ZIP estable para respaldos grandes:** se corrigio el `413 Request Entity Too Large` en importacion por archivo elevando el limite de `nginx` a `100M` y ampliando timeouts de proxy a `300s`.
- **`clearBeforeRestore` ya funciona tambien al importar archivo:** el checkbox de borrado previo ahora viaja en `multipart/form-data` y el backend limpia las colecciones antes de reinsertar cuando corresponde.
- **Historial de backups consistente en Docker/Windows:** `GET /api/backup/history` ahora usa `birthtime` valido con fallback a `mtime`, evitando fechas erroneas tipo `31-12-1969`.
- **Cobertura ampliada del backup completo:** los ZIP manuales y automaticos incluyen base de datos, `uploads/`, `secrets/` y tambien el directorio opcional `global/` cuando existe en despliegues productivos.
- **Restore/import fisico mas fiel:** al restaurar o importar un ZIP, el sistema repone recursivamente `uploads/`, `secrets/` y `global/`, manteniendo logos, certificados TLS, artefactos publicados y recursos compartidos del despliegue.
- **Purge seguro para continuidad operativa:** la purga total ahora limpia tambien `global/` y recrea la cuenta administrativa por defecto usando las variables de `.env`, evitando quedar sin acceso tras un wipe controlado.

### SMTP con interruptor operacional real

- **Desactivacion sin borrar configuracion:** la configuracion SMTP ahora puede guardarse con `isActive=false`, quedando visible en UI/API pero sin habilitar envios reales.
- **Sin prueba forzada al desactivar:** guardar una configuracion desactivada ya no obliga a pasar un test SMTP en vivo.
- **Reactivacion sin perder credenciales:** si ya existe configuracion almacenada, el backend reutiliza la contraseña cifrada previa cuando el campo password se deja vacio al volver a guardar.
- **Respeto centralizado del estado inactivo:** el flujo comun de envio de correo dejo de tratar una config desactivada como si pudiera hacer fallback implicito a otra fuente SMTP habilitada.

### Directorio global con edicion contextual en fila

- **Nuevo contacto arriba, edicion donde corresponde:** el formulario superior queda reservado para altas; al editar un contacto existente en `/main/escalation/directory`, el editor aparece inline justo debajo de la fila seleccionada.
- **Menos friccion en listas largas:** se evita el salto al inicio de pagina al modificar contactos ubicados al final del directorio.
- **Cierre rapido del editor contextual:** pulsar nuevamente editar sobre la misma fila permite abrir/cerrar el formulario inline sin perder el contexto visual.

### Documentacion operativa sincronizada con boletines

- **README y docs tecnicos alineados:** se actualizaron las guias para reflejar el estado actual del Boletin de Seguridad, incluyendo `CC` interno opcional, seleccion rapida desde agenda preventiva/listas de correo y el flujo 1:1 por destinatario.
- **Arquitectura y API consistentes:** `docs/API.md` y `docs/ARCHITECTURE.md` ahora describen el payload real de `newsletter/send`, el uso opcional de `cc[]` y el comportamiento operativo del envio.

## [v1.5.67-beta] - 2026-05-07

### Directorio → Usuarios: sincronización retroactiva de teléfonos (`DIR-SYNC-113`)

- **Bug corregido:** los teléfonos editados en el Directorio Global de Contactos para contactos de origen `User` nunca se propagaban hacia el modelo `User` en la colección de Gestión de Usuarios, quedando el campo `phone` en `null` indefinidamente.
- **Causa raíz:** el controlador `updateDirectoryContact` retornaba `403 Forbidden` para cualquier intento de edición sobre contactos con `source='User'`, impidiendo tanto la actualización directa como la propagación en cascada.
- **Solución implementada:**
  - Se levantó la restricción absoluta: contactos `source='User'` ahora permiten edición de los campos `phone`, `company`, `type`, `scope` e `isFavorite` desde el directorio.
  - Después de guardar el `DirectoryContact`, si el origen es `User`, se ejecuta `User.updateMany({ email }, { $set: { phone } })` para mantener consistencia entre ambas colecciones.
  - Se agregó endpoint `POST /api/directory/sync-users-from-directory` (con `requireDirectoryWrite`) que realiza backfill retroactivo: recorre todos los contactos internos con email y propaga su teléfono al usuario correspondiente, sobrescribiendo `null`.
  - Se encadenó el backfill en el flujo `syncAndMergeDirectoryNow()` del frontend: al pulsar **"Sincronizar y consolidar"**, primero se fusionan duplicados y luego se ejecuta la sincronización retroactiva de teléfonos.
- **Archivos modificados:**
  - `backend/src/controllers/directoryContactController.js` — lógica de update parcial + función `syncUsersFromDirectoryNow`.
  - `backend/src/routes/directory.js` — ruta `POST /sync-users-from-directory`.
  - `frontend/src/app/services/directory.service.ts` — método `syncUsersFromDirectory()`.
  - `frontend/src/app/pages/escalation/escalation-admin-simple/escalation-directory-tab.component.ts` — encadenamiento del backfill en consolidación.

### UX y correcciones menores (`UX-FIX-114`)

- **Placeholder corregido en Contactos:** se reemplazó `"Ej: SIGMA"` por `"Ej: ACME, Cliente X"` en el campo _Empresa_ del formulario de contactos de escalación.
- **Espaciado en leyenda de directorio:** se agregó `margin-bottom` al subtítulo de la sección para separarlo visualmente del primer botón de acción.
- **Visibilidad condicional de Delta:** el selector de cliente derivado (`Delta`) ya no se muestra si no hay cliente principal seleccionado; se agregó `onClientSearchChange()` que limpia `selectedClient` al borrar el campo de búsqueda.
- **Botón "Sincronizar y consolidar" no destructivo:** se desacopló del proceso de rebuild completo; ahora solo ejecuta `mergeDuplicates()` para no sobreescribir datos manuales vigentes.

## [v1.5.66-beta] - 2026-05-07

### Fix: autocomplete de destinatarios múltiples en Automatización de Turnos (`ESC-SHIFT-112`)

- **Bug corregido:** al seleccionar un segundo o tercer correo desde el directorio en los campos _Destinatarios_ y _CC_ de la sección "Automatización de Envío de Turnos", el valor seleccionado sobreescribía los correos ya ingresados en lugar de agregarlos a la lista.
- **Causa raíz:** `mat-autocomplete` reemplaza el valor del `formControl` con la opción elegida **antes** de ejecutar el callback `(optionSelected)`, dejando sin contexto a `applyEmailToControl` para reconstruir la lista acumulada.
- **Solución:** se introdujeron los campos `_recipientsRaw` y `_ccRaw` que cachean el valor raw del input en cada evento `(input)`. Al seleccionar una opción, `applyEmailToControl` usa el caché en vez del valor del control (ya sobreescrito por Material), elimina el token parcial de búsqueda, agrega el email completo sin duplicar, y actualiza el caché para que selecciones subsiguientes también funcionen correctamente.
- **Archivos modificados:** `frontend/src/app/pages/escalation/escalation-admin-simple/escalation-shifts-tab.component.ts`.

## [v1.5.65-beta] - 2026-05-07

### Programación de envío automático de turnos (`ESC-SHIFT-111`)

- **Backend: Programador de reportes integrado:**
  - Implementación de `escalationScheduleScheduler.js` con `node-cron` para monitorear y disparar envíos automáticos según la configuración de cada cliente.
  - Nuevo motor de plantillas en backend usando **MJML** para asegurar reportes responsivos y profesionales.
  - Integración en `server.js` para inicialización automática al arranque.
- **Frontend: Panel de automatización completo:**
  - Nueva sección "Automatización de Envío de Turnos" en el administrador de turnos semanales.
  - Formulario reactivo con validaciones para frecuencia (semanal/mensual), día, hora y gestión de múltiples destinatarios (manual + directorio).
  - Acción **"Enviar Ahora"** para disparar manualmente el reporte y validar la configuración al instante.
  - Extensión de `AppConfig` para soportar `escalationScheduleAutomation` con seguimiento de `lastSentAt`.
  - Actualización de interfaces TypeScript en `config.model.ts`.

- **Excelencia Visual y UX (Polished Interface):**
  - **Diseño Premium**: Panel de automatización con jerarquía visual clara, usando bordes de acento (`border-left`) y fondos suavizados (`var(--surface-muted)`) para destacar la sección.
  - **Badges Inteligentes**: Indicadores de estado dinámicos (Activo/Inactivo) con colores semánticos (`cdc-verde`) y tipografía de alto contraste.
  - **Layout Responsivo**: Grilla adaptativa (`grid-template-columns`) que asegura una visualización perfecta tanto en pantallas de escritorio como en dispositivos móviles.
  - **Micro-interacciones**: Estados de carga integrados en botones y feedback visual inmediato tras el envío manual o guardado de configuración.
  - **Tipografía y Espaciado**: Alineación estricta con el _design system_ del SOC, usando tokens de espaciado y radios de borde consistentes.

## [v1.5.64-beta] - 2026-05-06

### Directorio: permisos finos por cargo y gobierno de internos (`DIR-RBAC-106`)

- **Matriz RBAC aplicada en backend para `/api/directory`:**
  - `admin`: crear/editar/eliminar (con restricción de contactos provenientes de `Users`).
  - `qa nivel 1`, `qa nivel 2`, `customer success manager (csm)`: crear/editar, sin eliminar.
  - `n2`, `n3`, `jefe area`, `gerente area`, `arquitecto siem`: crear/editar/eliminar.
  - resto de perfiles: solo lectura.
- **UI alineada a backend:** botones/formularios de directorio se habilitan/deshabilitan según permiso efectivo del usuario (no solo visibilidad).
- **Internos protegidos correctamente por origen:** la regla de bloqueo dejó de depender de `type=Internal` y ahora usa `source='User'` para permitir casos válidos de listas internas manuales.

### Directorio: dimensión de ámbito y origen de contacto (`DIR-MODEL-107`)

- **Modelo `DirectoryContact` ampliado** con:
  - `scope`: `Internal | External` (ámbito del contacto/lista),
  - `source`: `User | Manual | Sync` (origen del dato).
- **Configuración editable en UI:** formulario de directorio ahora permite definir `Ámbito` para distinguir, por ejemplo, listas internas vs listas externas de cliente.
- **Sincronización de usuarios reforzada:** usuarios sincronizados al directorio quedan marcados como `type=Internal`, `scope=Internal`, `source=User`.

### Duplicados: consolidación avanzada y control manual (`DIR-DEDUP-108`)

- **Lógica de deduplicación mejorada:** se reemplazó agrupación simple por una consolidación conectada (multi-clave) que une registros por `name`, `email`, `name+phone` y `name+company`.
- **Fusión por “registro más completo”:** al consolidar, se conserva el contacto con mejor densidad de datos y se completan campos faltantes desde los duplicados.
- **Conservación de semántica:** en merges se priorizan `type`, `scope` y `source` según jerarquía definida para no degradar calidad del dato.
- **Nuevo endpoint manual:** `POST /api/directory/merge-duplicates` para ejecutar consolidación a demanda.
- **Nuevo botón en UI:** `Consolidar duplicados` en `/main/escalation/directory`, con feedback de resultado (`grupos fusionados`, `registros eliminados`).

### UX operativa y navegación (`DIR-UX-109`)

- **Vista directorio más operativa:** paginación ajustada a `50 / 100 / Todos` con comportamiento coherente cuando se selecciona `Todos`.
- **Copia rápida mejorada:** nombre/correo/teléfono del directorio permanecen copiables con snackbar de confirmación.
- **Selector de cliente unificado en vista de escalación:** en `/main/escalation/view` se unificaron “buscar” y “seleccionar” en un único campo autocomplete (cliente principal y cliente de RACI).

### Integridad de actualización cruzada (`DIR-PROP-110`)

- **Edición en fuente de verdad con propagación extendida:** actualizar un contacto en directorio propaga cambios de nombre/correo/teléfono a:
  - `Contact`,
  - `ExternalPerson`,
  - personas embebidas en `RaciEntry`,
  - `CatalogLogSource.escalationFlow` (pasos `unique` y `pool`).
- **Objetivo:** evitar inconsistencias como el mismo contacto con variantes de nombre/datos en distintos módulos operativos.

### Calidad de consolidación, filtros, UX y auditoría (`DIR-QA-111`)

- **Consolidación más confiable:** el merge de duplicados ahora ignora valores basura (`-`, `n/a`, `null`, etc.) para no degradar correo/empresa/teléfono en el registro final.
- **Filtro por empresa en directorio:** se añadió filtro dedicado `Empresa` en `/main/escalation/directory`, combinado con búsqueda, tipo y paginación.
- **Acción unificada operativa:** se reemplazaron acciones separadas por botón único `Sincronizar y consolidar` (rebuild + merge en secuencia), con estados de progreso y mensaje de resultado.
- **Toolbar del directorio reordenado:** nueva distribución visual de filtros y acciones para mejorar legibilidad, alineación y comportamiento responsive.
- **Auditoría del directorio central habilitada:** ahora se registran eventos en Audit Log para crear/editar/eliminar/sincronizar/consolidar (`directory.central.create|update|delete|rebuild|merge_duplicates`) con metadata contextual.

## [v1.5.63-beta] - 2026-05-06

### Directorio Centralizado como fuente de verdad operativa (`DIR-SSOT-101`)

- **CRUD visible y utilizable en UI:** se habilitó alta/edición/eliminación directa del directorio en frontend (con formulario y acciones por fila).
- **Sincronización histórica consolidada:** el proceso `rebuild-from-escalation` ahora incorpora también usuarios activos operativos (`admin`, `user`, `auditor`) al directorio con tipo `Internal`.
- **Auto-sync de usuarios a directorio:** al crear/reactivar/actualizar usuarios desde Admin, se sincronizan automáticamente al directorio como `Internal`.
- **Autocompletado extendido en formularios:** integración de directorio en Flujo dinámico, Contactos de escalación, Agenda preventiva, RACI y Personas externas; selección autocompleta campos relevantes.
- **Selector común “Usar contacto existente”:** se añadió selector rápido de directorio para rellenar formularios con un click.

### Propagación automática de cambios y borrados (`DIR-PROP-102`)

- **Sin F5 en Admin Escalación:** al crear/editar/eliminar desde directorio se refrescan automáticamente los bloques operativos (contactos, agenda, externos, RACI y flujo dinámico).
- **Borrado en cascada desde directorio:** eliminar un contacto del directorio también elimina equivalentes en `Contact` (incluyendo agenda preventiva) para evitar registros huérfanos.
- **Actualización en cascada desde directorio:** editar nombre/correo/teléfono en directorio ahora propaga cambios a `Contact`, `ExternalPerson`, personas embebidas en `RaciEntry` y contactos de `CatalogLogSource.escalationFlow` (unique/pool).

### Separación funcional de módulo y mejoras UX (`DIR-UX-103`)

- **Directorio separado de Escalación Admin:** se removió la gestión de “fuente de verdad” desde `/main/admin/escalation` y se dejó en ruta/módulo dedicado.
- **Nueva entrada de navegación global:** se agregó `Directorio Centralizado` bajo `Generar Reporte` en menú principal (`/main/escalation/directory`), visible para usuarios autenticados.
- **Modo módulo independiente:** en `/main/escalation/directory` se adaptó cabecera, título/subtítulo y breadcrumb para identidad propia de “Directorio Global”.
- **Filtro y paginación del directorio:** se añadieron filtros por tipo (`Todos/Internos/Externos/Listas`), búsqueda y paginación visual (`10/20/50`, anterior/siguiente, rango mostrado).
- **Copia rápida al portapapeles:** nombre, correo y teléfono en la tabla del directorio son clickeables con feedback visual y snackbar de confirmación.
- **Localización visual:** etiquetas de tipo en español (`Interno`, `Externo`, `Lista`) y ajustes visuales para una apariencia más profesional.

### Reglas de gobierno y permisos del directorio (`DIR-RBAC-104`)

- **Internos protegidos por diseño:** contactos `Internal` no se editan ni eliminan desde directorio; su gestión permanece en módulo `Users`.
- **Backend con RBAC por cargo para directorio:**
  - `admin`: crear/editar/eliminar (excepto `Internal` por regla de negocio).
  - `qa nivel 1`, `qa nivel 2`, `customer success manager (csm)`: crear/editar, sin eliminar.
  - `n2`, `n3`, `jefe area`, `gerente area`, `arquitecto siem`: crear/editar/eliminar.
  - perfiles fuera de matriz: solo lectura.
- **UI alineada a permisos reales:** botones/formularios de directorio se habilitan/deshabilitan según permiso efectivo de usuario/cargo.

### Estabilidad de build y Docker (`BUILD-DOCKER-105`)

- **Fix de compilación Angular:** se corrigió error `NG8002` por `matTooltip` no reconocido en `escalation-admin-simple` importando `MatTooltipModule`.
- **Verificación técnica:** compilación frontend y `docker compose build` ejecutados con resultado exitoso tras los cambios.

## [v1.5.62-beta] - 2026-05-06

### Escalación: flujo dinámico por cliente en Admin y View (`ESC-FLOW-090`)

- **Nuevo modelo por cliente:** se extendió `CatalogLogSource` con `escalationFlow[]` y `escalationLegend`, permitiendo persistir un flujo de llamados configurable por cliente sin crear colección adicional.
- **Nuevos endpoints backend:** se agregaron `GET /api/escalation/flow/:clientId` y `PUT/POST /api/escalation/flow/:clientId` para lectura y actualización completa del flujo por cliente.
- **Admin dinámico (`/main/escalation/admin`):** nuevo tab para configurar pasos de escalamiento con:
  - alta de pasos `unique` y `pool`,
  - edición de título/contactos/fecha-hora,
  - eliminación de pasos,
  - reordenamiento con `CdkDragDrop`,
  - edición anidada de contactos dentro de pools,
  - textarea de leyenda/recordatorio por cliente.
- **Vista operativa responsiva (`/main/escalation/view`):** carga del flujo configurado del cliente seleccionado y render en cards responsivas; los pools usan grid adaptativo para evitar desborde horizontal en móviles.
- **Contrato frontend tipado:** se incorporaron nuevos tipos (`EscalationFlowStep`, `EscalationFlowConfig`) y métodos en `EscalationService` para consumir/guardar la configuración.

### Corrección de compilación Docker (TypeScript estricto)

- **Causa:** durante `docker compose build`, Angular fallaba con `TS2345` en `escalation-admin-simple.component.ts` por inferencia de `type: string` en payload de flujo (`string` no asignable a `EscalationFlowStepType`).
- **Fix aplicado:** tipado explícito del payload como `{ flow: EscalationFlowStep[]; legend: string }` y retorno tipado en el `map`.
- **Resultado:** `docker compose build` completado exitosamente para `bitacorasoc-frontend` y `bitacorasoc-backend`.

## [v1.5.61-beta] - 2026-05-05

### Corrección SMTP: error TLS "wrong version number" al enviar correos (`SMTP-TLS-101`)

- **Causa raíz:** la ruta de envío real usaba `secure=true` cuando `useTLS` estaba activo, independientemente del puerto. En puertos STARTTLS (587, 2525) esto produce el error OpenSSL `tls_validate_record_header:wrong version number` porque TLS implícito y STARTTLS son protocolos distintos.
- **Corrección:** se centralizó la lógica TLS en `backend/src/utils/email.js` mediante el helper `resolveTransportSecurityOptions`: puerto 465 usa `secure=true` (TLS implícito); cualquier otro puerto usa `secure=false` + `requireTLS` según el flag `useTLS`.
- **Alineación test/send:** `backend/src/routes/smtp.js` (ruta de prueba SMTP) ahora reutiliza el mismo helper, eliminando la desalineación previa que ocultaba el problema durante la prueba pero lo manifestaba en el envío real.
- **Archivos modificados:** `backend/src/utils/email.js`, `backend/src/routes/smtp.js`.

## [v1.5.60-beta] - 2026-05-01

### Correcciones y mejoras operativas en Admin + Reportes (`UI-ADMIN-094`, `REP-AN-095`)

- **Usuarios / botón Cancelar:** en creación y edición de usuarios se corrigió contraste del botón cancelar para todos los temas (claro, sepia, rosa y oscuros), usando estilo de error consistente (fondo rojo + texto blanco).

### SMTP funcional en `/main/admin/smtp` (`SMTP-UX-096`)

- **Proveedor con presets reales:** el selector de proveedor ahora aplica configuración base útil (host, puerto y TLS) para `Office 365`, `Google Mail`, `Google Workspace`, `AWS SES`, `Mailgun`, `Elastic Email` y `Custom`.
- **Hints contextuales:** se añadieron ayudas por proveedor y placeholder dinámico para usuario SMTP según el preset elegido.
- **Contraseña con máscara y visibilidad:** el campo de contraseña ahora muestra máscara visual (`********`) cuando ya existe clave guardada y permite alternar mostrar/ocultar al ingresar una nueva.
- **Compatibilidad de clave guardada:** si hay configuración previa, se puede probar/guardar sin reescribir contraseña, manteniendo la almacenada.

### Catálogos y navegación administrativa (`UI-CAT-097`)

- **Catálogos:** se eliminó de `/main/admin/catalogs` la sección duplicada **Colores de Reportería** para evitar configuración redundante y conflictos.
- **Menú Tags:** se retiró la opción `/main/tags` del menú lateral principal sin eliminar la funcionalidad interna de tags ni sus datos.

### Escalación interna por CSV (`ESC-CSV-098`)

- **Plantilla descargable:** nuevo endpoint y acción en UI para descargar plantilla CSV de turnos internos.
- **Importación CSV de turnos:** nuevo flujo para cargar asignaciones semanales desde archivo CSV en `/main/admin/escalation`.
- **Validación de datos y upsert:** se valida estructura, persona/rol y ventana semanal; si ya existe una asignación del mismo rol+semana, se actualiza en vez de duplicar.
- **Resumen de importación:** respuesta con conteo de creados, actualizados y errores por fila para trazabilidad operativa.

### Reportes: expansión de analítica en `/main/reports` (`REP-AN-099`)

- **Nueva analítica de correos:** se agregó endpoint de agregación para boletines e incidentes con métricas de envíos y destinatarios.
- **Nuevas visualizaciones:** se incorporaron gráficas adicionales de generación por día, actividad horaria, destinatarios por tipo y distribución por cliente/dominio (según disponibilidad de metadata).
- **Cliente en reportes corregido:** se mejoró la resolución de cliente para incidentes usando metadata enriquecida y se evitó representar `Sin cliente` como categoría principal de cliente cuando no corresponde.
- **Fuente canónica para analytics:** la agregación de clientes/criticidad se alineó a eventos de envío efectivos para reducir ruido de eventos auxiliares.
- **Criticidad normalizada:** la representación de criticidad quedó restringida a niveles SOC esperados (`Bajo`, `Medio`, `Alto`, `Crítico`) para boletines y reportes.
- **Limpieza de UI solicitada:** se retiraron del panel de reportes los mensajes informativos de “registros sin criticidad” y “envíos sin cliente identificado”.

### Trazabilidad obligatoria de cliente en incidente (`REP-AN-100`)

- **Frontend:** el envío de reporte de incidente bloquea la acción si no hay cliente/log source seleccionado.
- **Backend:** `POST /api/reports/incident/send` valida y exige cliente/log source antes de procesar el envío.
- **Auditoría enriquecida:** se amplió metadata del envío con campos adicionales de cliente para mejorar atribución futura en analytics.

### Verificación técnica

- **Compilación frontend:** `npm run build` ejecutado exitosamente tras los cambios de esta versión.
- **Diagnóstico de errores en archivos tocados:** validación de workspace sin errores relevantes en los módulos intervenidos.

## [v1.5.59-beta] - 2026-05-01

### Documentación en código — comentarios de propósito y QA (`DOC-QA-093`)

- **Cobertura general:** Se añadieron encabezados de documentación (propósito del archivo, responsabilidades, notas QA) en el código fuente **JS/TS de primer nivel** del repositorio (backend, frontend, scripts y utilidades asociadas), excluyendo dependencias, caché de build y datos locales.
- **Pasada focalizada (seguridad y flujos críticos):** Comentarios tipo QA senior por bloques en puntos sensibles y de integración:
  - Backend: orden del pipeline en `server.js`, sanitización de entrada (`input-sanitizer.js`), autenticación JWT y roles (`auth.js`), complementos (`complement-auth.js`), rate limiting (`rate-limiter.js`), rutas `auth`, `entries`, `escalation`, despacho GLPI (`glpi-dispatch.js`), gestión de complementos (`complement-manager.js`), alertas por cliente (`clientAlertController.js`).
  - Frontend: interceptor HTTP (`auth.interceptor.ts`), alineación sesión vs guards (`auth.service.ts`), constatación documentada sobre guards (`auth.guard.ts`), generador de reportes (`report-generator.component.ts`), consola admin (`admin-console.component.ts`).
- **Alcance:** Solo comentarios; **sin cambios de lógica** ni de comportamiento de la aplicación.

## [v1.5.58-beta] - 2026-05-01

### Corrección: Login acepta contraseñas de cualquier longitud (`FIX-AUTH-092`)

- Se eliminó la validación `minLength(4)` del campo password en el formulario de login (`login.component.ts`). El campo acepta contraseñas de cualquier largo, dado que la restricción de longitud corresponde solo a la creación/cambio de contraseña, no a la autenticación.
- Se eliminó el mensaje de error "MINIMUM 4 CHARACTERS" del template de login (`login.component.html`) que bloqueaba el botón de submit y confundía al usuario cuando su contraseña tenía menos de 4 caracteres.

## [v1.5.57-beta] - 2026-05-01

### Auditoría completa del envío de reporte de incidente (`AUD-INC-091`)

- Se agregaron tres eventos de auditoría explícitos en el route `POST /api/reports/incident/send`, independientes del noise suppression de `email.js`:
  - `mail.incident.attempt` — se registra siempre al inicio del request, antes de cualquier procesamiento. Guarda quién inició el envío, cantidad de destinatarios, campos del reporte y cantidad de imágenes.
  - `mail.incident.sent` — se registra tras envío SMTP exitoso. Incluye destinatarios, adjuntos y paleta de colores usada.
  - `mail.incident.fail` — se registra ante cualquier error SMTP o error inesperado, con el mensaje de error y la fase donde ocurrió.
- Estos eventos son visibles en Auditoría → filtro **Mail / SMTP** y no están sujetos a supresión por reintentos.
- Se corrigió el alcance de la destructuración de `req.body` para que `subject` sea accesible en el bloque `catch` externo.

## [v1.5.56-beta] - 2026-05-01

### Selector de paleta de colores para el correo de incidente (`REP-INC-090`)

- **6 paletas curadas** implementadas en `incidentEmailTemplate.js`: `cdc-verde`, `noche-azul`, `slate-pro`, `carbon`, `indigo`, `bosque`. Cada paleta define todos los colores del email (fondo, cabecera, tarjetas, textos, evidencia, info adicional).
- **Backend — Modelo:** Se añadió el campo `incidentEmailPaletteKey` en `AppConfig` (Mongoose), con valor por defecto `cdc-verde`.
- **Backend — Rutas de config:** Se agregó validación y guardado del campo en `config.js`. La ruta `PUT /api/config` acepta y persiste la paleta seleccionada.
- **Backend — Template:** `buildIncidentEmail` y `buildIncidentEmailPreview` aceptan el parámetro `paletteKey`. La función `resolvePalette()` selecciona la paleta activa; si la clave no existe usa `cdc-verde` como fallback.
- **Backend — Reports:** Ambas rutas (`/incident/preview` y `/incident/send`) leen `config.incidentEmailPaletteKey` y lo pasan al template.
- **Frontend — Modelo:** Se añadió `incidentEmailPaletteKey?: string` a las interfaces `AppConfig` y `UpdateConfigRequest` en `config.model.ts`.
- **Frontend — Componente:** Se implementó en `settings.component.ts` el array `INCIDENT_PALETTES` con nombre, descripción y 5 swatches por paleta, junto con `selectIncidentPalette()` y `saveIncidentPalette()`.
- **Frontend — Template:** Panel de selección visual de paleta con grilla de tarjetas interactivas, indicador de selección activa (`check_circle`) y botón "Guardar paleta" con spinner.
- **Frontend — Estilos:** Las tarjetas de paleta usan variables CSS del sistema de temas (`--surface-muted`, `--border-color`, `--text-primary`, `--text-secondary`, `--accent-color`), garantizando coherencia visual en los tres temas del app (oscuro, claro, sepia).
- **Fix visual:** Se eliminó el uso de valores hardcodeados (`#1e1e2e`, `rgba(92,107,192,...)`) que rompían la apariencia en temas claro y sepia.
- **Fix UI:** Se eliminó el checkbox "Aplicar a: Reporte de Incidente" del panel "Colores del Boletín de Seguridad", que era redundante con el nuevo selector de paleta dedicado.

## [v1.5.55-beta] - 2026-05-01

### Modernización y Refactorización del Reporte de Incidentes (`REP-INC-089`)

- **Migración a MJML:** Se sustituyó la generación de HTML manual en el frontend por un motor de plantillas MJML en el backend (`incidentEmailTemplate.js`). Esto asegura consistencia total y diseño responsive en clientes estrictos como Outlook y Gmail, eliminando problemas de imágenes rotas o renderizado defectuoso.
- **Previsualización Real (Preview Endpoint):** Se implementó un nuevo endpoint (`/api/reports/incident/preview`) que el frontend consume para mostrar en tiempo real la previsualización del correo, garantizando que lo que se ve en la web es exactamente lo que llegará al destinatario.
- **Imágenes Integradas por CID:** Las evidencias ahora se envían incrustadas nativamente mediante `Content-ID` (CID) en lugar de Base64 crudo en el HTML, evitando bloqueos por parte de los filtros de spam y webmails.
- **Alineación Visual y Branding:**
  - Título principal ("Reporte de Detección") y metadatos ("Ticket" y "Ofensa") reubicados en la cabecera verde de alto contraste para visibilidad inmediata.
  - Logo corporativo insertado con control estricto de tamaño (`height=44`) para evitar el estiramiento ("stretch").
  - Ancho de diseño del reporte incrementado a `680px` para acomodar mejor el texto técnico.
  - Pie de página dinámico con el nombre del analista emisor y la marca real configurada ("Bitácora SOC").
- **Limpieza de Evidencias:** Bloque de evidencia unificado para agrupar texto e imágenes limpiamente, eliminando redundancia visual como nombres de archivos inútiles o textos repetidos por cada captura.

## [v1.5.54-beta] - 2026-04-30

### Agenda Preventiva de Boletines (`ESC-PREV-084`, `ESC-PREV-085`, `ESC-PREV-086`)

- **Autocomplete de Empresas (`ESC-PREV-084`):** Se integró un selector dinámico (`matAutocomplete`) en el campo "Empresa" del formulario de contacto preventivo. Ahora sugiere en tiempo real empresas ya registradas para evitar duplicidades tipográficas, manteniendo la opción de escritura libre para empresas nuevas.
- **Soporte para Listas de Correo (`ESC-PREV-085`):** Se introdujo el flag `isMailingList` en el modelo, backend y exportación/importación CSV de contactos. Esto permite diferenciar correos institucionales de personas naturales frente a casillas de distribución grupal.
- **Indicadores y Filtros en Tabla (`ESC-PREV-086`):** La tabla de administración ahora cuenta con badges distintivos (`👤 Personal` y `📋 Lista`) para una lectura rápida. Además, se sumó un filtro dedicado para alternar la vista entre todos los contactos, solo personales o solo listas.

### Generador de Reportes / Boletines (`REP-NEWS-087`)

- **Nuevo panel de Listas de correo:** Se añadió un bloque visual exclusivo para seleccionar listas de distribución en la vista de envío de boletines, ubicado estratégicamente debajo del área de destinatarios manuales.
- **Separación estricta de contactos:** El panel lateral derecho de "Contactos guardados" ahora filtra exclusivamente correos personales (excluyendo cualquier lista de distribución), integrando además un badge explícito de `👤 Personal` por ítem.
- **Consolidación de envío unificada:** Al enviar el boletín, el sistema fusiona de manera transparente y sin duplicados los correos manuales, las listas seleccionadas en su panel, y los contactos individuales seleccionados a la derecha, previniendo rebotes y descartando inválidos antes de procesar el lote 1:1.

## [v1.5.53-beta] - 2026-04-28

### Complementos en plataforma y documentación operativa

- Se actualizó el texto de `Admin > Complementos` en la sección **Runtime web (CSP por complemento)** para usar una redacción genérica orientada a cualquier complemento con runtime avanzado (WASM/workers/iframe), en lugar de una referencia explícita a DOOM.
- Se agregó en `README.md` una sección de **Complementos en Extras** con listado de artefactos de referencia y su propósito operativo.
- Se creó `Extras/README.md` como catálogo dedicado con lista de herramientas/complementos, enlaces de descarga/acceso, capturas y reseña breve por elemento.
- Se dejó `docs/COMPLEMENTS.md` enfocado en arquitectura/operación del módulo, con referencia breve al catálogo de `Extras/`.

## [v1.5.52-beta] - 2026-04-27

### Complemento `doom-browser` — estabilización final para publicación en plataforma

- Se corrigió la secuencia de runtime para DOOM en navegador con assets locales consistentes (`js-dos`, `wdosbox` y binario WASM), eliminando bloqueos de arranque en 0%.
- Se robusteció la captura de entrada para juego real en operación: foco al canvas, mitigación de interferencias del teclado virtual interno de js-dos y habilitación de `pointer lock` para entorno embebido.
- Se incorporó visibilidad operativa en tiempo real con sello de build en UI y contador de FPS para validar rendimiento durante QA.
- Se optimizó el perfil de ejecución del emulador ajustando parámetros de ciclos para una experiencia más fluida en equipos de escritorio.
- Se dejó guía de publicación con preset recomendado de runtime policy (CSP/sandbox) y checklist de verificación post-publicación en `tools/doom-browser/README.md`.

---

## [v1.5.51-beta] - 2026-04-27

### Complemento diccionario de logs ciber (`COMP-DICT-083`) — QA integral, rediseño operativo y ampliación de conocimiento

#### Implementación base del complemento estático

- Se consolidó el complemento `zip-static` `diccionario-logs-ciber` como artefacto autocontenido de consulta (`index`, estilos, lógica y guía de uso), sin backend dedicado y sin Docker adicional.
- Se dejó listo el paquete para publicación en Admin > Complementos con flujo completo de análisis, preview y publicación.

#### QA funcional y remediación UX inicial

- Se ejecutó revisión funcional exhaustiva del flujo de consulta por fabricante, búsqueda y render de resultados.
- Se agregaron controles operativos para mejorar uso diario: limpieza rápida de filtros, orden por criticidad y exportación por fabricante.
- Se reforzó feedback de estado para analistas con conteos visibles, mensajes de vacío claros y navegación más directa.

#### Rediseño visual orientado a operación SOC (sin look “generado”)

- Se reemplazó la vista tipo tarjetas por tabla técnica de lectura rápida, alineada a formato documental operativo.
- Se ajustó jerarquía visual para priorizar etiquetas, significado y valores comunes en grilla legible para turnos N1/N2.
- Se mejoró responsividad y consistencia visual para escritorio y móvil, manteniendo un estilo sobrio y profesional.

#### Dataset ampliado y normalizado por fabricante

- Se enriqueció la base de tags para Huawei HiSec Insight y Fortinet con campos de uso frecuente en investigación operativa.
- Se incorporaron ejemplos de logs más realistas por fabricante para comparación contextual durante triage.
- Se actualizaron descripciones e impactos para reducir ambigüedad en interpretación de eventos.

#### Separación explícita Huawei Router vs Cisco Router

- Se eliminó la combinación anterior de dominios y se separaron fuentes en dos bloques independientes:
  - Huawei Router (VRP / Info-Center).
  - Cisco Router (IOS XE / ACL Syslog).
- Se amplió específicamente Cisco Router con campos más ricos de syslog/ACL (estructura de mensaje, correlación y contexto de red), evitando equivalencias incorrectas con Huawei.

#### Profundización técnica Huawei Router (VRP)

- Se agregó semántica de severidad VRP para interpretación rápida por urgencia operativa.
- Se incorporaron campos críticos para investigación: correlativo de evento, módulo, evento/firma, origen IP/MAC, interfaz, usuario/grupo y referencia de filtro/ACL.
- Se añadió guía rápida en la interfaz con patrón de anatomía VRP y lectura por rangos de severidad para evitar errores de diagnóstico.

#### Profundización técnica Cisco Router (IOS XE)

- Se reforzó el bloque Cisco con anatomía completa de syslog (`facility`, severidad, mnemónico y mensaje), más campos de ACL y tráfico.
- Se incluyeron claves de interpretación para eventos sensibles de configuración y seguridad.
- Se añadió guía rápida Cisco en la interfaz para estandarizar lectura operativa por niveles de severidad.

#### Módulos de conocimiento “senior analyst” en la UI

- Se agregó módulo de correlación cruzada entre Huawei HiSec, Fortinet, Cisco IOS y Huawei VRP para homologar conceptos entre fabricantes.
- Se incluyó sección de troubleshooting rápido para códigos recurrentes de entorno inalámbrico/WLC-WAC.
- Se incorporaron tips de mitigación operativa por fabricante para acelerar respuesta y reducir falsas interpretaciones.

#### Documentación del complemento (sin código)

- Se dejó guía completa de instalación, compresión, publicación, pruebas y uso operativo del complemento.
- Se añadieron fuentes de referencia para trazabilidad técnica del dataset y criterios de interpretación.
- Se incorporó un “prompt maestro” documental de referencia para futuras implementaciones Angular del mismo dominio funcional.

#### Verificación y empaquetado final

- Se validó consistencia técnica del complemento tras cada iteración de cambios.
- Se regeneró el ZIP final publicado en `tools/diccionario-logs-ciber.zip` con estructura lista para carga en plataforma.

---

## [v1.5.50-beta] - 2026-04-24

### Correcciones de escalación interna + color independiente por tipo de documento

#### Scheduler de recordatorio de escalación interna (`SCHED-ESC-089`)

- **Falso positivo corregido en cobertura semanal:** en `resolveFutureWeekGap()` se normalizó la comparación de fechas a inicio de día (`toStartOfDay`) para evitar discrepancias por hora (`00:00:00` vs `23:59:59.999`) que marcaban semanas como incompletas aunque ya tuvieran escalación cargada.
- **Comparación robusta por día calendario:** ahora `weekStartDate` y `weekEndDate` de asignaciones se comparan por timestamp normalizado (`getTime()`), eliminando alertas de correo incorrectas cuando la semana sí está cubierta.
- **Texto de antelación corregido:** el correo ya no usa ciegamente el valor de configuración (`daysAhead`) y ahora muestra los días reales faltantes hasta la semana objetivo (`actualDaysAhead`), evitando mensajes como “4 día(s)” cuando realmente faltaban 3.

#### Catálogos: color por tipo de documento (`UI-CAT-090`)

- **UI extendida con selección de destino:** en `/main/admin/catalogs` se agregaron checkboxes para aplicar color a:
  - `Reporte de Incidente`
  - `Boletín de Seguridad`
- **Guardado selectivo en una sola acción:** si se marcan ambos tipos, guarda para ambos; si se marca uno, actualiza solo ese tipo; si no hay selección, bloquea guardado con feedback.
- **Mensajería de confirmación mejorada:** el snackbar informa explícitamente a qué tipo(s) se aplicó el color.

#### Configuración backend/frontend para color independiente (`CFG-REP-091`)

- **Nuevo esquema en configuración global:** `emailReportConfig.reportTableColorByDocumentType` con claves `incident` y `bulletin`.
- **Validación API agregada:** en `PUT /api/config` se validan ambos colores con formato HEX `#RRGGBB`.
- **Compatibilidad legacy preservada:** `reportTableColor` se mantiene como fallback para módulos existentes y migración progresiva.
- **Merge seguro en updates parciales:** al actualizar `emailReportConfig`, backend ahora fusiona (`merge`) configuración previa + nueva para no perder colores por tipo cuando otro módulo envía payload parcial.

#### Generador de reportes/boletín (`UI-REP-092`)

- **Consumo de color por modo activo:**
  - modo `report` usa `reportTableColorByDocumentType.incident`
  - modo `newsletter` usa `reportTableColorByDocumentType.bulletin`
- **Sincronización al cambiar de modo:** al alternar entre Reporte/Boletín se refresca color de cabecera según tipo.
- **Refresh defensivo antes de generar:** se fuerza lectura de configuración actual antes de `generateTable()` para evitar usar color stale en memoria tras cambios recientes en catálogos.

#### QA y despliegue operativo (`QA-REL-093`)

- **QA técnico completo ejecutado:** revisión de lógica, modelos, template SMTP, validaciones y flujo de guardado/lectura.
- **Sin errores de compilación/lint en archivos intervenidos:** verificación con diagnóstico de errores del workspace.
- **Despliegue requerido aplicado:** rebuild/restart de `backend` y `frontend` vía Docker Compose para activar cambios de schema + UI.

---

## [v1.5.49-beta] - 2026-04-22

### Módulo de escalación: correcciones, UX y página 404 animada

#### Scheduler de alertas de escalación (`SCHED-ESC-083`)

- **Cálculo de semana futura corregido:** `resolveFutureWeekGap()` calculaba incorrectamente la semana usando `getStartOfWeekMonday(anchorDate)`, que devolvía la semana actual o pasada. Ahora calcula explícitamente el próximo lunes desde `anchorDate` con `daysToNextMonday`, garantizando que el recordatorio apunte siempre a la semana siguiente correcta.

#### Formulario de asignación de turnos (`UI-ESC-084`)

- **Auto-relleno de fechas:** al abrir el formulario de nueva asignación, los campos `weekStartDate` y `weekEndDate` se rellenan automáticamente con el próximo lunes a las 09:00 y el lunes siguiente a las 08:59, respectivamente.
- **Sincronización automática de fecha fin:** al modificar `weekStartDate`, el campo `weekEndDate` se actualiza automáticamente a `startDate + 7 días`, evitando descuadres manuales.

#### Visibilidad de turnos asignados (`UI-ESC-085`)

- **Turnos de meses futuros ahora visibles:** la consulta de `loadAssignments()` eliminó el límite superior de fecha (`toDate`), permitiendo cargar asignaciones de cualquier mes futuro (junio, diciembre, etc.).
- **Nueva sección "Próximos meses":** se agregó una sección expandida por defecto que agrupa todos los turnos desde el mes siguiente en adelante, reemplazando la anterior sección limitada a "Próximo mes".
- **Indicador de destino en formulario:** al seleccionar fechas, el formulario muestra en tiempo real la etiqueta de la sección donde aparecerá el turno creado ("Mes actual", "Próximos meses", "Mes anterior", "Histórico").

#### Validación de duplicados (`VAL-ESC-086`)

- **Prevención de doble asignación:** se agregó validación en backend (`createAssignment` y `updateAssignment`) que rechaza asignaciones con el mismo `roleCode + weekStartDate + weekEndDate`. El error devuelto indica el nombre de la persona ya asignada y la sección donde encontrarla.

#### Filtrado de candidatos por cargo (`VAL-ESC-087`)

- **Coincidencia exacta de cargo:** `updateAssignmentPeopleOptions()` en frontend y la validación en backend ahora usan coincidencia estricta de `cargoLabel` por rol: `N1_NO_HABIL → 'N1'`, `N2 → 'N2'`, `TI → 'TI'`. Esto evitaba que usuarios con cargo "Pentester N1" aparecieran en el listado de turnos N1.

#### Página 404 animada (`UI-404-088`)

- **Nueva página de error 404:** se creó el componente standalone `NotFoundComponent` con animación Lottie embebida vía iframe, botones de navegación a `/main/checklist` y `/login`, y diseño de tarjeta limpia con fondo blanco.
- **Fondo completamente blanco:** la animación (fondo blanco) se fusiona con la tarjeta eliminando el corte visual; se removieron gradientes, glows de color y bordes del contenedor de animación.
- **Cuadro de animación ampliado:** el iframe de animación creció de 520×310px a 720×420px para mayor impacto visual.
- **Routing conectado:** se registró `/404` con `loadComponent` en `app-routing.module.ts` y wildcard `**` tanto en el router principal como en el módulo `main` para capturar cualquier ruta desconocida.
- **Assets organizados:** `404.json` y `404.lottie` movidos a `frontend/src/assets/animations/` para mantener la estructura de assets del proyecto.
- **Verificación técnica:** `npm run build` → compilación Angular OK, bundle generado sin errores. Docker rebuild y push a `origin/Development-update`.

---

## [v1.5.48-beta] - 2026-04-21

### Correcciones críticas de URLs en Boletín (`MAIL-NEWS-082`)

- **URLs rotas en Referencias del boletín:** Se corrigió bug donde URLs largas (ej: `https://github.com/openssl/openssl/commit/61f428a2fc...`) se enviaban con espacios insertados entre caracteres alfanuméricos, rompiendo el link en el correo. Ahora `formatNewsletterReferences()` detecta URLs con regex `/(https?:\/\/[^\s]+)/gi`, las convierte en links clicables `<a>` con estilos de preservación de URL (`word-break: break-all`) y las renderiza correctamente sin espacios.
- **URLs rotas al pegar en textareas del formulario:** Se corrigió bug en `applyNewsletterPasteHeuristics()` donde el procesamiento automático de texto pegado (reparación de "VulnerabilidadID" → "Vulnerabilidad ID") insertaba espacios en URLs, rompiendo links como `61f428a2fc` → `61 f 428 a 2 fc`. Ahora la función **extrae URLs temporalmente** con placeholders antes de aplicar transformaciones, preservándolas intactas y restaurándolas al final.
- **Verificación técnica:** Compilación frontend OK, despliegue Docker OK (`frontend:v1.5.48`). URLs ahora se preservan completas tanto en el render del correo como en el pegado de texto en cualquier textarea del boletín (Impacto, Referencias, CVE, etc.).

### Optimización de imágenes panorámicas en evidencias del boletín

- **Detección automática de tablas y capturas anchas:** El sistema ahora detecta imágenes con aspect ratio > 1.4 (panorámicas, tablas multi-columna, gráficos horizontales) y las procesa de forma diferenciada.
- **Mayor resolución para imágenes panorámicas:** Las imágenes anchas se guardan hasta **2400x1600px** (antes 1600x1600px) para preservar legibilidad de texto en tablas densas, mientras que imágenes cuadradas/verticales mantienen límite estándar de 1600x1600px.
- **Renderizado adaptativo en email:** Imágenes panorámicas se renderizan a **900px de ancho** (antes 1600px universal), aprovechando mejor el espacio disponible en el correo sin estiramiento vertical. Imágenes cuadradas/verticales usan **700px** para mantener proporciones adecuadas.
- **Sin estiramiento visual:** La lógica de aspect ratio asegura que tablas con mucha información horizontal se vean proporcionadas y legibles, eliminando la distorsión que hacía texto ilegible en evidencias densas.
- **Formato preservado:** Se mantiene PNG para capturas de pantalla (mejor para texto) y JPEG 95% para fotos, ahora con dimensiones óptimas según tipo de contenido.

---

## [v1.5.47-beta] - 2026-04-16

### Correcciones visuales Cyberpunk/Dark + estabilización Docker

- **Historial de checklists legible y responsivo:** se corrigieron desbordes, headers cortados y bloques montados en la vista de historial para temas **Dark** y **Cyberpunk**, mejorando wrap, alturas mínimas y espaciado en móvil.
- **Cyberpunk más usable en operación diaria:** se redujo la tipografía global, el espaciado excesivo y la agresividad visual del tema para menús, títulos, toolbar y paneles, manteniendo la identidad neon pero con mejor lectura.
- **Sidebar lateral reparado:** los acordeones y botones de navegación como **Historial y Entradas** y **Complementos** ya no quiebran palabras letra por letra ni muestran headers deformados; ahora usan truncado limpio y proporciones consistentes.
- **Pantalla de Backups depurada:** el encabezado visible se simplificó a **Configuración de Backups Automáticos** y se acortaron etiquetas largas de destino como **SMB/Samba** y **NFS** para evitar cortes visuales innecesarios.
- **Base Docker más estable:** frontend y backend pasan a usar **Node 22 Alpine** por defecto en sus builds, reduciendo fragilidad frente a cambios de imagen y mejorando compatibilidad operativa.
- **Verificación fresca:** `frontend npm run build` OK; `docker compose build frontend backend` OK; `docker compose ps` con **backend**, **frontend** y **mongodb** en estado saludable.

---

## [v1.5.46-beta] - 2026-04-15

### Agenda preventiva + boletines guardados (`UI-NEWS-072`, `UI-ESC-073`, `UI-DIR-074`..`077`, `MAIL-NEWS-078`)

- **Boletines con libreta guardada:** en `report-generator` el envío ahora mezcla correos manuales con una agenda preventiva seleccionable por checkbox, mostrando **nombre, correo y empresa** por contacto y deduplicando antes del despacho 1:1.
- **Filtros y favoritos operativos:** búsqueda por nombre/correo/empresa, filtro por empresa, acciones `Seleccionar todo`, `Limpiar` y `Solo favoritos`, además de contador visible de seleccionados para campañas repetitivas.
- **Agenda preventiva separada de escalación:** `/main/admin/escalation` deja explícita la diferencia entre contactos de escalación y libreta preventiva; el backend soporta `contactType='preventive'`, flags `activo`, `favorito`, `no enviar` y nota interna.
- **CSV de agenda preventiva:** importación parcial segura con validación por fila, plantilla simple descargable y exportación CSV de respaldo desde el panel admin.
- **Validación y auditoría de envío:** el boletín muestra resumen previo de destinatarios válidos, duplicados, inválidos y excluidos, y el despacho queda consolidado como **envío real 1:1** con trazabilidad operativa.
- **Checklist admin legible en temas oscuros:** se corrigió la sección **Plantillas y editor** para evitar nombres encimados y textos oscuros sobre fondo dark/cyberpunk; el listado y los headers del acordeón ahora respetan los tokens de contraste del tema.
- **Verificación técnica fresca:** backend `npm test -- --runInBand` → **2 suites OK / 5 tests OK**; frontend `npm run build` → compilación Angular exitosa y bundle generado en `frontend/dist/bitacora-soc`.

---

## [v1.5.45-beta] - 2026-04-15

### Corrección recordatorios largos por correo (`MAIL-REM-079`)

- **Checklist Admin / recordatorios periódicos:** el campo `Texto del correo` ya no queda limitado a 500 caracteres; ahora acepta hasta **5000** para mensajes operativos extensos.
- **Formato preservado en email:** el render HTML del recordatorio ahora respeta saltos de línea, separaciones y listas con viñetas, evitando que el contenido llegue como un bloque único.
- **Validación consistente punta a punta:** frontend, API y modelo Mongo quedaron alineados con el nuevo límite para evitar rechazos silenciosos o truncamientos inesperados.

---

## [v1.5.44-beta] - 2026-04-11

### Estabilización Docker + remediación visual UI (`UI-VIS-066`..`071`)

- **Frontend Docker estable en recreate:** fix de arranque Linux para script propio (`CRLF -> LF` en `frontend/Dockerfile`), `ENTRYPOINT` dedicado (`frontend/docker-entrypoint.sh`) y espera activa a `http://backend:3000/health` antes de iniciar Nginx.
- **Nginx frontend simplificado y robusto:** `proxy_pass` directo a `backend:3000` (sin resolver/variables/keepalive frágiles), timeout más amplios y rutas `/api` + `/uploads` consolidadas para evitar 502 intermitente.
- **Smoke de conectividad validado tras `docker compose build --no-cache` + `up -d --force-recreate`:** `/health`=200, `/api/config/logo`=200, `/api/users/me`=401 esperado sin sesión (ya no 502).
- **Login visual refactor (CRT/Cyber):** limpieza de malas prácticas en `login-infoflow.scss` (eliminados `!important` y hacks de especificidad), jerarquía tipográfica más clara, foco/errores/acciones consistentes y mejor lectura móvil.
- **Baseline visual global para pantallas core:** nuevas reglas compartidas en `styles.scss` (`page-header`, `admin-section`, `admin-panel`, `section-card`, `panel-actions`) y ajuste de shell en `main-layout.component.scss` (toolbar, health strip, densidad responsive).
- **Documentación operativa actualizada:** `docs/ISSUES.md` y `docs/UI-GOVERNANCE.md` dejan cerrada la ola `UI-VIS-066`..`071`; plan ejecutado en `docs/ui-visual-remediation-plan.md`; QA recurrente (`QA-UI-061`..`065`) se mantiene obligatorio por PR.

---

## [v1.5.43-beta] - 2026-04-10

### Resumen de alcance

Oleada **integral UI + gobernanza documental**: del orden de **~80 archivos** y **~2.4k líneas añadidas / ~1.5k eliminadas** en el árbol de trabajo (migración masiva de contenedores `mat-card` a paneles semánticos con tokens, refuerzo de `styles.scss`, tablas de control en `ISSUES.md` y paquete de guías QA/WCAG). Esta entrada consolida **todo** lo incluido en esa oleada, no solo un subconjunto.

### Backend

- **`package.json`:** `npm test` ejecuta `jest --passWithNoTests` para que el pipeline no falle mientras no existan `*.spec.js` / `__tests__` (hoy **0 tests**; el comando refleja “OK sin suites” en lugar de exit 1).

### Documentación y tablas de control

- **`docs/ISSUES.md`:** cierre en tabla **Listas** de **`UI-CHK-044` … `UI-MIG-060`**; sección **En progreso** reducida a **marcador** (“sin `UI-*` abiertos”) con reglas de uso; **Recurrente** con **QA-UI-061**–**065** (obligaciones por PR); leyenda de estados; nota de **alcance de seguimiento** (epic `AI-SUMMARY-*` como archivo, fuera de priorización operativa); narrativa **[UI/UX]** y bloque largo **UI-CHK-044** alineados a **Listo**; filas de **mejora continua** enlazadas a §9 y handoff WCAG.
- **`docs/UI-GOVERNANCE.md`:** guía operativa publicada (tokens, layout, densidad, **§6** baseline visual, **§7** contraste/WCAG, **§8** checklist **QA-UI-061**–**065**, **§9** métricas `rg`); cabecera y **§2** con cierre 2026-04-10 y referencia a **Recurrente**; secciones con títulos “regla viva; antes UI-XXX”.
- **`docs/wcag-audit-handoff.md`:** ritmo de ejecución WCAG 2.1 AA por PR/release (rutas §6, axe/Lighthouse, registro en PR); alineado con **UI-A11Y-050** y **UI-QA-059**.
- **`docs/ui-baselines/README.md`:** convención opcional de capturas por ruta/tema y criterio de OK (coherente con **QA-UI-062** / **QA-UI-065**).
- **Reapertura de backlog visual (2026-04):** nuevos issues **`UI-VIS-066`..`UI-VIS-071`** en **En progreso** para atacar deuda de legibilidad, consistencia y usabilidad percibida; plan operativo en `docs/ui-visual-remediation-plan.md`.

### Estilos globales (`frontend`)

- **`src/styles.scss`:** incorporación de **`@use 'styles/semantic-tokens'`**; ampliación de variables por tema (`[data-theme="…"]`), utilidades y overrides coherentes con la migración a paneles (incl. formularios, tablas, estados, CRT/login donde aplica).
- **`src/styles/semantic-tokens.scss`:** archivo dedicado a **tokens semánticos** (escala `--space-*`, `--radius-*`, tipografía semántica, `--surface-card`, `--outline-subtle`, etc.) por tema, con referencias cruzadas a `ISSUES.md` y `UI-GOVERNANCE.md`.

### Checklist administración (`/main/admin/checklist`)

- Navegación tipo **asistente** (pasos 1–3) con **`scrollIntoView`** suave hacia `#checklist-step-config`, `#checklist-step-reminders`, `#checklist-step-templates`.
- **Una sola** acción primaria de guardado en el editor de plantillas: barra **“Guardar plantilla”**; eliminado el segundo **`type="submit"`** duplicado en el pie; texto guía **`.form-actions__hint`**.
- Estilos **`.checklist-wizard-nav`**, refinamiento de **`.admin-panel`** / layout responsive (incl. recordatorios en móvil).

### Sustitución de `mat-card` por paneles semánticos (inventario de pantallas tocadas)

Patrón recurrente: `section` / `header` / cuerpo con clases tipo **`*-panel`**, tokens `--surface-card`, `--outline-subtle`, `--radius-md`, `--space-*`, y eliminación de imports **`MatCard*`** / **`MatCardModule`** donde dejaron de usarse.

| Área                | Componentes / notas                                                                                                                                                                                                                                                                                   |
| ------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Auth**            | `forgot-password`, `reset-password` (estructura alineada; CRT vía `styles.scss` / `.reset-card` donde corresponde).                                                                                                                                                                                   |
| **Login**           | `login.component.scss`, `login-infoflow.scss` (CRT / flujo info).                                                                                                                                                                                                                                     |
| **Principal**       | `settings`, `integrations`, `users`, `entries`, `profile`, `audit-logs`, `backup`, `catalog-admin`, `all-entries`, `reports`, `report-generator`, `checklist` (operador), `glpi-integration`, `logo` (branding), `admin-appearance`, `admin-security`, `admin-complements` (TS/HTML/SCSS según ruta). |
| **Checklist admin** | `checklist-admin` (paneles + asistente + guardado único, ver arriba).                                                                                                                                                                                                                                 |
| **Escalación**      | `escalation-simple`, `escalation-admin-simple`, `escalation-admin`, `escalation-view`; **`escalation.module.ts`** sin `MatCardModule` si ya no se usa en plantillas activas.                                                                                                                          |
| **Turnos**          | `work-shifts-admin`.                                                                                                                                                                                                                                                                                  |
| **Layout / shell**  | `main-layout.component.scss` (ajustes de contenedor/superficies); **`main.module.ts`** sin import global de `MatCardModule` cuando ningún hijo lo requiere.                                                                                                                                           |
| **Widgets**         | `current-shift.component.ts` (panel/tokens; menos hex sueltos en detalles).                                                                                                                                                                                                                           |

### QA / verificación

- **Manual:** cumplir **QA-UI-061**–**065** y tabla **§6** de `UI-GOVERNANCE.md` en PRs que toquen UI.
- **Build:** validado **`npx ng build --configuration=production`** en `frontend` para esta oleada.
- **Automatizado:** backend `npm test` → exit 0 con `passWithNoTests`; frontend **`npm test` (`ng test`)** sigue **sin target** en `angular.json` (solo `build`/`serve`) — pendiente configurar runner si se desea gate en CI.

---

## [v1.5.42-beta] - 2026-04-10

### Oleada 11: sin `mat-card` en rutas operativas restantes — UI-ARCH-045 / UI-LAYOUT-053

- **`reports`:** `.reports-panel` + cabeceras/cuerpos semánticos; KPIs y gráficos sin `MatCard*`.
- **`all-entries`:** `.all-entries-panel` (búsqueda + resultados con toolbar).
- **`catalog-admin`:** `.catalog-panel` (`section` / `header` / `h2` / cuerpo); imports `MatCard*` eliminados del componente.
- **`checklist` (operador):** `.checklist-panel`; `#checklistGuideCard` sigue en `section`.
- **`glpi-integration`:** `.glpi-panel`.
- **`escalation-simple`:** `section.section-card` con tokens; **`escalation-admin-simple`:** `mat-card` → `section` en formularios; **`escalation.module`:** sin `MatCardModule`.
- **`admin-complements`:** `section.complements-panel`; **`current-shift`:** panel con tokens (menos hex sueltos en detalles).
- **Legado (no en rutas activas):** `escalation-view`, `escalation-admin` — mismos patrones por consistencia.
- **`main.module.ts`:** eliminado `MatCardModule` (ningún template principal usa `mat-card`).

Documentación: `docs/ISSUES.md`, `docs/UI-GOVERNANCE.md` §2 y §9 (oleada 11).

---

## [v1.5.41-beta] - 2026-04-10

### Tablas de control en `ISSUES.md`: En progreso vs Recurrente vs Archivo IA

- **`docs/ISSUES.md`:** leyenda de estados; backlog no-IA pasa a **En progreso** (entrega parcial en repo); `QA-UI-061`–`065` en **Recurrente**; epic `AI-SUMMARY-*` en **Archivo IA**; lista explícita del siguiente ataque (rutas con `mat-card` + MAT/COLOR/WCAG).
- **`docs/UI-GOVERNANCE.md`:** §2 duplica **En progreso** y **Recurrente** por separado; fuentes de verdad y pie de página actualizados.

---

## [v1.5.40-beta] - 2026-04-10

### Backup y Branding sin `mat-card` — UI-ARCH-045 / UI-LAYOUT-053

- **`backup`:** paneles `.backup-panel` (config automática, estado anidado, grid CSV/BD/import/purge, historial con tabla); tokens de superficie/borde; `danger-card` mantiene borde semántico en el panel.
- **`logo` (Branding):** ocho bloques como `.logo-panel.logo-card` con cabecera y cuerpo tokenizados.

---

## [v1.5.39-beta] - 2026-04-10

### Más pantallas sin `mat-card` raíz (backlog no-IA) — UI-ARCH-045 / UI-LAYOUT-053

Reemplazo de contenedores `mat-card` por paneles con tokens (`--surface-card`, `--outline-subtle`, `--radius-md`, `--space-*`) y cabeceras semánticas donde aplicaba:

- **Configuración:** `settings` (general + SMTP), `integrations` (ambos bloques), `users` (formulario + tabla).
- **Principal:** `entries` (formulario nueva entrada), `profile` (datos + contraseña), `audit-logs` (guía, filtros, resultados).
- **Turnos:** `work-shifts-admin` (formulario y bloque tabla/asignación/reenvío).
- **Auth:** `forgot-password`, `reset-password` (misma clase `.reset-card` para overrides CRT en `styles.scss`).

Se eliminaron imports `MatCard*` / `MatCardModule` asociados en cada componente.

**Pendiente de alcance en esta versión:** `reports`, `catalog-admin`, `checklist` (operador), `escalation-*`, `glpi-integration`, `all-entries` — siguen con `mat-card` donde aún no se migró (`backup`/`logo` cerrados en v1.5.40-beta).

---

## [v1.5.38-beta] - 2026-04-10

### Alcance de backlog: epic IA fuera de seguimiento operativo

- **`docs/ISSUES.md`:** nota **Alcance de seguimiento** bajo _Tablas de Control_: `AI-SUMMARY-001`…`001G` solo como referencia; no entran en priorización UI/QA ni en métricas por oleada (`UI-MIG-060`). Sección narrativa [UI/UX] alineada (excluye epic IA del “trabajo restante” medido).
- **`docs/UI-GOVERNANCE.md`:** cabecera y §2 aclaran que el epic IA no se prioriza en esta guía ni en oleadas; **lo demás** del backlog §2 sí.

---

## [v1.5.37-beta] - 2026-04-10

### Admin sin `mat-card` raíz (seguridad / apariencia) — UI-ARCH-045 / UI-LAYOUT-053

- **`admin-security`:** panel `.security-panel` + cabecera y cuerpo con tokens (`--surface-card`, `--radius-md`, etc.); sin `MatCard*`.
- **`admin-appearance`:** contenedor `.appearance-admin` + `.appearance-panel`; espaciados con `--space-*` donde aplica.

### Login CRT: variables SCSS para neón / error / texto — UI-LOGIN-055 / UI-COLOR-049

- **`login.component.scss`:** `$crt-neon`, `$crt-danger`; literales `#ffffff` / `#00ff99` / `#ff3366` sustituidos por variables; `.session-info` con un solo `color` (`$crt-green`).

---

## [v1.5.36-beta] - 2026-04-10

### Report generator sin `mat-card` raíz; recordatorios móvil tipo tarjeta — UI-ARCH-045 / UI-CHK-044

- **`report-generator`:** contenedor `.report-generator-panel` + cabecera semántica y cuerpo `.report-generator-body` (tokens alineados con checklist); eliminados imports `MatCard*`.
- **`checklist-admin`:** tabla de recordatorios con `data-label`, `.reminder-table--stack-narrow` y `.reminders-table-wrap` para vista apilada en viewport ≤ 640px (sin depender solo de scroll horizontal).

### Documentación — UI-QA-059, UI-MIG-060, UI-A11Y-050, §6 guía

- **`docs/ui-baselines/README.md`:** convención opcional de capturas y enlace a la tabla de rutas/temas.
- **`docs/UI-GOVERNANCE.md`:** corrección de numeración (**§6** Baseline, antes duplicado como §5); **§7** pasos sugeridos de auditoría WCAG; **§9** comandos `rg` para reconteos; oleada **7** en lista; tabla **§2** y **ISSUES** alineados.
- **`docs/ISSUES.md`:** notas actualizadas en `UI-CHK-044`, `UI-ARCH-045`, `UI-REF-051`, `UI-A11Y-050`, `UI-QA-059`, `UI-MIG-060`.

---

## [v1.5.35-beta] - 2026-04-10

### Guía UI: backlog en §2 y QA `QA-UI-061`–`065` en §8

- **`docs/UI-GOVERNANCE.md`:** Tabla **§2** con todos los pendientes UI/QA (copia operativa de `ISSUES.md`); **§8** con tabla y checklist explícitos para `QA-UI-061`–`065`; secciones **§3–§11** renumeradas (layout §4, densidad §5, baseline §6, WCAG §7, métricas §9, badges §10, inline §11).
- **`docs/ISSUES.md`:** Referencias `§` actualizadas a la guía nueva.
- **`semantic-tokens.scss`:** Comentario de cabecera apuntando a §2 y §8.

### Cabeceras admin sin mat-card (escalamiento / turnos) — UI-ARCH-045

- **`escalation-admin-simple`**, **`escalation-simple`**, **`work-shifts-admin`:** la cabecera con gradiente pasa de `<mat-card class="page-header">` a `<header class="page-header">` con padding, `border-radius` y `box-shadow` vía tokens; texto `on-primary` donde aplica el override global de `h1`/`p`.
- **`escalation-admin-simple`:** `.raci-form` sin `!important` en `display`.

### Checklist admin: paneles sin mat-card y flujo numerado (UI-CHK-044 / UI-ARCH-045)

- **`checklist-admin`:** Sustitución de `mat-card` / `mat-card-content` por `.admin-panel` + `.admin-panel__body` en configuración, recordatorios y bloque plantillas/lista+editor; títulos de sección **1. / 2. / 3.**; títulos de lista/editor con `.admin-panel__title`. Menos anidación Material y misma jerarquía visual con tokens.
- **`docs/UI-GOVERNANCE.md`:** métricas oleadas y `!important` (ahora **§9**), clases estado **§10**, excepciones inline **§11**.
- **`docs/ISSUES.md`:** Notas actualizadas en `UI-CHK-044`, `UI-ARCH-045`, `UI-COMP-048`, `UI-REF-051`, `UI-MAT-052`, `UI-MIG-060`.

---

## [v1.5.34-beta] - 2026-04-10

### UI/UX: guía de gobernanza y alineación honesta del backlog (`docs/ISSUES.md`)

- **`docs/UI-GOVERNANCE.md`:** Guía operativa (tokens, layout admin, densidad, plantilla baseline 5 temas, WCAG/checklist, obligaciones al cambiar CSS). Cubre el entregable **UI-GOV-058**; **no** implica que el resto del epic UI esté cerrado.
- **`docs/ISSUES.md` — corrección de estado:** Los issues `UI-CHK-044`, `UI-ARCH-045`, `UI-COMP-048`, `UI-COLOR-049`, `UI-A11Y-050`, `UI-REF-051`, `UI-MAT-052`, `UI-LAYOUT-053`, `UI-DENS-054`, `UI-LOGIN-055`, `UI-QA-059`, `UI-MIG-060` y `QA-UI-061`–`QA-UI-065` vuelven a **Pendientes** con notas **Hecho (parcial) / Falta** para reflejar el trabajo real. Permanecen en **Listas** como **Listo:** `UI-TOKEN-046`, `UI-TOKEN-047`, `UI-AUDIT-056`, `UI-HEALTH-057`, `UI-GOV-058`.
- **Sección narrativa [UI/UX]:** Estado actualizado a **Abierto** mientras existan filas pendientes anteriores.
- **`frontend/src/styles/semantic-tokens.scss`:** Tokens de tipografía semántica (`--font-size-*`, `--line-height-*`, `--font-weight-*`) en `:root` (UI-TOKEN-047).
- **`frontend/src/app/pages/login/login.component.scss`:** Scanlines CRT: animación más suave y solo si `prefers-reduced-motion: no-preference` (avance **UI-LOGIN-055**, issue sigue pendiente).

---

## [v1.5.33-beta] - 2026-04-10

### Corrección de destinatarios en Recordatorios de Turno (MAIL-REM-043)

#### Backend — Scheduler de recordatorios (`shiftReminderScheduler.js`)

- **Fuente de destinatarios corregida:** `WorkShiftAssignment` (la colección que escribe el botón "Vincular" en la UI) es ahora la **fuente principal** de destinatarios. Antes se sumaba al array legacy `assignedUserIds`, causando que usuarios ya desvinculados siguieran recibiendo correos e inflando el conteo.
- **Fallback correcto:** `assignedUserIds` y `assignedUserId` (campo singular legado) solo se usan si `WorkShiftAssignment` no retorna ningún destinatario activo para el turno y día actual.
- **Resultado:** Si se vinculan N personas vía "Vincular", el recordatorio llega exactamente a esas N personas.

#### Frontend — Auditoría (`audit-logs.component.ts`)

- **Bug "Para: sin destinatarios" corregido:** `resolvedRecipientsPreview` y `toMasked` se persistían en MongoDB como objetos con claves numéricas (`{"0": "...", "1": "..."}`) en vez de arrays reales. El frontend usaba `Array.isArray()` que retorna `false` para estos objetos, cayendo al texto "sin destinatarios" incluso habiendo destinatarios.
- **Helper `toRecipientArr()`:** Nuevo helper local que normaliza cualquier valor a array: arrays reales pasan directo, objetos con claves numéricas se convierten con `Object.values()`, null/undefined retornan `[]`. Se usa tanto para `resolvedRecipientsPreview` como para el fallback `toMasked`.

---

## [v1.5.32-beta] - 2026-04-10

### Mejoras en Formulario de Mantenimientos Programados (ESC-MAINT-042)

#### Frontend — Selector de fecha/hora con calendario (catalog-admin)

- **Reemplazo de `datetime-local`:** Los campos "Ventana desde" y "Ventana hasta" pasaron de un input `datetime-local` a una combinación de `MatDatepicker` (calendario con popup) + campo de hora `type="time"`. El usuario puede elegir la fecha con el mouse desde un calendario y escribir la hora directamente.
- **4 controles nuevos en el formulario:** `validFromDate` / `validFromTime` / `validToDate` / `validToTime` reemplazan a `validFrom` / `validTo`. La combinación a ISO se hace en `buildClientAlertRulePayload()` via `combineDateAndTime()`.
- **Helpers nuevos:** `toDateFromIso()` (ISO → `Date` para cargar al editar), `toTimeFromIso()` (ISO → `HH:mm` para cargar al editar), `combineDateAndTime()` (fecha + hora → ISO para guardar).
- **Validadores dinámicos actualizados:** `updateClientAlertRuleValidators()` ahora aplica `Validators.required` a los 4 nuevos controles solo cuando el tipo es `scheduled_maintenance`.
- **Locale `es-CL`:** Calendario muestra fechas en español con semana iniciando en lunes.
- **Imports del componente standalone:** Agregados `MatDatepickerModule`, `MatNativeDateModule`, `MatSuffix` y provider `MAT_DATE_LOCALE`.

#### Frontend — Cleanup del formulario de mantenimiento

- **Campos ocultos para mantenimiento:** Todos los campos exclusivos de `special_alert` (Modo horario, Hora inicio/fin, Días de la semana, Feriados, Canales y destinatarios, Solo en feriados, Prioridad, Zona horaria, Contextos, Nombre de regla) ya no se muestran cuando `ruleType === 'scheduled_maintenance'`.
- **Validadores dinámicos:** Al cambiar entre tipos, los validators se activan/desactivan en tiempo real. El formulario nunca bloquea el submit por campos que no son visibles.

#### Backend — Validación server-side (shiftReminderController)

- **Validación 422 en create/update:** Si `frequencyType === 'fixed'` y `fixedTimes` está vacío o ausente, el backend responde `422 Unprocessable Entity` con mensaje explícito.

#### Backend — Scheduler de recordatorios (shiftReminderScheduler)

- **Polling de 5 min → 1 min:** `POLL_INTERVAL_MS` reducido de 5 a 1 minuto.
- **Tolerancia de 5 min → 1 min:** `FIXED_TOLERANCE_MINUTES` reducido a ±1 minuto, los emails llegan en el minuto exacto configurado.

---

## [v1.5.31-beta] - 2026-04-10

### Recordatorios por Email de Inicio de Turno (MAIL-REM-043)

#### Backend — AppConfig + Scheduler

- **Campos nuevos en `AppConfig`:** `shiftReminderEnabled` (toggle maestro), `shiftReminderMinutesBefore` (ventana 5-120 min, default 30), `shiftReminderTimezone` (timezone por defecto, hereda la del turno si tiene), `shiftReminderLastSentMap` (Map `shiftId→fecha`, anti-duplicado por turno y día).
- **`shiftReminderScheduler.js`:** Nuevo scheduler con polling de 5 minutos. Para cada `WorkShift` activo de tipo `regular`, calcula minutos hasta el inicio usando `moment-timezone` en la timezone del turno; si cae dentro de la ventana de recordatorio y no se envió ya hoy (dedup vía `shiftReminderLastSentMap`), envía email HTML a los usuarios en `assignedUserIds` (con fallback a `assignedUserId` legado).
- **Email HTML:** Plantilla inline con cabecera azul SOC, tabla con nombre de turno, código, hora de inicio y timezone. Auditoría automática via `sendEmail()` con `auditContext.sourceModule: 'shiftReminderScheduler'`.
- **`PUT /api/config`:** Tres nuevas validaciones para `shiftReminderEnabled`, `shiftReminderMinutesBefore` (int 5-120) y `shiftReminderTimezone`.
- **`server.js`:** `startShiftReminderScheduler()` iniciado junto a los demás schedulers al arrancar la BD.

#### Frontend — Checklist Admin

- **Nueva sección en `/main/admin/checklist`:** Tercera columna de configuración con checkbox "Recordatorio de inicio de turno por email", campo de anticipación (minutos) y campo de zona horaria. Los dos últimos son condicionales al toggle.

---

## [v1.5.30-beta] - 2026-04-10

### Mantenimientos Programados Bloqueantes (ESC-MAINT-042)

#### Backend — Modelo y Controller

- **`ClientEscalationRule` extendido:** Nuevos campos `ruleType` (`special_alert` | `scheduled_maintenance`), `blocking` (Boolean), `maintenanceTitle` (String, max 500), `readBy` (subdocumento con `userId`, `username`, `context`, `readAt`, `occurrenceKey`).
- **`buildOccurrenceKey()`:** Genera clave de ocurrencia estable por ventana absoluta (`validFrom+validTo`) o por fecha local recurrente (`ruleId+localDate`), previniendo re-lectura de distintas ocurrencias de la misma regla.
- **Precedencia en evaluación:** Orden de aplicación: `scheduled_maintenance bloqueante` → `scheduled_maintenance no bloqueante` → `special_alert`.
- **Soporte de `clientName`:** `evaluateClientAlert` acepta `?clientName=` como alternativa a `?clientId=`, con resolución unívoca (error explícito si ambiguo).
- **`readBy` persistido en ACK:** `acknowledgeClientAlert` guarda la confirmación del analista en `readBy` con deduplicación por `userId + occurrenceKey + context`, evitando duplicados sin bloquear la respuesta.
- **`occurrenceKey` en respuesta:** La clave de ocurrencia se incluye en la respuesta de evaluación y en los metadatos de auditoría.

#### Frontend — Diálogo y Banner

- **`ClientAlertDialogComponent` modo bloqueante:** Para reglas `scheduled_maintenance + blocking`, el diálogo no muestra el botón "Más tarde", muestra ícono `engineering`, título naranja "Mantenimiento programado activo", caja con borde naranja y aviso de bloqueo. `disableClose: true` impide cerrar sin confirmar.
- **Banner `report-generator` con variante mantenimiento:** El banner de alerta activa cambia a clase `.maintenance-blocking` con fondo naranja tenue, ícono `engineering` y el título del mantenimiento. Incluye aviso de bloqueo con ícono candado.

#### Frontend — Catálogo Admin

- **Tab renombrado:** "Alertas Especiales" → "Alertas y Mantenimientos".
- **Selector de tipo al inicio del formulario:** `mat-select` para `Tipo de regla` con opciones "Alerta Especial de Escalamiento" y "Mantenimiento Programado".
- **Campos condicionales de mantenimiento:** `maintenanceTitle` y checkbox `blocking` solo visibles cuando `ruleType === 'scheduled_maintenance'`.
- **Badge "Tipo" en tabla:** Nueva columna con íconos `engineering`/`warning`, texto tipo y candado para mantenimientos bloqueantes.
- **`editClientAlertRule`/`cancelClientAlertRuleEdit`/`buildClientAlertRulePayload`:** Actualizados para incluir y resetear los nuevos campos.

## [v1.5.29-beta] - 2026-04-09

### Boletín de Seguridad — Formato HTML email-safe (UI-NEWS-041, UI-NEWS-042)

#### UI-NEWS-041: CVE/IDs uno por línea

- **Nueva función `formatCveList()`:** Los identificadores CVE/IDs del campo correspondiente se dividen ahora por comas, puntos y coma o saltos de línea y se renderizan un CVE por línea con fuente monoespaciada, eliminando la cadena continua que dificultaba la lectura técnica.

#### UI-NEWS-042: Campos de texto con formato email-safe

- **Nueva función `formatNewsletterText()`:** Los campos `Producto(s) Afectado(s)`, `Impacto`, `Acciones Recomendadas / Mitigación` y `Referencias` se procesan ahora línea a línea aplicando HTML inline:
  - Líneas con viñeta (`-`, `*`, `•`, `·`) → `<div>` con `padding-left` y símbolo `&#8226;`, email-safe.
  - Líneas con indentación → `<div>` con `padding-left` proporcional a la profundidad detectada.
  - Líneas vacías → `<br>` de separación.
  - Líneas normales → `<div>` sin dependencia de `white-space: pre-wrap`.
- **Eliminación de `white-space: pre-wrap` en el boletín:** Esta propiedad CSS no es respetada por la mayoría de clientes de correo (Gmail, Outlook). La nueva función reemplaza el comportamiento con HTML explícito, garantizando que la estructura visible en la preview del boletín sea idéntica a la del correo enviado.

### Verificación de Issues Incompletos

#### AUDIT-EXPORT-028: Descarga flexible de logs de auditoría — Confirmado Listo

- Verificado que el componente de auditoría expone 5 modos de exportación (filtros actuales, por cantidad, últimos días, últimos meses, todos) con `mat-hint` visible y ejemplos exactos (`2, 7, 15` días; `1, 3, 6` meses) tal como requería el issue.

#### UI-HEALTH-033: Barra de salud de servicios críticos — Confirmado Listo

- Verificado que la barra de salud usa `*ngIf="isAdmin"` (solo admins), tiene fondo y borde separado visualmente del toolbar, y los chips usan colores de alto contraste (`#1f7a35`/blanco, `#b71c1c`/blanco) con `font-weight: 600` para máxima legibilidad.

## [v1.5.28-beta] - 2026-04-08

### Ayuda Contextual y UX (REP-GEN-039)

#### Sistema de globos dinámicos "Top-Aligned"

- **Nueva UX Avanzada:** Se reemplazó el panel de guía estático por un sistema de ayuda contextual disparado por foco (`focus/blur`).
- **Posicionamiento Inteligente:** Se implementó una estrategia de alineación superior que coloca los globos sobre el campo, eliminando recortes en los bordes de la pantalla y la necesidad de scroll horizontal.
- **Animaciones Premium:** Integración de `anime.js` para efectos de "pop-up" suaves con aceleración por hardware (escala y traslación vertical).
- **Consistencia:** Limpieza de clases manuales y unificación del comportamiento de ayuda en los modos Reporte y Boletín.

### Docker y DevOps (DOCKER-OPT-040)

#### Optimización de Build y Concurrencia

- **BuildKit Caching:** Se asignaron identificadores únicos a los montajes de caché de npm (`npm-cache-backend` y `npm-cache-frontend`), permitiendo que ambos servicios se compilen en paralelo sin errores de colisión de archivos (`ENOTEMPTY`).
- **Imagen Base (Backend):** Se revirtió la imagen a `node:24-alpine` para restaurar la compatibilidad con los comandos `addgroup` y `adduser`, corrigiendo fallos de despliegue en Debian-slim.

### Saneamiento y Estabilidad de Compilación

#### Resolución de errores de metadatos (Build Fix)

- **Fix Angular Compiler:** Se resolvieron errores persistentes `TS2339` (Property does not exist) mediante el renombrado de métodos (`handleFieldFocus`/`handleFieldBlur`) y propiedades (`hintActiveId`) en `ReportGeneratorComponent`, forzando al compilador a invalidar cachés de metadatos corruptos.
- **Corrección de Validación (Bug Fix):** Eliminado el requisito erróneo de la sección "Resumen Ejecutivo" en el validador de boletines, permitiendo el envío exitoso cuando se dejan vacíos los campos opcionales (CVE y Referencias).

## [v1.5.27-beta] - 2026-04-07

### Boletín de Seguridad (logo/correo HTML)

#### Corrección integral de render de logo en Gmail/Outlook

- **Fix backend (newsletter MIME):** Se reforzó `POST /api/reports/newsletter/send` para preparar boletines con imagen inline robusta (`multipart/related` + `cid`) y fallback de adjunto estándar.
- **Fix backend (parser de `<img src>`):** Se reemplazó la extracción/reemplazo frágil por un escaneo seguro del primer `src` (`locateFirstImgSrcRange`, `extractFirstImgSrc`, `replaceFirstImgSrc`) para soportar `data:image` largos sin romper el HTML.
- **Fix backend (higiene de HTML):** Se agregó saneamiento defensivo para remover `<img>` inválidos cuando corresponda (`removeFirstImgTag`, `removeLeadingDataImageTags`) evitando logos rotos.
- **Fix backend (resolución de logo):** La resolución del buffer del logo prioriza el HTML generado del boletín (incluyendo base64 PNG generado en frontend) y usa `AppConfig.logoUrl` como fallback final.
- **Compatibilidad de formato:** Se dejó el flujo operativo en PNG para correos (evitando problemas de render de algunos clientes con WebP inline).

#### Validación pre-envío en frontend

- **Nuevo precheck automático:** Antes de enviar boletín, el frontend valida presencia de logo (`<img src>` no vacío/placeholder), color negro explícito en textos clave (`#111111`) y secciones mínimas requeridas.
- **Bloqueo preventivo:** Si la validación falla, el envío se detiene y se informa el motivo al usuario en UI.

#### Estilo y legibilidad del boletín

- **Fix frontend (color):** Se reforzó color de títulos y párrafos en secciones del boletín con `#111111 !important` para evitar regresiones visuales (texto verde en clientes de correo).
- **Branding frontend:** La carga de logo en el generador vuelve al flujo de conversión a PNG base64 controlado para email (no solo URL directa), preservando consistencia de render.
- **Fix frontend (pegado enriquecido, `UI-NEWS-037`):** En `/main/report-generator` (modo Boletín) se intercepta el pegado `text/html` en `Resumen Ejecutivo`, `Impacto`, `Acciones Recomendadas` y `Referencias`, normalizando a texto legible con estructura (saltos, viñetas y filas tipo `col1 | col2`) para evitar contenido “achochlonado”.

#### Observabilidad

- **Logs de newsletter permanentes:** Las trazas de diagnóstico del flujo de boletín quedaron activas de forma fija en backend (`newsletterDebug`) para auditoría operativa sin depender de flag ENV.

#### Documentación y claridad operativa

- **README actualizado:** Se añadió sección de novedades recientes (UX, boletines, seguridad y estado de IA local en preparación) para lectura rápida del estado real del producto.
- **API actualizada:** Se incorporó `POST /api/reports/newsletter/send` en `docs/API.md` con notas de comportamiento 1:1 y diagnóstico de fallos parciales.
- **Troubleshooting actualizado:** Se agregó guía específica para incidencias de pegado enriquecido en boletines (texto corrido/achochlonado), con pasos de verificación y recuperación.
- **Runbook ampliado:** Se incorporó flujo operativo diario del Boletín de Seguridad, incluyendo checklist de uso y recomendaciones de contenido.
- **Operations ampliado:** Se añadió validación funcional mínima del modo Boletín (preview, envío 1:1 y prueba de pegado enriquecido).
- **Architecture ampliado:** Se agregó diagrama de flujo actual de envío de boletines y diagrama objetivo para IA local planificada (`AI-SUMMARY-001`).
- **Security ampliado:** Se documentaron controles de seguridad requeridos para IA local en modo preparación (RBAC, ejecución efímera, timeout/kill, auditoría técnica y no fuga de datos).

### Cierre QA de issues reabiertos (2026-04-07)

#### Auditoría / Exportación (`AUDIT-EXPORT-028`)

- **Claridad de rango temporal:** Se aclaró la UX de exportación para evitar ambigüedad en "Últimos días/meses", incorporando formato explícito por `N` (`Últimos días (N días)`, `Últimos meses (N meses)`).
- **Ayuda contextual visible:** Se agregaron ejemplos directos en UI (`2, 7, 15, 30` días y `1, 3, 6, 12` meses) y etiquetas dinámicas del campo numérico según modo.
- **Reutilización de filtros activos:** Se añadió modo de exportación **Filtros actuales (incluye fechas)** para descargar respetando exactamente los filtros del formulario (búsqueda, categoría, evento, nivel y rango de fecha), además de los modos por cantidad/ventana.

#### Salud de servicios (`UI-HEALTH-033`)

- **Control por rol:** La barra/chips de salud quedó restringida solo a `admin` (frontend y backend), eliminando exposición innecesaria para otros perfiles.
- **Mejora de legibilidad:** Se separó visualmente del toolbar principal y se reforzó contraste por estado (`ok/warn/down`) con tipografía legible en todos los chips.

#### Reintentos guiados (`INT-RETRY-034`)

- **Trazabilidad de reintentos:** SMTP y GLPI ahora incluyen metadatos de reintento (`retryAttempt`, `retryCount`) tanto en llamadas de prueba como en eventos de auditoría para diferenciar intento inicial vs reintento guiado.

#### Micro-onboarding contextual (`UI-ONBOARD-035`)

- **Fix UX reportes:** Se corrigió el botón "Ver guía rápida" en `/main/report-generator` para evitar comportamiento de "botón muerto": al abrir la guía, hace scroll automático a la tarjeta de onboarding.

#### Dependencias frontend / seguridad (`DEP-NPM-012` seguimiento)

- **Remediación `npm audit`:** Se actualizaron dependencias de Angular a `20.3.18` y se aplicaron overrides de seguridad (`vite`, `picomatch`) en frontend.
- **Validación técnica:** `npm audit` reporta `0 vulnerabilities` y `npm run build` finaliza correctamente tras la actualización.

## [v1.5.26-beta] - 2026-04-05

### Generador de Reportes y Comunicación (REP-GEN-019)

#### Modo de Boletín de Seguridad

- **Feature (Frontend):** Se integró un modo dual en `/main/report-generator` mediante un selector visual que permite alternar entre "Reporte Técnico" y "Boletín de Seguridad" sin necesidad de recargar la página.
- **Flujo Simplificado:** El formulario del modo "Boletín" fue desacoplado de la dependencia obligatoria de _Log Source_ y alertas por cliente, priorizando campos orientados a la comunicación ejecutiva y generalizada (Título, Criticidad, Resumen Ejecutivo, Impacto, Mitigación y Referencias).
- **Escala CVSS Integrada:** Se reemplazó el menú genérico de "Nivel de Alerta" incorporando métricas estándar de CVSS (0.1 - 10.0), mapeadas a insignias de color (Verde, Naranja, Rojo y Granate) al exportarse al portapapeles.
- **Firma Automática:** El sistema ahora captura dinámicamente el nombre o identificador del usuario en sesión activa, firmando automáticamente el boletín generado (`Generado por [Usuario]`) en reemplazo del genérico "Bitácora SOC".
- **Branding Personalizado:** Se integró la extracción automática del logo corporativo configurado en el sistema para incrustarlo directamente en el Boletín de Seguridad. Al exportar el documento, la imagen se convierte dinámicamente a Base64 previniendo bloqueos de visibilidad en clientes de correo estricto (como Outlook), presentándose en un encabezado estructural que preserva el título y subtítulo centrados mientras mantiene el logo posicionado a la izquierda.

### Administración y Catálogos

#### Ajustes Operativos y Límites Globales (B48 / B49)

- **Borrado Físico de Catálogos (B48):** Se ajustó la gestión de "Tipos de Operación" en `/main/admin/catalogs`. Además de la opción de desactivación lógica (baja), se habilitó un botón de eliminación física total (`findByIdAndDelete`), permitiendo a los administradores limpiar permanentemente registros configurados por error.
- **Límites de Validación (B49):** Se incrementó la capacidad de subida de Logos de la plataforma de 2MB a 5MB (aplicado a buffers Multer y validación de strings Base64), otorgando tolerancia para imágenes institucionales de mayor tamaño o resolución desde el módulo de Branding.

### Rate limiting y operación de sesión

#### Resolución de falsos positivos en login

- **Fix backend:** Se resolvió el issue SEC-RL-018 que causaba un falso positivo de rate limit masivo (error "DEMASIADAS PETICIONES DESDE ESTA IP").
- Se ajustó el middleware general (`apiLimiter`) para soportar sesiones gestionadas por cookies (`auth_token`), evitando que compartan el bucket restrictivo anónimo (`apiPublicMax`) según su IP de origen (NAT).
- Las rutas de bajo riesgo previas al login, como `/api/config/logo` y afines, fueron exoneradas del cálculo global global limitante.

#### Fuga de memoria y desbordamiento de red en Layout

- **Fix frontend crítico:** Se resolvió una anomalía severa en `MainLayoutComponent` que generaba un desbordamiento exponencial de temporizadores (`setInterval`) por un anidamiento lógico. Esta anomalía causaba parálisis del navegador web, miles de peticiones simultáneas por minuto al backend provocando autoexpulsiones de sesión, y desencadenaba el error "Demasiadas peticiones desde esta IP" derivado en el inicio de sesión.

## [v1.5.25-beta] - 2026-04-03

### Plataforma de complementos

#### Publicación ZIP, visibilidad y operación

- Se elevó el límite de subida de paquetes ZIP a `25 MB` en validación backend, manteniéndolo fijo en código y no en variables de entorno.
- Se incorporó flujo práctico de análisis, preview y publicación para complementos ZIP estáticos desde `Admin > Complementos`, incluyendo detección de stack permitido, configuración sugerida y publicación administrada por plataforma.
- Se generaron paquetes de prueba para QA manual (`sin BD`, `persistencia local`, `API externa`) para validar instalación, uso y borrado end-to-end.
- Se implementó refresco reactivo del menú lateral de complementos tras crear, actualizar, publicar o eliminar, evitando depender de `F5` para ver cambios.
- Se reorganizó el menú lateral para escalar mejor: grupo colapsable de historial/entradas y bloque separado de complementos con tratamiento visual propio.

#### Routing, iframe y acceso seguro

- Se corrigió el flujo de preview/publicación de complementos estáticos normalizando URLs de iframe y rutas relativas bajo `/uploads/complements/...` para que funcionen correctamente detrás de proxy/nginx.
- Se añadió proxy explícito para `/uploads` y `/uploads/complements` en frontend nginx, alineando acceso desde Docker, desarrollo local y despliegue HTTPS.
- Se protegió el acceso directo a artefactos publicados y previews: ahora `/uploads/complements/*` exige autenticación y valida permisos de visibilidad; preview queda restringido a `admin`.
- Se ajustó la política de `iframe` y cabeceras para permitir cargar complementos publicados sin dejar los artefactos expuestos públicamente por URL conocida.
- Se simplificó la vista del contenedor de complementos para reducir el efecto de “cuadro dentro de cuadro”, quitando metadata redundante (`slug · versión`) y ampliando el área útil del iframe.

#### Resiliencia y seguridad operativa

- Se corrigió el circuit breaker de complementos `zip-static`: el health-check ya no intenta sondas HTTP a un servicio inexistente y ahora valida la presencia del artefacto publicado en disco.
- Se mantuvo aislamiento visual de complementos en `OPEN`, evitando que un complemento defectuoso impacte la aplicación principal.
- Se eliminó un `docker-compose.test.yml` residual para reducir ruido operativo y simplificar la superficie de despliegue de complementos.

### Seguridad y autenticación

#### Endurecimiento adicional

- Se eliminó el uso activo de token stub en `.env`, dejando solo guía comentada para pruebas locales controladas.
- Se ajustó el guard SSRF/outbound para permitir explícitamente hosts privados solo en escenarios autorizados de complementos/desarrollo interno.
- Se añadió soporte de auditoría con `source` y `sourceId` para eventos de complementos, permitiendo filtrar por slug y enrutar mejor los eventos a observabilidad/SIEM.

### Auditoría y observabilidad

#### Trazabilidad de complementos

- Se amplió el modelo `AuditLog` con `source` y `sourceId` y se agregaron índices para consultas operativas por complemento.
- Se extendió el endpoint y la UI de auditoría para filtrar por categoría `Complementos` y por `slug` específico del complemento.
- Se documentaron y centralizaron eventos de complementos (`complement.install`, `complement.update.*`, `complement.delete.*`, `complement.wipe.*`, `complement.circuit.*`, `complement.api.*`).

### Dependencias y build

#### Hardening de supply chain

- Se actualizó `nodemailer` a `^8.0.4` para mitigar advisories de seguridad en el flujo SMTP.
- Se migró `mjml` a `5.0.0-beta.2`, eliminando la cadena vulnerable heredada de `html-minifier` y adaptando el render de reportes a API async.
- Se forzó `glob@^13.0.6` mediante `overrides`, eliminando de la instalación productiva los warnings y ramas transitorias deprecadas ligadas a `glob@10.5.0`.
- Se validó generación de reportes y empaquetado con smoke tests, además de reconstrucción Docker con `npm install --omit=dev` sin vulnerabilidades productivas reportadas.

### Rate limiting y operación de sesión

#### Ajustes de despliegue

- Se corrigió el despliegue de variables de rate limit al contenedor backend: `docker-compose.yml` ahora propaga `RATE_LIMIT_WINDOW_MS`, `RATE_LIMIT_MAX_REQUESTS`, `RATE_LIMIT_MAX_AUTH_REQUESTS` y `RATE_LIMIT_LOGIN_MAX`.
- Se hizo configurable por entorno el límite del `loginLimiter`, evitando que quedara fijo en `5` intentos al margen de la configuración operativa.
- Se normalizaron valores de preproducción para evitar bloqueos artificiales por recarga/prueba intensiva y separar mejor límites públicos, autenticados y de login.

## [v1.5.24-beta] - 2026-04-02

### Cierre de Issues Operativos

#### Infraestructura y datos

- **INFRA-MONGO-001:** Se actualizó la imagen base de MongoDB a `mongo:8` en `docker-compose.yml` y se documentó el procedimiento de migración mayor (dump, limpieza de volumen y restore) en `docs/DEPLOY.md`.

#### Integraciones

- **B19:** Se completó la integración GLPI para dos modos de operación: despacho de resumen diario y despacho inmediato para eventos críticos (`incidente` / `ofensa`).
- Se agregó persistencia de estado de último despacho (`éxito/fallo`, canal, modo, mensaje) y trazabilidad de auditoría para intentos exitosos y fallidos.

#### Auditoría y autenticación

- **AUDIT-014:** Se corrigió la atribución de actor en `auth.login.success`, enviando actor explícito en backend para evitar que el login exitoso quede como acción de sistema.
- Se ajustó el frontend de auditoría para resolver actor con fallback de metadata cuando corresponda, mejorando trazabilidad forense.
- **MAIL-AUDIT-015:** Se enriqueció la auditoría de correo (`mail.send.success/fail`) con contexto operativo (`sourceModule`, `triggerType`, `triggerContext`, `shiftId/checklistId/entryType`, `smtpConfigId`, destinatarios sanitizados y conteo resuelto), se normalizó la causa de error y se agregó control de ruido para fallos repetidos; la UI ahora muestra causa y origen de disparo de forma explícita.

#### Plataforma de complementos

- **COMP-001 a COMP-011:** Se incorporó la base productiva de complementos con modelo `Complement`, API interna `/api/internal/v1`, Application Tokens con scopes, circuit breaker por complemento, shell iframe seguro, bridge `postMessage`, logging centralizado, overlays Docker y `complement-stub` para QA/integración.

#### Backups

- **BACKUP-AUTO-016:** Se rediseñó el scheduler automático de backups con estado persistente de ejecución (`lastAutoRunAt`, `nextAutoRunAt`, estado y mensaje), verificación por vencimiento en arranque/intervalo y eventos de auditoría de ciclo automático.
- Se añadió visibilidad de estado/última/próxima ejecución automática en la UI de administración de backups.
- **BACKUP-RET-017:** Se corrigió la depuración automática de respaldos locales para incluir `backup-*.json` y `backup-*.zip`, con cálculo robusto de antigüedad y trazabilidad por archivo (`BACKUP_RETENTION_CLEANUP_STARTED`, `BACKUP_RETENTION_FILE_DELETED`, `BACKUP_RETENTION_FILE_SKIPPED`).

#### Seguridad

- **SEC-HIGH-009:** Se mitigó riesgo de Regex Injection/ReDoS en búsquedas administrativas y autocomplete, aplicando escape estricto de patrones y límites de longitud para `search/q/topic`.
- **SEC-HIGH-010:** Se incorporó guard central de destinos salientes (solo HTTPS, bloqueo loopback/red privada, validación DNS y allowlist opcional por `OUTBOUND_ALLOWLIST`) aplicado a GLPI y Log Forwarding en guardado y ejecución.
- **SEC-MED-011:** Se eliminó logging sensible residual de autenticación/reseteo reemplazándolo por trazas sanitizadas sin exponer secretos ni links de recuperación.

#### Frontend

- **B34:** Se incorporó en Administración de Checklist la configuración de alerta por ítems NOK (switch + selección de cargos objetivo), persistida en configuración global.
- Se implementó en backend el envío automático de correo al registrar checklist con estados rojos, resolviendo destinatarios por cargo activo y adjuntando detalle/observación de cada ítem NOK en el mensaje.
- **FE-SASS-013:** Se migró en login el uso de Sass de `@import` a `@use`, eliminando la ruta deprecada para compatibilidad con Dart Sass 3.
- **B46:** Se reforzó el límite de contenido de entradas en UI con `maxlength=50000` en formulario principal y diálogo de edición, más truncado defensivo en `input` y aviso explícito al llegar al tope.
- **B47:** Se mejoró legibilidad del heatmap en temas claros (`light`, `sepia`, `pastel`) ajustando tonos bajos/medio-bajos y forzando color de etiquetas internas con mayor contraste.

#### Deuda técnica backend

- **DEP-NPM-012:** Se actualizó el árbol raíz de dependencias (`jest` 30 y reemplazo de `yamljs` por `yaml`) y se validó instalación de producción (`npm install --omit=dev`) sin presencia de `inflight` ni `glob@7`.
- Queda únicamente remanente de deprecación en subárbol de desarrollo/transitivo, sin impacto en runtime productivo actual.

## Histórico Consolidado - 2026-04-01

Migración documental de cambios cerrados que estaban marcados como `Listo` en `docs/ISSUES.md` pero aún no tenían asiento explícito en este changelog. Esta sección preserva el resultado funcional conocido sin inventar una versión histórica específica retroactiva.

### Infraestructura y Seguridad Base

#### Plataforma, autenticación y hardening inicial

- **INFRA-NODE-ALL:** Upgrade completo a Node 24 LTS con imágenes `node:24-alpine`, validando compatibilidad de Mongoose 8, bcrypt, webpack Angular y arranque estable de contenedores.
- **B-CRÍTICO-001:** Corregido el flujo por el cual los correos no llegaban al cierre de checklist.
- **B5:** Se protegieron rutas críticas que antes podían alcanzarse sin autenticación.
- **SEC-CRIT-001:** Se sanitizó `/api/config` para evitar exposición de credenciales SMTP y se endurecieron endpoints sensibles.
- **SEC-CRIT-002:** Se reforzó la recuperación de contraseña para evitar fugas de token y mantener links seguros.
- **SEC-CRIT-003:** Se corrigió el refresh indefinido de JWT expirados.
- **SEC-CRIT-004:** Se completó el RBAC faltante para `guest` en endpoints críticos.
- **SEC-CRIT-005:** Se aplicaron rate limits y defensas anti brute-force en autenticación.
- **SEC-HIGH-006:** Se eliminaron credenciales por defecto débiles del flujo principal.
- **SEC-HIGH-007:** Se redujo el riesgo de robo de JWT por XSS moviendo sesión a cookie `HttpOnly` y ajustando el flujo auth.
- **SEC-HIGH-008:** Se añadió validación estricta de nombres/rutas para neutralizar path traversal en backups.

#### HTTPS y transporte seguro

- **B28:** Se simplificó la configuración HTTPS con un wizard Angular más fluido y seguro.
- **SEC-HTTPS-ALL:** Se cerró un paquete amplio de fallos TLS/HTTPS: hot-reload de certificados con SNI, validaciones criptográficas previas a guardado, aislamiento de volúmenes y CORS estricto, manteniendo `0-downtime`.

### Base de Producto y Administración

#### Mejoras funcionales y de UX

- **B6:** Refactor de contraste dark mode mediante tokens y mejoras de legibilidad.
- **B8:** Implementada edición admin de entradas con whitelist y auditoría.
- **B9:** Se incorporó soporte de checklist por tipo y turno en backend y frontend.
- **B10:** Se habilitó branding configurable de favicon desde UI y endpoints dedicados.
- **B11:** Se amplió la auditoría de correo y de acciones operativas.
- **B12:** Se implementó el huevo de pascua del login.
- **B13:** Se implementó el sistema de huevo de pascua por hashtag.
- **B15:** Ajustes de compatibilidad visual del correo HTML en clientes dark/light.
- **B16:** Se implementó la auditoría avanzada según el alcance definido en ese momento.
- **B18:** Se creó el módulo general de integraciones en consola admin.
- **B21:** Se implementaron backups automáticos y retención.
- **B25:** Se mejoró la gestión visual y operativa de Log Sources/Clientes activos vs inactivos.
- **B27:** Se consolidó la consola admin unificada.
- **P1:** Se completó el plan general de actualización a Angular 20.

### Turnos y Asignación Operativa

#### Serie inicial `OPS-ASSIGN-*`

- **OPS-ASSIGN-001:** Se integró con API el selector de usuarios en Admin Turnos.
- **OPS-ASSIGN-002:** Se creó el CRUD dedicado `work-shifts/assignments`.
- **OPS-ASSIGN-003:** Se introdujo la colección `WorkShiftAssignment` para soportar recurrencia por días.
- **OPS-ASSIGN-004:** Se implementó el cálculo de estado `EN TURNO / FUERA DE TURNO`.
- **OPS-ASSIGN-005:** Se añadió refresco en vivo con `interval(60000)`.
- **OPS-ASSIGN-006:** Se extrajo lógica común a `shift-time.util.ts` para eliminar duplicación.
- **OPS-ASSIGN-007:** Se robustecieron reglas anti-solapamiento de asignaciones en backend.
- **OPS-ASSIGN-008:** Se corrigió manejo de timezone del turno con `moment-timezone`.
- **OPS-ASSIGN-009:** Se validó compilación frontend y refactor a utilities como base de pruebas de integración.
- **OPS-ASSIGN-010:** Se corrigió la columna `Asignado a` con un resumen de tabla adaptado al modelo operativo.

### Validación Técnica

- Se verificó que los items históricos migrados desde `docs/ISSUES.md` ahora quedan representados en este changelog.
- La tabla `✅ Listas` de `docs/ISSUES.md` puede vaciarse sin perder trazabilidad documental de cambios cerrados.

## [v1.5.23-beta] - 2026-03-20

### UI/UX + Frontend (EE-BAT-001)

#### Easter Egg #bat - comportamiento multi-murcielago y suavizado de trayectoria

- **Fix frontend:** El trigger en `Nueva Entrada` mantiene deteccion exacta de `#bat` (case-insensitive) en tiempo real y ahora crea un murcielago por cada token exacto detectado en el contenido.
- **Fix frontend:** Se elimino el patron de variacion global sincronizada que provocaba reinicios visuales grupales; cada murcielago conserva estado y variacion propios.
- **Fix frontend:** Se introdujeron variantes reales de recorrido (`bat-move-1..4`) y direccion opcional invertida por instancia para reducir trayectorias clonadas.
- **Fix frontend:** Se ajusto la reaccion al cursor para evitar efecto de "teletransporte": se removio la mutacion de duracion de animacion en runtime y se mantuvieron solo micro-desplazamientos acotados.
- **Fix frontend:** Se reforzo el clamping de movimiento para evitar recortes en bordes y zona de menu lateral, manteniendo visibilidad operativa sobre la UI.
- **Mejora funcional:** Se aumento el limite maximo de instancias de murcielago de `15` a `50` y se sincronizo el texto visible del tooltip/estado en interfaz.

### Validacion Tecnica

- Se validaron `entries.component.ts`, `entries.component.html` y `entries.component.scss` sin errores de compilacion posteriores al ajuste.

## [v1.5.22-beta] - 2026-03-19

### Auditoría — Mejora de visibilidad y categorización (B46+)

#### Tabla de auditoría — Redesign compacto y categorización de acciones

- **Fix frontend:** La tabla de auditoría en `/main/audit-logs` fue rediseñada para maximizar el espacio disponible en la columna **"Razón / Tipo"** y mejorar la identificación de acciones críticas.
- **Columnas optimizadas:** Se eliminaron columnas redundantes (`event`, `ip`) y se compactaron (`timestamp`, `actor`, `level`, `username`) para liberar espacio horizontal.
- **Nueva columna "Acción":** Indicador visual 👤 (usuario) vs ⚙️ (sistema) en columna separada, permitiendo identificar al instante si fue acción manual del operador o disparada automáticamente por scheduler/integración.

#### Detección de acciones del usuario vs sistema (B46+)

- **Fix frontend:** Implementado método `isSystemAction()` que detecta automáticamente si una acción fue dispuesta por un usuario o por el sistema basándose en:
  - Presencia/ausencia del actor en el log
  - Patrón del evento (`scheduler.*`, `cron.*`, `automation.*`, etc)
- **Lógica de display:** El indicador se renderiza con icono claro y tooltip descriptivo al pasar el mouse.

#### Categorización contextual de acciones (B46+)

- **Fix frontend:** Se incorporó método `getActionType()` que clasifica cada evento en una de 8 categorías visuales:
  - 🔗 **Integración** → GLPI, Log Forwarding, etc
  - 📧 **Correo** → SMTP, envíos de email
  - 🔐 **Autenticación** → Login, logout, reset de contraseña, cambios de IP
  - 📝 **Entrada** → Crear/editar/borrar entradas en la bitácora
  - ✓ **Checklist** → Completar/modificar checklists de turno
  - 🚨 **Escalación** → Triggers de escalación de alertas
  - ⚙️ **Configuración** → Cambios en settings de administración
  - 📋 **Evento** → Otras acciones genéricas
- **Rendering:** Cada categoría se muestra como un badge coloreado independientemente en la columna "Razón", haciéndola fácil de escanear.

#### Contexto detallado por tipo de acción (B46+)

- **Fix frontend:** El método `getReasonText()` fue expandido para extraer y mostrar información contextual específica de cada tipo de evento:
  - **Correo:** `✅ [CORREO] Para: usuario@mail.com | Asunto: Reporte`
  - **Login:** `✅ [LOGIN] vía LOCAL` o `❌ [LOGIN] intento fallido`
  - **Entrada:** `✅ [ENTRADA CREAR] [INCIDENTE] | Descripción/nota`
  - **Checklist:** `✅ [CHECKLIST COMPLETADO] Checklist del Turno`
  - **Cambio de IP:** `⚠️ [CAMBIO IP] 192.168.1.1 → 200.1.1.1 (probable VPN/Proxy)`
  - **Escalación:** `✅ [ESCALACIÓN TRIGGER] Rueda N2 | Detalles adicionales`
  - **Integración:** `✅ [INTEGRACIÓN] → glpi.example.com | OK`
- **Fallback robusto:** Todos los eventos muestran un estado visual (✅ = éxito, ❌ = error, ⚠️ = alerta) seguido de la categoría en mayúsculas y detalles específicos.

#### Estilos y UX optimizados (B46+)

- **Fix frontend (SCSS):** Las columnas ahora tienen anchos explícitos y flexibles:
  - `timestamp`: 130px (compacto)
  - `actor`: 40px (solo ícono)
  - `level`: 80px (chip)
  - `username`: 140px (nombre de operador)
  - `reason`: flex 1 (ocupa todo el espacio disponible)
- **Fix frontend:** Los badges de categoría (`action-category`) son inline-block con flex-shrink: 0 para no comprimir, dejando la máxima área para el texto de razón.
- **Fix frontend:** Se agregó `line-height: 1.4` en `.reason-text` para mejorar legibilidad del contexto multilínea.
- **Fix frontend:** Los emojis se renderizan con fuente del sistema para garantizar compatibilidad en todos los navegadores.
- **Fix frontend:** Se aumentó el `max-width` del contenedor a 1600px (era 1400px) para aprovechar pantallas modernas sin comprimir información.

#### Filtros de auditoría — categorías mejoradas

- **Fix frontend:** Las opciones de filtro por categoría ahora incluyen todas las categorías nuevas (`integración`, `correo`, `autenticación`, `entrada`, `checklist`, `escalación`, `configuración`) en el selector de categoría del formulario de búsqueda.

### Validación Técnica

- Se validó correctamente la compilación de TypeScript sin errores de tipado.
- Se verificó que el método `getActionCategoryLabel()` retorna etiquetas legibles en español.
- Se testing visual de los badges de categoría con contraste correcto en temas claro/oscuro.

### Auditoría — ajuste final de legibilidad operativa (B46+)

#### Tabla de auditoría — razón visible sin cortar y tooltip útil

- **Fix frontend:** La columna **"Tipo / Razón / Detalles"** fue ajustada para priorizar lectura operativa continua, aumentando ancho mínimo, permitiendo wrap real del texto y mejorando el espaciado vertical de la descripción.
- **Fix frontend:** El tooltip dejó de depender del `json` crudo del log y ahora se alinea con el texto procesado mostrado en pantalla, evitando exponer payloads técnicos poco útiles al operador.
- **Fix frontend:** El contenedor de razón quedó preparado para mostrar textos largos sin colapsar el badge de categoría, mejorando lectura de eventos extensos como correo, escalación y entradas.

#### Tabla de auditoría — limpieza de metadata y detalle expandido

- **Fix frontend:** Se incorporó limpieza de metadata para descartar estructuras serializadas no legibles como buffers de `ObjectId` provenientes de MongoDB, manteniendo solo contexto útil para operación.
- **Fix frontend:** Se añadió vista expandible por fila para revisar el detalle completo del evento sin truncamiento, incluyendo razón completa, metadata filtrada y datos de request/actor cuando existen.
- **Resultado operativo:** El módulo de auditoría ahora permite validar con claridad si el contenido mostrado es completo o resumido, sin depender de tooltips con binarios o JSON irrelevante.

### Reporte de turno — PoC como vista previa real del turno (B47)

#### Correo PoC — vista previa con datos reales del turno seleccionado

- **Fix backend:** `sendShiftReportPoc()` dejó de enviar un correo vacío y ahora genera una **vista previa real** del correo de fin de turno usando checklist y entradas del turno correspondiente a la fecha/hora de referencia.
- **Fix backend:** La PoC reutiliza la misma lógica de cálculo de ventana temporal del envío productivo, incluyendo turnos que cruzan medianoche, búsqueda de checklist de inicio/cierre y recorte de entradas dentro del período efectivo.
- **Regla funcional:** Si el turno sigue en curso, la vista previa muestra lo acumulado hasta el momento de ejecución; si ya terminó, muestra lo registrado dentro de ese turno para la fecha evaluada.
- **Fix backend:** El bloque **"Entradas por tipo"** se mantiene visible en la PoC y se alimenta con los datos reales del período; si no hubo entradas, se muestra igualmente con contadores en cero.
- **Seguridad operativa:** La PoC no registra envío productivo ni actualiza `lastReportSentAt`, por lo que puede usarse repetidamente para validar formato, contenido y canal SMTP sin alterar el flujo real de fin de turno.

#### UI de administración de turnos — semántica corregida del botón PoC

- **Fix frontend:** Los textos del panel de administración de turnos fueron actualizados para reflejar que el botón envía una **vista previa auditada** con datos reales del turno, no una prueba vacía.
- **Fix frontend:** El mensaje de confirmación posterior al envío también fue ajustado para comunicar explícitamente que se trató de una vista previa PoC del reporte.

## [v1.5.21-beta] - 2026-03-17

### Correcciones de Bugs (B42 / B43 / B44)

#### Report Generator — nitidez de evidencia en correo (B42)

- **Fix frontend:** Se mejoró el render de imágenes de evidencia en `frontend/src/app/pages/main/report-generator/report-generator.component.ts` manteniendo intacto el formato técnico de la tabla (ancho fijo y estructura).
- Las imágenes ahora guardan dimensiones reales al cargarse y se renderizan evitando upscaling innecesario (se usa el mínimo entre ancho técnico y ancho nativo), preservando proporción.
- Cada evidencia queda enlazada a su fuente inline para permitir apertura en mayor detalle sin romper el layout del reporte copiado.

#### Reporte de turno — refactor a MJML y dashboard escaneable (B43)

- **Fix backend:** `generateReportHTML()` en `backend/src/utils/shift-report.js` fue migrado de HTML concatenado manual a plantilla MJML compilada en runtime con validación estricta.
- Se incorporó header rediseñado con branding dinámico (`appTitle`) y favicon opcional (`AppConfig.faviconUrl`).
- Se añadió sección de **Resumen Ejecutivo** con conteos visuales de `OK`, `NO OK` y `Entradas`.
- El checklist pasó de tabla plana a bloques/tarjetas por servicio con columnas visuales de Entrada/Salida para lectura rápida.
- La bitácora pasó de lista simple a bloques independientes con jerarquía visual (cabecera temporal, metadatos y contenido).
- Observaciones en checklist se muestran solo cuando existe contenido (se elimina ruido visual por campos vacíos).

#### Reporte de turno — estado REPARADO en salida (B44)

- **Fix backend (mismo módulo):** Se implementó estado `REPARADO` (amarillo) solo en columna de salida cuando se cumple: entrada `rojo` y salida `verde`.
- La comparación se limita a casos donde checklist de inicio/cierre corresponde al mismo contexto (prioridad por `checklistId`; fallback por nombre normalizado).
- Regla preservada: si salida es `rojo`, siempre se muestra `ERROR` independientemente del estado de entrada.

#### Reporte de turno — ajustes de legibilidad y consistencia operativa

- **Fix backend:** Se eliminó el símbolo `🛡️` del título del correo para evitar ruido visual en clientes de correo.
- **Fix backend:** Header del reporte ajustado a paleta clara para mejorar visibilidad del favicon/logo corporativo.
- **Fix backend:** Se aumentó spacing/padding del bloque **Resumen Ejecutivo** para evitar que quede pegado a márgenes.
- **Fix backend:** El checklist del correo ahora respeta el orden operativo original de los servicios en lugar de ordenarlos alfabéticamente.
- **Fix backend:** Se excluyen ítems padre (agrupadores) del render y del cálculo de `NO OK`, evitando conteos inflados cuando el estado rojo proviene de hijos.
- **Fix backend:** La misma exclusión de ítems padre se aplicó al fallback de texto plano para mantener consistencia con HTML.

### Operación de Turnos (B45)

#### Correo de fin de turno diferido hasta checklist de cierre real (B45)

- **Fix backend:** El trigger automático de fin de turno ahora difiere el envío cuando aún no existe checklist de cierre y registra estado `PENDIENTE_POR_CIERRE` en lugar de enviar un reporte incompleto.
- **Fix backend:** En el trigger manual (al guardar checklist de cierre), la búsqueda de cierre se extiende hasta la hora real del disparo, permitiendo cierres tardíos fuera de la hora fin del turno.
- **Fix backend:** Se reforzó la trazabilidad operativa en scheduler y ruta de checklist con estados explícitos `PENDIENTE_POR_CIERRE` y `ENVIADO_DIFERIDO`.
- **Control de duplicados:** Se mantiene protección por `lastReportSentAt` para evitar doble despacho cuando conviven trigger automático y diferido.

#### Correo de turno — resumen por tipo de entrada (Operativa / Ofensa / Incidente)

- **Fix backend:** Se agregó bloque visual **"Entradas por tipo"** bajo la sección de checklist en el correo de turno, con 3 contadores fijos: `Operativa`, `Ofensa` e `Incidente`.
- **Ajuste visual final:** El bloque superior del correo quedó consolidado como **"Resumen Checklist"** y ambos resúmenes (`Resumen Checklist` + `Entradas por tipo`) usan layout de cajones con número grande y título inferior para lectura operativa rápida.
- **Regla funcional:** No se agrega categoría "Otros"; el resumen está acotado explícitamente a los 3 tipos operativos soportados por el modelo de entradas.
- **Robustez de conteo:** Se incorporó normalización/canonización de `entryType` (case/acento/plural) para mantener conteo correcto en escenarios históricos o importados (`operativa/operativas`, `ofensa/ofensas`, `incidente/incidentes`).

#### Correo de turno — robustez de disparo en cierre y scheduler

- **Fix backend (scheduler):** El envío automático dejó de depender del minuto exacto de `endTime` y ahora utiliza una ventana de tolerancia configurable (`SHIFT_REPORT_TOLERANCE_MINUTES`, default 10 min) para evitar pérdidas de disparo por desfases operativos.
- **Fix backend (trigger por cierre):** Al guardar checklist de `cierre`, el disparo manual usa `check.createdAt` como referencia temporal del reporte (en lugar de `new Date()`), mejorando correlación con el evento real registrado.

### Operación de Turnos (OPS-ASSIGN-011)

#### Asignaciones de turno aparentaban perderse tras deploy/reinicio

- **Fix backend:** `GET /api/work-shifts/current` ahora resuelve el analista activo desde la colección real `WorkShiftAssignment` considerando turno, día efectivo, vigencia (`validFrom`/`validTo`) y zona horaria, en lugar de depender del campo legacy `assignedUserId` embebido en `WorkShift`.
- **Fix backend:** El cálculo de asignaciones activas contempla correctamente turnos que cruzan medianoche, resolviendo el weekday operativo efectivo antes de filtrar recurrencia por días.
- **Fix backend:** El payload del turno actual vuelve enriquecido con `assignedUserIds`, `assignedUsers`, `assignedUserId`, `assignedUserName`, `assignedUserEmail` y `assignedUsersCount` ya reconstruidos desde la fuente real.
- **Fix frontend:** La columna `Asignado a` en Admin Turnos dejó de ocultarse según `shift.assignedUserId` y pasó a renderizarse desde el resumen real construido con las asignaciones operativas cargadas por API.
- **Diagnóstico validado:** Se comprobó contra la base real que las asignaciones seguían persistidas tras reinicio; el problema era de lectura/resolución post-deploy, no de borrado físico de `WorkShiftAssignment`.

### Ajustes UI Operativos (Checklist / Notas / Alertas)

#### Checklist — comportamiento del acordeón principal

- **Fix frontend:** El panel principal del checklist vuelve a iniciar cerrado por defecto y solo cambia su estado cuando el usuario lo abre/cierra manualmente.
- **Fix frontend:** Se eliminó la apertura forzada al recargar/cambiar tipo de checklist para evitar comportamiento inesperado en operación.

#### Notas laterales — convivencia con trabajo operativo

- **Fix frontend:** El panel derecho de notas se mantiene visible sin bloquear interacción del contenido principal (checklist, entradas, formularios) al remover el backdrop de bloqueo en el contenedor principal.
- **Fix frontend:** Se desactivó el auto-focus agresivo del panel de notas para evitar pérdida de foco al usuario durante la edición operativa.
- **Fix frontend (escritorio):** Se ajustó el desplazamiento del contenido con notas abiertas para priorizar uso en PC y conservar mejor área útil de trabajo.
- **Fix frontend (escritorio final):** El panel de notas quedó en modo lateral `side` (comportamiento equivalente al menú izquierdo), con botón de cierre interno y recalculo automático de ancho del contenido (`autosize`) al abrir/cerrar.

#### Alerta especial de escalamiento — contraste de color

- **Fix frontend:** El diálogo de alerta especial migró de colores hardcodeados a variables del sistema de temas (`--text-primary`, `--text-secondary`, `--state-warning`, `--state-warning-bg`) para corregir contraste en modo oscuro y mantener consistencia visual en todos los temas.

### Dependencias / Compatibilidad

- **Backend:** Se agregó dependencia `mjml` en `backend/package.json` para compilación de correos compatible con clientes como Outlook/Gmail.

### Validación Técnica

- Se ejecutó validación de runtime de `generateReportHTML()` con compilación MJML exitosa (`OK_MJML`).

## [v1.5.20-beta] - 2026-03-17

### Correcciones de Bugs (B35 / B36 / B39 / B40 / B41)

#### Checklist — Estado derivado de ítems padre (B39)

- **Fix backend:** El endpoint `POST /api/checklist/check` ya no exige `observation` en nodos padre cuando su estado es `rojo` derivado de sus hijos. La validación de observación ahora aplica **solo a nodos hoja** (sin hijos definidos en la plantilla).
- **Fix frontend:** El estado de un ítem padre se deriva automáticamente desde el estado de sus hijos (rojo si alguno está en rojo, verde si todos están en verde, pendiente si alguno no ha sido respondido). El padre ya no muestra campo de estado ni observación manual.

#### Catálogo / Generador de reporte — Búsqueda de ofensas cortas (B40)

- **Fix backend:** Corregido error `Invalid $project :: caused by :: Cannot do exclusion on field _score in inclusion projection` en el pipeline de agregación de `GET /api/catalog/events`. El campo `_score` utilizado para ranking ya no se incluía explícitamente en el `$project`, causando que MongoDB rechazara la consulta al mezclar inclusión y exclusión.
- Resultado: búsquedas con términos cortos como `TOR` ahora retornan correctamente el evento rankeado como primera coincidencia.

#### Recuperación de contraseña — URL incorrecta en email (B41)

- **Fix backend:** El link de reset enviado por email usaba el valor hardcodeado `https://localhost:4200`, con protocolo y puerto incorrectos e inaccesible desde clientes reales.
- **Solución:** Creado nuevo módulo utilitario `backend/src/utils/frontend-url.js` con resolución dinámica de la URL del frontend en el siguiente orden de prioridad:
  1. Variable de entorno `FRONTEND_URL` (override explícito, opcional).
  2. Header `Origin` de la request (fuente principal — siempre contiene el host/IP/protocolo exacto desde el que el usuario accedió).
  3. Header `Referer` de la request.
  4. `HOST_DOMAIN` + detección de protocolo via `X-Forwarded-Proto` / `req.secure`.
- **Corrección automática de puerto:** Si el protocolo detectado es `https:` pero el puerto corresponde al puerto HTTP del frontend (o viceversa), el módulo corrige automáticamente al puerto correspondiente (`FRONTEND_HTTPS_PORT` / `FRONTEND_PORT`).
- La variable `FRONTEND_URL` queda comentada por defecto en `.env.example` — la detección automática via `Origin` cubre el 100% de los casos de uso normales sin configuración adicional.

#### Checklist — Header y último check real (B35)

- **Fix frontend:** El título principal de `/main/checklist` se fijó como **"Checklist del Turno"** y el nombre de la plantilla activa quedó como subtítulo contextual.
- **Fix frontend:** El panel de evaluación deja de mostrar texto hardcodeado y usa el nombre real de la plantilla activa (`activeChecklist?.name`) con fallback seguro.
- **Fix backend:** `GET /api/checklist/check/last` ahora retorna el último check global del equipo (ordenado por `createdAt`), corrigiendo el caso donde se mostraba un registro antiguo por filtrar solo por usuario autenticado.

#### Layout principal — Mejor uso de ancho en escritorio (B36)

- **Fix UI/UX:** El cajón derecho de notas cambió a `mode="over"` para evitar comprimir permanentemente el contenido principal.
- **Fix UI/UX:** Se incorporó clase dinámica `.with-notes-open` en el contenedor principal para aplicar `margin-right` solo cuando el panel de notas está abierto, evitando solapamiento visual.
- **Fix UI/UX:** Se eliminó la restricción `max-width: 900px` del checklist para aprovechar mejor pantallas grandes y mantener comportamiento responsive.

## [v1.5.19-beta] - 2026-03-11

### Reparaciones Críticas (Post-Reinicio Docker)

- **Fix SSL (B37):** Implementación de "Hot Reload" en `SNICallback`. El servidor ahora intenta recargar certificados en caliente tras un reinicio de Docker si detecta que el contexto criptográfico se ha perdido.
- **Fix API assignments (B38):** Se corrigió un conflicto de rutas que causaba un error 400 al cargar turnos. Se reordenaron las rutas en el backend y se ajustó el frontend para usar un endpoint específico `/api/work-shift-assignments`.

### Automático

- Sincronización de versión basada en iteraciones de Git (199 commits totales).

## 2026-03-10

### Interfaz / Login (Cyber v3.5 - Matrix Redesign)

- **Rediseño del Tema Cyber (Legacy Infoflow):** Se reconstruyó el tema de login inspirado en Matrix/Cyberpunk con un enfoque de **Estructura de Alto Contraste**.
- **Estrategia de Visibilidad Nuclear:** Ante problemas de caché y herencia CSS, se implementó una estrategia de especificidad máxima (`body & .cy-* !important`) que garantiza que todo el texto sea **blanco puro (#ffffff)** o **verde neón (#00ff41)** sobre fondos **negro sólido (#000000)**, eliminando la invisibilidad de mensajes de información y errores.
- **Renombramiento de Clases (Cache-Busting):** Se migraron todos los selectores de `if-` a `cy-` para invalidar versiones antiguas del CSS en los navegadores de los usuarios finales.
- **Branding Dinámico en Login:** El título de la página de login ahora se sincroniza automáticamente con el campo "Título barra superior" de la configuración de Branding en el panel de administración.
- **Animación de "Typing":** Se añadió un efecto de escritura en tiempo real para el subtítulo del tema Cyber, mejorando la estética premium del portal.
- **Refactorización de UX Manual (Feedback Usuario):** El toggle de visibilidad de contraseña se cambió de iconos/emojis a etiquetas de texto puro (`[VER]` / `[OCULTAR]`) para mantener la coherencia con el estilo de terminal retro. Se simplificó la interfaz eliminando iconos redundantes en los campos de usuario y contraseña.
- **Selección de Texto Forzada:** Se sobreescribió el color de selección del navegador para que el resaltado sea blanco-sobre-negro dentro del portal de login.

### Backend / Configuración

- **Corrección en API de Logo/Config:** Se arregló un bug crítico en `GET /api/config/logo` que causaba que el sistema ignorara el tema guardado en la DB cuando no había un logo cargado, forzando erróneamente el tema 'CRT'.
- **Integración de AppTitle en Login:** El endpoint de configuración base ahora expone el `appTitle` para evitar llamadas redundantes al cargar el portal.

## 2026-03-06

### Infraestructura / Arquitectura (Upgrade)

- **Migración a Node 24 LTS (Cero Tiempo de Inactividad):** Se actualizó el núcleo completo del sistema. Las imágenes de Backend saltaron de `node:18` (Fin de Vida) a `node:24-alpine` con el nuevo compilador Alpine/musl-libc. El Front-end Builder saltó de `node:20` a `node:24-alpine`. Las librerías críticas en C++ (`bcryptjs`, driver nativo de `mongoose 8`) compilaron exitosamente bajo esta nueva arquitectura sin causar fugas de memoria o timeouts en MongoDB.
- **Migración a Express 5.1 LTS:** Se actualizó el framework web de `express@4.18` a `express@5.1.0`. Se corrigió la ruta wildcard del SPA fallback (`*` → `/*splat`). Se actualizó `multer` a la versión `2.1.1` (corrige CVE-2025-47935 y CVE-2025-47944 de DoS) y `helmet` a la versión `8.0.0`. No se requirió ningún otro cambio de código gracias a que el proyecto no usaba APIs deprecadas. Express 5 aporta manejo automático de errores async y mejoras de seguridad.

### Backend / Admin (Backup & Restore)

- **Backup ZIP Completo (Full System Backup):** Se rediseñó completamente el sistema de backup y restauración. El endpoint `POST /api/backup/create` ahora produce un único archivo **`.zip`** que contiene: (1) un `data.json` con las 24 colecciones de MongoDB, (2) la carpeta `/uploads` completa (logos, imágenes), y (3) los certificados SSL de `/secrets` que sean legibles. El endpoint `POST /api/backup/restore` fue actualizado para descomprimir el ZIP y restaurar tanto la base de datos como los archivos físicos. Se mantiene compatibilidad con backups `.json` legacy. Se agregaron las dependencias `archiver` y `unzipper` al `package.json`.

### Sistema / Despliegue (Factory Reset & Seed)

- **Factory Reset Profundo (Purgar Todo):** Se modificó la ruta `POST /api/backup/purge`. Ahora, además de limpiar lógicamente todas las colecciones de MongoDB, el sistema vacía físicamente los directorios montados como volúmenes Docker (`/uploads`, `/logs`, `/backups`, `/secrets`) para evitar dejar archivos huérfanos. Se mantuvo intacto el funcionamiento interno de `.wt` de MongoDB para prevenir corrupción.
- **Script Exclusivo de Admin (`seed-admin.js`):** Se creó un nuevo script de inyección (`backend/src/scripts/seed-admin.js`) diseñado para entornos de producción. A diferencia de `seed.js`, este script inicializa **únicamente** al usuario Administrador Maestro leyendo explícitamente las credenciales del `.env`, sin inyectar datos genéricos de prueba (turnos, clientes, checklists, etc.), manteniendo la base de datos totalmente limpia.
- **Actualización de Documentación (`DEPLOY.md`):** Se actualizó la guía de instalación rápida para reflejar claramente las dos opciones de inicialización de Base de Datos para los administradores: Opción de Producción (solo admin) vs Opción de Pruebas (datos genéricos).

## 2026-03-04

### Seguridad / Interfaz TLS (HTTPS)

- **Zero-Leak TLS Storage:** Los certificados SSL y llaves criptográficas ahora están estrictamente confinados en código a la subcarpeta aislada `/app/secrets`, enlazada por un volumen seguro (`docker-compose.yml`), eliminando por completo cualquier posibilidad de fuga de llaves privadas hacia las carpetas estáticas o públicas del sistema.
- **Validación Criptográfica Profunda:** En vez de análisis ingenuos (como buscar "BEGIN" en el archivo), el backend Node.js ahora emplea nativamente `tls.createSecureContext` de forma simulada _antes_ de aceptar un certificado y una llave. Archivos erróneos o protegidos por contraseña son bloqueados al vuelo con código HTTP 400.
- **Hot-Reloading sin Downtime (SNICallback):** El socket maestro HTTPS adopta el `SNICallback` dinámico de Node. Al reemplazar los archivos SSL/TLS desde la UI, el backend extrae el nuevo par de llaves y reemplaza la memoria criptográfica subyacente del listener instantáneamente (menos de un milisegundo) sin necesidad de asesinar procesos OS, ni desconectar a los clientes que estén navegando concurrentemente.
- **UI Simplificada y Drag&Drop:** El formulario "HTTPS / Seguridad" consolida la habilitación SSL en una simple carga de pares de archivos (`cert`, `key` y opcionalmente `ca`), desechando la antigua modalidad riesgosa de especificar rutas manuales del servidor que requerían conocimientos de CLI.
- **Seguridad en Redirección e Interacciones Proxy:** Reforzado el switch `forceHttps` con soporte transparente para balanceadores o proxies inversos que operan por encima (`X-Forwarded-Proto`). También las fronteras de CORS encriptan la comunicación exponiendo la variable de Retry si y sólo si el TLS es seguro.
- **Auto-Reinicio Inteligente Local:** Se reemplazó el reinicio manual de comandos por un sistema de _Long Polling_ en el Frontend (`start-dev.js`). El entorno de desarrollo Angular ahora consulta silenciosamente al backend cada 5 segundos y se auto-reinicia dinámicamente inyectando o removiendo el flag `--ssl` según los certificados activos.
- **Exterminador de Puertos Zombie Windows:** Se implementó una rutina de limpieza agresiva con `taskkill /pid [PID] /f /t` exclusiva para Windows en el script `start-dev.js`, garantizando que el puerto `4200` y todo el árbol de procesos huérfanos de Node/Angular se liberen al 100% durante los auto-reinicios, eliminando errores de puertos ocupados (`EADDRINUSE`).
- **Feedback UI en Vivo (Cuenta Regresiva):** Se inyectó un timer reactivo dentro de los botones de la consola "HTTPS / Seguridad". Al guardar configuración de puertos, borrar certificados o subir nuevos certificados SSL (0-Downtime), ahora la UI bloquea la pantalla y muestra una cuenta regresiva animada de 15 segundos en el propio botón antes de redirigir mágicamente al navegador hacia las rutas correspondientes (`http://` o `https://`).
- **Corrección de Condición de Carrera Asíncrona:** Se arregló un bug visual (`ERR_EMPTY_RESPONSE`) ajustando la lectura de éxito desde el frontend hacia el estado de persistencia `httpsEnabled` del Payload, ignorando el estado volátil `httpsReady` ya que la instanciación criptográfica del núcleo Node.js TLS es naturalmente asíncrona la primera vez.

### Operación / Turnos (OPS-ASSIGN)

- **Asignaciones Operativas de Turnos Granulares:** Creado nuevo módulo que permite asignar a usuarios a turnos específicos seleccionando días de la semana activos en particular (ej. Turno Noche solo los Lunes, Miércoles y Viernes).
- Añadido soporte real de Zona Horaria (`moment-timezone`) para el cálculo inteligente del turno en curso, validando la hora local del lugar configurado en vez de la del servidor (`/api/work-shifts/current`).
- Se agregó componente UI para asignar múltiples días (Lunes a Domingo) en la grilla visual de turnos.
- Implementación de estado reactivo en UI vía Observers (`interval`) para no tener que refrescar manualmente la página al evaluar si el analista entra en turno.
- Refactorizada fuertemente la gestión de turnos retirando del `WorkShift` el arreglo duro `assignedUserIds` e introduciendo el modelo `WorkShiftAssignment`.
- Adaptado el cálculo frontend de horas (`isShiftActiveNow`, `timeToMinutes`) en la utilidad centralizada `/utils/shift-time.util.ts`.
- Añadidas validaciones anti-solapamiento estrictas a nivel de backend para rechazar explícitamente cuando a un usuario se le asignan dos turnos cruzados o empalmados físicamente el mismo día.

## 2026-03-03

### Registro (16:42 - UTC 0 )

- Se consolidaron los cambios funcionales B29/B30/B31/B32/B33 en backend, frontend y documentación operativa.

### Operación / Turnos (B29-B30)

- Se agregó módulo de asignación operativa en Admin de Turnos para vincular analista ↔ turno bajo la tabla principal.
- Se implementó estado operativo en vivo (`EN TURNO` / `FUERA DE TURNO`) con evaluación de horario y soporte de cruce de medianoche.
- Se incorporó resumen por períodos en Escalación Interna: mes actual, mes anterior en acordeón e histórico bajo demanda con filtros (`fromDate`, `toDate`, `limit`) en backend/frontend.

### Escalación / Datos (B31)

- Se consolidó Escalación sobre `CatalogLogSource` como fuente única de clientes habilitados.
- Se agregó limpieza en cascada al eliminar Log Sources (servicios, contactos, reglas de escalación y entradas RACI asociadas).
- Se incluyó script de migración `migrate-escalation-clients-to-log-sources` y script npm en backend para ejecutar la migración.

### Usuarios / Segmentación (B32)

- Se extendió modelo y CRUD de usuarios con campo `cargoLabel`, validaciones, índice y soporte de cargos base + cargo personalizado.
- Se agregó rol `auditor` en validaciones y formularios administrativos.
- Se incorporó columna de cargo en listado de usuarios y exposición de cargo en `/api/users/list` para consumo en módulos operativos.

### Recordatorio Escalación Interna (B33)

- Se reemplazó el enfoque semanal complejo por recordatorio simple diario por cargos configurados.
- Se movió la configuración B33 desde Checklist Admin hacia Escalación Interna (activar recordatorio + selección múltiple de cargos).
- Se implementó envío automático por scheduler a usuarios activos con email y `cargoLabel` coincidente.
- Se agregó endpoint de prueba `POST /api/escalation/admin/reminder/test` y botón UI **Probar recordatorio** con feedback de destinatarios.
- Se aseguró visibilidad de catálogo base de cargos (N1/N2/N3, QA, Pentester, Arquitecto SIEM, CSM, Jefatura/Gerencia) aunque no existan usuarios aún en todos los cargos.

### Checklist / Configuración

- Se mantuvo Checklist Admin enfocado en parámetros de checklist (cooldown + alerta/hora) y se retiró de ahí la configuración operativa de B33.
- Se agregaron/normalizaron campos de `AppConfig` para alertas y recordatorios (`escalationReminderEnabled`, `escalationReminderCargoLabels`, `lastEscalationReminderDate`).

### Runtime Frontend / Estabilidad Dev

- Se simplificó `main.ts` para bootstrap standalone limpio y evitar cargas duplicadas de módulos en desarrollo.
- Se ajustó entorno de desarrollo a `apiUrl: '/api'` y se agregó `proxy.conf.json` para `/api` y `/uploads`.
- Se deshabilitó HMR y prebundle en `serve` para mitigar colisiones `NG0912` de IDs de componentes en runtime dev.
- Se agregó script `frontend/scripts/restart-clean.js` para reinicio limpio del puerto `4200` y se reforzó `restart-clean` en backend (validación estricta de puertos).

### Documentación / Control

- Se actualizó `ISSUES.md` marcando B30/B31/B32/B33 como listos y registrando pendientes/alcances de asignación operativa.
- Se actualizaron capturas y referencias visuales en `docs/SCREENSHOTS.md`.
- Se validó compilación de frontend posterior a los cambios de configuración y runtime.

### Registro (realizado por usuario)

- Se consolidó este bloque como cambios ejecutados por el usuario con fecha **03/03**.

### Backend / API

- Se corrigió error interno en backup automático de prueba (`POST /api/backup/test-auto`) ajustando llamadas de auditoría para evitar `500`.
- Se extendió `AppConfig` con `appTitle` para branding dinámico en barra superior.
- Se implementó configuración HTTPS en `AppConfig` (`httpsEnabled`, `forceHttps`, `httpsPort`, certificados TLS) y validación en `PUT /api/config`.
- Se agregó endpoint de carga de certificados TLS por archivo (`POST /api/config/security/certificates`) con soporte para `cert`, `key` y `ca`.
- Se actualizó `server.js` para:
  - cargar configuración HTTPS desde DB al iniciar,
  - iniciar listener HTTPS si está habilitado y con certificados válidos,
  - aplicar redirección forzada a HTTPS solo cuando HTTPS está efectivamente activo,
  - robustecer CORS en producción para transición `http/https` por host.

### Frontend / UI

- Branding:
  - se removió el título fijo lateral,
  - se agregó y conectó título configurable centrado en barra superior,
  - se separó la edición de título en sección propia dentro de Branding.
- Se incorporó fuente personalizada para el título (`Monarchia Momentum`) para todos los temas excepto `cyberpunk`, con fallback de formatos (`woff2`, `ttf`, `otf`).
- Se ajustó tipografía del título superior para mejorar legibilidad:
  - respeto exacto de mayúsculas/minúsculas ingresadas,
  - incremento de tamaño,
  - ajuste de espaciado/weight/altura de toolbar según feedback visual.
- Consola Admin:
  - se creó sección separada **HTTPS / Seguridad** (`/main/admin/security`),
  - se añadió en navegación de `AdminConsole` sin mezclar con SMTP/Branding,
  - se cambió UX de seguridad a estilo Portainer (subida de archivos SSL/TLS en vez de rutas manuales).
- Catálogos:
  - se corrigió contraste de pestañas (`Eventos`, `Log Sources / Clientes`, `Alertas Especiales`, `Tipos de Operacion`) para `light`, `sepia` y `pastel`,
  - se dejó estilo neón específico solo para `cyberpunk`.

### Docker / Deploy

- Se actualizó `docker-compose.yml` para exponer puerto HTTPS de backend y pasar `HTTPS_PORT` por entorno.
- Se actualizaron variables en `.env.example` (`BACKEND_HTTPS_PORT`, `HTTPS_PORT`) y ejemplos de `ALLOWED_ORIGINS` orientados a HTTPS real en producción.
- Se reforzó `DEPLOY.md` con flujo de HTTPS en Docker (persistencia de certificados en volumen, reinicio de backend para aplicar listener TLS y orden seguro para activar `forceHttps`).

### Documentación / Control

- Se restauró `B19` en `ISSUES.md` tras eliminación accidental y se mantuvo fuera del ajuste no solicitado.
- Se mantuvo trazabilidad de cambios con verificación de compilación frontend posterior a modificaciones.

## 2026-03-02

### Plataforma / Arquitectura

- Se consolidó la separación de módulos en Admin: Integraciones SIEM/SOAR/NDR por un lado y GLPI en módulo independiente (`/main/admin/glpi`).
- Se dejó documentado y alineado el modelo de múltiples conectores simultáneos para SIEM (`udp/tcp/tls/http`).

### Documentación

- Se reforzó en README el estado del proyecto como **BETA** y se ajustó el mensaje de uso en producción.
- Se agregó en README un bloque de versiones declaradas y exactas para Angular, Express y Mongo (Mongoose).
- Se agregó en README un resumen de estado actual con cambios recientes (Admin unificado, GLPI separado, SIEM multi-conector, backups y auditoría).
- Se removió en README una referencia redundante de documentación para evitar duplicidad.
- Se actualizó la documentación de API para reflejar endpoints vigentes de Backup, Logging (multi-config) y GLPI.
- Se actualizó la documentación de arquitectura con mapa de módulos Admin y flujo de integraciones (SIEM multi-conector + GLPI separado).
- Se actualizó SETUP con advertencia beta, checklist post-instalación y requisito de tokens en GLPI modo API.
- Se actualizó ISSUES removiendo `SEC-STD-009` de pendientes.
- Se creó este `docs/CHANGELOG.md` y se enlazó desde README para trazabilidad de cambios.

### UI / Frontend

- En Integraciones se removió la frase redundante sobre GLPI como módulo separado.
- En módulo GLPI se agregó validación para bloquear guardado en modo API cuando faltan tokens.
- Se verificó compilación del frontend posterior a los cambios de validación y documentación.

### Backend

- Se agregó validación server-side en GLPI (`PUT /api/glpi/config`) para exigir tokens en modo API.
- Se reparó `backend/src/routes/reports.js` para corregir errores de sintaxis y restaurar handlers de reportes.
- Se normalizó flujo de validación para conservar configuración segura cuando existen tokens cifrados previamente y no se reenvían en el payload.

### Operación / Estabilidad

- Se realizó saneamiento de procesos sobre puerto `3000` para eliminar listeners residuales durante pruebas.
- Se revalidó arranque del backend tras los fixes críticos de rutas de reportes.

### Verificación de historial Git (main/develop)

- Se revisó historial y diferencias de ramas para validar trazabilidad de cambios visuales y de navegación admin.
- En este repositorio local no existe rama `develop` con ese nombre exacto; las ramas observadas fueron `main`, `Development-update` y `Developmen-update`.
- Comparación directa:
  - `main..Development-update`: 1 commit adicional (`84e6e09`, "Multiples cambios").
  - `Development-update..main`: sin commits.
  - `main` y `Developmen-update`: sin diferencias.

### Historial relevante confirmado (previo)

- **Tema Cyberpunk/Neon**: ajustes de paleta/tokens, tipografías y estilos neon confirmados en `frontend/src/styles.scss` (incluido en `84e6e09`).
- **Mejoras Dark Mode**: commits previos de contraste/legibilidad detectados en historial (`da9e5d1`, `9fcf7f1`, `9a86aaa`).
- **Orden/Consola Admin**: consolidación de menú y rutas en `/main/admin` con consola unificada (`frontend/src/app/pages/main/main-layout.component.ts`, `frontend/src/app/pages/main/main.module.ts`, `frontend/src/app/pages/main/admin-console/*`) incluida en `84e6e09`.
- **Tema login estilo CRT/Cyberpunk**: registrado en historial previo (`05093c8`).

---

## [Rewrite] Login — los 6 temas del legacy portados (corrige la Fase 3) - 2026-09-23

- **Fix — los logins de la Fase 3 no eran los del legacy**: `LoginShellComponent` había reducido los 6 temas a paletas de color sobre un único formulario genérico, siguiendo una instrucción de `spec/06` sección 8 que contradecía el pedido del dueño (reutilizar los logins existentes). Reemplazado por `LoginComponent`, portado de `frontend/src/app/pages/login/`: template y SCSS originales (CRT, Matrix/Infoflow, Moderno split-screen, Surrealismo, Windows 3.11, Unix 1989), selector flotante "Tema de Login", reloj, subtítulo tecleado, lluvia Matrix, animaciones CRT con anime.js 3.2.2, recuperación de contraseña y MFA contra la API Go.
- **Adaptaciones**: VT323/Orbitron autohospedadas (el legacy usaba Google Fonts); Gotham, imágenes de fondo y aviso de privacidad copiados del legacy; sin SSO ni easter egg (fuera de alcance / sin soporte en el backend nuevo); `*ngIf` → `@if` con la migración oficial; zoneless; se corrigió una fuga del legacy (listener `resize` del canvas Matrix nunca se quitaba).
- **Spec**: `spec/06-frontend-arquitectura-y-ui.md` sección 8 reescrita con la decisión y la tabla de adaptaciones.
- **Verificado**: 35 tests de frontend (incluye 12 nuevos del login: cada tema renderiza su propio layout, preferencia recordada, consentimiento obligatorio, MFA con `tempToken`, guía de error 401, recuperación anti-enumeración) y navegador real con los 6 temas: sin errores de JS, cero requests externos, sin assets rotos y login real contra la API en cada uno (24/24).

---

## [Rewrite] Nombre del producto: Bitácora Ops - 2026-09-23

- **Decisión — el producto pasa a llamarse "Bitácora Ops"** (`docs/adr/0013-nombre-producto-bitacora-ops.md`): el sistema ya no es solo la bitácora de un SOC, suma NOC, ticketera y escalación común.
- **Renombrado lo visible**: título del navegador, asistente de setup, los 6 temas de login (incluidos "Bitácora Ops for Workgroups" del Windows 3.11 y la consola Unix 1989), aviso de privacidad (ahora menciona SOC y NOC y gestión de tickets), asuntos de los correos de recuperación y cambio obligatorio de contraseña, e issuer TOTP.
- **Sin cambios, a propósito**: módulo Go, repo, contenedores/volúmenes `bitacora-*`, base `bitacora` y la clave de sesión del navegador; renombrarlos rompería imports, datos y sesiones sin beneficio para el usuario.

---

## [Rewrite] Fase 6 — Organizaciones, Directorio y Equipos — CERRADA - 2026-09-23

- **Backend — organizaciones y catálogo**: `/api/organizations` (client/contractor/carrier/internal) y `/api/log-sources` (catálogo de tecnologías, faltaba en el contrato).
- **Backend — activos (NOC)**: `/api/assets` con IP validada (`INET`, `409` si se repite), metadata JSON y coordenadas.
- **Backend — Directorio Global portado del legacy** (`internal/directory`, TDD): misma limpieza de datos, misma plantilla CSV (+ Especialidad), consolidación por union-find. Búsqueda sin tildes (`unaccent`, migración `000003`) y sobre datos cifrados por índice ciego.
- **Seguridad — índice ciego HMAC** (`crypto.Box.BlindIndex`) en vez del `sha256` plano del legacy, y auditoría sin PII.
- **Fix sobre el legacy**: teléfono normalizado antes de indexar (el legacy nunca encontraba el mismo número escrito distinto); la consolidación ya no fusiona por nombre solo ni por similitud difusa.
- **Backend — permisos por capacidad** (`middleware.RequireCapability`): `directory:write` / `directory:delete` reemplazan la lista de cargos hardcodeada del legacy.
- **Backend — equipos**: grupos, equipos, miembros (usuario o contacto), cobertura territorial (NOC) y canales de usuarios internos.
- **Fix — un solo canal preferido por contacto** (lo exige el esquema; la primera versión marcaba dos y fallaba).
- **Frontend**: pantalla Directorio portada del legacy (filtros, importar CSV, plantilla, consolidar, solo lectura, clic para copiar, edición en línea), pestañas Organizaciones y Equipos en Administración, `PermissionsService`.
- **Verificado**: 82 checks de API en base vacía temporal, 22 pasos de navegador real, 39 tests de frontend, Go en verde.
- **Cierre de fase**: checklist completo en `spec/02-alcance-y-roadmap.md`. Fase 7 (Motor de Escalación) queda desbloqueada.


---

## [Rewrite] Fase 7 — Motor de Escalación — CERRADA - 2026-09-23

- **Backend — motor de escalación** (`internal/escalation`, TDD): resuelve a quién avisar con una precedencia fija:
  1. política propia del activo;
  2. política de su zona o de la zona superior más cercana;
  3. equipos que cubren la zona.

  Un servicio SOC usa su propia política. Si no hay nada aplicable, responde 404 explícito, no una lista vacía.
- **Backend — registro de intentos** (`POST /api/escalation/actions`):
  - Cada intento (Contestó, No contesta, Ocupado, Inalcanzable) queda en un log **inmutable**: un trigger bloquea UPDATE/DELETE incluso por SQL directo (migración `000004`).
  - En modo "uno tras otro" el sistema indica a quién llamar después; agotado el paso, escala al siguiente.
  - La app no llama: el operador llama desde el teléfono dedicado y acá registra el resultado.
- **Backend — aviso por correo** (`POST /api/escalation/notify`): envía a los destinatarios del primer paso y siempre queda auditado. Respeta las ventanas de mantenimiento: con supresión no envía, informativa envía con nota. Una ventana sobre una zona cubre a todos sus activos.
- **Backend — nuevos endpoints**:
  - Ventanas de mantenimiento y RACI (solo dato).
  - Servicios SOC (`/api/services`), que faltaba.
  - SMTP (`/api/config/smtp` + prueba de envío), prometido en la Fase 4 y nunca expuesto hasta ahora; la contraseña nunca vuelve al navegador.
- **Backend — prototipo de shadow-diff** (`cmd/escalation-shadow-diff`): compara el flujo de escalación del legacy contra el nuevo y genera un reporte de discrepancias (pasos, modo, personas, teléfonos). Normaliza tildes y formatos de teléfono. El legacy real no tiene flujos cargados; se probó con casos armados con el mismo modelo.
- **Backend — primer admin desde `.env`** (`BOOTSTRAP_ADMIN_*`): se crea al arrancar si el setup está pendiente, para poder entrar a revisar sin pasar por el asistente.
- **Frontend — pantalla Escalamiento / Despacho**:
  - Tarjetas y flechas animadas **portadas del legacy** (`escalation-flow-preview`).
  - Botones directos Llamar / WhatsApp / SMS / Correo y botones de resultado.
  - Paso en curso resaltado con cuenta regresiva, siguiente persona resaltada, línea de tiempo, aviso por correo y banner de ventana vigente.
  - Sobrevive a un F5; responsive con flechas verticales en móvil.
- **Frontend — Administración**: pestañas Escalamiento (políticas, pasos, servicios SOC, ventanas de mantenimiento) y Correo (SMTP + prueba).
- **Fix encontrado al probar**: un `entryId` inexistente devolvía 500; ahora 404. En la tarjeta, un F5 borraba la escalación a medias; ahora se conserva.
- **Verificado**:
  - 72 checks de API + 4 de RACI sobre base temporal vacía, con correo real capturado en Mailpit.
  - 36 pasos de navegador real (escritorio y móvil).
  - 50 tests de frontend, Go en verde.
- **Cierre de fase**: checklist completo en `spec/02-alcance-y-roadmap.md`. Fase 8 (Turnos, Rotación y Dotación) queda desbloqueada.

---

## [Rewrite] Fase 8 — Turnos, Rotación y Dotación — CERRADA - 2026-09-23

- **Backend — motor de rotación de guardia** (`internal/rotation`, TDD, mismo patrón que `internal/escalation`): resuelve quién está de guardia ahora — un reemplazo puntual vigente gana siempre sobre el rol semanal regular; una fila del rol marcada como pausada se excluye sin buscar un reemplazo automático (pausar y dejar el hueco a la vista es la idea, no taparlo solo).
- **Gap real de contrato encontrado y cerrado** (mismo patrón que las Fases 5-7): el contrato original no traía forma de armar ni pausar el rol semanal (`rotation_slots`) — se agregaron `GET/POST/PATCH /api/rotation-slots`. Se revisó el legacy antes de diseñar: confirma que ese rol siempre se armó a mano, semana por semana, nunca por generación automática. Se dejó sin `DELETE` a propósito — pausar conserva el historial en vez de borrar, a diferencia del legacy.
- **Backend — matriz semanal de dotación/teletrabajo** (`GET /api/work-shifts/matrix`): Lunes a Viernes, una fila por analista interno, con quién tiene una novedad esa semana (licencia, vacaciones, trámite médico, capacitación, guardia, teletrabajo) listado primero. Colores tomados de la misma paleta semáforo del resto de la app, no de la paleta del legacy.
- **Backend — enlace público de solo lectura para la pantalla/TV de sala** (`POST /api/public-shares/telework`, `GET /p/telework/{token}`): primera página HTML servida directo por el backend, sin sesión. El token se genera al azar y solo se guarda su huella (nunca el token en claro, a diferencia del legacy); se autorrefresca cada 10 minutos y se actualiza sola si se regenera o desactiva.
- **Backend — notificación periódica de dotación a RRHH** (HU-5b): la programación (a quién, cuándo, qué filtro de rol) queda completa, pero el envío automático real todavía no tiene quién lo dispare — no hay ningún cron en el backend todavía, eso llega recién con la Fase 12 ("Notificaciones Programadas y Pulido de Correo"). El cuerpo del correo (texto plano) se probó a mano contra un servidor de correo de prueba.
- **Cierre de un pendiente de la Fase 7**: en la pantalla de Escalamiento, quien está de guardia ahora ya se distingue y se llama primero — antes ese dato siempre venía vacío porque el motor de rotación no existía todavía.
- **Frontend — pestaña Dotación** (`/shifts`): la grilla semanal, navegación entre semanas, y (solo para administradores) edición de un día con un clic y gestión del enlace de TV. La otra pestaña del mismo lugar ("Mi Turno", el checklist de inicio/cierre) sigue pendiente, llega en la Fase 11.
- **Frontend — Administración → Turnos**: dar de alta el ciclo de guardia de un equipo, armar y pausar su rol semanal, cargar reemplazos puntuales, definir turnos y configurar el correo periódico de dotación.
- **Verificado**: la lógica (Go y Angular) tiene pruebas automáticas y pasan todas, y ambos proyectos compilan limpios. Además, ya con Docker disponible, se probó contra el sistema real de punta a punta: se armó un equipo de guardia de prueba con su ciclo y rol semanal, se confirmó que un reemplazo puntual le gana al rol regular, y que ese reemplazo se refleja de verdad en la pantalla de Escalamiento (la persona de guardia sale primero, aunque su rol documental sea "respaldo"). También se generó el enlace de TV de verdad (se ve sin sesión, se auto-refresca, y revocarlo lo corta al instante) y se mandó un correo real de prueba de la notificación de dotación contra un servidor de correo de prueba, confirmando la entrega.

---

## [Rewrite] Fase 9 — Bitácora — CERRADA - 2026-09-24

- **Backend — registro operativo central** (`entries`/`entry_comments`): crear, listar con filtros (ámbito, tipo, tag, fechas, texto libre), ver el detalle con sus comentarios, editar, borrar y reclasificar en lote. Alcance recortado a lo que pedía esta fase: sin la parte que vincula con la ticketera (llega en la Fase 10) ni con GLPI (quedó fuera del corte desde la Fase 1).
- **Bug real encontrado, arrastrado desde hace varias fases**: en todo el spec, la búsqueda de texto libre decía apoyarse en una función de Postgres llamada `websearch_to_query` — ese nombre nunca existió; la función real se llama `websearch_to_tsquery`. Nadie lo había notado porque ninguna fase anterior había ejecutado esa búsqueda contra una base de datos real. Corregido en el spec y en el código; probado además con el caso que motivaba usar esa función en primer lugar: buscar algo como `"firewall &"` ya no rompe nada.
- **Decisión tomada con el dueño esta sesión**: la imagen de una entrada se sube y se guarda tal cual, sin convertirla a un formato más liviano ni limpiarle los datos ocultos de la cámara/dispositivo que la tomó. Esto ya estaba decidido así en la documentación interna del proyecto, pero dos otros documentos se habían quedado desactualizados y decían lo contrario — se dejaron todos consistentes. La razón de fondo: hacer esa conversión bien exige herramientas que no son compatibles con la forma simple y liviana en que está armado el resto del sistema, o herramientas nuevas sin trayectoria comprobada.
- **Gap real encontrado**: la imagen se sube antes de guardar la entrada (para poder mostrarla en la vista previa mientras se escribe), pero la tabla donde vive esa imagen exigía que la entrada ya existiera. Se ajustó para permitir una imagen "en espera" que se asocia a la entrada recién en el momento de guardarla — sin que en ningún momento la imagen toque el disco del servidor (todo va a la base de datos, un requisito ya existente pensado para cuando este sistema corra en dos servidores en paralelo).
- **Frontend — primera conexión en vivo del sistema**: el aviso de "hay una versión nueva disponible" ahora llega de verdad en tiempo real a la pantalla, sin que el usuario tenga que recargar para enterarse.
- **Frontend — autoguardado**: lo que se está escribiendo en el cajón de redacción se respalda solo cada 10 segundos, y las dos libretas de notas (el pizarrón compartido y la personal) se guardan solas 3 segundos después de dejar de escribir.
- **Bug real encontrado recién al probar con Angular de verdad** (no aparecía probando la API sola): la pantalla de Bitácora se rompía al cargar por un error de "fuera de contexto" en un componente interno de Angular. Corregido.
- **Frontend — pantalla de Bitácora** (`/entries`): muro con filtros, detalle de cada entrada con sus comentarios, redacción rápida con pegado de imagen (Ctrl+V), y los paneles de pizarrón/libreta personal en la misma pantalla.
- **Verificado**: contra el sistema real completo (API y base de datos reales) — búsqueda por tag y por texto (incluida la búsqueda "rota" que ahora no rompe nada), comentarios, borrado (una entrada ajena da error, la propia se borra), edición en lote, imagen subida y recuperada, borradores guardados y recuperados, notas guardadas, y el aviso en vivo llegando de verdad. También se probó en un navegador real: iniciar sesión, ver el muro con datos reales, abrir una entrada y ver su imagen y comentarios, escribir y guardar una entrada nueva y verla aparecer al toque, y ver el contenido real de las notas — todo sin errores.
