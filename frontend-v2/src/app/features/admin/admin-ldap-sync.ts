import { ChangeDetectionStrategy, Component, OnInit, computed, inject, input, output, signal } from '@angular/core';
import { DatePipe } from '@angular/common';
import { MatIconModule } from '@angular/material/icon';
import { LdapChange, LdapConfig, LdapPlan, LdapService, LdapStop } from '../../core/ldap/ldap.service';
import { I18nService } from '../../core/i18n/i18n.service';
import { MessageKey } from '../../core/i18n/messages';
import { problemDetail } from '../../core/http-error';

import '../../core/i18n/packs/ldap';

const CHANGE_ICON: Record<LdapChange['kind'], string> = { new: 'add_circle', move: 'swap_horiz', left: 'help', disable: 'person_off' };
const CHANGE_TONE: Record<LdapChange['kind'], string> = { new: 'text-ok', move: 'text-info', left: 'text-warn', disable: 'text-bad' };

/** LDAP → Sincronización: qué cambiaría ahora, aplicarlo y la revisión de cada hora. */
@Component({
  selector: 'app-admin-ldap-sync',
  standalone: true,
  imports: [DatePipe, MatIconModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (error(); as e) { <p class="adm-error" role="alert">{{ e }}</p> }
    <div class="ld__cols">
      <section class="adm-card">
        <div class="adm-card__body ld__body ls__text">
          <label class="adm-switch-row">
            <span class="switch">
              <input class="switch__input" type="checkbox" role="switch" name="ldapSync" [checked]="config().syncEnabled" [disabled]="!!busy()" (change)="toggle()" />
              <span class="switch__track" aria-hidden="true"></span>
            </span>
            <strong>{{ i18n.t('ldap.sync.hourly') }}</strong>
          </label>
          <p>{{ i18n.t('ldap.sync.text') }}</p>
          <p class="adm-muted">{{ i18n.t('ldap.sync.without') }}</p>
          <p class="ld__note"><mat-icon class="text-warn">shield</mat-icon>{{ i18n.t('ldap.sync.guard') }}</p>
        </div>
        <footer class="adm-foot">
          <span class="adm-foot__status adm-muted">
            @if (config().lastSync; as l) {
              {{ i18n.t('ldap.sync.last') }} {{ l.at | date: 'dd/MM HH:mm' }}:
              <span [class.text-bad]="l.error || l.stopped || l.failed">{{ lastText() }}</span>
            } @else { {{ i18n.t('ldap.sync.never') }} }
          </span>
          <!-- Detenida: se puede aplicar igual, salvo que el grupo no se haya leído entero. -->
          @if (plan()?.stopped && plan()!.stopped !== 'large' && forcing()) {
            <button type="button" class="adm-btn adm-push" (click)="forcing.set(false)">{{ i18n.t('ldap.cancel') }}</button>
            <button type="button" class="adm-btn adm-btn--danger" [disabled]="!!busy()" (click)="applyNow(true)">{{ i18n.t('ldap.sync.force') }}</button>
          } @else {
            <button type="button" class="adm-btn adm-btn--primary adm-push" [disabled]="!!busy() || !plan()?.changes?.length || plan()?.stopped === 'large'"
              (click)="plan()!.stopped ? forcing.set(true) : applyNow(false)">{{ i18n.t(busy() === 'apply' ? 'ldap.sync.applying' : 'ldap.sync.apply') }}</button>
          }
        </footer>
      </section>

      <section class="adm-card" aria-live="polite">
        <div class="adm-card__head"><h3 class="adm-card__title">{{ i18n.t('ldap.sync.now') }}</h3></div>
        <div class="adm-card__body">
          @if (plan(); as p) {
            @if (p.stopped) { <p class="ld__note"><mat-icon class="text-warn">pan_tool</mat-icon>{{ stopText(p.stopped, p.group) }}</p> }
            @for (c of p.changes; track $index) {
              <div class="ld__step"><mat-icon [class]="tone[c.kind]">{{ icon[c.kind] }}</mat-icon><strong>{{ c.name }}</strong><span class="adm-secondary">{{ changeText(c) }}</span></div>
            } @empty {
              @if (!p.stopped) { <p class="adm-muted">{{ i18n.t('ldap.sync.nothing') }}</p> }
            }
          } @else if (busy()) { <p class="adm-muted">{{ i18n.t('ldap.reading') }}</p> }
        </div>
      </section>
    </div>
  `,
  styleUrl: './admin-ldap.css',
  styles: `.ls__text p { font-size: 12.5px; line-height: 1.5; }`,
})
export class AdminLdapSyncComponent implements OnInit {
  protected readonly i18n = inject(I18nService);
  private readonly api = inject(LdapService);

  readonly config = input.required<LdapConfig>();
  readonly configChange = output<LdapConfig>();

  protected readonly icon = CHANGE_ICON;
  protected readonly tone = CHANGE_TONE;
  protected readonly plan = signal<LdapPlan | null>(null);
  protected readonly forcing = signal(false);
  protected readonly busy = signal<'read' | 'save' | 'apply' | null>(null);
  protected readonly error = signal<string | null>(null);

  protected readonly lastText = computed(() => {
    const l = this.config().lastSync!;
    if (l.error) return l.error;
    if (l.stopped) return this.stopText(l.stopped, l.group);
    if (l.failed) return this.i18n.tf('ldap.sync.failed', l.failed);
    return l.changes ? this.i18n.tf('ldap.sync.done', l.changes) : this.i18n.t('ldap.sync.fine');
  });

  ngOnInit(): Promise<void> {
    return this.run('read', async () => this.plan.set(await this.api.plan()));
  }

  protected changeText(c: LdapChange): string {
    const key = c.kind === 'new' && c.area ? 'newArea' : c.kind === 'move' && !c.from ? 'joins' : c.kind;
    return this.i18n.t(`ldap.change.${key}` as MessageKey).replace('{d}', c.department ?? '').replace('{f}', c.from ?? '').replace('{a}', c.area ?? '');
  }

  protected stopText(why: LdapStop, group = ''): string {
    return this.i18n.tf(`ldap.stop.${why}` as MessageKey, group);
  }

  protected toggle(): Promise<void> {
    const { requireRule, syncEnabled } = this.config();
    return this.run('save', async () => this.configChange.emit(await this.api.options({ requireRule, syncEnabled: !syncEnabled })));
  }

  protected applyNow(force: boolean): Promise<void> {
    return this.run('apply', async () => {
      await this.api.sync(force);
      this.forcing.set(false);
      this.configChange.emit(await this.api.config());
      this.plan.set(await this.api.plan());
    });
  }

  private async run(what: 'read' | 'save' | 'apply', fn: () => Promise<void>): Promise<void> {
    this.busy.set(what);
    this.error.set(null);
    try {
      await fn();
    } catch (e) {
      this.error.set(problemDetail(e, this.i18n.t('ldap.actionError')));
    } finally {
      this.busy.set(null);
    }
  }
}
