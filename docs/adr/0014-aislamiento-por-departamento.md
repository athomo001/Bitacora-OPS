---
status: accepted
---

# Los departamentos no comparten información

Hasta diciembre de 2026 las áreas solo decidían qué pantallas veía cada persona: un analista de TI podía leer la Bitácora o el escalamiento de SOC, quien no tenía áreas veía todos los tickets y el inventario, y cualquier administrador administraba a todos. Con varios departamentos en la misma instalación (por ejemplo, CDC con SOC y NOC, y TI), eso mezcla información de unidades distintas. **Decisión del dueño (2026-12-23): «los departamentos no comparten información entre sí, a excepción de la Ticketera y lo del CSM».**

**Qué se comparte.** La Ticketera (también los tickets de GLPI), la Gestión CSM según el alcance de cada CSM, las guardias (todos ven quién está de guardia), el directorio, el catálogo de clientes y las ventanas de mantenimiento. El inventario lo ven todos, pero solo lo modifica el departamento dueño, y cada equipo muestra su dueño («Servidor X (I+D)»).

**Qué se separa.** La Bitácora (solo el perfil Operativo de SOC y NOC), el escalamiento (políticas, incidentes, pools y RACI), los turnos con sus checklists y cierres, la Dotación, el historial de reportes y el pizarrón. Un cliente atendido por dos departamentos tiene un servicio y un escalamiento en cada uno, y cada analista ve solo el suyo.

**Personas.** El administrador ve y administra todo; el auditor ve todo sin editar; quien no tiene áreas no ve nada (salvo sus propios tickets); una CSM ve lo de su alcance explícito («todo», o departamentos y áreas). El **admin de departamento** es un analista que administra la gente y los grupos de su departamento, sin poder dar permisos compartidos (directorio, Ticketera, avisos, CSM) ni tocar roles. Los administradores que ya existían siguen viendo todo.

**Cómo se aplica.** En el servidor y en cada ruta, con un solo cálculo de visibilidad (áreas propias más las de sus departamentos) y un área dueña en cada dato separado; el menú solo esconde. Un área sin departamento es su propio departamento. Lo que no se ve responde `404`. Detalle técnico: [arquitectura](../arquitectura.md#aislamiento-por-departamento).

**Por qué no un filtro solo en el frontend, ni instalaciones separadas.** Esconder en el menú no protege nada: la API seguiría entregando todo. Una instalación por departamento duplica la Ticketera, el directorio y los clientes, que son justamente lo que tiene que ser común.

**Consecuencias.** Se hizo en seis fases (migraciones `000080` a `000083`), cada una con pruebas de integración por perfil. Al actualizar cambia lo que ve cada persona: hay que armar los departamentos, ubicar en un área a quien no tenga y revisar el alcance de las CSM ([operación](../operacion.md#3-actualizar-a-una-versión-nueva)). Lo existente quedó en SOC. Siguen globales, configurados por el administrador, los correos programados de Dotación y los recordatorios de turno; las entradas que crea un checklist van a la Bitácora como «General».
