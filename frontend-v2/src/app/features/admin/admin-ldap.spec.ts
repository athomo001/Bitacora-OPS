import { TestBed } from '@angular/core/testing';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideHttpClient } from '@angular/common/http';
import { AdminLdapComponent, serverName } from './admin-ldap';
import { parentDn } from './admin-ldap-rules';
import { LdapConfig, LdapDefaults, LdapTest } from '../../core/ldap/ldap.service';

const settle = () => new Promise((resolve) => setTimeout(resolve));
const button = (el: HTMLElement, text: string) => [...el.querySelectorAll('button')].find((b) => b.textContent?.trim().includes(text))!;
const type = (el: HTMLElement, name: string, value: string) => {
  const input = el.querySelector(`[name="${name}"]`) as HTMLInputElement;
  input.value = value;
  input.dispatchEvent(new Event('input'));
};

const AD: LdapDefaults = { userFilter: '(sAMAccountName={usuario})', usernameAttr: 'sAMAccountName', nameAttr: 'displayName', emailAttr: 'mail', idAttr: 'objectGUID' };
const UID: LdapDefaults = { userFilter: '(uid={usuario})', usernameAttr: 'uid', nameAttr: 'cn', emailAttr: 'mail', idAttr: 'entryUUID' };
const EMPTY: LdapConfig = {
  flavor: 'ad', url: '', verifyTls: true, caPem: '', bindDn: '', hasBindPassword: false, baseDn: '', groupBaseDn: '',
  userFilter: '', usernameAttr: '', nameAttr: '', emailAttr: '', idAttr: '', groupDn: '', timeoutSeconds: 8, localAdmins: 1,
  requireRule: false, syncEnabled: false, defaults: { ad: AD, openldap: UID, other: UID },
};
const step = (count: number) => ({ code: 'ok' as const, count, more: false });
const OK: LdapTest = {
  at: '2026-12-16T12:00:00Z', ok: true, servers: [{ url: 'ldaps://dc01.empresa.local', code: 'ok', ms: 12, certDays: 214 }],
  bind: step(0), people: step(86), groups: step(41),
};
const SAVED: LdapConfig = { ...EMPTY, url: 'ldaps://dc01.empresa.local', bindDn: 'svc@empresa.local', baseDn: 'DC=empresa,DC=local', hasBindPassword: true, lastTest: OK };

describe('Administración → LDAP (spec/20)', () => {
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({ imports: [AdminLdapComponent], providers: [provideHttpClient(), provideHttpClientTesting()] });
    http = TestBed.inject(HttpTestingController);
  });

  async function render(config = SAVED) {
    const fixture = TestBed.createComponent(AdminLdapComponent);
    const show = async () => {
      fixture.detectChanges();
      await settle();
      fixture.detectChanges();
    };
    fixture.detectChanges();
    http.expectOne('/api/ldap/config').flush({ data: config });
    await show();
    return { show, el: fixture.nativeElement as HTMLElement };
  }

  it('sin conexión guardada las otras pestañas no se abren; la contraseña viaja una vez y no vuelve', async () => {
    const { show, el } = await render(EMPTY);
    expect(button(el, 'Reglas').disabled).toBe(true);
    type(el, 'ldapUrl', 'ldaps://dc01.empresa.local');
    type(el, 'ldapBindDn', 'svc@empresa.local');
    type(el, 'ldapBaseDn', 'DC=empresa,DC=local');
    await show();
    expect(button(el, 'Guardar').disabled).toBe(true);
    type(el, 'ldapBindPassword', 'clave-servicio');
    await show();
    button(el, 'Guardar').click();
    const req = http.expectOne({ method: 'PUT', url: '/api/ldap/config' });
    expect(req.request.body.bindPassword).toBe('clave-servicio');
    expect(req.request.body.usernameAttr).toBe('');
    req.flush({ data: SAVED });
    await show();
    expect(el.textContent).toContain('Conexión guardada.');
    expect(el.textContent).toContain('Guardada y cifrada');
    expect(el.textContent).toContain('86 personas encontradas');
    expect(button(el, 'Reglas').disabled).toBe(false);
  });

  it('una conexión que no funciona no se guarda: muestra en qué paso falla y qué hacer', async () => {
    const { show, el } = await render();
    type(el, 'ldapUrl', 'ldaps://dc01.empresa.local\nldaps://dc02.empresa.local');
    await show();
    button(el, 'Guardar').click();
    http.expectOne({ method: 'PUT', url: '/api/ldap/config' })
      .flush({ type: 'https://x/errors/ldap-test-failed', detail: 'no se guardó' }, { status: 400, statusText: 'Bad Request' });
    await show();
    const skipped = { code: 'skipped' as const, count: 0, more: false };
    http.expectOne('/api/ldap/test').flush({ data: { ...OK, ok: false, bind: skipped, people: skipped, groups: skipped,
      servers: [{ url: 'ldaps://dc01.empresa.local', code: 'tls_ca', ms: 9 }, { url: 'ldaps://dc02.empresa.local', code: 'unreachable', ms: 8000 }] } });
    await show();
    expect(el.textContent).toContain('no se guardó');
    expect(el.textContent).toContain('El certificado de dc01 es de una CA que no conocemos');
    expect(el.textContent).toContain('dc02 no responde');
    expect(el.textContent).not.toContain('Conectó con');
  });

  it('con un servidor nuevo el servidor pide otra vez la contraseña y aparece el campo', async () => {
    const { show, el } = await render();
    type(el, 'ldapUrl', 'ldaps://otro');
    await show();
    button(el, 'Probar conexión').click();
    http.expectOne('/api/ldap/test').flush({ type: 'https://x/errors/password-required', detail: 'vuelve a escribir la contraseña' }, { status: 400, statusText: 'Bad Request' });
    await show();
    expect(el.querySelector('[name="ldapBindPassword"]')).not.toBeNull();
    expect(button(el, 'Probar conexión').disabled).toBe(true);
  });

  it('Reglas: busca un grupo, elige departamento y área, ve qué haría y la crea', async () => {
    const { show, el } = await render();
    button(el, 'Reglas').click();
    await show();
    http.expectOne('/api/ldap/rules').flush({ data: [] });
    http.expectOne('/api/departments').flush({ data: [{ id: 'd1', name: 'Departamento A', areas: ['a1'], shared: [], leads: [], csms: [] }] });
    http.expectOne('/api/areas').flush({ data: [{ code: 'a1', name: 'Área 1', active: true, departmentId: 'd1' }, { code: 'b1', name: 'Área ajena', active: true, departmentId: 'd2' }] });
    http.expectOne('/api/levels').flush({ data: [{ id: 'n1', name: 'N1', rank: 1 }, { id: 'n2', name: 'N2', rank: 2 }] });
    http.expectOne('/api/ldap/pending').flush({ data: { people: [], levels: [] } });
    await show();
    expect(button(el, 'No entra').disabled).toBe(true);
    button(el, 'Nueva regla').click();
    await show();
    type(el, 'ldapGroupSearch', 'grupo');
    await show();
    button(el, 'Buscar').click();
    http.expectOne((r) => r.url === '/api/ldap/groups' && r.params.get('q') === 'grupo').flush({ data: { groups: [{ id: 'g3', name: 'Grupo 3', dn: 'CN=Grupo 3,OU=Grupos,DC=empresa' }], more: false } });
    await show();
    button(el, 'Grupo 3').click();
    http.expectOne('/api/ldap/rules/preview').flush({ data: { members: 5, more: false, accounts: 0 } });
    button(el, 'Departamento A').click();
    await show();
    expect(el.textContent).toContain('5 personas pasan a ser de Departamento A. Al entrar no ven nada');
    expect(el.textContent).not.toContain('Área ajena');
    button(el, 'Área 1').click();
    await show();
    button(el, 'N2').click();
    await show();
    button(el, 'Crear regla').click();
    const req = http.expectOne({ method: 'POST', url: '/api/ldap/rules' });
    expect(req.request.body).toEqual({ groupId: 'g3', departmentId: 'd1', areaCode: 'a1', levelId: 'n2' });
    req.flush({ data: [{ id: 'r1', groupName: 'Grupo 3', groupDn: 'CN=Grupo 3,OU=Grupos,DC=empresa', departmentId: 'd1', departmentName: 'Departamento A', areaName: 'Área 1', levelName: 'N2', members: 5 }] });
    await show();
    expect(el.querySelector('tbody')!.textContent).toContain('Área 1, N2');
    expect(button(el, 'No entra').disabled).toBe(false);
  });

  it('Probar un usuario: grupos, departamento y por qué no entra', async () => {
    const { show, el } = await render();
    button(el, 'Probar un usuario').click();
    await show();
    type(el, 'ldapTestUser', 'EMPRESA\\aperez');
    await show();
    (el.querySelector('form button[type="submit"]') as HTMLButtonElement).click();
    const req = http.expectOne('/api/ldap/test-user');
    expect(req.request.body).toEqual({ username: 'EMPRESA\\aperez' });
    req.flush({ data: { found: true, reason: 'disabled', name: 'Ana', username: 'aperez', email: 'a@x', dn: 'CN=Ana', groups: ['Grupo 1', 'Grupo 6'], department: 'Departamento A', via: 'Grupo 1', account: false, areas: [] } });
    await show();
    expect(el.textContent).toContain('No: está deshabilitada en el dominio.');
    expect(el.textContent).toContain('Grupo 1, Grupo 6');
    expect(el.textContent).toContain('Departamento A, por Grupo 1');
  });

  it('Sincronización detenida: aplicar igual pide confirmar', async () => {
    const { show, el } = await render();
    button(el, 'Sincronización').click();
    await show();
    http.expectOne({ method: 'GET', url: '/api/ldap/sync' }).flush({ data: { stopped: 'empty', group: 'Grupo 1', changes: [{ kind: 'left', name: 'Diego' }] } });
    await show();
    expect(el.textContent).toContain('Grupo 1 tenía gente y ahora llega vacío');
    button(el, 'Aplicar ahora').click();
    await show();
    http.expectNone({ method: 'POST', url: '/api/ldap/sync' });
    button(el, 'Aplicar de todas formas').click();
    const req = http.expectOne({ method: 'POST', url: '/api/ldap/sync' });
    expect(req.request.body).toEqual({ force: true });
  });

  it('nombres cortos de servidor y carpeta de un grupo', () => {
    expect(serverName('ldaps://dc01.empresa.local:636')).toBe('dc01');
    expect(serverName('ldap://10.0.0.5:389')).toBe('10.0.0.5');
    expect(parentDn('CN=Grupo\\, uno,OU=Grupos,DC=x')).toBe('OU=Grupos,DC=x');
  });
});
