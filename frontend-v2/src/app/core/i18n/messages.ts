import type { SetupKey } from './packs/setup';
import type { AdminKey } from './packs/admin';
import type { ComplementsKey } from './packs/complements';
import type { DirectoryKey } from './packs/directory';
import type { EntriesKey } from './packs/entries';
import type { EscalationKey } from './packs/escalation';
import type { ReportsKey } from './packs/reports';
import type { ShiftsKey } from './packs/shifts';
import type { TerritoryKey } from './packs/territory';
import type { TicketsKey } from './packs/tickets';
import type { TeamKey } from './packs/team';
import type { MapKey } from './packs/map';
import type { InventoryKey } from './packs/inventory';
import type { AgendaKey } from './packs/agenda';
import type { NotificationsKey } from './packs/notifications';
import type { GlpiKey } from './packs/glpi';
import type { ManagementKey } from './packs/management';
import type { RaciKey } from './packs/raci';
import type { IntegrationsKey } from './packs/integrations';
import type { ImportsKey } from './packs/imports';
import type { PublicLinksKey } from './packs/public-links';
import type { DepartmentsKey } from './packs/departments';
import type { ComplementFeaturesKey } from './packs/complement-features';
import type { LdapKey } from './packs/ldap';
import type { SponsorKey } from './packs/sponsor';

const ES = {
  'nav.entries': 'Bitácora',
  'nav.tickets': 'Ticketera',
  'nav.shifts': 'Turnos y Checklist',
  'nav.escalation': 'Escalamiento',
  'nav.directory': 'Directorio',
  'nav.admin': 'Administración',
  'nav.primary': 'Navegación principal',
  'shell.skip': 'Saltar al contenido',
  'shell.theme.toDark': 'Cambiar a tema oscuro',
  'shell.theme.toLight': 'Cambiar a tema claro',
  'shell.theme.toPink': 'Cambiar a tema rosa',
  'shell.dyslexia': 'Fuente para dislexia',
  'shell.language': 'Idioma',
  'shell.profile': 'Mi perfil',
  'shell.logout': 'Cerrar sesión',
  'common.rowAction': 'Enter o Espacio para abrir',
  'profile.title': 'Mi perfil',
  'profile.fullName': 'Nombre completo',
  'profile.phone': 'Teléfono',
  'profile.birthday': 'Cumpleaños',
  'profile.avatarPick': 'Elegir imagen…',
  'profile.save': 'Guardar cambios',
  'profile.saved': 'Perfil actualizado.',
  'profile.saveError': 'No se pudo actualizar el perfil.',
  'profile.loginTheme': 'Pantalla de login',
  'profile.currentPassword': 'Contraseña actual',
  'profile.newPassword': 'Nueva contraseña',
  'profile.changePassword': 'Cambiar contraseña',
  'profile.passwordChanged': 'Contraseña actualizada.',
  'profile.passwordError': 'No se pudo actualizar la contraseña.',
  'common.close': 'Cerrar',
  'tickets.status.new': 'Nuevo',
  'tickets.status.assigned': 'Asignado',
  'tickets.status.in_progress': 'En curso',
  'tickets.status.pending_vendor': 'Espera proveedor',
  'tickets.status.resolved': 'Resuelto',
  'tickets.status.closed': 'Cerrado',
  'tickets.status.cancelled': 'Cancelado',
  'publicTicket.step.received': 'Recibido',
  'publicTicket.step.working': 'En atención',
  'publicTicket.step.resolved': 'Resuelto',
  'publicTicket.state.new': 'Recibido.',
  'publicTicket.state.new.detail': 'Tu caso está en la cola de la Mesa de Operaciones y pronto lo tomará un especialista.',
  'publicTicket.state.working': 'En atención.',
  'publicTicket.state.assigned.detail': 'Un especialista ya tomó tu caso.',
  'publicTicket.state.in_progress.detail': 'El equipo está trabajando en tu caso. Los avances aparecen en los comunicados.',
  'publicTicket.state.pending_vendor': 'En espera de un tercero.',
  'publicTicket.state.pending_vendor.detail': 'Estamos coordinando con un proveedor externo para continuar. Te avisaremos por aquí.',
  'publicTicket.state.resolved': 'Resuelto.',
  'publicTicket.state.resolved.detail': 'Si el problema continúa, responde al mensaje donde recibiste este enlace.',
  'publicTicket.state.closed': 'Cerrado.',
  'publicTicket.state.closed.detail': 'El caso está cerrado. Si necesitas algo más, contacta a la Mesa de Operaciones.',
  'publicTicket.state.cancelled': 'Cancelado.',
  'publicTicket.state.cancelled.detail': 'Este caso se canceló. Si crees que es un error, contacta a la Mesa de Operaciones.',
  'tickets.sla.remaining': 'Quedan {v}',
  'tickets.sla.breached': 'Vencido hace {v}',
  'tickets.sla.paused': 'En pausa · quedan {v}',
  'tickets.sla.met': 'Cumplido en {v}',
  'tickets.action.take': 'Tomar',
  'tickets.action.start': 'Empezar',
  'tickets.action.resume': 'Retomar',
  'tickets.action.waitVendor': 'Esperar proveedor',
  'tickets.action.resolve': 'Resolver',
  'tickets.action.close': 'Cerrar',
  'tickets.action.cancel': 'Cancelar ticket',
  'tickets.action.reopen': 'Reabrir',
  'backups.kind.auto': 'Automático',
  'backups.kind.manual': 'Manual',
  'backups.kind.upload': 'Subido',
  'backups.kind.pre_restore': 'Seguridad',
  'backups.kind.delta': 'Delta',
  'backups.kind.failed': 'Falló',
  'check.momentLabel.inicio': 'Inicio',
  'check.momentLabel.cierre': 'Cierre',
  'check.green': 'Verde',
  'check.redBtn': 'Rojo',
  'check.group.pending': 'Pendiente · calculado',
  'audit.range.from': 'Desde',
  'audit.range.to': 'Hasta',
  'audit.cat.access': 'Acceso',
  'audit.cat.entries': 'Bitácora',
  'audit.cat.tickets': 'Tickets',
  'audit.cat.shifts': 'Turnos',
  'audit.cat.escalation': 'Escalamiento',
  'audit.cat.directory': 'Directorio',
  'audit.cat.admin': 'Administración',
  'audit.cat.backups': 'Respaldos',
  'audit.cat.audit': 'Auditoría',
  'audit.cat.other': 'Otro',
  'audit.cat.agenda': 'Agenda y avisos',
  'audit.cat.inventory': 'Inventario',
  'audit.cat.mail': 'Correo',
  'audit.clear': 'Limpiar filtros',
  'audit.of': 'de',
  'audit.perPage': 'Por página',
  'audit.prev': 'Página anterior',
  'audit.next': 'Página siguiente',
  'adminChecklist.delete': 'Borrar',
  'adminChecklist.cancel': 'Cancelar',
  'access.role.admin': 'Admin',
  'access.role.super': 'Super admin',
  'access.role.user': 'Analista',
  'access.role.auditor': 'Auditor',
  'admin.unsaved': 'Cambios sin guardar',
  'admin.noChanges': 'Sin cambios',
  'admin.save': 'Guardar',
  'orgs.type.client': 'Cliente',
  'territory.template': 'Descargar plantilla',
  'territory.importing': 'Importando…',
  'territory.new': 'nuevas',
  'territory.updated': 'actualizadas',
  'teams.name': 'Nombre',
  'teams.org': 'Organización',
  'teams.role.primary': 'Principal',
  'teams.role.backup': 'Respaldo',
  'teams.role.lead': 'Líder',
  'teams.remove': 'Quitar',
  'teams.pick': 'Elegir…',
  'escAdmin.appliesTo': 'Aplica a',
  'escAdmin.target': 'Destino',
  'escAdmin.kind.asset': 'Activo',
  'escAdmin.kind.unit': 'Zona',
  'escAdmin.kind.service': 'Servicio',
  'escAdmin.kind.client': 'Cliente',
  'escAdmin.kind.area': 'Área',
  'escAdmin.kind.team': 'Equipo de la app',
  'escAdmin.mode.unique': 'Solo el principal',
  'escAdmin.mode.sequential': 'Uno tras otro',
  'escAdmin.mode.pool': 'Todos a la vez',
  'escAdmin.error': 'No se pudo completar la acción.',
  'entries.all': 'Todos',
  'dir.refresh': 'Actualizar',
  'dir.delete': 'Eliminar',
  'nav.complements': 'Complementos',
  'mdHelp.title': 'Escribir con formato',
  'mdHelp.subtitle': 'La bitácora, los tickets y el turno entienden Markdown: escribes símbolos simples y se ve ordenado.',
  'mdHelp.close': 'Cerrar',
  'mdHelp.open': 'Formato',
  'mdHelp.openHint': 'Cómo escribir con formato (Markdown)',
  'mdHelp.write': 'Escribes',
  'mdHelp.looks': 'Se ve',
  'mdHelp.try': 'Probar este ejemplo',
  'mdHelp.tryTitle': 'Pruébalo',
  'mdHelp.tryHint': 'Toca una fila de la izquierda para traer su ejemplo; puedes editarlo acá.',
  'mdHelp.insert': 'Agregar a mi texto',
  'mdHelp.insertHint': 'Se agrega al final de lo que llevas escrito.',
  'mdHelp.note.enter': 'Enter = salto de línea (no hace falta dejar una línea en blanco).',
  'mdHelp.note.defang': 'Pulsa "Defang IoCs" y los enlaces, dominios, correos e IPs quedan inofensivos, así.',
  'mdHelp.s.text': 'Texto',
  'mdHelp.s.lists': 'Listas y tareas',
  'mdHelp.s.headings': 'Títulos y citas',
  'mdHelp.s.blocks': 'Enlaces y bloques',
  'mdHelp.s.own': 'Propio de la bitácora',
  'esc.pool': 'Pool',
  'nav.reports': 'Reportes',
  'nav.team': 'Mi equipo',
  'nav.management': 'Gestión',
  'nav.map': 'Mapa',
  'nav.inventory': 'Inventario',
  'nav.agenda': 'Agenda',
  'shell.pending': 'Solicitudes pendientes',
  'rpt.f.chooseClient': 'Elige el cliente…',
  'rpt.f.additional': 'Información adicional',
  'rpt.col.client': 'Cliente',
  'rpt.confirmDelete': 'Confirmar eliminación',
  'profile.tabData': 'Datos personales',
  'profile.tabSecurity': 'Seguridad',
  'profile.tabPrefs': 'Preferencias',
  'profile.lastLogin': 'Último ingreso',
  'profile.email': 'Correo',
  'profile.emailHint': 'Lo cambia un administrador.',
  'profile.phoneHint': 'Lo ve el equipo en el Directorio.',
  'profile.birthdayHint': 'Para el correo de cumpleaños.',
  'profile.repeatPassword': 'Repetir nueva',
  'profile.showPasswords': 'Ver',
  'profile.hidePasswords': 'Ocultar',
  'profile.passwordRule': 'Mínimo {v} caracteres; mejor con letras, números y símbolos.',
  'profile.pwWeak': 'Débil',
  'profile.pwFair': 'Regular',
  'profile.pwGood': 'Buena',
  'profile.pwStrong': 'Fuerte',
  'profile.mfa': 'Verificación en dos pasos',
  'profile.mfaOn': 'Activa',
  'profile.mfaOff': 'Inactiva',
  'profile.mfaOffHint': 'Al entrar, además de la contraseña se pide un código de 6 dígitos de una app como Google Authenticator o Microsoft Authenticator.',
  'profile.mfaOnHint': 'Al entrar se pide el código de tu app. Para desactivarla se pide tu contraseña.',
  'profile.mfaEnable': 'Activar',
  'profile.mfaDisable': 'Desactivar',
  'profile.mfaConfirm': 'Confirmar',
  'profile.cancel': 'Cancelar',
  'profile.mfaQrAlt': 'Código QR para la app de autenticación',
  'profile.mfaStep1': 'Escanea el código con tu app de autenticación.',
  'profile.mfaManual': '¿No puedes escanear? Escribe esta clave:',
  'profile.mfaStep2': 'Escribe el código de 6 dígitos que muestra la app.',
  'profile.mfaDisablePassword': 'Tu contraseña',
  'profile.mfaEnabled': 'Verificación en dos pasos activada.',
  'profile.mfaDisabled': 'Verificación en dos pasos desactivada.',
  'profile.mfaBadCode': 'El código no es correcto o ya venció. Prueba con el siguiente.',
  'profile.mfaBadPassword': 'La contraseña no es correcta.',
  'profile.mfaSetupError': 'No se pudo iniciar la activación.',
  'profile.theme': 'Tema',
  'profile.themeDark': 'Oscuro',
  'profile.themeLight': 'Claro',
  'profile.themePink': 'Rosa',
  'profile.reading': 'Lectura',
  'profile.prefsHint': 'Se aplica al instante en este equipo.',
} as const;

/** Claves del núcleo (shell y lo compartido entre pantallas). */
export type CoreKey = keyof typeof ES;

/** Toda clave válida: núcleo + los textos de cada pantalla (packs/). */
export type MessageKey =
  | CoreKey
  | SetupKey
  | AdminKey
  | ComplementsKey
  | DirectoryKey
  | EntriesKey
  | EscalationKey
  | ReportsKey
  | ShiftsKey
  | TerritoryKey
  | TicketsKey
  | TeamKey
  | MapKey
  | InventoryKey
  | AgendaKey
  | NotificationsKey
  | GlpiKey
  | ManagementKey
  | RaciKey
  | IntegrationsKey
  | ImportsKey
  | PublicLinksKey
  | DepartmentsKey
  | ComplementFeaturesKey
  | LdapKey
  | SponsorKey;

/**
 * El inglés va en messages-en.ts y se descarga solo al cambiar a EN: así no
 * pesa en el bundle inicial de quien usa la app en español (casi todos).
 */
export const MESSAGES_ES: Record<CoreKey, string> = ES;
