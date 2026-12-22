# Pendientes cerrados

Lo que salió de `spec/12-pendientes.md` porque ya está hecho o decidido. El detalle de cada cambio está en [CHANGELOG](CHANGELOG.md).

## Hecho (al 2026-10-07)

| Área | Estado |
| --- | --- |
| Núcleo (shell, 3 temas, ES/EN completo, OpenDyslexic), Ticketera, Respaldos, Turnos/Mi turno/Historial/Dotación, Administración, Reportes, Escalamiento (canvas v26), Directorio | Hecho y verificado (E2E con Postgres) |
| ETL legacy → 2.0 (`cmd/legacy-etl`, spec/13) | Hecho; ensayo de paridad 1 el 2026-10-06 (29.482 registros, 6 de 7 verificaciones) |
| Complementos (Fase 13b) | Hechos (2026-09-30) |
| Auditoría: escrituras (test de cobertura) + lecturas sensibles (contactos de escalamiento, Directorio) | Hecho (lecturas: 2026-10-07) |
| Setup inicial con "solo Ticketera" | Hecho (2026-10-07) |
| Evidencia del escalamiento en la bitácora (HU-1t punto 2) | Hecho (2026-10-07) |
| Eventos del informe (catalogEvents) migrados y sugeridos en Reportes | Hecho (2026-10-07) |
| Bundle inicial 381,9 kB (textos por pantalla); CSS del login 14 kB (temas aparte) | Hecho (2026-10-07) |
| Equipos: llamados dentro de la política, acciones en lote y borrado (migración 000030) | Hecho (2026-10-07) |

## Ensayo de paridad 1 (2026-10-06)

Checklist de paridad (`02` §2), respaldo en `respaldos/ensayo-2026-10-06/` (fuera de git). Lo que pasó:

1. Auth de punta a punta — ✅ el dueño entró con su contraseña del legacy en la 2.0 restaurada.
2. Shadow-diff del escalamiento — ✅ 4 de 4 clientes sin diferencias (falta la revisión humana: sigue en pendientes).
3. Calendario de guardia — ✅ con deltas explicados; el de "varias personas a la vez en un rol" quedó corregido el 2026-10-07 (se muestran todas).
4. Respaldo → restauración — ✅ 44 tablas idénticas.
5. Conteos de auditoría — ✅ 21.786 = 21.786.
6. Rendimiento con volumen real — ✅ 16–116 ms de mediana.

## Decisiones tomadas el 2026-10-07 (el dueño pidió cerrar todo)

| Tema | Decisión |
| --- | --- |
| Auditar lecturas sensibles | **Sí**, como el legacy y con sus mismos nombres: `escalation.view.contacts.read`, `directory.central.list.view` (sin guardar lo buscado) y `directory.central.detail.view`. Los reportes por usuario del legacy no existen en la 2.0. |
| `catalogEvents` (1.863) | **Se migran** a `report_events` (000027): "Nombre del evento" sugiere y rellena "Motivo", como el legacy. |
| Formato del reporte NOC | **El del legacy** (incidente): la regla es no diseñar correos nuevos y el legacy no tiene uno de NOC. |
| Setup "solo Ticketera" | **Sí**: tercera opción del asistente (`ticketsEnabled`). |
| `GET /api/audit-logs/events` | **Fuera de `04`**: nunca existió y Auditoría usa categorías fijas. |
| `tickets:assign` | **No se implementa**: hoy cualquier analista con Ticketera toma y asigna (comentario #13); un permiso nuevo se lo quitaría. |
| Mínimo de contraseña | Configurable por el admin, **6 por defecto** (000025). |

## Comentarios del desarrollador cerrados

1 ✅ (2026-10-02) el login  úede ser con user o correo, ademas el user puede ver la contraseña en todos sus login (asi ve si no se equivoco).
2 ✅ (2026-10-02) hay una falla de seguridad cuanod el token de sesion es invalido, puedo ver la aplicacion completa como que se guarda en cache  o nose pero puedo verla completa , sin datos pero puedo acceder
3 ✅ (2026-10-02) la activacion del modulo de tiketera  la quiero en /admin  modulos , asi no anda repartido  por todos lados
4 ✅ (2026-10-02; Equipos queda porque la escalación SOC también lo usa, sin los tipos NOC) tengo desativado  el noc  y aparece   el menu de equipos y lo mismo que soc  si  desactivo el soc  no deberia ver nada relacionado con soc a menos que exitan opciones que se usan en todo  ocn la tiketera debe funcionar igual, y eso debe ser automatico no esperar a que el user haga f5
5 ✅ (2026-10-02: era el caché, ahora en vivo) si activo NOC  no aparecen todas las config para noc
6 ✅ (2026-10-03, popup de Inicio y Cierre de turno) en /shifts  agregar el comentario de final de turno como popup bien bonito  , revisa le legasy   aca podriamso reutilizar el checklist  onda  un popup  por que asi como esta no me gusta  , ademas etsa bloqueaod   no puedo hacre  el texto de cierre
6.1 ✅ (2026-10-03) no hay cajon de texto para inicio de turno tomate del punto anterior para crear el popup  bien  , asi el user no tiene que bajatr al final para  escribir
7 ✅ (2026-10-02: idem 5) en  /entries  tengo activado el noc y no aparecen sus cosas
8 ✅ (2026-10-05, Administración → Marca) falta lo de branding, eso estaba en el legasy
9 ✅ (2026-10-03, botón Formato) tutorial para markdown onda el user  podra apretar un botoncito  en  /entri  y vera un popup  con detalles de markdown y como escribor asi en facil
10 ✅ (2026-10-05, menú Reportes Alt+8 + Administración → Avisos por cliente) falta el menu de reportes , que esta en legasy en /main/reports,  igual siempre se podria mejorar eso  porsiacaso, este menu lo hacen directamente los analistas porsiacaso ellos usan eso para los correos y esta enlazado con varias cosas de admin  segun el legasy   revisa y adecua al caso
11 ✅ (2026-10-05: con el rediseño del 17) el escalamiento lo tomo super mal y no se ve bien o no funciona bien pero no hay datos en escalamiento pero en admin si
12 ✅ (2026-10-02: editar/eliminar, tipos configurables con Mandante y "a través de") en aorganizaciones no puedo borrar ongs y  adems  todos las ong son mis clientes  para evitar drama son clientes  (gente que yo contrate) y mandantes (contratos que tengo con clientes mios) y tener la posibilidad de crear nuevos/modificar/borrar(para eso migracion a otro tipo antes si tengo clientes con ese tipo) si quiero, ademas de poder modificra las organizaciones que ya tengo (eso ahora no se puede)
13 ✅ (2026-10-02) la creacion de tiket esta mala equipo resolutor salen datos nada que ver  como ddp 2 llamado  nada que ver eso , ademas  que nos ea obligatorio agregar ese dato  se puede llenar despues, ademas esta el tema de tomar el tiket  y ahi se podria cargar altiro  el resolutor  , pero igual se podria modificar o agregar mas resolutore sa futuro
14 ✅ (2026-10-03, hasta 10 imágenes por comentario) aca es tiketer si que deberi apoder subir imagenes varias
15 ✅ (2026-10-02) en los tiket esta el cancelar pero eso seria  com tiket malo no valido pero lo toma como terminado , esta mal , cancelar es que el tiket esta malo y se borra toda existencia del tiket (solo lo hace el admin),  el resuelto  y el cerrado
16 ✅ (2026-10-02) las ventanas de manteniemiento las puede tambien crear el analista porsiacaso
17 ✅ (2026-10-05) la pantalla de escalamiento falta mejorarla  hay cosas que no se pueden hacer por decir ahora no puedo crear nuevos escaliemtos de nada y se quedoi con lo del respaldo  del legasy  y lo peor es que se restauro horrible
   ✅ 2026-10-05 construido según el canvas v26 (artboard "Escalamiento: flujo de llamados y vista compacta"):
   - Pantalla: servicio y cliente destacados; barra de incidentes; flujo de llamados con flechas animadas (legacy escalation-flow-preview); Recordatorio; contactos del nivel elegido en filas compactas; el flujo avanza solo al marcar No contesta (pool: siguiente contacto); "Saltar a este nivel"; historial forense del incidente con "Comentar". Sale "Aviso por correo".
   - **Pools** (decisión del dueño): grupo con nombre de personas de una empresa/área (TI-Nexo, Redes-Nexo, Ciber-Nexo; una empresa puede tener varios), configurado en Administración → Escalamiento, que se agrega a cualquier nivel como un solo integrante; se llama en orden, si uno no contesta el siguiente. Tabla `escalation_pools` + `escalation_pool_members` (orden) y `team_members.pool_id`.
   - **Incidentes**: registro real (`escalation_incidents`: título, servicio/política, GLPI # o ticket interno, abierto/cerrado), intentos (`escalation_action_logs.incident_id`) y comentarios por incidente.
   - **Recordatorio**: `escalation_policies.reminder`; ETL desde `catalogLogSources.escalationLegend` (ALFA, GLOBEX, SIGMA, Delta).
   - ETL: los pasos `pool` del legacy ("POOL de Nexo", "Pool Orion", "Pool llamados", "Aviso a N2") pasan a pools con nombre.
18 ✅ (2026-10-06, spec/14-modelo-er-legacy-2.0.md; de paso se encontraron y corrigieron 2 huecos del ETL: historial de checklists y personas del turno) necesito el modelo entidad  relacion entre legasy y 2.0
19 ✅ (2026-10-02) en modulos van NOC, SOC y Tiketera

20 ✅ (2026-10-05: la entrada queda con un comentario de sistema del ticket eliminado) "15 Cancelar ticket: ya no es un estado. Un ticket mal creado lo elimina un admin: se borra entero, con comentarios y tareas. El botón "Cancelar ticket" desapareció y un analista no puede eliminar."  cuanod borro un tiket se borra todo menos el comentario en bitacora ese se borra a parte   ese solo queda en el historico del sistema

21 ✅ (2026-10-06: hámsters kawaii radiactivos del dueño en el correo del legacy; envío diario portado) el correo de cunmpleaños el raton tiene 3 brazos  sigams esa idea de que sea amorfo pero ahora que sea aun mas kawai pero radiactivo  como el cap de mr bruns cuanod era radiotivi y solo queria dar amor

23 ✅ (2026-10-13, Administración → Territorio, revisado por el dueño: marcar un nodo marca todo lo de abajo, padre a medias en intermedio, nodos que se abren y cierran, regiones cerradas al entrar, Expandir/Contraer todo) en el tema de los territorio  no esta ordenado en arbol por decir quiero seleccionar una localidad completa  y no puedo por que selecciono ejemplo bio bio y no aparece altiro lo que bviene abajo como conce   lois angeles  etc  tengo que hacerlo uno por uno causa eso  molestia, seria bueno reparar eso

## Cerrados o construidos al 2026-10-28

Sacados de `spec/12-pendientes.md` el 2026-12-15, con su texto original. "Falta que el dueño lo revise" sigue abierto allá (§2.2).

| # | Qué | Quién | Estado | Detalle |
| --- | --- | --- | --- | --- |
| 1 | Commit y push de `el-diablo`, unir el PR a `main`, CI **sin avisos de deprecación** | Dueño | ✅ 2026-10-13 | §2 |
| 2 | Territorio en árbol (#23) | Dueño | ✅ 2026-10-13 | cerrados |
| 3 | Confirmar las 6 propuestas de los avisos por correo de la Ticketera | Dueño | ✅ 2026-10-13 | `15` §12 |
| 4 | Revisar cada correo en Outlook y Gmail (Fase 12) | Dueño | ✅ 2026-10-13 | §2.1 |
| 6 | Calendario de guardia: guardias de personas que ya no existen y cambio de semana (legacy 09:00) | Desarrollo + Dueño | ✅ 2026-10-13 | §1 |
| 7 | Mapa con OpenStreetMap (#24): investigar lo más liviano, diseñar en el canvas, construir | Desarrollo + Dueño | ✅ 2026-10-14 (falta que el dueño lo revise en la app) | §3 |
| 7b | **Lugar del ticket**: localidad o activo en el ticket (al crearlo y en su panel) y capa «Tickets abiertos» (azul) en el Mapa. Decisiones del dueño 2026-10-14: localidad *o* activo; capa y color propios | Desarrollo + Dueño | ✅ 2026-10-14 (diseño <https://claude.ai/artifact/8PNCNuy7gYFW6NZjBVzFd3>; falta que el dueño lo revise en la app) | §3 |
| 8 | Avisos por correo de la Ticketera (`15`), en la sección nueva Administración → Ticketera (también SLA y firma) | Desarrollo | ✅ 2026-10-13 | `15` §11 |
| 9 | Áreas TI, Infra y CSM con niveles N1/N2/N3 y perfiles (cada uno ve solo lo suyo); jefaturas; guardias por área | Desarrollo | ✅ 2026-10-20 (9.1 a 9.7; falta revisarlas en la app) | `16` §3 |
| 9a | Base: áreas, niveles y perfiles en la base; `module_scope` y los interruptores SOC/NOC migrados (000033) | Desarrollo | ✅ 2026-10-13 | `16` §3.4 |
| 9b | Administración → Áreas y niveles, y el editor de grupos (área + nivel + perfil) | Desarrollo + Dueño | ✅ 2026-10-13 | `16` §3.1–3.3 |
| 9b+ | **Usuarios por área y nivel**: en el panel de la persona se elige el nivel en cada área, «Jefe» y permisos extra; los grupos se arman solos (pedido del dueño: «me complico») | Desarrollo + Dueño | ✅ 2026-10-13 | `16` §3.3 |
| 9c | Perfiles: cada uno ve solo su menú (solo Operativo abre Bitácora, Turnos, Escalamiento y Reportes; Resolutor y Gestión ven Tickets y Directorio hasta que existan sus pantallas) | Desarrollo | ✅ 2026-10-13 | `16` §3.2 |
| 9d | Jefatura de área: **Mi equipo** (la gente del área, cómo está hoy, su carga; alta, grupo y baja) | Desarrollo + Dueño | ✅ 2026-10-13 | `16` §3.5 |
| 9e | Guardias y escalamiento por área; la jefatura también los administra para su área (decisión del dueño, 2026-10-13) | Desarrollo + Dueño | ✅ 2026-10-14 | `16` §3.6 |
| 9.1 | Tickets con colas por área (campo «Área» propio del ticket, decisión del dueño 2026-10-14) | Desarrollo + Dueño | ✅ 2026-10-14 (diseño <https://claude.ai/artifact/B7DsEWQL8dyjSFxM2zMXYL>; falta que el dueño lo revise en la app) | `16` §4.1 |
| 9.2 | Inventario de equipos con historial | Desarrollo + Dueño | ✅ 2026-10-14 (diseño <https://claude.ai/artifact/Nk3d4WACHmep3NTs3GsoT1>; falta que el dueño lo revise en la app) | `16` §4.2 |
| 9.3 | **Agenda: tareas y tareas recurrentes** (informes, trabajos de Infra, acciones del CSM), días hábiles y feriados, "Mis pendientes", calendario | Desarrollo + Dueño | ✅ 2026-10-14 (diseño <https://claude.ai/artifact/HJ8yooBtysFYvgKnseybtg>; falta que el dueño lo revise en la app) | `16` §4.3 |
| 9.4 | **Gestión CSM**: asignar tareas a otras áreas, metas con hitos, indicadores (a tiempo, SLA, atrasos), vista por cliente | Desarrollo + Dueño | ✅ 2026-10-20 (diseño <https://claude.ai/artifact/MkPD5Eipnsgiy95BPQudob>, aprobado por la CSM y el dueño con las propuestas de §4.4.10; migración 000051). Construido: salud automática con el motivo, «Mis cuentas», renovación con cuenta regresiva, exportar resumen (PDF o correo), metas por cliente, área o persona con hitos enlazados a tickets o tareas, certificación con evidencia y confirmación de la jefatura para el bono, acción de seguimiento desde el ticket, indicadores con gráfico, plantillas y el «avisar al cliente» de una ventana. Falta que el dueño y la CSM lo revisen en la app. Los avisos de vencimiento de una meta y las metas cumplidas en el Resumen mensual llegaron el 2026-10-21 (migración 000055) | `16` §4.4 |
| 9.5 | Notificaciones (resumen diario, aviso con acuse de lectura; también los avisos de cada tarea de la Agenda y el aviso a la jefatura cuando una ausencia devuelve una tarea al nivel), ventanas de mantenimiento ampliadas, comunicaciones | Desarrollo + Dueño | ✅ 2026-10-15 (diseño <https://claude.ai/artifact/RixWCzxmLPGtVLhhwPf5m9>; falta que el dueño lo revise en la app). «Avisar al cliente» de una ventana llegó con la 9.4 (2026-10-20); las notas internas del CSM (§4.7.1) quedaron construidas el 2026-10-21 (migración 000056) | `16` §4.5–4.7 |
| 9.6 | Importar desde GLPI (opcional): computadores y equipos de red, manual con revisión + automática | Desarrollo + Dueño | ✅ 2026-10-15 (diseño <https://claude.ai/artifact/TaFUJCrkk8dwJPb4MdikYv>; falta que el dueño lo pruebe contra su GLPI real) | `16` §5.1 |
| 9.7 | Segunda etapa: flujos entre áreas, calendario en Outlook (ICS), resumen mensual para jefatura, ventanas recurrentes | Desarrollo + Dueño | ✅ 2026-10-16 (diseño <https://claude.ai/artifact/A4HDez7tRzh83M4E13sHFT>; falta que el dueño lo revise en la app) | `16` §6.1 |
| 10a | **RACI por cliente**: estaba en el backlog, pero el legacy lo usa (12 actividades en producción, 8 con notas operativas) y la 2.0 no lo mostraba en ninguna pantalla. El dueño lo movió a «falta para el corte» (2026-10-20) | Desarrollo + Dueño | ✅ 2026-10-20 (falta que el dueño lo revise en la app) | §1 |
| 10b | **Logs a SIEM/SOAR y API externa**: mandar eventos a un SIEM (syslog o HTTP, como `LogForwardingConfig` del legacy) y llaves de API para que n8n o un SIEM creen registros (`/api/v1`) | Desarrollo + Dueño | ✅ 2026-10-21 (diseño <https://claude.ai/artifact/Qra3CSJqouUWn4KkftWpkh>, aprobado con las propuestas de `19` §7; migración 000052). Falta que el dueño lo pruebe contra su SIEM | `19` |
| 10d | **GLPI en ambos sentidos (tickets)**: crear y actualizar tickets en GLPI desde la app y traer sus seguimientos. Responde la pregunta 7 de la Gestión CSM (`16` §4.4.10) | Desarrollo + Dueño | ✅ **10d.1 (2026-10-20)** y **10d.2 (2026-10-21)** construidas: los tickets de GLPI llegan a la Ticketera; desde la app se comentan (privado por defecto) y se crea en GLPI desde un ticket o una entrada, con los seguimientos que van y vuelven (diseños <https://claude.ai/artifact/6Dt6kJj7pWf3QPE5ZuxaVi> y <https://claude.ai/artifact/Pju4VRF871FM2jcSqSocG3>; migraciones 000050 y 000054). Falta que el dueño las pruebe con su GLPI de pruebas | `18` |
| 10e | **Pedidos especiales**: concepto nuevo, no existe en el legacy | Dueño | ❌ descartado por el dueño (2026-10-23): le ve poco valor y ya lo cubren la Solicitud de la Ticketera y las acciones de Gestión (los cambios de aviso o escalamiento se hacen en el RACI/escalamiento del cliente y quedan en Auditoría) | `08` §6 |
| 10f | **Reportes avanzados**: estadísticas, boletines avanzados, puntaje de calidad por analista, PDF real | Dueño + Desarrollo | ⏳ primero el **puntaje de calidad por analista** (2026-10-21). Decisiones del dueño (2026-10-22): pestaña **Calidad** en Mi equipo; la ven la jefatura (sus áreas), admin y auditor; las 7 reglas del legacy con sus puntos y límites, sin contar checklist/API/complementos, por turno y no por día calendario, y desde 10 entradas. Mejoras elegidas: turno real por checklist, copia casi igual y reglas más justas. ✅ **Calidad construida el 2026-10-22** y revisada por el dueño en la app (2026-10-23). ✅ **Mapa de calor de actividad construido el 2026-10-28** (decisión del dueño: pestaña **Actividad** en Mi equipo, con los mismos permisos que Calidad; cuenta el trabajo operativo de la Auditoría con filtro por tipo y persona; falta que el dueño lo revise); quedan estadísticas, boletines avanzados y PDF real | `08` §7 |
| 10g | **Carga CSV masiva**: ya existía para directorio, guardias, inventario y territorio. El dueño eligió sumar usuarios, organizaciones con sus servicios, ventanas de mantenimiento y entradas históricas de la Bitácora (2026-10-22) | Desarrollo + Dueño | ✅ 2026-10-22: mismo flujo que el Inventario (plantilla, revisión fila por fila, carga; el archivo no se guarda). Usuarios por usuario, con contraseña temporal que se muestra una vez y áreas «SOC=N1; NOC»; organizaciones por código, con servicios que se agregan o renombran (solo con SOC); ventanas sueltas, sin repetir ni cargar las que ya terminaron; entradas con su fecha y autor, solo se agregan y no se repiten. Rutas en `docs/api.md`. Falta que el dueño lo pruebe | `08` |
| 10h | **Enlaces públicos avanzados**: más vistas públicas de solo lectura (ya existen teletrabajo en TV y el ticket). El dueño eligió cuatro (2026-10-22): guardias en TV, tablero de la Ticketera en TV, estado para un cliente y Mapa NOC en TV, administradas en una pantalla nueva «Enlaces públicos» | Dueño + Desarrollo | ✅ 2026-10-22: diseño aprobado (<https://claude.ai/artifact/5DbgXPNMtdtocb1bhgBEoi>) con las propuestas (la URL se ve una vez; al cliente sin títulos internos; la Ticketera en TV con asunto y cliente; el teletrabajo pasa a la pantalla nueva). Migración 000059. Falta que el dueño lo pruebe | `02` §1 |
| 10i | **Complementos que agregan funciones a la app** (rehecha el 2026-10-23 a pedido del dueño): como los plugins de GLPI, un complemento suma páginas en los módulos (por ejemplo, un informe en Reportes), pestañas en las fichas, acciones, la barra superior, su propia configuración, ganchos a eventos y tareas programadas, sin tocar el núcleo. Los datos se leen con la API de integraciones (10b). Se descartó la idea anterior (build con `Dockerfile` gestionado por la app, schema `ext_<slug>`, Runtime API v2) | Dueño + Desarrollo | 🔶 decidido el 2026-10-26 (`11` §12.7: todo §12.2, ranuras sensibles solo «de la casa», prueba con un informe en Reportes; el orquestador queda fuera). Diseño <https://claude.ai/artifact/FwDwV5LL1txKrM6UZBQUEj>, aprobado por el dueño el 2026-10-26). ✅ Construida el 2026-10-26 (migración 000063, `11` §13; guía en `docs/complementos.md` con el informe «Incidentes por cliente» de ejemplo). Falta que el dueño la pruebe en la app | `11` §12 |
| 10j | **Seguimiento de entradas de la Bitácora** (idea del dueño, 2026-10-21): hoy el seguimiento vive solo dentro del detalle de la entrada y, días después, no hay cómo encontrarla. Propuesta: (1) en la lista, ícono con cuántos seguimientos tiene y cuándo fue el último; (2) con el primer seguimiento la entrada queda **En seguimiento** hasta que alguien aprieta «Cerrar seguimiento» (nota opcional); (3) filtro «En seguimiento» junto a «Mías», con lo de actividad más reciente arriba; (4) que el buscador también encuentre el texto de los seguimientos; (5) opcional: «Seguir» una entrada, filtro «Las que sigo» y aviso en la campana con cada seguimiento nuevo. El legacy no lo tenía | Desarrollo + Dueño | ✅ 2026-10-21: puntos 1 a 4, construidos directo en la Bitácora por decisión del dueño (sin «Seguir»); migración 000053. Falta que el dueño lo revise en la app | — |
| 10k | **Entrar con la cuenta del dominio (LDAP / Active Directory)** (pedido del dueño, 2026-10-26): el directorio solo valida la contraseña; rol, áreas, nivel y grupos se manejan solo en la Bitácora y LDAP nunca los toca, así lo hecho a mano no se pisa. El legacy no tenía LDAP (su SSO de Microsoft/Google nunca se probó; lecciones en `20` §5) | Desarrollo + Dueño | ✅ 2026-10-26 construido (AD local; cuenta nueva sin áreas con aviso; las cuentas creadas antes se reconocen solas y vale la contraseña del dominio; «Solo local» para el admin de emergencia); falta probarlo contra el AD real | `20` |

## Revisión de QA, cerrados al 2026-12-15

Corregidos y probados. S = seguridad, E = errores y operación, Q = calidad, U = interfaz.

| # | Sev. | Qué quedó |
| --- | --- | --- |
| S-02 | Alta | El compose exige los secretos en `.env` y la app no arranca con los de ejemplo fuera de local |
| S-03 | Alta | Los tickets enlazados desde una entrada respetan el área de quien los toca |
| S-04 | Alta | Auditor e invitado son de solo lectura en el servidor; Reportes, escalamiento y copias piden rol o perfil |
| S-05 | Alta | Los nombres del mapa se muestran como texto, nunca como HTML |
| S-06 | Alta | Cabeceras de seguridad con CSP activa |
| S-07 | Alta | La verificación en dos pasos comparte el contador y el bloqueo de la contraseña |
| S-08 | Alta | Cambiar o recuperar la contraseña cierra las demás sesiones (migración `000065`) |
| S-10 | Alta | La frase de los respaldos usa Argon2id con sal y pide 12 caracteres; las copias anteriores se siguen abriendo |
| S-11 | Alta | Go 1.27.5 |
| S-12 | Media | `klauspost/compress` 1.20.2 |
| S-13 | Media | `dompurify` 3.5 o superior |
| S-16 | Media | HTTPS de producción listo: `docker-compose.produccion.yml` y `Caddyfile.produccion` |
| S-17 | Media | Todos los CSV neutralizan fórmulas |
| S-18 | Media | Si no se puede comprobar la sesión, se responde 503 en vez de dejar pasar |
| S-19 | Media | Las llamadas a GLPI y a los complementos no siguen redirecciones |
| S-20 | Media | Tope de tamaño al abrir imágenes y respaldos |
| S-22 | Media | «Exigir TLS» corta el envío si el servidor de correo no ofrece STARTTLS |
| S-24 | Baja | Un código MFA sirve una sola vez (migración `000066`) |
| S-25 | Baja | GLPI, el reenvío y los complementos no conectan a la propia máquina ni a metadatos de nube |
| S-26 | Baja | El historial de respaldos tiene tope por página |
| S-28 | Baja | La IP que informa un proxy solo se acepta desde la red privada |
| S-23 | Media | El aviso de privacidad dice qué datos de contacto van cifrados y cuáles no |
| S-29 | Baja | Al cerrar sesión se borran los borradores de reportes del navegador |
| S-27 | Baja | Imágenes de Docker y acciones del CI fijadas por huella; Dependabot las actualiza |
| E-01 | Alta | Solo los ingresos fallidos cuentan para el límite por IP |
| E-02 | Alta | Las copias van en el volumen `bitacora-backups` |
| E-03 | Alta | Respaldos e importaciones tienen 30 minutos de plazo |
| E-04 | Alta | Los eventos en vivo no se cortan y tienen latido |
| E-07 | Alta | El filtro por fecha de la Bitácora usa la zona de la instalación |
| E-08 | Media | Restaurar sin la frase la pide |
| E-09 | Media | La Auditoría guarda lo que decía una entrada antes de editarla, completo |
| E-10 | Media | La API permite vaciar servicio, equipo y etiquetas de una entrada |
| E-11 | Media | El alta de usuarios valida rol y correo y distingue el duplicado real |
| E-12 | Media | Un ámbito inválido en una entrada responde 400 |
| E-13 | Media | La marca de «enviado» de correos y GLPI se reintenta |
| E-14 | Media | Todo envío de correo tiene plazo |
| E-15 | Media | Limpieza diaria de sesiones cerradas, límites de ingreso e imágenes sin entrada |
| E-17 | Media | Compresión, y caché larga para los archivos con hash |
| E-18 | Baja | Una ruta de API inexistente responde 404 |
| E-20 | Baja | La purga queda en la Auditoría con quién la pidió |
| E-21 | Baja | Los CSV de Respaldos salen en la hora de la instalación |
| E-23 | Baja | El correo admite el puerto 465 (TLS directo) |
| E-24 | Baja | Los cambios masivos de entradas y etiquetas guardan en la Auditoría lo que había antes |
| E-26 | Baja | Cupo diario de 200 imágenes por persona |
| E-27 | Alta | Si el correo falla, el reporte de turno se reintenta durante una hora |
| E-28 | Alta | Los envíos de correo no cortan la solicitud; avisos y alerta de checklist salen en segundo plano |
| E-29 | Alta | El delta actualiza lo que ya existe, no mezcla tickets con el mismo número y dice qué saltó |
| E-30 | Alta | Una dirección rechazada no deja a los demás sin correo |
| E-31 | Alta | La dotación usa la hora de Chile |
| E-32 | Alta | Los errores del SIEM y de GLPI siempre quedan guardados |
| E-33 | Media | Un turno se cierra una sola vez y un checklist no se repite, aunque lleguen dos solicitudes juntas |
| E-34 | Media | Dos personas pueden cambiar el mismo ticket sin pisarse |
| E-35 | Media | Cada tarea que manda correos o avisos corre en un solo servidor a la vez |
| E-36 | Media | Un correo de dotación que falla queda en la Auditoría |
| E-37 | Baja | Subir imágenes y complementos tiene 30 minutos de plazo |
| E-38 | Media | El delta lleva las imágenes y los resolutores de los tickets |
| E-06 | Alta | Los respaldos se crean, suben y restauran por partes: la memoria ya no depende del tamaño de la base |
| E-39 | Baja | Un comentario que entra mientras sale el correo que los junta también le llega al cliente |
| E-40 | Alta | Muchas solicitudes a la vez ya no agotan las conexiones a la base ni traban el servidor |
| Q-01 | Alta | El CI corre las pruebas de integración con PostgreSQL y Mailpit |
| Q-02 | Alta | Pruebas de ingreso y de cada ruta con cada rol, contra el servidor completo |
| Q-16 | Alta | Prueba de respaldar, restaurar y purgar contra una base real |
| Q-09 | Baja | El delta guarda con el mismo código que las demás copias |
| Q-10 | Baja | Se borraron 13 consultas sin uso |
| Q-17 | Baja | Un solo script `sync-frontend`, en `scripts/` |
| Q-03 | Media | El CI busca dependencias vulnerables y secretos, y Dependabot propone actualizaciones |
| Q-11 | Baja | Los errores al guardar ya no se ignoran: se avisan o quedan en el log |
| Q-18 | Baja | Animaciones del login sin `animejs` |
| Q-05 | Media | Tres recorridos de punta a punta en el CI: ingresar, crear una entrada y cerrar el turno |
| U-07 | Media | Letra mínima de 12 px para información y 11 px para etiquetas, vigilada por el lint |
| U-14 | Baja | Foco visible con Tab en los tres temas |
| S-09 | Alta | Asistente inicial: candado, y código para reinstalar tras una purga |
| S-14 | Media | Pausa que crece por persona y red, en vez de bloquear la cuenta |
| S-21 | Media | Imágenes con caché privada. Sin control por área: las entradas no tienen área (dueño, 2026-12-16) |
| S-30 | Baja | Contraseña mínima de 6, configurable de 4 a 64 (dueño, 2026-12-16) |
| E-16 | Media | Plazos: Auditoría 1 año; entradas y tickets sin límite o desde 3 años |
| Q-13 | Baja | Geist en vez de Gotham |
| Q-19 | Baja | `docs/cumple.jpg` se queda: es el original de la imagen por defecto del correo de cumpleaños, que el administrador puede cambiar |
| — | — | Borrar los datos personales de una cuenta desactivada |
| E-19 | Baja | Consultas de más de 1 s en el log de la base y corte a los 60 s |
| Q-04 | Media | ESLint con reglas de accesibilidad en el CI |
| Q-06 | Media | Rutas y tareas separadas por tema en `cmd/server/` |
| Q-08 | Media | Moderno y Surrealismo comparten un solo formulario de login |
| — | — | Registro de quién aceptó el aviso de privacidad, qué versión y cuándo |
| — | — | `SECURITY.md`: cómo avisar de una falla |
| Q-14 | Baja | pnpm 12.4.2 en el equipo de desarrollo |
| U-01 | Alta | Contraste AA en el tema oscuro |
| U-02 | Media | Contraste AA en el tema claro |
| U-03 | Media | Copiar el ticket y los controles del login funcionan con teclado |
| U-04 | Media | Las filas se abren con Enter o Espacio y se anuncian como acción |
| U-05 | Media | Las dos ventanas hechas a mano retienen el foco |
| U-06 | Media | El buscador de Inventario muestra el foco |
| U-08 | Media | Cada pestaña del navegador dice su sección |
| U-09 | Baja | Enlace «Saltar al contenido» |
| U-11 | Baja | Textos del servidor en tú |
| U-12 | Baja | Los fondos del login pesan 132 KB en vez de 1,8 MB |
| U-13 | Media | El auditor y el invitado ya no ven botones de crear, comentar ni cerrar |
| U-15 | Baja | El texto alternativo del QR de verificación está en español |

## Auditoría del 2026-12-17 y lotes del 2026-12-20 y 2026-12-21

| ID | Sev. | Qué quedó |
| --- | --- | --- |
| S-34 | Alta | Forzar el cambio de contraseña a todos cierra las sesiones |
| S-35 | Alta | La página de teletrabajo solo acepta el token de su propio enlace |
| S-36 | Alta | Escalamiento «Avisar» y «Registrar intento» revisan el área como «Resolver» |
| S-37 | Alta | Editar un cliente en Gestión revisa que la CSM lo vea |
| S-38 | Media | Poner ticket padre revisa también el padre |
| S-39 | Media | El bloqueo del MFA suma el intento antes de validar |
| S-40 | Alta | LDAP ya no vincula por correo a una cuenta local sin vincular |
| S-41 | Media | Límite por IP a los intentos con llave o token inválido (429 sin escribir filas) |
| S-42 | Media | La clave de firma y el secreto de reinicio exigen 32 caracteres; la ruta tiene limitador |
| S-43 | Baja | Desactivar MFA y cambiar contraseña usan la pausa del login |
| S-44 | Baja | «Olvidé mi contraseña» no emite otro enlace dentro de 60 s |
| S-45 | Baja | El transporte de red ignora el proxy del entorno |
| S-46 | Baja | Las notas CSM y el ticket ligado de una entrada respetan el alcance |
| S-15 | Media | Aceptado por el dueño (2026-12-21): los complementos comparten origen; queda dicho en `docs/complementos.md` §5 |
| E-41 | Alta | El borrado por antigüedad ya no se traba con entradas ligadas a un escalamiento |
| E-42 | Media | Agenda, Inventario, Gestión y Mapa cierran sus eventos en vivo al salir |
| E-43 | Media | Las fechas del informe de turno, la semana y los cumpleaños usan la hora local |
| E-44 | Media | Un navegador lento se desconecta y reconecta con Last-Event-ID en vez de perder eventos |
| E-45 | Media | Recordatorios de hora fija con 15 min de tolerancia |
| E-46 | Media | Cumpleaños: el día se marca enviado solo si salió algún correo |
| E-47 | Media | Los CSV del Directorio, eventos e inventario aceptan `;` |
| E-48 | Media | No es falla: el puente de la vista completa del complemento es el del legacy a propósito |
| E-49 | Baja | Se borran a los 90 días las corridas de GLPI y los recordatorios de turno ya enviados |
| E-50 | Baja | Sin avisos de ventanas ya pasadas |
| E-51 | Baja | Inventario «Decidir»: desactivar el equipo y resolver el pedido van en una transacción |
| Q-20 | Media | Pruebas de la carga CSV de guardias |
| Q-21 | Baja | Código muerto borrado |

## Prueba de carga (2026-12-21)

Stack local en Docker con 200.001 entradas de prueba, hasta 100 usuarios a la vez y 188 conexiones en vivo (SSE). La app no pasó de 45 MiB y no perdió memoria. Hallazgo corregido: la búsqueda de texto de la Bitácora recorría todas las entradas (2,5 s por consulta, p50 de 9,2 s con 30 usuarios) porque un `OR EXISTS` sobre los comentarios impedía usar el índice. Ahora usa los dos índices de texto: 4 ms por consulta y p50 de 113 ms con 30 usuarios; el sistema pasó de 19 a 73 pedidos por segundo. Con la base de pruebas y un servidor de correo de pruebas corrieron también todas las pruebas de integración (`-tags=integration`) y pasan.

## Permisos por id, accesibilidad y versiones (2026-12-21)

| Qué | Resultado |
| --- | --- |
| Permisos por registro | Revisados agenda, guardias, reportes, mapa, avisos, Gestión, GLPI, LDAP y la ficha pública. Dos brechas en Gestión, corregidas con prueba: las acciones de un ticket de otra área (`TicketActions`) y aplicar una plantilla a un cliente que la CSM no ve (`ApplyPlaybook`) |
| Recorrido con Chrome | 13 pantallas, 3 temas, escritorio y celular: sin desbordes ni errores de consola |
| Accesibilidad | La Bitácora tiene `h1`; Avisos tiene título de pestaña; Administración tiene un solo `<main>`; «Asunto» y «Mensaje» de Reportes tienen nombre accesible |
| E-46 | Los cumpleaños usan la zona horaria de la instalación (la de la Agenda) en vez de una fija a Chile |
| Login | La pantalla de entrada tiene región principal (`role=main`); solo un `h1` es visible |
| Q-15 | `jsdom` 30 y `vitest` 5 aplicados (con 4 líneas de ajuste en 2 pruebas). `typescript` 7 sigue fuera: `@angular/build` pide `>=6.0 <6.1` y con 7 fallan el build y eslint |

## Descartado

| # | Qué | Decisión |
| --- | --- | --- |
| 11 / 22 | **Orquestador**: una barra para saltar entre los sistemas propios sin volver a iniciar sesión | ❌ No va (dueño, 2026-12-15). La ranura de barra superior de los complementos (10i) se queda: sirve para cualquier complemento |

## Diseño solo de escritorio y archivos grandes (2026-12-22)

| Id | Qué se hizo |
|---|---|
| U-10 | La app se usa en computador: se quitaron los 62 cortes de pantalla para celular y tablet (≤ 1000 px) en 52 archivos. Quedan 23 cortes, todos a 1100 px, para laptops chicas y zoom del navegador. Recorrido en Chrome a 1366 y 1100 px, 3 temas: sin desbordes, sin errores nuevos. |
| Q-12 | Los CSS grandes viven en chunks que se cargan al entrar a cada pantalla (no pesan en la carga inicial). Avisos de `angular.json`: componente 6 → 14 kB (el mayor es el login con 6 skins, 12,2 kB) e inicial 500 → 520 kB (hoy 503 kB). Siguen avisando si crecen. |
| Q-07 | Siete archivos de más de 1.000 líneas partidos por tema, sin cambiar lógica: `agenda`, `inventory`, `escalation`, `directory`, `management_goals`, `complements`, `glpi` (cada uno ≤ 600 líneas). Se verificó por nombre que no se perdió ninguna declaración; `build`, `vet`, `test` y las pruebas de integración del módulo pasan. |
| Q-22 | Páginas profundas de la Bitácora: el tiempo no se iba en saltar filas sino en calcular el conteo y el último seguimiento de **todas** las filas saltadas. Ahora se calculan solo para la página mostrada: la página 2000 (de 200 mil entradas) baja de ~360 ms a ~25 ms, con la misma salida y sin cambiar la interfaz ni los números de página (no hizo falta paginar por cursor). |
| F | Pruebas de permisos por registro en Agenda, Inventario, Guardias, Avisos y Escalamiento (`permisos_por_area_integration_test.go`): una persona de otra área recibe 404/403 y la base no cambia. Sin brechas nuevas. El Directorio no restringe por área a propósito (solo borrar exige permiso). Sin probar: Agenda Skip/Release/Handover, éxito de Inventario Delete y de Guardias CreateSlot/AddMember, Escalamiento Resolve. |

## Dependencias al día (2026-12-22)

| Id | Qué se hizo |
|---|---|
| Deps | **Frontend:** todo a la última versión estable (Angular 22.3, marked 18.4, jsdom 31, stylelint 18, prettier 3.10…): de 6 vulnerabilidades (1 crítica, 1 alta) a **0** (`pnpm audit`). Se quitó el override de `vite` porque `@angular/build` 22.3 ya trae la parcheada. TypeScript se queda en 6.0.3: Angular 22.3 exige `<6.1` y con la 7 no compila. **Backend:** pgx 5.13, jwt 5.4, x/crypto 0.62, x/image, x/text, compress y el resto; `govulncheck`: 0 vulnerabilidades antes y después; sin módulos deprecados. **Imágenes:** Node 24 → **26 LTS** (ya no trae `corepack`: el Dockerfile instala `pnpm@12.4.2`), Distroless Debian 12 → **13**, Postgres 18.7 y Go 1.27.5 con digests nuevos. **CI:** Node 26; las acciones ya estaban en su última versión. Avisos de tamaño de `angular.json`: inicial 520 → 550 kB (Angular 22.3 sumó ~27 kB). Pruebas: build, lint, 481 del frontend, todo `go test` y las de integración pasan. |

## Tareas automáticas y movimiento (2026-12-22)

| Id | Qué se hizo |
|---|---|
| E-05 | Administración → Sistema → **Tareas automáticas**: las 26 tareas que la app hace sola, con nombre legible, cada cuánto corren, cuándo corrieron por última vez, resultado (Bien / Falló / Aún no corre), cuánto duraron y el error; las que fallan van primero y se refresca cada 30 s. Una tarea que empieza a fallar avisa en la campana a los admins (un aviso por error nuevo, no uno por corrida). El estado vive en memoria: tras reiniciar la app se rellena en unos minutos (no hay tabla nueva). `GET /api/config/tasks` (solo admin). **Diseñada con el kit de Administración, sin ver el canvas: comparar con el artboard.** Sin probar de punta a punta el aviso real (solo prueba unitaria del registro). |
| UX | **Fundido cruzado** entre pantallas (`withViewTransitions`, 140 ms, desactivado con «reducir movimiento») y **desenfoque** leve del fondo de los diálogos. *Elemento compartido* (una fila que se abre como su detalle) y *magnificación* (agrandar al pasar el cursor) quedan sin hacer: tocan cada pantalla y piden diseño aprobado primero. |
| Nombres | Contenedores, servicios y red renombrados: `bitacora-db` → `bitacora-ops-db`, `bitacora-app` → `bitacora-ops-app`, Caddy (`bitacora-caddy`) → `bitacora-ops-proxy`, red → `bitacora-ops-net`. Actualizados los dos compose, los dos Caddyfile, `scripts/etl-reset.sh`, README y docs. **No** cambian el nombre del proyecto (`bitacora-rewrite`) ni los volúmenes (`bitacora-rewrite_bitacora-db-data`, etc.): de ellos depende la base existente. El binario y los mensajes de log siguen llamándose `bitacora-app`. En un servidor ya instalado, `docker compose down --remove-orphans` y luego `up -d` (los datos quedan en los volúmenes); ajustar cualquier comando propio que use los nombres viejos. |
| Mapa | Los mosaicos de OpenStreetMap llegaban bloqueados (403, «App is not following the tile usage policy»): la app manda `Referrer-Policy: same-origin`, que quita el `Referer` a todo lo externo, y OSM lo exige. Ahora solo los mosaicos de OSM mandan el origen (`strict-origin-when-cross-origin`, sin ruta ni parámetros); el resto de la app sigue con `same-origin`, y un servidor de mosaicos propio (modo «custom») no recibe nada. Verificado en Chrome. |

## Respaldo del legacy revisado (2026-12-22)

| Id | Qué se hizo |
|---|---|
| ETL | Revisado un respaldo real del legacy (636 MB; 938 MB de `data.json`): **908 MB eran un solo campo**, el HTML de 816 informes enviados (97 % imágenes incrustadas; una se repetía 799 veces); todo lo demás suma ~30 MB. Nueva opción `-report-history skip\|slim\|keep` (por defecto `skip`: no se migra el historial de informes). Nuevo paso **«autores que ya no existen»**: las 201 entradas y 119 checklists de un usuario borrado en el legacy ya no se descartan; quedan a nombre de un usuario desactivado. Nuevo `scripts/migrar-legacy.sh` (ensayo y `--generar`). Resultado con ese respaldo: 1.145 de 1.145 entradas y 452 de 452 checklists cargados, **respaldo 2.0 de 4 MB**. `BAK/` queda fuera de git. **No probado:** restaurar ese `.enc` en una 2.0 (reemplaza todo lo de la instalación). |
| Correo | **Interruptor general del correo** en Administración → Correo (migración 000071): apagado, no sale ningún correo aunque haya servidor guardado; la migración desde el legacy lo deja apagado. |
| Informe gerencial (1.ª entrega) | `POST /api/team/report`: PDF con portada, índice, resumen, cifras contra el período anterior, mes a mes, equipo, logros/riesgos/próximos pasos (los escribe quien lo genera), alcance y glosario. Para jefaturas de área o departamento. Usa `go-pdf/fpdf` (Go puro). **Falta:** pantalla en el front, N2/N3 en áreas operativas, hechos destacados y clientes, historial de informes. |
| Marca | **Logo para fondos oscuros** (migración 000072): se sube en Administración → Marca y la app lo usa con el tema Oscuro. El logo principal sale en la portada del informe de gestión (PNG, JPEG o GIF; SVG y WebP no). |
| Directorio | **Acciones masivas**: casillas por fila y «seleccionar todos» (de la página); barra para mover de organización, cambiar el ámbito o eliminar varios contactos a la vez. Los sincronizados desde Usuarios se saltan. Contactos de la cuenta visibles en Gestión → Clientes. |
| LDAP | **Pantalla como Kudawiki** (2026-12-22): Conexión en bloques con explicación, interruptor del ingreso en la misma pantalla, ojo para la contraseña de servicio (auditado), prueba paso a paso por servidor con certificado y sugerencia del Root DSE, «Guardar igual», y «Probar un usuario» con DN, identidad, atributos y grupos. Se configura aunque el ingreso esté apagado. |
| LDAP | **Rol Super admin** (migración 000074): admin con la marca; entra con la contraseña local o la del dominio y es el único que ve y configura el LDAP (la cuenta de arranque cuenta como tal; sin ninguno, cualquier admin). El botón «Las dos» se retiró de la ficha. |
| LDAP | **Contraseña olvidada de una cuenta del dominio** (migración 000075): LDAP → Otros guarda la página de contraseñas de la organización (solo https). En «¿Olvidaste tu contraseña?» el login la enlaza, y si una cuenta del dominio pide recuperar, no recibe enlace local: le llega un correo hacia esa página. |
| Patrocinio | **Botón de patrocinio como en Kudawiki** (migración 000076): tarjeta animada en el login (esquina, igual en todos los temas) y botón en la barra lateral, que crece con cada token equivocado. El super admin ve la identidad de la instalación en el panel; se desbloquea solo por consola con el token firmado del autor (`/bitacora-app sponsor unlock`). La app nunca se limita. |
| LDAP | **Origen «Las dos»** (migración 000073): un administrador entra con la contraseña de la Bitácora o con la del dominio. «Solo local» se renombró «Contraseña de la Bitácora». Los administradores migrados del sistema anterior quedan con contraseña de la Bitácora. |
