import { TestBed } from '@angular/core/testing';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideHttpClient } from '@angular/common/http';
import { AdminLdapComponent, serverName } from './admin-ldap';
import { parentDn } from './admin-ldap-rules';
import { LdapConfig, LdapDefaults, LdapStepName, LdapTest } from '../../core/ldap/ldap.service';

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
  enabled: false, flavor: 'ad', url: '', verifyTls: true, caPem: '', bindDn: '', hasBindPassword: false, baseDn: '', groupBaseDn: '',
  userFilter: '', usernameAttr: '', nameAttr: '', emailAttr: '', idAttr: '', groupDn: '', timeoutSeconds: 8, passwordHelpUrl: '', localAdmins: 1,
  requireRule: false, syncEnabled: false, defaults: { ad: AD, openldap: UID, other: UID },
};
const ok = (...names: LdapStepName[]) => names.map((name) => ({ name, status: 'ok' as const }));
const OK: LdapTest = {
  at: '2026-12-16T12:00:00Z', ok: true,
  servers: [{ url: 'ldaps://dc01.empresa.local', ms: 12, steps: ok('tcp', 'tls', 'bind', 'user_base', 'users', 'groups'), users: 86, groups: 41,
    cert: { subject: 'CN=dc01', issuer: 'CN=CA Empresa', notAfter: '2027-07-01', daysLeft: 214, tlsVersion: 'TLS 1.3' } }],
  suggestion: { flavor: 'ad', idAttr: 'objectGUID', vendor: '' },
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
    expect((el.querySelector('[name="ldapBindPassword"]') as HTMLInputElement).value).toBe('');
    expect(el.textContent).toContain('La conexión funciona');
    expect(el.textContent).toContain('86 cumplen el filtro');
    expect(el.textContent).toContain('certificado de CN=CA Empresa, vence el 2027-07-01 (en 214 días), TLS 1.3');
    expect(button(el, 'Reglas').disabled).toBe(false);
  });

  it('una conexión que no funciona no se guarda: muestra cada servidor paso a paso y ofrece «Guardar igual»', async () => {
    const { show, el } = await render();
    type(el, 'ldapUrl', 'ldaps://dc01.empresa.local\nldaps://dc02.empresa.local');
    await show();
    button(el, 'Guardar').click();
    http.expectOne({ method: 'PUT', url: '/api/ldap/config' })
      .flush({ type: 'https://x/errors/ldap-test-failed', detail: 'no se guardó' }, { status: 400, statusText: 'Bad Request' });
    await show();
    http.expectOne('/api/ldap/test').flush({ data: { at: OK.at, ok: false, servers: [
      { url: 'ldaps://dc01.empresa.local', ms: 9, steps: [...ok('tcp'), { name: 'tls', status: 'fail', code: 'tls_ca', detail: 'x509: unknown authority' }] },
      { url: 'ldaps://dc02.empresa.local', ms: 3000, steps: [{ name: 'tcp', status: 'fail', code: 'unreachable' }] },
    ] } });
    await show();
    expect(el.textContent).toContain('no se guardó');
    expect(el.textContent).toContain('La conexión tiene problemas');
    expect(el.textContent).toContain('El certificado lo emite una CA que la Bitácora no conoce');
    expect(el.textContent).toContain('x509: unknown authority');
    expect(el.textContent).toContain('No se pudo llegar al servidor');
    button(el, 'Guardar igual').click();
    await show();
    expect(el.textContent).toContain('Queda en la auditoría.');
    [...el.querySelectorAll('button')].filter((b) => b.textContent?.trim() === 'Guardar igual').pop()!.click();
    const req = http.expectOne({ method: 'PUT', url: '/api/ldap/config' });
    expect(req.request.body.force).toBe(true);
  });

  it('el ojo trae la contraseña guardada; si no se cambia, viaja vacía (queda la guardada)', async () => {
    const { show, el } = await render();
    (el.querySelector('button[aria-label="Ver la contraseña"]') as HTMLButtonElement).click();
    http.expectOne('/api/ldap/password').flush({ data: { password: 'clave-servicio' } });
    await show();
    const input = el.querySelector('[name="ldapBindPassword"]') as HTMLInputElement;
    expect(input.type).toBe('text');
    expect(input.value).toBe('clave-servicio');
    // Ver no es cambiar: no hay nada que guardar.
    expect(el.querySelector('.ld-savebar')).toBeNull();
    type(el, 'ldapBaseDn', 'OU=Gente,DC=empresa,DC=local');
    await show();
    button(el, 'Probar conexión').click();
    const req = http.expectOne('/api/ldap/test');
    expect(req.request.body.bindPassword).toBe('');
  });

  it('el interruptor prende el ingreso con el dominio y la sugerencia del directorio se puede usar', async () => {
    const { show, el } = await render({ ...SAVED, flavor: 'openldap' });
    expect(el.textContent).toContain('Parece Active Directory, con la identidad en objectGUID.');
    button(el, 'Usar estos valores').click();
    await show();
    expect((el.querySelector('input[name="ldapFlavor"][value="ad"]') as HTMLInputElement).checked).toBe(true);
    (el.querySelector('[name="ldapEnabled"]') as HTMLInputElement).click();
    const req = http.expectOne({ method: 'PATCH', url: '/api/system-features/ldap' });
    expect(req.request.body).toEqual({ isEnabled: true });
    req.flush({ data: { code: 'ldap', isEnabled: true } });
    await show();
    expect(el.textContent).toContain('Activo');
  });

  it('con un servidor nuevo el servidor pide otra vez la contraseña', async () => {
    const { show, el } = await render();
    type(el, 'ldapUrl', 'ldaps://otro');
    await show();
    button(el, 'Probar conexión').click();
    http.expectOne('/api/ldap/test').flush({ type: 'https://x/errors/password-required', detail: 'vuelve a escribir la contraseña' }, { status: 400, statusText: 'Bad Request' });
    await show();
    expect(el.textContent).toContain('vuelve a escribir la contraseña');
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

  it('Probar un usuario: lo que ve el directorio, sus grupos, qué recibiría y por qué no entra', async () => {
    const { show, el } = await render();
    button(el, 'Probar un usuario').click();
    await show();
    type(el, 'ldapTestUser', 'EMPRESA\\aperez');
    await show();
    (el.querySelector('form button[type="submit"]') as HTMLButtonElement).click();
    const req = http.expectOne('/api/ldap/test-user');
    expect(req.request.body).toEqual({ username: 'EMPRESA\\aperez' });
    req.flush({ data: { found: true, reason: 'disabled', name: 'Ana', username: 'aperez', email: 'a@x', dn: 'CN=Ana,OU=Gente,DC=x', groups: ['Grupo 1', 'Grupo 6'],
      department: 'Departamento A', via: 'Grupo 1', account: false, areas: [], enabled: false, id: 'b2c3', attributes: ['displayName', 'mail'], missing: ['telephoneNumber'],
      filter: '(&(objectClass=user)(sAMAccountName=aperez))', server: 'ldaps://dc01',
      groupDetail: [{ id: 'g1', name: 'Grupo 1', dn: 'CN=Grupo 1,OU=Grupos,DC=x' }, { id: 'g6', name: 'Grupo 6', dn: 'CN=Grupo 6,OU=Grupos,DC=x' }] } });
    await show();
    expect(el.textContent).toContain('Encontrada, pero la cuenta está deshabilitada');
    expect(el.textContent).toContain('No: está deshabilitada en el dominio.');
    expect(el.textContent).toContain('CN=Ana,OU=Gente,DC=x');
    expect(el.textContent).toContain('displayName, mail');
    expect(el.textContent).toContain('Grupo 6 · OU=Grupos,DC=x');
    expect(el.textContent).toContain('Departamento A, por Grupo 1');
    expect(el.textContent).toContain('La entrada no trae telephoneNumber');
    expect(el.textContent).toContain('(&(objectClass=user)(sAMAccountName=aperez))');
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
