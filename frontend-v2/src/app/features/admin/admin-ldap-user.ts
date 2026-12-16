import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { MatIconModule } from '@angular/material/icon';
import { LdapService, LdapUserReport } from '../../core/ldap/ldap.service';
import { I18nService } from '../../core/i18n/i18n.service';
import { MessageKey } from '../../core/i18n/messages';
import { problemDetail } from '../../core/http-error';

import '../../core/i18n/packs/ldap';

/** LDAP → Probar un usuario: cómo lo ve el dominio y qué recibiría al entrar. */
@Component({
  selector: 'app-admin-ldap-user',
  standalone: true,
  imports: [MatIconModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="adm-card lu__card">
      <form class="adm-card__body adm-field" (submit)="$event.preventDefault(); run()">
        <label class="adm-label" for="ldapTestUser">{{ i18n.t('ldap.user.label') }}</label>
        <span class="ld__line">
          <input id="ldapTestUser" class="adm-input ld__grow" name="ldapTestUser" autocomplete="off" [value]="username()" (input)="username.set($any($event.target).value)" />
          <button type="submit" class="adm-btn" [disabled]="busy() || !username().trim()"><mat-icon>person_search</mat-icon>{{ i18n.t(busy() ? 'ldap.testing' : 'ldap.user.run') }}</button>
        </span>
        <span class="adm-hint">{{ i18n.t('ldap.user.hint') }}</span>
      </form>
      <div aria-live="polite">
        @if (error(); as e) { <p class="adm-error adm-card__body">{{ e }}</p> }
        @if (report(); as r) {
          <div class="adm-card__body lu__out">
            @if (r.found) {
              <h3 class="adm-title">{{ r.name || r.username }}</h3>
              <p class="adm-muted">{{ r.email || r.username }}</p>
            }
            <div class="ld__step">
              <mat-icon [class]="r.reason ? 'text-bad' : 'text-ok'">{{ r.reason ? 'cancel' : 'check_circle' }}</mat-icon>
              <strong>{{ i18n.t('ldap.user.can') }}</strong><span>{{ i18n.t(reasonKey(r)) }}</span>
            </div>
            @if (r.found) {
              <div class="ld__step"><mat-icon>groups</mat-icon><strong>{{ i18n.t('ldap.user.groups') }}</strong><span class="ld__lines">{{ r.groups.join(', ') || i18n.t('ldap.user.noGroups') }}</span></div>
              <div class="ld__step"><mat-icon>rule</mat-icon><strong>{{ i18n.t('ldap.user.department') }}</strong>
                <span>{{ r.department ? i18n.tf('ldap.user.by', r.department).replace('{g}', r.via ?? '') : i18n.t('ldap.user.noDepartment') }}</span></div>
              <div class="ld__step"><mat-icon>edit</mat-icon><strong>{{ i18n.t('ldap.user.areas') }}</strong>
                <span>{{ !r.account ? i18n.t('ldap.user.noAccount') : r.areas.join(', ') || i18n.t('ldap.user.noAreas') }}</span></div>
            }
          </div>
        }
      </div>
    </section>
  `,
  styleUrl: './admin-ldap.css',
  styles: `
    .lu__card { max-width: 860px; }
    .lu__out { border-top: 1px solid var(--border-subtle); }
  `,
})
export class AdminLdapUserComponent {
  protected readonly i18n = inject(I18nService);
  private readonly api = inject(LdapService);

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
