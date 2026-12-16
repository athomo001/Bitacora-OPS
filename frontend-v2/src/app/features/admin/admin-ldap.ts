import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { DatePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { MatIconModule } from '@angular/material/icon';
import { LdapConfig, LdapConfigInput, LdapConnection, LdapFlavor, LdapService, LdapStep, LdapTest } from '../../core/ldap/ldap.service';
import { I18nService } from '../../core/i18n/i18n.service';
import { MessageKey } from '../../core/i18n/messages';
import { problemDetail } from '../../core/http-error';
import { AdminLdapRulesComponent } from './admin-ldap-rules';
import { AdminLdapSyncComponent } from './admin-ldap-sync';
import { AdminLdapUserComponent } from './admin-ldap-user';

import '../../core/i18n/packs/admin';
import '../../core/i18n/packs/ldap';

type Tab = 'connection' | 'rules' | 'user' | 'sync';
type TextField = Exclude<{ [K in keyof LdapConnection]: LdapConnection[K] extends string ? K : never }[keyof LdapConnection], 'flavor'>;
type Tone = 'ok' | 'warn' | 'bad' | 'neutral';

/** Un paso de la prueba, listo para mostrar. */
interface Step {
  key: MessageKey;
  tone: Tone;
  lines: string[];
}

const STEP_ICON: Record<Tone, string> = { ok: 'check_circle', warn: 'warning', bad: 'error', neutral: 'remove_circle_outline' };

function toDraft(c: LdapConfig): LdapConfigInput {
  return {
    flavor: c.flavor, url: c.url, verifyTls: c.verifyTls, caPem: c.caPem, bindDn: c.bindDn, bindPassword: '', baseDn: c.baseDn,
    groupBaseDn: c.groupBaseDn, userFilter: c.userFilter, usernameAttr: c.usernameAttr, nameAttr: c.nameAttr, emailAttr: c.emailAttr,
    idAttr: c.idAttr, groupDn: c.groupDn, timeoutSeconds: c.timeoutSeconds,
  };
}

/** «ldaps://dc01.empresa.local:636» → «dc01» (una IP se deja entera). */
export function serverName(url: string): string {
  const host = url.replace(/^ldaps?:\/\//i, '').replace(/:\d+$/, '');
  return /^[\d.]+$|[[\]]/.test(host) ? host : host.split('.')[0];
}

/**
 * Administración → LDAP (spec/20, diseño aprobado por el dueño 2026-12-16):
 * Conexión, Reglas, Probar un usuario y Sincronización. El dominio dice quién
 * entra y de qué departamento es; áreas, nivel y jefatura se ponen acá.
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

  protected readonly tabs: { id: Tab; key: MessageKey }[] = [
    { id: 'connection', key: 'ldap.tab.connection' }, { id: 'rules', key: 'ldap.tab.rules' },
    { id: 'user', key: 'ldap.tab.user' }, { id: 'sync', key: 'ldap.tab.sync' },
  ];
  protected readonly flavors: { id: LdapFlavor; name: string }[] = [
    { id: 'ad', name: 'Active Directory' }, { id: 'openldap', name: 'OpenLDAP' }, { id: 'other', name: '' },
  ];
  /** Campos técnicos: vacíos usan el valor del tipo, que se ve de fondo. */
  protected readonly technical: { field: 'userFilter' | 'usernameAttr' | 'nameAttr' | 'emailAttr' | 'idAttr'; key: MessageKey }[] = [
    { field: 'userFilter', key: 'ldap.userFilter' }, { field: 'usernameAttr', key: 'ldap.usernameAttr' }, { field: 'nameAttr', key: 'ldap.nameAttr' },
    { field: 'emailAttr', key: 'ldap.emailAttr' }, { field: 'idAttr', key: 'ldap.idAttr' },
  ];
  protected readonly stepIcon = STEP_ICON;

  protected readonly tab = signal<Tab>('connection');
  protected readonly saved = signal<LdapConfig | null>(null);
  protected readonly draft = signal<LdapConfigInput | null>(null);
  protected readonly replacing = signal(false);
  protected readonly advanced = signal(false);
  protected readonly test = signal<LdapTest | null>(null);
  protected readonly busy = signal<'save' | 'test' | null>(null);
  protected readonly error = signal<string | null>(null);
  protected readonly notice = signal<string | null>(null);

  protected readonly dirty = computed(() => {
    const s = this.saved();
    return !!s && JSON.stringify(this.draft()) !== JSON.stringify(toDraft(s));
  });
  protected readonly ready = computed(() => {
    const d = this.draft();
    return !!d?.url.trim() && !!d.bindDn.trim() && !!d.baseDn.trim() && (!!d.bindPassword || (!!this.saved()?.hasBindPassword && !this.replacing()));
  });
  protected readonly steps = computed(() => {
    const t = this.test();
    return t ? this.explain(t) : [];
  });
  /** El primer servidor que respondió en la última prueba. */
  protected readonly upServer = computed(() => {
    const t = this.test();
    const up = t?.ok ? t.servers.find((s) => s.code === 'ok') : undefined;
    return up ? serverName(up.url) : null;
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
    this.replacing.set(false);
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

  protected keepPassword(): void {
    this.replacing.set(false);
    this.patch({ bindPassword: '' });
  }

  protected discard(): void {
    this.apply(this.saved()!);
    this.error.set(null);
  }

  protected runTest(): Promise<void> {
    return this.run('test', async (d) => this.test.set(await this.api.test(d)));
  }

  /** Solo se guarda lo que funciona: si no, se muestra en qué paso falla. */
  protected save(): Promise<void> {
    return this.run('save', async (d) => {
      try {
        const c = await this.api.save(d);
        this.apply(c);
        this.test.set(c.lastTest ?? null);
        this.notice.set(this.i18n.t('ldap.saved'));
      } catch (e) {
        if (this.problemCode(e) === 'ldap-test-failed') this.test.set(await this.api.test(d));
        throw e;
      }
    });
  }

  private async run(what: 'save' | 'test', action: (d: LdapConfigInput) => Promise<void>): Promise<void> {
    const d = this.draft();
    if (!d || !this.ready() || this.busy()) return;
    this.busy.set(what);
    this.error.set(null);
    this.notice.set(null);
    try {
      await action(d);
    } catch (e) {
      if (this.problemCode(e) === 'password-required') this.replacing.set(true);
      this.error.set(problemDetail(e, this.i18n.t('ldap.saveError')));
    } finally {
      this.busy.set(null);
    }
  }

  private problemCode(e: unknown): string {
    return e instanceof HttpErrorResponse ? String(e.error?.type ?? '').split('/').pop()! : '';
  }

  /** La prueba en cinco renglones: qué pasó y, si falla, qué hacer. */
  private explain(t: LdapTest): Step[] {
    const i = this.i18n;
    const named = (key: string, url: string) => i.tf(`ldap.code.${key}` as MessageKey, serverName(url));
    const answered = t.servers.filter((s) => s.code === 'ok' || s.code.startsWith('tls'));
    const badTls = t.servers.filter((s) => s.code.startsWith('tls'));
    const days = t.servers.flatMap((s) => (s.code === 'ok' && s.certDays !== undefined ? [s.certDays] : []));
    const minDays = Math.min(...days);
    const step = (s: LdapStep, key: MessageKey, found: MessageKey): Step => {
      if (s.code === 'ok') return { key, tone: 'ok', lines: [(s.more ? i.t('ldap.moreThan') + ' ' : '') + i.tf(found, s.count)] };
      // Sin grupos se puede entrar igual, pero no habrá reglas.
      const tone: Tone = s.code === 'skipped' ? 'neutral' : key === 'ldap.step.groups' ? 'warn' : 'bad';
      return { key, tone, lines: [i.t(`ldap.code.${s.code}` as MessageKey), ...(s.detail ? [s.detail] : [])] };
    };
    return [
      {
        key: 'ldap.step.server',
        tone: answered.length === t.servers.length ? 'ok' : answered.length ? 'warn' : 'bad',
        lines: t.servers.map((s) => (answered.includes(s) ? named('answers', s.url).replace('{ms}', String(s.ms)) : named('unreachable', s.url))),
      },
      {
        key: 'ldap.step.tls',
        tone: badTls.length ? 'bad' : !answered.length ? 'neutral' : minDays < 30 ? 'warn' : 'ok',
        lines: badTls.length
          ? badTls.map((s) => named(s.code, s.url))
          : [!answered.length ? i.t('ldap.code.skipped') : days.length ? i.tf('ldap.certDays', minDays) : i.t('ldap.encrypted')],
      },
      step(t.bind, 'ldap.step.bind', 'ldap.bindOk'),
      step(t.people, 'ldap.step.people', 'ldap.peopleFound'),
      step(t.groups, 'ldap.step.groups', 'ldap.groupsFound'),
    ];
  }
}
