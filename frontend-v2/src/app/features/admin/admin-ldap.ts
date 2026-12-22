import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { DatePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { MatIconModule } from '@angular/material/icon';
import { LdapConfig, LdapConfigInput, LdapConnection, LdapFlavor, LdapServerTest, LdapService, LdapStep, LdapTest } from '../../core/ldap/ldap.service';
import { I18nService } from '../../core/i18n/i18n.service';
import { MessageKey } from '../../core/i18n/messages';
import { problemDetail } from '../../core/http-error';
import { SystemFeaturesService } from '../../core/system-features/system-features.service';
import { AdminLdapRulesComponent } from './admin-ldap-rules';
import { AdminLdapSyncComponent } from './admin-ldap-sync';
import { AdminLdapUserComponent } from './admin-ldap-user';

import '../../core/i18n/packs/admin';
import '../../core/i18n/packs/ldap';

type Tab = 'connection' | 'rules' | 'user' | 'sync';
type TextField = Exclude<{ [K in keyof LdapConnection]: LdapConnection[K] extends string ? K : never }[keyof LdapConnection], 'flavor'>;
type AttrField = 'usernameAttr' | 'nameAttr' | 'emailAttr' | 'idAttr';

function toDraft(c: LdapConfig): LdapConfigInput {
  return {
    flavor: c.flavor, url: c.url, verifyTls: c.verifyTls, caPem: c.caPem, bindDn: c.bindDn, bindPassword: '', baseDn: c.baseDn,
    groupBaseDn: c.groupBaseDn, userFilter: c.userFilter, usernameAttr: c.usernameAttr, nameAttr: c.nameAttr, emailAttr: c.emailAttr,
    idAttr: c.idAttr, groupDn: c.groupDn, timeoutSeconds: c.timeoutSeconds, passwordHelpUrl: c.passwordHelpUrl ?? '',
  };
}

/** «ldaps://dc01.empresa.local:636» → «dc01» (una IP se deja entera). */
export function serverName(url: string): string {
  const host = url.replace(/^ldaps?:\/\//i, '').replace(/:\d+$/, '');
  return /^[\d.]+$|[[\]]/.test(host) ? host : host.split('.')[0];
}

/**
 * Administración → LDAP (spec/20), armada como el Directorio de Kudawiki:
 * cuatro pestañas; en Conexión, bloques con qué es cada cosa a la izquierda y
 * los campos a la derecha, la prueba paso a paso por servidor arriba y una
 * barra para guardar o descartar abajo. Las pruebas usan lo escrito, sin
 * guardarlo.
 */
@Component({
  selector: 'app-admin-ldap',
  standalone: true,
  imports: [DatePipe, MatIconModule, AdminLdapRulesComponent, AdminLdapUserComponent, AdminLdapSyncComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './admin-ldap.html',
  styleUrl: './admin-ldap.css',
})
export class AdminLdapComponent implements OnInit {
  protected readonly i18n = inject(I18nService);
  private readonly api = inject(LdapService);
  private readonly features = inject(SystemFeaturesService);

  protected readonly tabs: { id: Tab; key: MessageKey }[] = [
    { id: 'connection', key: 'ldap.tab.connection' }, { id: 'rules', key: 'ldap.tab.rules' },
    { id: 'sync', key: 'ldap.tab.sync' }, { id: 'user', key: 'ldap.tab.user' },
  ];
  protected readonly flavors: { id: LdapFlavor; name: string }[] = [
    { id: 'ad', name: 'Active Directory' }, { id: 'openldap', name: 'OpenLDAP / FreeIPA / 389' }, { id: 'other', name: '' },
  ];
  protected readonly attrs: { field: AttrField; key: MessageKey; hint: MessageKey }[] = [
    { field: 'usernameAttr', key: 'ldap.usernameAttr', hint: 'ldap.hint.default' },
    { field: 'nameAttr', key: 'ldap.nameAttr', hint: 'ldap.hint.default' },
    { field: 'emailAttr', key: 'ldap.emailAttr', hint: 'ldap.hint.default' },
    { field: 'idAttr', key: 'ldap.idAttr', hint: 'ldap.hint.idAttr' },
  ];

  protected readonly tab = signal<Tab>('connection');
  protected readonly saved = signal<LdapConfig | null>(null);
  protected readonly draft = signal<LdapConfigInput | null>(null);
  /** El ojo: la contraseña se ve; revealed es la guardada que trajo el servidor. */
  protected readonly showPassword = signal(false);
  private readonly revealed = signal('');
  protected readonly test = signal<LdapTest | null>(null);
  protected readonly busy = signal<'save' | 'test' | 'enable' | null>(null);
  protected readonly error = signal<string | null>(null);
  protected readonly notice = signal<string | null>(null);
  /** La última vez que se quiso guardar, la prueba falló: se ofrece «Guardar igual». */
  protected readonly failedSave = signal(false);
  protected readonly confirmForce = signal(false);

  /** Lo que se manda: la contraseña que se vio con el ojo y no se cambió, vacía (= la guardada). */
  private readonly outgoing = computed(() => {
    const d = this.draft();
    if (!d) return null;
    return this.revealed() && d.bindPassword === this.revealed() ? { ...d, bindPassword: '' } : d;
  });
  protected readonly changes = computed(() => {
    const s = this.saved();
    const d = this.outgoing();
    if (!s || !d) return 0;
    const base = toDraft(s);
    return (Object.keys(d) as (keyof LdapConfigInput)[]).filter((k) => d[k] !== base[k]).length;
  });
  protected readonly ready = computed(() => {
    const d = this.outgoing();
    return !!d?.url.trim() && !!d.bindDn.trim() && !!d.baseDn.trim() && (!!d.bindPassword || !!this.saved()?.hasBindPassword);
  });

  async ngOnInit(): Promise<void> {
    try {
      const c = await this.api.config();
      this.apply(c);
      this.test.set(c.lastTest ?? null);
    } catch (e) {
      this.error.set(problemDetail(e, this.i18n.t('ldap.loadError')));
    }
  }

  private apply(c: LdapConfig): void {
    this.saved.set(c);
    this.draft.set(toDraft(c));
    this.showPassword.set(false);
    this.revealed.set('');
  }

  protected patch(changes: Partial<LdapConfigInput>): void {
    this.draft.update((d) => (d ? { ...d, ...changes } : d));
    this.notice.set(null);
  }

  protected text(field: TextField | 'bindPassword', e: Event): void {
    this.patch({ [field]: (e.target as HTMLInputElement | HTMLTextAreaElement).value });
  }

  protected timeout(e: Event): void {
    this.patch({ timeoutSeconds: Number((e.target as HTMLInputElement).value) || 8 });
  }

  /** Lo que usa el tipo de directorio en un campo vacío; se ve de fondo. */
  protected placeholder(field: 'userFilter' | AttrField): string {
    const s = this.saved();
    const d = this.draft();
    return s && d ? s.defaults[d.flavor][field] : '';
  }

  protected async togglePassword(): Promise<void> {
    const d = this.draft();
    if (!d) return;
    if (!this.showPassword() && !d.bindPassword && this.saved()?.hasBindPassword) {
      try {
        const { password } = await this.api.password();
        this.revealed.set(password);
        this.patch({ bindPassword: password });
      } catch (e) {
        this.error.set(problemDetail(e, this.i18n.t('ldap.saveError')));
        return;
      }
    }
    this.showPassword.update((v) => !v);
  }

  /** El interruptor: prende o apaga el ingreso con el dominio al momento. */
  protected async setEnabled(on: boolean): Promise<void> {
    if (this.busy()) return;
    this.busy.set('enable');
    this.error.set(null);
    try {
      await this.features.setEnabled('ldap', on);
      this.saved.update((s) => (s ? { ...s, enabled: on } : s));
      this.notice.set(this.i18n.t(on ? 'ldap.state.onSaved' : 'ldap.state.offSaved'));
    } catch (e) {
      this.error.set(problemDetail(e, this.i18n.t('ldap.saveError')));
    } finally {
      this.busy.set(null);
    }
  }

  /** «Usar estos valores»: lo que sugirió el Root DSE. */
  protected useSuggestion(): void {
    const s = this.test()?.suggestion;
    if (s) this.patch({ flavor: s.flavor, ...(s.idAttr ? { idAttr: s.idAttr } : {}) });
  }

  protected suggestionDiffers(): boolean {
    const s = this.test()?.suggestion;
    const d = this.draft();
    if (!s || !d) return false;
    return s.flavor !== d.flavor || (!!s.idAttr && s.idAttr !== (d.idAttr || this.placeholder('idAttr')));
  }

  protected flavorName(f: LdapFlavor): string {
    return this.flavors.find((x) => x.id === f)?.name || this.i18n.t('ldap.flavor.other');
  }

  protected discard(): void {
    this.apply(this.saved()!);
    this.error.set(null);
    this.failedSave.set(false);
  }

  protected runTest(): Promise<void> {
    return this.run('test', async (d) => this.test.set(await this.api.test(d)));
  }

  /** Solo se guarda lo que funciona, salvo «Guardar igual». */
  protected save(force = false): Promise<void> {
    this.confirmForce.set(false);
    return this.run('save', async (d) => {
      try {
        const c = await this.api.save({ ...d, force });
        this.apply(c);
        this.test.set(c.lastTest ?? null);
        this.failedSave.set(false);
        this.notice.set(this.i18n.t('ldap.saved'));
      } catch (e) {
        if (this.problemCode(e) === 'ldap-test-failed') {
          this.failedSave.set(true);
          this.test.set(await this.api.test(d));
        }
        throw e;
      }
    });
  }

  private async run(what: 'save' | 'test', action: (d: LdapConfigInput) => Promise<void>): Promise<void> {
    const d = this.outgoing();
    if (!d || !this.ready() || this.busy()) return;
    this.busy.set(what);
    this.error.set(null);
    this.notice.set(null);
    try {
      await action(d);
    } catch (e) {
      this.error.set(problemDetail(e, this.i18n.t('ldap.saveError')));
    } finally {
      this.busy.set(null);
    }
  }

  private problemCode(e: unknown): string {
    return e instanceof HttpErrorResponse ? String(e.error?.type ?? '').split('/').pop()! : '';
  }

  // ===== La prueba, paso a paso =====

  protected stepName(s: LdapStep): MessageKey {
    return `ldap.step.${s.name}` as MessageKey;
  }

  protected statusKey(s: LdapStep): MessageKey {
    return `ldap.status.${s.status}` as MessageKey;
  }

  protected codeKey(s: LdapStep): MessageKey | null {
    return s.code ? (`ldap.code.${s.code}` as MessageKey) : null;
  }

  /** Lo que se suma a un paso que pasó: cuántas personas o grupos, o el certificado. */
  protected stepExtra(srv: LdapServerTest, s: LdapStep): string {
    const i = this.i18n;
    const more = srv.more ? i.t('ldap.moreThan') + ' ' : '';
    if (s.name === 'users' && srv.users !== undefined) return i.tf('ldap.usersCount', more + srv.users);
    if (s.name === 'groups' && srv.groups !== undefined) return i.tf('ldap.groupsCount', more + srv.groups);
    if (s.name === 'tcp' && s.status === 'ok') return i.tf('ldap.answersIn', srv.ms);
    if (s.name === 'tls' && srv.cert) {
      const c = srv.cert;
      return i.t('ldap.cert').replace('{issuer}', c.issuer).replace('{date}', c.notAfter).replace('{days}', String(c.daysLeft)).replace('{version}', c.tlsVersion);
    }
    return '';
  }

  protected readonly serverName = serverName;
}
