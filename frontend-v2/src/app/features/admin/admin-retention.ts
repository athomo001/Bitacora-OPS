import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { HttpClient } from '@angular/common/http';
import { MatIconModule } from '@angular/material/icon';
import { firstValueFrom } from 'rxjs';
import { ApiEnvelope } from '../../core/auth/auth.models';
import { problemDetail } from '../../core/http-error';
import { I18nService } from '../../core/i18n/i18n.service';
import { MessageKey } from '../../core/i18n/messages';

import '../../core/i18n/packs/admin';

/** Años que se guarda cada cosa; null = sin límite. */
interface Retention {
  auditYears: number | null;
  entriesYears: number | null;
  ticketsYears: number | null;
}

/** Cuánto se guardan los datos (decisión del dueño, 2026-12-16). */
@Component({
  selector: 'app-admin-retention',
  standalone: true,
  imports: [FormsModule, MatIconModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="adm-card">
      <div class="adm-card__head"><h3 class="adm-card__title"><mat-icon>auto_delete</mat-icon>{{ i18n.t('retention.title') }}</h3></div>
      <div class="adm-card__body">
        @if (draft(); as d) {
          <div class="adm-row">
            @for (f of fields; track f.key) {
              <label class="adm-field">
                <span class="adm-label">{{ i18n.t(f.label) }}</span>
                <select class="adm-input" [name]="f.key" [ngModel]="d[f.key]" (ngModelChange)="edit(f.key, $event)">
                  @for (y of options(f.years, d[f.key]); track y) {
                    <option [ngValue]="y">{{ y === 1 ? i18n.t('retention.year') : i18n.tf('retention.years', '' + y) }}</option>
                  }
                  <option [ngValue]="null">{{ i18n.t('retention.forever') }}</option>
                </select>
              </label>
            }
          </div>
        }
        <span class="adm-hint">{{ i18n.t('retention.hint') }}</span>
      </div>
      <footer class="adm-foot">
        <span class="adm-foot__status">
          @if (error(); as e) {
            <span class="adm-error" role="alert">{{ e }}</span>
          } @else if (notice()) {
            <span class="pill tone-ok" role="status"><mat-icon>task_alt</mat-icon>{{ i18n.t('admin.saved') }}</span>
          } @else {
            <span class="adm-muted">{{ i18n.t(dirty() ? 'admin.unsaved' : 'admin.noChanges') }}</span>
          }
        </span>
        <button type="button" class="adm-btn adm-btn--primary adm-push" [disabled]="!dirty() || busy()" (click)="save()">
          <mat-icon>save</mat-icon>{{ i18n.t('admin.save') }}
        </button>
      </footer>
    </section>
  `,
  styles: `
    mat-icon { width: 16px; height: 16px; font-size: 16px; }
    .adm-card__body { display: flex; flex-direction: column; gap: 8px; }
  `,
})
export class AdminRetentionComponent implements OnInit {
  protected readonly i18n = inject(I18nService);
  private readonly http = inject(HttpClient);

  protected readonly fields: readonly { key: keyof Retention; label: MessageKey; years: number[] }[] = [
    { key: 'auditYears', label: 'retention.audit', years: [1, 2, 3, 5, 10] },
    { key: 'entriesYears', label: 'retention.entries', years: [3, 5, 7, 10] },
    { key: 'ticketsYears', label: 'retention.tickets', years: [3, 5, 7, 10] },
  ];
  private readonly saved = signal<Retention | null>(null);
  protected readonly draft = signal<Retention | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);
  protected readonly notice = signal(false);
  protected readonly dirty = computed(() => JSON.stringify(this.draft()) !== JSON.stringify(this.saved()));

  async ngOnInit(): Promise<void> {
    try {
      this.apply((await firstValueFrom(this.http.get<ApiEnvelope<Retention>>('/api/config/retention'))).data);
    } catch (err) {
      this.error.set(problemDetail(err, this.i18n.t('retention.loadError')));
    }
  }

  /** Incluye el valor guardado aunque no sea uno de los que se ofrecen (se puso por la API). */
  protected options(years: number[], current: number | null): number[] {
    return current === null || years.includes(current) ? years : [...years, current].sort((a, b) => a - b);
  }

  protected edit(key: keyof Retention, years: number | null): void {
    this.draft.update((d) => d && { ...d, [key]: years });
    this.notice.set(false);
    this.error.set(null);
  }

  protected async save(): Promise<void> {
    this.busy.set(true);
    this.error.set(null);
    try {
      this.apply((await firstValueFrom(this.http.put<ApiEnvelope<Retention>>('/api/config/retention', this.draft()))).data);
      this.notice.set(true);
    } catch (err) {
      this.error.set(problemDetail(err, this.i18n.t('retention.saveError')));
    } finally {
      this.busy.set(false);
    }
  }

  private apply(r: Retention): void {
    this.saved.set(r);
    this.draft.set(r);
  }
}
