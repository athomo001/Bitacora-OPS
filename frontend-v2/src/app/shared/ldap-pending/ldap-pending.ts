import { ChangeDetectionStrategy, Component, OnInit, inject, output, signal } from '@angular/core';
import { LdapPending, LdapService } from '../../core/ldap/ldap.service';
import { I18nService } from '../../core/i18n/i18n.service';
import { problemDetail } from '../../core/http-error';

import '../../core/i18n/packs/ldap';

type Person = LdapPending['people'][number];

/**
 * Por ubicar (spec/20): quién llegó del dominio a un departamento y espera
 * áreas y nivel. La ven los admins (LDAP → Reglas) y la jefatura del
 * departamento (Mi equipo). Sin nadie por ubicar, no se muestra.
 */
@Component({
  selector: 'app-ldap-pending',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (error(); as e) { <p class="adm-error" role="alert">{{ e }}</p> }
    @if (data(); as d) {
      @if (d.people.length) {
        <section class="adm-card">
          <div class="adm-card__head">
            <h3 class="adm-card__title">{{ i18n.t('ldap.pending') }} ({{ d.people.length }})</h3>
            <span class="adm-muted adm-push">{{ i18n.t('ldap.pending.who') }}</span>
          </div>
          @for (p of d.people; track p.id) {
            <div class="lp__row">
              <div><strong>{{ p.name }}</strong>@if (p.current.length) { <div class="adm-muted">{{ i18n.tf('ldap.pending.leaves', p.current.join(', ')) }}</div> }</div>
              <span class="adm-muted">{{ p.departmentName }}</span>
              <div class="lp__chips" role="group" [attr.aria-label]="i18n.t('ldap.pending.areas') + ' ' + p.name">
                @for (a of p.areas; track a.code) {
                  <button type="button" class="seg" [attr.aria-pressed]="areasOf(p).includes(a.code)" (click)="toggle(p, a.code)">{{ a.name }}</button>
                } @empty { <span class="adm-muted">{{ i18n.t('ldap.pending.noAreas') }}</span> }
              </div>
              <div class="lp__chips" role="group" [attr.aria-label]="i18n.t('ldap.level') + ' ' + p.name">
                @for (l of d.levels; track l.id) {
                  <button type="button" class="seg" [attr.aria-pressed]="levelOf(p) === l.id" (click)="choose(p, { level: l.id })">{{ l.name }}</button>
                }
              </div>
              <button type="button" class="adm-btn adm-btn--primary" [disabled]="busy() || !areasOf(p).length" [attr.aria-label]="i18n.t('ldap.pending.place') + ' ' + p.name" (click)="place(p)">{{ i18n.t('ldap.pending.place') }}</button>
            </div>
          }
          @if (anyShared()) { <p class="adm-muted lp__foot">{{ i18n.t('ldap.pending.shared') }}</p> }
        </section>
      }
    }
  `,
  styles: `
    .lp__row { display: grid; grid-template-columns: 170px 140px minmax(0, 1fr) auto auto; gap: 10px; align-items: center; padding: 9px 14px; border-bottom: 1px solid var(--border-subtle); font-size: 12.5px; }
    .lp__row:last-child { border-bottom: none; }
    .lp__chips { display: flex; flex-wrap: wrap; gap: 6px; }
    .lp__foot { padding: 10px 14px; }
    @media (width <= 900px) { .lp__row { grid-template-columns: minmax(0, 1fr); } .lp__row > .adm-btn { justify-self: start; } }
  `,
})
export class LdapPendingComponent implements OnInit {
  protected readonly i18n = inject(I18nService);
  private readonly api = inject(LdapService);

  /** Se ubicó a alguien: la gente de las áreas cambió. */
  readonly placed = output<void>();

  protected readonly data = signal<LdapPending | null>(null);
  /** Lo elegido para cada persona. */
  private readonly picks = signal<Record<string, { areas?: string[]; level?: string }>>({});
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);

  ngOnInit(): Promise<void> {
    return this.run(async () => this.data.set(await this.api.pending()));
  }

  protected areasOf(p: Person): string[] {
    return this.picks()[p.id]?.areas ?? [];
  }

  /** Por defecto, el primer nivel (el más bajo). */
  protected levelOf(p: Person): string {
    return this.picks()[p.id]?.level ?? this.data()?.levels[0]?.id ?? '';
  }

  protected anyShared(): boolean {
    return !!this.data()?.people.some((p) => p.areas.filter((a) => a.shared).length > 1);
  }

  protected choose(p: Person, change: { areas?: string[]; level?: string }): void {
    this.picks.update((all) => ({ ...all, [p.id]: { ...all[p.id], ...change } }));
  }

  /** Las que comparten equipo se marcan y desmarcan juntas. */
  protected toggle(p: Person, code: string): void {
    const group = p.areas.find((a) => a.code === code)!.shared ? p.areas.filter((a) => a.shared).map((a) => a.code) : [code];
    const now = this.areasOf(p);
    this.choose(p, { areas: now.includes(code) ? now.filter((c) => !group.includes(c)) : [...now, ...group] });
  }

  protected place(p: Person): Promise<void> {
    return this.run(async () => {
      this.data.set(await this.api.place(p.id, this.areasOf(p), this.levelOf(p)));
      this.placed.emit();
    });
  }

  private async run(fn: () => Promise<void>): Promise<void> {
    this.busy.set(true);
    this.error.set(null);
    try {
      await fn();
    } catch (e) {
      this.error.set(problemDetail(e, this.i18n.t('ldap.actionError')));
    } finally {
      this.busy.set(false);
    }
  }
}
