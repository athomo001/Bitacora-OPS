import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import { ApiEnvelope } from '../auth/auth.models';

export interface RotationCycle {
  id: string;
  teamId: string;
  startDayOfWeek: number;
  startTimeUtc: string;
  durationDays: number;
  timezone: string;
  active: boolean;
}

export interface RotationSlot {
  id: string;
  cycleId: string;
  teamMemberId: string;
  displayName: string;
  weekStartDate: string;
  weekEndDate: string;
  isPaused: boolean;
  pausedReason?: string;
}

export interface RotationOverride {
  id: string;
  cycleId: string;
  originalTeamMemberId?: string;
  replacementTeamMemberId: string;
  startDate: string;
  endDate: string;
  reason: string;
  createdBy: string;
}

export interface CurrentGuard {
  currentMember: { teamMemberId: string; name: string } | null;
  /** Todas las personas de guardia ahora (un rol puede tener 2-3 a la vez, como en el legacy). */
  currentMembers?: { teamMemberId: string; name: string; until?: string }[];
  since?: string;
  until?: string;
}

export interface WorkShift {
  id: string;
  rotationCycleId?: string;
  name: string;
  startTime: string;
  endTime: string;
  timezone: string;
  shiftType: string;
  checklistTemplateStartId?: string;
  checklistTemplateEndId?: string;
  emailRecipients: string[];
  /** Reporte de Turno por correo (formato legacy): secciones y asunto con [fecha] [turno] [hora]. */
  emailIncludeChecklist?: boolean;
  emailIncludeEntries?: boolean;
  emailSubjectTemplate?: string;
  active: boolean;
  /** Código del área dueña: el turno, sus checklists y cierres se ven en su departamento. */
  area?: string;
}

export type TeleworkCondition = 'telework' | 'office' | 'guardia' | 'vacation' | 'medical_leave' | 'medical_appointment' | 'training';

/**
 * Color por condición para la grilla — SIEMPRE los 5 tokens `--status-*` ya
 * definidos (spec/06-frontend-arquitectura-y-ui.md sección 1.1), nunca hex
 * propio: la paleta legacy quedó descartada (spec/02-alcance-y-roadmap.md
 * sección 4). El backend usa el mismo mapeo (internal/rotation.Meta) para
 * pintar la página pública de TV, que no puede leer variables CSS de
 * Angular y por eso repite los valores hex de esos mismos tokens.
 */
export const CONDITION_COLOR_VAR: Record<TeleworkCondition, string> = {
  medical_leave: 'var(--status-critical)',
  vacation: 'var(--status-critical)',
  medical_appointment: 'var(--status-warning)',
  training: 'var(--status-system)',
  guardia: 'var(--status-carrier)',
  telework: 'var(--status-ok)',
  office: 'var(--text-secondary)',
};

export interface MatrixColumn {
  date: string;
  dayShort: string;
  isToday: boolean;
}

export interface MatrixCell {
  date: string;
  condition: TeleworkCondition;
  label: string;
  marker: string;
}

export interface MatrixRow {
  userId: string;
  name: string;
  role: string;
  days: MatrixCell[];
}

export interface Matrix {
  columns: MatrixColumn[];
  rows: MatrixRow[];
}

export interface Assignment {
  id: string;
  userId: string;
  assignedDate: string;
  condition: TeleworkCondition;
  notes?: string;
}

export type NotificationFrequency = 'weekly' | 'monthly';

export interface NotificationSchedule {
  id: string;
  name: string;
  enabled: boolean;
  frequency: NotificationFrequency;
  dayOfWeek: number;
  sendTime: string;
  roleFilter: string[];
  recipients: string[];
  ccRecipients: string[];
  lastSentAt?: string;
  /** Semana que informa el correo (targetPeriod del legacy). */
  targetPeriod: NotificationTargetPeriod;
  /** calendar = grilla "Personal Fuera de la Oficina"; list = guardias (llega con el rediseño de escalamiento). */
  emailFormat: 'calendar' | 'list';
}

export type NotificationTargetPeriod = 'current_week' | 'next_week';

/** Turnos, rotación de guardia y dotación/teletrabajo (Fase 8). */
/** Recordatorio de turno por correo (Administración → Turnos → Recordatorios). */
export type ReminderFrequency = 'hours' | 'fixed';

export interface ShiftReminder {
  id: string;
  label: string;
  reminderText: string;
  frequencyType: ReminderFrequency;
  intervalHours: number;
  fixedTimes: string[];
  /** Vacío = todos los turnos activos. */
  targetShiftIds: string[];
  enabled: boolean;
  lastSentAt?: string;
  lastRecipientsCount?: number;
  lastStatus?: 'sent' | 'failed' | 'no_recipients';
}

export type ShiftReminderDraft = Omit<ShiftReminder, 'id' | 'lastSentAt' | 'lastRecipientsCount' | 'lastStatus'>;

@Injectable({ providedIn: 'root' })
export class ShiftsService {
  private readonly http = inject(HttpClient);

  // ===== Ciclos de rotación =====

  async listCycles(teamId?: string): Promise<RotationCycle[]> {
    const params: Record<string, string> = {};
    if (teamId) params['teamId'] = teamId;
    return (await firstValueFrom(this.http.get<ApiEnvelope<RotationCycle[]>>('/api/rotation-cycles', { params }))).data;
  }

  async createCycle(cycle: { teamId: string; startDayOfWeek: number; startTimeUtc: string; durationDays: number; timezone: string }): Promise<RotationCycle> {
    return (await firstValueFrom(this.http.post<ApiEnvelope<RotationCycle>>('/api/rotation-cycles', cycle))).data;
  }

  // ===== Rol semanal (slots) =====

  async listSlots(cycleId: string): Promise<RotationSlot[]> {
    return (await firstValueFrom(this.http.get<ApiEnvelope<RotationSlot[]>>('/api/rotation-slots', { params: { cycleId } }))).data;
  }

  async createSlot(slot: { cycleId: string; teamMemberId: string; weekStartDate: string; weekEndDate: string }): Promise<RotationSlot> {
    return (await firstValueFrom(this.http.post<ApiEnvelope<RotationSlot>>('/api/rotation-slots', slot))).data;
  }

  /** HU-5: pausar sin borrar la fila. */
  async pauseSlot(id: string, isPaused: boolean, pausedReason?: string): Promise<RotationSlot> {
    return (await firstValueFrom(this.http.patch<ApiEnvelope<RotationSlot>>(`/api/rotation-slots/${id}`, { isPaused, pausedReason }))).data;
  }

  async currentGuard(teamId: string): Promise<CurrentGuard> {
    return (await firstValueFrom(this.http.get<ApiEnvelope<CurrentGuard>>('/api/rotation-slots/current', { params: { teamId } }))).data;
  }

  // ===== Reemplazos puntuales =====

  async createOverride(override: { cycleId: string; originalTeamMemberId?: string; replacementTeamMemberId: string; startDate: string; endDate: string; reason: string }): Promise<RotationOverride> {
    return (await firstValueFrom(this.http.post<ApiEnvelope<RotationOverride>>('/api/rotation-overrides', override))).data;
  }

  // ===== Turnos (checklist inicio/cierre, Fase 11 los conecta) =====

  async listWorkShifts(active?: boolean): Promise<WorkShift[]> {
    const params: Record<string, string> = {};
    if (active !== undefined) params['active'] = String(active);
    return (await firstValueFrom(this.http.get<ApiEnvelope<WorkShift[]>>('/api/work-shifts', { params }))).data;
  }

  async createWorkShift(shift: { name: string; startTime: string; endTime: string; timezone: string; shiftType: string; rotationCycleId?: string; emailRecipients: string[]; area?: string }): Promise<WorkShift> {
    return (await firstValueFrom(this.http.post<ApiEnvelope<WorkShift>>('/api/work-shifts', shift))).data;
  }

  /** Editar un turno; lo que no se manda queda como estaba. */
  async patchWorkShift(id: string, patch: Partial<{ name: string; startTime: string; endTime: string; timezone: string; emailRecipients: string[]; active: boolean; emailIncludeChecklist: boolean; emailIncludeEntries: boolean; emailSubjectTemplate: string; area: string }>): Promise<WorkShift> {
    return (await firstValueFrom(this.http.patch<ApiEnvelope<WorkShift>>(`/api/work-shifts/${id}`, patch))).data;
  }

  /** El orden en que se ven los turnos en todas las pantallas (como el legacy). */
  async reorderWorkShifts(ids: string[]): Promise<WorkShift[]> {
    return (await firstValueFrom(this.http.put<ApiEnvelope<WorkShift[]>>('/api/work-shifts/reorder', { ids }))).data;
  }

  // ===== Matriz y asignaciones de dotación (HU-4b) =====

  /** area: solo la gente de esa área (Turnos de TI o Infra, 9e). */
  async matrix(from?: string, to?: string, area?: string | null): Promise<Matrix> {
    const params: Record<string, string> = {};
    if (from) params['from'] = from;
    if (to) params['to'] = to;
    if (area) params['area'] = area;
    return (await firstValueFrom(this.http.get<ApiEnvelope<Matrix>>('/api/work-shifts/matrix', { params }))).data;
  }

  async setAssignment(assignment: { userId: string; assignedDate: string; condition: TeleworkCondition; notes?: string; untilDate?: string }): Promise<Assignment> {
    return (await firstValueFrom(this.http.post<ApiEnvelope<Assignment>>('/api/work-shifts/assignments', assignment))).data;
  }

  // ===== Notificación periódica a RRHH (HU-5b) =====

  async listNotificationSchedules(): Promise<NotificationSchedule[]> {
    return (await firstValueFrom(this.http.get<ApiEnvelope<NotificationSchedule[]>>('/api/work-shifts/notification-schedules'))).data;
  }

  async createNotificationSchedule(schedule: {
    name: string; frequency: NotificationFrequency; dayOfWeek: number; sendTime: string;
    roleFilter?: string[]; recipients: string[]; ccRecipients?: string[]; targetPeriod?: NotificationTargetPeriod;
    emailFormat?: NotificationSchedule['emailFormat'];
  }): Promise<NotificationSchedule> {
    return (await firstValueFrom(this.http.post<ApiEnvelope<NotificationSchedule>>('/api/work-shifts/notification-schedules', schedule))).data;
  }

  async patchNotificationSchedule(id: string, patch: Partial<{
    enabled: boolean; name: string; frequency: NotificationFrequency; dayOfWeek: number; sendTime: string;
    roleFilter: string[]; recipients: string[]; ccRecipients: string[]; targetPeriod: NotificationTargetPeriod;
    emailFormat: NotificationSchedule['emailFormat'];
  }>): Promise<NotificationSchedule> {
    return (await firstValueFrom(this.http.patch<ApiEnvelope<NotificationSchedule>>(`/api/work-shifts/notification-schedules/${id}`, patch))).data;
  }

  async testNotificationSchedule(id: string): Promise<void> {
    await firstValueFrom(this.http.post(`/api/work-shifts/notification-schedules/${id}/test`, {}));
  }

  // ===== Recordatorios de turno =====

  async listReminders(): Promise<ShiftReminder[]> {
    return (await firstValueFrom(this.http.get<ApiEnvelope<ShiftReminder[]>>('/api/shift-reminders'))).data;
  }

  async createReminder(draft: ShiftReminderDraft): Promise<ShiftReminder> {
    return (await firstValueFrom(this.http.post<ApiEnvelope<ShiftReminder>>('/api/shift-reminders', draft))).data;
  }

  async patchReminder(id: string, patch: Partial<ShiftReminderDraft>): Promise<ShiftReminder> {
    return (await firstValueFrom(this.http.patch<ApiEnvelope<ShiftReminder>>(`/api/shift-reminders/${id}`, patch))).data;
  }

  async deleteReminder(id: string): Promise<void> {
    await firstValueFrom(this.http.delete(`/api/shift-reminders/${id}`));
  }

  /** Envía una prueba al correo de quien la pide; devuelve a dónde fue. */
  async testReminder(id: string): Promise<string> {
    return (await firstValueFrom(this.http.post<ApiEnvelope<{ sentTo: string }>>(`/api/shift-reminders/${id}/test`, {}))).data.sentTo;
  }
}
