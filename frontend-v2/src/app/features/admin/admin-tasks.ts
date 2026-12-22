import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { DatePipe } from '@angular/common';
import { MatIconModule } from '@angular/material/icon';
import { firstValueFrom } from 'rxjs';
import { ApiEnvelope } from '../../core/auth/auth.models';
import { I18nService } from '../../core/i18n/i18n.service';
import { MessageKey } from '../../core/i18n/messages';

import '../../core/i18n/packs/admin';

/** Lo que el servidor sabe de una tarea automática (GET /api/config/tasks). */
interface TaskStatus {
  name: string;
  intervalSeconds: number;
  runs: number;
  failures: number;
  lastRunAt: string | null;
  lastOkAt: string | null;
  lastDurationMs: number;
  lastError?: string;
}

const REFRESH_MS = 30_000;

/**
 * Tareas automáticas (Administración → Sistema, E-05): cómo salió la última
 * vez cada tarea que la app hace sola. Solo lectura. Las que fallan van
 * primero; una que empieza a fallar también avisa en la campana a los admins.
 */
@Component({
  selector: 'app-admin-tasks',
  standalone: true,
  imports: [DatePipe, MatIconModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <header class="adm-head">
      <div>
        <h2 class="adm-title">{{ i18n.t('admin.nav.tasks') }}</h2>
        <p class="adm-muted">{{ i18n.t('tasks.subtitle') }}</p>
      </div>
      <button type="button" class="adm-btn adm-push" (click)="load()">
        <mat-icon>refresh</mat-icon>{{ i18n.t('tasks.refresh') }}
      </button>
    </header>

    @if (error()) { <p class="adm-error" role="alert">{{ i18n.t('tasks.error') }}</p> }

    <p class="tk__summary" [class.tk__summary--bad]="failing() > 0" role="status">
      <mat-icon>{{ failing() > 0 ? 'error' : 'check_circle' }}</mat-icon>
      {{ failing() > 0 ? i18n.tf('tasks.summaryFail', failing()) : i18n.t('tasks.summaryOk') }}
    </p>

    <section class="adm-card">
      <div class="adm-table-wrap">
        <table class="adm-table">
          <thead>
            <tr>
              <th scope="col">{{ i18n.t('tasks.col.task') }}</th>
              <th scope="col">{{ i18n.t('tasks.col.every') }}</th>
              <th scope="col">{{ i18n.t('tasks.col.last') }}</th>
              <th scope="col">{{ i18n.t('tasks.col.result') }}</th>
              <th scope="col">{{ i18n.t('tasks.col.took') }}</th>
            </tr>
          </thead>
          <tbody>
            @for (t of sorted(); track t.name) {
              <tr>
                <td>
                  <span class="adm-strong">{{ label(t.name) }}</span>
                  <span class="tk__id mono">{{ t.name }}</span>
                  @if (t.lastError) { <span class="tk__err">{{ t.lastError }}</span> }
                </td>
                <td class="mono">{{ every(t.intervalSeconds) }}</td>
                <td>
                  @if (t.lastRunAt) {
                    <span [title]="t.lastRunAt | date: 'medium'">{{ ago(t.lastRunAt) }}</span>
                  } @else { — }
                </td>
                <td>
                  @if (!t.lastRunAt) {
                    <span class="pill tone-neutral">{{ i18n.t('tasks.pending') }}</span>
                  } @else if (t.lastError) {
                    <span class="pill tone-bad"><mat-icon>error</mat-icon>{{ i18n.t('tasks.fail') }}</span>
                  } @else {
                    <span class="pill tone-ok"><mat-icon>check</mat-icon>{{ i18n.t('tasks.ok') }}</span>
                  }
                </td>
                <td class="mono">{{ t.lastRunAt ? t.lastDurationMs + ' ms' : '—' }}</td>
              </tr>
            }
          </tbody>
        </table>
      </div>
    </section>
    <p class="adm-hint">{{ i18n.t('tasks.note') }}</p>
  `,
  styles: `
    :host { display: flex; flex-direction: column; gap: 16px; }
    mat-icon { width: 15px; height: 15px; font-size: 15px; }
    .tk__summary { display: flex; align-items: center; gap: 6px; margin: 0; font-size: 13px; color: var(--status-ok); }
    .tk__summary--bad { color: var(--status-critical); font-weight: 600; }
    .tk__id { display: block; color: var(--text-muted); font-size: 11px; }
    .tk__err { display: block; margin-top: 2px; color: var(--status-critical); font-size: 11px; overflow-wrap: anywhere; }
    .pill mat-icon { margin-right: 2px; }
  `,
})
export class AdminTasksComponent {
  protected readonly i18n = inject(I18nService);
  private readonly http = inject(HttpClient);

  protected readonly tasks = signal<TaskStatus[]>([]);
  protected readonly error = signal(false);
  private readonly now = signal(Date.now());

  /** Las que fallan primero; el resto, por nombre (ya viene ordenado del servidor). */
  protected readonly sorted = computed(() => [...this.tasks()].sort((a, b) => Number(!!b.lastError) - Number(!!a.lastError)));
  protected readonly failing = computed(() => this.tasks().filter((t) => !!t.lastError).length);

  constructor() {
    void this.load();
    const timer = setInterval(() => {
      this.now.set(Date.now());
      void this.load();
    }, REFRESH_MS);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
  }

  protected async load(): Promise<void> {
    try {
      this.tasks.set((await firstValueFrom(this.http.get<ApiEnvelope<TaskStatus[]>>('/api/config/tasks'))).data);
      this.error.set(false);
    } catch {
      this.error.set(true);
    }
  }

  /** Nombre legible de la tarea; si no hay texto para ella, el nombre técnico. */
  protected label(name: string): string {
    const key = ('tasks.n.' + name.replace(/[^A-Za-z0-9]+/g, '_')) as MessageKey;
    const text = this.i18n.t(key);
    return text === key ? name : text;
  }

  protected every(seconds: number): string {
    if (seconds >= 3600) return this.i18n.tf('tasks.every.h', Math.round(seconds / 3600));
    if (seconds >= 60) return this.i18n.tf('tasks.every.m', Math.round(seconds / 60));
    return this.i18n.tf('tasks.every.s', seconds);
  }

  protected ago(iso: string): string {
    const s = Math.max(0, Math.round((this.now() - new Date(iso).getTime()) / 1000));
    const v = s < 60 ? `${s} s` : s < 3600 ? `${Math.floor(s / 60)} min` : s < 86400 ? `${Math.floor(s / 3600)} h` : `${Math.floor(s / 86400)} d`;
    return this.i18n.tf('tasks.ago', v);
  }
}
