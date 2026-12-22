import { ChangeDetectionStrategy, Component, inject, input, signal } from '@angular/core';
import { MatIconModule } from '@angular/material/icon';
import { TeamService } from '../../core/team/team.service';
import { I18nService } from '../../core/i18n/i18n.service';
import { problemDetail } from '../../core/http-error';

import '../../core/i18n/packs/team';

type Period = 'month' | 'semester' | 'year';

/** Último mes cerrado, YYYY-MM. */
function lastClosedMonth(): string {
  const d = new Date();
  d.setMonth(d.getMonth() - 1);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`;
}

/** Mi equipo → Informe gerencial (spec/08 §7): se configura y se descarga en PDF cuando se pide. */
@Component({
  selector: 'app-team-exec-report',
  standalone: true,
  imports: [MatIconModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="adm-card">
      <div class="adm-card__head"><h2 class="adm-card__title"><mat-icon>description</mat-icon>{{ i18n.t('team.er.title') }}</h2></div>
      <form class="er__body" (submit)="$event.preventDefault(); generate()">
        <p class="adm-small adm-muted">{{ i18n.t('team.er.hint') }}</p>
        <div class="er__row">
          <label class="adm-field"><span class="adm-label">{{ i18n.t('team.er.period') }}</span>
            <select class="adm-input" name="erPeriod" [value]="period()" (change)="period.set(pick($event))">
              <option value="month">{{ i18n.t('team.er.month') }}</option>
              <option value="semester">{{ i18n.t('team.er.semester') }}</option>
              <option value="year">{{ i18n.t('team.er.year') }}</option>
            </select></label>
          <label class="adm-field"><span class="adm-label">{{ i18n.t('team.er.to') }}</span>
            <input class="adm-input mono" type="month" name="erTo" [value]="to()" (input)="to.set(pick($event))" /></label>
        </div>
        <label class="adm-field"><span class="adm-label">{{ i18n.t('team.er.achievements') }}</span>
          <textarea class="adm-input" rows="3" name="erAch" [placeholder]="i18n.t('team.er.listHint')" [value]="achievements()" (input)="achievements.set(pick($event))"></textarea></label>
        <label class="adm-field"><span class="adm-label">{{ i18n.t('team.er.risks') }}</span>
          <textarea class="adm-input" rows="3" name="erRisks" [placeholder]="i18n.t('team.er.listHint')" [value]="risks()" (input)="risks.set(pick($event))"></textarea></label>
        <label class="adm-field"><span class="adm-label">{{ i18n.t('team.er.next') }}</span>
          <textarea class="adm-input" rows="3" name="erNext" [placeholder]="i18n.t('team.er.listHint')" [value]="next()" (input)="next.set(pick($event))"></textarea></label>
        @if (error(); as e) { <p class="adm-error" role="alert">{{ e }}</p> }
        <span class="er__actions">
          <button type="submit" class="adm-btn adm-btn--primary" [disabled]="busy() || !to()"><mat-icon>picture_as_pdf</mat-icon>{{ i18n.t(busy() ? 'team.er.generating' : 'team.er.generate') }}</button>
        </span>
      </form>
    </section>
  `,
  styles: `
    mat-icon { width: 16px; height: 16px; font-size: 16px; }
    .er__body { display: flex; flex-direction: column; gap: 10px; padding: 12px 14px; }
    .er__row { display: flex; flex-wrap: wrap; gap: 12px; }
    .er__actions { display: flex; justify-content: flex-end; }
  `,
})
export class TeamExecReportComponent {
  protected readonly i18n = inject(I18nService);
  private readonly api = inject(TeamService);

  readonly area = input.required<string>();

  protected readonly period = signal<Period>('semester');
  protected readonly to = signal(lastClosedMonth());
  protected readonly achievements = signal('');
  protected readonly risks = signal('');
  protected readonly next = signal('');
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);

  protected pick<T extends string = string>(e: Event): T {
    return (e.target as HTMLInputElement).value as T;
  }

  private lines(text: string): string[] {
    return text.split('\n').map((l) => l.trim()).filter(Boolean);
  }

  protected async generate(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set(null);
    try {
      const blob = await this.api.executiveReport(this.area(), {
        period: this.period(), to: this.to(),
        achievements: this.lines(this.achievements()), risks: this.lines(this.risks()), nextSteps: this.lines(this.next()),
      });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `informe-gestion-${this.period()}-${this.to()}.pdf`;
      a.click();
      URL.revokeObjectURL(url);
    } catch (e) {
      this.error.set(await this.reason(e));
    } finally {
      this.busy.set(false);
    }
  }

  /** Con responseType blob, el error llega como Blob: se lee el detalle del JSON. */
  private async reason(e: unknown): Promise<string> {
    const body = (e as { error?: unknown })?.error;
    if (body instanceof Blob) {
      try {
        const detail = JSON.parse(await body.text())?.detail;
        if (typeof detail === 'string') return detail;
      } catch { /* cae al mensaje genérico */ }
    }
    return problemDetail(e, this.i18n.t('team.er.error'));
  }
}
