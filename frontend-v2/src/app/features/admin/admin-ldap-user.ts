import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { MatIconModule } from '@angular/material/icon';
import { LdapService, LdapUserReport } from '../../core/ldap/ldap.service';
import { I18nService } from '../../core/i18n/i18n.service';
import { MessageKey } from '../../core/i18n/messages';
import { problemDetail } from '../../core/http-error';
import { parentDn } from './admin-ldap-rules';

import '../../core/i18n/packs/ldap';

/**
 * LDAP → Probar un usuario, como en Kudawiki: cómo lo ve el directorio (DN,
 * correo, nombre, identidad, los nombres de sus atributos), sus grupos y qué
 * recibiría al entrar. No pide su contraseña ni cambia nada.
 */
@Component({
  selector: 'app-admin-ldap-user',
  standalone: true,
  imports: [MatIconModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="adm-card" aria-labelledby="ldUserTitle">
      <div class="adm-card__body ld__body">
        <h3 id="ldUserTitle" class="adm-card__title">{{ i18n.t('ldap.tab.user') }}</h3>
        <p class="adm-muted">{{ i18n.t('ldap.user.intro') }}</p>
        <form class="ld__line" (submit)="$event.preventDefault(); run()">
          <label class="adm-field ld__grow">
            <span class="adm-label">{{ i18n.t('ldap.user.label') }}</span>
            <input class="adm-input mono" name="ldapTestUser" maxlength="256" autocomplete="off" spellcheck="false" placeholder="ana · EMPRESA\\ana · ana@empresa.local"
              [value]="username()" (input)="username.set($any($event.target).value)" />
          </label>
          <button type="submit" class="adm-btn lu__run" [disabled]="busy() || !username().trim()"><mat-icon>person_search</mat-icon>{{ i18n.t(busy() ? 'ldap.testing' : 'ldap.user.run') }}</button>
        </form>
      </div>

      <div aria-live="polite">
        @if (error(); as e) { <p class="adm-error adm-card__body" role="alert">{{ e }}</p> }
        @if (report(); as r) {
          <div class="adm-card__body lu__out" role="status">
            @switch (r.reason) {
              @case ('not_found') { <p class="text-bad">{{ i18n.tf('ldap.user.notFoundLogin', username().trim()) }}</p> }
              @case ('ambiguous') {
                <p class="text-bad">{{ i18n.t('ldap.user.ambiguousList') }}</p>
                <ul class="lu__dns">@for (dn of r.dns ?? []; track dn) { <li><code>{{ dn }}</code></li> }</ul>
              }
              @default {
                <p [class.text-ok]="r.enabled" [class.text-bad]="!r.enabled">{{ i18n.t(r.enabled ? 'ldap.user.enabled' : 'ldap.user.disabledFound') }}</p>
                <dl class="lu__facts">
                  <dt>{{ i18n.t('ldap.user.dn') }}</dt><dd><code>{{ r.dn }}</code></dd>
                  <dt>{{ i18n.t('ldap.user.email') }}</dt><dd>{{ r.email || '—' }}</dd>
                  <dt>{{ i18n.t('ldap.user.name') }}</dt><dd>{{ r.name || '—' }}</dd>
                  <dt>{{ i18n.t('ldap.user.id') }}</dt><dd><code>{{ r.id || i18n.t('ldap.user.idFromDn') }}</code></dd>
                  <dt>{{ i18n.t('ldap.user.attributes') }}</dt><dd>{{ r.attributes.join(', ') || '—' }}</dd>
                  <dt>{{ i18n.t('ldap.user.groups') }}</dt>
                  <dd>
                    @if (r.groupDetail.length) {
                      <ul class="lu__groups">
                        @for (g of r.groupDetail; track g.id) { <li>{{ g.name }} <span class="ld__dn">· {{ parentDn(g.dn) }}</span></li> }
                      </ul>
                    } @else { {{ i18n.t('ldap.user.noGroups') }} }
                  </dd>
                  <dt>{{ i18n.t('ldap.user.receives') }}</dt>
                  <dd>{{ r.department ? i18n.tf('ldap.user.by', r.department).replace('{g}', r.via ?? '') : i18n.t('ldap.user.noDepartment') }}</dd>
                  <dt>{{ i18n.t('ldap.user.areas') }}</dt>
                  <dd>{{ !r.account ? i18n.t('ldap.user.noAccount') : r.areas.join(', ') || i18n.t('ldap.user.noAreas') }}</dd>
                  <dt>{{ i18n.t('ldap.user.can') }}</dt>
                  <dd [class.text-ok]="!r.reason" [class.text-bad]="!!r.reason">{{ i18n.t(reasonKey(r)) }}</dd>
                </dl>
                @if (r.missing.length) { <p class="text-bad">{{ i18n.tf('ldap.user.missing', r.missing.join(', ')) }}</p> }
              }
            }
            <p class="adm-muted adm-small lu__filter">{{ i18n.t('ldap.user.filterUsed') }} <code>{{ r.filter }}</code>@if (r.server) { · {{ r.server }} }</p>
          </div>
        }
      </div>
    </section>
  `,
  styleUrl: './admin-ldap.css',
  styles: `
    .lu__run { align-self: flex-end; }
    .lu__out { border-top: 1px solid var(--border-subtle); }
    .lu__out p { margin: 0 0 8px; font-size: 13px; }
    .lu__facts { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 6px 18px; margin: 10px 0; font-size: 12.5px; }
    .lu__facts dt { color: var(--text-muted); }
    .lu__facts dd { margin: 0; overflow-wrap: anywhere; }
    .lu__groups, .lu__dns { margin: 0; padding-left: 16px; }
    .lu__filter code { overflow-wrap: anywhere; }
  `,
})
export class AdminLdapUserComponent {
  protected readonly i18n = inject(I18nService);
  private readonly api = inject(LdapService);
  protected readonly parentDn = parentDn;

  protected readonly username = signal('');
  protected readonly report = signal<LdapUserReport | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);

  protected reasonKey(r: LdapUserReport): MessageKey {
    return `ldap.user.${r.reason ?? 'ok'}` as MessageKey;
  }

  protected async run(): Promise<void> {
    this.busy.set(true);
    this.error.set(null);
    this.report.set(null);
    try {
      this.report.set(await this.api.testUser(this.username().trim()));
    } catch (e) {
      this.error.set(problemDetail(e, this.i18n.t('ldap.actionError')));
    } finally {
      this.busy.set(false);
    }
  }
}
