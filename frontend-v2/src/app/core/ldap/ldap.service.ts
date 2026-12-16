import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { Observable, firstValueFrom } from 'rxjs';
import { ApiEnvelope } from '../auth/auth.models';

export type LdapFlavor = 'ad' | 'openldap' | 'other';

/** Campos que, vacíos, usan el valor de su tipo de directorio. */
export interface LdapDefaults {
  userFilter: string;
  usernameAttr: string;
  nameAttr: string;
  emailAttr: string;
  idAttr: string;
}

/** Resultado de cada paso de «Probar conexión»; la pantalla lo traduce. */
export type LdapCode = 'ok' | 'skipped' | 'error' | 'rejected' | 'no_base' | 'empty' | 'unreachable' | 'tls' | 'tls_ca' | 'tls_name' | 'tls_expired';

export interface LdapStep {
  code: LdapCode;
  count: number;
  more: boolean;
  detail?: string;
}

export interface LdapTest {
  at: string;
  ok: boolean;
  servers: { url: string; code: LdapCode; ms: number; detail?: string; certDays?: number }[];
  bind: LdapStep;
  people: LdapStep;
  groups: LdapStep;
}

export type LdapStop = 'mass' | 'empty' | 'large';

export interface LdapSyncResult {
  error?: string;
  stopped?: LdapStop;
  group?: string;
  changes: number;
  failed: number;
}

/** Lo que se edita en Conexión. */
export interface LdapConnection extends LdapDefaults {
  flavor: LdapFlavor;
  /** Un servidor por línea. */
  url: string;
  verifyTls: boolean;
  caPem: string;
  bindDn: string;
  baseDn: string;
  groupBaseDn: string;
  groupDn: string;
  timeoutSeconds: number;
}

/** GET /api/ldap/config: la contraseña de servicio nunca vuelve (hasBindPassword). */
export interface LdapConfig extends LdapConnection {
  hasBindPassword: boolean;
  /** Admins activos «Solo local»: la puerta si el directorio falla. */
  localAdmins: number;
  requireRule: boolean;
  syncEnabled: boolean;
  defaults: Record<LdapFlavor, LdapDefaults>;
  lastTest?: LdapTest;
  lastSync?: LdapSyncResult & { at: string };
}

/** bindPassword vacía conserva la guardada. */
export type LdapConfigInput = LdapConnection & { bindPassword: string };

export interface LdapGroup {
  id: string;
  dn: string;
  name: string;
}

export interface LdapRule {
  id: string;
  groupName: string;
  groupDn: string;
  departmentId: string;
  departmentName: string;
  /** Vacío = queda por ubicar. */
  areaName: string;
  levelName: string;
  members: number;
}

export interface LdapPending {
  people: {
    id: string;
    name: string;
    username: string;
    departmentName: string;
    /** Las de su departamento; shared: comparten equipo, se eligen juntas. */
    areas: { code: string; name: string; shared: boolean }[];
    /** Las que tiene hoy y deja al ubicarla. */
    current: string[];
  }[];
  levels: { id: string; name: string }[];
}

export interface LdapUserReport {
  found: boolean;
  reason?: 'not_found' | 'ambiguous' | 'disabled' | 'inactive' | 'local' | 'no_rule' | 'no_email';
  name: string;
  username: string;
  email: string;
  dn: string;
  groups: string[];
  department?: string;
  via?: string;
  account: boolean;
  areas: string[];
}

export interface LdapChange {
  kind: 'new' | 'move' | 'left' | 'disable';
  name: string;
  from?: string;
  department?: string;
  area?: string;
}

export interface LdapPlan {
  changes: LdapChange[];
  stopped?: LdapStop;
  group?: string;
}

/** Entrar con la cuenta del dominio (spec/20): Administración → LDAP y «Por ubicar» en Mi equipo. */
@Injectable({ providedIn: 'root' })
export class LdapService {
  private readonly http = inject(HttpClient);

  config = () => this.data(this.http.get<ApiEnvelope<LdapConfig>>('/api/ldap/config'));
  save = (input: LdapConfigInput) => this.data(this.http.put<ApiEnvelope<LdapConfig>>('/api/ldap/config', input));
  test = (input: LdapConfigInput) => this.data(this.http.post<ApiEnvelope<LdapTest>>('/api/ldap/test', input));
  options = (o: { requireRule: boolean; syncEnabled: boolean }) => this.data(this.http.put<ApiEnvelope<LdapConfig>>('/api/ldap/options', o));
  testUser = (username: string) => this.data(this.http.post<ApiEnvelope<LdapUserReport>>('/api/ldap/test-user', { username }));

  groups = (q: string) => this.data(this.http.get<ApiEnvelope<{ groups: LdapGroup[]; more: boolean }>>('/api/ldap/groups', { params: { q } }));
  rules = () => this.data(this.http.get<ApiEnvelope<LdapRule[]>>('/api/ldap/rules'));
  previewRule = (groupId: string) =>
    this.data(this.http.post<ApiEnvelope<{ members: number; more: boolean; accounts: number }>>('/api/ldap/rules/preview', { groupId }));
  createRule = (rule: { groupId: string; departmentId: string; areaCode: string; levelId: string }) =>
    this.data(this.http.post<ApiEnvelope<LdapRule[]>>('/api/ldap/rules', rule));
  deleteRule = (id: string) => this.data(this.http.delete<ApiEnvelope<LdapRule[]>>(`/api/ldap/rules/${id}`));

  pending = () => this.data(this.http.get<ApiEnvelope<LdapPending>>('/api/ldap/pending'));
  place = (id: string, areas: string[], levelId: string) =>
    this.data(this.http.put<ApiEnvelope<LdapPending>>(`/api/ldap/pending/${id}`, { areas, levelId }));

  plan = () => this.data(this.http.get<ApiEnvelope<LdapPlan>>('/api/ldap/sync'));
  sync = (force: boolean) => this.data(this.http.post<ApiEnvelope<LdapSyncResult>>('/api/ldap/sync', { force }));

  private async data<T>(request: Observable<ApiEnvelope<T>>): Promise<T> {
    return (await firstValueFrom(request)).data;
  }
}
